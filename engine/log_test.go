package engine_test

import (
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
