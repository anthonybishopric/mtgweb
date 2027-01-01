package adventure

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/engine"
)

// Cards is what the adventure needs to know about cards.
type Cards interface {
	Rarity(name string) string   // C, U, R, M, or L for a basic land
	Pool(colors string) []string // cards of those colours, for shops and rewards
	Find(forge.Reward) []string  // all cards that a reward can be
	Fits(Wish) []string          // and all that a smith can be asked for
	Packs(from, to int) []Pack   // sets that come in packs, from some years or, with 0, any
}

// Save is one player's adventure.
type Save struct {
	Seed     uint64           `json:"seed"`
	Own      bool             `json:"own,omitempty"` // the world is from Forge, and not made from the seed
	Hero     string           `json:"hero"`
	Mode     string           `json:"mode,omitempty"` // Commander, or none for a usual deck
	Level    *Level           `json:"level,omitempty"`
	Contest  *Contest         `json:"contest,omitempty"`
	Held     map[int]int      `json:"held,omitempty"` // until which day inns have no other contest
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
	Leads    []engine.Lead    `json:"leads,omitempty"` // and its commanders, which are not in it
	Pick     int              `json:"pick,omitempty"`  // which of Decks that is
	Items    []Item           `json:"items,omitempty"`
	Magic    []Magic          `json:"magic,omitempty"`
	Inside   *Inside          `json:"inside,omitempty"`
	Done     map[string]*Done `json:"done,omitempty"`     // by place and map
	Flags    map[string]int   `json:"flags,omitempty"`    // of quests
	Blessing *forge.Effect    `json:"blessing,omitempty"` // for the next duel
	Fresh    map[string]int   `json:"fresh,omitempty"`    // how often each shop was asked for new things
	Offer    *Offer           `json:"offer,omitempty"`    // of a spell smith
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
	Last     int              `json:"last,omitempty"`   // one more than the ID of the place they were in last

	Quests    []*Quest    `json:"quests,omitempty"`
	LastQuest int         `json:"lastQuest,omitempty"` // its number
	Says      []*Talk     `json:"says,omitempty"`      // what quests have to say, one after the other
	Asked     map[int]int `json:"asked,omitempty"`     // the day on which each town had its last quest
	Fame      map[int]int `json:"fame,omitempty"`      // the reputation at each place

	Realm string `json:"realm,omitempty"` // the code of the world, if it is shared

	world  *World
	kit    *Kit
	common func() *Common // of a shared world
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
	Quest int     `json:"quest,omitempty"` // the one it is hunted for
	Left  float64 `json:"left,omitempty"`  // for how many seconds of walking it stays then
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
	Hurt   int      `json:"hurt,omitempty"`  // the life that a defeat cost
	Woke   bool     `json:"woke,omitempty"`  // the hero woke up in town
	Arena  string   `json:"arena,omitempty"` // on, won or lost, after a duel there
	kept   int      // how many of Cards the player has got already
}

const (
	Speed   = 80.0 // units a second
	minDeck = 40
	maxDeck = 250
	roamers = 14
	sight   = 24.0 // how close a duel or a town must be, in units
	maxCopy = 4
)

// Move walks the player towards x, y. The browser moves the hero itself and
// reports where it got to; this holds it to the walking speed and dry land.
func (s *Save) Move(d *Data, w *World, k *Kit, x, y float64, now time.Time) {
	if s.Duel != nil || s.Inside != nil || math.IsNaN(x) || math.IsNaN(y) {
		return
	}
	dt := min(max(now.Sub(s.Moved).Seconds(), 0)+.35, 6)
	s.Moved = now
	dist := math.Hypot(x-s.X, y-s.Y)
	if dist > 1 {
		s.flee(k, dt-.35)
	}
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
	s.populate(d, w, k, rand.New(rand.NewPCG(rand.Uint64(), 3)))
}

// flee is how hunted enemies get away, after the player has walked about for long enough.
func (s *Save) flee(k *Kit, dt float64) {
	gone := 0
	s.Roam = slices.DeleteFunc(s.Roam, func(r Roamer) bool { return r.Quest != 0 && s.quest(r.Quest) == nil })
	for i := range s.Roam {
		if r := &s.Roam[i]; r.Quest != 0 {
			if r.Left -= max(dt, 0); r.Left <= 0 {
				gone = r.Quest
			}
		}
	}
	if gone != 0 {
		s.Roam = slices.DeleteFunc(s.Roam, func(r Roamer) bool { return r.Quest == gone })
		s.happen(k, event{kind: "flight", quest: gone})
	}
}

// populate keeps enemies around the player. They get harder away from the start.
func (s *Save) populate(d *Data, w *World, k *Kit, r *rand.Rand) {
	const near, far = 9 * Tile, 26 * Tile
	s.Roam = slices.DeleteFunc(s.Roam, func(e Roamer) bool { return e.Quest == 0 && math.Hypot(e.X-s.X, e.Y-s.Y) > far*1.4 })
	add := func(n string, x, y float64) *Roamer {
		e := d.Enemies[n]
		s.NextID++
		s.Roam = append(s.Roam, Roamer{ID: s.NextID, Enemy: n, Name: e.Name, Sheet: e.Sprite, X: x, Y: y, Speed: min(max(e.Speed, 18), 45), Life: e.Life, Fly: e.Flying, Color: e.Colors})
		return &s.Roam[len(s.Roam)-1]
	}
	// Quests bring enemies of their own. Those to look for are around wherever the player is.
	look, come := s.hunted(k)
	for q, n := range come {
		for try := 0; try < 200 && !slices.ContainsFunc(s.Roam, func(r Roamer) bool { return r.Quest == q }); try++ {
			a, dist := r.Float64()*2*math.Pi, (6+r.Float64()*5)*Tile
			if x, y := s.X+math.Cos(a)*dist, s.Y+math.Sin(a)*dist; w.Walkable(x, y) {
				x := add(n, x, y)
				x.Quest = q
				x.Left = 30
				if q := s.quest(q); q != nil {
					for i, g := range q.Stages {
						if g.State == active && k.Quests[q.ID].Stages[i].Objective == "Hunt" {
							x.Left = float64(max(k.Quests[q.ID].Stages[i].Count3, 10))
						}
					}
				}
			}
		}
	}
	if n := func() (n int) {
		for _, r := range s.Roam {
			if slices.Contains(look, r.Enemy) {
				n++
			}
		}
		return
	}(); len(look) > 0 && n < 3 {
		if len(s.Roam) >= roamers { // the farthest makes room
			at, most := -1, 0.0
			for i, r := range s.Roam {
				if h := math.Hypot(r.X-s.X, r.Y-s.Y); r.Quest == 0 && h > most {
					at, most = i, h
				}
			}
			if at >= 0 {
				s.Roam = slices.Delete(s.Roam, at, at+1)
			}
		}
		for try := 0; try < 200; try++ {
			a, dist := r.Float64()*2*math.Pi, near+r.Float64()*(far-near)/2
			if x, y := s.X+math.Cos(a)*dist, s.Y+math.Sin(a)*dist; w.Walkable(x, y) {
				add(look[r.IntN(len(look))], x, y)
				break
			}
		}
	}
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
		add(n, x, y)
	}
}

// Challenge picks the roaming enemy that the player is fighting. Those in dungeons
// have Opponent.
func (s *Save) Challenge(d *Data, k *Kit, roam int) (name string, e Enemy, err error) {
	if s.Duel != nil || s.Inside != nil {
		return "", e, errors.New("you are already in a duel")
	}
	if err := s.Ready(k); err != nil {
		return "", e, err
	}
	i := slices.IndexFunc(s.Roam, func(r Roamer) bool { return r.ID == roam })
	if i < 0 {
		return "", e, errors.New("that enemy is gone")
	}
	name = s.Roam[i].Enemy
	return name, d.Enemies[name], nil
}

// here is the closest place within reach.
func (s *Save) here(w *World, k *Kit) (best *Place) {
	reach := sight * 1.5
	for i := range w.Places {
		p := &w.Places[i]
		if s.Hidden(k, p) {
			continue
		}
		if h := math.Hypot((float64(p.X)+.5)*Tile-s.X, (float64(p.Y)+.5)*Tile-s.Y); h < reach {
			best, reach = p, h
		}
	}
	return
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
	hunted := 0
	s.Roam = slices.DeleteFunc(s.Roam, func(r Roamer) bool {
		if r.ID == du.Roam {
			hunted = r.Quest
		}
		return r.ID == du.Roam
	})
	r := &Reward{Won: won, Enemy: e.Name, Boss: d.rules(du.Enemy) && !slices.Contains(s.Beaten, du.Enemy)}
	if du.Foe != nil {
		r.Enemy = cmp.Or(du.Foe.Name, r.Enemy)
	}
	s.Reward = r
	s.Shards, s.Magic = shards, nil
	s.Moved = time.Now()
	if du.Foe != nil && du.Foe.Arena && s.Inside != nil {
		// Only what the arena itself pays, and nothing is lost but the round.
		if won {
			s.Wins++
			if s.Level == nil {
				s.Life = min(max(life, 1), s.Max)
			}
		} else {
			s.Losses++
		}
		r.Boss = false
		s.round(d, k, cards, won, r)
		return
	}
	if !won {
		s.Losses++
		s.happen(k, event{kind: "duel", enemy: du.Enemy, quest: hunted})
		if s.Inside != nil {
			s.Leave(k)
		}
		r.Broke = s.crack(k, rand.IntN)
		if l := s.Level; l == nil {
			r.Gold = -s.Gold / 5
			s.Gold += r.Gold
		} else {
			r.Gold = -int(float64(s.Gold) * l.GoldLoss)
			s.Gold += r.Gold
			r.Hurt = int(float64(s.Max) * l.LifeLoss)
			if s.Life -= r.Hurt; s.Life > 0 {
				s.populate(d, w, k, rand.New(rand.NewPCG(rand.Uint64(), 4)))
				return
			}
			r.Hurt = 0
		}
		r.Woke = true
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
		s.populate(d, w, k, rand.New(rand.NewPCG(rand.Uint64(), 4)))
		return
	}
	s.Wins++
	if s.Level == nil {
		s.Life = min(max(life, 1), s.Max)
	}
	r.Shards = 1
	r.Gold = max(e.Gold, 10) + s.extra(max(e.GoldMore, 10)+1)
	n := 2
	if r.Boss {
		s.Beaten = append(s.Beaten, du.Enemy)
		if s.Inside != nil && s.commonly(s.Inside.Place) && !slices.Contains(s.common().Beaten, du.Enemy) {
			c := s.common()
			c.Beaten = append(c.Beaten, du.Enemy)
		}
		if n = 5; s.Level == nil {
			s.Max += 5
			s.Life = s.Max
			r.Gold += 500
		}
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
	} else {
		s.happen(k, event{kind: "duel", won: true, enemy: du.Enemy, quest: hunted})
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

// Used is how many copies of each card the decks need: as many as the one that has the most.
func (s *Save) Used() map[string]int {
	used := map[string]int{}
	add := func(deck []string, leads []engine.Lead) {
		n := map[string]int{}
		for _, c := range deck {
			n[c]++
		}
		for _, l := range leads {
			n[l.Name]++
		}
		for c, k := range n {
			used[c] = max(used[c], k)
		}
	}
	add(s.Deck, s.Leads)
	for i, d := range s.Decks {
		if i != s.Pick { // that is Deck
			add(d.Deck, d.Leads)
		}
	}
	return used
}

// Sell sells so many copies of each card, all of them or none. Those that a deck needs stay.
func (s *Save) Sell(cards Cards, many map[string]int) error {
	used, gold := s.Used(), 0
	for c, n := range many {
		if n < 1 {
			return errors.New("sell one card at least")
		}
		if n > s.Cards[c]-used[c] {
			return fmt.Errorf("you have not so many spare copies of %s", c)
		}
		gold += n * s.Worth(cards.Rarity(c))
	}
	for c, n := range many {
		if s.Cards[c] -= n; s.Cards[c] == 0 {
			delete(s.Cards, c)
		}
	}
	s.Gold += gold
	return nil
}

// SetDeck checks and stores a deck. Basic lands are free. One with too few cards is kept
// too, but cannot be played; see Ready.
func (s *Save) SetDeck(cards Cards, deck []string, leads []engine.Lead) error {
	if !s.Commander() {
		leads = nil
	}
	if len(leads) > 2 {
		return errors.New("a deck can have at most two commanders")
	}
	if len(deck) > maxDeck {
		return fmt.Errorf("a deck can have at most %d cards", maxDeck)
	}
	n := map[string]int{}
	for _, c := range deck {
		n[c]++
	}
	for _, l := range leads {
		n[l.Name]++
	}
	for c, k := range n {
		if cards.Rarity(c) == "L" {
			continue
		}
		if k > s.Cards[c] {
			return fmt.Errorf("you do not own %d of %s", k, c)
		}
		// Forge's starters may hold more copies of a card that allows it.
		if !s.Commander() && k > maxCopy && k > count(s.Deck, c) {
			return fmt.Errorf("a deck can have only %d of %s", maxCopy, c)
		}
	}
	s.Deck, s.Leads = slices.Sorted(slices.Values(deck)), leads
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
	s.Decks[s.Pick].Deck, s.Decks[s.Pick].Leads = s.Deck, s.Leads
	if i == len(s.Decks) {
		s.Decks = append(s.Decks, Deck{Name: fmt.Sprintf("Deck %d", i+1), Deck: slices.Clone(s.Deck), Leads: slices.Clone(s.Leads), Worn: s.Decks[s.Pick].Worn})
	}
	s.Pick = i
	s.draw()
	return nil
}

// EmptyDeck turns to a new deck without cards.
func (s *Save) EmptyDeck() error {
	s.deckInUse()
	if err := s.PickDeck(len(s.Decks)); err != nil {
		return err
	}
	s.Decks[s.Pick].Deck, s.Decks[s.Pick].Leads = []string{}, nil
	s.draw()
	return nil
}

// DropDeck throws a deck away. The cards stay.
func (s *Save) DropDeck(i int) error {
	if i < 0 || i >= len(s.Decks) {
		return errors.New("there is no such deck")
	}
	if len(s.Decks) == 1 {
		return errors.New("this is your only deck")
	}
	s.Decks[s.Pick].Deck, s.Decks[s.Pick].Leads = s.Deck, s.Leads
	s.Decks = slices.Delete(s.Decks, i, i+1)
	if s.Pick > i || s.Pick == len(s.Decks) {
		s.Pick--
	}
	s.draw()
	return nil
}

// draw takes the deck that is picked into use.
func (s *Save) draw() {
	d := s.Decks[s.Pick]
	s.Deck, s.Leads = slices.Clone(d.Deck), slices.Clone(d.Leads)
}

// Ready tells what the deck in use lacks to be played.
func (s *Save) Ready(k *Kit) error {
	if s.Commander() {
		return k.Commander(s.Deck, s.Leads)
	}
	if n := minDeck - len(s.Deck); n > 0 {
		return fmt.Errorf("your deck needs at least %d cards: %d to add", minDeck, n)
	}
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
