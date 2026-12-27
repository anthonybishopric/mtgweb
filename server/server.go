// Package server is the persistent side of the game: it owns every game's
// state, checks every move against the rules, and hides what a player may not
// see. It never thinks for the computer opponent. That runs in the player's own
// browser and sends its moves here like anyone else, so a game costs the server
// next to nothing between moves.
package server

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
)

type Server struct {
	store *store.Store
	cards *data.Cards
	world *adventure.Data
	pools map[string][]string // card names by exact colours
	pages fs.FS

	mu     sync.Mutex
	rooms  map[string]*room
	lobby  map[string]*invite // open invitations by code
	users  map[string]*sync.Mutex
	worlds map[uint64]*adventure.World
	zipped sync.Map
	secure bool
}

type Options struct {
	Store  *store.Store
	Pages  fs.FS
	Secure bool // cookies only over HTTPS
}

func New(o Options) (*Server, error) {
	s := &Server{store: o.Store, pages: o.Pages, secure: o.Secure, cards: data.Load(), world: &adventure.Data{}, pools: map[string][]string{},
		rooms: map[string]*room{}, lobby: map[string]*invite{}, users: map[string]*sync.Mutex{}, worlds: map[uint64]*adventure.World{}}
	if err := json.Unmarshal(data.World, s.world); err != nil {
		return nil, err
	}
	for _, n := range s.cards.Names {
		d := s.cards.DB.Get(n)
		if s.cards.Rarity[n] != "L" {
			k := colorKey(d.Colors)
			s.pools[k] = append(s.pools[k], n)
		}
	}
	return s, nil
}

func colorKey(c uint8) (k string) {
	for i, l := range "WUBRG" {
		if c&(1<<i) != 0 {
			k += string(l)
		}
	}
	return
}

// cardInfo adapts the card data to what the adventure asks of it.
type cardInfo struct{ s *Server }

func (c cardInfo) Rarity(n string) string { return c.s.cards.Rarity[n] }

// Pool is every card of one of the given colours, or colourless ones for "C".
func (c cardInfo) Pool(colors string) (out []string) {
	if colors == "" || colors == "C" {
		return c.s.pools[""]
	}
	for _, l := range "WUBRG" {
		if strings.ContainsRune(colors, l) {
			out = append(out, c.s.pools[string(l)]...)
		}
	}
	return
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /api/session", s.handleSession)
	m.HandleFunc("GET /api/me", s.user(s.handleMe))
	m.HandleFunc("GET /api/starters", s.user(s.handleStarters))
	m.HandleFunc("POST /api/faces", s.user(s.handleFaces))
	m.HandleFunc("POST /api/adventure/new", s.user(s.handleNew))
	m.HandleFunc("GET /api/adventure", s.user(s.handleAdventure))
	m.HandleFunc("POST /api/adventure/move", s.adventure(s.doMove))
	m.HandleFunc("POST /api/adventure/duel", s.adventure(s.doDuel))
	m.HandleFunc("POST /api/adventure/town", s.adventure(s.doTown))
	m.HandleFunc("POST /api/adventure/deck", s.adventure(s.doDeck))
	m.HandleFunc("POST /api/adventure/seen", s.adventure(func(a *acting, _ json.RawMessage) (any, error) { a.save.Reward = nil; return nil, nil }))
	m.HandleFunc("POST /api/lobby", s.user(s.handleInvite))
	m.HandleFunc("POST /api/lobby/join", s.user(s.handleJoin))
	m.HandleFunc("GET /api/lobby/{code}", s.user(s.handleInviteState))
	m.HandleFunc("GET /ws/game/{id}", s.user(s.handleSocket))
	m.HandleFunc("GET /", s.handlePage)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		// Card pictures come from Scryfall, and only the AI worker needs WebAssembly.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data: https://api.scryfall.com https://cards.scryfall.io; frame-ancestors 'none'")
		m.ServeHTTP(w, r)
	})
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	b, err := fs.ReadFile(s.pages, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sum := sha256.Sum256(b)
	tag := `"` + hex.EncodeToString(sum[:8]) + `"`
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "no-cache") // always revalidated, so a new build shows at once
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if path.Ext(name) == ".wasm" {
		ct = "application/wasm"
	}
	h.Set("Content-Type", ct)
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && path.Ext(name) != ".png" {
		z, ok := s.zipped.Load(name + tag)
		if !ok {
			var buf bytes.Buffer
			g := gzip.NewWriter(&buf)
			g.Write(b)
			g.Close()
			z = buf.Bytes()
			s.zipped.Store(name+tag, z)
		}
		h.Set("Content-Encoding", "gzip")
		h.Set("Vary", "Accept-Encoding")
		b = z.([]byte)
	}
	w.Write(b)
}

// ---- requests and sessions

type userError struct{ error }

func fail(format string) error { return userError{errors.New(format)} }

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		code, msg := http.StatusInternalServerError, "something went wrong on the server"
		var ue userError
		if errors.As(err, &ue) {
			code, msg = http.StatusUnprocessableEntity, ue.Error()
		} else {
			log.Printf("error: %v", err)
		}
		w.WriteHeader(code)
		v = map[string]string{"error": msg}
	}
	if v == nil {
		v = struct{}{}
	}
	json.NewEncoder(w).Encode(v)
}

func read(w http.ResponseWriter, r *http.Request, v any) error {
	// Requiring JSON makes a cross-site form post impossible.
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		return fail("expected JSON")
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		return fail("that request could not be read")
	}
	return nil
}

func newID(bytes int) string {
	b := make([]byte, bytes)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newSeed() (n uint64) {
	b := make([]byte, 8)
	rand.Read(b)
	for _, x := range b {
		n = n<<8 | uint64(x)
	}
	return
}

const cookie = "mtgweb"

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 24 {
		reply(w, nil, fail("choose a name of up to 24 characters"))
		return
	}
	id, token := newID(9), newID(32)
	if err := s.store.AddPlayer(id, hashToken(token), in.Name); err != nil {
		reply(w, nil, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: token, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: 365 * 86400})
	reply(w, map[string]string{"id": id, "name": in.Name}, nil)
}

type userHandler func(w http.ResponseWriter, r *http.Request, p *store.Player)

func (s *Server) user(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookie)
		var p *store.Player
		if err == nil {
			p, err = s.store.PlayerByToken(hashToken(c.Value))
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"sign in first"}`))
			return
		}
		h(w, r, p)
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, p *store.Player) {
	games, err := s.store.OpenGames(p.ID)
	reply(w, map[string]any{"id": p.ID, "name": p.Name, "adventure": p.Adventure != nil, "games": games}, err)
}

func (s *Server) handleStarters(w http.ResponseWriter, r *http.Request, p *store.Player) {
	reply(w, map[string]any{"decks": s.world.Starters, "heroes": s.world.Heroes}, nil)
}

type face struct {
	engine.Face
	Rarity string `json:"rarity"`
}

func (s *Server) handleFaces(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Names []string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	out := map[string]face{}
	for _, n := range in.Names {
		if rar, ok := s.cards.Rarity[n]; ok {
			out[n] = face{s.cards.DB.Get(n).Face(), rar}
		}
	}
	reply(w, out, nil)
}

// lockUser serialises everything one player does to their adventure.
func (s *Server) lockUser(id string) func() {
	s.mu.Lock()
	m := s.users[id]
	if m == nil {
		m = &sync.Mutex{}
		s.users[id] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

func (s *Server) worldFor(seed uint64) *adventure.World {
	s.mu.Lock()
	w := s.worlds[seed]
	s.mu.Unlock()
	if w == nil {
		w = adventure.Generate(s.world, seed)
		s.mu.Lock()
		if len(s.worlds) > 500 {
			clear(s.worlds)
		}
		s.worlds[seed] = w
		s.mu.Unlock()
	}
	return w
}

// Sweep drops idle games from memory. They are all in the store already.
func (s *Server) Sweep(idle time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range s.rooms {
		r.mu.Lock()
		if len(r.conns) == 0 && time.Since(r.used) > idle {
			r.gone = true
			delete(s.rooms, id)
		}
		r.mu.Unlock()
	}
	for c, i := range s.lobby {
		if time.Since(i.made) > 30*time.Minute {
			delete(s.lobby, c)
		}
	}
}
