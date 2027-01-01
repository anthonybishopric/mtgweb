package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// The log tells who became the monarch, and from whom they took it.
func TestMonarchEvents(t *testing.T) {
	g := table(t, side{field: many(4, "Plains"), hand: []string{"Palace Sentinels"}}, side{field: []string{"Hill Giant"}})
	pick(t, g, "Palace Sentinels")
	crown := func() (l []Event) {
		for _, e := range g.S.Events {
			if e.Mode == "BecomeMonarch" {
				l = append(l, e)
			}
		}
		return
	}
	for i := 0; i < 20 && len(crown()) == 0; i++ {
		pick(t, g, "Pass")
	}
	l := crown()
	if len(l) != 1 || l[0].Player != 0 || len(l[0].Aims) != 0 {
		t.Fatalf("the first monarch: %+v", l)
	}
	for i := 0; i < 200 && len(crown()) < 2; i++ {
		if g.D.Kind == "attack" && g.D.Player == 1 {
			if err := g.Submit(1, Answer{Picks: []int{0}}); err != nil {
				t.Fatal(err)
			}
		} else if g.D.Kind == "priority" {
			pick(t, g, "Pass")
		} else if err := g.Submit(g.D.Player, Answer{}); err != nil {
			t.Fatal(err)
		}
		if l = crown(); len(l) > 0 && l[len(l)-1].Player == 1 {
			break
		}
	}
	if len(l) == 0 || l[len(l)-1].Player != 1 || len(l[len(l)-1].Aims) != 1 || l[len(l)-1].Aims[0].I != 0 {
		t.Fatalf("who took the crown: %+v", l)
	}
}
