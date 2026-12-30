package engine_test

import (
	"slices"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// told counts the events the log speaks of, for cards that left a library.
func told(g *Game, mode string, to Zone, text string) (n int) {
	for _, e := range g.S.Events {
		if e.Mode == mode && (mode != "ChangesZone" || e.From == Library && e.To == to && e.Text == text) {
			n++
		}
	}
	return
}

// The log can tell a mill from a surveil, and knows of a shuffle.
func TestLogEvents(t *testing.T) {
	deck := many(9, "Hill Giant")
	g := table(t, side{field: many(3, "Island"), hand: []string{"Undercity Sewers", "Tome Scour"}, lib: deck}, side{lib: deck})
	pick(t, g, "Undercity Sewers")
	settle(t, g, "Hill Giant")
	want(t, "surveils", told(g, "Surveil", 0, ""), 1)
	want(t, "surveiled away", told(g, "ChangesZone", Graveyard, ""), 1)
	pick(t, g, "Tome Scour", "Bob")
	settle(t, g)
	want(t, "milled", told(g, "ChangesZone", Graveyard, "mill"), 5)

	g = table(t, side{field: []string{"Evolving Wilds"}, lib: append(deck, "Forest")}, side{})
	pick(t, g, "Evolving Wilds")
	settle(t, g, "Forest")
	want(t, "found", told(g, "ChangesZone", Battlefield, ""), 1)
	want(t, "shuffles", told(g, "Shuffled", 0, ""), 1)
}

// The log can say what spells and triggers are aimed at.
func TestLogTargets(t *testing.T) {
	aims := func(g *Game, mode, card string) (out []string) {
		for _, e := range g.S.Events {
			if e.Mode != mode || g.S.Cards[e.Card.I].Def != card {
				continue
			}
			for _, r := range e.Aims {
				if r.K == "p" {
					out = append(out, g.S.Players[r.I].Name)
				} else {
					out = append(out, g.S.Cards[r.I].Def)
				}
			}
			out = append(out, ".")
		}
		return
	}
	check := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, not %q", what, got, want)
		}
	}
	g := table(t, side{field: many(5, "Mountain"), hand: []string{"Lightning Bolt", "Flametongue Kavu"}}, side{field: []string{"Hill Giant"}})
	pick(t, g, "Lightning Bolt", "Bob")
	settle(t, g)
	check("a spell", aims(g, "SpellCast", "Lightning Bolt"), "Bob", ".")
	pick(t, g, "Flametongue Kavu")
	settle(t, g, "Hill Giant")
	check("a creature", aims(g, "SpellCast", "Flametongue Kavu"), ".")
	check("its trigger", aims(g, "Trigger", "Flametongue Kavu"), "Hill Giant", ".")

	g = table(t, side{field: many(3, "Forest"), hand: []string{"Elvish Visionary"}, lib: many(3, "Forest")}, side{})
	pick(t, g, "Elvish Visionary")
	settle(t, g)
	check("a trigger with no target", aims(g, "Trigger", "Elvish Visionary"), ".")
}
