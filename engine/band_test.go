package engine_test

import (
	"slices"
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// fight attacks with everything, blocks with what say allows, and answers the
// questions about it with the options that say names, in turn.
func fight(t *testing.T, g *Game, block func(*Decision) [][2]int, say map[string][]string) *Game {
	t.Helper()
	for i := 0; i < 200 && g.D != nil && g.S.Phase != Main2; i++ {
		a := Answer{}
		switch g.D.Kind {
		case "priority":
			do(t, g, "Pass")
			continue
		case "attack":
			for k := range g.D.Options {
				a.Picks = append(a.Picks, k)
			}
		case "block":
			a.Pairs = block(g.D)
		case "choose":
			for _, w := range say[g.D.Why] {
				for k, o := range g.D.Options {
					if strings.Contains(o.Label, w) && !slices.Contains(a.Picks, k) && len(a.Picks) < g.D.Max {
						a.Picks = append(a.Picks, k)
						break
					}
				}
			}
			if g.D.Why == "band" && !strings.Contains(g.D.Prompt, "band") {
				t.Error(g.D.Prompt)
			}
			if g.D.Why == "band" {
				say["band"] = nil
			}
		}
		if err := g.Submit(g.D.Player, a); err != nil {
			t.Fatalf("%s: %v", g.D.Prompt, err)
		}
	}
	return g
}

func name(g *Game, id int) string { return g.Def(id).Name }

func down(g *Game, p int) (out []string) {
	for _, id := range g.S.Players[p].Grave {
		out = append(out, name(g, id))
	}
	slices.Sort(out)
	return
}

func first(d *Decision) [][2]int { return [][2]int{{d.Options[0].Ref.I, d.Options[0].Can[0]}} }

func everything(d *Decision) (out [][2]int) {
	for _, o := range d.Options {
		out = append(out, [2]int{o.Ref.I, o.Can[0]})
	}
	return
}

func TestBanding(t *testing.T) {
	// The blocker of one of a band is dealt damage by both, and its own goes where the attacker says.
	g := fight(t, table(t, side{field: []string{"Benalish Hero", "Hill Giant"}}, side{field: []string{"Hill Giant"}}), first,
		map[string][]string{"band": {"Benalish", "Hill"}, "divide": {"Benalish"}})
	if x, y := down(g, 0), down(g, 1); !slices.Equal(x, []string{"Benalish Hero"}) || !slices.Equal(y, []string{"Hill Giant"}) {
		t.Errorf("dead: %q and %q", x, y)
	}
	want(t, "life", g.S.Players[1].Life, 20)
	// Without a band the other one is not blocked.
	g = fight(t, table(t, side{field: []string{"Benalish Hero", "Hill Giant"}}, side{field: []string{"Serra Angel"}}), first, map[string][]string{})
	want(t, "life", g.S.Players[1].Life, 17)
	// A blocker with banding lets the defender say where the attacker's damage goes.
	g = fight(t, table(t, side{field: []string{"Craw Wurm"}}, side{field: []string{"Benalish Hero", "Hill Giant"}}), everything,
		map[string][]string{"divide": {"Benalish"}})
	if x := down(g, 1); !slices.Equal(x, []string{"Benalish Hero"}) {
		t.Errorf("dead: %q", x)
	}
}

func TestDealing(t *testing.T) {
	for _, c := range []struct{ to, dead string }{{"Grizzly", "Grizzly Bears"}, {"Hill", "Hill Giant"}} {
		g := fight(t, table(t, side{field: []string{"Hill Giant"}}, side{field: []string{"Grizzly Bears", "Hill Giant"}}), everything, map[string][]string{"order": {c.to, "Grizzly", "Hill"}})
		if x := down(g, 1); !slices.Equal(x, []string{c.dead}) {
			t.Errorf("%s first: dead %q", c.to, x)
		}
	}
	// What blocks two creatures deals its damage once.
	g := fight(t, table(t, side{field: []string{"Grizzly Bears", "Savannah Lions"}}, side{field: []string{"Palace Guard"}}),
		func(d *Decision) (out [][2]int) {
			for _, c := range d.Options[0].Can {
				out = append(out, [2]int{d.Options[0].Ref.I, c})
			}
			return
		}, map[string][]string{})
	if x := down(g, 0); !slices.Equal(x, []string{"Savannah Lions"}) {
		t.Errorf("dead: %q", x)
	}
}

// Only mana of the right color can pay for X in Consume Spirit.
func TestColoredX(t *testing.T) {
	for _, c := range []struct {
		lands []string
		most  int
	}{{[]string{"Swamp", "Swamp", "Swamp", "Mountain", "Mountain", "Mountain"}, 2}, {[]string{"Swamp", "Mountain", "Mountain"}, 0}} {
		g := table(t, side{hand: []string{"Consume Spirit"}, field: c.lands}, side{})
		for i, o := range g.D.Options {
			if o.Label == "Consume Spirit" {
				if err := g.Submit(0, Answer{Picks: []int{i}}); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		if g.D.Why != "x" {
			t.Fatal(g.D.Prompt)
		}
		want(t, "the most for X", g.D.Options[len(g.D.Options)-1].N, c.most)
	}
}
