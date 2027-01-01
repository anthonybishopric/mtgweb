package adventure

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Inside is where in a dungeon the player is. Their place in the world waits for them.
type Inside struct {
	Place int     `json:"place"` // by its ID
	Map   string  `json:"map"`
	X     float64 `json:"x"` // the middle of their feet, from the north-west
	Y     float64 `json:"y"`
	Slain []int   `json:"slain,omitempty"` // enemies that come back when this floor is entered again
	Awake []int   `json:"awake,omitempty"` // what was woken or opened on this floor
	Talk  *Talk   `json:"talk,omitempty"`  // a dialog that waits for an answer
	Bout  *Bout   `json:"bout,omitempty"`  // an arena
	Fight int     `json:"fight,omitempty"` // an enemy that a dialog has angered
}

// Talk is a place in a dialog.
type Talk struct {
	Thing  int   `json:"thing,omitempty"`
	Defeat bool  `json:"defeat,omitempty"` // it is what comes after a duel
	At     []int `json:"at"`               // the dialog, and then the answers given
	// Of what waits in Save.Says: a part of a quest, or of one of its stages, or an item.
	Quest int    `json:"quest,omitempty"`
	Part  string `json:"part,omitempty"`
	Stage int    `json:"stage,omitempty"` // -1 is the quest itself
	Item  string `json:"item,omitempty"`
	Open  bool   `json:"open,omitempty"` // it was begun
}

// Done is what a player has done on a floor for good.
type Done struct {
	Gone  []int          `json:"gone,omitempty"`
	Flags map[string]int `json:"flags,omitempty"`
}

// Foe is an enemy of a dungeon in a duel.
type Foe struct {
	Thing int    `json:"thing"`
	Name  string `json:"name,omitempty"`
	Arena bool   `json:"arena,omitempty"`
}

func floorKey(place int, name string) string { return strconv.Itoa(place) + "|" + name }

func (s *Save) done() *Done {
	k := floorKey(s.Inside.Place, s.Inside.Map)
	if !s.commonly(s.Inside.Place) {
		return at(&s.Done, k)
	}
	c := s.common()
	if mine := s.Done[k]; mine != nil { // from while they had a quest there
		at(&c.Done, k).add(mine)
		delete(s.Done, k)
	}
	return at(&c.Done, k)
}

func (w *World) place(id int) *Place {
	for i := range w.Places {
		if w.Places[i].ID == id {
			return &w.Places[i]
		}
	}
	return nil
}

// site is what Forge has for a dungeon, castle or town.
func (k *Kit) site(p *Place) (forge.Site, bool) {
	t := p.Type
	if t == "" && p.Kind == "castle" {
		t = colorNames[p.Biome] + " Castle"
	}
	if t == "" && p.town() {
		t = k.town(p)
	}
	x, ok := k.Sites[t]
	return x, ok && x.Map != ""
}

// Look is the name that Forge has for the picture of a place, or "".
func (k *Kit) Look(p *Place) string {
	x, _ := k.site(p)
	return x.Sprite
}

// Enter goes into the town, dungeon or castle that the player is at.
func (s *Save) Enter(w *World, k *Kit) error {
	if s.Duel != nil {
		return errors.New("you are in a duel")
	}
	if s.Inside != nil {
		return nil
	}
	p := s.here(w, k)
	if p == nil {
		return errors.New("there is no way in here")
	}
	x, ok := k.site(p)
	if !ok {
		return errors.New("nobody knows the way in")
	}
	s.Inside, s.Last = &Inside{Place: p.ID}, p.ID+1
	if err := s.arrive(k, x.Map, "", 0); err != nil {
		s.Inside = nil
		return err
	}
	s.Magic = nil
	s.Heal(w)
	s.happen(k, event{kind: "enter"})
	return nil
}

// arrive puts the player on a floor, coming from another one or, with "", from outside.
func (s *Save) arrive(k *Kit, to, from string, target int) error {
	f, err := k.Floor(to)
	if err != nil {
		return errors.New("the way is blocked")
	}
	var at, back, any *forge.Thing
	for _, t := range f.Things {
		switch {
		case t.Kind != "entry" && t.Kind != "portal":
		case target > 0 && t.ID == target:
			at = t
		case t.Spawn && (back == nil || !back.Spawn):
			back = t
		case t.To == from && back == nil:
			back = t
		case any == nil:
			any = t
		}
	}
	if at = cmp.Or(at, back, any); at == nil {
		return errors.New("the way is blocked")
	}
	in := s.Inside
	*in = Inside{Place: in.Place, Map: f.Map}
	// One stands beside the way in, on the side that Forge says.
	x, y := at.X+at.W/2, at.Y
	switch at.Direction {
	case "down":
		y = at.Y + at.H + forge.Unit
	case "right":
		x, y = at.X-forge.Unit/2, at.Y+at.H/2+forge.Unit/2
	case "left":
		x, y = at.X+at.W+forge.Unit/2, at.Y+at.H/2+forge.Unit/2
	}
	in.X, in.Y = s.free(f, x, y)
	s.Moved = time.Now()
	return nil
}

// feet is the ground that somebody stands on.
func feet(x, y float64) forge.Rect { return forge.Rect{X: x - 5, Y: y - 6.4, W: 10, H: 6.4} }

func open(f *forge.Floor, x, y float64) bool {
	r := feet(x, y)
	if r.X < 0 || r.Y < 0 || r.X+r.W > float64(f.W*forge.Unit) || r.Y+r.H > float64(f.H*forge.Unit) {
		return false
	}
	return !slices.ContainsFunc(f.Walls, r.Hits)
}

// free is the closest spot where one can stand without going through a door at once.
func (s *Save) free(f *forge.Floor, x, y float64) (float64, float64) {
	ok := func(x, y float64) bool {
		return open(f, x, y) && !slices.ContainsFunc(f.Things, func(t *forge.Thing) bool {
			return (t.Kind == "entry" || t.Kind == "portal") && !t.NoExit && t.Hits(feet(x, y))
		})
	}
	for r := 0.0; r < 200; r += 2 {
		for a := range 16 {
			px, py := x+r*math.Cos(float64(a)*math.Pi/8), y+r*math.Sin(float64(a)*math.Pi/8)
			if ok(px, py) {
				return px, py
			}
		}
	}
	return x, y
}

// Walk moves the player on a floor, as far as their pace allows.
func (s *Save) Walk(k *Kit, x, y float64, now time.Time) {
	in := s.Inside
	if in == nil || s.Duel != nil || math.IsNaN(x) || math.IsNaN(y) {
		return
	}
	f, err := k.Floor(in.Map)
	if err != nil {
		return
	}
	dt := min(max(now.Sub(s.Moved).Seconds(), 0)+.35, 6)
	s.Moved = now
	pace := s.Pace(k)
	if s.under("sprint", now) {
		pace *= 2
	}
	dist := math.Hypot(x-in.X, y-in.Y)
	if reach := Speed * 1.3 * pace * dt; dist > reach {
		x, y = in.X+(x-in.X)*reach/dist, in.Y+(y-in.Y)*reach/dist
	}
	if open(f, x, y) {
		in.X, in.Y = x, y
	}
	s.Magic = slices.DeleteFunc(s.Magic, func(m Magic) bool { return now.After(m.Until.Add(grace)) })
}

// there tells whether something is still on the floor.
func (s *Save) there(t *forge.Thing) bool {
	return !t.Not[s.rank()] && !slices.Contains(s.done().Gone, t.ID) && !slices.Contains(s.Inside.Slain, t.ID)
}

// asleep tells whether an enemy or a portal still waits for something to wake it.
func (s *Save) asleep(t *forge.Thing) bool {
	return (t.Inactive || t.Closed) != slices.Contains(s.Inside.Awake, t.ID)
}

func (s *Save) thing(f *forge.Floor, id int) *forge.Thing {
	for _, t := range f.Things {
		if t.ID == id && s.there(t) {
			return t
		}
	}
	return nil
}

// Turn is what came of doing something in a dungeon.
type Turn struct {
	Fight  int     `json:"fight,omitempty"` // an enemy to fight now
	Left   bool    `json:"left,omitempty"`  // the player is outside again
	Floor  bool    `json:"floor,omitempty"` // or on another floor
	Reward *Reward `json:"reward,omitempty"`
	Text   string  `json:"text,omitempty"`
	Open   int     `json:"open,omitempty"` // a shop or the like, which has its own page
}

// Touch is what happens when the player walks into something.
func (s *Save) Touch(k *Kit, cards Cards, id int) (*Turn, error) {
	out := &Turn{}
	if s.Inside == nil || s.Duel != nil {
		return nil, errors.New("you are not in a dungeon")
	}
	if s.Inside.Bout != nil {
		return nil, errBout
	}
	if s.Inside.Talk != nil || len(s.Says) > 0 {
		return out, nil
	}
	s.Inside.Fight = 0 // one that never came about
	f, err := k.Floor(s.Inside.Map)
	if err != nil {
		return nil, err
	}
	t := s.thing(f, id)
	if t == nil {
		return out, nil // somebody was quicker, such as an earlier message
	}
	// Enemies walk about in the browser; everything else stays where it is.
	if t.Kind != "enemy" && !s.near(t) {
		return nil, errors.New("that is too far away")
	}
	switch t.Kind {
	case "entry", "portal":
		switch {
		case t.NoExit || t.Kind == "portal" && s.asleep(t):
		case t.To == "":
			s.Leave(k)
			out.Left = true
		default:
			if err := s.arrive(k, t.To, s.Inside.Map, t.Target); err != nil {
				return nil, err
			}
			out.Floor = true
		}
	case "exit":
		s.Leave(k)
		out.Left = true
	case "shop", "Rotating", "inn", "spellsmith", "shardtrader", "arena":
		out.Open = id
	case "quest":
		s.ask(k, t, time.Now())
	case "reward":
		s.done().lose(id)
		out.Reward = &Reward{Won: true}
		s.grant(k, cards, t.Reward, out.Reward)
	case "dialog":
		s.talk(k, cards, t, false, out)
	case "enemy":
		if s.asleep(t) {
			break
		}
		if !slices.ContainsFunc(t.Talk, func(d forge.Dialog) bool { return s.holds(f, d.Condition) }) {
			s.Inside.Fight = id
		} else {
			s.talk(k, cards, t, false, out)
		}
	}
	if s.Inside != nil {
		out.Fight = s.Inside.Fight
	}
	s.settle(k)
	return out, nil
}

// Leave goes back to the world.
func (s *Save) Leave(k *Kit) {
	s.happen(k, event{kind: "leave"})
	s.Inside, s.Moved = nil, time.Now()
}

func (t *Talk) of(x *forge.Thing) []forge.Dialog {
	if t.Defeat {
		return x.Defeat
	}
	return x.Talk
}

// talk begins what something has to say. Each dialog whose conditions hold does what it
// does, and the last one with a text is shown.
func (s *Save) talk(k *Kit, cards Cards, t *forge.Thing, defeat bool, out *Turn) {
	f, err := k.Floor(s.Inside.Map)
	if err != nil {
		return
	}
	l := (&Talk{Defeat: defeat}).of(t)
	for i := range l {
		if s.holds(f, l[i].Condition) {
			s.show(k, cards, f, t, &l[i], Talk{Thing: t.ID, Defeat: defeat, At: []int{i}}, out)
		}
	}
}

func (s *Save) show(k *Kit, cards Cards, f *forge.Floor, t *forge.Thing, d *forge.Dialog, at Talk, out *Turn) {
	for i := range d.Action {
		s.act(k, cards, f, t, &d.Action[i], out)
	}
	s.Inside.Talk = nil
	if d.Text != "" && s.Inside.Fight == 0 {
		s.Inside.Talk = &at
	}
}

// line finds where a talk is.
func (s *Save) line(k *Kit) (f *forge.Floor, t *forge.Thing, d *forge.Dialog) {
	if s.Inside != nil {
		var err error
		if f, err = k.Floor(s.Inside.Map); err != nil {
			return nil, nil, nil
		}
	}
	at := func(l []forge.Dialog, way []int) *forge.Dialog {
		var d *forge.Dialog
		for _, n := range way {
			if n < 0 || n >= len(l) {
				return nil
			}
			d, l = &l[n], l[n].Options
		}
		return d
	}
	if s.Inside == nil || s.Inside.Talk == nil {
		if len(s.Says) > 0 && s.Says[0].Open {
			if r := s.root(k, s.Says[0]); r != nil {
				d = at([]forge.Dialog{*r}, s.Says[0].At)
			}
		}
		return f, nil, d
	}
	// What has just gone may still be saying something.
	i := slices.IndexFunc(f.Things, func(t *forge.Thing) bool { return t.ID == s.Inside.Talk.Thing })
	if i < 0 {
		return nil, nil, nil
	}
	t = f.Things[i]
	return f, t, at(s.Inside.Talk.of(t), s.Inside.Talk.At)
}

// Answer gives one of the answers of the dialog that is shown, or with -1 ends one that has none.
func (s *Save) Answer(k *Kit, cards Cards, n int) (*Turn, error) {
	out := &Turn{}
	f, t, d := s.line(k)
	if d == nil {
		s.end()
		return out, nil
	}
	if n == -1 && len(s.answers(f, d)) == 0 {
		s.end()
		return out, nil
	}
	if n < 0 || n >= len(d.Options) || d.Options[n].IsDisabled || !s.holds(f, d.Options[n].Condition) {
		return nil, errors.New("that is no answer")
	}
	if s.Inside != nil {
		s.Inside.Fight = 0
	}
	if t != nil {
		at := *s.Inside.Talk
		at.At = append(slices.Clone(at.At), n)
		s.show(k, cards, f, t, &d.Options[n], at, out)
	} else {
		say := s.Says[0]
		for i := range d.Options[n].Action {
			s.act(k, cards, f, nil, &d.Options[n].Action[i], out)
		}
		if say.At = append(say.At, n); d.Options[n].Text == "" {
			s.hush()
		}
	}
	if s.Inside != nil {
		out.Fight = s.Inside.Fight
	}
	s.settle(k)
	return out, nil
}

// end stops the talk that is on.
func (s *Save) end() {
	if s.Inside != nil && s.Inside.Talk != nil {
		s.Inside.Talk = nil
	} else {
		s.hush()
	}
}

func (s *Save) answers(f *forge.Floor, d *forge.Dialog) (out []Option) {
	for i, o := range d.Options {
		if s.holds(f, o.Condition) {
			out = append(out, Option{i, s.say(o.Name), o.IsDisabled})
		}
	}
	return
}

// say fills in what Forge leaves open in its texts.
func (s *Save) say(t string) string {
	return strings.TrimSpace(strings.NewReplacer("{var=player_name}", cmp.Or(s.Name, "traveler"), "{var=player_race}", s.people()).Replace(t))
}

func compare(a int, op string, b int) bool {
	switch strings.TrimSpace(op) {
	case ">=", "":
		return a >= b
	case ">":
		return a > b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case "=", "==":
		return a == b
	case "!=", "<>":
		return a != b
	}
	return false
}

// holds tests the conditions of a dialog, all of which have to be met.
func (s *Save) holds(f *forge.Floor, l []forge.Condition) bool {
	for _, c := range l {
		test := func(asked, is bool) bool { return !asked || is != c.Not }
		// A flag that was never set meets no comparison, not even turned around.
		flag := func(q *forge.Flag, in map[string]int) bool {
			if q == nil {
				return true
			}
			n, ok := in[q.Key]
			return ok && compare(n, q.Op, q.Val) != c.Not
		}
		var here map[string]int
		if s.Inside != nil {
			here = s.done().Flags
		}
		_, map_ := here[c.CheckMapFlag]
		_, quest := s.Flags[c.CheckQuestFlag]
		if !(test(c.Item != "", s.has(c.Item)) && test(c.HasGold != 0, s.Gold >= c.HasGold) && test(c.HasShards != 0, s.Shards >= c.HasShards) &&
			test(c.HasLife != 0, s.Life > c.HasLife) && test(c.HasBlessing != "", s.Blessing != nil && s.Blessing.Name == c.HasBlessing) &&
			test(c.ActorID != 0, f != nil && s.thing(f, c.ActorID) != nil) && test(c.CheckMapFlag != "", map_) &&
			test(c.CheckQuestFlag+c.CheckCharacterFlag != "", quest) && test(c.ColorIdentity != "", true) &&
			(c.HasMapReputation == nil || s.Fame[s.last()] > *c.HasMapReputation != c.Not) &&
			flag(c.GetMapFlag, here) && flag(c.GetQuestFlag, s.Flags) && flag(c.GetCharacterFlag, s.Flags)) {
			return false
		}
	}
	return true
}

// act does what a dialog says. t is whose it is, or nil if it is about a quest or an item.
func (s *Save) act(k *Kit, cards Cards, f *forge.Floor, t *forge.Thing, a *forge.Action, out *Turn) {
	own := func(id int) int {
		if id < 0 && t != nil {
			return t.ID
		}
		return id
	}
	if a.RemoveItem != "" {
		if i := slices.IndexFunc(s.Items, func(x Item) bool { return x.Name == a.RemoveItem }); i >= 0 {
			s.Items = slices.Delete(s.Items, i, i+1)
		}
	}
	gain := func(r []forge.Reward) {
		if out.Reward == nil {
			out.Reward = &Reward{Won: true}
		}
		s.grant(k, cards, r, out.Reward)
	}
	if a.AddItem != "" {
		gain([]forge.Reward{{Type: "item", Count: 1, ItemName: a.AddItem}})
	}
	if a.AddLife != 0 {
		s.Life = max(1, min(s.Life+a.AddLife, s.Max))
	}
	s.Gold, s.Shards = max(0, s.Gold+a.AddGold), max(0, s.Shards+a.AddShards)
	if a.GrantRewards != nil {
		gain(a.GrantRewards)
	}
	if l := a.GrantRewardsChoice; len(l) > 0 {
		gain(l[:1])
	}
	if id := own(a.DeleteMapObject); s.Inside != nil && a.DeleteMapObject != 0 && !slices.Contains(s.done().Gone, id) {
		s.done().lose(id)
	}
	if id := own(a.ActivateMapObject); s.Inside != nil && a.ActivateMapObject != 0 {
		if i := slices.Index(s.Inside.Awake, id); i < 0 {
			s.Inside.Awake = append(s.Inside.Awake, id)
		} else if x := s.thing(f, id); x != nil && x.Kind == "portal" { // the same again closes it
			s.Inside.Awake = slices.Delete(s.Inside.Awake, i, i+1)
		}
	}
	if s.Inside != nil && a.BattleWithActorID != 0 {
		if x := s.thing(f, own(a.BattleWithActorID)); x != nil && x.Kind == "enemy" {
			s.Inside.Fight = x.ID
		}
	}
	if a.GiveBlessing != nil {
		s.Blessing = a.GiveBlessing
	}
	set := func(in *map[string]int, q *forge.Flag, more string, zero bool) {
		if *in == nil {
			*in = map[string]int{}
		}
		if q != nil && q.Key != "" {
			if (*in)[q.Key] = q.Val; q.Val == 0 && !zero {
				delete(*in, q.Key)
			}
		}
		if more != "" {
			(*in)[more]++
		}
	}
	if s.Inside != nil {
		set(&s.done().Flags, a.SetMapFlag, a.AdvanceMapFlag, true)
	}
	set(&s.Flags, a.SetQuestFlag, a.AdvanceQuestFlag, false)
	set(&s.Flags, a.SetCharacterFlag, a.AdvanceCharacterFlag, false)
	var q *Quest // whose words these are
	if t == nil && len(s.Says) > 0 {
		q = s.quest(s.Says[0].Quest)
	}
	if a.AddMapReputation != 0 {
		s.gainFame(k, q, a.POIReference, a.AddMapReputation)
	}
	if id, _ := strconv.Atoi(strings.Trim(fmt.Sprint(a.IssueQuest), " ")); id > 0 {
		if q != nil && q.State == offered && q.ID == id {
			s.accept(k, q)
		} else {
			s.Give(k, id)
		}
	}
}

// pool is every card that a reward can be.
func (k *Kit) pool(cards Cards, x forge.Reward) (out []string) {
	if x.CardName != "" {
		if c := k.Card(x.CardName); c != "" && cards.Rarity(c) != "" {
			out = append(out, c)
		}
		return
	}
	if x.Type != "Union" {
		return cards.Find(x)
	}
	for _, u := range x.CardUnion {
		u.Type = ""
		out = append(out, k.pool(cards, u)...)
	}
	return
}

// grant gives rewards, and writes them down in r.
func (s *Save) grant(k *Kit, cards Cards, l []forge.Reward, r *Reward) {
	for _, x := range l {
		if x.Probability > 0 && rand.Float64() >= x.Probability {
			continue
		}
		n := x.Count
		if x.AddMaxCount > 0 {
			n += s.extra(x.AddMaxCount)
		}
		take := func(from []string) {
			for range min(n, 60) {
				if len(from) > 0 {
					r.Cards = append(r.Cards, from[rand.IntN(len(from))])
				}
			}
		}
		switch x.Type {
		case "gold":
			r.Gold += n
			s.Gold += n
		case "card", "randomCard", "":
			take(k.pool(cards, x))
		case "Union":
			take(k.pool(cards, x))
		case "cardPackShop": // a booster, which is opened at once
			for range max(n, 1) {
				for _, p := range []struct {
					n    int
					rare []string
				}{{10, []string{"Common"}}, {3, []string{"Uncommon"}}, {1, []string{"Rare", "Mythic Rare"}}} {
					n = p.n
					take(cards.Find(forge.Reward{Editions: x.Editions, Colors: x.Colors, Rarity: p.rare}))
				}
			}
		case "shards", "life", "item":
			var got Reward
			s.take(k, x, n, &got)
			s.Shards, s.Max, s.Life = s.Shards+got.Shards, s.Max+got.Life, s.Life+got.Life
			r.Shards, r.Life, r.Items = r.Shards+got.Shards, r.Life+got.Life, append(r.Items, got.Items...)
		}
	}
	for _, c := range r.Cards[r.kept:] {
		s.Cards[c]++
	}
	r.kept = len(r.Cards)
}

// Opponent says who an enemy of this floor is in a duel, and what their effects do to both sides.
func (s *Save) Opponent(d *Data, w *World, k *Kit, id int) (name string, e Enemy, me, foe Side, err error) {
	if s.Duel != nil || s.Inside == nil {
		return "", e, me, foe, errors.New("there is nobody to fight")
	}
	if err := s.Ready(k); err != nil {
		s.Inside.Fight = 0
		return "", e, me, foe, err
	}
	f, err := k.Floor(s.Inside.Map)
	if err != nil {
		return
	}
	if b := s.Inside.Bout; b != nil && b.Thing == id && len(b.Field) > 0 {
		name = b.Field[len(b.Field)-1]
		me, foe = s.Sides(k)
		return name, d.Enemies[name], me, foe, nil
	}
	t := s.thing(f, id)
	if t == nil || t.Kind != "enemy" || s.Inside.Fight != id {
		return "", e, me, foe, errors.New("there is nobody to fight")
	}
	name, e = s.folk(d, w, t)
	if l := d.Decks[t.Deck]; l != nil {
		e.Deck = l
	}
	me, foe = s.Sides(k)
	// These are written for the enemies, so what they do to an opponent they do to the player.
	for _, x := range []*forge.Effect{f.Effect, t.Effect} {
		if x == nil || x == f.Effect && t.NoFloorEffect {
			continue
		}
		foe.add(k, x)
		if x.Opponent != nil {
			me.add(k, x.Opponent)
		}
	}
	return
}

// folk is who an enemy is. Forge has names for some that it does not know itself, and
// takes anybody of that land.
func (s *Save) folk(d *Data, w *World, t *forge.Thing) (string, Enemy) {
	name := t.Enemy
	e, ok := d.Enemies[name]
	if !ok {
		b := 0
		if p := w.place(s.Inside.Place); p != nil {
			b = p.Biome
		}
		l := d.Biomes[b].Enemies
		name = l[(t.ID*31+len(t.Enemy))%len(l)]
		e = d.Enemies[name]
	}
	e.Name = cmp.Or(t.Name, e.Name)
	return name, e
}

// boss tells whether an enemy rules a land, or is one that Forge calls a boss and that stays beaten.
func (d *Data) rules(name string) bool {
	return slices.ContainsFunc(d.Biomes, func(b Biome) bool { return b.Boss != "" && b.Boss == name })
}

// beat is what a won duel does in a dungeon.
func (s *Save) beat(d *Data, k *Kit, cards Cards, foe *Foe, r *Reward) {
	in := s.Inside
	if in == nil {
		return
	}
	in.Fight = 0
	f, err := k.Floor(in.Map)
	if err != nil {
		return
	}
	t := s.thing(f, foe.Thing)
	if t == nil {
		return
	}
	s.grant(k, cards, t.Reward, r)
	defer func() {
		s.happen(k, event{kind: "duel", won: true, enemy: t.Enemy, clear: !slices.ContainsFunc(f.Things, func(x *forge.Thing) bool {
			return x.Kind == "enemy" && x.ID != t.ID && x.Defeat == nil && !x.Optional && s.there(x)
		})})
	}()
	if t.Defeat != nil { // that decides what becomes of them
		out := &Turn{Reward: r}
		s.talk(k, cards, t, true, out)
		return
	}
	if f.Respawn && !d.rules(t.Enemy) {
		in.Slain = append(in.Slain, t.ID)
	} else {
		s.done().lose(t.ID)
	}
}

// Option is an answer that can be given.
type Option struct {
	N    int    `json:"n"`
	Text string `json:"text"`
	Off  bool   `json:"off,omitempty"`
}

// Sight of a floor, as the pages need it.
type (
	Scene struct {
		Map     string   `json:"map"`
		Name    string   `json:"name"`
		W       int      `json:"w"`
		H       int      `json:"h"`
		Tiles   [][6]any `json:"tiles,omitempty"`  // picture, number in it, and the average color
		Layers  [][]byte `json:"layers,omitempty"` // two bytes for each cell, the lower first; see forge.Flipped
		Walls   [][4]int `json:"walls,omitempty"`  // in tenths of a unit
		Things  []Actor  `json:"things"`
		Talk    *Speech  `json:"talk,omitempty"`
		Fight   int      `json:"fight,omitempty"`
		Effects []string `json:"effects,omitempty"`
		Town    bool     `json:"town,omitempty"`
	}
	Speech struct {
		Who     string   `json:"who,omitempty"`
		Text    string   `json:"text"`
		Options []Option `json:"options"`
	}
	Actor struct {
		ID     int          `json:"id"`
		Kind   string       `json:"kind"`
		X      float64      `json:"x"`
		Y      float64      `json:"y"`
		W      float64      `json:"w"`
		H      float64      `json:"h"`
		Hidden bool         `json:"hidden,omitempty"`
		Name   string       `json:"name,omitempty"`
		Sheet  string       `json:"sheet,omitempty"`
		Color  string       `json:"color,omitempty"`
		Speed  float64      `json:"speed,omitempty"`
		Threat float64      `json:"threat,omitempty"`
		Pursue float64      `json:"pursue,omitempty"`
		Fly    bool         `json:"fly,omitempty"`
		Still  bool         `json:"still,omitempty"` // asleep or closed
		Boss   bool         `json:"boss,omitempty"`
		Way    [][3]float64 `json:"way,omitempty"`
		Out    bool         `json:"out,omitempty"`  // it leads outside
		Goes   string       `json:"goes,omitempty"` // which way somebody walks through it: up, left or right, else down
		Sign   *[2]float64  `json:"sign,omitempty"`
	}
)

// Scene is the floor the player is on. all adds what never changes.
func (s *Save) Scene(d *Data, w *World, k *Kit, all bool) (*Scene, error) {
	if s.Inside == nil {
		return nil, errors.New("you are not in a dungeon")
	}
	f, err := k.Floor(s.Inside.Map)
	if err != nil {
		return nil, err
	}
	c := &Scene{Map: f.Map, W: f.W, H: f.H, Things: []Actor{}, Fight: s.Inside.Fight}
	if p := w.place(s.Inside.Place); p != nil {
		c.Name, c.Town = p.Name, p.town()
	}
	if all {
		for _, t := range f.Tiles {
			c.Tiles = append(c.Tiles, [6]any{t.Picture, t.N, t.Tint[0], t.Tint[1], t.Tint[2], t.Tint[3]})
		}
		for _, l := range f.Layers {
			b := make([]byte, 0, 2*len(l))
			for _, n := range l {
				b = binary.LittleEndian.AppendUint16(b, n)
			}
			c.Layers = append(c.Layers, b)
		}
		for _, r := range f.Walls {
			c.Walls = append(c.Walls, [4]int{int(math.Round(r.X * 10)), int(math.Round(r.Y * 10)), int(math.Round(r.W * 10)), int(math.Round(r.H * 10))})
		}
		if f.Effect != nil {
			var a About
			c.Effects = k.does(f.Effect, &a, "Enemies here", "their")
			if f.Effect.Opponent != nil {
				c.Effects = append(c.Effects, k.does(f.Effect.Opponent, &a, "You", "your")...)
			}
		}
	}
	trades := s.Trades(k, f)
	c.Talk = s.Speech(d, w, k)
	for _, t := range f.Things {
		if !s.there(t) {
			continue
		}
		a := Actor{ID: t.ID, Kind: t.Kind, X: t.X, Y: t.Y, W: t.W, H: t.H, Hidden: t.Hidden}
		switch t.Kind {
		case "enemy":
			_, e := s.folk(d, w, t)
			a.Name, a.Sheet, a.Color, a.Fly = e.Name, e.Sprite, e.Colors, e.Flying
			a.Speed, a.Threat, a.Pursue, a.Still = max(e.Speed+t.Speed, 0), t.Threat, max(t.Pursue, t.Threat), s.asleep(t)
			a.Boss = d.rules(t.Enemy)
			for _, p := range t.Way {
				a.Way = append(a.Way, [3]float64{p.X, p.Y, p.Wait})
			}
		case "portal":
			a.Still = s.asleep(t)
			a.Out = t.To == ""
		case "entry":
			if t.NoExit {
				continue
			}
			a.Out, a.Goes = t.To == "", t.Goes()
		case "reward":
			a.Name = "card"
			if len(t.Reward) > 0 {
				a.Name = cmp.Or(t.Reward[0].Type, "card")
			}
		case "shop", "Rotating":
			x, ok := trades[t.ID]
			if !ok {
				continue
			}
			a.Kind, a.Name = "shop", x.Shop.Title()
		case "quest":
			a.Name = "Quests"
		case "arena", "inn", "spellsmith", "shardtrader":
			a.Name, a.Still = services[t.Kind], t.Kind == "arena" && t.Arena == nil
		case "dialog":
			a.Name = t.Sprite
		}
		a.Sign = t.Sign
		c.Things = append(c.Things, a)
	}
	return c, nil
}

// Speech is what somebody says to the player now, or nil.
func (s *Save) Speech(d *Data, w *World, k *Kit) *Speech {
	f, t, l := s.line(k)
	if l == nil {
		return nil
	}
	out := &Speech{Text: s.say(l.Text), Options: s.answers(f, l)}
	if t != nil && t.Kind == "enemy" && !t.Hidden {
		_, e := s.folk(d, w, t)
		out.Who = e.Name
	}
	if t == nil {
		q := s.quest(s.Says[0].Quest)
		out.Text = s.fill(k, q, out.Text)
		for i := range out.Options {
			out.Options[i].Text = s.fill(k, q, out.Options[i].Text)
		}
		out.Who = s.Says[0].Item
		if q != nil && k.Quests[q.ID] != nil && s.Says[0].Part != "busy" {
			out.Who = s.fill(k, q, k.Quests[q.ID].Name)
		}
	}
	if len(out.Options) == 0 {
		out.Options = []Option{{N: -1, Text: "Continue"}}
	}
	return out
}

// CatchUp takes over what was done in the dungeons of a saved game of Forge, by the number
// of each place and the map.
func (s *Save) CatchUp(d *Data, k *Kit, done map[int]map[string]forge.Done) {
	for place, floors := range done {
		for name, x := range floors {
			f, err := k.Floor(name)
			if err != nil {
				continue // a map that this Forge no longer has
			}
			if x.Fame != 0 {
				if s.Fame == nil {
					s.Fame = map[int]int{}
				}
				s.Fame[place] = x.Fame
			}
			if s.Done == nil {
				s.Done = map[string]*Done{}
			}
			s.Done[floorKey(place, name)] = &Done{x.Gone, x.Flags}
			for _, t := range f.Things {
				if t.Kind == "enemy" && d.rules(t.Enemy) && slices.Contains(x.Gone, t.ID) && !slices.Contains(s.Beaten, t.Enemy) {
					s.Beaten = append(s.Beaten, t.Enemy)
				}
			}
		}
	}
}
