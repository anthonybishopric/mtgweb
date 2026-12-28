package ai

import (
	"errors"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// greedy casts the first thing it can and otherwise follows instinct.
func greedy(g *engine.Game) engine.Answer {
	if g.D.Kind == "priority" && len(g.D.Options) > 1 && g.S.Active == g.D.Player {
		return engine.Answer{Picks: []int{1}}
	}
	return instinct(g, g.D)
}

// TestSearchBeatsInstinct pits the full AI against the heuristics alone, with
// the same deck on both sides.
func TestSearchBeatsInstinct(t *testing.T) {
	db := data.Load().DB
	wins, n := 0, 40
	for seed := range n {
		r := rand.New(rand.NewSource(int64(1000 + seed)))
		deck := randomDeck(r)
		g := engine.NewGame(db, uint64(seed), [2]engine.Seat{{Name: "A", Deck: deck}, {Name: "B", Deck: deck}})
		me := seed % 2
		p := &Player{Seat: me, Budget: 60 * time.Millisecond}
		for i := 0; g.D != nil && i < 3000; i++ {
			var a engine.Answer
			if g.D.Player == me {
				sim, ok := g.ViewFor(me, nil).Open(db)
				a = p.Decide(sim, ok)
			} else {
				a = greedy(g)
			}
			if g.Submit(g.D.Player, a) != nil && g.D.Kind == "priority" {
				g.Submit(g.D.Player, engine.Answer{Picks: []int{0}})
			}
		}
		if g.S.Winner == me {
			wins++
		}
	}
	t.Logf("won %d of %d", wins, n)
	if wins < n*6/10 {
		t.Errorf("the search won only %d of %d games", wins, n)
	}
}

// A player with a hundred creatures against two blockers attacks, even with no
// time to think about it.
func TestStandoff(t *testing.T) {
	b, err := os.ReadFile("testdata/standoff.json")
	if err != nil {
		t.Fatal(err)
	}
	g, err := engine.Load(data.Load().DB, b)
	if errors.Is(err, engine.ErrVersion) {
		t.Skip("the game was saved by an older version")
	} else if err != nil {
		t.Fatal(err)
	}
	ais := [2]*Player{{Seat: 0, Budget: time.Millisecond}, {Seat: 1, Budget: time.Millisecond}}
	turn := g.S.Turn
	for i := 0; g.D != nil && i < 200 && g.S.Turn < turn+4; i++ {
		p := g.D.Player
		sim, ok := g.ViewFor(p, nil).Open(data.Load().DB)
		if g.Submit(p, ais[p].Decide(sim, ok)) != nil {
			g.Submit(p, engine.Answer{Picks: []int{0}})
		}
	}
	if !g.S.Over || g.S.Winner != 0 {
		t.Errorf("the game goes on in turn %d", g.S.Turn)
	}
}
