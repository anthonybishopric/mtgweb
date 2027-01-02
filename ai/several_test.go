package ai

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// table is Ann's main phase on turn 9, with these cards. "=3" after the name of one is its loyalty.
func table(field, theirs, hand, held []string) *engine.Game {
	s := &engine.State{Turn: 9, Phase: engine.Main1, Began: true, Winner: -1, NextItem: 1, Rng: 1, Players: make([]engine.Player, 2)}
	add := func(p int, z engine.Zone, names []string) (ids []int) {
		for _, n := range names {
			id := len(s.Cards)
			n, loyalty, _ := strings.Cut(n, "=")
			c := engine.Card{ID: id, Def: n, Owner: p, Ctrl: p, Base: p, Zone: z}
			if l, err := strconv.Atoi(loyalty); err == nil {
				c.Counters = map[string]int{"LOYALTY": l}
			}
			s.Cards = append(s.Cards, c)
			ids = append(ids, id)
		}
		return
	}
	for p := range s.Players {
		s.Players[p] = engine.Player{Name: []string{"Ann", "Bob"}[p], Life: 20}
		s.Players[p].Library = add(p, engine.Library, slices.Repeat([]string{"Plains"}, 20))
		s.Players[p].Hand = add(p, engine.Hand, [][]string{hand, held}[p])
	}
	s.Field = append(add(0, engine.Battlefield, field), add(1, engine.Battlefield, theirs)...)
	return engine.Resume(data.Load().DB, engine.Saved{Base: s})
}

// finish lets two AIs play until the turn is over, and returns what Ann answered.
func finish(t *testing.T, g *engine.Game) (did []string) {
	t.Helper()
	for i := 0; i < 60 && g.D != nil && g.S.Turn == 9; i++ {
		p := g.D.Player
		sim, ok := g.ViewFor(p, nil).Open(g.DB)
		a := (&Player{Seat: p, Budget: time.Second}).Decide(sim, ok)
		if p == 0 {
			did = append(did, Describe(g.D, a))
		}
		if err := g.Submit(p, a); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func names(g *engine.Game, ids []int) (out []string) {
	for _, id := range ids {
		out = append(out, g.S.Cards[id].Def)
	}
	slices.Sort(out)
	return
}

// "As Indominus Rex enters, discard any number of creature cards", for the
// keywords they have. The AI gives up those that are worth it, and no others.
func TestIndominus(t *testing.T) {
	g := table([]string{"Island", "Island", "Forest", "Forest", "Swamp"}, []string{"Hill Giant", "Plains"},
		[]string{"Indominus Rex, Alpha", "Grizzly Bears", "Serra Angel", "Vampire Nighthawk"}, nil)
	did := finish(t, g)
	if got := names(g, g.S.Players[0].Grave); !slices.Equal(got, []string{"Serra Angel", "Vampire Nighthawk"}) {
		t.Errorf("discarded %q: %q", got, did)
	}
}

// Rankle's "choose any number" takes the best creature for the worst, but not
// Rankle, and it counts when the AI decides whether to attack.
func TestRankle(t *testing.T) {
	rankle := "Rankle, Master of Pranks"
	g := table([]string{rankle, "Memnite"}, []string{"Colossal Dreadmaw"}, nil, []string{"Shock", "Serra Angel"})
	did := finish(t, g)
	if got := names(g, g.S.Players[0].Grave); !slices.Equal(got, []string{"Memnite"}) || len(g.S.Players[1].Grave) != 2 {
		t.Errorf("gave up %q for %q: %q", got, names(g, g.S.Players[1].Grave), did)
	}
	g = table([]string{rankle}, []string{"Plains"}, nil, nil)
	did = finish(t, g)
	if len(g.S.Players[0].Grave) != 0 || g.S.Players[1].Life != 17 {
		t.Errorf("Rankle alone: %q", did)
	}

	worth := func(card string) int {
		g := table([]string{card, "Memnite"}, []string{"Colossal Dreadmaw"}, nil, nil)
		for g.D.Kind == "priority" {
			g.Submit(g.D.Player, engine.Answer{Picks: []int{0}})
		}
		a := &Player{Budget: time.Second}
		stay, _, _ := a.play(g, []engine.Answer{{}})
		hit, _, _ := a.play(g, []engine.Answer{{Picks: []int{0}}})
		return hit - stay
	}
	if r, w := worth(rankle), worth("Wind Drake"); r < w+100 {
		t.Errorf("an attack with Rankle is worth %d, with Wind Drake %d", r, w)
	}
}

// Whoever may choose from the other player's hand takes the best card, and
// thinks that worth a card even before seeing the hand.
func TestTakesTheBest(t *testing.T) {
	swamps := slices.Repeat([]string{"Swamp"}, 5)
	for _, c := range []struct {
		spell string
		held  []string
		lost  string
	}{
		{"Coercion", []string{"Plains", "Shock", "Serra Angel", "Grizzly Bears"}, "Serra Angel"},
		{"Duress", []string{"Shock", "Wrath of God", "Serra Angel"}, "Wrath of God"},
	} {
		g := table(swamps, swamps, []string{c.spell}, c.held)
		did := finish(t, g)
		if got := names(g, g.S.Players[1].Grave); !slices.Equal(got, []string{c.lost}) {
			t.Errorf("%s took %q: %q", c.spell, got, did)
		}
	}
}

// A land too many is worth less than a spell, and an unseen card lies between.
func TestHeldValue(t *testing.T) {
	g := table(slices.Repeat([]string{"Plains"}, 7), nil, []string{"Plains", "Serra Angel"}, nil)
	h := g.S.Players[0].Hand
	if land, angel := heldValue(g, h[0]), heldValue(g, h[1]); land >= unseen || angel <= unseen {
		t.Errorf("a land is worth %d, Serra Angel %d", land, angel)
	}
}

// Two piles are made about even, and the lesser one is lost.
func TestPiles(t *testing.T) {
	g := table(slices.Repeat([]string{"Swamp"}, 4), []string{"Serra Angel", "Grizzly Bears", "Hill Giant", "Memnite"}, []string{"Do or Die"}, nil)
	did := finish(t, g)
	left := names(g, g.S.Players[1].Grave)
	if n := len(left); n == 0 || n == 4 || slices.Contains(left, "Serra Angel") {
		t.Errorf("Bob lost %q: %q", left, did)
	}
}
