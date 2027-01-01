package server

import (
	"cmp"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// The drafts and sealed tournaments at the inns of the adventure are drafts like all
// others. Only the fee and the prizes belong to the adventure.

// contestSets are the sets that they can have, by age: of Standard, and then from about
// where Pioneer and Modern begin, and older ones.
func (s *Server) contestSets(barred []string) (out [4][]adventure.Pack) {
	var l []*limited.Set
	for _, x := range s.sets {
		if x.Draftable() && !slices.Contains(barred, x.Code) {
			l = append(l, x)
		}
	}
	slices.SortFunc(l, func(a, b *limited.Set) int { return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(a.Code, b.Code)) })
	if len(l) == 0 {
		return
	}
	newest, _ := strconv.Atoi(l[0].Date[:4])
	for _, x := range l {
		i := 3
		if y, _ := strconv.Atoi(x.Date[:4]); y > newest-3 {
			i = 0
		} else if x.Date >= "2012-10" {
			i = 1
		} else if x.Date >= "2003-07" {
			i = 2
		}
		out[i] = append(out[i], adventure.Pack{Code: x.Code, Name: x.Name})
	}
	return
}

// contestOf is the event that a player has entered in the adventure that they are in.
func contestOf(p *store.Player) (c adventure.Contest) {
	var v struct{ Contest *adventure.Contest }
	if json.Unmarshal(p.Adventure, &v) == nil && v.Contest != nil {
		c = *v.Contest
	}
	return
}

// contestView is how far that event is.
type contestView struct {
	adventure.Contest
	Name  string `json:"name"`            // of the set
	Stage string `json:"stage"`           // new, lobby, on, over, left if they gave up their seat, or gone if somebody else's was called off or began without them
	Lobby string `json:"lobby,omitempty"` // the code of an open one
	Won   int    `json:"won"`             // matches
	own   string // the player's part of it
	again bool   // it was canceled before they had played
}

func (s *Server) lookContest(player string, c *adventure.Contest) (*contestView, error) {
	v := &contestView{Contest: *c, Name: s.setName(c.Set), Stage: "new"}
	b, _, err := s.store.Pod(c.Pod)
	if err == store.ErrNotFound {
		if c.Joined != "" {
			l, err := s.gatherings(func(x *savedLobby) bool { return x.Event == c.Pod })
			if v.Stage = "gone"; len(l) > 0 {
				v.Stage, v.Lobby = "lobby", l[0].code
			}
			return v, err
		}
		l, err := s.lobbiesOf(player)
		for _, x := range l {
			if x.Event == c.Pod && !x.sent() {
				v.Stage, v.Lobby = "lobby", x.code
			}
		}
		return v, err
	} else if err != nil {
		return nil, err
	}
	var p limited.Pod
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	me := p.Seat(player)
	if me < 0 {
		v.Stage = "left"
		if c.Joined != "" && !slices.ContainsFunc(p.Events, func(id string) bool {
			if id == "" {
				return false
			}
			_, err := s.loadEvent(id, player)
			return err == nil
		}) {
			v.Stage = "gone"
		}
		return v, nil
	}
	v.own = p.Events[me]
	lost := 0
	for _, x := range p.Standings() {
		if x.Seat == me {
			v.Won, lost = x.Won, x.Lost
		}
	}
	switch p.Stage {
	case "over":
		v.Stage = "over"
	case "canceled":
		if v.Stage = "over"; !p.Solo && v.Won+lost == 0 {
			if v.Stage, v.again = "new", true; c.Joined != "" {
				v.Stage = "gone"
			}
		}
	default:
		v.Stage = "on"
	}
	return v, nil
}

// handleContest looks at the event that a player has entered, begins it alone or in a
// lobby for friends, or hands out the prizes.
func (s *Server) handleContest(w http.ResponseWriter, r *http.Request) {
	begun := ""
	s.adventure(func(a *acting, in json.RawMessage) (any, error) {
		var m struct{ Do string }
		if json.Unmarshal(in, &m) != nil {
			return nil, fail("bad request")
		}
		c := a.save.Contest
		if c == nil {
			return nil, fail("you have not entered an event")
		}
		v, err := s.lookContest(a.p.ID, c)
		if err != nil {
			return nil, err
		}
		if (m.Do == "alone" || m.Do == "friends") && v.Stage != "new" {
			return nil, fail("this event has begun already")
		}
		if m.Do == "alone" || m.Do == "friends" {
			if v.again {
				c.Pod = newID(9)
			}
			x := s.sets[c.Set]
			if x == nil || !x.Draftable() {
				return nil, fail("the packs of this set are gone")
			}
			if m.Do == "friends" {
				l := &lobby{kind: kindDraft, of: c.Set, sealed: c.Kind == "sealed", event: c.Pod, host: a.p.ID, realm: a.save.Realm, inn: c.Inn}
				if err := s.openLobby(l, a.p); err != nil {
					return nil, err
				}
				return map[string]any{"lobby": l.code}, nil
			}
			d, err := limited.NewPod([]limited.Person{{ID: a.p.ID, Name: a.p.Name}}, packs(x, c.Kind == "sealed"), nil, rand.New(rand.NewPCG(newSeed(), newSeed())), s.limitedCard)
			if err != nil {
				return nil, userError{err}
			}
			d.Long = true
			d.Line(s.limitedCard)
			if _, err := s.addPod(d, c.Pod); err != nil {
				return nil, err
			}
			if d.Stage == "play" {
				begun = c.Pod
			}
			return map[string]any{"pod": c.Pod, "event": d.Events[d.Seat(a.p.ID)], "stage": d.Stage}, nil
		}
		switch m.Do {
		case "look":
			return v, nil
		case "refund":
			if c.Joined == "" || v.Stage != "gone" && v.Stage != "lobby" {
				return nil, fail("this event goes on with you")
			}
			a.save.Refund()
			return nil, nil
		case "prizes":
			if v.Stage == "left" {
				a.save.Contest = nil
				return nil, nil
			} else if v.Stage != "over" {
				return nil, fail("this event is not over yet")
			}
			e, err := s.loadEvent(v.own, a.p.ID)
			if err != nil {
				return nil, err
			}
			var keep []string
			if c.Kind == "sealed" {
				for _, x := range e.Seats[0].Pool {
					keep = append(keep, x.Name)
				}
			} else {
				keep = e.Seats[0].Deck
			}
			keep = slices.DeleteFunc(slices.Clone(keep), func(n string) bool { return slices.Contains(limited.Basics[:], n) })
			return map[string]any{"got": a.save.Prizes(s.kit, cardInfo{s}, v.Won, keep)}, nil
		}
		return nil, fail("bad request")
	})(w, r)
	if begun != "" { // the others need not wait, but the player's lock comes after that of a draft
		s.withPod(begun, func(x *pod) (bool, error) { s.playBots(x); return false, nil })
	}
}
