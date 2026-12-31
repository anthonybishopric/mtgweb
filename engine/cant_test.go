package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

func cants(l []Cant) string {
	var s []string
	for _, c := range l {
		s = append(s, c.Label+" ("+c.Why+")")
	}
	return strings.Join(s, "; ")
}

// Modes that cannot be chosen are shown, and the choice is asked for even if only one is left.
func TestUnavailableModes(t *testing.T) {
	g := table(t, side{field: []string{"Island", "Mountain"}, hand: []string{"Izzet Charm", "Shock"}}, side{})
	pick(t, g, "Izzet Charm")
	if g.D.Why != "mode" || len(g.D.Options) != 1 || len(g.D.Cant) != 2 || !g.D.Cancel || g.D.Cant[0].At != 0 || g.D.Cant[1].At != 1 {
		t.Fatalf("%s: %d options, and %s", g.D.Prompt, len(g.D.Options), cants(g.D.Cant))
	}
	if g.D.Cant[0].Why != "no legal target" {
		t.Errorf("%s", cants(g.D.Cant))
	}
	if err := g.Submit(0, Answer{Cancel: true}); err != ErrCanceled || g.D.Kind != "priority" {
		t.Errorf("it cannot be taken back: %v", err)
	}
}

// A card that can be used in one way only, at once, tells what else is on it.
// A tap that costs a creature at once is questioned, but not one that can be taken back.
func TestDearTap(t *testing.T) {
	for _, x := range []struct {
		field []string
		ask   bool
	}{{[]string{"Selfless Spirit"}, true}, {[]string{"Viscera Seer"}, true}, {[]string{"Viscera Seer", "Grizzly Bears"}, false}, {[]string{"Evolving Wilds"}, false}, {[]string{"Mogg Fanatic"}, false}} {
		g := table(t, side{field: x.field}, side{})
		if l, ok := g.Beside()[find(t, g, x.field[0])]; ok != x.ask || ok && l == nil {
			t.Errorf("one tap on %v is questioned: %v", x.field, ok)
		}
	}
}

func TestBeside(t *testing.T) {
	at := func(g *Game, name string) string {
		for id, l := range g.Beside() {
			if g.S.Cards[id].Def == name {
				return cants(l)
			}
		}
		return ""
	}
	see := func(what, got string, words ...string) {
		t.Helper()
		if got == "" && len(words) > 0 || got != "" && len(words) == 0 {
			t.Errorf("%s: %q", what, got)
		}
		for _, w := range words {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q without %q", what, got, w)
			}
		}
	}
	g := table(t, side{field: many(1, "Plains"), hand: []string{"Drannith Healer", "Savannah Lions", "Shock"}}, side{})
	see("a card with cycling, which cannot be cast", at(g, "Drannith Healer"), "not enough mana")
	see("a creature", at(g, "Savannah Lions"))
	g = table(t, side{field: many(4, "Plains"), hand: []string{"Ajani Goldmane"}}, side{})
	pick(t, g, "Ajani Goldmane")
	settle(t, g)
	see("a planeswalker with a choice", at(g, "Ajani Goldmane"), "[−6]", "not enough loyalty")
	g = table(t, side{field: many(2, "Mountain"), hand: []string{"Bonecrusher Giant"}}, side{})
	see("an adventure that chooses a target, and so can be taken back", at(g, "Bonecrusher Giant"))
	g = table(t, side{field: many(2, "Forest"), hand: []string{"Lovestruck Beast"}}, side{})
	see("an adventure that starts at once", at(g, "Lovestruck Beast"), "Lovestruck Beast (not enough mana)")
}
