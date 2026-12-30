package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// tapped counts what a player has used.
func tapped(g *Game, p int) (n int) {
	for _, id := range g.S.Field {
		if c := g.S.Cards[id]; c.Tapped && c.Ctrl == p {
			n++
		}
	}
	return
}

// Effects that name who does something, and target a player besides.
func TestNamedAndTargeted(t *testing.T) {
	lib := many(9, "Island")
	lands := cards(many(3, "Plains"), many(5, "Island"), many(3, "Swamp"))
	for _, x := range []struct {
		name       string
		hand, foes int // cards afterwards
		life       int
	}{
		{"Secret Rendezvous", 3, 3, 20},
		{"Farsight Adept", 1, 1, 20},
		{"Borrowing 100,000 Arrows", 1, 0, 20},
		{"Kithkin Zealot", 0, 0, 21},
		{"Honorable Scout", 0, 0, 22},
	} {
		g := table(t, side{field: lands, hand: []string{x.name}, lib: lib}, side{field: []string{"Hill Giant"}, lib: lib})
		g = change(g, func(s *State) { cardIn(t, s, "Hill Giant").Tapped = true })
		pick(t, g, x.name)
		settle(t, g, "Bob", "Yes")
		want(t, x.name+": cards", len(g.S.Players[0].Hand), x.hand)
		want(t, x.name+": opponent's cards", len(g.S.Players[1].Hand), x.foes)
		want(t, x.name+": life", g.S.Players[0].Life, x.life)
		want(t, x.name+": opponent's life", g.S.Players[1].Life, 20)
	}
}

func TestIllegalRendezvous(t *testing.T) {
	g := table(t, side{field: many(3, "Plains"), hand: []string{"Secret Rendezvous"}, lib: many(5, "Island")},
		side{field: many(4, "Plains"), hand: []string{"Teferi's Protection"}, lib: many(5, "Island")})
	pick(t, g, "Secret Rendezvous")
	for g.D.Player == 0 {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g, "Bob")
		}
	}
	pick(t, g, "Teferi's Protection")
	settle(t, g)
	want(t, "cards of the caster", len(g.S.Players[0].Hand), 0)
	want(t, "cards of who has protection", len(g.S.Players[1].Hand), 0)
}

func TestGiveAway(t *testing.T) {
	g := table(t, side{field: []string{"Humble Defector"}, hand: []string{}, lib: many(5, "Island")}, side{})
	pick(t, g, "Humble Defector")
	settle(t, g, "Bob")
	want(t, "whose defector it is", g.S.Cards[find(t, g, "Humble Defector")].Ctrl, 1)
	want(t, "cards drawn", len(g.S.Players[0].Hand), 2)

	g = table(t, side{field: many(4, "Plains"), hand: []string{"Wedding Ring"}}, side{})
	pick(t, g, "Wedding Ring")
	settle(t, g, "Bob")
	want(t, "rings", count(g, Battlefield, "Wedding Ring"), 2)
}

// What the first or the second spell of a turn costs, whatever came before.
func TestNthSpellDiscounts(t *testing.T) {
	lands := cards(many(5, "Island"), many(5, "Mountain"), many(10, "Forest"))
	for _, x := range []struct {
		who, first string
		wurm       int // what Craw Wurm costs next
	}{
		{"Uthros Psionicist", "Lightning Bolt", 4},
		{"Uthros Psionicist", "Ornithopter", 4},
		{"Alisaie Leveilleur", "Ornithopter", 4},
		{"Highspire Bell-Ringer", "Grizzly Bears", 5},
		{"Radagast of Rhosgobel", "Lightning Bolt", 4}, // which was no creature spell
		{"Radagast of Rhosgobel", "Ornithopter", 6},
	} {
		g := table(t, side{field: cards(lands, []string{x.who}), hand: []string{x.first, "Craw Wurm", "Hill Giant"}}, side{field: []string{"Serra Angel"}})
		pick(t, g, x.first)
		settle(t, g, "Bob")
		n := tapped(g, 0)
		pick(t, g, "Craw Wurm")
		settle(t, g)
		want(t, x.who+" after "+x.first, tapped(g, 0)-n, x.wurm)
		n = tapped(g, 0)
		pick(t, g, "Hill Giant")
		settle(t, g)
		want(t, x.who+": the third spell", tapped(g, 0)-n, 4)
	}
}

func TestDiscountAfterCounter(t *testing.T) {
	g := table(t, side{field: cards(many(9, "Forest"), []string{"Uthros Psionicist"}), hand: []string{"Grizzly Bears", "Craw Wurm"}},
		side{field: many(2, "Island"), hand: []string{"Counterspell"}})
	pick(t, g, "Grizzly Bears")
	do(t, g, "Pass")
	pick(t, g, "Counterspell")
	settle(t, g, "Grizzly Bears")
	pick(t, g, "Craw Wurm")
	settle(t, g)
	want(t, "mana for both", tapped(g, 0), 2+4)
}

func TestDiscountOnX(t *testing.T) {
	g := table(t, side{field: cards(many(6, "Mountain"), []string{"Uthros Psionicist"}), hand: []string{"Ornithopter", "Blaze"}}, side{})
	pick(t, g, "Ornithopter")
	settle(t, g)
	pick(t, g, "Blaze", "7", "Bob") // {7}{R}, less {2}
	settle(t, g)
	lose(t, g, 1, 7)
	want(t, "mana", tapped(g, 0), 6)
}

// A spell that was kicked still was once it is gone.
func TestFirstKicked(t *testing.T) {
	g := table(t, side{field: cards(many(10, "Island"), []string{"Vine Gecko"}), hand: many(2, "Into the Roil"), lib: many(5, "Island")},
		side{field: many(2, "Hill Giant")})
	for i, total := range []int{3, 3 + 4} {
		pick(t, g, "Into the Roil")
		settle(t, g, "Hill Giant", "Yes")
		want(t, "mana after "+[]string{"one", "two"}[i], tapped(g, 0), total)
	}
}

func TestWarp(t *testing.T) {
	for _, n := range []string{"Bygone Colossus", "Nova Hellkite"} {
		g := table(t, side{field: cards(many(9, "Mountain")), hand: []string{n}, lib: many(9, "Mountain")}, side{lib: many(9, "Mountain")})
		pick(t, g, n+" (warp)")
		settle(t, g)
		want(t, "warped in", count(g, Battlefield, n), 1)
		to(t, g, 3, End)
		for g.S.Phase == End && g.S.Turn == 3 {
			if count(g, Exile, n) == 1 && options(g, n) > 0 {
				t.Errorf("%s can be cast in the turn it was exiled", n)
			}
			do(t, g, "Pass")
		}
		want(t, "exiled", count(g, Exile, n), 1)
		to(t, g, 5, Main1)
		want(t, "ways to cast it from exile", options(g, n), 1)
		pick(t, g, n)
		settle(t, g)
		to(t, g, 6, Main1)
		want(t, "there to stay", count(g, Battlefield, n), 1)
	}
}
