package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

func options(g *Game, part string) (n int) {
	for _, o := range g.D.Options {
		if strings.Contains(o.Label, part) {
			n++
		}
	}
	return
}

func TestTapByHand(t *testing.T) {
	g := board(t, side{field: []string{"Forest", "Island", "Llanowar Elves"}, hand: []string{"Grizzly Bears"}}, side{})
	pick(t, g, "Forest: ")
	want(t, "green", g.S.Players[0].Pool[4], 1)
	pick(t, g, "Island: ")
	want(t, "blue", g.S.Players[0].Pool[1], 1)
	pick(t, g, "Untap Forest") // in any order
	want(t, "green", g.S.Players[0].Pool[4], 0)
	want(t, "blue", g.S.Players[0].Pool[1], 1)
	pick(t, g, "Forest: ")
	pick(t, g, "Grizzly Bears") // what floats is spent first
	want(t, "green", g.S.Players[0].Pool[4], 0)
	want(t, "blue", g.S.Players[0].Pool[1], 0)
	if g.S.Cards[find(t, g, "Llanowar Elves")].Tapped {
		t.Error("the elves were tapped though the mana was there")
	}
	pass(t, g)
	if g.D != nil && g.D.Kind == "priority" {
		want(t, "taken back after it was spent", options(g, "Untap"), 0)
	}
}

// Having mana, the player is asked again, even with nothing else to do.
func TestFloatingStops(t *testing.T) {
	g := board(t, side{field: []string{"Forest"}, hand: []string{"Giant Growth"}}, side{field: []string{"Grizzly Bears"}})
	pick(t, g, "Forest: ")
	want(t, "asked", g.D.Player, 0)
	want(t, "phase", int(g.S.Phase), int(Main1))
	pick(t, g, "Pass")
	for g.S.Phase == Main1 {
		pick(t, g, "Pass")
	}
	want(t, "green", g.S.Players[0].Pool[4], 0)
	want(t, "taps remembered", len(g.S.Taps), 0)
}

// What cost something cannot be taken back.
func TestTapsThatStay(t *testing.T) {
	g := table(t, side{field: []string{"Adarkar Wastes", "Tundra", "Lotus Petal"}}, side{})
	pick(t, g, "Adarkar Wastes: {T}: Add {W} or {U}", "white")
	want(t, "life", g.S.Players[0].Life, 19)
	pick(t, g, "Lotus Petal: ", "red")
	want(t, "petals", count(g, Battlefield, "Lotus Petal"), 0)
	if options(g, "Untap") > 0 {
		t.Error("damage or a sacrifice can be taken back")
	}
	pick(t, g, "Tundra: Add {U}")
	pick(t, g, "Untap Tundra")
	pick(t, g, "Tundra: Add {W}")
	want(t, "white", g.S.Players[0].Pool[0], 2)
	want(t, "red", g.S.Players[0].Pool[3], 1)
	want(t, "blue", g.S.Players[0].Pool[1], 0)
}
