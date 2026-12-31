package limited

import (
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/engine"
)

// Pod is a table of eight that several people draft at, with computer players in
// the other seats, and the tournament that follows: three rounds in which those
// play each other who have done equally well, so that one of the eight wins all.
type Pod struct {
	Event              // of everybody; the packs and pools are by seat
	People   []string  `json:"people"`             // the player in each seat, or empty for the computer
	Events   []string  `json:"events"`             // each person's own event, see Part
	Takes    [][]int   `json:"takes"`              // what people chose of the packs in front of them, or null
	Missed   []bool    `json:"missed"`             // who did not choose in time
	Long     bool      `json:"long,omitempty"`     // without a clock, see Line
	Friendly bool      `json:"friendly,omitempty"` // the first mulligan of each game is free
	Due      time.Time `json:"due"`                // when the packs move on in any case
	Pairs    [][]Pair  `json:"pairs,omitempty"`    // by round
	Lots     []int     `json:"lots,omitempty"`     // an order drawn by lot, for want of a better one
	// Without a clock nobody waits for the whole table: whoever has chosen passes the
	// pack on, and it lines up at the next seat. These are the packs at each seat, the
	// next one to choose from first, instead of Packs.
	Lines [][][]Picked `json:"lines,omitempty"`
	By    string       `json:"by,omitempty"` // who canceled it, which is a stage of its own
}

// Pair is a match of the tournament. If one of the two is a person, that is the first.
type Pair struct {
	Seats [2]int    `json:"seats"`
	Wins  [2]int    `json:"wins"`
	Drawn int       `json:"drawn,omitempty"`
	Need  int       `json:"need"`
	Game  string    `json:"game,omitempty"` // being played now
	Ready [2]bool   `json:"ready"`          // for the next game
	Since time.Time `json:"since"`          // when the first of them was
}

// Over reports whether somebody has won.
func (p *Pair) Over() bool { return max(p.Wins[0], p.Wins[1]) >= p.Need }

// Person is somebody who sits down at a pod.
type Person struct{ ID, Name string }

const podRounds = 3

// NewPod seats people at random among computer players. It drafts a cube if there is one, and otherwise the
// sets, of which six make it a sealed tournament.
func NewPod(people []Person, sets []*Set, cube *Cube, r *rand.Rand, cards Cards) (*Pod, error) {
	if len(people) == 0 || len(people) > table {
		return nil, errors.New("one to eight people can draft together")
	}
	var e *Event
	var err error
	if cube != nil {
		e, err = NewCube("", cube, r)
	} else {
		kind := "draft"
		if len(sets) == sealedSize {
			kind = "sealed"
		}
		e, err = NewEvent(kind, "", sets, r, cards)
	}
	if err != nil {
		return nil, err
	}
	p := &Pod{Event: *e, People: make([]string, table), Events: make([]string, table), Takes: make([][]int, table), Missed: make([]bool, table), Lots: r.Perm(table)}
	free := slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return slices.ContainsFunc(e.Seats[1:], func(s Seat) bool { return s.Name == n })
	})
	p.Seats[0].Name = free[r.IntN(len(free))] // the first seat was made for a person
	for i, k := range r.Perm(table)[:len(people)] {
		p.People[k], p.Seats[k].Name, p.Seats[k].Person = people[i].ID, people[i].Name, true
	}
	p.Solo = len(people) == 1
	if p.Stage == "build" { // there is nothing to choose
		p.build(cards, 0)
		p.Stage = "play"
		p.pair()
	}
	return p, nil
}

// Slow reports whether people are expected to take their time, rather than that there
// is only nobody to keep waiting.
func (p *Pod) Slow() bool { return p.Long && !p.Solo }

// Seat is where a player sits, or -1.
func (p *Pod) Seat(player string) int {
	if player == "" {
		return -1
	}
	return slices.Index(p.People, player)
}

// Choose notes what somebody takes. They can change their mind until everybody has chosen.
func (p *Pod) Choose(seat int, take []int) error {
	if err := p.canTake(seat, take); err != nil {
		return err
	}
	p.Takes[seat], p.Missed[seat] = slices.Clone(take), false
	return nil
}

// Choosing reports whether a seat has a person with a pack who has not chosen.
func (p *Pod) Choosing(seat int) bool {
	if p.Lines != nil {
		return p.People[seat] != "" && len(p.Lines[seat]) > 0
	}
	return p.Stage == "draft" && p.People[seat] != "" && p.Takes[seat] == nil
}

// Line has a draft without a clock begin, or go on from when all packs still moved at once.
func (p *Pod) Line(cards Cards) {
	if !p.Long || p.Stage != "draft" || p.Lines != nil {
		return
	}
	p.deal()
	for i, take := range p.Takes {
		if take != nil {
			p.hand(i, take)
		}
	}
	p.Takes, p.Missed = make([][]int, table), make([]bool, table)
	p.flow(cards)
}

// deal puts the packs that were just opened in front of the seats.
func (p *Pod) deal() {
	p.Lines = make([][][]Picked, table)
	for i, pack := range p.Packs {
		p.Lines[i] = [][]Picked{pack}
	}
	p.Packs = nil
}

// Take takes cards of the first pack at somebody's seat and passes it on, in a draft without a clock.
func (p *Pod) Take(seat int, take []int, cards Cards) error {
	if p.Stage != "draft" || p.Lines == nil {
		return errStage
	} else if len(p.Lines[seat]) == 0 {
		return errCard
	} else if err := p.canTakeOf(p.Lines[seat][0], take); err != nil {
		return err
	}
	p.hand(seat, take)
	p.flow(cards)
	return nil
}

// hand passes the first pack at a seat on to the next one, without the cards that are taken.
func (p *Pod) hand(seat int, take []int) {
	left := p.keep(seat, p.Lines[seat][0], take)
	p.Lines[seat] = p.Lines[seat][1:]
	if len(left) == 0 {
		return
	}
	next := (seat + 1) % table
	if p.Round%2 == 0 {
		next = (seat + table - 1) % table
	}
	p.Lines[next] = append(p.Lines[next], left)
}

// flow has the computer choose, and people where there is no choice, until everything
// waits for people. The next packs are opened when everybody is done with the last.
func (p *Pod) flow(cards Cards) {
	for {
		moved := false
		for i := range p.Lines {
			for len(p.Lines[i]) > 0 {
				pack := p.Lines[i][0]
				if p.People[i] != "" && len(pack) > p.Format().Take {
					break
				}
				p.hand(i, p.choice(i, pack, cards))
				moved = true
			}
		}
		if moved {
			continue
		}
		if slices.ContainsFunc(p.Lines, func(l [][]Picked) bool { return len(l) > 0 }) {
			return
		}
		if len(p.Waiting) == 0 {
			p.Lines, p.Stage = nil, "play"
			p.build(cards, 0)
			p.pair()
			return
		}
		p.open()
		p.deal()
	}
}

// Pass moves the packs on, where there is a clock. The computer chooses for people who have not. Once the
// packs are empty everybody gets a deck, which people can change, and the first round begins.
func (p *Pod) Pass(cards Cards) {
	for i := range p.People {
		p.Missed[i] = p.Choosing(i)
	}
	for {
		done := p.pass(p.Takes, cards)
		p.Takes = make([][]int, table)
		if done {
			p.build(cards, 0)
			p.Stage = "play"
			p.pair()
			return
		}
		if len(p.Packs[0]) > p.Format().Take {
			return
		} // or there is nothing left to choose
	}
}

// Clock is how long people have for the packs in front of them.
func (p *Pod) Clock() time.Duration {
	if p.Stage != "draft" || p.Lines != nil {
		return 0
	}
	return time.Duration(20+4*len(p.Packs[0])) * time.Second
}

// Leave gives a person's seat, their cards and their deck to the computer.
func (p *Pod) Leave(seat int, cards Cards) {
	p.People[seat], p.Takes[seat], p.Seats[seat].Person = "", nil, false
	if n := len(p.Pairs); n > 0 {
		for i := range p.Pairs[n-1] {
			if x := &p.Pairs[n-1][i]; !x.Over() && slices.Contains(x.Seats[:], seat) {
				x.Game, x.Ready = "", [2]bool{}
				p.order(x)
			}
		}
	}
	if p.Lines != nil && slices.ContainsFunc(p.People, func(who string) bool { return who != "" }) {
		p.flow(cards)
	}
}

// order puts the person first.
func (p *Pod) order(x *Pair) {
	if p.People[x.Seats[0]] == "" && p.People[x.Seats[1]] != "" {
		x.Seats[0], x.Seats[1] = x.Seats[1], x.Seats[0]
		x.Wins[0], x.Wins[1] = x.Wins[1], x.Wins[0]
	}
}

// Cancel ends the draft for everybody.
func (p *Pod) Cancel(by string) {
	p.Stage, p.By, p.Packs, p.Lines, p.Waiting = "canceled", by, nil, nil, nil
}

// Forget takes out a game that nobody won because it was given up for all. It can be played again.
func (p *Pod) Forget(game string) (found bool) {
	for _, round := range p.Pairs {
		for i := range round {
			if x := &round[i]; x.Game == game {
				x.Game, x.Ready, found = "", [2]bool{}, true
			}
		}
	}
	return
}

// Part is the event as somebody has it who sits first in it.
func (p *Pod) Part(seat int, id string) *Event {
	e := p.Event
	turn := func(i int) int { return (seat + i) % table }
	e.Pod, e.Rounds, e.Order = id, podRounds, nil
	e.Seats, e.Packs, e.Waiting, e.Matches = make([]Seat, table), nil, nil, nil
	for i := range table {
		e.Seats[i] = p.Seats[turn(i)]
		if p.Stage == "draft" && p.Lines == nil {
			e.Packs = append(e.Packs, p.Packs[turn(i)])
		}
	}
	if p.Lines != nil && len(p.Lines[seat]) > 0 {
		e.Packs = p.Lines[seat][:1]
	}
	e.Seats[0].Person = false
	if p.Stage != "draft" {
		e.Stage = "build"
	}
	p.Update(seat, &e)
	return &e
}

// Update brings the matches of somebody's own event up to date.
func (p *Pod) Update(seat int, e *Event) {
	e.Matches = nil
	for _, round := range p.Pairs {
		for _, x := range round {
			me := slices.Index(x.Seats[:], seat)
			if me < 0 || x.Wins[0]+x.Wins[1]+x.Drawn == 0 {
				continue
			}
			e.Matches = append(e.Matches, Match{Seat: (x.Seats[1-me] - seat + table) % table, Need: x.Need, Wins: [2]int{x.Wins[me], x.Wins[1-me]}, Drawn: x.Drawn})
		}
	}
	if p.Stage == "over" {
		e.Fresh = e.Fresh || e.Stage != "over"
		e.Stage = "over"
	}
}

// Pair finds the match that a seat plays in this round.
func (p *Pod) Pair(seat int) *Pair {
	if len(p.Pairs) == 0 {
		return nil
	}
	now := p.Pairs[len(p.Pairs)-1]
	i := slices.IndexFunc(now, func(x Pair) bool { return slices.Contains(x.Seats[:], seat) })
	return &now[i]
}

// Won notes who won a game of a match of this round, by their place in it, or -1 for a
// draw. With all, that decides the match. The next round begins when the last match is over.
func (p *Pod) Won(x *Pair, winner int, all bool) {
	if x.Over() {
		return
	}
	x.Game, x.Ready = "", [2]bool{}
	switch {
	case winner < 0:
		x.Drawn++
	case all:
		x.Wins[winner] = x.Need
	default:
		x.Wins[winner]++
	}
	if slices.ContainsFunc(p.Pairs[len(p.Pairs)-1], func(x Pair) bool { return !x.Over() }) {
		return
	}
	if len(p.Pairs) == podRounds {
		p.Stage = "over"
		return
	}
	p.pair()
}

// pair begins a round.
func (p *Pod) pair() {
	var order []int
	if len(p.Pairs) == 0 { // everybody meets who sat opposite
		for i := range table / 2 {
			order = append(order, i, i+table/2)
		}
	} else {
		var all []int
		for _, s := range p.Standings() {
			all = append(all, s.Seat)
		}
		met := map[[2]int]bool{}
		for _, round := range p.Pairs {
			for _, x := range round {
				met[x.Seats], met[[2]int{x.Seats[1], x.Seats[0]}] = true, true
			}
		}
		if order = match(all, met); order == nil {
			order = all
		}
	}
	var round []Pair
	for i := 0; i < len(order); i += 2 {
		x := Pair{Seats: [2]int{order[i], order[i+1]}, Need: p.Format().Games}
		p.order(&x)
		round = append(round, x)
	}
	p.Pairs = append(p.Pairs, round)
}

// match pairs seats, the best first, with the nearest that they have not met.
func match(left []int, met map[[2]int]bool) []int {
	if len(left) == 0 {
		return []int{}
	}
	for i := 1; i < len(left); i++ {
		if met[[2]int{left[0], left[i]}] {
			continue
		}
		rest := slices.Concat(left[1:i], left[i+1:])
		if more := match(rest, met); more != nil {
			return append([]int{left[0], left[i]}, more...)
		}
	}
	return nil
}

// Standing is how a seat does in the tournament.
type Standing struct {
	Seat  int    `json:"seat"`
	Won   int    `json:"won"` // matches
	Lost  int    `json:"lost"`
	Games [2]int `json:"games"` // won and lost
	Foes  int    `json:"foes"`  // matches won by those they have met
}

// Standings lists the seats, the best first: by matches won, then by how well their
// opponents did, then by games, and then by lot.
func (p *Pod) Standings() []Standing {
	out := make([]Standing, table)
	for i := range out {
		out[i].Seat = i
	}
	for _, round := range p.Pairs {
		for _, x := range round {
			for k, s := range x.Seats {
				out[s].Games[0] += x.Wins[k]
				out[s].Games[1] += x.Wins[1-k]
				if x.Over() {
					if x.Wins[k] > x.Wins[1-k] {
						out[s].Won++
					} else {
						out[s].Lost++
					}
				}
			}
		}
	}
	won := make([]int, table)
	for i := range out {
		won[i] = out[i].Won
	}
	for _, round := range p.Pairs {
		for _, x := range round {
			if x.Over() {
				out[x.Seats[0]].Foes += won[x.Seats[1]]
				out[x.Seats[1]].Foes += won[x.Seats[0]]
			}
		}
	}
	slices.SortFunc(out, func(a, b Standing) int {
		for _, d := range []int{b.Won - a.Won, a.Lost - b.Lost, b.Foes - a.Foes, (b.Games[0] - b.Games[1]) - (a.Games[0] - a.Games[1])} {
			if d != 0 {
				return d
			}
		}
		return p.Lots[a.Seat] - p.Lots[b.Seat]
	})
	return out
}

// Deck is what a seat plays with.
func (p *Pod) Deck(seat int, deck []string, leads []engine.Lead) {
	p.Seats[seat].Deck, p.Seats[seat].Leads = deck, leads
}
