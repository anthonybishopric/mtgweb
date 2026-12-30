package limited_test

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/limited"
)

// Three people draft with five computer players and play the tournament to its end.
func TestPod(t *testing.T) {
	look := cards()
	var set *Set
	for _, s := range data.Sets() {
		if s.Draftable() {
			set = s
		}
	}
	people := []Person{{"a", "Ann"}, {"b", "Bob"}, {"c", "Cat"}}
	r := rand.New(rand.NewPCG(5, 6))
	for _, kind := range []string{"draft", Commander} {
		var cube *Cube
		if kind == Commander {
			cube = data.Cubes()[0]
			look = cubeCards(cube)
		}
		p, err := NewPod(people, []*Set{set, set, set}, cube, r, look)
		if err != nil {
			t.Fatal(err)
		}
		again := func() {
			b, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			p = &Pod{}
			if err := json.Unmarshal(b, p); err != nil {
				t.Fatal(err)
			}
		}
		take := make([]int, p.Format().Take)
		for i := range take {
			take[i] = i
		}
		a, b, c := p.Seat("a"), p.Seat("b"), p.Seat("c")
		if a < 0 || b < 0 || c < 0 || p.Seat("d") != -1 || p.Seat("") != -1 {
			t.Fatal("not everybody has a seat")
		}
		size := len(p.Packs[0])
		if p.Choose(a, []int{size, 0}[:len(take)]) == nil {
			t.Error("one can take a card that is not there")
		}
		for n := 0; p.Stage == "draft"; n++ {
			again()
			first := p.Packs[a][0]
			for _, s := range []int{a, b, c} {
				if s == c && n%2 == 1 {
					continue // Cat is slow at times
				}
				if !p.Choosing(s) {
					t.Fatalf("seat %d need not choose", s)
				}
				if err := p.Choose(s, take); err != nil {
					t.Fatal(err)
				}
			}
			if len(p.Packs[0]) != len(p.Packs[7]) {
				t.Fatal("packs of different sizes")
			}
			if part := p.Part(b, "x"); part.Packs[0][0] != p.Packs[b][0] || part.Seats[0].Name != "Bob" || part.Stage != "draft" {
				t.Fatal("Bob sees somebody else's cards")
			}
			have, left := len(p.Seats[a].Pool), len(p.Packs[0])
			p.Pass(look)
			if got := p.Seats[a].Pool; got[have] != first {
				t.Fatalf("Ann took %v and got %v", first, got[have])
			}
			if p.Missed[c] != (n%2 == 1) || p.Missed[a] {
				t.Errorf("missed: %v", p.Missed)
			}
			if p.Stage == "draft" && left <= p.Format().Take {
				t.Error("somebody was asked about cards that were left")
			}
			if n > 60 {
				t.Fatal("the draft does not end")
			}
		}
		for i, s := range p.Seats {
			if len(s.Pool) != len(p.Seats[0].Pool) || len(s.Deck) < p.Format().Deck {
				t.Errorf("seat %d has %d cards and a deck of %d", i, len(s.Pool), len(s.Deck))
			}
		}
		if kind == Commander {
			p.Leave(c, look)
		}
		met := map[[2]int]bool{}
		for p.Stage == "play" {
			again()
			round := p.Pairs[len(p.Pairs)-1]
			if len(p.Pairs) > 3 || len(round) != 4 {
				t.Fatalf("round %d has %d matches", len(p.Pairs), len(round))
			}
			seen := map[int]bool{}
			for i := range round {
				x := &round[i]
				if met[x.Seats] || met[[2]int{x.Seats[1], x.Seats[0]}] {
					t.Errorf("%v meet again", x.Seats)
				}
				if p.People[x.Seats[0]] == "" && p.People[x.Seats[1]] != "" {
					t.Errorf("the computer comes first in %v", x.Seats)
				}
				met[x.Seats], seen[x.Seats[0]], seen[x.Seats[1]] = true, true, true
				p.Won(x, -1, false)
				for !x.Over() {
					p.Won(x, r.IntN(2), i == 0)
				}
			}
			if len(seen) != 8 {
				t.Errorf("only %d play", len(seen))
			}
		}
		l := p.Standings()
		var won []int
		for _, s := range l {
			won = append(won, s.Won)
		}
		if !slices.Equal(won, []int{3, 2, 2, 2, 1, 1, 1, 0}) {
			t.Errorf("matches won: %v", won)
		}
		e := p.Part(a, "x")
		w, lost := e.Record()
		if i := slices.IndexFunc(l, func(s Standing) bool { return s.Seat == a }); w != l[i].Won || lost != l[i].Lost || e.Stage != "over" || len(e.Matches) != 3 {
			t.Errorf("Ann's record is %d to %d, and %+v", w, lost, l[i])
		}
		if p.Clock() != time.Duration(0) {
			t.Error("the clock still runs")
		}
	}
}
