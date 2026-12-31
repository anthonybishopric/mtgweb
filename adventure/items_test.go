package adventure

import (
	"slices"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// flat is a world of plains with the sea in its eastern half.
func flat() (*Data, *World, *Kit) {
	d := &Data{Biomes: []Biome{{}, {Enemies: []string{"Rat"}}}, Enemies: map[string]Enemy{"Rat": {Name: "Rat", Life: 5, Rate: 1, Colors: "B", Deck: []string{"Swamp"}}}}
	w := &World{Size: 100, Tiles: make([]byte, 100*100), StartX: 100, StartY: 100}
	for i := range w.Tiles {
		if i%100 < 50 {
			w.Tiles[i] = 2
		}
	}
	w.Places = []Place{{Kind: "capital", Name: "Aa", Biome: 1, X: 20, Y: 20}, {Kind: "town", Name: "Bb", Biome: 1, X: 5, Y: 5}}
	item := func(n, slot, use string, e *forge.Effect) *forge.ItemData {
		return &forge.ItemData{Name: n, EquipmentSlot: slot, Cost: 1000, CommandOnUse: use, UsableOnWorldMap: use != "", ShardsNeeded: map[bool]int{true: 5}[use != ""], Effect: e}
	}
	k := &Kit{Items: map[string]*forge.ItemData{}, Card: func(n string) string {
		if n == "Missing" {
			return ""
		}
		return n
	}}
	for _, x := range []*forge.ItemData{
		item("Boots", "Boots", "", &forge.Effect{MoveSpeed: 2, LifeModifier: 2}),
		item("Ring", "Right", "", &forge.Effect{StartBattleWithCard: []string{"Sol Ring"}, Opponent: &forge.Effect{LifeModifier: -2}}),
		item("Book", "Left", "", &forge.Effect{ChangeStartCards: 1, StartBattleWithCardInCommandZone: []string{"Missing"}}),
		item("Coin", "Left", "", &forge.Effect{GoldModifier: .5, CardRewardBonus: 1, ColorView: true}),
		item("White Staff", "Ability1", "heal percent 0.5", nil), item("Blue Staff", "Ability1", "fly 10", nil), item("Green Staff", "Ability1", "sprint 10", nil),
		item("Red Staff", "Ability1", "remove enemy nearest", nil), item("White rune", "Ability2", `teleport to poi "Plains Capital"`, nil), item("Key", "", "", nil),
	} {
		k.Items[x.Name] = x
	}
	sells := func(l ...string) (out []forge.Reward) {
		for _, n := range l {
			out = append(out, forge.Reward{Type: "item", ItemName: n})
		}
		return
	}
	k.Shops = map[string][]forge.Reward{"WhiteEquipment": sells("Boots", "Book"), "WhiteItems": sells("White rune")}
	k.Spoils = map[string][]forge.Reward{"Rat": {{Type: "shards", Probability: 1, Count: 3}, {Type: "life", Probability: 1, Count: 1}, {Type: "item", Probability: 1, Count: 1, ItemName: "Key"}}}
	return d, w, k
}

type noCards struct{}

func (noCards) Find(forge.Reward) []string { return []string{"Bear"} }

func (noCards) Rarity(string) string { return "C" }
func (noCards) Pool(string) []string { return []string{"Bear"} }
func hero(names ...string) *Save {
	s := &Save{X: 100, Y: 100, Life: 10, Max: 20, Gold: 1000, Shards: 20, Cards: map[string]int{}, Deck: []string{"Plains"}, Moved: time.Now()}
	for _, n := range names {
		s.Gain(n)
	}
	return s
}

func put(t *testing.T, s *Save, k *Kit, name string) string {
	t.Helper()
	i := slices.IndexFunc(s.Items, func(x Item) bool { return x.Name == name })
	if err := s.Wear(k, s.Items[i].ID); err != nil {
		t.Fatal(name, err)
	}
	return s.Items[i].ID
}

func TestWear(t *testing.T) {
	_, _, k := flat()
	s := hero("Boots", "Ring", "Book", "Coin", "Key")
	put(t, s, k, "Boots")
	put(t, s, k, "Ring")
	put(t, s, k, "Book")
	me, foe := s.Sides(k)
	if me.Life != 2 || me.More != 1 || me.Shards != 20 || !slices.Equal(me.Field, []string{"Sol Ring"}) || me.Command != nil || foe.Life != -2 {
		t.Errorf("%+v %+v", me, foe)
	}
	if s.Pace(k) != 2 || s.Sight(k) {
		t.Error("pace or sight")
	}
	put(t, s, k, "Coin") // takes the place of the book
	if me, _ = s.Sides(k); me.More != 0 || !s.Sight(k) || s.discount(k) != .5 {
		t.Error("the coin does not replace the book")
	}
	if s.Wear(k, s.Items[4].ID) == nil {
		t.Error("a key can be worn")
	}
	// Another deck begins with the same things on, and then goes its own way.
	if err := s.PickDeck(1); err != nil {
		t.Fatal(err)
	}
	put(t, s, k, "Boots")
	if s.Pace(k) != 1 {
		t.Error("the boots are still on")
	}
	s.PickDeck(0)
	if s.Pace(k) != 2 {
		t.Error("the first deck lost its boots")
	}
	if a := s.Inventory(k); len(a) != 5 || a[0].Name != "Coin" || !a[0].Worn || a[4].Name != "Key" {
		t.Errorf("%+v", a)
	}
	if !k.About("Book").Lacks || k.About("Ring").Lacks {
		t.Error("what works")
	}
}

func TestTidy(t *testing.T) {
	s := &Save{Items: []Item{{ID: itemID(0)}, {ID: "i1"}, {ID: itemID(0)}, {ID: "i1"}, {}}}
	s.Tidy()
	seen := map[string]bool{}
	for _, x := range s.Items {
		if x.ID == "" || x.ID == itemID(0) || seen[x.ID] {
			t.Fatalf("%+v", s.Items)
		}
		seen[x.ID] = true
	}
	if s.Items[1].ID != "i1" {
		t.Error("an id that was good has changed")
	}
}

func TestUse(t *testing.T) {
	d, w, k := flat()
	now := time.Now()
	use := func(s *Save, name string) *Used {
		t.Helper()
		u, err := s.Use(d, w, k, put(t, s, k, name), now)
		if err != nil {
			t.Fatal(name, err)
		}
		return u
	}
	s := hero("White Staff")
	if use(s, "White Staff"); s.Life != 20 || s.Shards != 15 {
		t.Error("heal", s.Life, s.Shards)
	}
	if _, err := s.Use(d, w, k, s.Items[0].ID, now); err == nil || s.Shards != 15 {
		t.Error("healed in full health")
	}
	s = hero("White rune")
	if use(s, "White rune"); s.X != 20.5*Tile || s.Y != 21.5*Tile {
		t.Error("teleport", s.X, s.Y)
	}
	s = hero("Red Staff")
	s.Roam = []Roamer{{ID: 1, X: 300, Y: 100}, {ID: 2, X: 120, Y: 100}}
	if use(s, "Red Staff"); len(s.Roam) != 1 || s.Roam[0].ID != 1 {
		t.Error("remove", s.Roam)
	}
	s = hero("Green Staff")
	use(s, "Green Staff")
	s.Moved = now
	if s.Move(d, w, k, 700, 100, now.Add(time.Second)); s.X < 100+Speed*2 || s.X > 100+Speed*2*1.3*1.4 {
		t.Error("sprint", s.X)
	}
	s = hero("Blue Staff")
	use(s, "Blue Staff")
	s.X, s.Moved = 780, now
	if s.Move(d, w, k, 850, 100, now.Add(time.Second)); s.X != 850 {
		t.Error("cannot fly over the sea", s.X)
	}
	if s.Move(d, w, k, 860, 100, now.Add(20*time.Second)); !w.Walkable(s.X, s.Y) || len(s.Magic) != 0 {
		t.Error("left in the sea", s.X)
	}
	s = hero("Red Staff")
	s.Shards = 4
	if _, err := s.Use(d, w, k, put(t, s, k, "Red Staff"), now); err == nil {
		t.Error("used without the shards")
	}
}

func TestSpoils(t *testing.T) {
	d, w, k := flat()
	s := hero("Coin", "Boots")
	put(t, s, k, "Coin")
	put(t, s, k, "Boots")
	s.Duel = &Duel{Enemy: "Rat", Roam: 3}
	s.Finish(d, w, k, noCards{}, true, 12, 7)
	if r := s.Reward; s.Shards != 11 || r.Shards != 4 || s.Max != 21 || s.Life != 13 || !slices.Equal(r.Items, []string{"Key"}) || len(r.Cards) != 4 || r.Broke != "" {
		t.Errorf("%+v %+v", s, r)
	}
	s.Duel = &Duel{Enemy: "Rat", Roam: 3}
	s.Finish(d, w, k, noCards{}, false, 0, 2)
	if s.Reward.Broke != "Boots" || s.Pace(k) != 1 || s.Shards != 2 {
		t.Errorf("%+v", s.Reward)
	}
	s.Gold = 399
	id := s.Items[1].ID
	if s.Repair(k, id) == nil {
		t.Error("repaired for too little")
	}
	s.Gold = 400
	if err := s.Repair(k, id); err != nil || s.Gold != 0 || s.Pace(k) != 2 {
		t.Error(err, s.Gold)
	}
}

func TestGoods(t *testing.T) {
	_, w, k := flat()
	s := hero()
	l := s.Goods(k, &w.Places[0])
	if len(l) != 2 { // the book does not work here
		t.Fatal(l)
	}
	if err := s.BuyItem(k, &w.Places[0], "Boots"); err != nil || s.Gold != 0 || !s.has("Boots") {
		t.Error(err, s.Gold)
	}
	s.Gold = 5000
	if s.BuyItem(k, &w.Places[0], "Boots") == nil || s.BuyItem(k, &w.Places[0], "Book") == nil {
		t.Error("bought what is not for sale")
	}
}
