package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// toAttack passes until the attackers are asked for.
func toAttack(t *testing.T, g *Game) {
	t.Helper()
	for i := 0; i < 50 && g.D.Kind != "attack"; i++ {
		pick(t, g, "Pass")
	}
	if g.D.Kind != "attack" {
		t.Fatalf("no attack, but %q", g.D.Prompt)
	}
}

// send answers with what each of the named creatures attacks.
func send(g *Game, to map[string]Ref) error {
	a := Answer{}
	for i, o := range g.D.Options {
		if r, ok := to[o.Label]; ok {
			a.Picks, a.At = append(a.Picks, i), append(a.At, r)
		}
	}
	return g.Submit(0, a)
}

func attacked(g *Game) map[string]Ref {
	out := map[string]Ref{}
	for _, a := range g.S.Attacks {
		out[g.S.Cards[a.Card.I].Def] = a.Target
	}
	return out
}

// Attackers go where the answer sends them, at two players and a planeswalker, without another question.
func TestAttackersAreSent(t *testing.T) {
	g := round(t, side{field: []string{"Hill Giant", "Grizzly Bears", "Serra Angel"}, full: true}, side{field: []string{"Jace Beleren"}}, side{})
	toAttack(t, g)
	jace := find(t, g, "Jace Beleren")
	to := map[string]Ref{"Hill Giant": {K: "c", I: jace}, "Grizzly Bears": {K: "c", I: jace}, "Serra Angel": PlayerRef(2)}
	if n := len(g.D.Options[0].At); n != 3 {
		t.Errorf("there are %d things to attack, want 3", n)
	}
	if err := send(g, map[string]Ref{"Hill Giant": PlayerRef(0)}); err == nil {
		t.Error("a creature may attack its controller")
	}
	if err := send(g, to); err != nil {
		t.Fatal(err)
	}
	if g.D.Why == "defender" {
		t.Errorf("it still asks: %s", g.D.Prompt)
	}
	got := attacked(g)
	for n, r := range to {
		if got[n] != r {
			t.Errorf("%s attacks %v, want %v", n, got[n], r)
		}
	}
}

// One without a target is asked for, as it always was.
func TestAttackerWithoutTarget(t *testing.T) {
	g := board(t, side{field: []string{"Hill Giant", "Grizzly Bears"}}, side{field: []string{"Jace Beleren"}})
	toAttack(t, g)
	if err := send(g, map[string]Ref{"Hill Giant": {}, "Grizzly Bears": PlayerRef(1)}); err != nil {
		t.Fatal(err)
	}
	if g.D.Why != "defender" || g.D.Prompt != "Hill Giant attacks" {
		t.Errorf("it asks %q", g.D.Prompt)
	}
}

// A creature that must attack does so wherever it is sent, and also if nobody sends it.
func TestForcedAttackerIsSent(t *testing.T) {
	for _, left := range []bool{false, true} {
		g := round(t, side{field: []string{"Juggernaut"}, full: true}, side{}, side{})
		toAttack(t, g)
		if g.D.Options[0].N != 1 {
			t.Error("it does not say that it must attack")
		}
		to := map[string]Ref{"Juggernaut": PlayerRef(2)}
		if left {
			to = nil
		}
		if err := send(g, to); err != nil {
			t.Fatal(err)
		}
		if left {
			if g.D.Why != "defender" {
				t.Errorf("it asks %q", g.D.Prompt)
			}
		} else if got := attacked(g)["Juggernaut"]; got != PlayerRef(2) {
			t.Errorf("it attacks %v", got)
		}
	}
}

// The question for blockers says which attackers one creature is not enough for.
func TestBlockersNeeded(t *testing.T) {
	g := board(t, side{field: []string{"Boggart Brute", "Hill Giant"}}, side{field: []string{"Grizzly Bears", "Serra Angel"}})
	toAttack(t, g)
	if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10 && g.D.Kind != "block"; i++ {
		pick(t, g, "Pass")
	}
	if want := find(t, g, "Boggart Brute"); len(g.D.Need) != 1 || g.D.Need[0] != [2]int{want, 2} {
		t.Errorf("it needs %v", g.D.Need)
	}
}
