package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"slices"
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
	Player []string `json:"player"`
	AI     int      `json:"ai"`            // the seat the computer plays, or -1
	For    string   `json:"for,omitempty"` // whom to tell the result, a key of purposes
	Ref    string   `json:"ref,omitempty"` // which of that purpose's things it belongs to
	// Long is a game that people play when they have time, so nobody loses because they are away.
	Long bool `json:"long,omitempty"`
	// Friendly is a game in which the first mulligan is free even with one opponent.
	Friendly bool `json:"friendly,omitempty"`
	// Place is where the game is set: a set's code, "~" and the color of the land in an
	// adventure, or nothing.
	Place string `json:"place,omitempty"`
}

// purposes are the reasons a game is played for. Each is told the result once the
// game is over, perhaps more than once if the server stops at the wrong moment.
var purposes = map[string]func(*Server, *room) error{
	"adventure": (*Server).settleDuel,
	"event":     (*Server).settleMatch,
	"brew":      (*Server).settleBrew,
	"friends":   (*Server).settleFriends,
	"pod":       (*Server).settlePod,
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
	id       string
	mu       sync.Mutex
	g        *engine.Game
	meta     meta
	rev      int // of the game in the store
	conns    map[*conn]bool
	used     time.Time
	left     []time.Time   // when the person in a seat was last seen, if they are not here
	asked    time.Time     // when the decision that the game waits for came up
	gone     bool          // dropped from memory; look it up again
	taped    bool          // there is a log of it
	deserter bool          // somebody did not come back, which costs them more than this game
	shared   []string      // for each seat, the code of the link to watch from there, if there is one
	watchers map[*conn]int // those who watch, and from which seat
}

type conn struct {
	player string
	send   chan []byte
	known  []map[string]bool // card definitions this browser has, by seat
	cancel context.CancelFunc
	idle   bool // only watches, so it does not show that the player is around
}

func (s *Server) newGame(m meta, seats []engine.Seat) (string, error) {
	var options []func(*engine.State)
	if m.Friendly {
		options = append(options, engine.Friendly)
	}
	g := engine.NewGame(s.cards.DB, newSeed(), seats, options...)
	if err := g.Record(); err != nil {
		return "", err
	}
	b, err := g.Save()
	if err != nil {
		return "", err
	}
	tape, err := g.Tape.Pack()
	if err != nil {
		return "", err
	}
	mb, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	id := newID(9)
	return id, s.store.AddGame(id, mb, b, tape, m.Player)
}

func (s *Server) room(id string) (*room, error) {
	s.mu.Lock()
	r := s.rooms[id]
	s.mu.Unlock()
	if r != nil {
		return r, nil
	}
	mb, b, tape, rev, err := s.store.Game(id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	r = &room{id: id, rev: rev, conns: map[*conn]bool{}, watchers: map[*conn]int{}, used: now, asked: now}
	if err := json.Unmarshal(mb, &r.meta); err != nil {
		return nil, err
	}
	if r.g, err = engine.Load(s.cards.DB, b); err != nil {
		if errors.Is(err, engine.ErrVersion) {
			s.store.EndGame(id)
		}
		return nil, err
	}
	if tape != nil && !r.g.S.Over {
		if err := r.g.RecordOn(tape); err != nil {
			log.Printf("error: the log of game %s: %v", id, err)
		} else if len(r.g.Tape.Moves) < rev { // a server that keeps no logs has gone on with it
			r.g.Tape, tape = nil, nil
		}
	}
	r.taped = tape != nil
	r.left = slices.Repeat([]time.Time{now}, len(r.meta.Player))
	if r.shared, err = s.store.Shares(id, len(r.meta.Player)); err != nil {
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
	T      string        `json:"t"` // answer, full, concede, claim, share, here, or go in a replay
	Seat   int           `json:"seat"`
	Seq    int           `json:"seq"`
	Answer engine.Answer `json:"answer"`
	On     bool          `json:"on"`
}

type toBrowser struct {
	T     string       `json:"t"` // faces, view, error, away, shared, replay, here, or gone if the game cannot be played on
	Seat  int          `json:"seat"`
	AI    bool         `json:"ai,omitempty"`
	View  *engine.View `json:"view,omitempty"`
	Error string       `json:"error,omitempty"`
	Faces []string     `json:"faces,omitempty"` // the avatars of all seats; empty for the computer
	Scene *scene       `json:"scene,omitempty"` // with faces: what lies behind the board
	Slow  bool         `json:"slow,omitempty"`  // with faces: this person wants slow animations
	Long  bool         `json:"long,omitempty"`  // with away: the game waits for somebody who is not here, for as long as it takes
	Clock bool         `json:"clock,omitempty"` // with away: the others can go on without somebody who is away too long
	Left  *int64       `json:"left,omitempty"`  // with away: milliseconds until one can go on without them
	Code  string       `json:"code,omitempty"`  // with shared: of the link with which others can watch from this seat
	Watch []int        `json:"watch,omitempty"` // with shared: how many watch from each seat
	Taped bool         `json:"taped,omitempty"` // with faces: the game can be watched again once it is over
	// For a replay: what moves there are and whether every side can be seen; and with
	// a view, how many moves have been made, whether it does not follow on the one
	// before, and whether it has strayed from how it was.
	Moves []replayMove `json:"moves,omitempty"`
	Open  bool         `json:"open,omitempty"`
	Kept  bool         `json:"kept,omitempty"` // the player keeps this replay
	At    *int         `json:"at,omitempty"`
	Jump  bool         `json:"jump,omitempty"`
	Stray bool         `json:"stray,omitempty"`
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
		refuse(w, r, err)
		return
	}
	if err != nil || !slices.Contains(rm.meta.Player, p.ID) {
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
	faces := s.faces(rm.meta)
	c := newConn(p.ID, len(rm.meta.Player), cancel)
	if rm = s.lockRoom(rm); rm == nil { // it was canceled just now
		b, _ := json.Marshal(toBrowser{T: "gone", Error: errGone.Error()})
		ws.Write(ctx, websocket.MessageText, b)
		ws.Close(websocket.StatusNormalClosure, "")
		return
	}
	rm.conns[c] = true
	s.settle(rm) // in case the server stopped before it could
	c.push(toBrowser{T: "faces", Faces: faces, Scene: sceneOf(rm.id, rm.meta), Slow: p.Speed == "slow", Taped: rm.taped})
	rm.show(c)
	rm.tellAway()
	rm.tellShared(c)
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

	go s.tell(ctx, ws, c)
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m fromBrowser
		if json.Unmarshal(b, &m) != nil || m.Seat < 0 || m.Seat >= len(rm.meta.Player) {
			return
		}
		if m.T == "here" { // it wants to know whether the connection still works
			c.push(toBrowser{T: "here"})
			continue
		}
		s.handleMove(rm, c, m)
	}
}

// tell sends a browser what there is to say, until the connection breaks.
func (s *Server) tell(ctx context.Context, ws *websocket.Conn, c *conn) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	defer c.cancel()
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
			if !c.idle {
				s.saw(c.player)
			}
			err = say(ws.Ping)
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}

// refuse tells a browser that trying again will not help.
func refuse(w http.ResponseWriter, r *http.Request, why error) {
	b, _ := json.Marshal(toBrowser{T: "gone", Error: why.Error()})
	if ws, err := websocket.Accept(w, r, nil); err == nil {
		ws.Write(r.Context(), websocket.MessageText, b)
		ws.Close(websocket.StatusNormalClosure, "")
	}
}

func newConn(player string, seats int, cancel context.CancelFunc) *conn {
	c := &conn{player: player, send: make(chan []byte, 32), cancel: cancel}
	for range seats {
		c.known = append(c.known, map[string]bool{})
	}
	return c
}

// faces are the avatars of all seats.
func (s *Server) faces(m meta) []string {
	out := make([]string, len(m.Player))
	for i, id := range m.Player {
		if i != m.AI {
			if x, err := s.store.Player(id); err == nil {
				out[i] = x.Avatar
			}
		}
	}
	return out
}

// lockRoom locks a room, or the one that has taken its place, or returns nil.
func (s *Server) lockRoom(rm *room) *room {
	for {
		rm.mu.Lock()
		if !rm.gone {
			return rm
		}
		rm.mu.Unlock()
		var err error
		if rm, err = s.room(rm.id); err != nil {
			return nil
		}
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
		v := rm.g.ViewFor(seat, c.known[seat])
		if !ai && v.Decision != nil {
			v.Beside = rm.g.Beside()
		}
		c.push(toBrowser{T: "view", Seat: seat, AI: ai, View: v})
	}
}

// grace is how long somebody may be gone before the others can go on without them, which wins the
// game if there is only one other.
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

// deserted reports whether a seat waits for another person who is not here.
func (rm *room) deserted(seat int) bool {
	return rm.meta.AI < 0 && !rm.g.S.Over && !rm.g.S.Players[seat].Out && rm.g.D != nil && rm.g.D.Player != seat && !rm.here(rm.g.D.Player)
}

// claim is how long a seat has to wait before it can go on without the person that
// the game waits for. It cannot at all unless they are not here. The time counts
// from when both became true, and starts again if the server does.
func (rm *room) claim(seat int) (time.Duration, bool) {
	if rm.meta.Long || !rm.deserted(seat) {
		return 0, false
	}
	since := rm.left[rm.g.D.Player]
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
			m := toBrowser{T: "away", Seat: seat, Long: rm.meta.Long && rm.deserted(seat), Clock: !rm.meta.Long}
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
	before := rm.used
	rm.used = time.Now()
	if rm.gone || rm.meta.Player[m.Seat] != c.player {
		return
	}
	if m.T == "share" { // which can be ended after the game too
		if err := s.share(rm, m.Seat, m.On && !rm.g.S.Over); err != nil {
			log.Printf("error: sharing game %s: %v", rm.id, err)
			c.push(toBrowser{T: "error", Seat: m.Seat, Error: "that did not work, please try again"})
		}
		rm.tellShared(nil)
		return
	}
	if rm.g.S.Over {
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
		if rm.g.S.Players[m.Seat].Out {
			return
		}
		rm.g.Concede(m.Seat)
		rm.asked = rm.used
	case "claim":
		if d, ok := rm.claim(m.Seat); !ok || d > 0 {
			c.push(toBrowser{T: "error", Seat: m.Seat, Error: "you cannot do that now"})
			rm.tellAway()
			return
		}
		rm.g.Abandon(rm.g.D.Player)
		rm.deserter = true
		rm.asked = rm.used
	default:
		return
	}
	b, err := rm.g.Save()
	var tape []byte
	if t := rm.g.Tape; t != nil && err == nil {
		t.Moves[len(t.Moves)-1].After = int(rm.used.Sub(before).Seconds())
		tape, err = t.Pack()
	}
	if err == nil {
		err = s.store.SaveGame(rm.id, rm.rev, b, tape, rm.g.S.Over)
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
	for x, seat := range rm.watchers {
		rm.showWatcher(x, seat)
	}
	rm.tellAway()
}

// leave disconnects everybody, who will connect again to the room that takes its place.
func (rm *room) leave() {
	rm.gone = true
	for c := range rm.conns {
		c.cancel()
	}
	for c := range rm.watchers {
		c.cancel()
	}
}

// drop forgets a locked room and disconnects its browsers.
func (s *Server) drop(rm *room) {
	rm.leave()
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
	s.closeLobbies()
	s.mu.Lock()
	rooms, pods := slices.Collect(maps.Values(s.rooms)), slices.Collect(maps.Values(s.pods))
	clear(s.rooms)
	s.mu.Unlock()
	for _, r := range rooms { // each may want the lock of the server before it lets go of its own
		r.mu.Lock()
		r.leave()
		r.mu.Unlock()
	}
	for _, x := range pods {
		x.mu.Lock()
		s.dropPod(x)
		x.mu.Unlock()
	}
}
