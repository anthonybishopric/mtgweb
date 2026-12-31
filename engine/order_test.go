package engine_test

import (
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/engine"
)

// Whoever has several abilities that trigger together says which goes first.
func TestOrderOfTriggers(t *testing.T) {
	db := data.Load().DB
	start := func(field ...string) *Game {
		g := table(t, side{field: append(field, "Forest", "Forest"), hand: []string{"Grizzly Bears"}}, side{})
		pick(t, g, "Grizzly Bears")
		for i := 0; i < 20 && g.D.Why != "order" && len(g.S.Stack) != 0; i++ {
			if g.D.Kind != "priority" {
				reply(t, g)
				continue
			}
			trig := g.S.Stack[len(g.S.Stack)-1].Kind == "trigger"
			if trig {
				break
			}
			do(t, g, "Pass")
		}
		return g
	}
	names := func(g *Game) string { // of what is on the stack, the first to resolve first
		var l []string
		for i := len(g.S.Stack) - 1; i >= 0; i-- {
			l = append(l, db.Get(g.S.Stack[i].Def).Name)
		}
		return strings.Join(l, ", ")
	}
	const tremors, warden = "Impact Tremors", "Soul Warden"

	g := start(tremors, warden, warden)
	d := g.D
	if d.Why != "order" || d.Player != 0 || len(d.Options) != 2 || d.Min != 2 {
		t.Fatalf("asked %+v", d)
	}
	at := map[string]int{}
	for i, o := range d.Options {
		for _, n := range []string{tremors, warden} {
			if strings.Contains(o.Label, n) {
				at[n] = i
			}
		}
		if strings.Contains(o.Label, warden) != strings.HasSuffix(o.Label, "(2 times)") {
			t.Errorf("one is called %q", o.Label)
		}
	}
	saved, err := g.Save()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ first, last, want string }{
		{tremors, warden, "Impact Tremors, Soul Warden, Soul Warden"}, {warden, tremors, "Soul Warden, Soul Warden, Impact Tremors"},
	} {
		h, err := Load(db, saved)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Submit(0, Answer{Picks: []int{at[x.first], at[x.last]}}); err != nil {
			t.Fatal(err)
		}
		if got := names(h); got != x.want {
			t.Errorf("with %s first the stack is %s", x.first, got)
		}
	}

	// Nothing is asked about copies of one ability.
	if g := start(warden, warden, warden); g.D.Why == "order" || len(g.S.Stack) != 3 {
		t.Errorf("asked %q", g.D.Prompt)
	}
}
