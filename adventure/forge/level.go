package forge

import (
	"path"
	"strconv"
	"strings"
)

// Level is how hard the adventure is, as Forge's config.json has it.
type Level struct {
	Name                                        string
	StartingLife, StartingShards, StartingMoney int
	StartingDifficulty                          bool // it is the usual one
	EnemyLifeFactor, RewardMaxFactor            float64
	SpawnRank                                   int
	GoldLoss, LifeLoss                          float64
	SellFactor, ShardSellRatio                  float64
	ConstructedStarterDecks, CommanderDecks     map[string]string // the files, by color
	StartItems                                  []string
}

// Levels are all there are, the easiest first.
func (p *Plane) Levels() ([]Level, error) {
	var c struct{ Difficulties []Level }
	err := p.JSON("config.json", &c)
	return c.Difficulties, err
}

// Deck reads a deck in Forge's own format.
func (p *Plane) Deck(name string) (Deck, error) {
	d := Deck{Name: strings.TrimSuffix(path.Base(name), ".dck")}
	b, err := p.File(name)
	if err != nil {
		return d, err
	}
	in := ""
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "[") {
			in = strings.ToLower(strings.Trim(l, "[]"))
			continue
		}
		k, x, _ := strings.Cut(l, " ")
		n, err := strconv.Atoi(k)
		if err != nil || n < 1 {
			if v, ok := strings.CutPrefix(l, "Name="); ok && in == "metadata" {
				d.Name = v
			}
			continue
		}
		x, _, _ = strings.Cut(x, "|")
		c := Line{Name: x, N: n}
		switch in {
		case "main":
			d.Main = append(d.Main, c)
		case "sideboard":
			d.Side = append(d.Side, c)
		case "commander":
			d.Commander = append(d.Commander, c)
		}
	}
	return d, nil
}
