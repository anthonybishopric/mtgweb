package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// "Target player searches their library": the target says whose cards, and is
// not itself what moves.
func TestTargetPlayerSearches(t *testing.T) {
	g := table(t, side{field: many(5, "Forest"), hand: []string{"Fertilid"}, lib: []string{"Forest"}}, side{lib: []string{"Swamp"}})
	pick(t, g, "Fertilid")
	settle(t, g)
	pick(t, g, "Fertilid", "Ann")
	settle(t, g, "Forest")
	want(t, "forests", count(g, Battlefield, "Forest"), 6)
	want(t, "counters", g.S.Cards[find(t, g, "Fertilid")].Counters["P1P1"], 1)
	tapped := 0
	for _, id := range g.S.Field {
		if g.S.Cards[id].Tapped {
			tapped++
		}
	}
	want(t, "tapped lands", tapped, 6)

	// Whoever is aimed at does the searching here, and gets the land.
	g = table(t, side{field: many(5, "Forest"), hand: []string{"Fertilid"}}, side{lib: []string{"Swamp"}})
	pick(t, g, "Fertilid")
	settle(t, g)
	pick(t, g, "Fertilid", "Bob")
	settle(t, g, "Swamp")
	want(t, "Bob's swamps", count(g, Battlefield, "Swamp"), 1)
	want(t, "Bob controls it", g.S.Cards[find(t, g, "Swamp")].Ctrl, 1)
}

func TestSearchOpponent(t *testing.T) {
	g := table(t, side{field: many(5, "Island"), hand: []string{"Bribery"}}, side{lib: []string{"Serra Angel", "Shock"}})
	pick(t, g, "Bribery", "Bob")
	want(t, "who chooses", settleTo(t, g, "search"), 0)
	do(t, g, "!Shock", "Serra Angel")
	want(t, "Ann's angel", 1-g.S.Cards[find(t, g, "Serra Angel")].Ctrl, 1)

	g = table(t, side{field: cards(many(2, "Swamp"), many(2, "Plains")), hand: []string{"Castigate"}}, side{hand: []string{"Serra Angel", "Shock", "Island"}})
	pick(t, g, "Castigate", "Bob")
	want(t, "who chooses", settleTo(t, g, "search"), 0)
	want(t, "hands shown", told(g, "Reveal", 0, ""), 1)
	do(t, g, "!Island", "Shock")
	want(t, "exiled", count(g, Exile, "Shock"), 1)

	g = table(t, side{field: many(3, "Swamp"), hand: []string{"Chittering Rats"}}, side{hand: []string{"Serra Angel", "Shock"}})
	pick(t, g, "Chittering Rats")
	want(t, "who chooses", settleTo(t, g, "search"), 1)
	do(t, g, "Shock")
	l := g.S.Players[1].Library
	if n := g.S.Cards[l[len(l)-1]].Def; n != "Shock" {
		t.Errorf("%s is on top", n)
	}

	g = table(t, side{field: many(2, "Island"), hand: []string{"Quiet Speculation"}, lib: []string{"Think Twice", "Shock"}}, side{})
	pick(t, g, "Quiet Speculation", "Ann")
	settle(t, g, "Think Twice")
	want(t, "in the graveyard", count(g, Graveyard, "Think Twice"), 1)
}

// settleTo resolves what there is until a decision of a kind comes up, and returns whose it is.
func settleTo(t *testing.T, g *Game, why string) int {
	t.Helper()
	for range 20 {
		if g.D.Why == why {
			return g.D.Player
		}
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else if err := g.Submit(g.D.Player, Answer{Picks: []int{0}}); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("no decision about %s", why)
	return -1
}

// The opponent chooses the artifact, and it comes back on the other side.
func TestScrounge(t *testing.T) {
	g := table(t, side{field: many(3, "Swamp"), hand: []string{"Scrounge"}}, side{grave: []string{"Sol Ring", "Shock"}})
	pick(t, g, "Scrounge")
	settle(t, g, "Sol Ring")
	want(t, "taken by", g.S.Cards[find(t, g, "Sol Ring")].Ctrl, 0)
}

// Counters it enters with are there from the start, cast or not.
func TestFertilidReanimated(t *testing.T) {
	g := table(t, side{field: many(4, "Swamp"), hand: []string{"Zombify"}, grave: []string{"Fertilid"}}, side{})
	pick(t, g, "Zombify")
	settle(t, g, "Fertilid")
	pt(t, g, find(t, g, "Fertilid"), 2, 2)
	want(t, "counters", g.S.Cards[find(t, g, "Fertilid")].Counters["P1P1"], 2)
}
