package adventure

import (
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/engine"
)

// inTown is somebody at a shop of White's equipment, with an arena next door.
func inTown() (*Data, *World, *Kit, *Save, *forge.Floor) {
	d, w, k := flat()
	f := &forge.Floor{Map: "m", W: 30, H: 30, Things: []*forge.Thing{
		{ID: 1, Kind: "shop", Shops: [4][]string{{"WhiteEquipment"}}, Rect: forge.Rect{X: 100, Y: 100, W: 16, H: 16}},
		{ID: 2, Kind: "inn", Rect: forge.Rect{X: 400, Y: 400, W: 16, H: 16}},
		{ID: 3, Kind: "arena", Rect: forge.Rect{X: 100, Y: 130, W: 16, H: 16}, Arena: &forge.Arena{EnemyPool: []string{"Rat", "Nobody"}, Rounds: 3, EntryFee: 100,
			Rewards: [][]forge.Reward{{{Type: "gold", Count: 10}}, {{Type: "gold", Count: 20}}, {{Type: "gold", Count: 40}}}}},
	}}
	k.Floor = func(string) (*forge.Floor, error) { return f, nil }
	s := hero()
	s.Inside = &Inside{Map: "m", X: 108, Y: 120}
	return d, w, k, s, f
}

func TestShop(t *testing.T) {
	_, w, k, s, f := inTown()
	x := s.Trades(k, f)[1]
	if x.Shop == nil || x.Fresh != 2 {
		t.Fatalf("%+v", x)
	}
	l := s.Stock(k, noCards{}, f.Things[0], x)
	if len(l) != 1 || l[0].Name != "Boots" { // the book does not work here
		t.Fatal(l)
	}
	buy := func() error { _, err := s.Buy(k, noCards{}, f.Things[0], x, 0); return err }
	if err := buy(); err != nil || s.Gold != 0 || !s.has("Boots") {
		t.Error(err, s.Gold)
	}
	s.Gold = 5000
	if buy() == nil {
		t.Error("bought what was sold")
	}
	if err := s.Restock(f.Things[0], x); err != nil || s.Shards != 18 {
		t.Error(err, s.Shards)
	}
	if buy() == nil {
		t.Error("bought a second pair")
	}
	if _, _, err := s.At(w, k, 2); err != nil {
		t.Error("the inn of a town should be at hand:", err)
	}
	s.X = 0
	s.Inside.X = 300
	if _, _, err := s.At(w, k, 1); err == nil {
		t.Error("shopped from afar")
	}
}

func TestSmithAndTrader(t *testing.T) {
	_, _, k, s, _ := inTown()
	c := noCards{}
	if g, sh := s.Fee(k, Wish{Rarity: "R", Colors: "WU"}); g != 600 || sh != 120 {
		t.Error(g, sh)
	}
	if err := s.Pull(k, c, Wish{Rarity: "C"}, false); err != nil || s.Offer.Gold != 45 || s.Gold != 1000 {
		t.Fatal(err, s.Offer, s.Gold)
	}
	if s.Pull(k, c, Wish{}, false) == nil {
		t.Error("a second card before the first was settled")
	}
	if s.Decide(false); s.Gold != 996 || s.Cards["Bear"] != 0 || s.Offer != nil {
		t.Error(s.Gold, s.Cards)
	}
	s.Pull(k, c, Wish{}, true)
	if s.Decide(true); s.Shards != 14 || s.Cards["Bear"] != 1 {
		t.Error(s.Shards, s.Cards)
	}
	if s.TradeShards(true); s.Gold != 896 || s.Shards != 19 {
		t.Error(s.Gold, s.Shards)
	}
	if s.TradeShards(false); s.Gold != 976 || s.Shards != 14 {
		t.Error(s.Gold, s.Shards)
	}
}

func TestArena(t *testing.T) {
	d, w, k, s, f := inTown()
	s.Deck = make([]string, minDeck)
	fight := func(won bool) {
		t.Helper()
		name, e, _, _, err := s.Opponent(d, w, k, 3)
		if err != nil || name != "Rat" {
			t.Fatal(name, err)
		}
		s.Duel = &Duel{Enemy: name, Roam: -1, Foe: &Foe{Thing: 3, Name: e.Name, Arena: true}}
		s.Finish(d, w, k, noCards{}, won, 7, s.Shards)
	}
	if err := s.Join(d, k, f.Things[2]); err != nil || s.Gold != 900 || len(s.Inside.Bout.Field) != 7 {
		t.Fatal(err, s.Gold, s.Inside.Bout)
	}
	if _, err := s.Touch(k, noCards{}, 1); err == nil {
		t.Error("walked out of the arena")
	}
	for i, left := range []int{3, 1, 0} {
		fight(true)
		if b := s.Inside.Bout; (b == nil) != (left == 0) || b != nil && len(b.Field) != left {
			t.Fatalf("after round %d: %+v", i+1, b)
		}
	}
	if s.Gold != 970 || s.Life != 7 || s.Reward.Arena != "won" {
		t.Error(s.Gold, s.Life, s.Reward)
	}
	s.Join(d, k, f.Things[2])
	fight(true)
	fight(false)
	if s.Gold != 880 || s.Inside == nil || s.Inside.Bout != nil || s.Life != 7 || s.Reward.Arena != "lost" {
		t.Error(s.Gold, s.Life, s.Reward)
	}
}

func TestSell(t *testing.T) {
	_, _, _, s, _ := inTown()
	s.Gold, s.Level = 0, nil
	s.Cards = map[string]int{"Ox": 5, "Ant": 1, "Chief": 1, "Elk": 2}
	s.Deck, s.Leads = []string{"Ox"}, []engine.Lead{{Name: "Chief"}}
	s.Decks, s.Pick = []Deck{{Deck: []string{"Ox", "Ox", "Ox", "Ox"}}, {Deck: []string{"Ox", "Ox"}}}, 0 // what is in use is not up to date in the list
	if u := s.Used(); u["Ox"] != 2 || u["Chief"] != 1 || u["Ant"] != 0 {
		t.Error(u)
	}
	for _, bad := range []map[string]int{{"Elk": 2, "Ox": 4}, {"Chief": 1}, {"Elk": 3}, {"Elk": 1, "Ant": -1}, {"Nobody": 1}, {"Ant": 0}} {
		if err := s.Sell(noCards{}, bad); err == nil || s.Gold != 0 || s.Cards["Elk"] != 2 || s.Cards["Ox"] != 5 || s.Cards["Ant"] != 1 {
			t.Errorf("sold %v: %v, %d gold, %v", bad, err, s.Gold, s.Cards)
		}
	}
	if err := s.Sell(noCards{}, map[string]int{"Ox": 3, "Elk": 2}); err != nil || s.Gold != 5*4 || s.Cards["Ox"] != 2 {
		t.Error(err, s.Gold, s.Cards)
	}
	if _, ok := s.Cards["Elk"]; ok {
		t.Error("the last one is gone")
	}
}

func TestHeal(t *testing.T) {
	_, w, k, s, f := inTown()
	s.Inside = nil
	f.Things = append(f.Things, &forge.Thing{ID: 4, Kind: "entry", Spawn: true})
	w.Places = append(w.Places, Place{Kind: "cave", Name: "Cc", Biome: 1, X: 30, Y: 30})
	k.Sites = map[string]forge.Site{}
	for i := range w.Places {
		p := &w.Places[i]
		p.ID = i
		if p.Type == "" {
			p.Type = p.Name
		}
		k.Sites[p.Type] = forge.Site{Map: "m"}
		for _, c := range []struct{ life, want int }{{1, 20}, {20, 20}, {25, 25}} {
			s.Inside, s.Life, s.Gold = nil, c.life, 7
			s.X, s.Y = (float64(p.X)+.5)*Tile, (float64(p.Y)+1)*Tile
			if err := s.Enter(w, k); err != nil {
				t.Fatal(p.Kind, err)
			}
			if p.Kind == "cave" {
				c.want = c.life
			}
			if s.Life != c.want || s.Gold != 7 {
				t.Errorf("%s with %d life: %d, want %d", p.Kind, c.life, s.Life, c.want)
			}
		}
	}
	// Somebody who was there already.
	s.Inside, s.Life = &Inside{Place: 1}, 3
	if !s.Heal(w) || s.Life != 20 || s.Heal(w) {
		t.Error("not healed in a town:", s.Life)
	}
}
