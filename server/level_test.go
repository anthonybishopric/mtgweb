package server

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
)

// Every starter deck of every level can be played.
func TestStarts(t *testing.T) {
	s := newHost(t).s
	if len(s.kit.Starts) != 4 {
		t.Fatalf("%d levels", len(s.kit.Starts))
	}
	for _, x := range s.kit.Starts {
		if len(x.Decks) != 10 {
			t.Errorf("%s has %d decks", x.Level, len(x.Decks))
		}
		for _, m := range adventure.Modes {
			for _, c := range adventure.Colors {
				sv, err := adventure.New(s.world, s.kit, adventure.Generate(s.world, 3), 3, adventure.Choice{Level: x.Level, Mode: m, Color: c, Hero: s.world.Heroes[0]})
				if err != nil {
					t.Fatal(err)
				}
				if err := sv.Ready(s.kit); err != nil {
					t.Errorf("%s %s %s: %v", x.Level, m, c, err)
				}
				if sv.Life != x.Life || sv.Gold != x.Gold || sv.Commander() != (m == "Commander") {
					t.Errorf("%s begins with %d life and %d gold", x.Level, sv.Life, sv.Gold)
				}
			}
		}
	}
}

func TestCommanderAdventure(t *testing.T) {
	h := newHost(t)
	b := h.browser("Ann")
	b.must("POST", "/api/adventure/new", map[string]string{"level": "Hard", "mode": "Commander", "color": "G", "hero": "human_f"}, nil)
	b.must("POST", "/api/adventure/dungeon", map[string]string{"do": "leave"}, nil)
	b.hush()
	type answer struct {
		Save adventure.Save
		Out  struct {
			Game, Lacks string
			Cards       map[string]json.RawMessage
		}
	}
	deck := func(in map[string]any) (a answer) {
		b.must("POST", "/api/adventure/deck", in, &a)
		return
	}
	a := deck(map[string]any{"look": true})
	s := a.Save
	if len(s.Deck) != 99 || len(s.Leads) != 1 || a.Out.Lacks != "" || a.Out.Cards[s.Leads[0].Name] == nil || a.Out.Cards["Wastes"] == nil {
		t.Fatalf("%d cards, led by %v, lacks %q", len(s.Deck), s.Leads, a.Out.Lacks)
	}
	// The collection can be looked at anywhere, and sold in towns. What the deck needs stays.
	var c struct {
		Out struct {
			Used, Prices map[string]int
			Town         bool
		}
	}
	b.must("POST", "/api/adventure/cards", map[string]any{}, &c)
	if c.Out.Prices["R"] != 35 || c.Out.Used[s.Leads[0].Name] != 1 || c.Out.Town {
		t.Errorf("the collection: %+v", c.Out)
	}
	if c := b.do("POST", "/api/adventure/cards", map[string]any{"sell": map[string]int{s.Deck[0]: 1}}, nil); c != 422 {
		t.Errorf("sold in the wild: %d", c)
	}
	// Without its commander a deck is kept, but not played.
	if a = deck(map[string]any{"deck": s.Deck}); a.Out.Lacks == "" || a.Save.Leads != nil {
		t.Error("a deck without a commander is ready")
	}
	if c := b.do("POST", "/api/adventure/duel", map[string]any{"roam": s.Roam[0].ID, "x": s.X, "y": s.Y}, nil); c != 422 {
		t.Errorf("a duel without a commander: %d", c)
	}
	if c := b.do("POST", "/api/adventure/deck", map[string]any{"deck": s.Deck, "leads": []map[string]string{{"name": "Atraxa, Praetors' Voice"}}}, nil); c != 422 {
		t.Errorf("a commander that is not owned: %d", c)
	}
	if a = deck(map[string]any{"deck": s.Deck, "leads": s.Leads}); a.Out.Lacks != "" {
		t.Error(a.Out.Lacks)
	}
	// An empty deck and back.
	if a = deck(map[string]any{"new": true}); len(a.Save.Leads)+len(a.Save.Deck) != 0 {
		t.Error("the empty deck has a commander")
	}
	if a = deck(map[string]any{"pick": 0}); len(a.Save.Leads) != 1 || len(a.Save.Deck) != 99 {
		t.Error("the commander is gone")
	}
	b.must("POST", "/api/adventure/duel", map[string]any{"roam": s.Roam[0].ID, "x": s.X, "y": s.Y}, &a)
	rm, err := h.s.room(a.Out.Game)
	if err != nil {
		t.Fatal(err)
	}
	e := h.s.world.Enemies[s.Roam[0].Enemy]
	if me, foe := rm.g.S.Players[0], rm.g.S.Players[1]; me.Life != 8 || foe.Life != int(float64(e.Life)*1.5+.5) {
		t.Errorf("%d life against %d", me.Life, foe.Life)
	}
}

// A defeat costs what the level says, and only the last one ends in town.
func TestDefeat(t *testing.T) {
	s := newHost(t).s
	sv, err := adventure.New(s.world, s.kit, adventure.Generate(s.world, 3), 3, adventure.Choice{Level: "Normal", Mode: "Constructed", Color: "R", Hero: s.world.Heroes[0]})
	if err != nil {
		t.Fatal(err)
	}
	w := adventure.Generate(s.world, sv.Seed)
	sv.On(w)
	sv.Gold = 100
	lose := func(won bool) {
		sv.Duel = &adventure.Duel{Enemy: sv.Roam[0].Enemy, Roam: sv.Roam[0].ID}
		sv.Finish(s.world, w, s.kit, cardInfo{s}, won, 1, 0)
	}
	x := sv.X
	if lose(false); sv.Life != 10 || sv.Gold != 90 || sv.X != x || sv.Reward.Hurt != 2 || sv.Reward.Woke {
		t.Errorf("after a defeat: %d life, %d gold, %+v", sv.Life, sv.Gold, sv.Reward)
	}
	if lose(true); sv.Life != 10 {
		t.Errorf("a duel that was won cost %d life", 10-sv.Life)
	}
	sv.Life = 2
	if lose(false); sv.Life != 12 || !sv.Reward.Woke {
		t.Errorf("after the last one: %d life, %+v", sv.Life, sv.Reward)
	}
}

func TestBringCommander(t *testing.T) {
	s := newHost(t).s
	raw := forgetest.Save("s", map[string]any{"name": "Robin", "adventure_mode": "Commander", "difficultyName": "Hard", "maxLife": 9, "life": 9, "gold": 10,
		"cards": []string{"1 Shock|FDN|[12]"}, "deckCount": 1, "deckName": "Led", "deckCards": []string{"1 Shock|FDN|[12]", "98 Mountain|FDN|[280]"}, "commanderCards": []string{"1 Krenko, Mob Boss|FDN|[1]"}})
	f, err := forge.ReadSave(raw)
	if err != nil {
		t.Fatal(err)
	}
	sv, _, r := adventure.Bring(s.world, 1, f, nil, nil, s.kit.Levels, s.forgeCard)
	if !sv.Commander() || sv.Level == nil || sv.Level.Foes != 1.5 || len(sv.Leads) != 1 || len(sv.Deck) != 99 || slices.Contains(sv.Deck, "Krenko, Mob Boss") || r.Decks[0].Cards != 100 {
		t.Errorf("brought %s, %+v, led by %v with %d cards", sv.Mode, sv.Level, sv.Leads, len(sv.Deck))
	}
	if err := sv.Ready(s.kit); err != nil {
		t.Error(err)
	}
}
