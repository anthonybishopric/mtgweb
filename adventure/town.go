package adventure

import (
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// townLands are the names of the biomes in those of Forge's towns.
var townLands = []string{"Waste", "Plains", "Island", "Swamp", "Mountain", "Forest"}

// town is which of Forge's towns stands at a place whose world does not say.
func (k *Kit) town(p *Place) string {
	l := []string{townLands[p.Biome] + " Town Generic", townLands[p.Biome] + " Town Identity", townLands[p.Biome] + " Town Tribal"}
	if p.Kind == "capital" {
		l = []string{townLands[p.Biome] + " Capital"}
	} else if p.Biome > 0 {
		l = append(l, townLands[p.Biome]+" Town")
	}
	if n := l[p.ID%len(l)]; k.Sites[n].Map != "" {
		return n
	}
	return townLands[p.Biome] + " Town Generic"
}

func (p *Place) town() bool { return p != nil && (p.Kind == "town" || p.Kind == "capital") }

// Town returns the town the player is in.
func (s *Save) Town(w *World) (*Place, error) {
	if s.Inside != nil {
		if p := w.place(s.Inside.Place); p.town() {
			return p, nil
		}
	}
	return nil, errors.New("you are not in a town")
}

// services are the kinds of things that have a page of their own, with what they are called.
var services = map[string]string{"shop": "Shop", "Rotating": "Market stall", "inn": "Inn", "spellsmith": "Spell smith", "shardtrader": "Shard trader", "arena": "Arena"}

// At finds a shop, an inn or the like that the player stands at. The inn of a town is
// always at hand.
func (s *Save) At(w *World, k *Kit, id int) (*forge.Floor, *forge.Thing, error) {
	if s.Inside == nil || s.Duel != nil {
		return nil, nil, errors.New("you are not there")
	}
	f, err := k.Floor(s.Inside.Map)
	if err != nil {
		return nil, nil, err
	}
	t := s.thing(f, id)
	if t == nil || services[t.Kind] == "" {
		return nil, nil, errors.New("there is nothing here")
	}
	if !s.near(t) && !(t.Kind == "inn" && w.place(s.Inside.Place).town()) {
		return nil, nil, errors.New("that is too far away")
	}
	return f, t, nil
}

func (s *Save) near(t *forge.Thing) bool {
	r := feet(s.Inside.X, s.Inside.Y)
	return t.Hits(forge.Rect{X: r.X - 48, Y: r.Y - 48, W: r.W + 96, H: r.H + 96})
}

// luck is the same for the same words in the same adventure.
func (s *Save) luck(words ...any) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprintln(h, s.Seed, words)
	return rand.New(rand.NewPCG(h.Sum64(), 9))
}

// age is how often shops have had new things. They do after every third win.
func (s *Save) age() int { return s.Wins / 3 }

// Trade is what a shop on a map turned out to be.
type Trade struct {
	Shop  *forge.Shop
	Fresh int // shards for a new stock, or 0
}

// Trades are all shops of a floor, by their number. As in Forge, one out of a list
// opens at each door, the better ones seldom, and no two are the same if that can be.
func (s *Save) Trades(k *Kit, f *forge.Floor) map[int]Trade {
	out, had := map[int]Trade{}, map[string]bool{}
	for _, t := range f.Things {
		if t.Kind != "shop" && t.Kind != "Rotating" {
			continue
		}
		var from []string
		fresh := 0
		r := s.luck("shop", s.Inside.Place, f.Map, t.ID)
		if t.Kind == "Rotating" {
			r = s.luck("shop", s.Inside.Place, f.Map, t.ID, s.age())
			from, fresh = t.Shops[0], 7
		} else {
			roll := r.IntN(100)
			for i, over := range []int{-1, 55, 85, 95} {
				if roll > over && len(t.Shops[i]) > 0 {
					from, fresh = t.Shops[i], 2+i
				}
			}
		}
		if t.NoRestock {
			fresh = 0
		}
		var open, other []string
		for _, n := range from {
			if x := k.Shops[n]; x != nil && k.sells(x) {
				if open = append(open, n); !had[n] {
					other = append(other, n)
				}
			}
		}
		if len(open) == 0 && len(from) == 0 {
			for _, n := range slices.Sorted(maps.Keys(k.Shops)) {
				if k.sells(k.Shops[n]) && !had[n] {
					other = append(other, n)
				}
			}
		}
		if len(other) > 0 {
			open = other
		}
		if len(open) > 0 {
			n := open[r.IntN(len(open))]
			had[n], out[t.ID] = true, Trade{k.Shops[n], fresh}
		}
	}
	return out
}

// sells tells whether a shop has anything that is here.
func (k *Kit) sells(x *forge.Shop) bool { return slices.ContainsFunc(x.Rewards, k.sold) }

func (k *Kit) sold(x forge.Reward) bool {
	if x.SourceDeck != "" || len(x.DeckNeeds) > 0 {
		return false // from lists of cards that only Forge has
	}
	switch x.Type {
	case "", "card", "randomCard", "Union", "cardPackShop", "life":
		return true
	case "item":
		return slices.ContainsFunc(append(x.ItemNames, x.ItemName), func(n string) bool { return k.Items[n] != nil && k.Works(k.Items[n]) })
	}
	return false
}

// Ware is something for sale.
type Ware struct {
	Kind  string `json:"kind"` // card, item, pack or life
	Name  string `json:"name"`
	Code  string `json:"code,omitempty"` // of a pack's set
	Price int    `json:"price"`
	Sold  bool   `json:"sold,omitempty"`
	Owned bool   `json:"owned,omitempty"`
}

const packPrice, lifePrice = 380, 500

func Price(rarity string) int {
	return map[string]int{"L": 1, "C": 12, "U": 40, "R": 140, "M": 320}[rarity]
}

func (s *Save) shelf(t *forge.Thing) string {
	return fmt.Sprintf("%d|%s|%d", s.Inside.Place, s.Inside.Map, t.ID)
}

func (s *Save) slot(t *forge.Thing, i int) string {
	return fmt.Sprintf("%s|%d|%d|%d", s.shelf(t), s.age(), s.Fresh[s.shelf(t)], i)
}

// Stock is what a shop sells now.
func (s *Save) Stock(k *Kit, cards Cards, t *forge.Thing, x Trade) (out []Ware) {
	r := s.luck("stock", s.slot(t, 0))
	price := func(n int) int { return max(1, int(float64(n)*s.discount(k))) }
	had := map[string]bool{}
	for _, y := range x.Shop.Rewards {
		if !k.sold(y) || y.Probability > 0 && r.Float64() >= y.Probability {
			continue
		}
		n := max(1, y.Count)
		if y.AddMaxCount > 0 {
			n += r.IntN(y.AddMaxCount)
		}
		n = min(n, 40)
		switch y.Type {
		case "item":
			names := slices.DeleteFunc(append(slices.Clone(y.ItemNames), y.ItemName), func(n string) bool { return k.Items[n] == nil || !k.Works(k.Items[n]) })
			if name := names[r.IntN(len(names))]; !had[name] {
				had[name] = true
				out = append(out, Ware{Kind: "item", Name: name, Price: price(cost(k.Items[name])), Owned: s.has(name)})
			}
		case "life":
			out = append(out, Ware{Kind: "life", Name: "One more life for good", Price: price(lifePrice * n)})
		case "cardPackShop":
			sets := cards.Packs(y.StartDate, y.EndDate)
			for range n {
				if len(sets) > 0 {
					p := sets[r.IntN(len(sets))]
					out = append(out, Ware{Kind: "pack", Name: p.Name, Code: p.Code, Price: price(packPrice)})
				}
			}
		default:
			pool := k.pool(cards, y)
			for range n {
				if len(pool) == 0 {
					break
				}
				c := pick(cards, pool, r.IntN)
				for i := 0; had[c] && i < 5; i++ { // rather something else
					c = pick(cards, pool, r.IntN)
				}
				had[c] = true
				out = append(out, Ware{Kind: "card", Name: c, Price: price(Price(cards.Rarity(c)))})
			}
		}
	}
	for i := range out {
		out[i].Sold = !x.Shop.Unlimited && s.Bought[s.slot(t, i)] > 0
	}
	return
}

// Pack is a set whose packs a shop can have.
type Pack struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Buy buys from a shop. What comes out of a pack is written down as a reward.
func (s *Save) Buy(k *Kit, cards Cards, t *forge.Thing, x Trade, i int) (*Reward, error) {
	l := s.Stock(k, cards, t, x)
	if i < 0 || i >= len(l) || l[i].Sold {
		return nil, errors.New("that is not for sale")
	}
	y := l[i]
	if y.Owned {
		return nil, errors.New("you already have one")
	}
	if s.Gold < y.Price {
		return nil, errors.New("you cannot afford that")
	}
	s.Gold -= y.Price
	if s.Bought == nil {
		s.Bought = map[string]int{}
	}
	s.Bought[s.slot(t, i)] = 1
	switch y.Kind {
	case "card":
		s.Cards[y.Name]++
	case "item":
		s.Gain(y.Name)
	case "life":
		s.Max++
		s.Life++
	case "pack":
		r := &Reward{Won: true}
		s.grant(k, cards, []forge.Reward{{Type: "cardPackShop", Count: 1, Editions: []string{y.Code}}}, r)
		return r, nil
	}
	return nil, nil
}

// Restock has a shop put out new things, for shards.
func (s *Save) Restock(t *forge.Thing, x Trade) error {
	if x.Fresh == 0 {
		return errors.New("this shop has nothing else")
	}
	if s.Shards < x.Fresh {
		return fmt.Errorf("that needs %d shards", x.Fresh)
	}
	s.Shards -= x.Fresh
	if s.Fresh == nil {
		s.Fresh = map[string]int{}
	}
	s.Fresh[s.shelf(t)]++
	return nil
}

const InnPrice = 15

// room is what a night here costs.
func (s *Save) room() int { return int(math.Round(InnPrice * s.standing())) }

func (s *Save) Rest() error {
	if s.Life >= s.Max {
		return errors.New("you are already well rested")
	}
	price := s.room()
	if s.Gold < price {
		return errors.New("you cannot afford a room")
	}
	s.Gold -= price
	s.Life = s.Max
	return nil
}

// What a shard trader takes for a handful.
const TradeShards, TradeCost = 5, 100

// TradePays is what one gives for a handful.
func (s *Save) TradePays() int {
	if s.Level == nil {
		return 80 // as on Forge's normal level
	}
	return int(math.Round(TradeCost * s.Level.Shards))
}

func (s *Save) TradeShards(buy bool) error {
	if buy {
		if s.Gold < TradeCost {
			return errors.New("you cannot afford that")
		}
		s.Gold, s.Shards = s.Gold-TradeCost, s.Shards+TradeShards
		return nil
	}
	if s.Shards < TradeShards {
		return errors.New("you do not have that many shards")
	}
	s.Gold, s.Shards = s.Gold+s.TradePays(), s.Shards-TradeShards
	return nil
}

// Wish is what a spell smith is asked for: one of the cards that it fits.
type Wish struct {
	Set    string `json:"set"`
	Rarity string `json:"rarity"` // C, U, R or M
	Colors string `json:"colors"` // exactly these, or C for none
	Cost   string `json:"cost"`   // 0-2, 3-5, 6-8 or 9+
}

// Offer is a card that a smith has made, until the player takes it or not.
type Offer struct {
	Card   string `json:"card"`
	Gold   int    `json:"gold,omitempty"`
	Shards int    `json:"shards,omitempty"`
}

// Fee is what a smith asks for a card: more, the more is asked of it. The factors are Forge's.
func (s *Save) Fee(k *Kit, w Wish) (gold, shards int) {
	n := 30 * s.discount(k)
	if w.Set != "" {
		n *= 4
	}
	if w.Colors != "" {
		n *= math.Min(float64(len(w.Colors))*2.5, 6)
	}
	if f := map[string]float64{"C": 1.5, "U": 2.5, "R": 4, "M": 5.5}[w.Rarity]; f > 0 {
		n *= f
	}
	if w.Cost != "" {
		n *= 2.5
	}
	return max(1, int(n)), max(1, int(n*.2))
}

func (s *Save) Pull(k *Kit, cards Cards, w Wish, shards bool) error {
	if s.Offer != nil {
		return errors.New("decide about the last card first")
	}
	l := cards.Fits(w)
	if len(l) == 0 {
		return errors.New("there is no such card")
	}
	o := &Offer{}
	if o.Gold, o.Shards = s.Fee(k, w); shards {
		o.Gold = 0
	} else {
		o.Shards = 0
	}
	if s.Gold < o.Gold || s.Shards < o.Shards {
		return errors.New("you cannot afford that")
	}
	o.Card = l[rand.IntN(len(l))]
	s.Offer = o
	return nil
}

// Decide takes the card that a smith has made, or leaves it for a tenth of its price.
func (s *Save) Decide(take bool) error {
	o := s.Offer
	if o == nil {
		return errors.New("there is no card to decide about")
	}
	gold, shards := o.Gold, o.Shards
	if !take {
		gold, shards = gold/10, shards/10
	}
	if s.Gold < gold || s.Shards < shards { // spent in the meantime
		return errors.New("you cannot afford that any more")
	}
	s.Gold, s.Shards, s.Offer = s.Gold-gold, s.Shards-shards, nil
	if take {
		s.Cards[o.Card]++
	}
	return nil
}

// Bout is an arena that the player is in. Nobody leaves it but by its own door.
type Bout struct {
	Thing int      `json:"thing"`
	Field []string `json:"field"` // who is left; the player meets the last one
	Won   int      `json:"won"`
}

var errBout = errors.New("you are in the arena")

// Join pays an arena's fee and draws the others.
func (s *Save) Join(d *Data, k *Kit, t *forge.Thing) error {
	if s.Inside.Bout != nil {
		return nil
	}
	a := t.Arena
	if a == nil || a.Rounds < 1 || a.Rounds > 6 {
		return errors.New("the arena is closed")
	}
	if err := s.Ready(k); err != nil {
		return err
	}
	if s.Gold < a.EntryFee {
		return errors.New("you cannot afford the fee")
	}
	var pool []string
	for _, n := range a.EnemyPool {
		if len(d.Enemies[n].Deck) > 0 {
			pool = append(pool, n)
		}
	}
	if len(pool) == 0 {
		return errors.New("nobody is there to fight")
	}
	s.Gold -= a.EntryFee
	b := &Bout{Thing: t.ID}
	for range 1<<a.Rounds - 1 {
		b.Field = append(b.Field, pool[rand.IntN(len(pool))])
	}
	s.Inside.Bout = b
	return nil
}

// Quit leaves an arena with what the rounds that were won have earned.
func (s *Save) Quit(k *Kit, cards Cards, t *forge.Thing, r *Reward) {
	b := s.Inside.Bout
	if s.Inside.Bout = nil; b == nil || t == nil || t.Arena == nil {
		return
	}
	for i := range min(b.Won, len(t.Arena.Rewards)) {
		s.grant(k, cards, t.Arena.Rewards[i], r)
	}
}

// round goes on after a duel in the arena. The others fight as well, and whoever has
// more life is the likelier winner.
func (s *Save) round(d *Data, k *Kit, cards Cards, won bool, r *Reward) {
	b := s.Inside.Bout
	if b == nil {
		return
	}
	var t *forge.Thing
	if f, err := k.Floor(s.Inside.Map); err == nil {
		t = s.thing(f, b.Thing)
	}
	if won {
		b.Won++
		var next []string
		for i := 0; i+1 < len(b.Field); i += 2 {
			x, y := max(1, d.Enemies[b.Field[i]].Life), max(1, d.Enemies[b.Field[i+1]].Life)
			winner := b.Field[i]
			if rand.IntN(x+y) >= x {
				winner = b.Field[i+1]
			}
			next = append(next, winner)
		}
		if b.Field = next; len(next) > 0 {
			r.Arena = "on"
			return
		}
		r.Arena = "won"
		defer s.happen(k, event{kind: "arena", won: true})
	} else {
		r.Arena = "lost"
	}
	s.Quit(k, cards, t, r)
}

// Stall is what the pages show of a shop, an inn, a smith, a trader or an arena.
type Stall struct {
	Kind   string           `json:"kind"`
	Name   string           `json:"name"`
	Place  string           `json:"place"`
	Wares  []Ware           `json:"wares,omitempty"`
	About  map[string]About `json:"about,omitempty"` // of the items among them
	Fresh  int              `json:"fresh,omitempty"`
	Price  int              `json:"price,omitempty"` // of a room, or to enter
	Trade  []int            `json:"trade,omitempty"`
	Offer  *Offer           `json:"offer,omitempty"`
	Fee    []int            `json:"fee,omitempty"` // gold and shards for what was asked
	Fits   int              `json:"fits"`          // how many cards that could be
	Sets   []Pack           `json:"sets,omitempty"`
	Field  []Fighter        `json:"field,omitempty"`
	Won    int              `json:"won,omitempty"`
	Rounds int              `json:"rounds,omitempty"`
	Prizes [][]string       `json:"prizes,omitempty"`
	Closed bool             `json:"closed,omitempty"`
	Event  *Tonight         `json:"event,omitempty"`
}

type Fighter struct {
	Name  string `json:"name"`
	Sheet string `json:"sheet,omitempty"`
}

func (s *Save) Stall(d *Data, w *World, k *Kit, cards Cards, f *forge.Floor, t *forge.Thing, wish Wish) *Stall {
	out := &Stall{Kind: t.Kind, Name: services[t.Kind]}
	if p := w.place(s.Inside.Place); p != nil {
		out.Place = p.Name
	}
	switch t.Kind {
	case "shop", "Rotating":
		out.Kind = "shop"
		x, ok := s.Trades(k, f)[t.ID]
		if !ok {
			out.Closed = true
			break
		}
		out.Name, out.Fresh, out.About = x.Shop.Title(), x.Fresh, map[string]About{}
		out.Wares = s.Stock(k, cards, t, x)
		for _, y := range out.Wares {
			if y.Kind == "item" {
				out.About[y.Name] = k.About(y.Name)
			}
		}
	case "inn":
		out.Price, out.Event = s.room(), s.Tonight(k, time.Now())
	case "shardtrader":
		out.Trade = []int{TradeShards, TradeCost, s.TradePays()}
	case "spellsmith":
		out.Offer = s.Offer
		g, sh := s.Fee(k, wish)
		out.Fee, out.Fits, out.Sets = []int{g, sh}, len(cards.Fits(wish)), cards.Packs(0, 0)
	case "arena":
		if t.Arena == nil {
			out.Closed = true
			break
		}
		out.Price, out.Rounds = t.Arena.EntryFee, t.Arena.Rounds
		for _, l := range t.Arena.Rewards {
			var what []string
			for _, x := range l {
				what = append(what, prize(x))
			}
			out.Prizes = append(out.Prizes, what)
		}
		if b := s.Inside.Bout; b != nil {
			out.Won = b.Won
			for _, n := range b.Field {
				out.Field = append(out.Field, Fighter{d.Enemies[n].Name, d.Enemies[n].Sprite})
			}
		}
	}
	return out
}

// prize says what a reward is, before it is drawn.
func prize(x forge.Reward) string {
	switch x.Type {
	case "gold":
		return fmt.Sprintf("%d gold", x.Count)
	case "shards":
		return fmt.Sprintf("%d mana shards", x.Count)
	case "life":
		return "more life"
	case "item":
		if x.ItemName != "" {
			return x.ItemName
		}
		return "an item"
	case "cardPackShop", "cardPack":
		return "a booster pack"
	}
	if x.CardName != "" {
		return x.CardName
	}
	if len(x.Rarity) == 1 {
		return "a " + map[string]string{"Common": "common", "Uncommon": "uncommon", "Rare": "rare", "Mythic Rare": "mythic rare", "MythicRare": "mythic rare"}[x.Rarity[0]] + " card"
	}
	return "a card"
}
