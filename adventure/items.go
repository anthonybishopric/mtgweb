package adventure

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Kit is what the adventure needs to know about items, straight from Forge's data.
type Kit struct {
	Items  map[string]*forge.ItemData
	Shops  map[string][]forge.Reward
	Spoils map[string][]forge.Reward // of each enemy
	Sites  map[string]forge.Site
	Floor  func(string) (*forge.Floor, error) // a map of a dungeon
	Card   func(string) string                // the key of a card or token in Forge's data, or "" if it is not here
}

// Magic is something that wears off.
type Magic struct {
	Kind  string    `json:"kind"` // hide, fly or sprint
	Until time.Time `json:"until"`
}

// Slots are where things are worn, in the order that Forge shows them.
var Slots = []string{"Left", "Right", "Neck", "Body", "Boots", "Ability1", "Ability2"}

// frail are the slots of which something can crack when a duel is lost, as on Forge's
// easy and normal levels.
var frail = []string{"Neck", "Body", "Boots"}

// grace makes up for the time that a message takes.
const grace = 2 * time.Second

func (s *Save) deckInUse() *Deck {
	if len(s.Decks) == 0 {
		s.Decks, s.Pick = []Deck{{Name: "First deck", Deck: slices.Clone(s.Deck)}}, 0
	}
	return &s.Decks[s.Pick]
}

func (s *Save) worn() map[string]string {
	if s.Pick < len(s.Decks) {
		return s.Decks[s.Pick].Worn
	}
	return nil
}

// Tidy gives every item an id of its own, which those of old games of Forge lack.
func (s *Save) Tidy() {
	seen, next := map[string]bool{}, 0
	for i := range s.Items {
		x := &s.Items[i]
		for x.ID == "" || x.ID == itemID(0) || seen[x.ID] {
			next++
			x.ID = "i" + strconv.Itoa(next)
			if slices.ContainsFunc(s.Items[i+1:], func(o Item) bool { return o.ID == x.ID }) {
				x.ID = ""
			}
		}
		seen[x.ID] = true
	}
}

func (s *Save) item(id string) *Item {
	if i := slices.IndexFunc(s.Items, func(x Item) bool { return x.ID == id }); i >= 0 {
		return &s.Items[i]
	}
	return nil
}

// Gain puts an item into the inventory.
func (s *Save) Gain(name string) {
	s.Items = append(s.Items, Item{Name: name})
	s.Tidy()
}

func (s *Save) has(name string) bool {
	return slices.ContainsFunc(s.Items, func(x Item) bool { return x.Name == name })
}

// Wear puts an item on, or takes it off if it is worn. Each deck has its own outfit.
func (s *Save) Wear(k *Kit, id string) error {
	x := s.item(id)
	if x == nil {
		return errors.New("you do not have that")
	}
	d := k.Items[x.Name]
	if d == nil || !slices.Contains(Slots, d.EquipmentSlot) {
		return errors.New("that cannot be worn")
	}
	dk := s.deckInUse()
	w := maps.Clone(dk.Worn) // a copied deck shares it
	if w == nil {
		w = map[string]string{}
	}
	switch {
	case w[d.EquipmentSlot] == id:
		delete(w, d.EquipmentSlot)
	case x.Broken:
		return errors.New("that has to be repaired first")
	default:
		w[d.EquipmentSlot] = id
	}
	dk.Worn = w
	return nil
}

// working are the things worn that are in one piece, in the order of Slots.
func (s *Save) working(k *Kit) (out []*forge.ItemData) {
	w := s.worn()
	for _, slot := range Slots {
		x := s.item(w[slot])
		if x == nil || x.Broken {
			continue
		}
		if d := k.Items[x.Name]; d != nil && d.EquipmentSlot == slot {
			out = append(out, d)
		}
	}
	return
}

func (s *Save) effects(k *Kit) (out []*forge.Effect) {
	if s.Blessing != nil {
		out = append(out, s.Blessing)
	}
	for _, d := range s.working(k) {
		if d.Effect != nil {
			out = append(out, d.Effect)
		}
	}
	return
}

// Side is what items do to one side of a duel.
type Side struct {
	Life, More, Shards int
	Field, Command     []string // cards that begin there
}

func (x *Side) add(k *Kit, e *forge.Effect) {
	x.Life += e.LifeModifier
	x.More += e.ChangeStartCards
	x.Shards += e.ExtraManaShards
	for _, l := range []struct {
		from []string
		to   *[]string
	}{{e.StartBattleWithCard, &x.Field}, {e.StartBattleWithCardInCommandZone, &x.Command}} {
		for _, n := range l.from {
			if c := k.Card(n); c != "" {
				*l.to = append(*l.to, c)
			}
		}
	}
}

// Sides is what the things worn do to a duel, for the player and for the enemy.
func (s *Save) Sides(k *Kit) (me, foe Side) {
	me.Shards = s.Shards
	for _, e := range s.effects(k) {
		me.add(k, e)
		if e.Opponent != nil {
			foe.add(k, e.Opponent)
		}
	}
	return
}

// Pace is how fast the things worn make the player, as a factor.
func (s *Save) Pace(k *Kit) float64 {
	f := 1.0
	for _, e := range s.effects(k) {
		if e.MoveSpeed > 0 {
			f *= e.MoveSpeed
		}
	}
	return f
}

// Sight tells whether the player sees which colours an enemy plays.
func (s *Save) Sight(k *Kit) bool {
	return slices.ContainsFunc(s.effects(k), func(e *forge.Effect) bool { return e.ColorView })
}

// discount is a factor for prices.
func (s *Save) discount(k *Kit) float64 {
	f := 1.0
	for _, e := range s.effects(k) {
		if e.GoldModifier > 0 {
			f *= e.GoldModifier
		}
	}
	return max(f, .25)
}

func (s *Save) under(kind string, now time.Time) bool {
	return slices.ContainsFunc(s.Magic, func(m Magic) bool { return m.Kind == kind && now.Before(m.Until.Add(grace)) })
}

// Knack is something worn that can be used on the map, or in a dungeon.
type Knack struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Text   string `json:"text"`
	Shards int    `json:"shards"`
}

func (s *Save) Knacks(k *Kit) []Knack {
	out := []Knack{}
	for _, slot := range Slots {
		id := s.worn()[slot]
		if x := s.item(id); x != nil && !x.Broken {
			if d := k.Items[x.Name]; d != nil && (d.UsableOnWorldMap && s.Inside == nil || d.UsableInPoi && s.Inside != nil) && d.CommandOnUse != "" {
				out = append(out, Knack{id, d.Name, d.Description, d.ShardsNeeded})
			}
		}
	}
	return out
}

// Used says what came of using an item.
type Used struct {
	Text    string  `json:"text"`
	Kind    string  `json:"kind,omitempty"`    // magic that lasts
	Seconds float64 `json:"seconds,omitempty"` // and how long
}

// Use does what a worn item can do on the map, which Forge writes as a command.
func (s *Save) Use(d *Data, w *World, k *Kit, id string, now time.Time) (*Used, error) {
	if s.Duel != nil {
		return nil, errors.New("you are in a duel")
	}
	if !slices.ContainsFunc(s.Knacks(k), func(x Knack) bool { return x.ID == id }) {
		return nil, errors.New("you cannot use that now")
	}
	it := k.Items[s.item(id).Name]
	if s.Shards < it.ShardsNeeded {
		return nil, fmt.Errorf("that needs %d shards", it.ShardsNeeded)
	}
	cmd := strings.Fields(it.CommandOnUse)
	num := func(i int) float64 {
		if i >= len(cmd) {
			return 0
		}
		f, _ := strconv.ParseFloat(cmd[i], 64)
		return f
	}
	out := &Used{}
	switch {
	case strings.HasPrefix(it.CommandOnUse, "heal percent"):
		if s.Life >= s.Max {
			return nil, errors.New("you are not hurt")
		}
		n := min(s.Max-s.Life, max(1, int(float64(s.Max)*num(2))))
		s.Life += n
		out.Text = fmt.Sprintf("You gain %d life", n)
	case strings.HasPrefix(it.CommandOnUse, "teleport to poi "):
		to := strings.Trim(strings.TrimPrefix(it.CommandOnUse, "teleport to poi "), `"`)
		x, y, name, ok := w.find(to)
		if !ok {
			return nil, fmt.Errorf("there is no %s in this world", to)
		}
		s.Inside, s.X, s.Y, s.Moved, s.Roam, s.Magic = nil, x, y, now, nil, nil
		s.populate(d, w, rand.New(rand.NewPCG(rand.Uint64(), 6)))
		out.Text = "You are in " + name
	case it.CommandOnUse == "remove enemy nearest":
		best, at := math.Inf(1), -1
		for i, r := range s.Roam {
			if h := math.Hypot(r.X-s.X, r.Y-s.Y); h < best {
				best, at = h, i
			}
		}
		if at < 0 {
			return nil, errors.New("there is no enemy near")
		}
		out.Text = s.Roam[at].Name + " is gone"
		s.Roam = slices.Delete(s.Roam, at, at+1)
	case len(cmd) == 2 && (cmd[0] == "hide" || cmd[0] == "fly" || cmd[0] == "sprint") && num(1) > 0:
		out.Kind, out.Seconds = cmd[0], num(1)
		s.Magic = slices.DeleteFunc(s.Magic, func(m Magic) bool { return m.Kind == cmd[0] })
		s.Magic = append(s.Magic, Magic{cmd[0], now.Add(time.Duration(num(1) * float64(time.Second)))})
		out.Text = map[string]string{"hide": "Nobody can see you", "fly": "You can fly", "sprint": "You run twice as fast"}[cmd[0]] + fmt.Sprintf(" for %g seconds", num(1))
	default:
		return nil, errors.New("that does nothing here yet")
	}
	s.Shards -= it.ShardsNeeded
	return out, nil
}

// find is where a teleport leads: the place with that name in Forge's data, or in a
// generated world the capital of that land.
func (w *World) find(name string) (x, y float64, called string, ok bool) {
	if name == "Spawn" {
		x, y = w.near(w.StartX, w.StartY)
		return x, y, "the place where you set out", true
	}
	land := slices.Index([]string{"", "Plains Capital", "Island Capital", "Swamp Capital", "Mountain Capital", "Forest Capital"}, name)
	for _, p := range w.Places {
		if p.Type == name || p.Type == "" && p.Kind == "capital" && p.Biome == land {
			x, y = w.near((float64(p.X)+.5)*Tile, (float64(p.Y)+1.5)*Tile)
			return x, y, p.Name, true
		}
	}
	return
}

func cost(d *forge.ItemData) int { return cmp.Or(d.Cost, 1000) }

// Repair mends something that cracked. As in Forge it can be done anywhere.
func (s *Save) Repair(k *Kit, id string) error {
	x := s.item(id)
	if x == nil || !x.Broken || k.Items[x.Name] == nil {
		return errors.New("that needs no repair")
	}
	n := cost(k.Items[x.Name]) * 2 / 5
	if s.Gold < n {
		return errors.New("you cannot afford the repair")
	}
	s.Gold -= n
	x.Broken = false
	return nil
}

// crack breaks one of the things worn after a lost duel, and says which.
func (s *Save) crack(k *Kit, intn func(int) int) string {
	var l []*Item
	for _, slot := range frail {
		if x := s.item(s.worn()[slot]); x != nil && !x.Broken {
			l = append(l, x)
		}
	}
	if len(l) == 0 {
		return ""
	}
	x := l[intn(len(l))]
	x.Broken = true
	return x.Name
}

// Works tells whether everything that an item does can be done here.
func (k *Kit) Works(d *forge.ItemData) bool {
	if d.Effect == nil {
		return true
	}
	for _, e := range []*forge.Effect{d.Effect, d.Effect.Opponent} {
		if e == nil {
			continue
		}
		for _, n := range slices.Concat(e.StartBattleWithCard, e.StartBattleWithCardInCommandZone) {
			if k.Card(n) == "" {
				return false
			}
		}
	}
	return true
}

// Good is an item that a town sells.
type Good struct {
	Name  string `json:"name"`
	Price int    `json:"price"`
	Owned bool   `json:"owned,omitempty"`
}

// Goods are the items that a town sells: those that Forge's shops of its land have, a
// few at a time. They change together with the cards.
func (s *Save) Goods(k *Kit, p *Place) (out []Good) {
	h := fnv.New64a()
	fmt.Fprint(h, s.Seed, p.ID, s.Wins/3)
	r := rand.New(rand.NewPCG(h.Sum64(), 7))
	land := []string{"", "White", "Blue", "Black", "Red", "Green"}[p.Biome]
	shops := []string{land + "Equipment"}
	if land != "" {
		shops = append(shops, land+"Items", "Equipment")
	}
	var names []string
	for _, shop := range shops {
		for _, x := range k.Shops[shop] {
			if d := k.Items[x.ItemName]; x.Type == "item" && d != nil && k.Works(d) && !slices.Contains(names, d.Name) {
				names = append(names, d.Name)
			}
		}
	}
	r.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	n := 4
	if p.Kind == "capital" {
		n = 8
	}
	for _, name := range names[:min(n, len(names))] {
		out = append(out, Good{name, int(float64(cost(k.Items[name])) * s.discount(k)), s.has(name)})
	}
	return
}

func (s *Save) BuyItem(k *Kit, p *Place, name string) error {
	l := s.Goods(k, p)
	i := slices.IndexFunc(l, func(g Good) bool { return g.Name == name })
	if i < 0 {
		return errors.New("that is not for sale")
	}
	if l[i].Owned {
		return errors.New("you already have one")
	}
	if s.Gold < l[i].Price {
		return errors.New("you cannot afford that")
	}
	s.Gold -= l[i].Price
	s.Gain(name)
	return nil
}

// loot takes what an enemy has besides gold and cards.
func (s *Save) loot(k *Kit, enemy string, r *Reward) {
	for _, x := range k.Spoils[enemy] {
		if x.Probability > 0 && rand.Float64() >= x.Probability {
			continue
		}
		n := x.Count
		if x.AddMaxCount > 0 {
			n += rand.IntN(x.AddMaxCount + 1)
		}
		s.take(k, x, n, r)
	}
	s.Shards += r.Shards
	s.Max += r.Life
	s.Life += r.Life
}

// take writes down n of a reward that is no card. Items go into the inventory at once.
func (s *Save) take(k *Kit, x forge.Reward, n int, r *Reward) {
	switch x.Type {
	case "shards":
		r.Shards += n
	case "life":
		r.Life += n
	case "item":
		names := x.ItemNames
		if len(names) == 0 {
			names = []string{x.ItemName}
		}
		for range max(n, 1) {
			name := names[rand.IntN(len(names))]
			if d := k.Items[name]; d == nil || d.Unique && s.has(name) {
				continue
			}
			s.Gain(name)
			r.Items = append(r.Items, name)
		}
	}
}

// About is an item as the pages show it.
type About struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Slot   string   `json:"slot,omitempty"`
	Text   string   `json:"text,omitempty"`
	Does   []string `json:"does"`
	Cards  []string `json:"cards,omitempty"` // keys, to show them
	Worn   bool     `json:"worn,omitempty"`
	Broken bool     `json:"broken,omitempty"`
	Repair int      `json:"repair,omitempty"`
	Quest  bool     `json:"quest,omitempty"`
	Lacks  bool     `json:"lacks,omitempty"` // it does not work yet, or not all of it
}

// Inventory describes everything the player has, what is worn first.
func (s *Save) Inventory(k *Kit) []About {
	out := []About{}
	for _, x := range s.Items {
		a := k.About(x.Name)
		a.ID, a.Broken, a.Worn = x.ID, x.Broken, a.Slot != "" && s.worn()[a.Slot] == x.ID
		if d := k.Items[x.Name]; d != nil && x.Broken {
			a.Repair = cost(d) * 2 / 5
		}
		out = append(out, a)
	}
	slices.SortStableFunc(out, func(a, b About) int {
		rank := func(x About) int {
			switch {
			case x.Worn:
				return slices.Index(Slots, x.Slot)
			case x.Slot != "":
				return 10 + slices.Index(Slots, x.Slot)
			}
			return 20
		}
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.Name, b.Name))
	})
	return out
}

// About describes an item by name.
func (k *Kit) About(name string) About {
	a := About{Name: name, Does: []string{}}
	d := k.Items[name]
	if d == nil {
		a.Lacks = true
		return a
	}
	a.Text, a.Quest = d.Description, d.QuestItem && d.EquipmentSlot == ""
	if slices.Contains(Slots, d.EquipmentSlot) {
		a.Slot = d.EquipmentSlot
	}
	a.Lacks = !k.Works(d)
	if d.ShardsNeeded > 0 {
		a.Does = append(a.Does, fmt.Sprintf("Use it on the map for %s", amount(d.ShardsNeeded, "shard")))
	}
	if e := d.Effect; e != nil {
		a.Does = append(a.Does, k.does(e, &a, "You", "your")...)
		if e.Opponent != nil {
			a.Does = append(a.Does, k.does(e.Opponent, &a, "Enemies", "their")...)
		}
	}
	return a
}

func amount(n int, of string) string {
	if n != 1 {
		of += "s"
	}
	return fmt.Sprintf("%d %s", n, of)
}

func (k *Kit) does(e *forge.Effect, a *About, who, whose string) (out []string) {
	say := func(f string, v ...any) { out = append(out, fmt.Sprintf(f, v...)) }
	if n := e.LifeModifier; n > 0 {
		say("%s begin duels with %d more life", who, n)
	} else if n < 0 {
		say("%s begin duels with %d less life", who, -n)
	}
	if n := e.ChangeStartCards; n > 0 {
		say("%s draw %s more for %s opening hand", who, amount(n, "card"), whose)
	} else if n < 0 {
		say("%s draw %s fewer for %s opening hand", who, amount(-n, "card"), whose)
	}
	if e.ExtraManaShards > 0 {
		say("%s begin duels with %s more", who, amount(e.ExtraManaShards, "shard"))
	}
	for i, l := range [][]string{e.StartBattleWithCard, e.StartBattleWithCardInCommandZone} {
		if len(l) == 0 {
			continue
		}
		say("%s begin duels with %s", who, []string{"this on the battlefield", "this in the command zone"}[i])
		for _, n := range l {
			if c := k.Card(n); c != "" {
				a.Cards = append(a.Cards, c)
			}
		}
	}
	if e.MoveSpeed > 0 && e.MoveSpeed != 1 {
		say("%s walk %d%% faster", who, int(math.Round((e.MoveSpeed-1)*100)))
	}
	if e.ColorView {
		say("%s see which colors enemies play", who)
	}
	if e.CardRewardBonus > 0 {
		say("%s win %s more", who, amount(e.CardRewardBonus, "card"))
	}
	if e.GoldModifier > 0 && e.GoldModifier < 1 {
		say("%s pay %d%% less in shops", who, int(math.Round((1-e.GoldModifier)*100)))
	}
	return
}
