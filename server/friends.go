package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Games between people: two to four of them sit in a lobby, choose decks, and say
// that they are ready. Lobbies are only kept in memory.

// The kinds of deck. Only those of the same kind play each other.
const (
	kindRegular   = "regular"   // drafted, of an adventure or a starter
	kindCommander = "commander" // constructed or a precon
	kindSixty     = "sixty"     // constructed or from a tournament, of 60 cards
	kindCube      = "cube"      // from a Commander cube
	kindDraft     = "draft"     // none yet: they draft together, see pod
)

// seatFor is a seat with the deck that a player names: a starter, "adventure"
// for that of their own, or "brew:", "precon:", "listed:" or "event:" and which one.
func (s *Server) seatFor(p *store.Player, name string) (seat engine.Seat, kind string, err error) {
	seat = engine.Seat{Name: p.Name}
	of, id, _ := strings.Cut(name, ":")
	switch {
	case of == "brew":
		b, err := s.loadBrew(id, p.ID)
		if err != nil {
			return seat, "", err
		}
		if err := b.Check(s.brewCard); err != nil {
			return seat, "", userError{err}
		}
		kind = kindCommander
		if b.Format == limited.Sixty {
			kind = kindSixty
		}
		seat.Deck, seat.Leads, seat.Life, seat.Art = b.Deck, b.Leads, b.Life(), pictures(b)
		return seat, kind, nil
	case (of == "precon" || of == "listed") && id != "":
		format := ""
		if kind = kindCommander; of == "listed" {
			format, kind = limited.Sixty, kindSixty
		}
		x := stock(format, id)
		if x == nil {
			return seat, "", fail("there is no such deck")
		}
		seat.Deck, seat.Leads, seat.Life = x.Deck, x.Leads, x.Life()
		return seat, kind, nil
	case of == "event":
		e, err := s.loadEvent(id, p.ID)
		if err != nil {
			return seat, "", err
		}
		me := e.Seats[0]
		if len(me.Deck) == 0 {
			return seat, "", fail("that draft has no deck yet")
		}
		kind = kindRegular
		if e.Format().Leads {
			kind = kindCube
		}
		seat.Deck, seat.Leads, seat.Life, seat.Art = me.Deck, me.Leads, e.Format().Life, e.Pictures(0, data.Pictures())
		return seat, kind, nil
	case name == "adventure":
		if p.Adventure == nil {
			return seat, "", fail("start an adventure first, or choose another deck")
		}
		var sv adventure.Save
		err := json.Unmarshal(p.Adventure, &sv)
		seat.Deck = sv.Deck
		return seat, kindRegular, err
	}
	if d, ok := s.world.Starters[name]; ok {
		seat.Deck = d
		return seat, kindRegular, nil
	}
	return seat, "", fail("no such deck")
}

const (
	// A stranger may take the seat of somebody who has been away for this long.
	// It is short because people open a link in one browser and move to another.
	holdSeat = time.Minute
	// Somebody who has been away for this long is not ready any more.
	holdReady = 5 * time.Minute
	// A lobby that nobody looks at is closed after this long.
	holdLobby = 3 * time.Hour
	// One for a long game stays open for longer.
	holdLong = 48 * time.Hour
)

// lobby is where people meet. Lock it before Server.mu and rooms, never after.
type lobby struct {
	code string

	mu      sync.Mutex
	kind    string       // of the decks
	long    bool         // see meta
	seats   [8]lobbySeat // of which there are fewer unless they draft, see room
	of      string       // the set or cube to draft
	pod     string       // the draft that they went to last
	game    string       // that they play now
	in      []string     // who does
	watches map[*watch]bool
	used    time.Time
}

type lobbySeat struct {
	player, name string // empty if nobody sits here
	avatar       string
	deck         string    // chosen when they said that they are ready, or empty
	left         time.Time // when they were last seen, if they are not here
}

// watch is a browser that shows a lobby.
type watch struct {
	player string
	poke   chan struct{} // something has changed
}

type lobbyView struct {
	T     string       `json:"t"` // lobby, or why there is none: full or gone
	Code  string       `json:"code,omitempty"`
	Kind  string       `json:"kind,omitempty"`
	Long  bool         `json:"long,omitempty"`
	You   int          `json:"you"`
	Seats []*seatState `json:"seats"` // nil where nobody sits
	Of    string       `json:"of,omitempty"`
	Pod   string       `json:"pod,omitempty"`
	Game  string       `json:"game,omitempty"`
	Busy  bool         `json:"busy,omitempty"` // the others play a game that this one is not in
}

type seatState struct {
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Here   bool   `json:"here"`
	Ready  bool   `json:"ready"`
}

const codeLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func (l *lobby) seat(player string) int {
	return slices.IndexFunc(l.seats[:], func(x lobbySeat) bool { return x.player == player })
}

// room is how many can sit here.
func (l *lobby) room() int {
	if l.kind == kindDraft {
		return len(l.seats)
	}
	return engine.MaxPlayers
}

// taken is the seats where somebody sits.
func (l *lobby) taken() (out []int) {
	for i, x := range l.seats {
		if x.player != "" {
			out = append(out, i)
		}
	}
	return
}

func (l *lobby) here(player string) bool {
	for w := range l.watches {
		if w.player == player {
			return true
		}
	}
	return false
}

func (l *lobby) ready(seat int) bool {
	x := l.seats[seat]
	return x.deck != "" && (l.here(x.player) || time.Since(x.left) < holdReady)
}

func (l *lobby) changed() {
	l.used = time.Now()
	for w := range l.watches {
		select {
		case w.poke <- struct{}{}:
		default: // it has not looked at the last change yet
		}
	}
}

func (l *lobby) view(player string) lobbyView {
	v := lobbyView{T: "lobby", Code: l.code, Kind: l.kind, Long: l.long, You: l.seat(player), Seats: make([]*seatState, l.room()), Of: l.of}
	if v.You < 0 {
		return lobbyView{T: "gone"}
	}
	if slices.Contains(l.in, player) {
		v.Game, v.Pod = l.game, l.pod
	} else {
		v.Busy = l.game != ""
	}
	for i, x := range l.seats[:l.room()] {
		if x.player != "" {
			v.Seats[i] = &seatState{Name: x.name, Avatar: x.avatar, Here: l.here(x.player), Ready: l.ready(i)}
		}
	}
	return v
}

// sit gives a player a seat, if there is one. The seat that they had stays theirs.
func (l *lobby) sit(p *store.Player) bool {
	i := l.seat(p.ID)
	if i < 0 {
		if i = l.seat(""); i >= l.room() {
			i = -1
		}
		if i < 0 && l.game == "" {
			i = slices.IndexFunc(l.seats[:l.room()], func(x lobbySeat) bool { return !l.here(x.player) && time.Since(x.left) > holdSeat })
		}
		if i < 0 {
			return false
		}
		l.seats[i] = lobbySeat{player: p.ID, left: time.Now()}
	}
	if !l.ready(i) {
		l.seats[i].deck = ""
	}
	l.seats[i].name, l.seats[i].avatar = p.Name, p.Avatar
	l.changed()
	return true
}

// lobbyOf finds the lobby that a player sits in.
func (s *Server) lobbyOf(player string) *lobby {
	for _, l := range s.allLobbies() {
		l.mu.Lock()
		in := l.seat(player) >= 0
		l.mu.Unlock()
		if in {
			return l
		}
	}
	return nil
}

func (s *Server) allLobbies() []*lobby {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Values(s.lobbies))
}

func (s *Server) lobby(code string) *lobby {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lobbies[strings.ToUpper(code)]
}

// sweepLobbies closes those that nobody has looked at for long.
func (s *Server) sweepLobbies() {
	for _, l := range s.allLobbies() {
		l.mu.Lock()
		hold := holdLobby
		if l.long {
			hold = holdLong
		}
		if len(l.watches) == 0 && time.Since(l.used) > hold {
			s.closeLobby(l)
		}
		l.mu.Unlock()
	}
}

// closeLobby takes a lobby, which is locked, off the list. Nobody can sit in it any more.
func (s *Server) closeLobby(l *lobby) {
	l.seats = [8]lobbySeat{}
	l.kind = ""
	s.mu.Lock()
	delete(s.lobbies, l.code)
	s.mu.Unlock()
}

// quitLobby gives up a player's seat.
func (s *Server) quitLobby(l *lobby, player string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := l.seat(player)
	if i < 0 {
		return
	}
	l.seats[i] = lobbySeat{}
	if len(l.taken()) == 0 {
		s.closeLobby(l)
	}
	l.changed()
}

// enter seats a player in a lobby, and takes them out of any other.
func (s *Server) enter(code string, p *store.Player) (*lobby, lobbyView) {
	l := s.lobby(code)
	if l == nil {
		return nil, lobbyView{T: "gone"}
	}
	l.mu.Lock()
	if l.kind == "" { // closed since
		l.mu.Unlock()
		return nil, lobbyView{T: "gone"}
	}
	ok := l.sit(p)
	v := l.view(p.ID)
	l.mu.Unlock()
	if !ok {
		return nil, lobbyView{T: "full"}
	}
	for _, o := range s.allLobbies() {
		if o != l {
			s.quitLobby(o, p.ID)
		}
	}
	return l, v
}

func goodKind(k string) bool {
	return k == kindRegular || k == kindCommander || k == kindSixty || k == kindCube || k == kindDraft
}

// handleNewLobby opens a lobby, or finds the one that the player sits in already.
func (s *Server) handleNewLobby(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Kind string
		Of   string
		Set  bool // also change the kind of a lobby that exists
	}
	err := read(w, r, &in)
	if err == nil && !goodKind(in.Kind) {
		err = fail("bad request")
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	defer s.lockUser(p.ID)()
	l := s.lobbyOf(p.ID)
	if l == nil {
		l = &lobby{kind: in.Kind, of: in.Of, watches: map[*watch]bool{}, used: time.Now()}
		for _, b := range newID(8)[:6] {
			l.code += string(codeLetters[int(b)%len(codeLetters)])
		}
		l.sit(p)
		s.mu.Lock()
		s.lobbies[l.code] = l
		s.mu.Unlock()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if in.Set {
		if in.Of == "" {
			in.Of = l.of
		}
		if err := l.set(in.Kind, in.Of, l.long); err != nil {
			reply(w, nil, err)
			return
		}
	}
	reply(w, l.view(p.ID), nil)
}

// set changes what is played, and whether at leisure. Nobody is ready for that yet.
func (l *lobby) set(kind, of string, long bool) error {
	if l.kind == kind && l.of == of && l.long == long || l.game != "" {
		return nil
	}
	if at := l.taken(); kind != kindDraft && len(at) > engine.MaxPlayers {
		return fail("a game is for four at most")
	} else if kind != kindDraft { // nobody may sit where there are no seats
		var here [8]lobbySeat
		for i, k := range at {
			here[i] = l.seats[k]
		}
		l.seats = here
	}
	l.kind, l.of, l.long = kind, of, long
	for i := range l.seats {
		l.seats[i].deck = ""
	}
	l.changed()
	return nil
}

func (s *Server) handleEnter(w http.ResponseWriter, r *http.Request, p *store.Player) {
	_, v := s.enter(r.PathValue("code"), p)
	reply(w, v, nil)
}

func (s *Server) handleQuitLobby(w http.ResponseWriter, r *http.Request, p *store.Player) {
	if l := s.lobby(r.PathValue("code")); l != nil {
		s.quitLobby(l, p.ID)
	}
	reply(w, nil, nil)
}

// handleLobby changes the kind of deck or of game, or says that a player is ready with a
// deck or, without one, not ready, or gives the seat of somebody who is away to others.
// The game starts when everybody is ready.
func (s *Server) handleLobby(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Kind  string
		Of    *string // the set or cube to draft
		Look  bool    // and change nothing
		Long  *bool
		Ready *struct{ Deck string }
		Free  *int
	}
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	l := s.lobby(r.PathValue("code"))
	if l == nil {
		reply(w, nil, fail("this lobby has closed"))
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	err := func() error {
		me := l.seat(p.ID)
		switch {
		case me < 0:
			return fail("you have no seat in this lobby")
		case in.Look:
			return nil
		case l.game != "":
			return fail("a game is still going")
		case in.Long != nil:
			return l.set(l.kind, l.of, *in.Long)
		case in.Of != nil:
			if s.cubes[*in.Of] == nil && (s.sets[*in.Of] == nil || !s.sets[*in.Of].Draftable()) {
				return fail("there is no such set")
			}
			return l.set(l.kind, *in.Of, l.long)
		case in.Free != nil:
			i := *in.Free
			if i < 0 || i >= len(l.seats) || l.seats[i].player == "" || i == me {
				return fail("bad request")
			}
			if l.here(l.seats[i].player) {
				return fail(l.seats[i].name + " is here")
			}
			l.seats[i] = lobbySeat{}
			l.changed()
			return nil
		case in.Ready == nil:
			if !goodKind(in.Kind) {
				return fail("bad request")
			}
			return l.set(in.Kind, l.of, l.long)
		}
		if l.kind == kindDraft {
			if in.Ready.Deck != "" && l.of == "" {
				return fail("choose what to draft")
			}
		} else if in.Ready.Deck != "" {
			if _, kind, err := s.seatFor(p, in.Ready.Deck); err != nil {
				return err
			} else if kind != l.kind {
				return fail("the kind of deck has changed, so choose another")
			}
		}
		l.seats[me].deck = in.Ready.Deck
		defer l.changed()
		if at := l.taken(); !slices.ContainsFunc(at, func(i int) bool { return !l.ready(i) }) && (len(at) > 1 || l.kind == kindDraft) {
			if l.kind == kindDraft {
				return s.startPod(l)
			}
			return s.startFriends(l)
		}
		return nil
	}()
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, l.view(p.ID), nil)
}

// startFriends starts the game of a lobby where everybody is ready.
func (s *Server) startFriends(l *lobby) error {
	var seats []engine.Seat
	m := meta{AI: -1, For: "friends", Long: l.long}
	var ref []string // the decks, and the lobby
	at := l.taken()
	for _, i := range at {
		x := l.seats[i]
		p, err := s.store.Player(x.player)
		if err != nil {
			return err
		}
		seat, kind, err := s.seatFor(p, x.deck) // which may have changed since
		if errors.As(err, &userError{}) || err == nil && kind != l.kind {
			l.seats[i].deck = ""
			return fail(x.name + "'s deck cannot be played any more, so they have to choose again")
		} else if err != nil {
			return err
		}
		seats = append(seats, seat)
		m.Player, ref = append(m.Player, x.player), append(ref, x.deck)
	}
	b, err := json.Marshal(append(ref, l.code))
	if err != nil {
		return err
	}
	m.Ref = string(b)
	id, err := s.newGame(m, seats)
	if err != nil {
		return err
	}
	l.game, l.pod, l.in = id, "", m.Player
	for n, i := range at {
		x := l.seats[i]
		l.seats[i].deck = ""
		var foes []string
		for _, s := range slices.Delete(slices.Clone(seats), n, n+1) {
			foes = append(foes, s.Name)
		}
		if err := s.withBrew(x.player, x.deck, func(b *limited.Brew) bool { b.Start(id, strings.Join(foes, ", "), n); return true }); err != nil {
			log.Printf("error: noting game %s with a deck: %v", id, err) // it can be played all the same
		}
	}
	return nil
}

// handleLobbySocket seats a player and shows them the lobby for as long as they look.
func (s *Server) handleLobbySocket(w http.ResponseWriter, r *http.Request, p *store.Player) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has replied
	}
	defer ws.CloseNow()
	say := func(ctx context.Context, v lobbyView) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		ctx, done := context.WithTimeout(ctx, patience)
		defer done()
		return ws.Write(ctx, websocket.MessageText, b)
	}
	l, v := s.enter(r.PathValue("code"), p)
	if l == nil {
		say(r.Context(), v)
		ws.Close(websocket.StatusNormalClosure, "")
		return
	}
	me := &watch{player: p.ID, poke: make(chan struct{}, 1)}
	l.mu.Lock()
	l.watches[me] = true
	l.changed()
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.watches, me)
		if i := l.seat(p.ID); i >= 0 && !l.here(p.ID) {
			l.seats[i].left = time.Now()
		}
		l.changed()
	}()
	ctx := ws.CloseRead(r.Context()) // browsers have nothing to say here
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-me.poke:
			l.mu.Lock()
			v := l.view(p.ID)
			l.mu.Unlock()
			if say(ctx, v) != nil {
				return
			}
			if v.T != "lobby" {
				ws.Close(websocket.StatusNormalClosure, "")
				return
			}
		case <-ping.C:
			pc, done := context.WithTimeout(ctx, patience)
			err := ws.Ping(pc)
			done()
			if err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// withBrew changes the brew that a deck's name stands for, if it does for one.
func (s *Server) withBrew(player, deck string, f func(*limited.Brew) bool) error {
	id, ok := strings.CutPrefix(deck, "brew:")
	if !ok {
		return nil
	}
	defer s.lockUser(player)()
	b, err := s.loadBrew(id, player)
	if errors.As(err, &userError{}) {
		return nil // it was deleted
	} else if err != nil || !f(b) {
		return err
	}
	return s.keepBrew(id, b)
}

// settleFriends notes the result of a finished game with the brews that played
// it, and lets its lobby start another.
func (s *Server) settleFriends(rm *room) error {
	var ref []string
	if err := json.Unmarshal([]byte(rm.meta.Ref), &ref); err != nil {
		return err
	}
	n := len(rm.meta.Player)
	if len(ref) != n+1 {
		return errors.New("bad reference " + rm.meta.Ref)
	}
	var errs []error
	for seat, d := range ref[:n] {
		errs = append(errs, s.withBrew(rm.meta.Player[seat], d, func(b *limited.Brew) bool { return b.Result(rm.id, rm.g.S.Winner) }))
	}
	if l := s.lobby(ref[n]); l != nil {
		go func() { // the room is locked now, and lobbies come first
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.game != rm.id {
				return
			}
			l.game, l.in = "", nil
			for i := range l.seats {
				l.seats[i].left = time.Now() // they were in the game until now
			}
			l.changed()
		}()
	}
	return errors.Join(errs...)
}
