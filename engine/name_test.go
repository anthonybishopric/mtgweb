package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// Any card can be named, if it is one that the effect allows, and no other question takes a name.
func TestNameAnyCard(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Nevermore"}}, side{}))
	if g.Submit(0, Answer{Name: "Serra Angel"}) == nil {
		t.Error("a name was taken where none was asked for")
	}
	pick(t, g, "Nevermore")
	for i := 0; g.D.Why != "name"; i++ {
		if i > 10 {
			t.Fatal("it does not ask for a name")
		}
		if err := g.Submit(g.D.Player, Answer{Picks: []int{0}}); err != nil {
			t.Fatal(err)
		}
	}
	if !g.D.Any || g.D.Among != "-t:land" {
		t.Errorf("it asks for %v %q", g.D.Any, g.D.Among)
	}
	for _, n := range []string{"Forest", "No Such Card", "token:Goblin"} {
		if g.Submit(0, Answer{Name: n}) == nil {
			t.Errorf("%s was named", n)
		}
		for i := 0; i < 10 && g.D.Why != "name"; i++ { // the step began again
			g.Submit(g.D.Player, Answer{Picks: []int{0}})
		}
	}
	if err := g.Submit(0, Answer{Name: "Serra Angel"}); err != nil {
		t.Error(err)
	}
}
