package engine

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Grant is an ability an object has that is not printed on it. K is "A", "T",
// "S" or "R" for one ability of Def, or "K" for everything Def has, which is how
// keywords such as exalted are granted.
type Grant struct {
	K   string `json:"k"`
	Def string `json:"d"`
	Key string `json:"n,omitempty"`
}

// Chars is what a card is right now, after every continuous effect. Its
// abilities are those of Def, unless NoAbil, and those in Extra.
type Chars struct {
	P      int      `json:"p"`
	T      int      `json:"t"`
	BP     int      `json:"bp,omitempty"` // power before counters and what adds to it
	BT     int      `json:"bt,omitempty"`
	Types  []string `json:"types,omitempty"`
	Colors uint8    `json:"col,omitempty"`
	KW     KW       `json:"kw,omitempty"`
	Never  KW       `json:"-"` // keywords it can't have, whatever would give them
	swaps  int      // how often power and toughness are switched
	Text   []string `json:"text,omitempty"` // protection, landwalk
	Def    string   `json:"def,omitempty"`
	Name   string   `json:"name,omitempty"` // in place of its own
	Extra  []Grant  `json:"extra,omitempty"`
	NoAbil bool     `json:"noabil,omitempty"`
	Lost   string   `json:"lost,omitempty"` // a triggered ability that a copy lacks
}

func (c *Chars) Is(t string) bool {
	if slices.Contains(c.Types, t) {
		return true
	}
	return c.KW&Changeling != 0 && creatureType(t)
}

func (c *Chars) Has(k KW) bool { return c.KW&k != 0 }

func collect[T any](g *Game, c *Chars, kind string, all func(*CardDef) []T, get func(*CardDef, string) T) []T {
	var out []T
	if !c.NoAbil {
		out = all(g.DB.Get(c.Def))
	}
	if len(c.Extra) == 0 {
		return out
	}
	out = slices.Clip(out)
	for _, e := range c.Extra {
		if e.K == kind {
			out = append(out, get(g.DB.Get(e.Def), e.Key))
		} else if e.K == "K" {
			out = append(out, all(g.DB.Get(e.Def))...)
		}
	}
	return out
}

// Abils lists the activated abilities an object has now.
func (g *Game) Abils(c *Chars) []*Ability {
	return collect(g, c, "A", func(d *CardDef) []*Ability { return d.Abils }, (*CardDef).Ability)
}
func (g *Game) triggers(c *Chars) []*Trigger {
	ts := collect(g, c, "T", func(d *CardDef) []*Trigger { return d.Triggers }, (*CardDef).trigger)
	if c.Lost != "" {
		ts = slices.DeleteFunc(slices.Clone(ts), func(t *Trigger) bool { return t.Def.Key+"|"+t.Key == c.Lost })
	}
	return ts
}
func (g *Game) statics(c *Chars) []*Static {
	return collect(g, c, "S", func(d *CardDef) []*Static { return d.Statics }, (*CardDef).static)
}
func (g *Game) repls(c *Chars) []*Repl {
	return collect(g, c, "R", func(d *CardDef) []*Repl { return d.Replace }, (*CardDef).repl)
}

var basicTypes = []string{"Plains", "Island", "Swamp", "Mountain", "Forest"}

var artifactTypes = strings.Fields(`Attraction Blood Bobblehead Book Clue Communicator Equipment Food Fortification Gold Heartwood Incubator Infinity Junk Lander Map Mutagen
	Powerstone Spacecraft Stone Treasure Vehicle Vibranium`)

var notCreatureTypes = map[string]bool{}
var walkerTypes = map[string]bool{} // those of planeswalkers

// These are the types that a creature of every creature type does not have: every other type in Forge's TypeLists.txt.
func init() {
	for _, t := range strings.Fields(`Creature Artifact Enchantment Land Instant Sorcery Planeswalker Battle Dungeon Legendary Basic Snow World Kindred Tribal Token Permanent Card Outlaw Party
		Plains Island Swamp Mountain Forest
		Cave Desert Gate Lair Locus Mine Planet Power-Plant Sphere Tower Town Urza's
		Adventure Arcane Chorus Lesson Omen Trap Vengeance
		Aura Background Cartouche Case Class Curse Plan Role Room Rune Saga Shrine Shard
		Siege
		Undercity`) {
		notCreatureTypes[t] = true
	}
	for _, t := range strings.Fields(`Ajani Aminatou Angrath Arlinn Arzakon Ashiok Bahamut Basri Bolas Calix Chandra Comet Dack Dakkon Daretti Davriel Dellian Dihada Domri Dovin
		Dyfed Ellywick Elminster Elspeth Estrid Feroz Freyalise Garruk Gideon Greensleeves Grist Guff Huatli Jace Jared Jaya Jeska Kaito Karn
		Kasmina Kaya Kiora Koth Liliana Lolth Lukka Minsc Mordenkainen Nahiri Narset Niko Nissa Nixilis Oko Quintorius Ral Rowan Saheeli Samut
		Sarkhan Serra Sifa Sivitri Sorin Szat Tamiyo Tasha Teferi Teyo Tezzeret Thomil Tibalt Tyvar Ugin Urza Venser Vivien Vraska Vronos Will
		Windgrace Worzel Wrenn Xenagos Yanggu Yanling Zariel`) {
		notCreatureTypes[t], walkerTypes[t] = true, true
	}
	for _, t := range artifactTypes {
		notCreatureTypes[t] = true
	}
}

func creatureType(t string) bool {
	return !notCreatureTypes[t] && t != "" && t[0] >= 'A' && t[0] <= 'Z'
}

func (d *CardDef) baseChars() Chars {
	c := Chars{Types: d.Types, Colors: d.Colors, Def: d.Key}
	c.P, _ = strconv.Atoi(d.P)
	c.T, _ = strconv.Atoi(d.T)
	c.BP, c.BT = c.P, c.T
	for _, k := range d.Keywords {
		if b, ok := parseKW(k); ok {
			c.KW |= b
		} else if isTextKeyword(k) {
			c.Text = append(c.Text, k)
		}
	}
	if c.KW&Devoid != 0 {
		c.Colors = 0
	}
	return c
}

// defKey is the definition a card currently has: what it copies, or its face that is up.
func (g *Game) defKey(id int) string {
	c := &g.S.Cards[id]
	if c.As != "" {
		return c.As
	}
	if c.Side == 1 && c.Def != "" {
		return c.Def + "//2"
	}
	return c.Def
}

func (g *Game) def(id int) *CardDef { return g.DB.Get(g.defKey(id)) }

// Def is the definition a card currently has.
func (g *Game) Def(id int) *CardDef { return g.def(id) }

// touch forgets the computed characteristics. Every change to the state that a
// continuous effect could depend on calls it.
func (g *Game) touch() { g.fresh = false }

// Chars returns a card's current characteristics.
func (g *Game) Chars(id int) *Chars {
	if !g.fresh {
		g.recompute()
	}
	if g.S.Cards[id].Zone != Battlefield {
		if d := g.def(id); len(d.sizes) > 0 && !g.sized[id] {
			if id >= len(g.ch) { // made since
				g.recompute()
			}
			g.size(id, d)
		} else if !g.off[id] {
			return d.elsewhere()
		}
	}
	return &g.ch[id]
}

// size works out the power and toughness of a card whose own ability defines
// them, which it has in every zone (rule 604.3).
func (g *Game) size(id int, d *CardDef) {
	if g.sized == nil {
		g.sized = map[int]bool{}
	}
	g.sized[id] = true // first, as what it counts may look at it
	g.alter(id)
	for _, s := range d.sizes {
		l := live{s, rctx{src: g.ref(id), you: g.S.Cards[id].Ctrl, def: s.Def}, 0, id}
		if !g.staticOn(&l.rc, s.P) {
			continue
		}
		if v, ok := s.P["SetPower"]; ok {
			n := g.amountFor(&l, v, id)
			g.ch[id].P, g.ch[id].BP = n, n
		}
		if v, ok := s.P["SetToughness"]; ok {
			n := g.amountFor(&l, v, id)
			g.ch[id].T, g.ch[id].BT = n, n
		}
	}
}

// awayChars is what "as long as this isn't on the battlefield" makes of a card,
// or an ability that gives it more types wherever it is.
func (d *CardDef) awayChars() *Chars {
	for _, s := range d.Statics {
		if s.P.is("CharacteristicDefining") && !s.P.has("IsPresent") && !s.P.has("Condition") && !strings.Contains(s.P["AddType"], "Type") {
			c := d.base
			if c.Types = union(c.Types, names(s.P["AddType"])); s.P.is("AddAllCreatureTypes") {
				c.KW |= Changeling
			}
			if s.P.has("AddType") || c.KW != d.base.KW {
				return &c
			}
		}
		if s.P["ExcludeZone"] != "Battlefield" {
			continue
		}
		c := d.base
		c.Types = union(c.Types, names(s.P["AddType"]))
		c.P, _ = strconv.Atoi(s.P["SetPower"])
		c.T, _ = strconv.Atoi(s.P["SetToughness"])
		c.BP, c.BT = c.P, c.T
		return &c
	}
	return nil
}

// elsewhere is what a card is like off the battlefield, before anything changes it.
func (d *CardDef) elsewhere() *Chars {
	if d.away != nil {
		return d.away
	}
	return &d.base
}

// change gives the characteristics of a card to be altered. Those of a card off
// the battlefield start being kept the first time anything alters them.
func (g *Game) alter(id int) *Chars {
	if g.S.Cards[id].Zone != Battlefield && !g.off[id] {
		if g.off == nil {
			g.off = map[int]bool{}
		}
		g.off[id], g.ch[id] = true, *g.def(id).elsewhere()
	}
	return &g.ch[id]
}

// charsLast is Chars, or the last known ones if the card has left the battlefield since r was made.
func (g *Game) charsLast(r Ref) *Chars {
	if l := g.lastOf(r); l != nil {
		return &l.Chars
	}
	return g.Chars(r.I)
}

func (g *Game) ctrlLast(r Ref) int {
	if l := g.lastOf(r); l != nil {
		return l.Ctrl
	}
	return g.S.Cards[r.I].Ctrl
}

// live is a static ability that is working now, and the context it is read in.
type live struct {
	*Static
	rc  rctx
	ts  int
	src int // the permanent it is on, or -1 for a lasting effect
}

// change is one continuous effect, from either a static ability or a resolved one.
type change struct {
	ts    int
	e     *Effect
	l     *live
	hit   []int
	ready bool
}

func (g *Game) lastingCtx(l *Lasting) rctx {
	return rctx{src: l.Item.Src, you: l.Item.Ctrl, it: &l.Item, def: g.DB.Get(l.Item.Def), own: l.Item.Own}
}

// byAbility finds the conditions that look at what abilities something has.
var byAbility = regexp.MustCompile(`[.+]with(out)?[A-Z]`)

// recompute applies continuous effects in layer order: copies, types, colours,
// abilities, then power and toughness (characteristic-defining, set, modify and
// counters). Dependencies between effects are only worked out for types; in the
// other layers, timestamps decide. Control is not a layer here: see control.
func (g *Game) recompute() {
	s := g.S
	if len(g.ch) < len(s.Cards) {
		g.ch = make([]Chars, len(s.Cards)+8)
	}
	g.fresh = true // so that filters used below read the partial result
	g.live = g.live[:0]
	clear(g.off)
	clear(g.sized)
	defer func() { clear(g.sized) }() // what was asked for underway may have come too early
	for _, id := range s.Field {
		c := &s.Cards[id]
		d := g.def(id)
		g.ch[id] = d.base
		if c.Mark != "" || d.Is("Room") {
			g.applyMarks(id)
		}
		for _, x := range d.Statics {
			if g.ch[id].NoAbil {
				break
			}
			if zoneIn(x.P.or("EffectZone", "Battlefield"), Battlefield) && !x.P.has("ExcludeZone") {
				g.live = append(g.live, live{x, rctx{src: g.ref(id), you: c.Ctrl, def: x.Def}, c.TS, id})
			}
		}
	}
	for p := range s.Players {
		for _, in := range [][]int{s.Players[p].Grave, s.Players[p].Exile, s.Players[p].Hand, s.Players[p].Command} {
			for _, id := range in {
				for _, x := range g.def(id).Statics {
					if z := x.P["EffectZone"]; z != "" && z != "All" && zoneIn(z, s.Cards[id].Zone) || z == "" && x.P.is("CharacteristicDefining") && (x.P.has("SetColor") || x.P["AddKeyword"] == "Flash") {
						g.live = append(g.live, live{x, rctx{src: g.ref(id), you: p, def: x.Def}, 0, id})
					}
				}
			}
		}
	}
	for id := range s.Cards {
		if c := &s.Cards[id]; c.Zone == StackZone {
			for _, x := range g.def(id).Statics {
				if offField(x, StackZone) && (x.Mode == "Continuous" || x.Mode == "RaiseCost" && x.P.has("ValidTarget")) {
					g.live = append(g.live, live{x, rctx{src: g.ref(id), you: c.Ctrl, def: x.Def}, 0, id})
				}
			}
		}
	}
	for i := range s.Lasting {
		l := &s.Lasting[i]
		for _, k := range l.Stats {
			rc := g.lastingCtx(l)
			g.live = append(g.live, live{rc.def.static(k), rc, l.TS, -1})
		}
	}
	var cs []change
	for i := range s.Stack { // what is cast bestowed is an Aura and no creature (rule 702.103b)
		if it := &s.Stack[i]; it.Kind == "spell" && it.Cast != nil && it.Cast.How == "Bestow" {
			cs = append(cs, change{e: &Effect{Ref: it.Src, Gone: []string{"Creature"}, Types: []string{"Aura"}}, hit: []int{it.Src.I}, ready: true})
		}
	}
	var set []int // copies with a power and toughness that the effect gives them, and not the ability that says so on the card
	for i := range s.Effects {
		e := &s.Effects[i]
		if c := &s.Cards[e.Ref.I]; !g.same(e.Ref) || c.Zone == NoZone {
			continue
		}
		x := change{ts: e.TS, e: e, hit: []int{e.Ref.I}, ready: true}
		if e.Copy {
			if g.copiedOver(e) {
				continue
			}
			g.changeTypes(&x)
			g.changeAbilities(&x)
			if c := g.alter(e.Ref.I); e.Set {
				c.P, c.T = e.P, e.T
				set = append(set, e.Ref.I)
			}
			continue
		}
		cs = append(cs, x)
	}
	for i := range g.live {
		if g.live[i].Mode == "Continuous" {
			cs = append(cs, change{ts: g.live[i].ts, l: &g.live[i]})
		}
	}
	order := func() { slices.SortStableFunc(cs, func(a, b change) int { return a.ts - b.ts }) }
	order()
	g.allTypes(cs)
	cs = slices.DeleteFunc(cs, func(x change) bool { return !x.ready && g.silenced(&x) })
	// What goes by the abilities that something has depends on those that change them (rule 613.8a).
	for _, late := range []bool{false, true} {
		for i := range cs {
			if l := cs[i].l; late == (l != nil && byAbility.MatchString(l.P["Affected"]+" "+l.P["IsPresent"])) {
				g.changeAbilities(&cs[i])
			}
		}
	}
	for _, id := range s.Field { // counters that stand for keywords
		for k, n := range s.Cards[id].Counters {
			if w := counterWords[k]; n > 0 && w != "" {
				kw, _, more := splitKeywords(w)
				g.ch[id].KW |= kw &^ g.ch[id].Never
				g.ch[id].Extra = append(slices.Clip(g.ch[id].Extra), more...)
			}
		}
	}
	// Static abilities that were just granted or lost.
	var fresh []change
	for i := range s.Effects { // such as that a card can be played from the graveyard it is in
		e := &s.Effects[i]
		if !g.same(e.Ref) || len(e.Grants) == 0 || s.Cards[e.Ref.I].Zone == Battlefield {
			continue
		}
		for _, x := range g.statics(&Chars{Extra: e.Grants, NoAbil: true}) {
			if c := &s.Cards[e.Ref.I]; offField(x, c.Zone) {
				l := live{x, rctx{src: e.Ref, you: c.Owner, def: x.Def}, e.TS, e.Ref.I}
				g.live = append(g.live, l)
				if x.Mode == "Continuous" {
					fresh = append(fresh, change{ts: l.ts, l: &l})
				}
			}
		}
	}
	for _, id := range s.Field {
		c := &g.ch[id]
		if c.NoAbil {
			own := func(l *live) bool { return l != nil && l.src == id }
			cs = slices.DeleteFunc(cs, func(x change) bool { return own(x.l) && !x.ready })
			for i := range g.live {
				if own(&g.live[i]) && !(g.live[i].P["RemoveAllAbilities"] != "") {
					g.live[i].Static = deadStatic
				}
			}
		}
		if len(c.Extra) == 0 {
			continue
		}
		for _, x := range g.statics(&Chars{Extra: c.Extra, NoAbil: true}) {
			l := live{x, rctx{src: g.ref(id), you: s.Cards[id].Ctrl, def: x.Def}, s.Cards[id].TS, id}
			g.live = append(g.live, l)
			if x.Mode == "Continuous" {
				fresh = append(fresh, change{ts: l.ts, l: &l})
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(g.off)) { // what a card elsewhere was given for good
		for _, x := range g.statics(&Chars{Extra: g.ch[id].Extra, NoAbil: true}) {
			if z := x.P["EffectZone"]; z == "" || !zoneIn(z, s.Cards[id].Zone) {
				continue
			}
			l := live{x, rctx{src: g.ref(id), you: s.Cards[id].Owner, def: x.Def}, 0, id}
			g.live = append(g.live, l)
			if x.Mode == "Continuous" {
				fresh = append(fresh, change{ts: l.ts, l: &l})
			}
		}
	}
	for i := range fresh { // they may give types and keywords too
		g.changeTypes(&fresh[i])
	}
	for i := range fresh {
		g.changeAbilities(&fresh[i])
	}
	cs = append(cs, fresh...)
	order()
	for _, cda := range []bool{true, false} {
		for i := range cs {
			x := &cs[i]
			if x.e != nil {
				if x.e.Set && !cda {
					c := g.alter(x.e.Ref.I)
					if x.e.Half != "T" {
						c.P = x.e.P
					}
					if x.e.Half != "P" {
						c.T = x.e.T
					}
				}
				continue
			}
			p := x.l.P
			if p.is("CharacteristicDefining") != cda || !p.has("SetPower") && !p.has("SetToughness") {
				continue
			}
			for _, id := range g.affected(x) {
				if cda && slices.Contains(set, id) {
					continue
				}
				if v, ok := p["SetPower"]; ok {
					g.alter(id).P = g.amountFor(x.l, v, id)
				}
				if v, ok := p["SetToughness"]; ok {
					g.alter(id).T = g.amountFor(x.l, v, id)
				}
			}
		}
	}
	for _, id := range s.Field {
		g.ch[id].BP, g.ch[id].BT = g.ch[id].P, g.ch[id].T
	}
	for id := range g.off {
		g.ch[id].BP, g.ch[id].BT = g.ch[id].P, g.ch[id].T
	}
	for _, id := range s.Field {
		for k, n := range s.Cards[id].Counters {
			if p, t, ok := sizeCounter(k); ok {
				g.ch[id].P += p * n
				g.ch[id].T += t * n
			}
			if a := s.Cards[id].Att; k == "HONE" && a != nil && a.K == "c" && g.onField(*a) && g.ch[id].Is("Equipment") {
				g.alter(a.I).P += n
			}
		}
	}
	for i := range cs {
		x := &cs[i]
		if x.e != nil {
			if !x.e.Set {
				c := g.alter(x.e.Ref.I)
				c.P, c.T = c.P+x.e.P, c.T+x.e.T
			}
			continue
		}
		if p := x.l.P; p.has("AddPower") || p.has("AddToughness") {
			p, t := p.or("AddPower", "0"), p.or("AddToughness", "0")
			dp, dt := g.amount(&x.l.rc, p), g.amount(&x.l.rc, t)
			for _, id := range g.affected(x) {
				if perCard(p) || perCard(t) {
					dp, dt = g.amountFor(x.l, p, id), g.amountFor(x.l, t, id)
				}
				g.alter(id).P += dp
				g.alter(id).T += dt
			}
		}
	}
	for _, id := range s.Field {
		if c := &g.ch[id]; c.swaps%2 == 1 {
			c.P, c.T = c.T, c.P
		}
	}
}

// offField reports whether a static ability says that it works in a zone other than the battlefield.
func offField(x *Static, z Zone) bool {
	in := x.P["EffectZone"]
	return z != Battlefield && in != "" && in != "All" && zoneIn(in, z)
}

// perCard reports whether an amount is worked out anew for each card that an
// effect applies to, which Forge says by calling it AffectedX.
func perCard(v string) bool { return strings.HasPrefix(strings.TrimLeft(v, "+-"), "Affected") }

// amountFor is an amount in a static ability as it is for one of the cards it applies to.
func (g *Game) amountFor(l *live, v string, id int) int {
	rc := l.rc
	if perCard(v) {
		rc.def, rc.src, rc.host = g.rcDef(&l.rc), g.ref(id), refp(l.rc.src)
	}
	return g.amount(&rc, v)
}

// sizeCounter reads counters such as P1P1, M1M1 or P0P2.
func sizeCounter(k string) (p, t int, ok bool) {
	if len(k) != 4 || k[1] < '0' || k[1] > '9' || k[3] < '0' || k[3] > '9' || k[0] != 'P' && k[0] != 'M' || k[2] != 'P' && k[2] != 'M' {
		return
	}
	p, t = int(k[1]-'0'), int(k[3]-'0')
	return ternary(k[0] == 'M', -p, p), ternary(k[2] == 'M', -t, t), true
}

// applyMarks gives a permanent what comes with its designations.
func (g *Game) applyMarks(id int) {
	c, ch := &g.S.Cards[id], &g.ch[id]
	if c.marked("suspected") {
		ch.KW |= Menace | CantBlock
	}
	if n := g.S.Players[c.Ctrl].Marks["ring"]; c.marked("ringbearer") && n > 0 {
		ch.Types = union(ch.Types, []string{"Legendary"})
		for i := 1; i <= n; i++ {
			ch.Extra = append(slices.Clip(ch.Extra), Grant{K: "K", Def: "kw:Ring " + strconv.Itoa(i)})
		}
	}
	if ch.Is("Room") {
		a, b := c.marked("door1"), c.marked("door2")
		if a && b {
			ch.Extra = append(slices.Clip(ch.Extra), Grant{K: "K", Def: g.door(id, 2-c.Side).Key})
		} else if !a && !b && c.Down == 0 {
			ch.NoAbil = true
		}
	}
}

// deadStatic takes the place of a static ability its permanent has lost.
var deadStatic = &Static{Mode: "None", P: Params{}}

// affected is what a continuous effect applies to. It is settled the first time
// the effect does anything, and stays the same in later layers.
func (g *Game) affected(x *change) []int {
	if x.ready {
		return x.hit
	}
	x.ready = true
	p, rc := x.l.P, &x.l.rc
	if !g.staticOn(rc, p) {
		return nil
	}
	in := g.S.Field
	if z := p["AffectedZone"]; z != "" && z != "Battlefield" {
		in = nil
		for _, z := range strings.Split(z, ",") {
			if z == "Stack" { // what is being cast is there before it is an item on the stack
				for i := range g.S.Cards {
					if g.S.Cards[i].Zone == StackZone {
						in = append(in, i)
					}
				}
				continue
			}
			if z == "All" {
				for i := range g.S.Cards {
					if z := g.S.Cards[i].Zone; z != NoZone && z != Phased {
						in = append(in, i)
					}
				}
				continue
			}
			in = append(in, g.zoneCards(zoneNames[z])...)
		}
	}
	switch p["AffectedDefined"] {
	case "Self", "EffectSource":
		in = []int{rc.src.I}
	case "AttachedBy", "AttachedBy Self", "Remembered", "Targeted", "Valid Card.IsRemembered", "PairedWith", "TriggeredCard":
		in = nil
		for _, r := range g.defined(rc, p["AffectedDefined"]) {
			if g.same(r) {
				in = append(in, r.I)
			}
		}
	case "Enchanted", "Equipped":
		in = nil
		if a := g.attachedTo(rc.src); a != nil && a.K == "c" && g.S.Cards[a.I].Zone == Battlefield {
			in = []int{a.I}
		}
	default:
		if p.or("Affected", "Card.Self") == "Card.Self" && p.is("CharacteristicDefining") {
			in = []int{x.l.src}
		}
	}
	if len(in) == 1 && in[0] < 0 {
		return nil
	}
	x.hit = slices.Clone(in)
	if f, ok := p["Affected"]; ok {
		fl := getFilter(f)
		x.hit = slices.DeleteFunc(x.hit, func(id int) bool { return !fl.card(g, id, rc) })
	}
	return x.hit
}

func parseColors(s string) (c uint8) {
	if s == "All" {
		return AnyColor
	}
	for _, x := range names(s) {
		c |= colorNames[strings.ToLower(x)]
	}
	return
}

// without takes card types away, and with them the subtypes that only those have (rule 205.1a).
func (c *Chars) without(gone func(t string) bool) {
	was := *c
	c.Types = slices.DeleteFunc(slices.Clone(c.Types), gone)
	if was.Is("Creature") && !c.Is("Creature") && !c.Is("Kindred") {
		c.Types = dropCreatureTypes(c.Types)
	}
	if was.Is("Land") && !c.Is("Land") {
		c.Types = slices.DeleteFunc(c.Types, landType)
	}
}

func dropCreatureTypes(l []string) []string {
	return slices.DeleteFunc(slices.Clone(l), creatureType)
}

// silenced reports whether the permanent that an effect comes from has lost its abilities.
func (g *Game) silenced(x *change) bool {
	return x.l != nil && x.l.src >= 0 && g.S.Cards[x.l.src].Zone == Battlefield && g.ch[x.l.src].NoAbil
}

// typing reports whether an effect changes types or colors.
func (x *change) typing() bool {
	if e := x.e; e != nil {
		return e.Gone != nil || e.Drop || e.NoLand || e.NoCard || e.NonLeg || len(e.Types) > 0 || e.Color != 0 || e.Paint
	}
	p := x.l.P
	return p.has("AddType") || p.has("AddColor") || p.has("SetColor") || p.has("RemoveCreatureTypes") || p.has("RemoveLandTypes") || p.has("RemoveArtifactTypes") || p.has("RemoveCardTypes") || p.has("RemoveType")
}

// allTypes applies what changes types, by timestamp, but an effect waits for
// those that change what it applies to or whether there is such an effect
// (rule 613.8): Blood Moon comes before a land that makes others Swamps.
func (g *Game) allTypes(cs []change) {
	var todo []*change
	wide := false
	for i := range cs {
		if x := &cs[i]; x.typing() {
			todo = append(todo, x)
			wide = wide || x.l != nil && x.l.P.or("Affected", "Card.Self") != "Card.Self"
		}
	}
	if len(todo) < 2 || !wide {
		for _, x := range todo {
			g.changeTypes(x)
		}
		return
	}
	hits := func(x change) []int { // x is a copy, for which nothing is settled
		if g.silenced(&x) {
			return nil
		}
		return g.affected(&x)
	}
	waits := map[*change]*change{}
	depends := func(x, y *change) bool {
		before, try := hits(*x), *y
		if g.silenced(y) {
			return false
		}
		type was struct {
			id  int
			c   Chars
			off bool
		}
		var old []was
		for _, id := range g.affected(&try) {
			old = append(old, was{id, g.ch[id], g.off[id]})
		}
		g.changeTypes(&try)
		after := hits(*x)
		for _, o := range old {
			if g.ch[o.id] = o.c; !o.off {
				delete(g.off, o.id)
			}
		}
		return !slices.Equal(before, after)
	}
	for len(todo) > 0 {
		next := slices.IndexFunc(todo, func(x *change) bool {
			if x.e != nil {
				return true
			}
			if y := waits[x]; y != nil && slices.Contains(todo, y) {
				return false
			}
			delete(waits, x)
			for _, y := range todo {
				if x != y && depends(x, y) {
					waits[x] = y
					return false
				}
			}
			return true
		})
		x := todo[max(next, 0)] // in a circle, timestamps decide
		todo = slices.Delete(todo, max(next, 0), max(next, 0)+1)
		if !g.silenced(x) {
			g.changeTypes(x)
		}
	}
}

func (g *Game) changeTypes(x *change) {
	apply := func(c *Chars, drop, noCard, noLand, nonLeg bool, add []string, color uint8, paint bool) {
		if nonLeg {
			c.Types = slices.DeleteFunc(slices.Clone(c.Types), func(t string) bool { return t == "Legendary" })
		}
		if drop {
			c.Types = dropCreatureTypes(c.Types)
		}
		if noCard {
			c.without(func(t string) bool {
				return slices.Contains([]string{"Creature", "Artifact", "Enchantment", "Land", "Planeswalker", "Battle", "Kindred"}, t) && !slices.Contains(add, t)
			})
		}
		if noLand {
			c.Types = slices.DeleteFunc(slices.Clone(c.Types), landType)
			if slices.ContainsFunc(add, func(t string) bool { return slices.Contains(basicTypes, t) }) {
				// The land has the ability of its new type, and none that are printed on it (rule 305.7).
				c.NoAbil, c.KW, c.Text, c.Extra = true, 0, nil, nil
			}
		}
		for _, t := range add {
			if slices.Contains(basicTypes, t) && !slices.Contains(c.Types, t) { // it comes with the land's ability
				c.Extra = append(slices.Clip(c.Extra), Grant{K: "K", Def: "kw:Basic " + t})
			}
		}
		c.Types = union(c.Types, add)
		if paint {
			c.Colors = color
		} else {
			c.Colors |= color
		}
	}
	if e := x.e; e != nil {
		if e.Gone != nil {
			c := g.alter(e.Ref.I)
			c.without(func(t string) bool { return slices.Contains(e.Gone, t) })
		}
		if x.typing() {
			apply(g.alter(e.Ref.I), e.Drop, e.NoCard, e.NoLand, e.NonLeg, e.Types, e.Color, e.Paint)
		}
		return
	}
	p := x.l.P
	if !x.typing() {
		return
	}
	add := g.typeNames(&x.l.rc, p["AddType"])
	v, paint := p["SetColor"]
	if !paint {
		v = p["AddColor"]
	}
	col := parseColors(v)
	if v == "ChosenColor" {
		col = g.hue(&x.l.rc)
	}
	gone := names(p["RemoveType"])
	for _, id := range g.affected(x) {
		c := g.alter(id)
		if gone != nil {
			c.without(func(t string) bool { return slices.Contains(gone, t) })
		}
		if p.is("RemoveArtifactTypes") {
			c.without(func(t string) bool { return slices.Contains(artifactTypes, t) })
		}
		apply(c, p.is("RemoveCreatureTypes"), p.is("RemoveCardTypes"), p.is("RemoveLandTypes"), false, add, col, paint)
	}
}

// typeNames reads a list of types to add, some of which stand for others.
func (g *Game) typeNames(rc *rctx, s string) (out []string) {
	for _, t := range names(s) {
		switch t {
		case "ChosenType2":
			if n := g.notes(rc.src).Type2; n != "" {
				out = append(out, n)
			}
		case "ChosenType":
			if n := g.notes(rc.src).Type; n != "" {
				out = append(out, n)
			}
		case "ImprintedCreatureType":
			for _, r := range g.notes(rc.src).Imp {
				if r.K == "c" {
					out = append(out, slices.DeleteFunc(slices.Clone(g.def(r.I).Types), func(t string) bool { return !creatureType(t) })...)
				}
			}
		case "AllBasicLandType":
			out = append(out, basicTypes...)
		case "AllNonBasicLandType":
			out = append(out, "Cave", "Desert", "Gate", "Lair", "Locus", "Mine", "Power-Plant", "Sphere", "Tower", "Town", "Urza's")
		default:
			out = append(out, t)
		}
	}
	return
}

func (g *Game) changeAbilities(x *change) {
	apply := func(c *Chars, lose bool, loseKW, never, kw KW, text []string, extra []Grant) {
		if lose {
			c.NoAbil, c.KW, c.Text = true, 0, nil
			c.Extra = slices.DeleteFunc(slices.Clone(c.Extra), func(e Grant) bool { return !strings.HasPrefix(e.Def, "kw:Basic ") })
		}
		if kw&Swapped != 0 {
			c.swaps++
		}
		c.Never |= never
		c.KW = (c.KW&^loseKW | kw) &^ c.Never
		if len(text) > 0 {
			c.Text = union(c.Text, text)
		}
		if len(extra) > 0 {
			c.Extra = append(slices.Clip(c.Extra), extra...)
		}
	}
	if e := x.e; e != nil {
		c := g.alter(e.Ref.I)
		if e.Forget != "" {
			c.Text = slices.DeleteFunc(slices.Clone(c.Text), func(t string) bool { return strings.HasPrefix(t, e.Forget) })
		}
		apply(c, e.Lose, e.LoseKW, e.NeverKW, e.KW, e.Text, e.Grants)
		if e.NoTrig != "" {
			c.Lost = e.NoTrig
		}
		return
	}
	p := x.l.P
	if n := p["SetName"]; n != "" {
		if n == "ChosenName" {
			n = g.notes(x.l.rc.src).Name
		}
		for _, id := range g.affected(x) {
			g.alter(id).Name = n
		}
	}
	has := false
	for _, k := range []string{"AddKeyword", "RemoveKeyword", "AddAbility", "AddTrigger", "AddStaticAbility", "AddReplacementEffect", "RemoveAllAbilities", "AddHiddenKeyword", "CantHaveKeyword", "GainsAbilitiesOf", "GainsAbilitiesOfDefined", "GainsTriggerAbsOf", "Goad", "AddAllCreatureTypes"} {
		has = has || p.has(k)
	}
	if !has {
		return
	}
	add := g.fillKeyword(&x.l.rc, p["AddKeyword"]+" & "+p["AddHiddenKeyword"])
	if z, ok := p["SharedKeywordsZone"]; ok {
		if !g.staticOn(&x.l.rc, p) {
			return
		}
		add = g.sharedKeywords(&x.l.rc, add, z, p["SharedRestrictions"])
	}
	add = g.withAmounts(x.l, add)
	kw, text, extra := splitKeywords(add)
	lose, _, _ := splitKeywords(p["RemoveKeyword"])
	never, _, _ := splitKeywords(p["CantHaveKeyword"])
	if p.is("Goad") {
		kw |= Goaded
	}
	if p.is("AddAllCreatureTypes") {
		kw |= Changeling
	}
	extra = append(extra, grants(x.l.Def, p, "AddAbility", "AddTrigger", "AddStaticAbility", "AddReplacementEffect")...)
	if f, ok := p["GainsAbilitiesOfDefined"]; ok {
		for _, r := range g.defined(&x.l.rc, f) {
			if r.K != "c" {
				continue
			}
			d := g.def(r.I)
			for _, a := range d.Abils {
				if v, ok := p["GainsValidAbilities"]; !ok || g.actOK(v, act{id: r.I, d: d, a: a, kind: "Activated", by: g.S.Cards[r.I].Ctrl}, &x.l.rc) {
					extra = append(extra, Grant{K: "A", Def: d.Key, Key: a.Key})
				}
			}
		}
	}
	for _, k := range []string{"GainsAbilitiesOf", "GainsTriggerAbsOf"} {
		if f, ok := p[k]; ok {
			for _, z := range names(p.or("GainsAbilitiesOfZones", "Battlefield")) {
				for _, id := range g.matching(&x.l.rc, f, zoneNames[z]) {
					d := g.def(id)
					for _, a := range d.Abils {
						if v, ok := p["GainsValidAbilities"]; ok && !g.actOK(v, act{id: id, d: d, a: a, kind: "Activated", by: g.S.Cards[id].Ctrl}, &x.l.rc) {
							continue
						}
						if k == "GainsAbilitiesOf" {
							extra = append(extra, Grant{K: "A", Def: d.Key, Key: a.Key})
						}
					}
					for _, t := range d.Triggers {
						if k == "GainsTriggerAbsOf" {
							extra = append(extra, Grant{K: "T", Def: d.Key, Key: t.Key})
						}
					}
				}
			}
		}
	}
	for _, id := range g.affected(x) {
		more := extra
		if i := slices.Index(extra, Grant{K: "K", Def: "kw:Encore:X:XAlternative$ Number$ConvertedManaCost"}); i >= 0 { // for its own mana value
			more = slices.Clone(extra)
			more[i].Def = "kw:Encore:" + strconv.Itoa(g.CMC(id))
		}
		apply(g.alter(id), p.is("RemoveAllAbilities"), lose, never, kw, text, more)
	}
}

// withAmounts puts what the X of a keyword such as Annihilator:X stands for in
// its place: the number for a cost, and otherwise how to count it, since that is
// done when the ability resolves.
func (g *Game) withAmounts(l *live, s string) string {
	ks := splitKW(s)
	for i, k := range ks {
		n, x, _ := strings.Cut(k, ":")
		if v, ok := l.Def.SVars[x]; !ok {
			continue
		} else if n == "Ward" {
			v = strconv.Itoa(g.amount(&l.rc, x))
			ks[i] = n + ":" + v
		} else {
			ks[i] = n + ":" + v
		}
	}
	return strings.Join(ks, " & ")
}

// counter is how many counters of a kind a permanent has, or last had.
func (g *Game) counter(r Ref, k string) int {
	if r.K != "c" {
		return 0
	}
	if l := g.lastOf(r); l != nil {
		return l.Counters[k]
	}
	return g.S.Cards[r.I].Counters[k]
}

// aboutPlayer puts a player in a keyword such as protection from one.
func aboutPlayer(k string, p int, name string) string {
	return strings.NewReplacer("ChosenPlayerUID", strconv.Itoa(p), "ChosenPlayerName", strings.NewReplacer(":", "", "&", "").Replace(name)).Replace(k)
}

// fillKeyword puts what was chosen into a keyword such as "Protection:Card.ChosenColor".
func (g *Game) fillKeyword(rc *rctx, s string) string {
	if strings.Contains(s, "_HostCard") { // the Auras that a protection leaves alone: see sheds
		s = strings.NewReplacer("CardUID_HostCardUID", "id"+strconv.Itoa(rc.src.I), "ControlledBy Player.PlayerUID_HostCardControllerUID", "by"+strconv.Itoa(rc.you)).Replace(s)
	}
	if t, rest, ok := strings.Cut(s, notCommander); ok { // one for each of those colors, and none without a commander
		out := []string{rest}
		for i, c := range colorList {
			if pl := &g.S.Players[rc.you]; slices.ContainsFunc(g.S.Commanders, func(m Commander) bool { return m.ID >= 0 && g.S.Cards[m.ID].Owner == rc.you }) && pl.Identity&(1<<i) == 0 {
				out = append(out, t+c)
			}
		}
		s = strings.Join(out, " & ")
	}
	if !strings.Contains(s, "hosen") && !strings.Contains(s, "ColorsYouCtrl") {
		return s
	}
	s = strings.ReplaceAll(s, "Card.ColorsYouCtrl", "Card.SharesColorWith Valid Permanent.ControlledBy Player.PlayerUID_"+strconv.Itoa(rc.you))
	n := g.notes(rc.src)
	if strings.Contains(s, "ChosenPlayerUID") {
		if n.Player == 0 {
			return ""
		}
		return aboutPlayer(s, n.Player-1, g.S.Players[n.Player-1].Name)
	}
	col := "none"
	for k, v := range colorNames {
		if v == n.Color && len(k) > 1 {
			col = k
		}
	}
	return strings.NewReplacer("Card.ChosenColor", "Card."+strings.ToUpper(col[:1])+col[1:], "ChosenColor", strings.ToUpper(col[:1])+col[1:], "chosenColor", col, "Card.ChosenType", "Card."+n.Type, "ChosenType", n.Type, "ChosenName", "named"+n.Name).Replace(s)
}

// notCommander stands for each color that is not in the commander's color identity.
const notCommander = "NotCommanderColorID"

// grants lists the abilities that four parameters name: activated, triggered,
// static and replacement.
func grants(d *CardDef, p Params, params ...string) (out []Grant) {
	for i, k := range params {
		for _, n := range names(p[k]) {
			out = append(out, Grant{K: "ATSR"[i : i+1], Def: d.Key, Key: "V:" + n})
		}
	}
	return
}

// splitKW separates a list of keywords, which " & " or a comma may join.
func splitKW(s string) (out []string) {
	for _, n := range strings.Split(s, " & ") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return
}

// splitKeywords sorts keywords into those kept as bits, those kept as text, and
// those that stand for whole abilities.
func splitKeywords(s string) (k KW, text []string, extra []Grant) {
	for _, n := range splitKW(s) {
		if b, ok := parseKW(n); ok {
			k |= b
		} else if isTextKeyword(n) {
			text = append(text, n)
		} else {
			extra = append(extra, Grant{K: "K", Def: "kw:" + n})
		}
	}
	return
}

// sharedKeywords keeps those keywords of a list that some card in one of the
// zones has too. "Landwalk" and "Protection" stand for every kind of them.
func (g *Game) sharedKeywords(rc *rctx, list, zones, f string) string {
	var in []*Chars
	for _, z := range strings.Split(zones, ",") {
		if zoneNames[z] != NoZone {
			for _, id := range g.matching(rc, f, zoneNames[z]) {
				in = append(in, g.look(id, rc))
			}
		}
	}
	return g.keywordsAmong(in, list)
}

func (g *Game) keywordsAmong(in []*Chars, list string) string {
	var out []string
	for _, k := range splitKW(list) {
		b, isBit := parseKW(k)
		for _, c := range in {
			if k == "Landwalk" || k == "Protection" {
				for _, t := range c.Text {
					if strings.HasPrefix(t, k) {
						out = append(out, t)
					}
				}
			} else if isBit && c.Has(b) || !isBit && g.hasKeyword(c, k) {
				out = append(out, k)
				break
			}
		}
	}
	return strings.Join(out, " & ")
}

// knowsKeyword reports whether a permanent can be granted a keyword.
func (db *DB) knowsKeyword(k string) bool {
	if _, ok := parseKW(k); ok || isTextKeyword(k) || k == cantSearch || k == ownSearch || k == fewSearch || k == "Protection from "+notCommander || k == "Suspend" {
		return true
	}
	if x, ok := strings.CutPrefix(k, "IfNew "); ok { // see Clone
		return db.knowsKeyword(x)
	}
	if _, _, ok := untapAdjust(k); ok {
		return true
	}
	n, _, _ := strings.Cut(k, ":")
	if n == "Enchant" { // see enchanting
		f, _, _ := strings.Cut(k[min(len(n)+1, len(k)):], ":")
		return f != "" && getFilter(f).err == nil
	}
	d := db.Get("kw:" + k)
	return len(d.problem) == 0 && len(db.Validate(d)) == 0
}

func union[T comparable](a, b []T) []T {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// staticOn tests the "as long as" conditions of a static ability.
func (g *Game) staticOn(rc *rctx, p Params) bool {
	if c, ok := p["Condition"]; ok && !conditions[c](g, rc) {
		return false
	}
	if v, ok := p["Phases"]; ok && !g.inPhases(v) {
		return false
	}
	if f, ok := p["TopCardOfLibraryIs"]; ok {
		l := g.S.Players[rc.you].Library
		if len(l) == 0 || !getFilter(f).card(g, l[len(l)-1], rc) {
			return false
		}
	}
	return g.presentOK(rc, p)
}

// lifeIs compares a player's life total, as in "if you have 40 or more life".
func (g *Game) lifeIs(rc *rctx, who, cmp string) bool {
	return slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool { return r.K == "p" && compare(g, rc, g.S.Players[r.I].Life, cmp) })
}

// presentOK tests IsPresent and CheckSVar, which triggers, statics and activated abilities share.
func (g *Game) presentOK(rc *rctx, p Params) bool {
	if p.is("PlayerTurn") && g.S.Active != rc.you || p.is("OpponentTurn") && g.S.Active == rc.you {
		return false
	}
	if c, ok := p["If"]; ok && !conditions[c](g, rc) {
		return false
	}
	if n, ok := p["Station"]; ok && n != "True" && g.counter(rc.src, "CHARGE") < g.amount(rc, n) {
		return false
	}
	if v, ok := p["CheckSecondSVar"]; ok && !compare(g, rc, g.amount(rc, v), p.or("SecondSVarCompare", "GE1")) {
		return false
	}
	if v, ok := p["DayTime"]; ok && v != map[string]string{"": "Neither", "day": "Day", "night": "Night"}[g.S.Day] {
		return false
	}
	if w, ok := p["LifeTotal"]; ok && !g.lifeIs(rc, w, p["LifeAmount"]) {
		return false
	}
	if w, ok := p["CheckDefinedPlayer"]; ok && len(g.defined(rc, w)) == 0 {
		return false
	}
	for _, n := range []string{"", "2"} {
		f, ok := p["IsPresent"+n]
		if !ok {
			continue
		}
		k := 0
		if d, ok := p["PresentDefined"]; ok && n == "" {
			for _, r := range g.defined(rc, d) {
				if r.K == "c" && g.refMatches(getFilter(f), r, rc) {
					k++
				}
			}
		} else {
			who := g.defined(rc, p["PresentPlayer"])
			for _, z := range strings.Split(p.or("PresentZone"+n, "Battlefield"), ",") {
				if who == nil {
					k += g.countValid(rc, f, zoneNames[z])
					continue
				}
				for _, id := range g.matching(rc, f, zoneNames[z]) {
					c := &g.S.Cards[id]
					if slices.Contains(who, PlayerRef(ternary(c.Zone == Battlefield, c.Ctrl, c.Owner))) {
						k++
					}
				}
			}
		}
		if !compare(g, rc, k, p.or("PresentCompare"+n, "GE1")) {
			return false
		}
	}
	if v, ok := p["CheckSVar"]; ok && !compare(g, rc, g.amount(rc, v), p.or("SVarCompare", "GE1")) {
		return false
	}
	return true
}

// control settles who controls each permanent: whoever the latest control effect
// says, or else whoever it came in under.
func (g *Game) control() {
	s := g.S
	if !g.fresh {
		g.recompute()
	}
	want := map[int][2]int{} // card -> player, timestamp
	set := func(id, p, ts int) {
		if w, ok := want[id]; !ok || ts >= w[1] {
			want[id] = [2]int{p, ts}
		}
	}
	for _, e := range s.Effects {
		if e.Ctl > 0 && g.onField(e.Ref) {
			set(e.Ref.I, e.Ctl-1, e.TS)
		}
	}
	for i := range g.live {
		l := &g.live[i]
		if l.Mode == "Continuous" && l.P["GainControl"] != "" {
			x := change{l: l}
			ids := g.affected(&x)
			for _, r := range g.defined(&l.rc, l.P["GainControl"]) {
				for _, id := range ids {
					set(id, r.I, l.ts)
				}
			}
		}
	}
	for _, id := range s.Field {
		c := &s.Cards[id]
		p := c.Base
		if w, ok := want[id]; ok {
			p = w[0]
		}
		if p != c.Ctrl {
			was := c.Ctrl
			c.Ctrl, c.Sick = p, true
			g.leaveCombat(id)
			g.touch()
			g.trigger(Event{Mode: "ChangesController", Card: refp(g.ref(id)), Player: was})
		}
	}
}
