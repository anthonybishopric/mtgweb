package ai

import (
	"encoding/json"
	"math/rand"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// TestTables plays games with three and four players. Most are by instinct and
// dice, with somebody giving up now and then, to find what the rules get wrong; with
// THINK set to a number of milliseconds the AI thinks about its moves.
func TestTables(t *testing.T) {
	games := 24
	if s := os.Getenv("GAMES"); s != "" {
		games, _ = strconv.Atoi(s)
	}
	from, _ := strconv.Atoi(os.Getenv("FROM"))
	think, _ := strconv.Atoi(os.Getenv("THINK"))
	db := data.Load().DB
	for seed := from; seed < from+games; seed++ {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			t.Parallel()
			defer func() {
				if e := recover(); e != nil {
					t.Errorf("panic: %v\n%s", e, where())
				}
			}()
			r := rand.New(rand.NewSource(int64(seed)))
			seats := make([]engine.Seat, 3+seed%2)
			for i := range seats {
				if seed%3 == 0 {
					seats[i] = engine.Seat{Name: string(rune('A' + i)), Deck: randomDeck(r)}
				} else {
					all := data.Commander().Precons
					d := all[r.Intn(len(all))]
					seats[i] = engine.Seat{Name: string(rune('A' + i)), Deck: d.Deck, Leads: d.Leads, Life: 40}
				}
			}
			g := engine.NewGame(db, uint64(seed), seats)
			ais := make([]*Player, len(seats))
			for i := range ais {
				ais[i] = &Player{Seat: i, Budget: time.Duration(think) * time.Millisecond}
			}
			moves := 0
			for ; g.D != nil && moves < 20000; moves++ {
				if g.AtStep() && g.D.Kind == "priority" {
					check(t, g)
				}
				d := g.D
				if g.S.Players[d.Player].Out {
					t.Fatalf("%s is out, but is asked: %s", g.S.Players[d.Player].Name, d.Prompt)
				}
				if think == 0 && r.Intn(3000) == 0 {
					g.Concede(r.Intn(len(seats)))
					continue
				}
				b, err := json.Marshal(g.ViewFor(d.Player, nil))
				if err != nil {
					t.Fatal(err)
				}
				var a engine.Answer
				if think > 0 {
					var v engine.View
					if err := json.Unmarshal(b, &v); err != nil {
						t.Fatal(err)
					}
					a = ais[d.Player].Decide(v.Open(db))
				} else if a = instinct(g, d); len(d.Options) > 0 && r.Intn(3) == 0 && (d.Kind == "priority" || d.Kind == "choose") {
					i := r.Intn(len(d.Options))
					if x := (engine.Answer{Picks: []int{i}}); d.Options[i].Act != "mana" && d.Options[i].How != "tap" && d.Check(x) == nil {
						a = x
					}
				}
				if g.Submit(d.Player, a) != nil {
					if d.Kind == "priority" {
						g.Submit(d.Player, engine.Answer{Picks: []int{0}})
					} else if d.Cancel {
						g.Submit(d.Player, engine.Answer{Cancel: true})
					} else if g.Submit(d.Player, engine.Answer{}) != nil && d.Kind != "block" {
						ok := false
						for i := range d.Options {
							ok = ok || g.Submit(d.Player, engine.Answer{Picks: []int{i}}) == nil
						}
						if !ok {
							t.Fatalf("stuck on %+v", d)
						}
					}
				}
				if r.Intn(50) == 0 {
					s1, _ := g.Save()
					if g, err = engine.Load(db, s1); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !g.S.Over {
				t.Fatalf("game not over after %d moves, turn %d", moves, g.S.Turn)
			}
			why := g.S.Events[len(g.S.Events)-1].Text
			if why == "The rules engine failed" {
				t.Errorf("%s on turn %d", why, g.S.Turn)
			}
			t.Logf("%d players: winner %d (%s) on turn %d after %d decisions", len(seats), g.S.Winner, why, g.S.Turn, moves)
		})
	}
}
