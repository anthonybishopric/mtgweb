package ai

import (
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// Of two legends of one name the computer keeps the one that has more to it.
func TestKeepsLegend(t *testing.T) {
	db := data.Load().DB
	for old := range 2 {
		s := &engine.State{Turn: 3, Phase: engine.Main1, Began: true, Winner: -1, NextItem: 1, Rng: 1, Players: []engine.Player{{Name: "Ann", Life: 20}, {Name: "Bob", Life: 20}}}
		for i := range 2 {
			s.Cards = append(s.Cards, engine.Card{ID: i, Def: "Isamaru, Hound of Konda", Zone: engine.Battlefield})
			s.Field = append(s.Field, i)
		}
		s.Cards[old].Counters = map[string]int{"P1P1": 1}
		g := engine.Resume(db, engine.Saved{Base: s})
		if g.D.Why != "legend" {
			t.Fatalf("asked %+v", g.D)
		}
		if a := instinct(g, g.D); a.Picks[0] != old {
			t.Errorf("keeps number %d and not %d", a.Picks[0], old)
		}
	}
}
