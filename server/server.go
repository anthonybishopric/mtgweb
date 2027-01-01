// Package server is the persistent side of the game: it owns every game's
// state, checks every move against the rules, and hides what a player may not
// see. It never thinks for the computer opponent. That runs in the player's own
// browser and sends its moves here like anyone else, so a game costs the server
// next to nothing between moves.
package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"maps"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/find"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

type Server struct {
	store *store.Store
	cards *data.Cards
	world *adventure.Data
	pools map[string][]string // card names by exact colours
	pages fs.FS

	sets   map[string]*limited.Set
	cubes  map[string]*limited.Cube
	scored sync.Map // limited.Picked to *limited.Card

	mu       sync.Mutex
	rooms    map[string]*room
	lobbies  map[string]*lobby // by code, those that somebody has used here
	started  time.Time
	pods     map[string]*pod
	seen     map[string]time.Time // when players last did something, or had a page open that is connected
	quiet    chan struct{}        // held by a game that nobody watches
	users    map[string]*sync.Mutex
	worlds   map[uint64]*adventure.World
	lands    map[uint64]*adventure.World // brought from Forge, which are larger
	zipped   sync.Map
	names    *limited.Names
	finds    sync.Map        // what cardInfo.Find has answered
	barred   map[string]bool // cards that the adventure gives nobody by chance
	search   func() map[string][]*find.Card
	google   Google
	admin    string       // the address of whoever may see the admin page, or empty
	plane    *forge.Plane // Forge's own data for the adventure
	kit      *adventure.Kit
	things   map[string]bool // cards that only items have
	bringing sync.Mutex      // held while a world is made or a saved game is read
	uploads  chan struct{}   // as many saved games as may arrive or wait at once
	secure   bool
	base     string
}

type Options struct {
	Store  *store.Store
	Pages  fs.FS
	URL    string // where browsers find the server, such as https://example.com; empty to go by each request
	Google Google
	Admin  string // the e-mail address that opens /admin, once signed in with Google; empty for nobody
}

func New(o Options) (*Server, error) {
	s := &Server{store: o.Store, pages: o.Pages, secure: strings.HasPrefix(o.URL, "https:"), base: strings.TrimSuffix(o.URL, "/"), google: o.Google.withDefaults(), admin: strings.TrimSpace(o.Admin), cards: data.Load(), world: &adventure.Data{}, plane: forge.Open(data.Adventure(), "Shandalar"), pools: map[string][]string{},
		rooms: map[string]*room{}, lobbies: map[string]*lobby{}, started: time.Now(), pods: map[string]*pod{}, seen: map[string]time.Time{}, quiet: make(chan struct{}, 1), uploads: make(chan struct{}, 8), users: map[string]*sync.Mutex{}, worlds: map[uint64]*adventure.World{}, lands: map[uint64]*adventure.World{}}
	if err := json.Unmarshal(data.World, s.world); err != nil {
		return nil, err
	}
	s.cards.DB.Fault = func(err any, stack []byte) { log.Printf("error: the rules crashed: %v\n%s", err, stack) }
	s.sets = map[string]*limited.Set{}
	for _, x := range data.Sets() {
		s.sets[x.Code] = x
	}
	s.names = limited.NewNames(s.cards.Names)
	s.search = sync.OnceValue(s.searchables)
	if err := s.outfit(); err != nil {
		return nil, err
	}
	s.cubes = map[string]*limited.Cube{}
	for _, x := range data.Cubes() {
		s.cubes[x.Code] = x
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
	m.HandleFunc("GET /healthz", s.handleHealth)
	m.HandleFunc("GET /api/config", s.handleConfig)
	m.HandleFunc("POST /api/session", s.handleGuest)
	m.HandleFunc("POST /api/signout", s.handleSignOut)
	m.HandleFunc("GET /auth/google", s.handleGoogle)
	m.HandleFunc("GET /auth/google/callback", s.handleGoogleBack)
	m.HandleFunc("POST /api/name", s.user(s.handleName))
	m.HandleFunc("POST /api/account", s.user(s.handleAccount))
	m.HandleFunc("GET /api/me", s.user(s.handleMe))
	m.HandleFunc("GET /api/games", s.user(s.handleGames))
	m.HandleFunc("POST /api/game/{id}/cancel", s.user(s.handleCancel))
	m.HandleFunc("GET /api/waiting", s.user(s.handleWaiting))
	m.HandleFunc("GET /api/starters", s.user(s.handleStarters))
	m.HandleFunc("POST /api/faces", s.user(s.handleFaces))
	m.HandleFunc("POST /api/adventure/new", s.user(s.handleNew))
	m.HandleFunc("POST /api/adventure/bring", s.user(s.handleBring))
	m.HandleFunc("GET /api/adventure", s.user(s.handleAdventure))
	m.HandleFunc("GET /api/realm/{code}", s.user(s.handleRealm))
	m.HandleFunc("POST /api/adventure/realm", s.adventure(s.doRealm))
	m.HandleFunc("GET /api/adventures", s.user(s.handleShelf))
	m.HandleFunc("POST /api/adventures", s.user(s.handleTake))
	m.HandleFunc("POST /api/adventure/move", s.adventure(s.doMove))
	m.HandleFunc("POST /api/adventure/duel", s.adventure(s.doDuel))
	m.HandleFunc("POST /api/adventure/cards", s.adventure(s.doCards))
	m.HandleFunc("POST /api/adventure/stall", s.adventure(s.doStall))
	m.HandleFunc("POST /api/adventure/event", s.handleContest)
	m.HandleFunc("POST /api/adventure/deck", s.adventure(s.doDeck))
	m.HandleFunc("POST /api/adventure/items", s.adventure(s.doItems))
	m.HandleFunc("POST /api/adventure/dungeon", s.adventure(s.doDungeon))
	m.HandleFunc("POST /api/adventure/quests", s.adventure(s.doQuests))
	m.HandleFunc("POST /api/adventure/seen", s.adventure(func(a *acting, _ json.RawMessage) (any, error) { a.save.Reward = nil; return nil, nil }))
	m.HandleFunc("GET /api/sets", s.user(s.handleSets))
	m.HandleFunc("GET /api/cubes", s.user(s.handleCubes))
	m.HandleFunc("GET /api/decks", s.user(s.handleDecks))
	m.HandleFunc("GET /api/events", s.user(s.handleEvents))
	m.HandleFunc("POST /api/events", s.user(s.handleNewEvent))
	m.HandleFunc("GET /api/event/{id}", s.user(s.handleEvent))
	m.HandleFunc("POST /api/event/{id}/pick", s.event(s.doPick))
	m.HandleFunc("POST /api/event/{id}/deck", s.unready(s.event(s.doEventDeck)))
	m.HandleFunc("POST /api/event/{id}/play", s.event(s.doPlay))
	m.HandleFunc("POST /api/event/{id}/rival", s.event(s.doRival))
	m.HandleFunc("POST /api/event/{id}/seen", s.event(func(_ *store.Player, _ string, e *limited.Event, _ json.RawMessage) (any, error) {
		e.Fresh = false
		return nil, nil
	}))
	m.HandleFunc("POST /api/event/{id}/drop", s.event(s.doDrop))
	m.HandleFunc("GET /api/brews", s.user(s.handleBrews))
	m.HandleFunc("POST /api/brews", s.user(s.handleNewBrew))
	m.HandleFunc("GET /api/brew/{id}", s.user(s.handleBrew))
	m.HandleFunc("POST /api/brew/{id}", s.brew(s.doSaveBrew))
	m.HandleFunc("POST /api/brew/{id}/play", s.brew(s.doPlayBrew))
	m.HandleFunc("POST /api/brew/{id}/delete", s.user(s.handleDropBrew))
	m.HandleFunc("POST /api/cards", s.user(s.handleCards))
	m.HandleFunc("POST /api/sources", s.user(s.handleSources))
	m.HandleFunc("POST /api/lobby", s.user(s.handleNewLobby))
	m.HandleFunc("POST /api/lobby/{code}", s.user(s.handleLobby))
	m.HandleFunc("POST /api/lobby/{code}/enter", s.user(s.handleEnter))
	m.HandleFunc("POST /api/lobby/{code}/leave", s.user(s.handleQuitLobby))
	m.HandleFunc("POST /api/lobby/{code}/reopen", s.user(s.handleReopen))
	m.HandleFunc("POST /api/pod/{id}", s.user(s.handlePod))
	m.HandleFunc("GET /ws/pod/{id}", s.user(s.handlePodSocket))
	m.HandleFunc("GET /ws/lobby/{code}", s.user(s.handleLobbySocket))
	m.HandleFunc("GET /ws/game/{id}", s.user(s.handleSocket))
	m.HandleFunc("GET /ws/watch/{code}", s.user(s.handleWatch))
	m.HandleFunc("GET /ws/replay/{id}", s.user(s.handleReplay))
	m.HandleFunc("GET /api/replays", s.user(s.handleReplays))
	m.HandleFunc("POST /api/replays/{id}/keep", s.user(s.handleKeep))
	m.HandleFunc("GET /api/admin/log/{id}", s.user(s.adminLog))
	m.HandleFunc("GET /api/admin", s.onlyAdmin(s.adminLook))
	m.HandleFunc("GET /api/admin/player/{id}", s.onlyAdmin(s.adminLook))
	m.HandleFunc("GET /api/admin/event/{id}", s.onlyAdmin(s.adminDraft))
	m.HandleFunc("GET /api/admin/brew/{id}", s.onlyAdmin(s.adminBrew))
	m.HandleFunc("GET /", s.handlePage)
	version := s.version()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		// Card pictures come from Scryfall, and only the AI worker needs WebAssembly.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data: https://cards.scryfall.io; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("X-Version", version) // so that a page that stays open notices that it is old
		}
		m.ServeHTTP(w, r)
	})
}

// version stands for the files of the site as they were when the server started.
func (s *Server) version() string {
	sum := sha256.New()
	fs.WalkDir(s.pages, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(name) == ".png" {
			return nil
		}
		if f, err := s.pages.Open(name); err == nil {
			io.WriteString(sum, name)
			io.Copy(sum, f)
			f.Close()
		}
		return nil
	})
	return hex.EncodeToString(sum.Sum(nil)[:8])
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, done := context.WithTimeout(r.Context(), 3*time.Second)
	defer done()
	if err := s.store.Ping(ctx); err != nil {
		log.Printf("error: the database does not answer: %v", err)
		http.Error(w, "database", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	b, err := fs.ReadFile(s.pages, name)
	if top, _, _ := strings.Cut(name, "/"); err != nil && path.Ext(name) == "" && top != "api" && top != "auth" && top != "ws" {
		name = "index.html" // the page knows which screen the address stands for
		b, err = fs.ReadFile(s.pages, name)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if code, ok := strings.CutPrefix(path.Clean(r.URL.Path), "/friend/"); ok && name == "index.html" {
		b = s.invitation(b, code)
	} else if code, ok := strings.CutPrefix(path.Clean(r.URL.Path), "/world/"); ok && name == "index.html" {
		b = s.welcome(b, code)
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

func (s *Server) handleStarters(w http.ResponseWriter, r *http.Request, p *store.Player) {
	reply(w, map[string]any{"decks": s.world.Starters, "heroes": s.world.Heroes, "starts": s.kit.Starts}, nil)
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
		} else if s.things[n] {
			out[n] = face{s.cards.DB.Get(n).Face(), "R"}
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

// worldOf is the world that somebody's adventure is in.
func (s *Server) worldOf(player, shelf string, sv *adventure.Save) (*adventure.World, error) {
	if !sv.Own {
		return s.worldFor(sv.Seed), nil
	}
	s.mu.Lock()
	w := s.lands[sv.Seed]
	s.mu.Unlock()
	if w != nil {
		return w, nil
	}
	var b []byte
	var err error
	if shelf != "" {
		b, err = s.store.ShelvedLand(player, shelf)
	} else {
		b, err = s.store.Land(player)
	}
	if err != nil {
		return nil, err
	}
	if b, err = unpack(b); err != nil {
		return nil, err
	}
	w = &adventure.World{}
	if err := json.Unmarshal(b, w); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if len(s.lands) >= 40 {
		clear(s.lands)
	}
	s.lands[sv.Seed] = w
	s.mu.Unlock()
	return w, nil
}

func pack(b []byte) []byte {
	var z bytes.Buffer
	g := gzip.NewWriter(&z)
	g.Write(b)
	g.Close()
	return z.Bytes()
}

func unpack(b []byte) ([]byte, error) {
	g, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(g)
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

// saw notes that a player is around.
func (s *Server) saw(player string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[player] = time.Now()
}

// Sweep drops idle games from memory. They are all in the store already.
func (s *Server) Sweep(idle time.Duration) {
	s.sweepGames()
	s.sweepLobbies()
	s.sweepPods(idle)
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.seen, func(_ string, at time.Time) bool { return time.Since(at) > 2*grace })
	for id, r := range s.rooms {
		if !r.mu.TryLock() {
			continue // it is in use, and may want the lock of the server
		}
		if len(r.conns) == 0 && time.Since(r.used) > idle {
			r.leave() // those who watch connect again
			delete(s.rooms, id)
		}
		r.mu.Unlock()
	}
}
