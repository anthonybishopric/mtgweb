package limited_test

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/limited"
)

func cards() Cards {
	sets := map[string]*Set{}
	for _, s := range data.Sets() {
		sets[s.Code] = s
	}
	made := map[Picked]*Card{}
	return func(set, name string) *Card {
		k := Picked{Name: name, Set: set}
		if made[k] == nil {
			c := CardOf(data.Load().DB.Get(name), sets[set].ScoreOf(name))
			made[k] = &c
		}
		return made[k]
	}
}

// Every set can be drafted, and what comes out are decks somebody could play.
func TestDraftEverySet(t *testing.T) {
	look := cards()
	twoColors, decks := 0, 0
	for _, s := range data.Sets() {
		if !s.Draftable() {
			t.Logf("%s (%s) is not offered", s.Code, s.Name)
			continue
		}
		t.Run(s.Code, func(t *testing.T) {
			r := rand.New(rand.NewPCG(1, 2))
			e, err := NewEvent("draft", "Ann", []*Set{s, s, s}, r, look)
			if err != nil {
				t.Fatal(err)
			}
			first := len(e.Packs[0])
			if first < 8 {
				t.Errorf("a pack has only %d cards", first)
			}
			for n := 0; e.Stage == "draft"; n++ {
				b, _ := json.Marshal(e) // as it is between requests
				e = &Event{}
				if err := json.Unmarshal(b, e); err != nil {
					t.Fatal(err)
				}
				if err := e.Pick([]int{0}, look); err != nil || n > 100 {
					t.Fatal(n, err)
				}
			}
			if e.Stage != "build" || len(e.Seats[0].Pool) != 3*first {
				t.Fatalf("stage %s with %d cards", e.Stage, len(e.Seats[0].Pool))
			}
			for _, s := range e.Seats[1:] {
				lands, bodies := 0, 0
				var spells []*Card
				for _, n := range s.Deck {
					switch c := look(e.Sets[0], n); c.Kind {
					case "land", "basic":
						lands++
					default:
						spells = append(spells, c)
						if c.Kind == "creature" {
							bodies++
						}
					}
				}
				decks++
				if len(Colors(spells)) <= 2 {
					twoColors++
				}
				if len(s.Deck) != 40 || lands < 15 || lands > 24 || bodies < 4 { // the oldest sets have few creatures
					t.Errorf("%s has %d cards, %d lands, %d creatures: %v", s.Name, len(s.Deck), lands, bodies, s.Deck)
				}
			}
		})
	}
	if twoColors*10 < decks*8 {
		t.Errorf("only %d of %d decks have two colours", twoColors, decks)
	}
	t.Logf("%d of %d decks have two colours", twoColors, decks)
}

func TestMatches(t *testing.T) {
	look := cards()
	s := data.Sets()[0]
	e, err := NewEvent("sealed", "Ann", []*Set{s, s, s, s, s, s}, rand.New(rand.NewPCG(3, 4)), look)
	if err != nil {
		t.Fatal(err)
	}
	if e.Stage != "build" {
		t.Fatal(e.Stage)
	}
	var pool []*Card
	for _, p := range e.Seats[0].Pool {
		pool = append(pool, look(p.Set, p.Name))
	}
	if err := e.SetDeck([]string{"Plains"}, nil, look); err == nil {
		t.Error("a deck of one card was accepted")
	}
	if err := e.SetDeck(append(Build(pool), "Black Lotus"), nil, look); err == nil {
		t.Error("a card from nowhere was accepted")
	}
	if err := e.SetDeck(Build(pool), nil, look); err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for i, w := range []int{0, 1, 0, -1, 1, 1, 0, 0} {
		m, err := e.Next()
		if err != nil {
			t.Fatal(i, err)
		}
		m.Game = "g"
		seen[m.Seat] = true
		if e.Result("other", 0) || !e.Result("g", w) || e.Result("g", w) {
			t.Fatal("a result was counted wrongly")
		}
	}
	if n := e.Games(); n != [3]int{4, 3, 1} {
		t.Errorf("games are counted as %v", n)
	}
	won, lost := e.Record()
	if e.Stage != "over" || won != 2 || lost != 1 || len(seen) != 3 {
		t.Errorf("%s, won %d, lost %d, opponents %v", e.Stage, won, lost, seen)
	}

	// The table can still be played, with another deck even, and the event stays as it was.
	if err := e.SetDeck(append(Build(pool), "Forest"), nil, look); err != nil {
		t.Error(err)
	}
	for _, seat := range []int{0, 8, -1} {
		if _, err := e.Rival(seat); err == nil {
			t.Errorf("seat %d can be played", seat)
		}
	}
	for _, x := range [][2]int{{5, 0}, {5, 1}, {2, 0}, {5, -1}, {5, 0}} {
		r, err := e.Rival(x[0])
		if err != nil {
			t.Fatal(err)
		}
		r.Game = "r"
		if !e.Result("r", x[1]) || e.Result("r", x[1]) || e.Result("", x[1]) {
			t.Fatal("a result was counted wrongly")
		}
	}
	if len(e.Rivals) != 2 || e.Rivals[0].Games != [3]int{2, 1, 1} || e.Rivals[1].Games != [3]int{1, 0, 0} {
		t.Errorf("rivals are %+v", e.Rivals)
	}
	if w, l := e.Record(); e.Stage != "over" || w != won || l != lost || e.Games() != [3]int{4, 3, 1} {
		t.Errorf("the event became %s, %d to %d", e.Stage, w, l)
	}
}

// Whoever leaves in the middle of the draft has nobody to play.
func TestDropped(t *testing.T) {
	s := data.Sets()[0]
	e, err := NewEvent("draft", "Ann", []*Set{s, s, s}, rand.New(rand.NewPCG(3, 4)), cards())
	if err != nil {
		t.Fatal(err)
	}
	e.Drop()
	if _, err := e.Rival(1); err == nil || e.SetDeck(slices.Repeat([]string{"Plains"}, 40), nil, cards()) == nil {
		t.Error("there is a game after all")
	}
}

// What the AI advises depends on what has been drafted, not only on the ratings.
func TestRankKnowsPool(t *testing.T) {
	look := cards()
	sets := data.Sets()
	s := sets[slices.IndexFunc(sets, func(s *Set) bool { return s.Code == "TRK" })]
	of := func(l []Picked) (out []*Card) {
		for _, p := range l {
			out = append(out, look(p.Set, p.Name))
		}
		return
	}
	r := rand.New(rand.NewPCG(5, 6))
	var differ, picks [3]int
	for range 40 {
		e, err := NewEvent("draft", "Ann", []*Set{s, s, s}, r, look)
		if err != nil {
			t.Fatal(err)
		}
		for e.Stage == "draft" {
			pack, round := of(e.Packs[0]), e.Round-1
			k := Pick(pack, of(e.Seats[0].Pool))
			if len(pack) > 3 {
				picks[round]++
				if k != Pick(pack, nil) {
					differ[round]++
				}
			}
			if err := e.Pick([]int{k}, look); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("by pack, %v of %v picks are not what an empty pool would get", differ, picks)
	if differ[2]*4 < picks[2] || differ[2] <= differ[0] {
		t.Errorf("the pool hardly matters: %v of %v", differ, picks)
	}
}

// Of cards that are as good as each other, the advice is the one the deck lacks.
func TestRankFillsGaps(t *testing.T) {
	red := func(kind string, cost, n int) (out []*Card) {
		for range n {
			out = append(out, &Card{Name: kind, Kind: kind, Cost: cost, Colors: 8, Pips: []int{8}, Score: 50})
		}
		return
	}
	pack := slices.Concat(red("spell", 2, 1), red("creature", 2, 1), red("creature", 6, 1))
	for _, x := range []struct {
		name string
		pool []*Card
		want int
	}{
		{"no creatures", red("spell", 2, 30), 1},
		{"nothing but creatures", slices.Concat(red("creature", 2, 12), red("creature", 3, 12), red("creature", 4, 6)), 0},
		{"too many dear cards", slices.Concat(red("creature", 6, 10), red("spell", 3, 20)), 1},
	} {
		if got := Pick(pack, x.pool); got != x.want {
			t.Errorf("%s: took card %d of the pack, not %d", x.name, got, x.want)
		}
	}
	if r := Rank(pack, nil); r[0].Value != r[1].Value {
		t.Errorf("the first pick depends on a deck that is not there: %v", r)
	}
}
