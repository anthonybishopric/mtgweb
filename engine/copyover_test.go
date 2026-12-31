package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// What becomes a copy of something else loses what an earlier copy effect made
// different about it, and has it back when the later one was only for a while.
func TestCopyOver(t *testing.T) {
	offspring := func(t *testing.T, field ...string) *Game {
		g := rich(table(t, side{field: field, hand: []string{"Flowerfoot Swordmaster", "Cytoshape", "Advent of the Wurm"}}, side{field: []string{"Serra Angel"}}))
		pick(t, g, "Flowerfoot Swordmaster")
		calm(t, g, "Yes")
		return g
	}
	small := func(t *testing.T, g *Game) int {
		for _, id := range g.S.Field {
			if c := g.S.Cards[id]; c.Token && c.Def == "Flowerfoot Swordmaster" {
				return id
			}
		}
		t.Fatal("there is no offspring")
		return 0
	}
	t.Run("for good", func(t *testing.T) {
		g := offspring(t, "Brudiclad, Telchor Engineer")
		id := small(t, g)
		pt(t, g, id, 1, 1)
		pick(t, g, "Advent of the Wurm")
		calm(t, g)
		act(t, g, "", "attack ~ Wurm")
		pt(t, g, id, 5, 5)
	})
	t.Run("the other way", func(t *testing.T) {
		g := offspring(t, "Brudiclad, Telchor Engineer")
		id := small(t, g)
		pick(t, g, "Advent of the Wurm")
		calm(t, g)
		act(t, g, "", "attack ~ Flowerfoot")
		for _, x := range g.S.Field {
			if g.S.Cards[x].Token {
				pt(t, g, x, g.Chars(id).P, g.Chars(id).T)
				want(t, "toughness", g.Chars(x).T, 1)
			}
		}
	})
	t.Run("for a turn", func(t *testing.T) {
		g := offspring(t)
		id := small(t, g)
		for i, o := range g.D.Options {
			if o.Label == "Cytoshape" {
				if err := g.Submit(g.D.Player, Answer{Picks: []int{i}}); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		for i, o := range g.D.Options {
			if o.Ref != nil && o.Ref.I == id {
				if err := g.Submit(g.D.Player, Answer{Picks: []int{i}}); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		for g.D.Kind != "priority" || len(g.S.Stack) > 0 {
			if g.D.Kind == "priority" {
				do(t, g, "Pass")
			} else {
				reply(t, g, "Serra Angel")
			}
		}
		pt(t, g, id, 5, 4) // with what being a target gave it
		act(t, g, "", "to foe upkeep")
		pt(t, g, id, 1, 1)
	})
}
