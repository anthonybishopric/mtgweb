package ai

import (
	"slices"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// "As Indominus Rex enters, discard any number of creature cards", for the
// keywords they have. The AI gives up those that are worth it, and no others.
func TestIndominus(t *testing.T) {
	db := data.Load().DB
	s := &engine.State{Turn: 9, Phase: engine.Main1, Began: true, Winner: -1, NextItem: 1, Rng: 1}
	add := func(p int, z engine.Zone, names ...string) (ids []int) {
		for _, n := range names {
			id := len(s.Cards)
			s.Cards = append(s.Cards, engine.Card{ID: id, Def: n, Owner: p, Ctrl: p, Base: p, Zone: z})
			ids = append(ids, id)
		}
		return
	}
	for p := range s.Players {
		s.Players[p] = engine.Player{Name: []string{"Ann", "Bob"}[p], Life: 20}
		s.Players[p].Library = add(p, engine.Library, slices.Repeat([]string{"Plains"}, 20)...)
	}
	s.Field = append(add(0, engine.Battlefield, "Island", "Island", "Forest", "Forest", "Swamp"), add(1, engine.Battlefield, "Hill Giant", "Plains")...)
	s.Players[0].Hand = add(0, engine.Hand, "Indominus Rex, Alpha", "Grizzly Bears", "Serra Angel", "Vampire Nighthawk")
	g := engine.Resume(db, engine.Saved{Base: s})
	ais := [2]*Player{{Seat: 0, Budget: 5 * time.Second}, {Seat: 1, Budget: 50 * time.Millisecond}}
	for i := 0; i < 20 && g.D != nil && g.S.Turn == 9; i++ {
		p := g.D.Player
		sim, ok := g.ViewFor(p, nil).Open(db)
		a := ais[p].Decide(sim, ok)
		t.Log(Describe(g.D, a))
		if err := g.Submit(p, a); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, id := range g.S.Players[0].Grave {
		got = append(got, g.S.Cards[id].Def)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"Serra Angel", "Vampire Nighthawk"}) {
		t.Errorf("discarded %q", got)
	}
}
