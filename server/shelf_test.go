package server

import (
	"fmt"
	"math"
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
)

// Somebody has an adventure, brings another from Forge, and goes on with either.
func TestSeveralAdventures(t *testing.T) {
	h := newHost(t)
	b := h.adventurer("Ann")
	begin := func(level string) {
		b.must("POST", "/api/adventure/new", map[string]string{"level": level, "mode": "Constructed", "color": "G", "hero": "human_f"}, nil)
	}
	now := func() (s adventure.Save) {
		var a struct{ Save adventure.Save }
		b.must("GET", "/api/adventure", nil, &a)
		return a.Save
	}
	list := func() (l []shelfLine) { b.must("GET", "/api/adventures", nil, &l); return }
	begin("Easy")
	b.must("POST", "/api/adventure/dungeon", map[string]string{"do": "leave"}, nil)
	b.hush()
	// The world is of Forge's size, and its map comes only to those who do not have it.
	var o struct {
		Save   adventure.Save
		Size   int
		Map    []byte
		Places []adventure.Place
	}
	if b.must("GET", "/api/adventure", nil, &o); o.Size != 700 || len(o.Map) != 700*700 || len(o.Places) != 749 || len(o.Save.Roam) == 0 {
		t.Errorf("a world of %d with %d places", o.Size, len(o.Places))
	}
	for _, p := range o.Places {
		if p.Name == "" {
			t.Errorf("%s has no name", p.Type)
		}
	}
	o.Map = nil
	if b.must("GET", fmt.Sprint("/api/adventure?have=", o.Save.Seed), nil, &o); o.Map != nil || len(o.Places) != 749 {
		t.Error("the map comes again")
	}
	// A duel that is not over when the player turns to another adventure.
	first := now()
	var d struct{ Out struct{ Game string } }
	b.must("POST", "/api/adventure/duel", map[string]any{"roam": first.Roam[0].ID, "x": first.X, "y": first.Y}, &d)
	file := forgetest.Save("s", map[string]any{"name": "Robin", "life": 9, "maxLife": 12, "gold": 1234, "cards": []string{"4 Shock|FDN|[12]"}})
	if c := b.upload("/api/adventure/bring?keep=1", file, nil); c != 200 {
		t.Fatalf("status %d", c)
	}
	// Without a world of their own, they begin where everybody does, in a large one.
	o.Map = nil
	if b.must("GET", "/api/adventure", nil, &o); o.Size != 700 || math.Hypot(o.Save.X-5608, o.Save.Y-5608) > 64 || len(o.Save.Roam) == 0 {
		t.Errorf("Robin is at %.0f, %.0f in a world of %d", o.Save.X, o.Save.Y, o.Size)
	}
	l := list()
	if len(l) != 2 || l[0].ID != "" || l[0].Name != "Robin" || l[1].Duel != d.Out.Game || l[1].Gold != 500 {
		t.Fatalf("the adventures are %+v", l)
	}
	// It ends while the other one goes on.
	rm, err := h.s.room(d.Out.Game)
	if err != nil {
		t.Fatal(err)
	}
	rm.g.Concede(0)
	if err := h.s.settleDuel(rm); err != nil {
		t.Fatal(err)
	}
	if s := now(); s.Name != "Robin" || s.Gold != 1234 || s.Losses != 0 {
		t.Errorf("the other adventure lost: %+v", s)
	}
	b.must("POST", "/api/adventures", map[string]string{"take": l[1].ID}, nil)
	if s := now(); s.Seed != first.Seed || s.Duel != nil || s.Losses != 1 || s.Gold != 490 {
		t.Errorf("back in the first one: %d gold, %d lost, duel %v", s.Gold, s.Losses, s.Duel)
	}
	if c := b.do("POST", "/api/adventures", map[string]string{"take": l[1].ID}, nil); c != 422 {
		t.Errorf("one that was taken is taken again: %d", c)
	}
	l = list()
	other := h.adventurer("Ann")
	other.do("POST", "/api/adventures", map[string]string{"drop": l[1].ID}, nil)
	if len(list()) != 2 {
		t.Error("somebody else deleted an adventure")
	}
	b.must("POST", "/api/adventures", map[string]string{"drop": l[1].ID}, nil)
	for range maxAdventures - 1 {
		begin("Hard")
	}
	if c := b.do("POST", "/api/adventure/new", map[string]string{"level": "Easy", "mode": "Constructed", "color": "G", "hero": "human_f"}, nil); c != 422 || len(list()) != maxAdventures {
		t.Errorf("one too many gives %d, and there are %d", c, len(list()))
	}
}
