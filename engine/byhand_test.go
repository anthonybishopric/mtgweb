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

// held is how much mana a player has that is only for some things.
func held(g *Game) (n int) {
	for _, h := range g.S.Players[0].Held {
		n += h.N
	}
	return
}

// Mana that is only for some things can be made by hand as well (#43).
func TestTapForSomeThings(t *testing.T) {
	g := board(t, side{field: []string{"Hydro-Channeler"}, hand: []string{"Opt", "Bear Cub"}}, side{})
	want(t, "ways to tap it alone", options(g, "Hydro-Channeler: "), 1)
	want(t, "its free ability says what it is for", options(g, "only to cast an instant or sorcery"), 1)
	pick(t, g, "Hydro-Channeler: {T}: Add {U}")
	want(t, "held", held(g), 1)
	want(t, "the pool", g.S.Players[0].Pool[1], 0)
	pick(t, g, "Untap Hydro-Channeler")
	want(t, "held after it was taken back", held(g), 0)
	if g.S.Cards[find(t, g, "Hydro-Channeler")].Tapped {
		t.Error("it is still tapped")
	}
	pick(t, g, "Hydro-Channeler: {T}: Add {U}")
	pick(t, g, "Opt")
	want(t, "held after it was spent", held(g), 0)

	g = table(t, side{field: []string{"Hydro-Channeler", "Island", "Mountain"}}, side{})
	want(t, "ways to tap it with lands", options(g, "Hydro-Channeler: "), 2)
	pick(t, g, "Hydro-Channeler: {1}", "green")
	want(t, "held", held(g), 1)
	want(t, "taken back though it cost mana", options(g, "Untap Hydro"), 0)

	g = board(t, side{field: []string{"Hydro-Channeler", "Forest"}, hand: []string{"Llanowar Elves"}}, side{})
	pick(t, g, "Hydro-Channeler: {T}: Add {U}")
	pick(t, g, "Llanowar Elves") // not with that
	want(t, "held", held(g), 1)

	g = table(t, side{field: []string{"Cavern of Souls"}}, side{})
	want(t, "ways to tap a cavern", options(g, "Cavern of Souls: "), 2)
}
