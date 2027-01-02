package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Games between people: two to four of them sit in a lobby, choose decks, and say that
// they are ready. What is in the store is what counts, so that a lobby outlives the
// server; only who looks at it is kept in memory.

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
		seat.Deck, seat.Leads, seat.Life, seat.Art = me.Deck, me.Leads, e.Format().Life, eventPictures(e, 0)
		return seat, kind, nil
	case name == "adventure":
		if p.Adventure == nil {
			return seat, "", fail("start an adventure first, or choose another deck")
		}
		var sv adventure.Save
		if err := json.Unmarshal(p.Adventure, &sv); err != nil {
			return seat, "", err
		}
		if err := sv.Ready(s.kit); err != nil {
			return seat, "", userError{err}
		}
		seat.Deck = sv.Deck
		if sv.Commander() {
			seat.Leads, seat.Life = sv.Leads, 40
			return seat, kindCommander, nil
		}
		return seat, kindRegular, nil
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
	// Somebody who has been away for this long is not ready any more, unless it is for a long game.
	holdReady = 5 * time.Minute
	// A lobby that nobody looks at is closed after this long.
	holdLobby = 3 * time.Hour
	// One for a long game stays open for longer, and so does the way to a draft. The link of a closed lobby opens it again for as long.
	holdLong = 14 * 24 * time.Hour
)

// lobby is where people meet. Use it in withLobby, and before Server.mu and rooms, never after.
type lobby struct {
	code string
	rev  int // of what was read from the store, or -1

	mu       sync.Mutex
	kind     string       // of the decks
	long     bool         // see meta
	friendly bool         // likewise
	seats    [8]lobbySeat // of which there are fewer unless they draft, see room
	of       string       // the set or cube to draft
	event    string       // the id that the draft gets, if it is an event at an inn
	host     string       // and who has paid for that
	realm    string       // the shared world whose players can join it for a fee and prizes of their own
	inn      string       // where it is held
	sealed   bool
	pod      string   // the draft that they went to last
	game     string   // that they play now
	in       []string // who does
	watches  map[*watch]bool
	used     time.Time
	shut     *shutting // it is closed, and for now only waits to be opened again
}

// shutting is how a lobby was closed, and who sat in it.
type shutting struct {
	At    time.Time   `json:"at"`
	By    string      `json:"by"` // their id, or "" if nobody came back for too long
	Seats []savedSeat `json:"seats"`
}

func (x *shutting) sat(player string) bool {
	return slices.ContainsFunc(x.Seats, func(y savedSeat) bool { return y.Player == player })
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
	cancel context.CancelFunc
}

type lobbyView struct {
	T        string       `json:"t"` // lobby, or why there is none: full, gone, draft for those who went to it, or started for others
	Title    string       `json:"title,omitempty"`
	In       []string     `json:"in,omitempty"` // who went to the draft that has started
	Code     string       `json:"code,omitempty"`
	Kind     string       `json:"kind,omitempty"`
	Long     bool         `json:"long,omitempty"`
	Friendly bool         `json:"friendly,omitempty"`
	You      int          `json:"you"`
	Seats    []*seatState `json:"seats"` // nil where nobody sits
	Of       string       `json:"of,omitempty"`
	Inn      bool         `json:"inn,omitempty"` // an event of an adventure, so it cannot be changed
	Sealed   bool         `json:"sealed,omitempty"`
	Pod      string       `json:"pod,omitempty"`
	Game     string       `json:"game,omitempty"`
	Again    bool         `json:"again,omitempty"` // with gone: it can be opened again
	Mine     bool         `json:"mine,omitempty"`  // and it was this player who closed it
	By       string       `json:"by,omitempty"`    // and who closed it, if it was somebody else
	Busy     bool         `json:"busy,omitempty"`  // the others play a game that this one is not in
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
	return x.deck != "" && (l.long || l.here(x.player) || time.Since(x.left) < holdReady)
}

func (l *lobby) changed() {
	l.used = time.Now()
	l.poke()
}

func (l *lobby) poke() {
	for w := range l.watches {
		select {
		case w.poke <- struct{}{}:
		default: // it has not looked at the last change yet
		}
	}
}

// sent reports whether everybody has gone to a draft. The lobby then only shows
// them the way there when they open its link again, and they can sit in others.
func (l *lobby) sent() bool { return l.pod != "" && len(l.taken()) == 0 }

func (l *lobby) view(player string) lobbyView {
	if l.sent() {
		if slices.Contains(l.in, player) {
			return lobbyView{T: "draft", Pod: l.pod}
		}
		return lobbyView{T: "started", Kind: l.kind, Of: l.of, Long: l.long, Sealed: l.sealed}
	}
	v := lobbyView{T: "lobby", Code: l.code, Kind: l.kind, Long: l.long, Friendly: l.friendly, You: l.seat(player), Seats: make([]*seatState, l.room()), Of: l.of, Inn: l.event != "", Sealed: l.sealed}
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
		if i < 0 && l.game == "" && !l.long { // where people may be away for days, but see handleLobby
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

// savedLobby is a lobby in the store.
type savedLobby struct {
	Kind     string      `json:"kind"`
	Long     bool        `json:"long,omitempty"`
	Friendly bool        `json:"friendly,omitempty"`
	Of       string      `json:"of,omitempty"`
	Event    string      `json:"event,omitempty"`
	Host     string      `json:"host,omitempty"`
	Realm    string      `json:"realm,omitempty"`
	Inn      string      `json:"inn,omitempty"`
	Sealed   bool        `json:"sealed,omitempty"`
	Pod      string      `json:"pod,omitempty"`
	Game     string      `json:"game,omitempty"`
	In       []string    `json:"in,omitempty"`
	Used     time.Time   `json:"used"`
	Seats    []savedSeat `json:"seats"`
	Shut     *shutting   `json:"shut,omitempty"`
}

// sent is as for a lobby.
func (l *savedLobby) sent() bool {
	return l.Pod != "" && !slices.ContainsFunc(l.Seats, func(x savedSeat) bool { return x.Player != "" })
}

type savedSeat struct {
	Player string    `json:"player,omitempty"`
	Name   string    `json:"name,omitempty"`
	Avatar string    `json:"avatar,omitempty"`
	Deck   string    `json:"deck,omitempty"`
	Left   time.Time `json:"left,omitzero"`
	Here   bool      `json:"here,omitempty"` // when it was saved
}

// saved are the seats as they go to the store.
func (l *lobby) saved() (out []savedSeat) {
	for _, x := range l.seats {
		out = append(out, savedSeat{x.player, x.name, x.avatar, x.deck, x.left, x.player != "" && l.here(x.player)})
	}
	return
}

func (l *lobby) save() ([]byte, error) {
	v := savedLobby{Kind: l.kind, Long: l.long, Friendly: l.friendly, Of: l.of, Event: l.event, Host: l.host, Realm: l.realm, Inn: l.inn, Sealed: l.sealed, Pod: l.pod, Game: l.game, In: l.in, Used: l.used, Seats: l.saved(), Shut: l.shut}
	return json.Marshal(v)
}

// load takes over what is in the store. Those who were here when the last server
// stopped, without a chance to say so, count as here until this one started.
func (l *lobby) load(b []byte, started time.Time) error {
	var v savedLobby
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	l.kind, l.long, l.friendly, l.of, l.pod, l.game, l.in, l.used = v.Kind, v.Long, v.Friendly, v.Of, v.Pod, v.Game, v.In, v.Used
	l.event, l.host, l.realm, l.inn, l.sealed, l.shut = v.Event, v.Host, v.Realm, v.Inn, v.Sealed, v.Shut
	l.seats = [8]lobbySeat{}
	for i, x := range v.Seats[:min(len(v.Seats), len(l.seats))] {
		if x.Here && x.Left.Before(started) {
			x.Left = started
		}
		l.seats[i] = lobbySeat{x.Player, x.Name, x.Avatar, x.Deck, x.Left}
	}
	return nil
}

var errClosed = fail("this lobby has closed")

// withLobby runs f on a lobby, which is locked and as it is in the store, and saves
// what f changes, even if it fails. It may run f again if another server, which this
// one takes over from, was quicker.
func (s *Server) withLobby(code string, f func(l *lobby) error) (err error) {
	return s.withAnyLobby(code, func(l *lobby) error {
		if l.shut != nil {
			return errClosed
		}
		return f(l)
	})
}

// withAnyLobby does so even if somebody has closed it and it can be opened again.
func (s *Server) withAnyLobby(code string, f func(l *lobby) error) (err error) {
	code = strings.ToUpper(code)
	for range 4 {
		s.mu.Lock()
		l := s.lobbies[code]
		if l == nil {
			l = &lobby{code: code, rev: -1, watches: map[*watch]bool{}}
			s.lobbies[code] = l
		}
		s.mu.Unlock()
		if err = s.inLobby(l, f); !errors.Is(err, store.ErrStale) {
			return err
		}
	}
	return err
}

func (s *Server) inLobby(l *lobby, f func(l *lobby) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, err := s.store.Lobby(l.code)
	if err == store.ErrNotFound {
		l.close()
		s.forgetLobby(l)
		return errClosed
	} else if err != nil {
		return err
	}
	ended := false
	if x.Rev != l.rev {
		if err := l.load(x.Data, s.started); err != nil {
			return err
		}
		l.rev = x.Rev
		l.poke()
		if l.game != "" { // the server may have stopped before it could tell the lobby that this is over
			if ended, err = s.store.GameOver(l.game); err != nil {
				l.rev = -1
				return err
			} else if ended {
				l.gameOver()
			}
		}
	}
	before, err := l.save()
	if err != nil {
		return err
	}
	game, pod := l.game, l.pod
	failed := f(l)
	if l.shut != nil {
		defer s.forgetLobby(l)
	}
	if l.kind == "" {
		if err := s.store.DropLobby(l.code); err != nil {
			l.rev = -1
			return err
		}
		s.forgetLobby(l)
		return failed
	}
	after, err := l.save()
	if err != nil {
		return err
	}
	if !ended && string(before) == string(after) {
		return failed
	}
	if err := s.store.SaveLobby(l.code, l.rev, after); err != nil {
		started := l.game != game && l.game != "" || l.pod != pod && l.pod != ""
		l.rev = -1 // read it again
		l.poke()
		if started && err == store.ErrStale { // and do not start another
			return fail("somebody was quicker, so try again")
		}
		return err
	}
	l.rev++
	return failed
}

func (s *Server) forgetLobby(l *lobby) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lobbies[l.code] == l {
		delete(s.lobbies, l.code)
	}
}

// close ends a lobby. Nobody can sit in it any more.
func (l *lobby) close() {
	l.seats = [8]lobbySeat{}
	l.kind = ""
	l.poke()
}

// closeBy ends a lobby because a player wants that, or, with "", because nobody came back. Whoever has
// its link can open it again for a while, unless it has become a draft or is for an event at an inn,
// whose guests get back what they paid.
func (l *lobby) closeBy(player string) {
	if l.event != "" || l.pod != "" {
		l.close()
		return
	}
	l.shut = &shutting{time.Now(), player, l.saved()}
	l.seats = [8]lobbySeat{}
	l.poke()
}

// gone says that a lobby is closed, and whether the player can open it again.
func (s *Server) gone(code, player string) lobbyView {
	v := lobbyView{T: "gone"}
	var l savedLobby
	x, err := s.store.Lobby(strings.ToUpper(code))
	if err != nil || json.Unmarshal(x.Data, &l) != nil || l.Shut == nil || l.Shut.over() {
		return v
	}
	v.Again, v.Mine, v.Title, v.By = true, l.Shut.By == player, s.lobbyTitle(l.Kind, l.Of, l.Long, l.Sealed), l.Shut.by(player)
	return v
}

// over says that it was closed too long ago to be opened again.
func (x *shutting) over() bool { return time.Since(x.At) > holdLong }

// by is the name of who closed it, if that is not the player themselves.
func (x *shutting) by(player string) string {
	if i := slices.IndexFunc(x.Seats, func(y savedSeat) bool { return y.Player == x.By }); i >= 0 && x.By != player {
		return x.Seats[i].Name
	}
	return ""
}

// handleReopen opens a closed lobby again for one who has its link. If they sat in it, the others
// have their seats too. Nobody is ready.
func (s *Server) handleReopen(w http.ResponseWriter, r *http.Request, p *store.Player) {
	reply(w, nil, func() error {
		return s.withAnyLobby(r.PathValue("code"), func(l *lobby) error {
			if l.shut == nil {
				return nil // somebody was quicker
			}
			if l.shut.over() {
				return fail("this lobby was closed too long ago to be reopened")
			}
			back := l.shut.sat(p.ID)
			for i, y := range l.shut.Seats[:min(len(l.shut.Seats), len(l.seats))] {
				if back && y.Player != "" {
					l.seats[i] = lobbySeat{player: y.Player, name: y.Name, avatar: y.Avatar, left: time.Now()}
				}
			}
			l.shut = nil
			if l.game != "" { // which may have ended or been canceled meanwhile
				if over, err := s.store.GameOver(l.game); err != nil {
					return err
				} else if over {
					l.gameOver()
				}
			}
			l.changed()
			return nil
		})
	}())
}

// gameOver lets a lobby start another game.
func (l *lobby) gameOver() {
	l.game, l.in = "", nil
	for i := range l.seats {
		if l.seats[i].player != "" {
			l.seats[i].left = time.Now() // they were in the game until now
		}
	}
	l.changed()
}

// seated is a lobby that a player sits in, as it is in the store.
type seated struct {
	code string
	savedLobby
	at int
}

// booked reports whether a player keeps this seat while they go to other lobbies:
// one where they said that they are ready for a long game.
func (l *seated) booked() bool { return l.Long && l.Game == "" && l.Seats[l.at].Deck != "" }

// lobbiesOf finds the lobbies that a player sits in.
func (s *Server) lobbiesOf(player string) (out []seated, err error) {
	all, err := s.store.Lobbies()
	for _, x := range all {
		l := seated{code: x.Code}
		if json.Unmarshal(x.Data, &l.savedLobby) != nil {
			continue
		}
		if l.at = slices.IndexFunc(l.Seats, func(y savedSeat) bool { return y.Player == player }); l.at >= 0 {
			out = append(out, l)
		}
	}
	return out, err
}

// sweepLobbies closes those that nobody has looked at for long.
func (s *Server) sweepLobbies() {
	all, err := s.store.Lobbies()
	if err != nil {
		log.Printf("error: looking for old lobbies: %v", err)
		return
	}
	stored := map[string]bool{}
	for _, x := range all {
		stored[x.Code] = true
		var v savedLobby
		if err := json.Unmarshal(x.Data, &v); err != nil {
			log.Printf("error: lobby %s: %v", x.Code, err)
			continue
		}
		if v.Shut != nil {
			if !v.Shut.over() {
				continue
			}
			if err := s.withAnyLobby(x.Code, func(l *lobby) error {
				if l.shut != nil {
					l.close()
				}
				return nil
			}); err != nil && err != errClosed {
				log.Printf("error: dropping lobby %s: %v", x.Code, err)
			}
			continue
		}
		hold := holdLobby
		if v.Long || v.sent() {
			hold = holdLong
		}
		looked := slices.ContainsFunc(v.Seats, func(y savedSeat) bool { return y.Here }) // perhaps at another server until now
		if time.Since(v.Used) <= hold || looked && time.Since(s.started) <= hold {
			continue
		}
		if err := s.withLobby(x.Code, func(l *lobby) error {
			if len(l.watches) == 0 && time.Since(l.used) > hold {
				l.closeBy("")
			}
			return nil
		}); err != nil && err != errClosed {
			log.Printf("error: closing lobby %s: %v", x.Code, err)
		}
	}
	s.mu.Lock()
	known := slices.Collect(maps.Keys(s.lobbies))
	s.mu.Unlock()
	for _, code := range known {
		if !stored[code] {
			s.withLobby(code, func(*lobby) error { return nil }) // which forgets it if it is gone
		}
	}
}

// closeLobbies disconnects everybody, noting that they were here until now.
func (s *Server) closeLobbies() {
	s.mu.Lock()
	all := slices.Collect(maps.Values(s.lobbies))
	s.mu.Unlock()
	for _, l := range all {
		l.mu.Lock()
		gone := l.watches
		l.watches = map[*watch]bool{}
		l.mu.Unlock()
		if len(gone) > 0 {
			if err := s.withLobby(l.code, func(l *lobby) error {
				for w := range gone {
					if i := l.seat(w.player); i >= 0 {
						l.seats[i].left = time.Now()
					}
				}
				l.changed()
				return nil
			}); err != nil && err != errClosed {
				log.Printf("error: lobby %s: %v", l.code, err)
			}
		}
		for w := range gone {
			w.cancel()
		}
	}
}

// quitLobby gives up a player's seat.
func (s *Server) quitLobby(code, player string) error {
	err := s.withLobby(code, func(l *lobby) error {
		i := l.seat(player)
		if i < 0 {
			return nil
		}
		if len(l.taken()) == 1 {
			l.closeBy(player)
			return nil
		}
		l.seats[i] = lobbySeat{}
		l.changed()
		return nil
	})
	if err == errClosed {
		return nil
	}
	return err
}

// enter seats a player in a lobby. They keep their seats in others, where they are not ready any more
// unless it is for a long game, so that no game starts while they are elsewhere.
func (s *Server) enter(code string, p *store.Player) (v lobbyView, err error) {
	ok := false
	var in []string
	err = s.withLobby(code, func(l *lobby) error {
		if ok = l.sent() || l.sit(p); l.sent() {
			in = l.in
		}
		v = l.view(p.ID)
		return nil
	})
	if err == errClosed {
		return s.gone(code, p.ID), nil
	} else if err != nil {
		return v, err
	}
	if !ok {
		return lobbyView{T: "full"}, nil
	} else if v.T != "lobby" {
		if v.T == "started" {
			v.Title = s.lobbyTitle(v.Kind, v.Of, v.Long, v.Sealed)
			for _, id := range in {
				if q, err := s.store.Player(id); err == nil {
					v.In = append(v.In, q.Name)
				}
			}
		}
		return v, nil
	}
	v = s.titled(v)
	others, err := s.lobbiesOf(p.ID)
	for _, o := range others {
		if o.code == v.Code || o.booked() {
			continue
		}
		if o.Seats[o.at].Deck != "" {
			e := s.withLobby(o.code, func(l *lobby) error {
				if i := l.seat(p.ID); i >= 0 && !l.long {
					l.seats[i].deck = ""
					l.poke()
				}
				return nil
			})
			if e != errClosed {
				err = errors.Join(err, e)
			}
		}
	}
	return v, err
}

func goodKind(k string) bool {
	return k == kindRegular || k == kindCommander || k == kindSixty || k == kindCube || k == kindDraft
}

// handleNewLobby opens a lobby, or finds one for the same that the player sits in already.
func (s *Server) handleNewLobby(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Kind string
		Of   string
		Set  bool // exactly this kind, and not just any for a game or for a draft
	}
	err := read(w, r, &in)
	if err == nil && !goodKind(in.Kind) {
		err = fail("bad request")
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	// Not the lock of the player, which comes after that of a lobby.
	defer s.lockUser("lobby " + p.ID)()
	var v lobbyView
	mine, err := s.lobbiesOf(p.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	for _, m := range mine {
		if m.booked() || m.Event != "" || in.Set && m.Kind != in.Kind || (m.Kind == kindDraft) != (in.Kind == kindDraft) {
			continue
		}
		err := s.withLobby(m.code, func(l *lobby) error {
			if l.seat(p.ID) < 0 {
				return errClosed // to them
			}
			v = s.titled(l.view(p.ID))
			return nil
		})
		if err != errClosed {
			reply(w, v, err)
			return
		}
	}
	l := &lobby{kind: in.Kind, of: in.Of}
	err = s.openLobby(l, p)
	reply(w, s.titled(l.view(p.ID)), err)
}

// openLobby gives a new lobby a code, and a seat in it to who opens it.
func (s *Server) openLobby(l *lobby, p *store.Player) error {
	for _, b := range newID(8)[:6] {
		l.code += string(codeLetters[int(b)%len(codeLetters)])
	}
	l.sit(p)
	b, err := l.save()
	if err == nil {
		err = s.store.AddLobby(l.code, b)
	}
	return err
}

// lobbyTitle says what a lobby is for.
func (s *Server) lobbyTitle(kind, of string, long, sealed bool) string {
	what := map[string]string{kindCommander: "Commander", kindSixty: "60-Card Magic", kindCube: "Commander Cube Game", kindRegular: "Magic", kindDraft: "Draft"}[kind]
	if kind == kindDraft && of != "" {
		what = s.setName(of) + " Draft"
		if sealed {
			what = s.setName(of) + " Sealed"
		}
	}
	if long {
		what = "Longplay: " + what
	}
	return what + " with Friends"
}

func (s *Server) titled(v lobbyView) lobbyView {
	if v.T == "lobby" {
		v.Title = s.lobbyTitle(v.Kind, v.Of, v.Long, v.Sealed)
	}
	return v
}

// set changes what is played, and how. Nobody is ready for that yet.
func (l *lobby) set(kind, of string, long, friendly bool) error {
	if l.kind == kind && l.of == of && l.long == long && l.friendly == friendly || l.game != "" {
		return nil
	}
	if l.event != "" && (kind != l.kind || of != l.of) {
		return fail("the inn has chosen what is played")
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
	l.kind, l.of, l.long, l.friendly = kind, of, long, friendly
	for i := range l.seats {
		l.seats[i].deck = ""
	}
	l.changed()
	return nil
}

func (s *Server) handleEnter(w http.ResponseWriter, r *http.Request, p *store.Player) {
	v, err := s.enter(r.PathValue("code"), p)
	reply(w, v, err)
}

func (s *Server) handleQuitLobby(w http.ResponseWriter, r *http.Request, p *store.Player) {
	reply(w, nil, s.quitLobby(r.PathValue("code"), p.ID))
}

// handleLobby changes the kind of deck or of game, or says that a player is ready with a
// deck or, without one, not ready, or gives the seat of somebody who is away to others.
// The game starts when everybody is ready.
func (s *Server) handleLobby(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Kind     string
		Of       *string // the set or cube to draft
		Look     bool    // and change nothing
		Long     *bool
		Friendly *bool
		Ready    *struct{ Deck string }
		Start    bool // a long draft, with the computer in the empty seats
		Free     *int
		Close    bool // for everybody
	}
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	var v lobbyView
	err := s.withLobby(r.PathValue("code"), func(l *lobby) error {
		defer func() { v = s.titled(l.view(p.ID)) }()
		me := l.seat(p.ID)
		switch {
		case in.Look:
			return nil
		case me < 0:
			return fail("you have no seat in this lobby")
		case in.Close:
			l.closeBy(p.ID)
			return nil
		case l.game != "":
			return fail("a game is still going")
		case in.Long != nil:
			return l.set(l.kind, l.of, *in.Long, l.friendly)
		case in.Friendly != nil:
			return l.set(l.kind, l.of, l.long, *in.Friendly)
		case in.Of != nil:
			if s.cubes[*in.Of] == nil && (s.sets[*in.Of] == nil || !s.sets[*in.Of].Draftable()) {
				return fail("there is no such set")
			}
			return l.set(l.kind, *in.Of, l.long, l.friendly)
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
		case in.Start:
			if l.kind != kindDraft || !l.long {
				return fail("bad request")
			} else if l.of == "" {
				return fail("choose what to draft")
			}
			for _, i := range l.taken() {
				if i != me && !l.ready(i) {
					return fail(l.seats[i].name + " is not ready yet")
				}
			}
			defer l.changed()
			return s.startPod(l)
		case in.Ready == nil:
			if !goodKind(in.Kind) {
				return fail("bad request")
			}
			return l.set(in.Kind, l.of, l.long, l.friendly)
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
			if l.kind == kindDraft && l.long && len(at) < l.room() {
				return nil // more may join while those who are ready are away, so somebody has to say when
			} else if l.kind == kindDraft {
				return s.startPod(l)
			}
			return s.startFriends(l)
		}
		return nil
	})
	reply(w, v, err)
}

// startFriends starts the game of a lobby where everybody is ready.
func (s *Server) startFriends(l *lobby) error {
	var seats []engine.Seat
	m := meta{AI: -1, For: "friends", Long: l.long, Friendly: l.friendly}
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
	v, err := s.enter(r.PathValue("code"), p)
	if err != nil {
		log.Printf("error: lobby: %v", err)
		return // it connects again
	}
	if v.T != "lobby" {
		say(r.Context(), v)
		ws.Close(websocket.StatusNormalClosure, "")
		return
	}
	ctx, cancel := context.WithCancel(ws.CloseRead(r.Context())) // browsers have nothing to say here
	defer cancel()
	code := v.Code
	me := &watch{player: p.ID, poke: make(chan struct{}, 1), cancel: cancel}
	me.poke <- struct{}{}
	var l *lobby
	defer func() {
		if l == nil {
			return
		}
		leave := func(l *lobby) error {
			if i := l.seat(p.ID); i >= 0 && !l.here(p.ID) {
				l.seats[i].left = time.Now()
			}
			return nil
		}
		l.mu.Lock()
		here := l.watches[me]
		delete(l.watches, me)
		leave(l)
		l.mu.Unlock()
		if !here {
			return // see closeLobbies
		}
		if err := s.withLobby(l.code, func(l *lobby) error { l.changed(); return leave(l) }); err != nil && err != errClosed {
			log.Printf("error: lobby %s: %v", l.code, err)
		}
	}()
	if err := s.withLobby(v.Code, func(x *lobby) error {
		l = x
		l.watches[me] = true
		l.changed()
		return nil
	}); err != nil && err != errClosed {
		return
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-me.poke:
			var v lobbyView
			err := s.withLobby(code, func(l *lobby) error { v = s.titled(l.view(p.ID)); return nil })
			if err == errClosed {
				v, err = s.gone(code, p.ID), nil
			}
			if err != nil || say(ctx, v) != nil {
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
	go func() { // the room is locked now, and lobbies come first
		if err := s.withLobby(ref[n], func(l *lobby) error {
			if l.game == rm.id {
				l.gameOver()
			}
			return nil
		}); err != nil && err != errClosed {
			log.Printf("error: lobby %s: %v", ref[n], err)
		}
	}()
	return errors.Join(errs...)
}

// invitation is the page as the link to a lobby gives it. Apps that show what a link
// is about read only this, and run nothing.
func (s *Server) invitation(page []byte, code string) []byte {
	x, err := s.store.Lobby(strings.ToUpper(code))
	var l savedLobby
	if err != nil || json.Unmarshal(x.Data, &l) != nil {
		return page
	}
	title := html.EscapeString(s.lobbyTitle(l.Kind, l.Of, l.Long, l.Sealed))
	what := "Open the link to join."
	if l.sent() {
		title += " (already started)"
		what = "Those who are in it go on from here."
	} else if l.Long {
		what = "Join, say you are ready, and play whenever you have time."
	}
	return s.described(page, title, what)
}

// described gives a page a title and a description, which are HTML.
func (s *Server) described(page []byte, title, what string) []byte {
	head := fmt.Sprintf(`<title>%s · Darksteel Forge</title>
<meta property="og:title" content="%s">
<meta property="og:site_name" content="Darksteel Forge">
<meta property="og:type" content="website">
<meta property="og:description" content="%s">
<meta name="description" content="%s">`, title, title, what, what)
	if s.base != "" {
		head += fmt.Sprintf("\n<meta property=\"og:image\" content=\"%s/icon.png\">", html.EscapeString(s.base))
	}
	return bytes.Replace(page, []byte("<title>Darksteel Forge</title>"), []byte(head), 1)
}
