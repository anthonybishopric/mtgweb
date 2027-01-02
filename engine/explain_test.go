package engine_test

import (
	"slices"
	"strings"
	"testing"
)

// A question says what it is for, with only the ability that asks, and not twice.
func TestQuestionsExplain(t *testing.T) {
	bears := []string{"Grizzly Bears"}
	for _, x := range []struct {
		field []string
		card  string
		on    string // a word of the question
		text  string // how what it says starts
	}{
		{nil, "Lightning Bolt", "target", "Lightning Bolt deals 3 damage to any target."},
		{[]string{"Prodigal Sorcerer"}, "Prodigal Sorcerer", "target", "{T}: Prodigal Sorcerer deals 1 damage"},
		{nil, "Cryptic Command", "target", "Return target permanent to its owner's hand."},
		{bears, "Flametongue Kavu", "target", "When Flametongue Kavu enters, it deals 4 damage to target creature."},
		{bears, "Brainstorm", "choose a card", "Draw three cards, then put two cards from your hand"},
		{bears, "Demonic Tutor", "choose a card", "Search your library for a card"},
		{bears, "Clone", "You may have Clone", ""},
		{bears, "Clone", ": copy", "You may have Clone enter as a copy"},
		{bears, "Brotherhood Outcast", "Choose a target", "When Brotherhood Outcast enters, put a shield counter on target creature."},
		{bears, "Brotherhood Outcast", "choose", ""},
		{bears, "Rancor", "target", "Enchant creature Enchanted creature gets +2/+0"},
	} {
		s := side{field: x.field}
		if len(x.field) == 0 || x.field[0] != x.card {
			s.hand = []string{x.card}
		}
		g := rich(table(t, s, side{field: []string{"Serra Angel"}}))
		pick(t, g, x.card)
		for i := 0; ; i++ {
			if i > 20 {
				t.Fatalf("%s does not ask %q", x.card, x.on)
			}
			if g.D.Kind == "priority" {
				do(t, g, "Pass")
			} else if !strings.Contains(g.D.Prompt, x.on) {
				reply(t, g)
			} else {
				break
			}
		}
		if !strings.HasPrefix(g.D.Text, x.text) || x.text == "" && g.D.Text != "" || g.D.Source == nil {
			t.Errorf("%s: %q says %q", x.card, g.D.Prompt, g.D.Text)
		}
	}
}

// TestNick checks that a card's own text calls it by its short name.
func TestNick(t *testing.T) {
	g := rich(table(t, side{field: []string{"Kiora, the Rising Tide"}, grave: slices.Repeat([]string{"Forest"}, 7)}, side{}))
	attackWith(t, g, "Kiora, the Rising Tide")
	for i := 0; i < 20 && g.D.Why != "may"; i++ {
		do(t, g, "Pass")
	}
	if !strings.Contains(g.D.Prompt, "Whenever Kiora attacks") {
		t.Errorf("asked %q", g.D.Prompt)
	}
}
