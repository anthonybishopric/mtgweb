package ai

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// more is what commander damage to a third and fourth player would add to a state.
var more = regexp.MustCompile(`("dmg":\[\d+,\d+)[,0]*\]`)

// TestGolden plays GAMES games by instinct and dice alone, which goes the same way
// every time, and compares a digest of each with the file GOLDEN. If there is no
// such file it writes it. It is for changes to the engine that should change nothing.
func TestGolden(t *testing.T) {
	file := os.Getenv("GOLDEN")
	games, _ := strconv.Atoi(os.Getenv("GAMES"))
	if file == "" || games == 0 {
		t.Skip("set GOLDEN and GAMES to compare")
	}
	db := data.Load().DB
	got := make([]string, games)
	t.Run("games", func(t *testing.T) {
		for seed := range games {
			t.Run(strconv.Itoa(seed), func(t *testing.T) {
				t.Parallel()
				r := rand.New(rand.NewSource(int64(seed)))
				seats := make([]engine.Seat, 2)
				for i := range seats {
					switch seed % 3 {
					case 0:
						all := data.Commander().Precons
						d := all[r.Intn(len(all))]
						seats[i] = engine.Seat{Name: string(rune('A' + i)), Deck: d.Deck, Leads: d.Leads, Life: 40}
					case 1:
						all := data.Standard()
						seats[i] = engine.Seat{Name: string(rune('A' + i)), Deck: all[r.Intn(len(all))].Deck}
					default:
						seats[i] = engine.Seat{Name: string(rune('A' + i)), Deck: randomDeck(r)}
					}
				}
				g := engine.NewGame(db, uint64(seed), seats)
				h := sha256.New()
				moves := 0
				for ; g.D != nil && moves < 4000; moves++ {
					d := g.D
					a := instinct(g, d)
					if len(d.Options) > 0 && r.Intn(3) > 0 {
						switch d.Kind {
						case "priority", "choose":
							x := engine.Answer{Picks: []int{r.Intn(len(d.Options))}}
							if d.Options[x.Picks[0]].Act != "mana" && d.Options[x.Picks[0]].How != "tap" && d.Check(x) == nil {
								a = x
							}
						case "attack":
							a = engine.Answer{}
							for i := range d.Options {
								if r.Intn(2) == 0 {
									a.Picks = append(a.Picks, i)
								}
							}
						}
					}
					if g.Submit(d.Player, a) != nil {
						if d.Kind == "priority" {
							g.Submit(d.Player, engine.Answer{Picks: []int{0}})
						} else {
							g.Submit(d.Player, engine.Answer{})
						}
					}
					if moves%5 == 0 {
						for p := range 2 {
							b, _ := json.Marshal(g.ViewFor(p, map[string]bool{}).State)
							h.Write(more.ReplaceAll(b, []byte("$1]")))
						}
					}
				}
				b, _ := json.Marshal(g.S)
				h.Write(more.ReplaceAll(b, []byte("$1]")))
				got[seed] = fmt.Sprintf("%x %d moves, turn %d, winner %d", h.Sum(nil)[:8], moves, g.S.Turn, g.S.Winner)
			})
		}
	})
	b, err := os.ReadFile(file)
	if err != nil {
		os.WriteFile(file, []byte(strings.Join(got, "\n")), 0o644)
		return
	}
	bad := 0
	for i, w := range strings.Split(string(b), "\n") {
		if i < len(got) && got[i] != w {
			if bad++; bad <= 10 {
				t.Errorf("game %d: %s, was %s", i, got[i], w)
			}
		}
	}
	t.Logf("%d of %d games changed", bad, games)
}
