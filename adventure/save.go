package adventure

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Cards is what the adventure needs to know about cards.
type Cards interface {
	Rarity(name string) string   // C, U, R, M, or L for a basic land
	Pool(colors string) []string // cards of those colours, for shops and rewards
	Find(forge.Reward) []string  // all cards that a reward can be
}

// Save is one player's adventure.
type Save struct {
	Seed     uint64           `json:"seed"`
	Own      bool             `json:"own,omitempty"` // the world is from Forge, and not made from the seed
	Hero     string           `json:"hero"`
	Name     string           `json:"name,omitempty"` // the character's, if it has one of its own
	X        float64          `json:"x"`
	Y        float64          `json:"y"`
	Life     int              `json:"life"`
	Max      int              `json:"max"`
	Gold     int              `json:"gold"`
	Shards   int              `json:"shards,omitempty"`
	Cards    map[string]int   `json:"cards"` // everything owned, the deck included
	Deck     []string         `json:"deck"`  // the one in use
	Decks    []Deck           `json:"decks,omitempty"`
	Pick     int              `json:"pick,omitempty"` // which of Decks that is
	Items    []Item           `json:"items,omitempty"`
	Magic    []Magic          `json:"magic,omitempty"`
	Inside   *Inside          `json:"inside,omitempty"`
	Done     map[string]*Done `json:"done,omitempty"`     // by place and map
	Flags    map[string]int   `json:"flags,omitempty"`    // of quests
	Blessing *forge.Effect    `json:"blessing,omitempty"` // for the next duel
	Lacks    map[string]int   `json:"lacks,omitempty"`    // cards brought from Forge that are not here yet
	Roam     []Roamer         `json:"roam"`
	NextID   int              `json:"next"`
	Beaten   []string         `json:"beaten"` // bosses
	Wins     int              `json:"wins"`
	Losses   int              `json:"losses"`
	Bought   map[string]int   `json:"bought,omitempty"` // shop slots already taken
	Moved    time.Time        `json:"moved"`
	Duel     *Duel            `json:"duel,omitempty"`
	Reward   *Reward          `json:"reward,omitempty"` // of the last duel, until it is seen
}

// Roamer is an enemy walking the map.
type Roamer struct {
	ID    int     `json:"id"`
	Enemy string  `json:"enemy"`
	Name  string  `json:"name"`
	Sheet string  `json:"sheet"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Speed float64 `json:"speed"`
	Life  int     `json:"life"`
	Fly   bool    `json:"fly,omitempty"`
	Color string  `json:"color,omitempty"` // what it plays
}

type Duel struct {
	Game  string `json:"game"`
	Enemy string `json:"enemy"`
	Roam  int    `json:"roam"`
	Foe   *Foe   `json:"foe,omitempty"` // somebody in a dungeon
}

type Reward struct {
	Won   bool     `json:"won"`
	Enemy string   `json:"enemy"`
	Gold  int      `json:"gold"`
	Cards []string `json:"cards,omitempty"`
	Boss  bool     `json:"boss,omitempty"`
	// What came with it, and what cracked in a defeat.
	Shards int      `json:"shards,omitempty"`
	Life   int      `json:"life,omitempty"`
	Items  []string `json:"items,omitempty"`
	Broke  string   `json:"broke,omitempty"`
	kept   int      // how many of Cards the player has got already
}

const (
	Speed   = 80.0 // units a second
	minDeck = 40
	roamers = 14
	sight   = 24.0 // how close a duel or a town must be, in units
	maxCopy = 4
)

func New(d *Data, seed uint64, starter, hero string) (*Save, error) {
	deck, ok := d.Starters[starter]
	if !ok {
		return nil, errors.New("no such starter deck")
	}
	if !slices.Contains(d.Heroes, hero) {
		return nil, errors.New("no such hero")
	}
	w := Generate(d, seed)
	s := &Save{Seed: seed, Hero: hero, X: w.StartX, Y: w.StartY, Life: 20, Max: 20, Gold: 100, Cards: map[string]int{}, Deck: slices.Clone(deck), Moved: time.Now()}
	for _, c := range deck {
		s.Cards[c]++
	}
	s.populate(d, w, rand.New(rand.NewPCG(seed, 2)))
	return s, nil
}

// Move walks the player towards x, y. The browser moves the hero itself and
// reports where it got to; this holds it to the walking speed and dry land.
func (s *Save) Move(d *Data, w *World, k *Kit, x, y float64, now time.Time) {
	if s.Duel != nil || s.Inside != nil || math.IsNaN(x) || math.IsNaN(y) {
		return
	}
	dt := min(max(now.Sub(s.Moved).Seconds(), 0)+.35, 6)
	s.Moved = now
	dist := math.Hypot(x-s.X, y-s.Y)
	pace := s.Pace(k)
	if s.under("sprint", now) {
		pace *= 2
	}
	if reach := Speed * 1.3 * pace * dt; dist > reach {
		x, y = s.X+(x-s.X)*reach/dist, s.Y+(y-s.Y)*reach/dist
	}
	edge := float64(w.Size * Tile)
	if fly := s.under("fly", now); w.Walkable(x, y) || fly && x >= 0 && y >= 0 && x < edge && y < edge {
		s.X, s.Y = x, y
	} else if !fly {
		s.X, s.Y = w.near(s.X, s.Y) // whoever could fly until now comes down on land
	}
	s.Magic = slices.DeleteFunc(s.Magic, func(m Magic) bool { return now.After(m.Until.Add(grace)) })
	s.populate(d, w, rand.New(rand.NewPCG(rand.Uint64(), 3)))
}

// populate keeps enemies around the player. They get harder away from the start.
func (s *Save) populate(d *Data, w *World, r *rand.Rand) {
	const near, far = 9 * Tile, 26 * Tile
	s.Roam = slices.DeleteFunc(s.Roam, func(e Roamer) bool { return math.Hypot(e.X-s.X, e.Y-s.Y) > far*1.4 })
	for try := 0; len(s.Roam) < roamers && try < 200; try++ {
		a, dist := r.Float64()*2*math.Pi, near+r.Float64()*(far-near)
		x, y := s.X+math.Cos(a)*dist, s.Y+math.Sin(a)*dist
		b := w.Land(int(x)/Tile, int(y)/Tile)
		if b == ocean || !w.Walkable(x, y) {
			continue
		}
		names := d.Biomes[b-1].Enemies
		n := names[r.IntN(len(names))]
		e := d.Enemies[n]
		// Difficulty is roughly 0.1 to 1 in Forge's data, and life says how tough it is.
		from := math.Hypot(x-w.StartX, y-w.StartY) / float64(w.Size*Tile/2)
		if r.Float64() > e.Rate || float64(e.Life) > 12+from*30+float64(s.Wins)/2 {
			continue
		}
		s.NextID++
		s.Roam = append(s.Roam, Roamer{ID: s.NextID, Enemy: n, Name: e.Name, Sheet: e.Sprite, X: x, Y: y, Speed: min(max(e.Speed, 18), 45), Life: e.Life, Fly: e.Flying, Color: e.Colors})
	}
}

// Challenge picks the roaming enemy that the player is fighting. Those in dungeons
// have Opponent.
func (s *Save) Challenge(d *Data, roam int) (name string, e Enemy, err error) {
	if s.Duel != nil || s.Inside != nil {
		return "", e, errors.New("you are already in a duel")
	}
	if len(s.Deck) < minDeck {
		return "", e, fmt.Errorf("your deck needs at least %d cards", minDeck)
	}
	i := slices.IndexFunc(s.Roam, func(r Roamer) bool { return r.ID == roam })
	if i < 0 {
		return "", e, errors.New("that enemy is gone")
	}
	name = s.Roam[i].Enemy
	return name, d.Enemies[name], nil
}

// here is the closest place within reach.
func (s *Save) here(w *World) (best *Place) {
	reach := sight * 1.5
	for i := range w.Places {
		p := &w.Places[i]
		if p.Hidden {
			continue
		}
		if h := math.Hypot((float64(p.X)+.5)*Tile-s.X, (float64(p.Y)+.5)*Tile-s.Y); h < reach {
			best, reach = p, h
		}
	}
	return
}

// Town returns the town the player is in.
func (s *Save) Town(w *World) (*Place, error) {
	if p := s.here(w); p != nil && (p.Kind == "town" || p.Kind == "capital") {
		return p, nil
	}
	return nil, errors.New("you are not in a town")
}

// Finish settles a duel.
//
// The shards that were not spent in it are kept.
func (s *Save) Finish(d *Data, w *World, k *Kit, cards Cards, won bool, life, shards int) {
	if s.Duel == nil {
		return
	}
	du := *s.Duel
	e := d.Enemies[du.Enemy]
	s.Duel, s.Blessing = nil, nil
	s.Roam = slices.DeleteFunc(s.Roam, func(r Roamer) bool { return r.ID == du.Roam })
	r := &Reward{Won: won, Enemy: e.Name, Boss: d.rules(du.Enemy) && !slices.Contains(s.Beaten, du.Enemy)}
	if du.Foe != nil {
		r.Enemy = cmp.Or(du.Foe.Name, r.Enemy)
	}
	s.Reward = r
	s.Shards, s.Magic = shards, nil
	s.Moved = time.Now()
	if !won {
		s.Losses++
		s.Leave()
		r.Broke = s.crack(k, rand.IntN)
		r.Gold = -s.Gold / 5
		s.Gold += r.Gold
		s.Life = s.Max
		// Wake up in the nearest town.
		best := math.Inf(1)
		x, y := w.StartX, w.StartY
		for _, p := range w.Places {
			px, py := (float64(p.X)+.5)*Tile, (float64(p.Y)+1.5)*Tile
			if h := math.Hypot(px-s.X, py-s.Y); (p.Kind == "town" || p.Kind == "capital") && h < best && w.Walkable(px, py) {
				best, x, y = h, px, py
			}
		}
		s.X, s.Y, s.Roam = x, y, nil
		s.populate(d, w, rand.New(rand.NewPCG(rand.Uint64(), 4)))
		return
	}
	s.Wins++
	s.Life = min(max(life, 1), s.Max)
	r.Shards = 1
	r.Gold = max(e.Gold, 10) + rand.IntN(max(e.GoldMore, 10)+1)
	n := 2
	if r.Boss {
		s.Beaten = append(s.Beaten, du.Enemy)
		s.Max += 5
		s.Life = s.Max
		r.Gold += 500
		n = 5
	}
	s.Gold += r.Gold
	bonus := 0
	for _, e := range s.effects(k) {
		bonus += e.CardRewardBonus
	}
	n += min(bonus, 3)
	s.loot(k, du.Enemy, r)
	var spoils []string
	for _, c := range e.Deck {
		if cards.Rarity(c) != "L" && !slices.Contains(spoils, c) {
			spoils = append(spoils, c)
		}
	}
	for range n {
		if len(spoils) > 0 {
			r.Cards = append(r.Cards, pick(cards, spoils, rand.IntN))
		}
	}
	if pool := cards.Pool(e.Colors); len(pool) > 0 {
		r.Cards = append(r.Cards, pick(cards, pool, rand.IntN))
	}
	for _, c := range r.Cards {
		s.Cards[c]++
	}
	if r.kept = len(r.Cards); du.Foe != nil {
		s.beat(d, k, cards, du.Foe, r)
	}
}

// pick chooses a card, commons most often.
func pick(cards Cards, from []string, intn func(int) int) string {
	c := from[intn(len(from))]
	for range 12 {
		if intn(100) < map[string]int{"C": 100, "U": 45, "R": 14, "M": 5}[cards.Rarity(c)] {
			break
		}
		c = from[intn(len(from))]
	}
	return c
}

func Price(rarity string) int {
	return map[string]int{"L": 1, "C": 12, "U": 40, "R": 140, "M": 320}[rarity]
}

type Ware struct {
	Card  string `json:"card"`
	Price int    `json:"price"`
	Sold  bool   `json:"sold,omitempty"`
}

// Shop is what a town sells. The stock changes after every few wins.
func (s *Save) Shop(k *Kit, cards Cards, p *Place) (out []Ware) {
	h := fnv.New64a()
	fmt.Fprint(h, s.Seed, p.ID, s.Wins/3)
	r := rand.New(rand.NewPCG(h.Sum64(), 5))
	pool := cards.Pool([]string{"C", "W", "U", "B", "R", "G"}[p.Biome])
	n := 8
	if p.Kind == "capital" {
		n = 14
	}
	for i := range n {
		c := pick(cards, pool, r.IntN)
		out = append(out, Ware{Card: c, Price: max(1, int(float64(Price(cards.Rarity(c)))*s.discount(k))), Sold: s.Bought[s.slot(p, i)] > 0})
	}
	return
}

func (s *Save) slot(p *Place, i int) string { return fmt.Sprintf("%d/%d/%d", p.ID, s.Wins/3, i) }

func (s *Save) Buy(k *Kit, cards Cards, p *Place, i int) error {
	stock := s.Shop(k, cards, p)
	if i < 0 || i >= len(stock) || stock[i].Sold {
		return errors.New("that is not for sale")
	}
	if s.Gold < stock[i].Price {
		return errors.New("you cannot afford that")
	}
	s.Gold -= stock[i].Price
	if s.Bought == nil {
		s.Bought = map[string]int{}
	}
	s.Bought[s.slot(p, i)] = 1
	s.Cards[stock[i].Card]++
	return nil
}

// Sell sells a card that is not in the deck.
func (s *Save) Sell(cards Cards, name string) error {
	used := 0
	for _, c := range s.Deck {
		if c == name {
			used++
		}
	}
	if s.Cards[name] <= used {
		return errors.New("you have no spare copy of that")
	}
	if s.Cards[name]--; s.Cards[name] == 0 {
		delete(s.Cards, name)
	}
	s.Gold += Price(cards.Rarity(name)) / 3
	return nil
}

const InnPrice = 15

func (s *Save) Rest() error {
	if s.Life >= s.Max {
		return errors.New("you are already well rested")
	}
	if s.Gold < InnPrice {
		return errors.New("you cannot afford a room")
	}
	s.Gold -= InnPrice
	s.Life = s.Max
	return nil
}

// SetDeck checks and stores a deck. Basic lands are free.
func (s *Save) SetDeck(cards Cards, deck []string) error {
	if len(deck) < minDeck || len(deck) > 250 {
		return fmt.Errorf("a deck needs at least %d cards", minDeck)
	}
	n := map[string]int{}
	for _, c := range deck {
		n[c]++
	}
	for c, k := range n {
		if cards.Rarity(c) == "L" {
			continue
		}
		if k > s.Cards[c] {
			return fmt.Errorf("you do not own %d of %s", k, c)
		}
		// Forge's starters may hold more copies of a card that allows it.
		if k > maxCopy && k > count(s.Deck, c) {
			return fmt.Errorf("a deck can have only %d of %s", maxCopy, c)
		}
	}
	s.Deck = slices.Sorted(slices.Values(deck))
	return nil
}

// PickDeck turns to another deck, or with the number after the last one to a new one,
// which begins as a copy.
func (s *Save) PickDeck(i int) error {
	if len(s.Decks) == 0 {
		s.Decks, s.Pick = []Deck{{Name: "First deck"}}, 0
	}
	if i < 0 || i > len(s.Decks) || i >= MaxDecks {
		return errors.New("there is no such deck")
	}
	s.Decks[s.Pick].Deck = s.Deck
	if i == len(s.Decks) {
		s.Decks = append(s.Decks, Deck{Name: fmt.Sprintf("Deck %d", i+1), Deck: slices.Clone(s.Deck), Worn: s.Decks[s.Pick].Worn})
	}
	s.Pick, s.Deck = i, slices.Clone(s.Decks[i].Deck)
	return nil
}

// NameDeck names the deck in use.
func (s *Save) NameDeck(name string) error {
	if len(s.Decks) == 0 {
		if err := s.PickDeck(0); err != nil {
			return err
		}
	}
	if name = strings.TrimSpace(name); name == "" || len(name) > 120 {
		return errors.New("the deck needs a name")
	}
	s.Decks[s.Pick].Name = name
	return nil
}

func count(l []string, c string) (n int) {
	for _, x := range l {
		if x == c {
			n++
		}
	}
	return
}
