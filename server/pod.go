package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	mrand "math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Drafts of several people, and their tournaments. Each person also has an event of
// their own for it, which keeps their deck and record as after any other draft.

// pod is one in memory. Its lock comes after that of a room and before those of
// players and of the server.
type pod struct {
	id      string
	mu      sync.Mutex
	p       *limited.Pod
	rev     int
	watches map[*watch]bool
	faces   []string    // the avatars, by seat
	timer   *time.Timer // until the packs move on
	playing bool        // the computer plays its own matches
	used    time.Time
	from    time.Time // when it was loaded
	gone    bool      // dropped from memory; look it up again
}

// Somebody who comes back to a draft has at least this long to choose.
var settleIn = 15 * time.Second

func (s *Server) pod(id string) (*pod, error) {
	s.mu.Lock()
	x := s.pods[id]
	s.mu.Unlock()
	if x != nil {
		return x, nil
	}
	b, rev, err := s.store.Pod(id)
	if err == store.ErrNotFound {
		return nil, fail("there is no such draft")
	} else if err != nil {
		return nil, err
	}
	x = &pod{id: id, rev: rev, p: &limited.Pod{}, watches: map[*watch]bool{}, used: time.Now(), from: time.Now()}
	if err := json.Unmarshal(b, x.p); err != nil {
		return nil, err
	}
	x.p.Line(s.limitedCard) // which may be from when all packs moved at once
	x.look(s)
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.pods[id]; old != nil {
		return old, nil
	}
	s.pods[id] = x
	return x, nil
}

// look finds out what people look like.
func (x *pod) look(s *Server) {
	x.faces = make([]string, len(x.p.People))
	for i, id := range x.p.People {
		if id != "" {
			if p, err := s.store.Player(id); err == nil {
				x.faces[i] = p.Avatar
			}
		}
	}
}

// withPod runs f on a locked pod. If f reports a change it is saved and shown.
func (s *Server) withPod(id string, f func(x *pod) (changed bool, err error)) error {
	var x *pod
	for {
		var err error
		if x, err = s.pod(id); err != nil {
			return err
		}
		x.mu.Lock()
		if !x.gone {
			break
		}
		x.mu.Unlock()
	}
	defer x.mu.Unlock()
	x.used = time.Now()
	changed, err := f(x)
	if err == nil && changed {
		err = s.keepPod(x)
	}
	if err != nil && !errors.As(err, &userError{}) {
		s.dropPod(x) // what is in the store is what counts
	}
	return err
}

func (s *Server) keepPod(x *pod) error {
	b, err := json.Marshal(x.p)
	if err != nil {
		return err
	}
	if err := s.store.SavePod(x.id, x.rev, b); err != nil {
		return err
	}
	x.rev++
	x.show()
	s.arm(x)
	s.playBots(x)
	return nil
}

func (x *pod) show() {
	for w := range x.watches {
		select {
		case w.poke <- struct{}{}:
		default:
		}
	}
}

// dropPod forgets a locked pod. Its pages connect again.
func (s *Server) dropPod(x *pod) {
	x.gone = true
	if x.timer != nil {
		x.timer.Stop()
	}
	x.show()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pods[x.id] == x {
		delete(s.pods, x.id)
	}
}

// sweepPods drops those that nobody looks at from memory.
func (s *Server) sweepPods(idle time.Duration) {
	s.mu.Lock()
	all := slices.Collect(maps.Values(s.pods))
	s.mu.Unlock()
	for _, x := range all {
		x.mu.Lock()
		if !x.gone && len(x.watches) == 0 && !x.playing && time.Since(x.used) > idle {
			s.dropPod(x)
		}
		x.mu.Unlock()
	}
}

func (x *pod) here(player string) bool {
	for w := range x.watches {
		if w.player == player {
			return true
		}
	}
	return false
}

// ---- drafting

// startPod seats the people of a lobby, which is locked, for a draft.
func (s *Server) startPod(l *lobby) error {
	if l.host != "" && l.seat(l.host) < 0 {
		return fail("this is the event of somebody who is not here")
	}
	var people []limited.Person
	for _, i := range l.taken() {
		people = append(people, limited.Person{ID: l.seats[i].player, Name: l.seats[i].name})
	}
	var sets []*limited.Set
	cube := s.cubes[l.of]
	if cube == nil {
		x := s.sets[l.of]
		if x == nil || !x.Draftable() {
			return fail("choose what to draft")
		}
		sets = packs(x, l.sealed)
	}
	p, err := limited.NewPod(people, sets, cube, mrand.New(mrand.NewPCG(newSeed(), newSeed())), s.limitedCard)
	if err != nil {
		return userError{err}
	}
	p.Friendly = l.friendly
	if p.Long = l.long; p.Long {
		p.Line(s.limitedCard)
	}
	id, err := s.addPod(p, l.event)
	if err != nil {
		return err
	}
	l.pod, l.in = id, nil
	for _, i := range l.taken() {
		l.in = append(l.in, l.seats[i].player)
	}
	l.seats = [8]lobbySeat{} // see sent
	return nil
}

// packs are those that somebody opens of a set.
func packs(x *limited.Set, sealed bool) []*limited.Set {
	if sealed {
		return []*limited.Set{x, x, x, x, x, x}
	}
	return []*limited.Set{x, x, x}
}

// addPod begins a draft, with an event for each person in it. An event at an inn brings its id.
func (s *Server) addPod(p *limited.Pod, id string) (string, error) {
	p.Due = time.Now().Add(p.Clock() + settleIn)
	if id == "" {
		id = newID(9)
	}
	var events []store.Event
	for i, who := range p.People {
		if who == "" {
			continue
		}
		p.Events[i] = newID(9)
		e := p.Part(i, id)
		e.Packs = nil // the pod has them
		b, err := json.Marshal(e)
		if err != nil {
			return "", err
		}
		events = append(events, store.Event{ID: p.Events[i], Player: who, Data: b})
	}
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return id, s.store.AddPod(id, b, events)
}

// arm sets the clock of a locked pod. It only runs while somebody looks.
func (s *Server) arm(x *pod) {
	if x.timer != nil {
		x.timer.Stop()
		x.timer = nil
	}
	if x.p.Stage != "draft" || x.p.Long || len(x.watches) == 0 {
		return
	}
	x.timer = time.AfterFunc(time.Until(x.p.Due), func() {
		err := s.withPod(x.id, func(x *pod) (bool, error) {
			if x.p.Stage != "draft" || len(x.watches) == 0 || time.Until(x.p.Due) > 20*time.Millisecond {
				s.arm(x) // somebody was given more time
				return false, nil
			}
			return true, s.pass(x)
		})
		if err != nil {
			log.Printf("error: draft %s: %v", x.id, err)
		}
	})
}

// waits reports whether the packs have to wait for somebody. One who did not choose
// last time and is not here holds nobody up. Without a clock each pack moves on its own.
func (x *pod) waits() bool {
	if x.p.Long {
		return true
	}
	for i, who := range x.p.People {
		if x.p.Choosing(i) && (!x.p.Missed[i] || x.here(who)) {
			return true
		}
	}
	return false
}

// pass moves the packs on, and hands out what people drafted if those were the last.
func (s *Server) pass(x *pod) error {
	x.p.Pass(s.limitedCard)
	x.p.Due = time.Now().Add(x.p.Clock())
	return s.handOut(x)
}

// handOut gives people their decks if the draft has just ended.
func (s *Server) handOut(x *pod) error {
	if x.p.Stage == "draft" {
		return nil
	}
	for i, who := range x.p.People {
		if who == "" {
			continue
		}
		unlock := s.lockUser(who)
		err := s.keepEvent(x.p.Events[i], x.p.Part(i, x.id))
		unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// ---- the tournament

// ready notes that somebody would play the next game of their match, and starts it
// if their opponent would too. A long game starts as soon as both have their decks,
// since its players need not be there together. Against somebody who does not turn up, it can be
// started without them after a while, and then goes like any game whose player is away.
func (s *Server) ready(x *pod, seat int, on, alone bool) error {
	m := x.p.Pair(seat)
	if m == nil || x.p.Stage != "play" || m.Over() {
		return fail("there is nothing to play now")
	}
	if e, err := s.loadEvent(x.p.Events[seat], x.p.People[seat]); err != nil {
		return err
	} else if e.Stage == "build" {
		return fail("finish your deck first")
	}
	if m.Game != "" && s.playable(m.Game) {
		return nil
	}
	me := slices.Index(m.Seats[:], seat)
	foe := x.p.People[m.Seats[1-me]]
	if on && !m.Ready[me] && !m.Ready[1-me] {
		m.Since = time.Now()
	}
	m.Ready[me] = on
	if !on {
		return nil
	}
	if foe != "" && !m.Ready[1-me] && !(alone && x.patience(m) == 0) {
		if !x.p.Long {
			return nil
		}
		e, err := s.loadEvent(x.p.Events[m.Seats[1-me]], foe)
		if err != nil || e.Stage == "build" {
			return err
		}
	}
	seats, who := make([]engine.Seat, 2), make([]string, 2)
	for k, i := range m.Seats {
		if who[k] = x.p.People[i]; who[k] != "" {
			e, err := s.loadEvent(x.p.Events[i], who[k])
			if err != nil {
				return err
			}
			x.p.Deck(i, e.Seats[0].Deck, e.Seats[0].Leads)
		}
		y := x.p.Seats[i]
		seats[k] = engine.Seat{Name: y.Name, Deck: y.Deck, Leads: y.Leads, Life: x.p.Format().Life, Art: eventPictures(&x.p.Event, i)}
	}
	t := meta{Player: who, AI: -1, For: "pod", Ref: x.id, Long: x.p.Slow(), Friendly: x.p.Friendly, Place: x.p.Sets[0]}
	if foe == "" { // who always comes second
		t.Player[1], t.AI = who[0], 1
	}
	g, err := s.newGame(t, seats)
	if err != nil {
		return err
	}
	m.Game = g
	return nil
}

// unready sees to it that nobody in a tournament is ready with a deck that they are changing. It comes
// before the handler that changes it, since pods are locked before players.
func (s *Server) unready(next http.HandlerFunc) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if e, err := s.loadEvent(r.PathValue("id"), p.ID); err == nil && e.Pod != "" {
			err := s.withPod(e.Pod, func(x *pod) (bool, error) {
				me := x.p.Seat(p.ID)
				if me < 0 || x.p.Stage != "play" {
					return false, nil
				}
				m := x.p.Pair(me)
				if m == nil || m.Game != "" {
					return false, nil
				}
				at := slices.Index(m.Seats[:], me)
				was := m.Ready[at]
				m.Ready[at] = false
				return was, nil
			})
			if err != nil && !errors.As(err, &userError{}) { // the draft may be long gone
				reply(w, nil, err)
				return
			}
		}
		next(w, r)
	})
}

// patience is how long one who is ready has to wait before starting without the other.
func (x *pod) patience(m *limited.Pair) time.Duration {
	return max(0, grace-time.Since(m.Since))
}

// stuck are the matches of this round that hold somebody up who has played theirs, and
// how long until they can go on without those people. Someone who is around is waited for.
func (s *Server) stuck(x *pod, seat int) (l []*limited.Pair, left time.Duration) {
	if m := x.p.Pair(seat); x.p.Stage != "play" || x.p.Long || m == nil || !m.Over() {
		return nil, 0
	}
	round := x.p.Pairs[len(x.p.Pairs)-1]
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range round {
		m := &round[i]
		if m.Over() || x.p.People[m.Seats[0]] == "" {
			continue
		}
		last := x.from
		for _, k := range m.Seats {
			if at := s.seen[x.p.People[k]]; x.p.People[k] != "" && at.After(last) {
				last = at
			}
		}
		l = append(l, m)
		left = max(left, grace-time.Since(last))
	}
	return l, left
}

// goOn has those who hold up the round lose their matches, if they are gone.
func (s *Server) goOn(id, player string) error {
	type game struct {
		id, player string
		seat       int
	}
	var games []game
	round := 0
	check := func(x *pod) ([]*limited.Pair, error) {
		me := x.p.Seat(player)
		if me < 0 {
			return nil, fail("you have no seat in this draft")
		}
		l, left := s.stuck(x, me)
		if len(l) == 0 || left > 0 {
			return nil, fail("they still have time to come back")
		}
		return l, nil
	}
	// Between two people who are both gone, the one who is behind loses.
	loser := func(x *pod, m *limited.Pair) int {
		if x.p.People[m.Seats[1]] != "" && m.Wins[0] >= m.Wins[1] {
			return 1
		}
		return 0
	}
	err := s.withPod(id, func(x *pod) (bool, error) {
		l, err := check(x)
		round = len(x.p.Pairs)
		for _, m := range l {
			if k := loser(x, m); m.Game != "" {
				games = append(games, game{m.Game, x.p.People[m.Seats[k]], k})
			}
		}
		return false, err
	})
	if err != nil {
		return err
	}
	for _, g := range games {
		s.concede(g.id, g.player, g.seat)
	}
	return s.withPod(id, func(x *pod) (bool, error) {
		if len(x.p.Pairs) != round || x.p.Stage != "play" {
			return false, nil // that was enough
		}
		l, err := check(x)
		if err != nil {
			return false, err
		}
		for _, m := range l {
			x.p.Won(m, 1-loser(x, m), true)
		}
		return true, s.tellEvents(x)
	})
}

// concede gives up somebody's game. No pod may be locked.
func (s *Server) concede(game, player string, seat int) {
	if rm, err := s.room(game); err == nil {
		s.handleMove(rm, &conn{player: player, send: make(chan []byte, 8), cancel: func() {}}, fromBrowser{T: "concede", Seat: seat})
	}
}

// settlePod counts a finished game towards its match.
func (s *Server) settlePod(rm *room) error {
	return s.withPod(rm.meta.Ref, func(x *pod) (bool, error) {
		if x.p.Stage != "play" {
			return false, nil
		}
		round := x.p.Pairs[len(x.p.Pairs)-1]
		i := slices.IndexFunc(round, func(m limited.Pair) bool { return m.Game == rm.id })
		if i < 0 {
			return false, nil // it is counted already
		}
		x.p.Won(&round[i], rm.g.S.Winner, rm.deserter)
		return true, s.tellEvents(x)
	})
}

// tellEvents brings the events of the people at a locked pod up to date.
func (s *Server) tellEvents(x *pod) error {
	for i, who := range x.p.People {
		if who == "" {
			continue
		}
		err := func() error {
			defer s.lockUser(who)()
			e, err := s.loadEvent(x.p.Events[i], who)
			if err != nil {
				return err
			}
			x.p.Update(i, e)
			return s.keepEvent(x.p.Events[i], e)
		}()
		if err != nil {
			return err
		}
	}
	return nil
}

// playBots plays the matches of a locked pod in which there is no person, one after
// the other, on the side.
func (s *Server) playBots(x *pod) {
	if x.playing || x.gone || x.bots() == nil {
		return
	}
	x.playing = true
	go func() {
		for {
			var seats []engine.Seat
			x.mu.Lock()
			m := x.bots()
			if x.gone || m == nil {
				x.playing = false
				x.mu.Unlock()
				return
			}
			at := m.Seats
			for _, i := range at {
				y := x.p.Seats[i]
				seats = append(seats, engine.Seat{Name: y.Name, Deck: y.Deck, Leads: y.Leads, Life: x.p.Format().Life})
			}
			x.mu.Unlock()
			s.quiet <- struct{}{} // people come first, so only one such game is played at a time
			won := s.playOut(seats)
			<-s.quiet
			x.mu.Lock()
			if m := x.bots(); !x.gone && m != nil && m.Seats == at {
				x.p.Won(m, won, false)
				err := s.tellEvents(x)
				if err == nil {
					err = s.keepPod(x)
				}
				if err != nil {
					log.Printf("error: draft %s: %v", x.id, err)
					s.dropPod(x)
				}
			}
			x.mu.Unlock()
		}
	}()
}

// bots is a match of this round that only computer players have to play.
func (x *pod) bots() *limited.Pair {
	if x.p.Stage != "play" {
		return nil
	}
	round := x.p.Pairs[len(x.p.Pairs)-1]
	for i := range round {
		if m := &round[i]; !m.Over() && x.p.People[m.Seats[0]] == "" && x.p.People[m.Seats[1]] == "" {
			return m
		}
	}
	return nil
}

// playOut plays a game between two computer players and returns who won it.
func (s *Server) playOut(seats []engine.Seat) (winner int) {
	defer func() {
		if e := recover(); e != nil {
			log.Printf("error: a game between computer players: %v", e)
			winner = mrand.IntN(2)
		}
	}()
	g := engine.NewGame(s.cards.DB, newSeed(), seats)
	ais := [2]*ai.Player{{Seat: 0, Budget: 4 * time.Millisecond}, {Seat: 1, Budget: 4 * time.Millisecond}}
	until := time.Now().Add(time.Minute)
	for n := 0; g.D != nil && n < 6000 && time.Now().Before(until); n++ {
		p := g.D.Player
		sim, ok := g.ViewFor(p, nil).Open(s.cards.DB)
		if g.Submit(p, ais[p].Decide(sim, ok)) != nil {
			if g.D.Kind == "priority" {
				g.Submit(p, engine.Answer{Picks: []int{0}})
			} else {
				g.Submit(p, engine.Answer{})
			}
		}
	}
	if g.S.Over {
		return g.S.Winner
	}
	if g.S.Players[0].Life == g.S.Players[1].Life {
		return mrand.IntN(2)
	} else if g.S.Players[0].Life > g.S.Players[1].Life {
		return 0
	}
	return 1
}

// ---- pages

type podSeat struct {
	Name   string        `json:"name"`
	Avatar string        `json:"avatar,omitempty"`
	Person bool          `json:"person,omitempty"`
	Here   bool          `json:"here,omitempty"`
	Busy   bool          `json:"busy,omitempty"`   // still chooses cards, or builds a deck
	Packs  int           `json:"packs,omitempty"`  // how many wait for them, without a clock
	Colors string        `json:"colors,omitempty"` // of the deck, once it is over
	Leads  []engine.Lead `json:"leads,omitempty"`  // likewise
}

type podPair struct {
	limited.Pair
	Over bool `json:"over"`
	Live bool `json:"live,omitempty"` // a game is being played
}

type podView struct {
	T         string             `json:"t"`            // pod, or gone
	By        string             `json:"by,omitempty"` // who canceled it
	ID        string             `json:"id"`
	Stage     string             `json:"stage"`
	Kind      string             `json:"kind"`
	Sets      []string           `json:"sets"`
	Long      bool               `json:"long,omitempty"`
	Solo      bool               `json:"solo,omitempty"` // nobody else but the computer drafts along
	You       int                `json:"you"`
	Event     string             `json:"event"` // one's own
	Seats     []podSeat          `json:"seats"`
	Draft     *eventView         `json:"draft,omitempty"`
	Took      []int              `json:"took,omitempty"` // of the pack that one still sees
	Left      *int64             `json:"left,omitempty"` // milliseconds until the packs move on
	Rounds    [][]podPair        `json:"rounds,omitempty"`
	Of        int                `json:"of"`
	Standings []limited.Standing `json:"standings,omitempty"`
	Wait      *int64             `json:"wait,omitempty"`  // milliseconds until one's game can start without the other
	Stuck     *int64             `json:"stuck,omitempty"` // milliseconds until one can go on without those still playing
}

// viewPod is a locked pod as one player sees it.
func (s *Server) viewPod(x *pod, player string) (*podView, error) {
	me := x.p.Seat(player)
	if me < 0 {
		return &podView{T: "gone"}, nil
	}
	if x.p.By != "" {
		return &podView{T: "gone", By: x.p.By}, nil
	}
	v := &podView{T: "pod", ID: x.id, Stage: x.p.Stage, Kind: x.p.Kind, Long: x.p.Slow(), Solo: x.p.Solo, You: me, Event: x.p.Events[me], Of: 3}
	for _, c := range x.p.Sets {
		if n := s.setName(c); !slices.Contains(v.Sets, n) {
			v.Sets = append(v.Sets, n)
		}
	}
	for i, y := range x.p.Seats {
		who := x.p.People[i]
		z := podSeat{Name: y.Name, Avatar: x.faces[i], Person: who != "", Here: who != "" && x.here(who), Busy: x.p.Choosing(i)}
		if x.p.Lines != nil && !x.p.Solo {
			z.Packs = len(x.p.Lines[i])
		}
		if who != "" && x.p.Stage == "play" {
			e, err := s.loadEvent(x.p.Events[i], who)
			if err != nil {
				return nil, err
			}
			z.Busy = e.Stage == "build"
		}
		if x.p.Stage == "over" {
			var l []*limited.Card
			for _, n := range y.Deck {
				l = append(l, s.limitedCard("", n))
			}
			z.Colors, z.Leads = limited.Colors(l), y.Leads
		}
		v.Seats = append(v.Seats, z)
	}
	if x.p.Stage == "draft" {
		v.Draft, v.Took = s.viewEvent(v.Event, x.p.Part(me, x.id)), x.p.Takes[me]
		if !x.p.Long {
			ms := max(0, time.Until(x.p.Due).Milliseconds())
			v.Left = &ms
		}
		return v, nil
	}
	for r, round := range x.p.Pairs {
		var l []podPair
		for _, m := range round {
			y := podPair{Pair: m, Over: m.Over(), Live: m.Game != "" || r == len(x.p.Pairs)-1 && !m.Over() && x.p.People[m.Seats[0]] == ""}
			if !slices.Contains(m.Seats[:], me) {
				y.Game = ""
			}
			l = append(l, y)
		}
		v.Rounds = append(v.Rounds, l)
	}
	v.Standings = x.p.Standings()
	if m := x.p.Pair(me); x.p.Stage == "play" && !x.p.Long && m.Game == "" && m.Ready[slices.Index(m.Seats[:], me)] {
		ms := x.patience(m).Milliseconds()
		v.Wait = &ms
	}
	if l, left := s.stuck(x, me); len(l) > 0 {
		ms := left.Milliseconds()
		v.Stuck = &ms
	}
	return v, nil
}

// handlePod does what somebody at a pod wants and shows it to them.
func (s *Server) handlePod(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Take   []int
		Have   int // how many cards they have, so that a late click does not choose from the next pack
		Ready  *bool
		Alone  bool
		Leave  bool
		Cancel bool // for everybody
		GoOn   bool // without those who are gone
	}
	err := read(w, r, &in)
	if err != nil {
		reply(w, nil, err)
		return
	}
	id := r.PathValue("id")
	if in.Leave {
		reply(w, nil, s.leavePod(id, p.ID))
		return
	}
	if in.Cancel {
		reply(w, nil, s.cancelPod(id, p))
		return
	}
	if in.GoOn {
		if err := s.goOn(id, p.ID); err != nil {
			reply(w, nil, err)
			return
		}
	}
	var v *podView
	err = s.withPod(id, func(x *pod) (changed bool, err error) {
		me := x.p.Seat(p.ID)
		if me < 0 {
			return false, fail("you have no seat in this draft")
		}
		switch {
		case in.Take != nil:
			if x.p.Stage != "draft" || in.Have != len(x.p.Seats[me].Pool) {
				break
			}
			if x.p.Long {
				if err := x.p.Take(me, in.Take, s.limitedCard); err != nil {
					return false, userError{err}
				}
				changed, err = true, s.handOut(x)
				break
			}
			if err := x.p.Choose(me, in.Take); err != nil {
				return false, userError{err}
			}
			if changed = true; !x.waits() {
				err = s.pass(x)
			}
		case in.Ready != nil:
			changed, err = true, s.ready(x, me, *in.Ready, in.Alone)
		}
		if err != nil {
			return false, err
		}
		v, err = s.viewPod(x, p.ID)
		return changed, err
	})
	reply(w, v, err)
}

// leavePod gives somebody's seat to the computer.
func (s *Server) leavePod(id, player string) error {
	game, at := "", 0
	err := s.withPod(id, func(x *pod) (bool, error) {
		me := x.p.Seat(player)
		if me < 0 {
			return false, fail("you have no seat in this draft")
		}
		if x.p.Stage == "play" {
			m := x.p.Pair(me)
			game, at = m.Game, slices.Index(m.Seats[:], me)
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	if game != "" { // rooms come before pods
		s.concede(game, player, at)
	}
	return s.withPod(id, func(x *pod) (bool, error) {
		me := x.p.Seat(player)
		if me < 0 {
			return false, nil
		}
		own := x.p.Events[me]
		if x.p.Stage == "draft" || x.p.Stage == "play" {
			drafts := x.p.Stage == "draft"
			x.p.Leave(me, s.limitedCard)
			if drafts && x.p.Stage != "draft" {
				if err := s.handOut(x); err != nil {
					return false, err
				}
			} else if drafts && slices.ContainsFunc(x.p.People, func(p string) bool { return p != "" }) && !x.waits() {
				if err := s.pass(x); err != nil {
					return false, err
				}
			}
		}
		defer s.lockUser(player)()
		e, err := s.loadEvent(own, player)
		if err != nil {
			return false, err
		}
		e.Drop()
		return true, s.keepEvent(own, e)
	})
}

// handlePodSocket shows somebody their pod for as long as they look.
func (s *Server) handlePodSocket(w http.ResponseWriter, r *http.Request, p *store.Player) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return // Accept has replied
	}
	defer ws.CloseNow()
	ctx := ws.CloseRead(r.Context())
	say := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		wc, done := context.WithTimeout(ctx, patience)
		defer done()
		return ws.Write(wc, websocket.MessageText, b)
	}
	me := &watch{player: p.ID, poke: make(chan struct{}, 1)}
	id := r.PathValue("id")
	var x *pod
	var v *podView
	err = s.withPod(id, func(y *pod) (bool, error) {
		x = y
		if x.p.Seat(p.ID) < 0 {
			return false, fail("you have no seat in this draft")
		}
		x.faces[x.p.Seat(p.ID)] = p.Avatar
		x.watches[me] = true
		if soon := time.Now().Add(settleIn); x.p.Stage == "draft" && x.p.Due.Before(soon) && len(x.watches) == 1 {
			x.p.Due = soon
		}
		x.show()
		s.arm(x)
		s.playBots(x)
		return false, nil
	})
	if errors.As(err, &userError{}) {
		say(podView{T: "gone"})
		ws.Close(websocket.StatusNormalClosure, "")
		return
	} else if err != nil {
		return
	}
	defer func() {
		x.mu.Lock()
		delete(x.watches, me)
		x.used = time.Now()
		gone := x.gone
		x.show()
		x.mu.Unlock()
		if gone {
			return
		}
		err := s.withPod(id, func(x *pod) (bool, error) {
			// Those who are left may only have waited for this one.
			if x.p.Stage != "draft" || len(x.watches) == 0 || x.waits() {
				return false, nil
			}
			return true, s.pass(x)
		})
		if err != nil {
			log.Printf("error: draft %s: %v", id, err)
		}
	}()
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-me.poke:
			x.mu.Lock()
			gone := x.gone
			if !gone {
				v, err = s.viewPod(x, p.ID)
			}
			x.mu.Unlock()
			if gone || err != nil || say(v) != nil {
				return // the page connects again
			}
			if v.T == "gone" {
				ws.Close(websocket.StatusNormalClosure, "")
				return
			}
		case <-ping.C:
			s.saw(p.ID)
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
