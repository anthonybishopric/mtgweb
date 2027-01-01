package server

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
	"github.com/anthonybishopric/mtgweb/store"
)

func (b *browser) upload(path string, file []byte, v any) int {
	b.t.Helper()
	res, err := b.http.Post(*b.url+path, "application/octet-stream", bytes.NewReader(file))
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	d, _ := io.ReadAll(res.Body)
	if v != nil {
		if err := json.Unmarshal(d, v); err != nil {
			b.t.Fatalf("%s: %v", d, err)
		}
	}
	return res.StatusCode
}

// Somebody brings a game over from Forge, looks at it first, and plays on with it.
func TestBring(t *testing.T) {
	h := newHost(t)
	ann := h.browser("Ann")
	file := forgetest.Save("quick save", map[string]any{
		"name": "Robin", "adventure_mode": "Constructed", "heroRace": 3, "isFemale": true, "gold": 1234, "shards": 56, "life": 9, "maxLife": 12,
		"cards":     []string{"4 Shock|FDN|[12]", "1 A-The One Ring|LTR|[A-246]", "1 Fire // Ice|MH2|[290]", "2 No Such Card|XXX|[1]"},
		"deckCount": 3, "selectedDeckIndex": 1, "deckName": "Burn", "deckCards": []string{"4 Shock|FDN|[12]", "2 No Such Card|XXX|[1]", "40 Mountain|FDN|[280]"},
		"deck_name_0": "First", "deck_0": []string{"50 Forest|FDN|[281]"}, "deck_name_2": "Empty Deck", "deck_2": []string{""},
		"equippedSlots": []string{"Boots"}, "equippedItems": []int64{-1234567890123456789},
		"inventory": []forgetest.Item{{ID: -1234567890123456789, Name: "Leather Boots", Slot: "Boots"}},
	})
	if c := ann.upload("/api/adventure/bring", []byte("something else"), nil); c != 422 {
		t.Errorf("another file gives %d", c)
	}
	if c := ann.do("POST", "/api/adventure/bring", map[string]any{}, nil); c != 422 {
		t.Errorf("no file gives %d", c)
	}
	var r adventure.Brought
	if c := ann.upload("/api/adventure/bring", file, &r); c != 200 {
		t.Fatalf("status %d", c)
	}
	if r.Name != "Robin" || r.Hero != "elf_f" || r.Cards != 6 || r.Lacks["No Such Card"] != 2 || len(r.Decks) != 2 || r.Decks[1].Cards != 44 || r.Decks[1].Lacks != 2 || r.Items != 1 {
		t.Errorf("it would bring %+v", r)
	}
	if c := ann.do("GET", "/api/adventure", nil, nil); c != 422 {
		t.Errorf("there is an adventure before it was wanted: %d", c)
	}
	ann.upload("/api/adventure/bring?keep=1", file, &r)
	var a struct{ Save adventure.Save }
	ann.must("GET", "/api/adventure", nil, &a)
	s := &a.Save
	if s.Name != "Robin" || s.Gold != 1234 || s.Shards != 56 || s.Life != 9 || s.Max != 12 || s.Cards["Shock"] != 4 || s.Cards["The One Ring"] != 1 || len(s.Deck) != 44 || s.Pick != 1 || len(s.Decks) != 2 {
		t.Errorf("brought %+v", s)
	}
	if len(s.Items) != 1 || s.Decks[1].Worn["Boots"] != s.Items[0].ID {
		t.Errorf("items %+v, worn %v", s.Items, s.Decks[1].Worn)
	}
	var me struct{ ID string }
	ann.must("GET", "/api/me", nil, &me)
	if b, err := h.st.Brought(me.ID); err != nil || len(b) < 100 {
		t.Errorf("it was not kept: %d bytes, %v", len(b), err)
	}
	// The other deck, and a new one.
	turn := func(in map[string]any) *adventure.Save {
		a.Save = adventure.Save{}
		ann.must("POST", "/api/adventure/deck", in, &a)
		return &a.Save
	}
	if s := turn(map[string]any{"pick": 0}); s.Pick != 0 || len(s.Deck) != 50 {
		t.Errorf("the first deck is %v", s.Deck)
	}
	turn(map[string]any{"pick": 2})
	turn(map[string]any{"deck": slices.Repeat([]string{"Island"}, 41), "name": "New"})
	if s := turn(map[string]any{"pick": 1}); len(s.Deck) != 44 || len(s.Decks) != 3 || s.Decks[2].Name != "New" || len(s.Decks[2].Deck) != 41 {
		t.Errorf("decks are %+v", s.Decks)
	}
	// One that is only begun is kept, and not played. Throwing it away turns to another.
	if s := turn(map[string]any{"new": true}); s.Pick != 3 || len(s.Deck) != 0 {
		t.Errorf("the empty deck is %v", s.Deck)
	}
	if s := turn(map[string]any{"deck": []string{"Shock"}}); len(s.Deck) != 1 || len(s.Roam) == 0 {
		t.Errorf("one card is %v", s.Deck)
	} else if c := ann.do("POST", "/api/adventure/duel", map[string]any{"roam": s.Roam[0].ID, "x": s.X, "y": s.Y}, nil); c != 422 {
		t.Errorf("a duel with one card: %d", c)
	}
	if s := turn(map[string]any{"drop": 3}); s.Pick != 2 || len(s.Decks) != 3 || len(s.Deck) != 41 {
		t.Errorf("after throwing it away: %+v", s.Decks)
	}
	if s := turn(map[string]any{"pick": 1}); len(s.Deck) != 44 {
		t.Errorf("the second deck is %v", s.Deck)
	}
	if c := ann.do("POST", "/api/adventure/deck", map[string]any{"pick": 9}, nil); c != 422 {
		t.Errorf("a deck that is none: %d", c)
	}
	// Their own world, where they were, with its places; also after the server forgot it.
	own := forgetest.Save("s", map[string]any{"name": "P", "maxLife": 12, "life": 12, "gold": 100, "cards": []string{"4 Shock|FDN|[12]"}, "deckCount": 1, "deckName": "Forty", "deckCards": []string{"40 Mountain"}, "worldPosX": []float32{160}, "worldPosY": []float32{16 * 30}},
		forgetest.World(40, forgetest.Place{Name: "Plains Town", Label: "Ox", X: 160, Y: 16 * 30}, forgetest.Place{Name: "Aerie", Label: "Nest", X: 400, Y: 400}, forgetest.Place{Name: "Spawn", Label: "Start", X: 300, Y: 300}))
	ann.upload("/api/adventure/bring?keep=1", own, &r)
	if r.Places != 3 {
		t.Errorf("brought %d places", r.Places)
	}
	clear(h.s.lands)
	var o struct {
		Save   adventure.Save
		Size   int
		Map    []byte
		Places []adventure.Place
	}
	ann.must("GET", "/api/adventure", nil, &o)
	if o.Size != 40 || len(o.Map) != 1600 || len(o.Places) != 3 || o.Places[0].Kind != "town" || o.Places[0].Biome != 1 || o.Places[1].Kind != "dungeon" || !o.Save.Own || o.Save.X < 160 || o.Save.X > 176 || len(o.Save.Roam) == 0 {
		t.Errorf("a world of %d with %+v; %+v", o.Size, o.Places, o.Save)
	}
	var town struct {
		Out struct{ Scene adventure.Scene }
	}
	if c := ann.do("POST", "/api/adventure/dungeon", map[string]any{"do": "enter"}, &town); c != 200 || town.Out.Scene.Name != "Ox" || !town.Out.Scene.Town {
		t.Errorf("the town is %d %+v", c, town.Out.Scene.Name)
	}
	// Too small a deck starts no duel.
	small := forgetest.Save("s", map[string]any{"name": "P", "maxLife": 12, "life": 12, "cards": []string{"4 Shock|FDN|[12]"}, "deckCount": 1, "deckName": "Small", "deckCards": []string{"4 Shock|FDN|[12]"}})
	ann.upload("/api/adventure/bring?keep=1", small, &r)
	ann.must("GET", "/api/adventure", nil, &a)
	if c := ann.do("POST", "/api/adventure/duel", map[string]any{"roam": a.Save.Roam[0].ID, "x": a.Save.X, "y": a.Save.Y}, nil); c != 422 {
		t.Errorf("a duel with 4 cards: %d", c)
	}
	// Cards that come later are found again.
	x := adventure.Save{Cards: map[string]int{}, Lacks: map[string]int{"Later": 2, "Never": 1}}
	if !x.Settle(func(n string) string { return map[string]string{"Later": "Here"}[n] }) || x.Cards["Here"] != 2 || len(x.Lacks) != 1 {
		t.Errorf("settled %+v", x)
	}
}

// Nobody but the admin finds the adventure, in whatever way they look for it.
func TestAdventureIsForEverybody(t *testing.T) {
	h := newHost(t)
	guest, known := h.browser("Eve"), h.browser("Ann")
	var me struct{ ID string }
	known.must("GET", "/api/me", nil, &me)
	if _, _, err := h.st.SignIn(store.Identity{Issuer: "test", Subject: "ann", Email: "ann@example.com"}, me.ID, "", "Ann", ""); err != nil {
		t.Fatal(err)
	}
	h.admin, h.s.admin = "boss@example.com", "boss@example.com"
	for _, b := range []*browser{guest, known} {
		b.must("POST", "/api/adventure/new", map[string]string{"level": "Easy", "mode": "Constructed", "color": "G", "hero": "human_m"}, nil)
		var is struct{ Guest, Adventure bool }
		b.must("GET", "/api/me", nil, &is)
		if !is.Adventure || is.Guest != (b == guest) {
			t.Errorf("they are told %+v", is)
		}
		var out struct{ Save struct{ Deck []string } }
		b.must("GET", "/api/adventure", nil, &out)
		if len(out.Save.Deck) == 0 {
			t.Error("no deck to play with")
		}
		if c := b.do("GET", "/api/admin", nil, nil); c != 404 {
			t.Errorf("/admin answers %d", c)
		}
	}
}

// How much of real saves is here. They are private, so this is only for where there are some.
func TestBringReal(t *testing.T) {
	files, _ := filepath.Glob(os.Getenv("SAVES") + "/*.sav")
	if os.Getenv("SAVES") == "" {
		t.Skip("set SAVES to a folder of Forge's saved games")
	}
	h := newHost(t)
	heroes, err := h.s.plane.Heroes()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		x, err := forge.ReadSave(b)
		if err != nil {
			t.Fatal(err)
		}
		kinds, _ := h.s.plane.Kinds()
		_, w, r := adventure.Bring(h.s.world, 1, x, heroes, kinds, nil, h.s.forgeCard)
		k := map[string]int{}
		for _, p := range w.Places {
			k[p.Kind]++
		}
		j, _ := json.Marshal(w)
		t.Logf("a world of %d with %v, %d kB, starting at %.0f %.0f", w.Size, k, len(pack(j))/1000, w.StartX/adventure.Tile, w.StartY/adventure.Tile)
		t.Logf("%s: %+v", filepath.Base(f), *r)
	}
}
