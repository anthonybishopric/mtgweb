package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

func liliana(t *testing.T, loyalty int, mine, theirs side) *Game {
	mine.grave = []string{"Liliana of the Veil"}
	return change(table(t, mine, theirs), func(s *State) {
		c := cardIn(t, s, "Liliana of the Veil")
		c.Counters, c.Zone, s.Players[0].Grave = map[string]int{"LOYALTY": loyalty}, Battlefield, nil
		s.Field = append(s.Field, c.ID)
	})
}

func TestLilianaOfTheVeil(t *testing.T) {
	loyalty := func(g *Game) int { return g.S.Cards[find(t, g, "Liliana of the Veil")].Counters["LOYALTY"] }

	g := liliana(t, 3, side{hand: []string{"Plains"}}, side{hand: []string{"Shock", "Grizzly Bears"}})
	pick(t, g, "Each player discards")
	settle(t, g, "Shock")
	want(t, "loyalty", loyalty(g), 4)
	want(t, "Ann's hand", hand(g, 0), 0)
	want(t, "Bob's hand", hand(g, 1), 1)
	want(t, "Shock discarded", count(g, Graveyard, "Shock"), 1)

	g = liliana(t, 3, side{}, side{field: []string{"Grizzly Bears", "Hill Giant"}})
	pick(t, g, "sacrifices a creature", "Bob")
	want(t, "who chooses", settleTo(t, g, "sacrifice"), 1)
	do(t, g, "Grizzly Bears")
	want(t, "loyalty", loyalty(g), 1)
	want(t, "Hill Giant", count(g, Battlefield, "Hill Giant"), 1)

	// Ann makes the piles, and Bob chooses which to lose. Ann's own permanents stay.
	g = liliana(t, 7, side{field: []string{"Serra Angel"}}, side{field: []string{"Grizzly Bears", "Hill Giant", "Forest", "Sol Ring"}})
	pick(t, g, "two piles", "Bob")
	want(t, "who separates", settleTo(t, g, "pile"), 0)
	want(t, "permanents to separate", len(g.D.Options), 4)
	var a Answer
	for i, o := range g.D.Options {
		if strings.Contains(o.Label, "Hill Giant") || strings.Contains(o.Label, "Forest") {
			a.Picks = append(a.Picks, i)
		}
	}
	if err := g.Submit(0, a); err != nil {
		t.Fatal(err)
	}
	want(t, "who chooses", settleTo(t, g, "pick pile"), 1)
	pick(t, g, "Grizzly Bears")
	settle(t, g)
	want(t, "loyalty", loyalty(g), 1)
	for n, x := range map[string]int{"Grizzly Bears": 0, "Sol Ring": 0, "Hill Giant": 1, "Forest": 1, "Serra Angel": 1} {
		want(t, n, count(g, Battlefield, n), x)
	}
}

func TestUrzasSaga(t *testing.T) {
	g := table(t, side{field: many(2, "Island"), hand: []string{"Urza's Saga"},
		lib: []string{"Sol Ring", "Ornithopter", "Mind Stone", "Walking Ballista", "Portable Hole"}}, side{})
	pick(t, g, "Urza's Saga")
	settle(t, g)
	id := find(t, g, "Urza's Saga")
	want(t, "lore", g.S.Cards[id].Counters["LORE"], 1)
	to(t, g, 5, Main1)
	want(t, "lore", g.S.Cards[id].Counters["LORE"], 2)
	pick(t, g, "Construct")
	settle(t, g)
	tok := 0
	for _, x := range g.S.Field {
		if g.S.Cards[x].Token {
			tok = x
		}
	}
	if tok == 0 {
		t.Fatal("no Construct")
	}
	pt(t, g, tok, 1, 1) // it counts itself

	// The third chapter finds what costs {0} or {1}: not {2}, {X}{X} or {W}.
	g.SetFull(0, true)
	for i := 0; i < 300 && g.D.Why != "search"; i++ {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g)
		}
	}
	want(t, "turn", g.S.Turn, 7)
	do(t, g, "!Mind Stone", "!Walking Ballista", "!Portable Hole", "!Island", "Sol Ring")
	settle(t, g)
	want(t, "Sol Ring", count(g, Battlefield, "Sol Ring"), 1)
	want(t, "the Saga is sacrificed", count(g, Graveyard, "Urza's Saga"), 1)
	pt(t, g, tok, 2, 2)
}
