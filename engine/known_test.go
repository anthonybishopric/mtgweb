package engine_test

import (
	"slices"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// knows is what a player is shown of the cards in a zone of player q, sorted.
func knows(g *Game, p, q int, z Zone) []string {
	s := g.ViewFor(p, nil).State
	l := s.Players[q].Hand
	if z == Library {
		l = s.Players[q].Library
	}
	out := []string{}
	for _, id := range l {
		if d := s.Cards[id].Def; d != "" {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return out
}

func same(t *testing.T, what string, got []string, exp ...string) {
	t.Helper()
	if !slices.Equal(got, exp) {
		t.Errorf("%s: %q, want %q", what, got, exp)
	}
}

// idle passes until there is nothing on the stack.
func idle(t *testing.T, g *Game) {
	t.Helper()
	for len(g.S.Stack) > 0 {
		pick(t, g, "Pass")
	}
}

func TestHandRemembered(t *testing.T) {
	g := table(t, side{field: []string{"Swamp"}, hand: []string{"Duress"}},
		side{field: many(5, "Island"), hand: []string{"Shock", "Grizzly Bears", "Brainstorm"}, lib: []string{"Forest", "Plains", "Mountain", "Swamp"}})
	same(t, "before", knows(g, 0, 1, Hand))
	pick(t, g, "Duress", "Bob")
	for g.D.Kind == "priority" {
		pick(t, g, "Pass")
	}
	pick(t, g, "Shock")
	idle(t, g)
	same(t, "after Duress", knows(g, 0, 1, Hand), "Brainstorm", "Grizzly Bears")
	same(t, "Bob of Ann", knows(g, 1, 0, Hand))

	// Once two cards go back to the library, there is no telling which.
	pick(t, g, "Pass", "Brainstorm")
	for g.D.Kind == "priority" {
		pick(t, g, "Pass")
	}
	want(t, "who puts back", g.D.Player, 1)
	for g.D.Kind != "priority" {
		var a Answer
		for i := range g.D.Min {
			a.Picks = append(a.Picks, i)
		}
		if err := g.Submit(1, a); err != nil {
			t.Fatal(err)
		}
	}
	same(t, "after Brainstorm", knows(g, 0, 1, Hand))
	same(t, "Ann of Bob's library", knows(g, 0, 1, Library))
	if len(knows(g, 1, 1, Library)) == 0 {
		t.Error("Bob forgot what he put back")
	}
}

func TestReturnedIsKnown(t *testing.T) {
	g := table(t, side{field: []string{"Island"}, hand: []string{"Unsummon", "Shock"}}, side{field: []string{"Grizzly Bears"}, hand: []string{"Forest"}})
	pick(t, g, "Unsummon", "Bears")
	idle(t, g)
	same(t, "Ann of Bob's hand", knows(g, 0, 1, Hand), "Grizzly Bears")
}

func TestLibraryRemembered(t *testing.T) {
	g := table(t, side{field: many(3, "Island"), hand: []string{"Opt", "Ponder"}, lib: []string{"Forest", "Plains", "Mountain", "Shock", "Swamp"}}, side{})
	pick(t, g, "Opt")
	settleTo(t, g, "scry")
	pick(t, g, "Swamp")
	idle(t, g)
	same(t, "put on the bottom", knows(g, 0, 0, Library), "Swamp")
	same(t, "Bob of it", knows(g, 1, 0, Library))
	pick(t, g, "Ponder")
	settleTo(t, g, "order")
	if err := g.Submit(0, Answer{Picks: []int{0, 1, 2}}); err != nil {
		t.Fatal(err)
	}
	pick(t, g, g.D.Options[0].Label)
	idle(t, g)
	n := len(knows(g, 0, 0, Library))
	if n != 0 && n != 3 { // shuffled, or the two that were left with the one at the bottom
		t.Errorf("knows %d cards", n)
	}
}

func TestTutorIsSecret(t *testing.T) {
	g := table(t, side{field: many(2, "Swamp"), hand: []string{"Demonic Tutor"}, lib: []string{"Forest", "Shock"}}, side{})
	pick(t, g, "Demonic Tutor")
	settleTo(t, g, "search")
	pick(t, g, "Shock")
	idle(t, g)
	same(t, "Bob of Ann's hand", knows(g, 1, 0, Hand))

	g = table(t, side{field: many(3, "Forest"), hand: []string{"Worldly Tutor"}, lib: []string{"Forest", "Grizzly Bears", "Shock"}}, side{})
	pick(t, g, "Worldly Tutor")
	settleTo(t, g, "search")
	pick(t, g, "Bears")
	idle(t, g)
	same(t, "Bob of the top", knows(g, 1, 0, Library), "Grizzly Bears")
}
