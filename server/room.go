package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
)

// meta is the part of a game that is not rules: who plays, and what for.
type meta struct {
	// Player is who answers for each seat. In a duel against the computer both
	// seats belong to the same person, whose browser runs the AI for the second.
	Player [2]string `json:"player"`
	AI     int       `json:"ai"`            // the seat the computer plays, or -1
	For    string    `json:"for,omitempty"` // whom to tell the result, a key of purposes
	Ref    string    `json:"ref,omitempty"` // which of that purpose's things it belongs to
}

// purposes are the reasons a game is played for. Each is told the result once the
// game is over, perhaps more than once if the server stops at the wrong moment.
var purposes = map[string]func(*Server, *room) error{
	"adventure": (*Server).settleDuel,
	"event":     (*Server).settleMatch,
	"brew":      (*Server).settleBrew,
}

func (s *Server) settle(rm *room) {
	if f := purposes[rm.meta.For]; f != nil && rm.g.S.Over {
		if err := f(s, rm); err != nil {
			log.Printf("error: settling game %s: %v", rm.id, err)
		}
	}
}

// room is a game in memory with the browsers that are looking at it.
type room struct {
	id    string
	mu    sync.Mutex
	g     *engine.Game
	meta  meta
	rev   int // of the game in the store
	conns map[*conn]bool
	used  time.Time
	left  [2]time.Time // when the person in a seat was last seen, if they are not here
	asked time.Time    // when the decision that the game waits for came up
	gone  bool         // dropped from memory; look it up again
}

type conn struct {
	player string
	send   chan []byte
	known  [2]map[string]bool // card definitions this browser has, by seat
	cancel context.CancelFunc
}

func (s *Server) newGame(m meta, seats [2]engine.Seat) (string, error) {
	g := engine.NewGame(s.cards.DB, newSeed(), seats)
	b, err := g.Save()
	if err != nil {
		return "", err
	}
	mb, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	id := newID(9)
	return id, s.store.AddGame(id, mb, b, m.Player[:])
}

func (s *Server) room(id string) (*room, error) {
	s.mu.Lock()
	r := s.rooms[id]
	s.mu.Unlock()
	if r != nil {
		return r, nil
	}
	mb, b, rev, err := s.store.Game(id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	r = &room{id: id, rev: rev, conns: map[*conn]bool{}, used: now, left: [2]time.Time{now, now}, asked: now}
	if err := json.Unmarshal(mb, &r.meta); err != nil {
		return nil, err
	}
	if r.g, err = engine.Load(s.cards.DB, b); err != nil {
		if errors.Is(err, engine.ErrVersion) {
			s.store.EndGame(id)
		}
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.rooms[id]; old != nil { // somebody else was quicker
		return old, nil
	}
	s.rooms[id] = r
	return r, nil
}

type fromBrowser struct {
	T      string        `json:"t"` // answer, full, concede, claim, here
	Seat   int           `json:"seat"`
	Seq    int           `json:"seq"`
	Answer engine.Answer `json:"answer"`
	On     bool          `json:"on"`
}

type toBrowser struct {
	T     string       `json:"t"` // view, error, away, here, or gone if the game cannot be played on
	Seat  int          `json:"seat"`
	AI    bool         `json:"ai,omitempty"`
	View  *engine.View `json:"view,omitempty"`
	Error string       `json:"error,omitempty"`
	Left  *int64       `json:"left,omitempty"` // with away: milliseconds until the win can be claimed
}

// A browser is pinged every so often, and has some time to take each message.
var pingEvery, patience = 30 * time.Second, 15 * time.Second

var errGone = errors.New("this game no longer exists")

func (s *Server) handleSocket(w http.ResponseWriter, r *http.Request, p *store.Player) {
	rm, err := s.room(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		err = errGone
	}
	if errors.Is(err, engine.ErrVersion) || errors.Is(err, errGone) { // trying again will not help
		b, _ := json.Marshal(toBrowser{T: "gone", Error: err.Error()})
		if ws, err := websocket.Accept(w, r, nil); err == nil {
			ws.Write(r.Context(), websocket.MessageText, b)
			ws.Close(websocket.StatusNormalClosure, "")
		}
		return
	}
	if err != nil || rm.meta.Player[0] != p.ID && rm.meta.Player[1] != p.ID {
		http.NotFound(w, r)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return // Accept has replied
	}
	defer ws.CloseNow()
	ws.SetReadLimit(64 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := &conn{player: p.ID, send: make(chan []byte, 32), cancel: cancel, known: [2]map[string]bool{{}, {}}}

	for {
		rm.mu.Lock()
		if !rm.gone {
			break
		}
		rm.mu.Unlock()
		if rm, err = s.room(rm.id); err != nil {
			return
		}
	}
	rm.conns[c] = true
	s.settle(rm) // in case the server stopped before it could
	rm.show(c)
	rm.tellAway()
	rm.mu.Unlock()
	defer func() {
		rm.mu.Lock()
		delete(rm.conns, c)
		rm.used = time.Now()
		for seat, id := range rm.meta.Player {
			if id == p.ID && !rm.here(seat) {
				rm.left[seat] = rm.used
			}
		}
		rm.tellAway()
		rm.mu.Unlock()
	}()

	go func() {
		ping := time.NewTicker(pingEvery)
		defer ping.Stop()
		defer cancel()
		for {
			// The time starts when there is something to say, not before.
			say := func(f func(context.Context) error) error {
				wc, done := context.WithTimeout(ctx, patience)
				defer done()
				return f(wc)
			}
			var err error
			select {
			case b := <-c.send:
				err = say(func(wc context.Context) error { return ws.Write(wc, websocket.MessageText, b) })
			case <-ping.C:
				err = say(ws.Ping)
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m fromBrowser
		if json.Unmarshal(b, &m) != nil || m.Seat < 0 || m.Seat > 1 {
			return
		}
		if m.T == "here" { // it wants to know whether the connection still works
			c.push(toBrowser{T: "here"})
			continue
		}
		s.handleMove(rm, c, m)
	}
}

func (c *conn) push(m toBrowser) {
	b, err := json.Marshal(m)
	if err != nil {
		log.Printf("error: %v", err)
		return
	}
	select {
	case c.send <- b:
	default:
		c.cancel() // too far behind; it will reconnect and get the whole game
	}
}

// show sends a browser the seats it plays. The computer's seat is only sent when
// it has to decide something.
func (rm *room) show(c *conn) {
	for seat, p := range rm.meta.Player {
		ai := seat == rm.meta.AI
		if p != c.player || ai && (rm.g.D == nil || rm.g.D.Player != seat) {
			continue
		}
		c.push(toBrowser{T: "view", Seat: seat, AI: ai, View: rm.g.ViewFor(seat, c.known[seat])})
	}
}

// grace is how long somebody may be gone before the other player can claim the win.
const grace = 10 * time.Minute

// here reports whether the person in a seat is connected.
func (rm *room) here(seat int) bool {
	for c := range rm.conns {
		if c.player == rm.meta.Player[seat] {
			return true
		}
	}
	return false
}

// claim is how long a seat has to wait before it can claim the win. It cannot at
// all unless the game waits for another person who is not here. The time counts
// from when both became true, and starts again if the server does.
func (rm *room) claim(seat int) (time.Duration, bool) {
	if rm.meta.AI >= 0 || rm.g.S.Over || rm.g.D == nil || rm.g.D.Player == seat || rm.here(1-seat) {
		return 0, false
	}
	since := rm.left[1-seat]
	if rm.asked.After(since) {
		since = rm.asked
	}
	return max(0, grace-time.Since(since)), true
}

// tellAway tells everybody whether they wait for somebody who is not here.
func (rm *room) tellAway() {
	if rm.meta.AI >= 0 {
		return
	}
	for c := range rm.conns {
		for seat, p := range rm.meta.Player {
			if p != c.player {
				continue
			}
			m := toBrowser{T: "away", Seat: seat}
			if d, ok := rm.claim(seat); ok {
				ms := d.Milliseconds()
				m.Left = &ms
			}
			c.push(m)
		}
	}
}

func (s *Server) handleMove(rm *room, c *conn, m fromBrowser) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.used = time.Now()
	if rm.meta.Player[m.Seat] != c.player || rm.g.S.Over {
		return
	}
	switch m.T {
	case "answer":
		if rm.g.D == nil || rm.g.D.Player != m.Seat || rm.g.D.Seq != m.Seq {
			rm.show(c) // it answered something that has been answered; show it where things are
			return
		}
		if err := rm.g.Submit(m.Seat, m.Answer); err != nil && err != engine.ErrCanceled {
			c.push(toBrowser{T: "error", Seat: m.Seat, Error: err.Error()})
			rm.show(c)
			return
		}
		rm.asked = rm.used
	case "full":
		rm.g.SetFull(m.Seat, m.On)
	case "concede":
		rm.g.Concede(m.Seat)
	case "claim":
		if d, ok := rm.claim(m.Seat); !ok || d > 0 {
			c.push(toBrowser{T: "error", Seat: m.Seat, Error: "you cannot claim the win now"})
			rm.tellAway()
			return
		}
		rm.g.Abandon(1 - m.Seat)
	default:
		return
	}
	b, err := rm.g.Save()
	if err == nil {
		err = s.store.SaveGame(rm.id, rm.rev, b, rm.g.S.Over)
	}
	if err != nil {
		// What is in the store is what counts: everybody connects again and gets that.
		log.Printf("error: game %s was not saved: %v", rm.id, err)
		s.drop(rm)
		return
	}
	rm.rev++
	s.settle(rm)
	for x := range rm.conns {
		rm.show(x)
	}
	rm.tellAway()
}

// drop forgets a locked room and disconnects its browsers.
func (s *Server) drop(rm *room) {
	rm.gone = true
	for c := range rm.conns {
		c.cancel()
	}
	go func() { // the lock on all rooms comes before that on one
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.rooms[rm.id] == rm {
			delete(s.rooms, rm.id)
		}
	}()
}

// Close disconnects every browser, so that they turn to the server that takes over.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range s.rooms {
		r.mu.Lock()
		r.gone = true
		for c := range r.conns {
			c.cancel()
		}
		r.mu.Unlock()
		delete(s.rooms, id)
	}
}

// ---- games between people

type invite struct {
	host, name, deck string
	game             string
	made             time.Time
}

const codeLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Deck string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	if _, err := s.deckFor(p, in.Deck); err != nil {
		reply(w, nil, err)
		return
	}
	code := ""
	for _, b := range newID(8)[:6] {
		code += string(codeLetters[int(b)%len(codeLetters)])
	}
	s.mu.Lock()
	for c, i := range s.lobby {
		if i.host == p.ID && i.game == "" {
			delete(s.lobby, c)
		}
	}
	s.lobby[code] = &invite{host: p.ID, name: p.Name, deck: in.Deck, made: time.Now()}
	s.mu.Unlock()
	reply(w, map[string]string{"code": code}, nil)
}

func (s *Server) handleInviteState(w http.ResponseWriter, r *http.Request, p *store.Player) {
	s.mu.Lock()
	i := s.lobby[r.PathValue("code")]
	s.mu.Unlock()
	if i == nil || i.host != p.ID {
		reply(w, nil, fail("that invitation has expired"))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, map[string]string{"game": i.game}, nil)
}

func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Code, Deck string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	mine, err := s.deckFor(p, in.Deck)
	if err != nil {
		reply(w, nil, err)
		return
	}
	s.mu.Lock()
	i := s.lobby[strings.ToUpper(strings.TrimSpace(in.Code))]
	ok := i != nil && i.game == "" && i.host != p.ID
	if ok {
		i.game = "starting"
	}
	s.mu.Unlock()
	if !ok {
		reply(w, nil, fail("no open game has that code"))
		return
	}
	id, err := "", error(nil)
	host, err := s.store.Player(i.host)
	if err == nil {
		var theirs []string
		if theirs, err = s.deckFor(host, i.deck); err == nil {
			id, err = s.newGame(meta{Player: [2]string{i.host, p.ID}, AI: -1}, [2]engine.Seat{{Name: i.name, Deck: theirs}, {Name: p.Name, Deck: mine}})
		}
	}
	s.mu.Lock()
	i.game = id // empty again if it failed, so someone can retry
	s.mu.Unlock()
	reply(w, map[string]string{"game": id}, err)
}
