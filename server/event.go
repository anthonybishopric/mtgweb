package server

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"slices"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// setInfo is a set as the page lists it.
type setInfo struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Date     string `json:"date"`
	Playable int    `json:"playable"`
}

func (s *Server) handleSets(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var out []setInfo
	for _, x := range data.Sets() {
		if x.Draftable() {
			out = append(out, setInfo{x.Code, x.Name, x.Date, x.Playable})
		}
	}
	reply(w, out, nil)
}

// limitedCard is what the AI knows about a card of a set.
func (s *Server) limitedCard(set, name string) *limited.Card {
	k := limited.Picked{Name: name, Set: set}
	if c, ok := s.scored.Load(k); ok {
		return c.(*limited.Card)
	}
	score := -1
	if x := s.sets[set]; x != nil {
		score = x.ScoreOf(name)
	}
	c := limited.CardOf(s.cards.DB.Get(name), score)
	s.scored.Store(k, &c)
	return &c
}

// eventView is an event as its player sees it: not what the others hold, nor
// what is still to come.
type eventView struct {
	ID      string                   `json:"id"`
	Kind    string                   `json:"kind"`
	Stage   string                   `json:"stage"`
	Sets    []setInfo                `json:"sets"`
	Round   int                      `json:"round"`
	Pack    []limited.Picked         `json:"pack,omitempty"`
	Pool    []limited.Picked         `json:"pool"`
	Deck    []string                 `json:"deck,omitempty"`
	Cards   map[string]*limited.Card `json:"cards"` // by set, "|" and name, for the drafting AI
	Seats   []string                 `json:"seats"`
	Matches []limited.Match          `json:"matches"`
	Rounds  int                      `json:"rounds"`
	Won     int                      `json:"won"`
	Lost    int                      `json:"lost"`
	Colors  []string                 `json:"colors,omitempty"` // of everybody's deck, once it is over
}

func (s *Server) viewEvent(id string, e *limited.Event) *eventView {
	v := &eventView{ID: id, Kind: e.Kind, Stage: e.Stage, Round: e.Round, Pool: e.Seats[0].Pool, Deck: e.Seats[0].Deck,
		Cards: map[string]*limited.Card{}, Matches: e.Matches, Rounds: e.Rounds}
	v.Won, v.Lost = e.Record()
	for _, c := range e.Sets {
		x := setInfo{Code: c, Name: c}
		if y := s.sets[c]; y != nil {
			x.Name, x.Date = y.Name, y.Date
		}
		v.Sets = append(v.Sets, x)
	}
	if e.Stage == "draft" {
		v.Pack = e.Packs[0]
	}
	if v.Pool == nil {
		v.Pool = []limited.Picked{}
	}
	if v.Matches == nil {
		v.Matches = []limited.Match{}
	}
	for _, p := range slices.Concat(v.Pack, v.Pool) {
		v.Cards[p.Set+"|"+p.Name] = s.limitedCard(p.Set, p.Name)
	}
	for _, x := range e.Seats {
		v.Seats = append(v.Seats, x.Name)
		if e.Stage == "over" {
			var l []*limited.Card
			for _, n := range x.Deck {
				l = append(l, s.limitedCard("", n))
			}
			v.Colors = append(v.Colors, limited.Colors(l))
		}
	}
	return v
}

// loadEvent reads one of a player's events. The player has to be locked if it
// is going to change.
func (s *Server) loadEvent(id, player string) (*limited.Event, error) {
	x, err := s.store.Event(id)
	if err == store.ErrNotFound || err == nil && x.Player != player {
		return nil, fail("there is no such event")
	} else if err != nil {
		return nil, err
	}
	e := &limited.Event{}
	return e, json.Unmarshal(x.Data, e)
}

func (s *Server) keepEvent(id string, e *limited.Event) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return s.store.SaveEvent(id, b, e.Stage == "over")
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, p *store.Player) {
	type line struct {
		ID    string   `json:"id"`
		Kind  string   `json:"kind"`
		Stage string   `json:"stage"`
		Sets  []string `json:"sets"`
		Picks int      `json:"picks"`
		Won   int      `json:"won"`
		Lost  int      `json:"lost"`
	}
	all, err := s.store.Events(p.ID, 12)
	out := []line{}
	for _, x := range all {
		e := limited.Event{}
		if err = json.Unmarshal(x.Data, &e); err != nil {
			break
		}
		l := line{ID: x.ID, Kind: e.Kind, Stage: e.Stage, Sets: slices.Compact(slices.Clone(e.Sets)), Picks: len(e.Seats[0].Pool)}
		l.Won, l.Lost = e.Record()
		out = append(out, l)
	}
	reply(w, out, err)
}

func (s *Server) handleNewEvent(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Kind string
		Sets []string
	}
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	var sets []*limited.Set
	for _, c := range in.Sets {
		x := s.sets[c]
		if x == nil || !x.Draftable() {
			reply(w, nil, fail("no packs of that set are for sale"))
			return
		}
		sets = append(sets, x)
	}
	e, err := limited.NewEvent(in.Kind, p.Name, sets, rand.New(rand.NewPCG(newSeed(), newSeed())), s.limitedCard)
	if err != nil {
		reply(w, nil, userError{err})
		return
	}
	id := newID(9)
	b, err := json.Marshal(e)
	if err == nil {
		err = s.store.AddEvent(id, p.ID, b)
	}
	reply(w, s.viewEvent(id, e), err)
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request, p *store.Player) {
	e, err := s.loadEvent(r.PathValue("id"), p.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, s.viewEvent(r.PathValue("id"), e), nil)
}

// event wraps a handler that changes an event. The reply always holds the new
// event next to whatever the handler returns.
func (s *Server) event(f func(p *store.Player, id string, e *limited.Event, in json.RawMessage) (any, error)) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var in json.RawMessage
		if err := read(w, r, &in); err != nil {
			reply(w, nil, err)
			return
		}
		defer s.lockUser(p.ID)()
		id := r.PathValue("id")
		e, err := s.loadEvent(id, p.ID)
		if err != nil {
			reply(w, nil, err)
			return
		}
		out, err := f(p, id, e, in)
		if err == nil {
			err = s.keepEvent(id, e)
		}
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]any{"event": s.viewEvent(id, e), "out": out}, nil)
	})
}

// doPick takes a card. The page says how many it has already, so that a click
// that arrives twice does not pick twice.
func (s *Server) doPick(_ *store.Player, _ string, e *limited.Event, in json.RawMessage) (any, error) {
	var m struct{ Card, Have int }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if m.Have != len(e.Seats[0].Pool) {
		return nil, nil
	}
	if err := e.Pick(m.Card, s.limitedCard); err != nil {
		return nil, userError{err}
	}
	return nil, nil
}

func (s *Server) doEventDeck(_ *store.Player, _ string, e *limited.Event, in json.RawMessage) (any, error) {
	var m struct{ Deck []string }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if err := e.SetDeck(m.Deck); err != nil {
		return nil, userError{err}
	}
	return nil, nil
}

// doPlay starts the next game of the event, or returns the one being played.
func (s *Server) doPlay(p *store.Player, id string, e *limited.Event, _ json.RawMessage) (any, error) {
	m, err := e.Next()
	if err != nil {
		return nil, userError{err}
	}
	if m.Game == "" || !s.playable(m.Game) {
		other := e.Seats[m.Seat]
		if m.Game, err = s.newGame(meta{Player: [2]string{p.ID, p.ID}, AI: 1, For: "event", Ref: id},
			[2]engine.Seat{{Name: p.Name, Deck: e.Seats[0].Deck}, {Name: other.Name, Deck: other.Deck}}); err != nil {
			return nil, err
		}
	}
	return map[string]string{"game": m.Game}, nil
}

func (s *Server) doDrop(_ *store.Player, _ string, e *limited.Event, _ json.RawMessage) (any, error) {
	e.Drop()
	return nil, nil
}

// settleMatch counts a finished game towards its match.
func (s *Server) settleMatch(rm *room) error {
	id := rm.meta.Player[0]
	defer s.lockUser(id)()
	e, err := s.loadEvent(rm.meta.Ref, id)
	if err != nil {
		return err
	}
	if !e.Result(rm.id, rm.g.S.Winner) {
		return nil
	}
	return s.keepEvent(rm.meta.Ref, e)
}
