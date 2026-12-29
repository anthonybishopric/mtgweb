package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// Something of every creature type is not a Siege, which its own controller could attack.
func TestEveryCreatureType(t *testing.T) {
	g := board(t, side{field: []string{"Woodland Changeling"}}, side{})
	c := g.Chars(find(t, g, "Woodland Changeling"))
	for _, x := range []string{"Siege", "Town", "Role", "Background", "Rune", "Spacecraft", "Map", "Jace", "Equipment"} {
		if c.Is(x) {
			t.Errorf("a changeling is a %s", x)
		}
	}
	for _, x := range []string{"Elf", "Assassin", "Giant", "Rogue", "Wall"} {
		if !c.Is(x) {
			t.Errorf("a changeling is not a %s", x)
		}
	}
	life := g.S.Players[1].Life
	attackWith(t, g, "Woodland Changeling")
	for i := 0; i < 20 && g.S.Players[1].Life == life && g.D.Kind != "choose"; i++ {
		answer(t, g, "Pass")
	}
	want(t, "life", g.S.Players[1].Life, life-2)

	// Its controller does attack a real one.
	g = board(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Invasion of Zendikar"}}, side{})
	g = change(g, func(s *State) {
		c := cardIn(t, s, "Invasion of Zendikar")
		c.Zone, c.Counters = Battlefield, map[string]int{"DEFENSE": 3}
		s.Players[0].Hand = nil
		s.Field = append(s.Field, c.ID)
	})
	attackWith(t, g, "Grizzly Bears")
	if g.D.Why != "defender" {
		t.Fatalf("asked %q, not what to attack", g.D.Prompt)
	}
}
