package server

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Games that end without a result: because somebody in them says so, or because
// nobody has played on for long. They are deleted, and what they were for goes on.

// A game that is not for people who play when they have time goes away after this long.
const holdGame = 24 * time.Hour

// cancelGame deletes an unfinished game and tells those who look at it why. No room,
// lobby, pod or player may be locked.
func (s *Server) cancelGame(id string, m meta, why string) error {
	s.mu.Lock()
	rm := s.rooms[id]
	s.mu.Unlock()
	if rm != nil {
		rm.mu.Lock()
		if rm.g.S.Over {
			rm.mu.Unlock()
			return fail("that game is over")
		}
	}
	err := s.store.DropGame(id)
	if rm != nil {
		if err == nil {
			rm.gone = true
			for _, c := range slices.AppendSeq(slices.Collect(maps.Keys(rm.conns)), maps.Keys(rm.watchers)) {
				c.push(toBrowser{T: "gone", Error: why})
				time.AfterFunc(patience, c.cancel) // the page leaves by itself, but it may not hear of this
			}
		}
		rm.mu.Unlock()
		s.mu.Lock()
		if err == nil && s.rooms[id] == rm {
			delete(s.rooms, id)
		}
		s.mu.Unlock()
	}
	if err != nil {
		return err
	}
	forget := func(b *limited.Brew) bool { return b.Forget(id) }
	switch m.For {
	case "event":
		defer s.lockUser(m.Player[0])()
		e, err := s.loadEvent(m.Ref, m.Player[0])
		if err != nil {
			return err
		}
		e.Forget(id)
		return s.keepEvent(m.Ref, e)
	case "brew":
		return s.withBrew(m.Player[0], "brew:"+m.Ref, forget)
	case "pod":
		return s.withPod(m.Ref, func(x *pod) (bool, error) { return x.p.Forget(id), nil })
	case "friends":
		var ref []string
		if err := json.Unmarshal([]byte(m.Ref), &ref); err != nil || len(ref) != len(m.Player)+1 {
			return errors.New("bad reference " + m.Ref)
		}
		var errs []error
		for i, p := range m.Player {
			errs = append(errs, s.withBrew(p, ref[i], forget))
		}
		if err := s.withLobby(ref[len(ref)-1], func(l *lobby) error {
			if l.game == id {
				l.gameOver()
			}
			return nil
		}); err != errClosed {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}
	return nil // an adventure finds out by itself
}

// handleCancel ends one of the player's games for everybody in it.
func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request, p *store.Player) {
	id := r.PathValue("id")
	reply(w, nil, func() error {
		b, _, _, _, err := s.store.Game(id)
		if err == store.ErrNotFound {
			return nil // somebody was quicker
		} else if err != nil {
			return err
		}
		var m meta
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		if !slices.Contains(m.Player, p.ID) {
			return fail("you are not in that game")
		} else if m.For == "pod" {
			return fail("this game belongs to a draft, which can be canceled as a whole")
		}
		if over, err := s.store.GameOver(id); err != nil || over {
			return err
		}
		return s.cancelGame(id, m, p.Name+" canceled this game")
	}())
}

// sweepGames deletes the games that nobody plays any more, unless they are long ones
// or somebody looks at them now.
func (s *Server) sweepGames() {
	idle, err := s.store.IdleGames(holdGame)
	if err != nil {
		log.Printf("error: looking for idle games: %v", err)
		return
	}
	for _, g := range idle {
		var m meta
		if err := json.Unmarshal(g.Meta, &m); err != nil || m.Long || len(m.Player) == 0 {
			continue
		}
		s.mu.Lock()
		rm := s.rooms[g.ID]
		s.mu.Unlock()
		if rm != nil {
			rm.mu.Lock()
			seen := len(rm.conns) > 0
			rm.mu.Unlock()
			if seen {
				continue
			}
		}
		if err := s.cancelGame(g.ID, m, "nobody played this game for a day, so it is gone"); err != nil && !errors.As(err, &userError{}) {
			log.Printf("error: ending idle game %s: %v", g.ID, err)
		}
	}
}

// cancelPod ends a draft and its tournament for everybody. They keep the decks they have.
func (s *Server) cancelPod(id string, p *store.Player) error {
	var games []string
	err := s.withPod(id, func(x *pod) (bool, error) {
		if x.p.Seat(p.ID) < 0 {
			return false, fail("you have no seat in this draft")
		} else if x.p.By != "" {
			return false, nil
		} else if x.p.Stage == "over" {
			return false, fail("this draft is over")
		}
		if n := len(x.p.Pairs); n > 0 {
			for _, m := range x.p.Pairs[n-1] {
				if m.Game != "" {
					games = append(games, m.Game)
				}
			}
		}
		x.p.Cancel(p.Name)
		for i, who := range x.p.People {
			if who == "" {
				continue
			}
			if err := func() error {
				defer s.lockUser(who)()
				e, err := s.loadEvent(x.p.Events[i], who)
				if err != nil {
					return err
				}
				e.Drop()
				return s.keepEvent(x.p.Events[i], e)
			}(); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	for _, g := range games {
		if err := s.cancelGame(g, meta{For: "pod", Ref: id}, p.Name+" canceled this draft"); err != nil && !errors.As(err, &userError{}) {
			log.Printf("error: ending game %s of draft %s: %v", g, id, err)
		}
	}
	return err
}
