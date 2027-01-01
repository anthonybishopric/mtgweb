package server

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"slices"
	"time"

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

// cubeInfo is a cube as the page lists it.
type cubeInfo struct {
	Code string `json:"code"`
	Name string `json:"name"`
	From string `json:"from"`
	Size int    `json:"size"`
	Mark bool   `json:"mark,omitempty"`
}

func (s *Server) handleCubes(w http.ResponseWriter, r *http.Request, p *store.Player) {
	out := []cubeInfo{}
	for _, x := range data.Cubes() {
		out = append(out, cubeInfo{x.Code, x.Name, x.From, len(x.Cards), x.Mark})
	}
	reply(w, out, nil)
}

// limitedCard is what the AI knows about a card of a set or cube.
func (s *Server) limitedCard(set, name string) *limited.Card {
	k := limited.Picked{Name: name, Set: set}
	if c, ok := s.scored.Load(k); ok {
		return c.(*limited.Card)
	}
	score, rarity := -1, ""
	if x := s.sets[set]; x != nil {
		score, rarity = x.ScoreOf(name), x.RarityOf(name)
	} else if x := s.cubes[set]; x != nil {
		score = x.ScoreOf(name)
	}
	c := limited.CardOf(s.cards.DB.Get(name), score)
	c.Rarity = rarity
	c.Banned = banned()[name]
	if l := data.Pictures()[set][name]; len(l) > 0 {
		c.Art = l[0]
	}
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
	Format  limited.Format           `json:"format"`
	Mark    bool                     `json:"mark,omitempty"`  // see limited.Cube
	Given   int                      `json:"given"`           // cards of the pool that were not picked
	Leads   [][]engine.Lead          `json:"leads,omitempty"` // the commanders of each seat, once they are known
	Matches []limited.Match          `json:"matches"`
	Rounds  int                      `json:"rounds"`
	Won     int                      `json:"won"`
	Lost    int                      `json:"lost"`
	Games   [3]int                   `json:"games"`            // won, lost and drawn
	Colors  []string                 `json:"colors,omitempty"` // of everybody's deck, once it is over
	Built   bool                     `json:"built"`            // the others have decks to play against
	Rivals  []limited.Rival          `json:"rivals"`           // those met outside the matches
	Pod     string                   `json:"pod,omitempty"`    // the draft that it belongs to, if it is not an old one
	Solo    bool                     `json:"solo,omitempty"`   // only the computer drafted along
	People  []int                    `json:"people,omitempty"` // the other seats of people
	Fresh   bool                     `json:"fresh,omitempty"`  // see limited.Event
	Prize   bool                     `json:"prize,omitempty"`  // the player has prizes to take in their adventure
	Table   *podTable                `json:"table,omitempty"`  // how everybody did, for a deck that is looked at again
}

// podTable is how everybody did in the tournament of a draft.
type podTable struct {
	Final  bool        `json:"final"`  // it was played to the end
	Rows   []podLine   `json:"rows"`   // the best first
	Rounds [][]podGame `json:"rounds"` // who met whom, by their place in the rows
}

type podGame struct {
	Rows [2]int `json:"rows"`
	Wins [2]int `json:"wins"`
	Over bool   `json:"over"`
}

type podLine struct {
	Name   string `json:"name"`
	You    bool   `json:"you,omitempty"`
	Person bool   `json:"person,omitempty"`
	// In full, and of the others once it is over:
	Avatar string        `json:"avatar,omitempty"`
	Colors string        `json:"colors,omitempty"`
	Leads  []engine.Lead `json:"leads,omitempty"`
	Won    int           `json:"won"` // matches
	Lost   int           `json:"lost"`
	Games  [2]int        `json:"games"` // won and lost
}

// podTable reads how the draft that somebody's event belongs to went. There is
// none for one against the computer from before those had tournaments, nor before the first match.
func (s *Server) podTable(e *limited.Event, player string, full bool) (*podTable, error) {
	if e.Pod == "" {
		return nil, nil
	}
	b, _, err := s.store.Pod(e.Pod)
	if err == store.ErrNotFound {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var p limited.Pod
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if len(p.Pairs) == 0 {
		return nil, nil
	}
	t := &podTable{Final: p.Stage == "over"}
	var place [8]int
	for i, x := range p.Standings() {
		place[x.Seat] = i
		who, seat := p.People[x.Seat], p.Seats[x.Seat]
		l := podLine{Name: seat.Name, You: who == player, Person: who != "", Won: x.Won, Lost: x.Lost, Games: x.Games}
		if full && who != "" {
			if q, err := s.store.Player(who); err == nil {
				l.Avatar = q.Avatar
			}
		}
		if full && t.Final {
			var cards []*limited.Card
			for _, n := range seat.Deck {
				cards = append(cards, s.limitedCard("", n))
			}
			l.Colors, l.Leads = limited.Colors(cards), seat.Leads
		}
		t.Rows = append(t.Rows, l)
	}
	for _, round := range p.Pairs {
		var l []podGame
		for _, m := range round {
			l = append(l, podGame{Rows: [2]int{place[m.Seats[0]], place[m.Seats[1]]}, Wins: m.Wins, Over: m.Over()})
		}
		t.Rounds = append(t.Rounds, l)
	}
	return t, nil
}

func (s *Server) viewEvent(id string, e *limited.Event) *eventView {
	v := &eventView{ID: id, Kind: e.Kind, Stage: e.Stage, Round: e.Round, Pool: e.Seats[0].Pool, Deck: e.Seats[0].Deck,
		Cards: map[string]*limited.Card{}, Matches: e.Matches, Rounds: e.Rounds, Format: e.Format(), Given: e.Given, Games: e.Games(),
		Built: e.Built(), Rivals: e.Rivals, Pod: e.Pod, Solo: e.Alone(), Fresh: e.Fresh}
	v.Won, v.Lost = e.Record()
	for _, c := range e.Sets {
		x := setInfo{Code: c, Name: s.setName(c)}
		if y := s.sets[c]; y != nil {
			x.Date = y.Date
		}
		if y := s.cubes[c]; y != nil && y.Mark {
			v.Mark = true
		}
		v.Sets = append(v.Sets, x)
	}
	if e.Stage == "draft" && len(e.Packs) > 0 {
		v.Pack = e.Packs[0]
	}
	if v.Pool == nil {
		v.Pool = []limited.Picked{}
	}
	if v.Matches == nil {
		v.Matches = []limited.Match{}
	}
	if v.Rivals == nil {
		v.Rivals = []limited.Rival{}
	}
	for _, p := range slices.Concat(v.Pack, v.Pool) {
		v.Cards[p.Set+"|"+p.Name] = s.limitedCard(p.Set, p.Name)
	}
	for i, x := range e.Seats {
		v.Seats = append(v.Seats, x.Name)
		if x.Person {
			v.People = append(v.People, i)
		}
		if v.Format.Leads {
			var l []engine.Lead
			if i == 0 || e.Stage == "over" || slices.ContainsFunc(e.Matches, func(m limited.Match) bool { return m.Seat == i }) ||
				slices.ContainsFunc(e.Rivals, func(r limited.Rival) bool { return r.Seat == i }) {
				l = x.Leads
			}
			v.Leads = append(v.Leads, l)
		}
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
		Pod   string   `json:"pod,omitempty"`
		Solo  bool     `json:"solo,omitempty"`
	}
	all, err := s.store.Events(p.ID, 12)
	out := []line{}
	for _, x := range all {
		e := limited.Event{}
		if err = json.Unmarshal(x.Data, &e); err != nil {
			break
		}
		l := line{ID: x.ID, Kind: e.Kind, Stage: e.Stage, Sets: slices.Compact(slices.Clone(e.Sets)), Picks: len(e.Seats[0].Pool), Pod: e.Pod, Solo: e.Alone()}
		l.Won, l.Lost = e.Record()
		out = append(out, l)
	}
	reply(w, out, err)
}

// deckLine is a deck that somebody drafted, and how it did.
type deckLine struct {
	ID     string        `json:"id"`
	Kind   string        `json:"kind"`
	Sets   []string      `json:"sets"` // their names
	Over   bool          `json:"over"`
	Date   time.Time     `json:"date"` // when it was last played
	Colors string        `json:"colors"`
	Leads  []engine.Lead `json:"leads,omitempty"`
	Won    int           `json:"won"` // matches
	Lost   int           `json:"lost"`
	Games  [3]int        `json:"games"`          // won, lost and drawn
	Solo   bool          `json:"solo,omitempty"` // nobody else drafted along but the computer
	Table  *podTable     `json:"table,omitempty"`
}

// handleDecks lists the decks a player has drafted, the latest first.
func (s *Server) handleDecks(w http.ResponseWriter, r *http.Request, p *store.Player) {
	all, err := s.store.Events(p.ID, 1000)
	out := []deckLine{}
	for _, x := range all {
		e := limited.Event{}
		if err = json.Unmarshal(x.Data, &e); err != nil {
			break
		}
		me := e.Seats[0]
		if len(me.Deck) == 0 {
			continue
		}
		var cards []*limited.Card
		for _, n := range me.Deck {
			cards = append(cards, s.limitedCard("", n))
		}
		l := deckLine{ID: x.ID, Kind: e.Kind, Over: e.Stage == "over", Date: x.Updated, Colors: limited.Colors(cards), Leads: me.Leads, Games: e.Games(), Solo: e.Alone()}
		l.Won, l.Lost = e.Record()
		if l.Table, err = s.podTable(&e, p.ID, false); err != nil {
			break
		}
		for _, c := range e.Sets {
			if n := s.setName(c); !slices.Contains(l.Sets, n) {
				l.Sets = append(l.Sets, n)
			}
		}
		out = append(out, l)
	}
	slices.SortStableFunc(out, func(a, b deckLine) int { return b.Date.Compare(a.Date) })
	reply(w, out, err)
}

// setName is the name of a set or a cube.
func (s *Server) setName(code string) string {
	if x := s.sets[code]; x != nil {
		return x.Name
	} else if x := s.cubes[code]; x != nil {
		return x.Name
	}
	return code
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
	var cube *limited.Cube
	var sets []*limited.Set
	if in.Kind == limited.Commander {
		if len(in.Sets) != 1 || s.cubes[in.Sets[0]] == nil {
			reply(w, nil, fail("there is no such cube"))
			return
		}
		cube = s.cubes[in.Sets[0]]
	} else if len(in.Sets) != map[string]int{"draft": 3, "sealed": 6}[in.Kind] || len(in.Sets) == 0 {
		reply(w, nil, fail("choose a set for every pack"))
		return
	}
	for _, c := range in.Sets {
		if x := s.sets[c]; x != nil && x.Draftable() {
			sets = append(sets, x)
		} else if cube == nil {
			reply(w, nil, fail("no packs of that set are for sale"))
			return
		}
	}
	// The same as a draft with friends, with one person in it, so there is nobody to wait for.
	d, err := limited.NewPod([]limited.Person{{ID: p.ID, Name: p.Name}}, sets, cube, rand.New(rand.NewPCG(newSeed(), newSeed())), s.limitedCard)
	if err != nil {
		reply(w, nil, userError{err})
		return
	}
	d.Long = true
	d.Line(s.limitedCard)
	id, err := s.addPod(d, "")
	if err != nil {
		reply(w, nil, err)
		return
	}
	if d.Stage == "play" { // the others need not wait until the deck is ready
		s.withPod(id, func(x *pod) (bool, error) { s.playBots(x); return false, nil })
	}
	me := d.Seat(p.ID)
	reply(w, s.viewEvent(d.Events[me], d.Part(me, id)), nil)
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request, p *store.Player) {
	e, err := s.loadEvent(r.PathValue("id"), p.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	v := s.viewEvent(r.PathValue("id"), e)
	v.Table, err = s.podTable(e, p.ID, true)
	v.Prize = e.Pod != "" && v.Stage == "over" && contestOf(p).Pod == e.Pod
	reply(w, v, err)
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

// doPick takes cards. The page says how many it has already, so that a click
// that arrives twice does not pick twice.
func (s *Server) doPick(_ *store.Player, _ string, e *limited.Event, in json.RawMessage) (any, error) {
	var m struct {
		Cards []int
		Have  int
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if m.Have != len(e.Seats[0].Pool) {
		return nil, nil
	}
	if err := e.Pick(m.Cards, s.limitedCard); err != nil {
		return nil, userError{err}
	}
	return nil, nil
}

func (s *Server) doEventDeck(_ *store.Player, _ string, e *limited.Event, in json.RawMessage) (any, error) {
	var m struct {
		Deck  []string
		Leads []engine.Lead
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if err := e.SetDeck(m.Deck, m.Leads, s.limitedCard); err != nil {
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
	return s.eventGame(p, id, e, m.Seat, &m.Game)
}

// doRival starts a game against one of the others that does not count towards
// the event, or returns the one being played.
func (s *Server) doRival(p *store.Player, id string, e *limited.Event, in json.RawMessage) (any, error) {
	var m struct{ Seat int }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	r, err := e.Rival(m.Seat)
	if err != nil {
		return nil, userError{err}
	}
	return s.eventGame(p, id, e, r.Seat, &r.Game)
}

// eventGame makes sure that game is one against a seat that can be played.
func (s *Server) eventGame(p *store.Player, id string, e *limited.Event, seat int, game *string) (any, error) {
	if *game == "" || !s.playable(*game) {
		me, other, life := e.Seats[0], e.Seats[seat], e.Format().Life
		g, err := s.newGame(meta{Player: []string{p.ID, p.ID}, AI: 1, For: "event", Ref: id, Place: e.Sets[0]},
			[]engine.Seat{{Name: p.Name, Deck: me.Deck, Leads: me.Leads, Life: life, Art: eventPictures(e, 0)}, {Name: other.Name, Deck: other.Deck, Leads: other.Leads, Life: life, Art: eventPictures(e, seat)}})
		if err != nil {
			return nil, err
		}
		*game = g
	}
	return map[string]string{"game": *game}, nil
}

func (s *Server) doDrop(p *store.Player, id string, e *limited.Event, _ json.RawMessage) (any, error) {
	if e.Pod != "" {
		return nil, fail("leave it from its own page")
	}
	if n := len(e.Matches); n > 0 && e.Matches[n-1].Game != "" {
		game := e.Matches[n-1].Game
		go s.cancelGame(game, meta{For: "event", Ref: id, Player: []string{p.ID}}, "you left this event") // which takes the lock of the player
	}
	e.Drop()
	return nil, nil
}

// settleMatch counts a finished game towards its match, or against its rival.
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
