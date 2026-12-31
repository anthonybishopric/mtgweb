package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// Whoever has several legends of one name chooses which of them stays.
func TestLegendRule(t *testing.T) {
	const dog, bear = "Isamaru, Hound of Konda", "Grizzly Bears"
	for _, x := range []struct {
		name string
		more int // how many there are besides the first
		keep int
		hurt bool // the first has lethal damage, but cannot be destroyed
	}{{"the old one", 1, 0, false}, {"the new one", 1, 1, false}, {"one of three", 2, 1, false}, {"damaged", 1, 0, true}} {
		t.Run(x.name, func(t *testing.T) {
			// Bob has one, too, which has nothing to do with it.
			g := change(table(t, side{field: cards(many(1+x.more, bear), []string{"Rancor"})}, side{field: []string{dog}}), func(s *State) {
				for i := range 1 + x.more {
					s.Cards[i].Def = dog
				}
				s.Cards[0].Counters = map[string]int{"P1P1": 1}
				s.Cards[1].Tapped = true
				if x.hurt {
					s.Cards[0].Counters["INDESTRUCTIBLE"] = 1
					s.Cards[0].Dmg = 9
				}
			})
			if d := g.D; d.Why != "legend" || d.Player != 0 || len(d.Options) != 1+x.more || !x.hurt && d.Options[0].Label != dog+" (1 +1/+1 counter)" || d.Options[1].Label != dog+" (tapped)" {
				t.Fatalf("asked %+v", d)
			}
			if err := g.Submit(0, Answer{Picks: []int{x.keep}}); err != nil {
				t.Fatal(err)
			}
			if g.D.Kind != "priority" {
				t.Errorf("asked once more: %+v", g.D)
			}
			for i := range 1 + x.more {
				if stays := g.S.Cards[i].Zone == Battlefield; stays != (i == x.keep) {
					t.Errorf("number %d stays: %v", i+1, stays)
				}
			}
			want(t, "Bob's", count(g, Battlefield, dog), 2)
		})
	}
}
