package forge

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
	"github.com/anthonybishopric/mtgweb/data"
)

func TestSave(t *testing.T) {
	b := forgetest.Save("quick save", map[string]any{
		"name": "Zo\u00eb", "adventure_mode": "Constructed", "heroRace": 7, "isFemale": true, "gold": 1234, "shards": 56, "life": 9, "maxLife": 12,
		"cards":     []string{"3 Shock|FDN|[12]", "1 Forest+|LTR|[280]|#{noSellValue=true}", "", "x"},
		"deckCount": 3, "selectedDeckIndex": 1, "deckName": "Now", "deckCards": []string{"2 Shock|FDN|[12]"},
		"deck_name_0": "First", "deck_0": []string{"1 Shock|FDN|[12]"}, "deck_name_1": "Before", "deck_1": []string{"1 Shock|FDN|[12]"}, "deck_name_2": "Empty", "deck_2": []string{""},
		"commanderCards_0":    []string{"1 Krenko, Mob Boss|FDN|[204]"},
		"deckLoadout_slots_0": []string{"Boots"}, "deckLoadout_items_0": []int64{-1234567890123456789},
		"inventory": []forgetest.Item{{ID: -1234567890123456789, Name: "Leather Boots", Slot: "Boots"}},
	})
	s, err := ReadSave(b)
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "quick save" || s.Name != "Zo\u00eb" || s.Mode != "Constructed" || s.Race != 7 || !s.Female || s.Gold != 1234 || s.Shards != 56 || s.Life != 9 || s.Max != 12 {
		t.Errorf("read %+v", s)
	}
	if want := []Line{{3, "Shock", "FDN", "12", false}, {1, "Forest", "LTR", "280", true}}; !slices.Equal(s.Cards, want) {
		t.Errorf("cards are %+v", s.Cards)
	}
	if len(s.Decks) != 3 || s.Deck != 1 || s.Decks[1].Name != "Now" || s.Decks[1].Main[0].N != 2 || len(s.Decks[2].Main) != 0 || s.Decks[0].Commander[0].Name != "Krenko, Mob Boss" {
		t.Errorf("decks are %+v", s.Decks)
	}
	if len(s.Items) != 1 || s.Items[0].Name != "Leather Boots" || s.Decks[0].Worn["Boots"] != s.Items[0].ID || s.Items[0].ID != -1234567890123456789 {
		t.Errorf("items are %+v, worn %v", s.Items, s.Decks[0].Worn)
	}
	// Whatever is sent, it says no and does not break.
	for i := range b {
		ReadSave(b[:i])
	}
	raw := slices.Clone(s.Raw)
	for i := range raw {
		for _, x := range []byte{0, 0x70, 0x71, 0x73, 0x75, 0x7C, 0xFF} {
			raw[i] = x
			ReadPlayer(raw)
		}
		raw[i] = s.Raw[i]
	}
}

func TestWorld(t *testing.T) {
	b := forgetest.Save("s", map[string]any{"name": "P", "cards": []string{"1 Shock"}, "worldPosX": []float32{160}, "worldPosY": []float32{16 * 30}},
		forgetest.World(40, forgetest.Place{Name: "Plains Town", Label: "Ox", X: 160, Y: 16 * 30}))
	s, err := ReadSave(b)
	if err != nil || s.World == nil {
		t.Fatalf("no world: %v", err)
	}
	w := s.World
	at := func(x, y int) byte { return w.Tiles[y*w.W+x] }
	if w.W != 40 || w.Seed != 77 || at(0, 0) != Solid || at(5, 5) != 2|Solid|Built || at(10, 10) != 2 || at(10, 20) != 6|Road || at(10, 30) != 6 {
		t.Errorf("tiles are %d %d %d %d %d", at(0, 0), at(5, 5), at(10, 10), at(10, 20), at(10, 30))
	}
	if len(w.Places) != 1 || w.Places[0].Label != "Ox" || w.Places[0].Y != 160 || w.X != 160 || w.Y != 160 {
		t.Errorf("places are %+v, and the player at %.0f, %.0f", w.Places, w.X, w.Y)
	}
}

// All of Forge's data can be read, and the world has what it needs.
func TestPlane(t *testing.T) {
	files := data.Adventure()
	n := 0
	fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if path.Ext(name) == ".json" && !strings.Contains(name, "Archive for Testing") &&
			name != "common/world/biomes/outlands.json" { // lacks a comma, and nothing uses it
			var v any
			plane, rest, _ := strings.Cut(name, "/")
			if err := Open(files, plane).JSON(rest, &v); err != nil {
				t.Error(err)
			}
			n++
		}
		return nil
	})
	p := Open(files, "Shandalar")
	h, err := p.Heroes()
	if err != nil || len(h) < 16 || h[7].Sheet(false) == "" || n < 100 {
		t.Errorf("%d files; heroes are %v: %v", n, h, err)
	}
}

// Real saves are private, so they are only read where there are some.
func TestRealSaves(t *testing.T) {
	files, _ := filepath.Glob(os.Getenv("SAVES") + "/*.sav")
	if len(files) == 0 || os.Getenv("SAVES") == "" {
		t.Skip("set SAVES to a folder of Forge's saved games")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s, err := ReadSave(b)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		have := map[string]int{}
		n := 0
		for _, l := range s.Cards {
			have[l.Name] += l.N
			n += l.N
		}
		t.Logf("%s: %q, %s (%s, race %d), %d gold, %d shards, %d of %d life, %d cards, %d quests, deck %d", filepath.Base(f), s.Title, s.Name, s.Mode, s.Race, s.Gold, s.Shards, s.Life, s.Max, n, len(s.Tasks), s.Deck)
		if n < 40 || s.Name == "" || s.Max == 0 {
			t.Errorf("%s says too little: %+v", f, s.Cards)
		}
		for _, d := range s.Decks {
			k := 0
			for _, l := range d.Main {
				k += l.N
			}
			if k > 0 {
				lack := 0
				for _, l := range d.Main {
					lack += max(0, l.N-have[l.Name])
				}
				t.Logf("   %s: %d cards, %d not in the collection, %d commanders, wears %v", d.Name, k, lack, len(d.Commander), d.Worn)
			}
		}
		for _, x := range s.Items {
			t.Logf("   %+v", x)
		}
		again, err := ReadPlayer(s.Raw)
		if err != nil || len(again.Cards) != len(s.Cards) {
			t.Errorf("%s cannot be read again: %v", f, err)
		}
	}
}
