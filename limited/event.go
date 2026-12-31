package limited

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/anthonybishopric/mtgweb/engine"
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
	// Leads are the commanders, which are not counted in the deck.
	Leads []engine.Lead `json:"leads,omitempty"`
	// Person is somebody other than the owner of the event who is no computer player.
	Person bool `json:"person,omitempty"`
}

// Match is played against one of the other seats.
type Match struct {
	Seat  int    `json:"seat"`
	Need  int    `json:"need"`            // how many games win it
	Wins  [2]int `json:"wins"`            // the person's, then the opponent's
	Drawn int    `json:"drawn,omitempty"` // games that nobody won, which are played again
	Game  string `json:"game,omitempty"`  // being played now
}

// Over reports whether somebody has won.
func (m *Match) Over() bool { return m.won(0) || m.won(1) }

func (m *Match) won(p int) bool {
	need := m.Need
	if need == 0 { // from when every match was the best of three
		need = 2
	}
	return m.Wins[p] >= need
}

// Rival is another seat, played outside the matches as often as the person likes.
type Rival struct {
	Seat  int    `json:"seat"`
	Games [3]int `json:"games"`          // won, lost and drawn
	Game  string `json:"game,omitempty"` // being played now
}

// Commander is the kind of event that a cube is drafted for.
const Commander = "commander"

// Format is what the kinds of event differ in.
type Format struct {
	Take  int  `json:"take"`  // cards picked at a time
	Deck  int  `json:"deck"`  // cards in a deck
	Exact bool `json:"exact"` // no more than that, either
	Games int  `json:"games"` // how many win a match
	Life  int  `json:"life"`
	Leads bool `json:"leads"` // decks have commanders
}

var formats = map[string]Format{
	"draft":   {Take: 1, Deck: DeckSize, Games: 2, Life: 20},
	"sealed":  {Take: 1, Deck: DeckSize, Games: 2, Life: 20},
	Commander: {Take: 2, Deck: commanderShape.size, Exact: true, Games: 1, Life: 40, Leads: true},
}

// Format is that of the event.
func (e *Event) Format() Format { return formats[e.Kind] }

// Event is a draft or a sealed tournament, from the first pack to the last
// match. It holds everything about it, so saving it is saving the event.
type Event struct {
	Kind    string       `json:"kind"`  // draft, sealed or commander
	Sets    []string     `json:"sets"`  // the set of each pack, in the order they are opened
	Stage   string       `json:"stage"` // draft, build, play or over
	Seats   []Seat       `json:"seats"`
	Round   int          `json:"round"`             // which pack is going round
	Packs   [][]Picked   `json:"packs,omitempty"`   // the pack in front of each seat
	Waiting [][][]Picked `json:"waiting,omitempty"` // packs to be opened, by round and seat
	Matches []Match      `json:"matches,omitempty"` // the last one is being played
	Rounds  int          `json:"rounds"`            // how many matches there are
	Order   []int        `json:"order,omitempty"`   // the opponents to come
	Given   int          `json:"given,omitempty"`   // how many cards everybody began with
	Rivals  []Rival      `json:"rivals,omitempty"`  // those met outside the matches
	Pod     string       `json:"pod,omitempty"`     // the draft that this is one's own part of; one from before all had one has none
	Solo    bool         `json:"solo,omitempty"`    // that draft began with one person
	Fresh   bool         `json:"fresh,omitempty"`   // it ended, and the person has not seen how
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
	want := map[string]int{"draft": 3, "sealed": sealedSize}[kind]
	if want == 0 || len(sets) != want {
		return nil, errors.New("choose a set for every pack")
	}
	e := seat(kind, player, r)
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
		e.Stage = "build"
		e.build(cards, 1)
		return e, nil
	}
	e.open()
	return e, nil
}

// seat sits a person down with seven others.
func seat(kind, player string, r *rand.Rand) *Event {
	e := &Event{Kind: kind, Stage: "draft", Rounds: matches, Seats: []Seat{{Name: player}}}
	for _, i := range r.Perm(len(names))[:table-1] {
		e.Seats = append(e.Seats, Seat{Name: names[i]})
	}
	for _, i := range r.Perm(table - 1)[:matches] {
		e.Order = append(e.Order, i+1)
	}
	return e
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

// Pick takes cards of the pack in front of the person, as many as the format
// says. Everybody else picks at the same time, and the packs move on.
func (e *Event) Pick(take []int, cards Cards) error {
	if err := e.canTake(0, take); err != nil {
		return err
	}
	if e.pass([][]int{take}, cards) {
		e.Stage = "build"
		e.build(cards, 1)
	}
	return nil
}

// canTake reports what is wrong with taking some cards of the pack in front of a seat.
func (e *Event) canTake(seat int, take []int) error {
	if e.Stage != "draft" || seat >= len(e.Packs) {
		return errStage
	}
	return e.canTakeOf(e.Packs[seat], take)
}

func (e *Event) canTakeOf(pack []Picked, take []int) error {
	if n := min(e.Format().Take, len(pack)); len(take) != n {
		return fmt.Errorf("take %d cards", n)
	}
	for i, k := range take {
		if k < 0 || k >= len(pack) || slices.Contains(take[:i], k) {
			return errCard
		}
	}
	return nil
}

// pass has every seat take its cards, which the computer chooses where takes has none,
// and moves the packs on. It reports whether that was the last of them.
func (e *Event) pass(takes [][]int, cards Cards) bool {
	for s := range e.Seats {
		var mine []int
		if s < len(takes) {
			mine = takes[s]
		}
		if mine == nil {
			mine = e.choice(s, e.Packs[s], cards)
		}
		e.Packs[s] = e.keep(s, e.Packs[s], mine)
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
		return true
	}
	return false
}

// choice is what the computer takes of a pack for a seat.
func (e *Event) choice(seat int, pack []Picked, cards Cards) (take []int) {
	order := Rank
	if e.Format().Leads {
		order = RankCommander
	}
	for _, x := range order(lookup(pack, cards), lookup(e.Seats[seat].Pool, cards))[:min(e.Format().Take, len(pack))] {
		take = append(take, x.Card)
	}
	return
}

// keep gives a seat cards of a pack, and returns the others.
func (e *Event) keep(seat int, pack []Picked, take []int) (left []Picked) {
	for k, c := range pack {
		if slices.Contains(take, k) {
			e.Seats[seat].Pool = append(e.Seats[seat].Pool, c)
		} else {
			left = append(left, c)
		}
	}
	return
}

// build has the computer make the decks of all seats from one on.
func (e *Event) build(cards Cards, from int) {
	for i := from; i < len(e.Seats); i++ {
		s := &e.Seats[i]
		if pool := lookup(s.Pool, cards); e.Format().Leads {
			d := BuildCommander(pool)
			s.Deck, s.Leads = d.Deck, d.Leads
		} else {
			s.Deck = Build(pool)
		}
	}
}

// Built reports whether the computer players have decks, which they do from the
// end of the draft on. A person who leaves before that has nobody to play.
func (e *Event) Built() bool { return len(e.Seats) > 1 && len(e.Seats[1].Deck) > 0 }

// SetDeck stores the person's deck and its commanders, which may change between
// games, and after the event for those against rivals.
func (e *Event) SetDeck(deck []string, leads []engine.Lead, cards Cards) error {
	if e.Stage != "build" && e.Stage != "play" && !(e.Stage == "over" && e.Built()) {
		return errStage
	}
	f := e.Format()
	if len(deck) < f.Deck || f.Exact && len(deck) > f.Deck {
		return fmt.Errorf("a deck needs %s%d cards", map[bool]string{true: "exactly ", false: "at least "}[f.Exact], f.Deck)
	}
	if len(deck) > 250 {
		return errors.New("that deck is too large")
	}
	have := map[string]int{}
	for _, p := range e.Seats[0].Pool {
		have[p.Name]++
	}
	free := func(n string) bool { return isBasic(n) }
	if f.Leads {
		colors, err := CheckLeads(leads, func(n string) *Card { return cards(e.Sets[0], n) })
		if err != nil {
			return err
		}
		for _, l := range leads {
			if have[l.Name]--; have[l.Name] < 0 {
				return errors.New("you do not have " + l.Name)
			}
		}
		free = func(n string) bool {
			i := slices.Index(Basics[:], n)
			return n == Colorless || i >= 0 && colors&(1<<i) != 0
		}
		for _, n := range deck {
			if have[n] == 0 && isBasic(n) && !free(n) {
				return errors.New(n + " is not of your commander's colors")
			}
		}
	} else if len(leads) > 0 {
		return errors.New("there are no commanders in this event")
	}
	for _, n := range deck {
		if have[n]--; have[n] < 0 && !free(n) {
			return errors.New("you do not have that many of " + n)
		}
	}
	e.Seats[0].Deck, e.Seats[0].Leads = deck, leads
	if e.Stage == "build" {
		e.Stage = "play"
	}
	return nil
}

// Next is the match to play: the current one, or the one after it.
func (e *Event) Next() (*Match, error) {
	if e.Stage != "play" || e.Pod != "" {
		return nil, errStage
	}
	if n := len(e.Matches); n == 0 || e.Matches[n-1].Over() {
		e.Matches = append(e.Matches, Match{Seat: e.Order[n], Need: e.Format().Games})
	}
	return &e.Matches[len(e.Matches)-1], nil
}

// Rival is the record against another seat outside the matches. Such games can be
// played from when the person has a deck, and after the event is over.
func (e *Event) Rival(seat int) (*Rival, error) {
	if !e.Built() || len(e.Seats[0].Deck) == 0 {
		return nil, errors.New("build a deck first")
	}
	if seat < 1 || seat >= len(e.Seats) {
		return nil, errors.New("nobody sits there")
	}
	if e.Seats[seat].Person {
		return nil, errors.New("play them in a lobby for friends")
	}
	i := slices.IndexFunc(e.Rivals, func(r Rival) bool { return r.Seat == seat })
	if i < 0 {
		i = len(e.Rivals)
		e.Rivals = append(e.Rivals, Rival{Seat: seat})
	}
	return &e.Rivals[i], nil
}

// Result records who won a game: 0 for the person, 1 for the opponent, -1 for a
// draw, which a match plays again. It reports false if the game is not a current one.
func (e *Event) Result(game string, winner int) bool {
	if game == "" {
		return false
	}
	for i := range e.Rivals {
		if r := &e.Rivals[i]; r.Game == game {
			r.Game = ""
			r.Games[(winner+3)%3]++
			return true
		}
	}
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
	} else {
		m.Drawn++
	}
	if m.Over() && len(e.Matches) >= e.Rounds && e.Pod == "" {
		e.Stage = "over"
	}
	return true
}

// Pictures are those of a seat's cards, for the copies of each in turn: as they
// are in the sets that they were picked from. all is every picture, by set and
// name. Basic lands are of all the kinds that the event's sets have.
func (e *Event) Pictures(seat int, all map[string]map[string][]string) map[string][]string {
	out := map[string][]string{}
	for _, p := range e.Seats[seat].Pool {
		if l := all[p.Set][p.Name]; len(l) > 0 && !isBasic(p.Name) {
			out[p.Name] = append(out[p.Name], l[0])
		}
	}
	for _, n := range append(Basics[:], Colorless) {
		for _, s := range slices.Compact(slices.Sorted(slices.Values(e.Sets))) {
			out[n] = append(out[n], all[s][n]...)
		}
	}
	return out
}

// Drop ends the event early.
func (e *Event) Drop() { e.Stage, e.Packs, e.Waiting = "over", nil, nil }

// Alone reports whether nobody else drafted along but the computer.
func (e *Event) Alone() bool { return e.Pod == "" || e.Solo }

// Forget takes out a game that nobody won because it was given up for all. It can be played again.
func (e *Event) Forget(game string) {
	for i := range e.Matches {
		if m := &e.Matches[i]; m.Game == game {
			m.Game = ""
		}
	}
	for i := range e.Rivals {
		if r := &e.Rivals[i]; r.Game == game {
			r.Game = ""
		}
	}
}

// Games counts the games won, lost and drawn, in matches that are not over too.
func (e *Event) Games() (n [3]int) {
	for _, m := range e.Matches {
		n[0] += m.Wins[0]
		n[1] += m.Wins[1]
		n[2] += m.Drawn
	}
	return
}

// Record counts the matches won and lost.
func (e *Event) Record() (won, lost int) {
	for _, m := range e.Matches {
		if m.won(0) {
			won++
		} else if m.won(1) {
			lost++
		}
	}
	return
}
