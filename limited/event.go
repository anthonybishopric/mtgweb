package limited

import (
	"errors"
	"math/rand/v2"
	"slices"
)

// Cards looks up what the AI needs to know of a card, as it is scored in a set.
type Cards func(set, name string) *Card

// Picked is a card with the set it was opened in, which decides its score.
type Picked struct {
	Name string `json:"n"`
	Set  string `json:"s"`
}

// Seat is somebody at the draft table. The first seat is the person's; the
// others are played by the computer.
type Seat struct {
	Name string   `json:"name"`
	Pool []Picked `json:"pool"`
	Deck []string `json:"deck,omitempty"`
}

// Match is a best-of-three against one of the other seats.
type Match struct {
	Seat int    `json:"seat"`
	Wins [2]int `json:"wins"`           // the person's, then the opponent's
	Game string `json:"game,omitempty"` // being played now
}

// Over reports whether somebody has won two games.
func (m *Match) Over() bool { return m.Wins[0] >= 2 || m.Wins[1] >= 2 }

// Event is a draft or a sealed tournament, from the first pack to the last
// match. It holds everything about it, so saving it is saving the event.
type Event struct {
	Kind    string       `json:"kind"`  // draft or sealed
	Sets    []string     `json:"sets"`  // the set of each pack, in the order they are opened
	Stage   string       `json:"stage"` // draft, build, play or over
	Seats   []Seat       `json:"seats"`
	Round   int          `json:"round"`             // which pack is going round
	Packs   [][]Picked   `json:"packs,omitempty"`   // the pack in front of each seat
	Waiting [][][]Picked `json:"waiting,omitempty"` // packs to be opened, by round and seat
	Matches []Match      `json:"matches,omitempty"` // the last one is being played
	Rounds  int          `json:"rounds"`            // how many matches there are
	Order   []int        `json:"order,omitempty"`   // the opponents to come
}

var (
	errStage = errors.New("this event is past that")
	errCard  = errors.New("that card is not there to take")
)

const (
	table      = 8
	matches    = 3
	sealedSize = 6
)

var names = []string{"Mirela", "Oskar", "Tamsin", "Bertrand", "Yuki", "Ines", "Caspian", "Odalys", "Rafe", "Sunniva", "Teodor", "Wren", "Zahra", "Ludo", "Priya", "Anselm"}

// NewEvent opens the packs. A draft takes a set for each of three rounds; a
// sealed event takes one for each of six packs.
func NewEvent(kind, player string, sets []*Set, r *rand.Rand, cards Cards) (*Event, error) {
	e := &Event{Kind: kind, Stage: "draft", Rounds: matches, Seats: []Seat{{Name: player}}}
	want := map[string]int{"draft": 3, "sealed": sealedSize}[kind]
	if want == 0 || len(sets) != want {
		return nil, errors.New("choose a set for every pack")
	}
	for _, i := range r.Perm(len(names))[:table-1] {
		e.Seats = append(e.Seats, Seat{Name: names[i]})
	}
	for _, i := range r.Perm(table - 1)[:matches] {
		e.Order = append(e.Order, i+1)
	}
	for _, s := range sets {
		e.Sets = append(e.Sets, s.Code)
		var round [][]Picked
		for range table {
			var pack []Picked
			for _, n := range s.Open(r) {
				pack = append(pack, Picked{n, s.Code})
			}
			round = append(round, pack)
		}
		// Every pack of a round has the same size, or somebody would be left without a card.
		size := len(round[0])
		for _, p := range round {
			size = min(size, len(p))
		}
		for i := range round {
			round[i] = round[i][:size]
		}
		e.Waiting = append(e.Waiting, round)
	}
	if kind == "sealed" {
		for _, round := range e.Waiting {
			for i, p := range round {
				e.Seats[i].Pool = append(e.Seats[i].Pool, p...)
			}
		}
		e.Waiting = nil
		e.build(cards)
		return e, nil
	}
	e.open()
	return e, nil
}

func (e *Event) open() {
	e.Packs, e.Waiting = e.Waiting[0], e.Waiting[1:]
	e.Round++
}

func lookup(l []Picked, cards Cards) (out []*Card) {
	for _, p := range l {
		out = append(out, cards(p.Set, p.Name))
	}
	return
}

// Pick takes a card of the pack in front of the person. Everybody else picks at
// the same time, and the packs move on.
func (e *Event) Pick(i int, cards Cards) error {
	if e.Stage != "draft" {
		return errStage
	}
	if i < 0 || i >= len(e.Packs[0]) {
		return errCard
	}
	for s := range e.Seats {
		seat := &e.Seats[s]
		k := i
		if s > 0 {
			k = Pick(lookup(e.Packs[s], cards), lookup(seat.Pool, cards))
		}
		seat.Pool = append(seat.Pool, e.Packs[s][k])
		e.Packs[s] = slices.Delete(slices.Clone(e.Packs[s]), k, k+1)
	}
	switch {
	case len(e.Packs[0]) > 0: // to the left, then to the right, then to the left
		if e.Round%2 == 1 {
			e.Packs = append(e.Packs[len(e.Packs)-1:], e.Packs[:len(e.Packs)-1]...)
		} else {
			e.Packs = append(slices.Clone(e.Packs[1:]), e.Packs[0])
		}
	case len(e.Waiting) > 0:
		e.open()
	default:
		e.Packs = nil
		e.build(cards)
	}
	return nil
}

// build has the computer players make their decks, and lets the person make theirs.
func (e *Event) build(cards Cards) {
	e.Stage = "build"
	for i := range e.Seats[1:] {
		s := &e.Seats[i+1]
		s.Deck = Build(lookup(s.Pool, cards))
	}
}

// SetDeck stores the person's deck, which may change between games.
func (e *Event) SetDeck(deck []string) error {
	if e.Stage != "build" && e.Stage != "play" {
		return errStage
	}
	if len(deck) < DeckSize {
		return errors.New("a deck needs at least 40 cards")
	}
	if len(deck) > 250 {
		return errors.New("that deck is too large")
	}
	have := map[string]int{}
	for _, p := range e.Seats[0].Pool {
		have[p.Name]++
	}
	for _, n := range deck {
		if have[n]--; have[n] < 0 && !isBasic(n) {
			return errors.New("you do not have that many of " + n)
		}
	}
	e.Seats[0].Deck = deck
	if e.Stage == "build" {
		e.Stage = "play"
	}
	return nil
}

// Next is the match to play: the current one, or the one after it.
func (e *Event) Next() (*Match, error) {
	if e.Stage != "play" {
		return nil, errStage
	}
	if n := len(e.Matches); n == 0 || e.Matches[n-1].Over() {
		e.Matches = append(e.Matches, Match{Seat: e.Order[n]})
	}
	return &e.Matches[len(e.Matches)-1], nil
}

// Result records who won a game: 0 for the person, 1 for the opponent, -1 for a
// draw, which is played again. It reports false if the game is not the current one.
func (e *Event) Result(game string, winner int) bool {
	if len(e.Matches) == 0 {
		return false
	}
	m := &e.Matches[len(e.Matches)-1]
	if m.Game != game {
		return false
	}
	m.Game = ""
	if winner >= 0 {
		m.Wins[winner]++
	}
	if m.Over() && len(e.Matches) >= e.Rounds {
		e.Stage = "over"
	}
	return true
}

// Drop ends the event early.
func (e *Event) Drop() { e.Stage, e.Packs, e.Waiting = "over", nil, nil }

// Record counts the matches won and lost.
func (e *Event) Record() (won, lost int) {
	for _, m := range e.Matches {
		if m.Wins[0] >= 2 {
			won++
		} else if m.Wins[1] >= 2 {
			lost++
		}
	}
	return
}
