package adventure

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/engine"
)

// Level is how hard an adventure is. One without it goes by the rules from before there
// were levels: duels wear the hero down, and whoever loses wakes up in town, rested.
// With a level it is as in Forge, where only a defeat costs life.
type Level struct {
	Name     string  `json:"name"`
	Foes     float64 `json:"foes"`     // what the life of enemies is multiplied with
	GoldLoss float64 `json:"goldLoss"` // the share that a defeat costs
	LifeLoss float64 `json:"lifeLoss"`
	Sell     float64 `json:"sell"`   // the share of its price that a card brings
	Shards   float64 `json:"shards"` // and the same for mana shards
	More     float64 `json:"more"`   // what extra finds are multiplied with
	Rank     int     `json:"rank"`   // 0 to 3; some things in dungeons are only there on some
}

func levelOf(x *forge.Level) *Level {
	return &Level{Name: x.Name, Foes: x.EnemyLifeFactor, GoldLoss: x.GoldLoss, LifeLoss: x.LifeLoss, Sell: x.SellFactor, Shards: x.ShardSellRatio, More: x.RewardMaxFactor, Rank: x.SpawnRank}
}

func (s *Save) rank() int {
	if s.Level == nil {
		return 1 // Forge's normal level
	}
	return s.Level.Rank
}

// Against is how much life an enemy has in a duel.
func (s *Save) Against(e Enemy) int {
	if s.Level == nil {
		return e.Life
	}
	return int(math.Round(float64(e.Life) * s.Level.Foes))
}

// extra rolls how many more than usual there are of a find, up to n.
func (s *Save) extra(n int) int {
	if s.Level != nil {
		n = int(math.Round(float64(n) * s.Level.More))
	}
	if n < 1 {
		return 0
	}
	return rand.IntN(n)
}

// Worth is what a card of a rarity can be sold for.
func (s *Save) Worth(rarity string) int {
	if s.Level == nil {
		return Price(rarity) / 3
	}
	return int(float64(Price(rarity)) * s.Level.Sell)
}

// Commander says whether decks have a commander.
func (s *Save) Commander() bool { return s.Mode == "Commander" }

// Start is what a new adventure can begin with.
type Start struct {
	Level string            `json:"level"`
	Usual bool              `json:"usual,omitempty"`
	Life  int               `json:"life"`
	Gold  int               `json:"gold"`
	Foes  float64           `json:"foes"`
	Names map[string]string `json:"decks"` // of each deck, or its commander
	Decks map[string]Deck   `json:"-"`     // by mode and color: "Commander W"
}

// Modes are the ways to play.
var Modes = []string{"Constructed", "Commander"}

// Colors are those of starter decks.
var Colors = []string{"W", "U", "B", "R", "G"}

// Starts are all levels with their starter decks. Cards that are not here are left out,
// and basic lands take their place.
func Starts(p *forge.Plane, levels []forge.Level, find func(string) string, land func(string) bool) ([]Start, error) {
	var out []Start
	for _, l := range levels {
		x := Start{Level: l.Name, Usual: l.StartingDifficulty, Life: l.StartingLife, Gold: l.StartingMoney, Foes: l.EnemyLifeFactor, Names: map[string]string{}, Decks: map[string]Deck{}}
		for _, m := range Modes {
			files := l.ConstructedStarterDecks
			if m == "Commander" {
				files = l.CommanderDecks
			}
			for _, c := range Colors {
				if files[c] == "" {
					continue
				}
				f, err := p.Deck(files[c])
				if err != nil {
					return nil, err
				}
				d := Deck{Name: "First deck"}
				var basics []string
				lacks := 0
				for _, y := range f.Main {
					n := find(y.Name)
					for range y.N {
						if n == "" {
							lacks++
							continue
						}
						if d.Deck = append(d.Deck, n); land(n) {
							basics = append(basics, n)
						}
					}
				}
				for i := range lacks {
					if len(basics) > 0 {
						d.Deck = append(d.Deck, basics[i*len(basics)/lacks])
					}
				}
				for _, y := range f.Commander {
					n := find(y.Name)
					if n == "" {
						return nil, fmt.Errorf("%s: %s is not here", files[c], y.Name)
					}
					d.Leads = append(d.Leads, engine.Lead{Name: n})
				}
				slices.Sort(d.Deck)
				x.Decks[m+" "+c], x.Names[m+" "+c] = d, f.Name
				if len(d.Leads) > 0 {
					x.Names[m+" "+c] = d.Leads[0].Name
				}
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// Choice is how somebody wants to begin.
type Choice struct{ Level, Mode, Color, Hero string }

// New begins an adventure in a world, which the server keeps if it is not that of Generate.
func New(d *Data, k *Kit, w *World, seed uint64, c Choice) (*Save, error) {
	i := slices.IndexFunc(k.Levels, func(l forge.Level) bool { return l.Name == c.Level })
	j := slices.IndexFunc(k.Starts, func(x Start) bool { return x.Level == c.Level })
	if i < 0 || j < 0 {
		return nil, errors.New("no such level")
	}
	deck, ok := k.Starts[j].Decks[c.Mode+" "+c.Color]
	if !ok {
		return nil, errors.New("no such starter deck")
	}
	if !slices.Contains(d.Heroes, c.Hero) {
		return nil, errors.New("no such hero")
	}
	l := &k.Levels[i]
	s := &Save{Seed: seed, Own: w.Forge != 0, Hero: c.Hero, X: w.StartX, Y: w.StartY, Level: levelOf(l), Life: l.StartingLife, Max: l.StartingLife, Gold: l.StartingMoney, Shards: l.StartingShards,
		Cards: map[string]int{}, Deck: slices.Clone(deck.Deck), Leads: slices.Clone(deck.Leads), Moved: time.Now()}
	if c.Mode == "Commander" {
		s.Mode = c.Mode
	}
	for _, c := range deck.Deck {
		s.Cards[c]++
	}
	for _, c := range deck.Leads {
		s.Cards[c.Name]++
	}
	for _, n := range l.StartItems {
		if k.Items[n] != nil {
			s.Gain(n)
		}
	}
	s.populate(d, w, nil, rand.New(rand.NewPCG(seed, 2)))
	return s, nil
}
