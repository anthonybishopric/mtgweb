package server

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/engine"
)

// Every item can be worn into a duel, and the computer plays with and against what it brings.
func TestItemsInDuels(t *testing.T) {
	h := newHost(t)
	k, db := h.s.kit, h.s.cards.DB
	fault := ""
	db.Fault = func(err any, stack []byte) { fault = string(stack) }
	var lacks []string
	bots := h.s.world.Starters
	for _, name := range slices.Sorted(maps.Keys(k.Items)) {
		d := k.Items[name]
		if !k.Works(d) {
			lacks = append(lacks, name)
		}
		if d.EquipmentSlot == "" || d.Effect == nil {
			continue
		}
		s := &adventure.Save{Life: 20, Max: 20, Shards: 9}
		s.Gain(name)
		if err := s.Wear(k, s.Items[0].ID); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		me, foe := s.Sides(k)
		if len(me.Field)+len(me.Command)+len(foe.Field) == 0 && me.More == 0 {
			continue
		}
		fault = ""
		g := engine.NewGame(db, 7, []engine.Seat{{Name: "Ann", Deck: bots["Green"], Life: 20 + me.Life, Field: me.Field, Command: me.Command, More: me.More, Shards: me.Shards},
			{Name: "Bob", Deck: bots["Red"], Life: 20 + foe.Life, Field: foe.Field, Command: foe.Command}})
		if n := len(g.S.Players[0].Hand); n != 7+me.More {
			t.Errorf("%s: %d cards in hand", name, n)
		}
		for i := range 2 {
			if n := len(g.S.Players[i].Command); n != len([][]string{me.Command, foe.Command}[i]) {
				t.Errorf("%s: %d cards in the command zone", name, n)
			}
		}
		if len(g.S.Field) != len(me.Field)+len(foe.Field) {
			t.Errorf("%s: %d cards on the battlefield", name, len(g.S.Field))
		}
		ais := []*ai.Player{{Seat: 0, Budget: time.Millisecond}, {Seat: 1, Budget: time.Millisecond}}
		for n := 0; g.D != nil && n < 250; n++ {
			p := g.D.Player
			v, ok := g.ViewFor(p, nil).Open(db)
			if err := g.Submit(p, ais[p].Decide(v, ok)); err != nil && g.D != nil {
				t.Errorf("%s: the computer's move: %v", name, err)
				break
			}
		}
		if fault != "" {
			t.Errorf("%s: the rules crashed: %s", name, fault[:min(900, len(fault))])
		}
		for _, p := range g.S.Players {
			if p.Shards < 0 {
				t.Errorf("%s: %d shards", name, p.Shards)
			}
		}
	}
	t.Logf("%d items do not fully work: %s", len(lacks), strings.Join(lacks, ", "))
	if len(lacks) > 30 {
		t.Error("too many items do not work")
	}
}

func TestItems(t *testing.T) {
	h := newHost(t)
	ann := h.adventurer("Ann")
	file := forgetest.Save("s", map[string]any{"name": "Robin", "maxLife": 12, "life": 6, "gold": 90000, "shards": 12, "cards": []string{"4 Shock|FDN|[12]"}, "deckCount": 1, "deckName": "Forty", "deckCards": []string{"40 Mountain"}, "worldPosX": []float32{160}, "worldPosY": []float32{16 * 30},
		"inventory": []forgetest.Item{{ID: 5, Name: "Garruk's Mighty Axe", Slot: "Left"}, {ID: 6, Name: "Steel Boots", Slot: "Boots"}, {ID: 7, Name: "White Staff", Slot: "Ability1"}, {ID: 8, Name: "Sol Ring", Slot: "Left"}}},
		forgetest.World(40, forgetest.Place{Name: "Plains Capital", Label: "Ox", X: 160, Y: 16 * 30}))
	var r adventure.Brought
	ann.upload("/api/adventure/bring?keep=1", file, &r)
	type reply struct {
		Save adventure.Save
		Out  struct {
			Items []adventure.About
			Used  *adventure.Used
			Goods []struct {
				Name  string
				Price int
				Owned bool
				About adventure.About
			}
		}
	}
	do := func(path string, in map[string]any) (r reply) {
		t.Helper()
		ann.must("POST", "/api/adventure/"+path, in, &r)
		return
	}
	id := map[string]string{}
	for _, a := range do("items", map[string]any{"do": "look"}).Out.Items {
		id[a.Name] = a.ID
	}
	for _, a := range do("items", map[string]any{"do": "look"}).Out.Items {
		if on := map[string]bool{"Garruk's Mighty Axe": true, "Steel Boots": true, "White Staff": true}[a.Name]; on && !a.Worn {
			do("items", map[string]any{"do": "wear", "id": a.ID})
		}
	}
	worn := 0
	for _, a := range do("items", map[string]any{"do": "look"}).Out.Items {
		if a.Worn {
			worn++
		}
	}
	if worn != 3 {
		t.Errorf("%d things are worn", worn)
	}
	var faces map[string]engine.Face
	ann.must("POST", "/api/faces", map[string]any{"names": []string{"extra:Garruk's Mighty Axe", "extra:No Such", "token:r_1_1_goblin"}}, &faces)
	if len(faces) != 2 || faces["extra:Garruk's Mighty Axe"].Name != "Garruk's Mighty Axe" {
		t.Errorf("faces %+v", faces)
	}
	if u := do("items", map[string]any{"do": "use", "id": id["White Staff"]}); u.Save.Life != 12 || u.Save.Shards != 7 || u.Out.Used == nil {
		t.Errorf("healed to %d with %d shards", u.Save.Life, u.Save.Shards)
	}
	town := do("town", map[string]any{"do": "look"})
	if len(town.Out.Goods) != 8 {
		t.Fatalf("the town has %+v", town.Out.Goods)
	}
	for _, g := range town.Out.Goods {
		if g.Owned {
			continue
		}
		if b := do("town", map[string]any{"do": "item", "card": g.Name}); b.Save.Gold != 90000-g.Price || len(b.Save.Items) != 5 {
			t.Errorf("bought %s: %d gold, %+v", g.Name, b.Save.Gold, b.Save.Items)
		}
		break
	}
	var a struct {
		Save   adventure.Save
		Pace   float64
		Knacks []adventure.Knack
	}
	ann.must("GET", "/api/adventure", nil, &a)
	if a.Pace != 1.2 || len(a.Knacks) != 1 {
		t.Errorf("pace %v, %+v", a.Pace, a.Knacks)
	}
	var d struct{ Out struct{ Game string } }
	ann.must("POST", "/api/adventure/duel", map[string]any{"roam": a.Save.Roam[0].ID, "x": a.Save.X, "y": a.Save.Y}, &d)
	rm, err := h.s.room(d.Out.Game)
	if err != nil {
		t.Fatal(err)
	}
	me := rm.g.S.Players[0]
	if me.Life != 16 || me.Shards != 7 || len(me.Command) != 1 || rm.g.S.Cards[me.Command[0]].Def != "extra:Garruk's Mighty Axe" {
		t.Errorf("the duel begins with %+v", me)
	}
	if c := ann.do("POST", "/api/adventure/items", map[string]any{"do": "wear", "id": cmp.Or(id["Sol Ring"], "?")}, nil); c != 422 {
		t.Errorf("changed in a duel: %d", c)
	}
}
