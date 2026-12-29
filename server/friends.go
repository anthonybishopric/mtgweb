package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Games between people: one of them gets a code, and the other joins with it.

type invite struct {
	host, name, deck string
	kind             string // of its deck
	game             string
	made             time.Time
}

const codeLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// The kinds of deck. Only two of the same kind play each other.
const (
	kindRegular   = "regular"   // drafted, of an adventure or a starter
	kindCommander = "commander" // constructed or a precon
	kindCube      = "cube"      // from a Commander cube
)

var kindNames = map[string]string{kindRegular: "a drafted or starter deck", kindCommander: "a Commander deck", kindCube: "a deck from a Commander cube"}

// seatFor is a seat with the deck that a player names: a starter, "adventure"
// for that of their own, or "brew:", "precon:" or "event:" and which one.
func (s *Server) seatFor(p *store.Player, name string) (seat engine.Seat, kind string, err error) {
	seat = engine.Seat{Name: p.Name}
	of, id, _ := strings.Cut(name, ":")
	switch {
	case of == "brew":
		b, err := s.loadBrew(id, p.ID)
		if err != nil {
			return seat, "", err
		}
		if err := limited.CheckBrew(b.Deck, b.Leads, s.brewCard); err != nil {
			return seat, "", userError{err}
		}
		seat.Deck, seat.Leads, seat.Life, seat.Art = b.Deck, b.Leads, 40, pictures(b)
		return seat, kindCommander, nil
	case of == "precon":
		x := preconOf(id)
		if x == nil {
			return seat, "", fail("there is no such deck")
		}
		seat.Deck, seat.Leads, seat.Life = x.Deck, x.Leads, 40
		return seat, kindCommander, nil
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

func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Deck string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	_, kind, err := s.seatFor(p, in.Deck)
	if err != nil {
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
	s.lobby[code] = &invite{host: p.ID, name: p.Name, deck: in.Deck, kind: kind, made: time.Now()}
	s.mu.Unlock()
	reply(w, map[string]string{"code": code}, nil)
}

func (s *Server) handleInviteState(w http.ResponseWriter, r *http.Request, p *store.Player) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.lobby[r.PathValue("code")]
	if i == nil || i.host != p.ID {
		reply(w, nil, fail("that invitation has expired"))
		return
	}
	reply(w, map[string]string{"game": i.game}, nil)
}

// handleWithdraw takes an invitation back, unless somebody has accepted it: then
// it says which game that is.
func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request, p *store.Player) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, game := r.PathValue("code"), ""
	if i := s.lobby[code]; i != nil && i.host == p.ID {
		if game = i.game; game == "" {
			delete(s.lobby, code)
		}
	}
	reply(w, map[string]string{"game": game}, nil)
}

var errCode = fail("no open game has that code")

// open finds an invitation that a player can accept. The lobby has to be locked.
func (s *Server) open(code string, p *store.Player) (*invite, error) {
	i := s.lobby[strings.ToUpper(strings.TrimSpace(code))]
	if i == nil || i.game != "" {
		return nil, errCode
	} else if i.host == p.ID {
		return nil, fail("that is your own code. Give it to your friend")
	}
	return i, nil
}

// handleHost says who waits behind a code, and with what kind of deck.
func (s *Server) handleHost(w http.ResponseWriter, r *http.Request, p *store.Player) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.open(r.PathValue("code"), p)
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, map[string]string{"name": i.name, "kind": i.kind}, nil)
}

func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Code, Deck string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	mine, kind, err := s.seatFor(p, in.Deck)
	if err != nil {
		reply(w, nil, err)
		return
	}
	s.mu.Lock()
	i, err := s.open(in.Code, p)
	if err == nil && i.kind != kind {
		err = fail(i.name + " has " + kindNames[i.kind] + ", so choose one of those too")
	}
	if err == nil {
		i.game = "starting"
	}
	s.mu.Unlock()
	if err != nil {
		reply(w, nil, err)
		return
	}
	id, err := s.friendGame(i, p, mine, in.Deck)
	s.mu.Lock()
	i.game = id // empty again if it failed, so someone can retry
	s.mu.Unlock()
	reply(w, map[string]string{"game": id}, err)
}

func (s *Server) friendGame(i *invite, p *store.Player, mine engine.Seat, deck string) (string, error) {
	host, err := s.store.Player(i.host)
	if err != nil {
		return "", err
	}
	theirs, kind, err := s.seatFor(host, i.deck) // which may have changed since
	if errors.As(err, &userError{}) || err == nil && kind != i.kind {
		return "", fail(i.name + "'s deck cannot be played any more. Ask them for a new code")
	} else if err != nil {
		return "", err
	}
	ref, err := json.Marshal([2]string{i.deck, deck})
	if err != nil {
		return "", err
	}
	id, err := s.newGame(meta{Player: [2]string{i.host, p.ID}, AI: -1, For: "friends", Ref: string(ref)}, [2]engine.Seat{theirs, mine})
	if err != nil {
		return "", err
	}
	for seat, x := range []struct{ player, deck, foe string }{{i.host, i.deck, p.Name}, {p.ID, deck, i.name}} {
		if err := s.withBrew(x.player, x.deck, func(b *limited.Brew) bool { b.Start(id, x.foe, seat); return true }); err != nil {
			return "", err
		}
	}
	return id, nil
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

// settleFriends notes the result of a finished game with the brews that played it.
func (s *Server) settleFriends(rm *room) error {
	var decks [2]string
	if err := json.Unmarshal([]byte(rm.meta.Ref), &decks); err != nil {
		return err
	}
	var errs []error
	for seat, d := range decks {
		errs = append(errs, s.withBrew(rm.meta.Player[seat], d, func(b *limited.Brew) bool { return b.Result(rm.id, rm.g.S.Winner) }))
	}
	return errors.Join(errs...)
}
