package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// Cards of Reality Fracture that matter while creatures attack. The others are
// in testdata/cards.txt.

// sends attacks with so many creatures, each at the first of the words that it can, and
// returns how many attack what.
func sends(t *testing.T, g *Game, n int, words ...string) map[string]int {
	t.Helper()
	for i := 0; i < 50 && g.D.Kind != "attack"; i++ {
		do(t, g, "Pass")
	}
	a := Answer{}
	for i := range n {
		a.Picks = append(a.Picks, i)
	}
	if err := g.Submit(g.D.Player, a); err != nil {
		t.Fatal(err)
	}
	for g.D.Kind != "priority" {
		reply(t, g, words...)
	}
	at := map[string]int{}
	for _, x := range g.S.Attacks {
		if x.Target.K == "p" {
			at["Bob"]++
		} else {
			at[g.S.Cards[x.Target.I].Def]++
		}
	}
	return at
}

func TestTomikGuardsPlaneswalkers(t *testing.T) {
	giants := side{field: many(3, "Hill Giant")}
	g := table(t, giants, side{field: []string{"Garruk, Curse Breaker"}})
	want(t, "attack Garruk", sends(t, g, 3, "Garruk")["Garruk, Curse Breaker"], 3)
	g = table(t, giants, side{field: []string{"Garruk, Curse Breaker", "Chandra, Torch of Defiance", "Tomik, Orzhov Lawmage"}})
	at := sends(t, g, 3, "Garruk", "Chandra")
	want(t, "attack Garruk", at["Garruk, Curse Breaker"], 1)
	want(t, "attack Chandra", at["Chandra, Torch of Defiance"], 1)
	want(t, "attack Bob", at["Bob"], 1)
}

// Crawlspace keeps all but two away from the player, and nobody from the planeswalkers.
func TestCrawlspaceLeavesPlaneswalkers(t *testing.T) {
	g := table(t, side{field: many(4, "Hill Giant")}, side{field: []string{"Garruk, Curse Breaker", "Crawlspace"}})
	at := sends(t, g, 4, "Bob")
	want(t, "attack Bob", at["Bob"], 2)
	want(t, "attack Garruk", at["Garruk, Curse Breaker"], 2)
	g = table(t, side{field: many(4, "Hill Giant")}, side{field: []string{"Crawlspace"}})
	want(t, "attack Bob", sends(t, g, 4)["Bob"], 2)
}

func TestGideonsMemorialShoots(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Gideon's Memorial", "Forest"}}, side{field: []string{"Serra Angel"}}))
	for _, o := range g.D.Options {
		if strings.Contains(o.Label, "4 damage") {
			t.Fatal("it has a target though nothing attacks")
		}
	}
	sends(t, g, 1)
	g = rich(g)
	pick(t, g, "4 damage")
	calm(t, g, "Hill Giant")
	want(t, "giants", count(g, Battlefield, "Hill Giant"), 0)
	want(t, "memorials in the graveyard", count(g, Graveyard, "Gideon's Memorial"), 1)
}
