package server

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// reach finds every spot, in steps of two units, that one can walk to from another.
func reach(f *forge.Floor, x, y float64) func(r forge.Rect) bool {
	w, h := f.W*8, f.H*8
	shut := make([]bool, w*h)
	for i := range shut {
		cx, cy := float64(i%w*2), float64(i/w*2)
		shut[i] = cx < 5 || cx > float64(f.W*16-5) || cy < 6.4
	}
	for _, r := range f.Walls {
		for cy := max(0, int(r.Y/2)); cy < h && float64(cy*2)-6.4 < r.Y+r.H; cy++ {
			if float64(cy*2) <= r.Y {
				continue
			}
			for cx := max(0, int((r.X-5)/2)); cx < w && float64(cx*2)-5 < r.X+r.W; cx++ {
				if float64(cx*2)+5 > r.X {
					shut[cy*w+cx] = true
				}
			}
		}
	}
	seen := make([]bool, w*h)
	var todo []int
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			if cx, cy := int(x/2)+dx, int(y/2)+dy; cx >= 0 && cy >= 0 && cx < w && cy < h && !shut[cy*w+cx] {
				todo = append(todo, cy*w+cx)
			}
		}
	}
	for len(todo) > 0 {
		i := todo[len(todo)-1]
		if todo = todo[:len(todo)-1]; seen[i] || shut[i] {
			continue
		}
		seen[i] = true
		if i%w > 0 {
			todo = append(todo, i-1)
		}
		if i%w < w-1 {
			todo = append(todo, i+1)
		}
		if i >= w {
			todo = append(todo, i-w)
		}
		if i < w*(h-1) {
			todo = append(todo, i+w)
		}
	}
	return func(r forge.Rect) bool {
		for cy := max(0, int(r.Y/2)); cy < h && float64(cy*2)-6.4 < r.Y+r.H; cy++ {
			for cx := max(0, int((r.X-5)/2)); cx < w && float64(cx*2)-5 < r.X+r.W; cx++ {
				if seen[cy*w+cx] && r.Hits(forge.Rect{X: float64(cx*2) - 5, Y: float64(cy*2) - 6.4, W: 10, H: 6.4}) {
					return true
				}
			}
		}
		return false
	}
}

// explore goes through a whole dungeon: it touches all that can be reached on every
// floor, gives every answer in turn, and wins every duel, until there is nothing left.
func explore(t *testing.T, h *host, s *adventure.Save, w *adventure.World, limit int) (fights int, missed []string) {
	k, cards := h.s.kit, cardInfo{h.s}
	answers := map[string]int{}
	handle := func(turn *adventure.Turn) {
		for range 60 {
			if s.Inside == nil {
				return
			}
			if id := s.Inside.Fight; id != 0 {
				name, e, _, _, err := s.Opponent(h.s.world, w, k, id)
				if err != nil {
					t.Fatalf("%s: %v", s.Inside.Map, err)
				}
				if len(e.Deck) < 30 {
					t.Errorf("%s: %s has %d cards", s.Inside.Map, name, len(e.Deck))
				}
				s.Duel = &adventure.Duel{Game: "x", Enemy: name, Roam: -1, Foe: &adventure.Foe{Thing: id, Name: e.Name}}
				s.Finish(h.s.world, w, k, cards, true, 20, 0)
				fights++
				continue
			}
			c, err := s.Scene(h.s.world, w, k, false)
			if err != nil {
				t.Fatal(err)
			}
			if c.Talk == nil {
				return
			}
			key := s.Inside.Map + c.Talk.Text
			o := c.Talk.Options[answers[key]%len(c.Talk.Options)]
			answers[key]++
			if o.Off {
				continue
			}
			if _, err := s.Answer(k, cards, o.N); err != nil {
				t.Fatalf("%s: %v", s.Inside.Map, err)
			}
		}
		if s.Inside != nil {
			s.Inside.Talk = nil
		}
	}
	doors := map[string]bool{}
	touched := map[string]int{}
	for range limit {
		if s.Inside == nil {
			break
		}
		f, err := k.Floor(s.Inside.Map)
		if err != nil {
			t.Fatal(err)
		}
		can := reach(f, s.Inside.X, s.Inside.Y)
		c, _ := s.Scene(h.s.world, w, k, false)
		moved := false
		missed = nil
		for pass := range 2 { // doors only once nothing else is left
			for _, a := range c.Things {
				door := a.Kind == "entry" || a.Kind == "portal"
				key := s.Inside.Map + "|" + string(rune(a.ID))
				if door != (pass == 1) || a.Kind == "exit" || touched[key] > 6 || door && (doors[key] || a.Out || a.Still) {
					continue
				}
				if !can(forge.Rect{X: a.X, Y: a.Y, W: a.W, H: a.H}) {
					missed = append(missed, a.Kind+" "+a.Name)
					continue
				}
				if door {
					doors[key] = true
				}
				touched[key]++
				x, y, on := s.Inside.X, s.Inside.Y, s.Inside.Map
				s.Inside.X, s.Inside.Y = a.X+a.W/2, a.Y+a.H/2
				turn, err := s.Touch(k, cards, a.ID)
				if err != nil {
					t.Fatalf("%s, %s %d: %v", s.Inside.Map, a.Kind, a.ID, err)
				}
				if s.Inside != nil && s.Inside.Map == on && !turn.Floor {
					s.Inside.X, s.Inside.Y = x, y
				}
				handle(turn)
				moved = true
				break
			}
			if moved {
				break
			}
		}
		if !moved {
			break
		}
	}
	return
}

func enter(t *testing.T, h *host, s *adventure.Save, w *adventure.World, p *adventure.Place) bool {
	s.X, s.Y = (float64(p.X)+.5)*adventure.Tile, (float64(p.Y)+.5)*adventure.Tile
	if err := s.Enter(w, h.s.kit); err != nil {
		t.Errorf("%s: %v", p.Type+p.Name, err)
		return false
	}
	return true
}

func walker(h *host) *adventure.Save {
	// The places of the story are on the map late in it.
	s := &adventure.Save{Life: 20, Max: 20, Cards: map[string]int{}, Seed: 5, Moved: time.Now(), Flags: map[string]int{"exploreShand1": 9, "mainQuest": 2, "ArzakonRevealed": 1}}
	s.Deck = h.s.world.Starters["Green"]
	return s
}

// Every dungeon can be walked through: its floors are open, and its dialogs and duels come to an end.
func TestDungeons(t *testing.T) {
	h := newHost(t)
	k := h.s.kit
	fights, floors, shut := 0, map[string]bool{}, 0
	for i, l := range h.s.world.Sites {
		if len(l) == 0 {
			t.Errorf("biome %d has no dungeons", i)
		}
		for _, x := range l {
			s := walker(h)
			w := &adventure.World{Places: []adventure.Place{{ID: 3, Kind: "dungeon", Type: x.Type, Name: x.Name, Biome: i, X: 9, Y: 9}}}
			if !enter(t, h, s, w, &w.Places[0]) {
				continue
			}
			f, _ := k.Floor(s.Inside.Map)
			can := reach(f, s.Inside.X, s.Inside.Y)
			if !slices.ContainsFunc(f.Things, func(a *forge.Thing) bool {
				return (a.Kind != "entry" || a.To != "") && can(a.Rect)
			}) {
				t.Errorf("%s: nothing can be reached from the way in", x.Type)
			}
			n, missed := explore(t, h, s, w, 1500)
			fights += n
			if len(missed) > 0 {
				shut++
				t.Logf("%s: out of reach at the end: %q", x.Type, missed)
			}
			for key := range s.Done {
				floors[key[2:]] = true
			}
		}
	}
	t.Logf("%d floors with %d duels; in %d dungeons something stays out of reach", len(floors), fights, shut)
	if fights < 1000 {
		t.Error("too few enemies were met")
	}
}

// The rulers of the lands wait in their castles, and count as beaten for good.
func TestCastles(t *testing.T) {
	h := newHost(t)
	w := adventure.Generate(h.s.world, 5)
	n := 0
	for i := range w.Places {
		p := &w.Places[i]
		if p.Kind != "castle" {
			continue
		}
		n++
		s := walker(h)
		if !enter(t, h, s, w, p) {
			continue
		}
		_, missed := explore(t, h, s, w, 1500)
		if !slices.Contains(s.Beaten, p.Boss) {
			t.Errorf("%s: %s was not met; out of reach: %q", p.Name, p.Boss, missed)
		}
		if s.Max < 25 {
			t.Errorf("%s: life is %d", p.Name, s.Max)
		}
	}
	if n < 5 {
		t.Errorf("%d castles", n)
	}
}

// Every town has its shops and the rest, each of which can be reached and has something to offer.
func TestTowns(t *testing.T) {
	h := newHost(t)
	k, cards := h.s.kit, cardInfo{h.s}
	shops := map[string]bool{}
	kinds := map[string]int{}
	for biome := range h.s.world.Biomes {
		for id := range 5 {
			kind := "town"
			if id == 4 {
				kind = "capital"
			}
			w := &adventure.World{Places: []adventure.Place{{ID: id, Kind: kind, Name: "Ox", Biome: biome, X: 9, Y: 9}}}
			s := walker(h)
			s.Seed = uint64(biome*10 + id)
			if !enter(t, h, s, w, &w.Places[0]) {
				continue
			}
			f, _ := k.Floor(s.Inside.Map)
			can := reach(f, s.Inside.X, s.Inside.Y)
			c, err := s.Scene(h.s.world, w, k, false)
			if err != nil {
				t.Fatal(err)
			}
			open := 0
			for _, a := range c.Things {
				switch a.Kind {
				case "shop", "inn", "spellsmith", "shardtrader", "arena":
				default:
					continue
				}
				kinds[a.Kind]++
				if !can(forge.Rect{X: a.X, Y: a.Y, W: a.W, H: a.H}) {
					t.Errorf("%s: %s %q cannot be reached", f.Map, a.Kind, a.Name)
				}
				s.Inside.X, s.Inside.Y = a.X+a.W/2, a.Y+a.H
				turn, err := s.Touch(k, cards, a.ID)
				if err != nil || turn.Open != a.ID {
					t.Fatalf("%s: %+v %v", a.Name, turn, err)
				}
				f, x, err := s.At(w, k, a.ID)
				if err != nil {
					t.Fatal(err)
				}
				l := s.Stall(h.s.world, w, k, cards, f, x, adventure.Wish{Rarity: "R", Colors: "G"})
				switch a.Kind {
				case "shop":
					open++
					if len(l.Wares) == 0 {
						t.Errorf("%s has nothing", l.Name)
					}
					if shops[l.Name] = true; !slices.EqualFunc(l.Wares, s.Stock(k, cards, x, s.Trades(k, f)[x.ID]), func(a, b adventure.Ware) bool { return a == b }) {
						t.Errorf("%s does not keep its stock", l.Name)
					}
				case "spellsmith":
					if l.Fits < 1000 || len(l.Sets) < 50 {
						t.Errorf("a smith with %d cards and %d sets", l.Fits, len(l.Sets))
					}
				case "arena":
					if l.Closed {
						t.Logf("%s: the arena is closed: %v", f.Map, f.Wrong)
					} else if len(l.Prizes) != l.Rounds {
						t.Errorf("%s: %+v", f.Map, l)
					}
				}
			}
			if open < 5 {
				t.Errorf("%s has %d shops", f.Map, open)
			}
		}
	}
	t.Logf("%v, %d kinds of shops", kinds, len(shops))
	none := 0
	for n, x := range k.Shops {
		s := walker(h)
		s.Inside = &adventure.Inside{}
		if len(s.Stock(k, cards, &forge.Thing{}, adventure.Trade{Shop: x})) == 0 {
			none++
			t.Logf("%s sells nothing here", n)
		}
	}
	if none > 12 {
		t.Errorf("%d shops sell nothing", none)
	}
}

// What was done in dungeons comes along from real saves.
func TestBringDungeons(t *testing.T) {
	files, _ := filepath.Glob(os.Getenv("SAVES") + "/*.sav")
	if os.Getenv("SAVES") == "" {
		t.Skip("set SAVES to a folder of Forge's saved games")
	}
	h := newHost(t)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		x, err := forge.ReadSave(b)
		if err != nil {
			t.Fatal(err)
		}
		s := &adventure.Save{}
		done := x.World.Done(h.s.plane, h.s.kit.Sites)
		s.CatchUp(h.s.world, h.s.kit, done)
		gone, known := 0, 0
		for place, l := range done {
			for m, d := range l {
				f, err := h.s.kit.Floor(m)
				if err != nil {
					t.Logf("%d: %v", place, err)
					continue
				}
				for _, id := range d.Gone {
					gone++
					if slices.ContainsFunc(f.Things, func(t *forge.Thing) bool { return t.ID == id }) {
						known++
					}
				}
			}
		}
		t.Logf("%s: %d places, %d things done, %d of them known, beaten %v", filepath.Base(f), len(done), gone, known, s.Beaten)
	}
}
