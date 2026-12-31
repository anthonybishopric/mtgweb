package ai

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// A game can be played again from its log, forwards and to and fro.
func TestReplay(t *testing.T) {
	db := data.Load().DB
	all := data.Commander().Precons
	for seed := range 6 {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			var seats []engine.Seat
			var ais []*Player
			for i := range 2 + seed%2 {
				d := all[(seed*7+i*11)%len(all)]
				seats = append(seats, engine.Seat{Name: d.Name, Deck: d.Deck, Leads: d.Leads, Life: 40})
				ais = append(ais, &Player{Seat: i, Budget: 2 * time.Millisecond})
			}
			g := engine.NewGame(db, uint64(seed), seats)
			g.Record()
			g.SetFull(0, true)
			var seen []string // the whole game after each move
			look := func(g *engine.Game) string {
				b, err := g.Save()
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			seen = append(seen, look(g))
			for n := 0; g.D != nil && n < 1500; n++ {
				p := g.D.Player
				before := len(g.Tape.Moves)
				if n == 100 {
					g.SetFull(p, true)
				} else if n == 1000 {
					g.Concede(p)
				} else {
					v, ok := g.ViewFor(p, nil).Open(db)
					if a := ais[p].Decide(v, ok); g.Submit(p, a) != nil {
						if g.D.Kind == "priority" {
							g.Submit(p, engine.Answer{Picks: []int{0}})
						} else {
							g.Submit(p, engine.Answer{})
						}
					}
				}
				if k := len(g.Tape.Moves) - before; k != 1 && k != 2 {
					t.Fatalf("%d moves were noted", k)
				}
				if n%97 == 0 { // the server starts again
					b, err := g.Tape.Pack()
					s, _ := g.Save()
					if g, _ = engine.Load(db, s); err != nil || g.RecordOn(b) != nil {
						t.Fatal("the log cannot go on")
					}
				}
				for len(seen) < len(g.Tape.Moves) {
					seen = append(seen, "")
				}
				seen[len(g.Tape.Moves)-1] = look(g)
			}
			b, err := g.Tape.Pack()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d moves, %d turns: %d bytes; the game itself has %d", len(g.Tape.Moves), g.S.Turn, len(b), len(look(g)))
			l, err := engine.ReadLog(b)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Now()
			r := engine.NewReplay(db, l)
			for r.At < len(r.Moves) {
				r.Next()
				if s := seen[r.At-1]; s != "" && look(r.Game) != s {
					t.Fatalf("after %d moves it is another game", r.At)
				}
			}
			t.Logf("played again in %v", time.Since(at))
			if len(r.Off) > 0 {
				t.Fatalf("it went another way after %v", r.Off)
			}
			turns := 0
			for i, m := range l.Moves {
				if m.Turn > 0 {
					turns++
					if r.Go(i + 1); r.S.Turn != m.Turn {
						t.Errorf("after %d moves it is turn %d, not %d", i+1, r.S.Turn, m.Turn)
					}
				}
			}
			if turns < g.S.Turn-1 {
				t.Errorf("of %d turns %d are noted", g.S.Turn, turns)
			}
			for _, n := range []int{len(r.Moves) / 2, 3, len(r.Moves) / 3, 1, len(r.Moves)} {
				if r.Go(n); r.At != n || seen[n-1] != "" && look(r.Game) != seen[n-1] {
					t.Errorf("going to %d gives another game", n)
				}
			}
			if len(r.Off) > 0 {
				t.Errorf("going to and fro changed it after %v", r.Off)
			}
			// If the rules have changed, it says so and goes on from the next mark.
			if len(l.Marks) > 1 {
				k := l.Marks[0].At
				l.Moves[k-10].Answer = nil
				r = engine.NewReplay(db, l)
				for r.At < len(r.Moves) {
					r.Next()
				}
				if len(r.Off) == 0 || slices.Max(r.Off) > k || r.Stray || look(r.Game) != look(g) {
					t.Errorf("a game that went another way after %d did so up to %v, of %d", k-10, r.Off, len(r.Moves))
				}
			}
		})
	}
}
