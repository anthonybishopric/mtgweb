package engine_test

import "testing"

// Paying taps what is of least use for the rest of the turn.
func TestPayment(t *testing.T) {
	for _, x := range []struct {
		what        string
		field, hand []string
		tapped      map[string]int
	}{
		{"a rock before the lands of a counterspell", cards(many(3, "Island"), []string{"Sol Ring"}), []string{"Commander's Sphere", "Counterspell"}, map[string]int{"Island": 1, "Sol Ring": 1}},
		{"the colour that nothing needs", []string{"Island", "Mountain"}, []string{"Sol Ring", "Opt"}, map[string]int{"Mountain": 1}},
		{"the same the other way round", []string{"Mountain", "Island"}, []string{"Sol Ring", "Shock"}, map[string]int{"Island": 1}},
		{"the colour there is enough of", cards(many(4, "Island"), []string{"Mountain"}), []string{"Mind Stone", "Counterspell", "Shock"}, map[string]int{"Island": 2}},
		{"no more than it takes", []string{"Sol Ring", "Island"}, []string{"Pithing Needle"}, map[string]int{"Island": 1}},
		{"lands of one colour before those of two", []string{"Volcanic Island", "Island", "Mountain"}, []string{"Mind Stone"}, map[string]int{"Island": 1, "Mountain": 1}},
		{"no damage for a better hand", []string{"Shivan Reef", "Island", "Island"}, []string{"Mind Stone", "Opt"}, map[string]int{"Island": 2}},
		{"lands before creatures", []string{"Llanowar Elves", "Forest", "Mountain"}, []string{"Mind Stone", "Giant Growth"}, map[string]int{"Forest": 1, "Mountain": 1}},
		{"a signet when it is needed", []string{"Izzet Signet", "Forest"}, []string{"Goblin Electromancer"}, map[string]int{"Izzet Signet": 1, "Forest": 1}},
		{"lands before creatures that convoke", cards(many(7, "Forest"), []string{"Grizzly Bears"}), []string{"Siege Wurm"}, map[string]int{"Forest": 7}},
		{"instants before what has to wait", []string{"Island", "Plains", "Swamp"}, []string{"Mind Stone", "Opt", "Divine Favor", "Duress"}, nil},
	} {
		g := table(t, side{field: x.field, hand: x.hand}, side{field: []string{"Grizzly Bears"}})
		pick(t, g, x.hand[0])
		got := map[string]int{}
		for _, id := range g.S.Field {
			if c := g.S.Cards[id]; c.Tapped {
				got[c.Def]++
			}
		}
		if x.tapped == nil {
			if got["Island"] > 0 {
				t.Errorf("%s: it taps %v", x.what, got)
			}
			continue
		}
		same := len(got) == len(x.tapped)
		for k, n := range x.tapped {
			same = same && got[k] == n
		}
		if !same {
			t.Errorf("%s: it taps %v, not %v", x.what, got, x.tapped)
		}
	}
}
