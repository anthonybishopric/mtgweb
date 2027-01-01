package engine_test

import "testing"

// What is to happen in an extra turn waits while one that was added later comes first.
func TestFinalFortune(t *testing.T) {
	for _, c := range []struct {
		hand []string
		turn int
	}{{[]string{"Final Fortune"}, 4}, {[]string{"Final Fortune", "Time Warp"}, 5}, {[]string{"Time Warp", "Final Fortune"}, 4}} {
		g := rich(table(t, side{hand: c.hand}, side{}))
		for _, n := range c.hand {
			g = rich(g)
			pick(t, g, n)
			settle(t, g, "Ann")
		}
		for i := 0; i < 300 && g.D != nil; i++ {
			do(t, g, "Pass")
		}
		if !g.S.Over {
			t.Fatal("the game goes on")
		}
		want(t, "winner", g.S.Winner, 1)
		want(t, "turn", g.S.Turn, c.turn)
	}
}

func TestWitnessProtection(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Witness Protection"}}, side{field: []string{"Serra Angel"}}))
	pick(t, g, "Witness")
	settle(t, g, "Serra")
	for id, n := range g.ViewFor(0, map[string]bool{}).Now {
		if n.Name != "Legitimate Businessperson" && g.S.Cards[id].Def == "Serra Angel" {
			t.Errorf("it is called %q", n.Name)
		}
	}
}
