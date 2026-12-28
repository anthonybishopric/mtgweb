package engine

import (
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
	Types  []string `json:"types,omitempty"`
	Colors uint8    `json:"col,omitempty"`
	KW     KW       `json:"kw,omitempty"`
	Text   []string `json:"text,omitempty"` // protection, landwalk
	Def    string   `json:"def,omitempty"`
	Extra  []Grant  `json:"extra,omitempty"`
	NoAbil bool     `json:"noabil,omitempty"`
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
	return collect(g, c, "T", func(d *CardDef) []*Trigger { return d.Triggers }, (*CardDef).trigger)
}
func (g *Game) statics(c *Chars) []*Static {
	return collect(g, c, "S", func(d *CardDef) []*Static { return d.Statics }, (*CardDef).static)
}
func (g *Game) repls(c *Chars) []*Repl {
	return collect(g, c, "R", func(d *CardDef) []*Repl { return d.Replace }, (*CardDef).repl)
}

var basicTypes = []string{"Plains", "Island", "Swamp", "Mountain", "Forest"}

var notCreatureTypes = map[string]bool{"Creature": true, "Artifact": true, "Enchantment": true, "Land": true, "Instant": true, "Sorcery": true,
	"Planeswalker": true, "Battle": true, "Legendary": true, "Basic": true, "Snow": true, "World": true, "Kindred": true, "Tribal": true, "Plains": true,
	"Island": true, "Swamp": true, "Mountain": true, "Forest": true, "Equipment": true, "Aura": true, "Vehicle": true, "Gate": true,
	"Treasure": true, "Food": true, "Clue": true, "Blood": true, "Saga": true, "Curse": true, "Shrine": true, "Desert": true, "Cave": true,
	"Locus": true, "Lair": true, "Fortification": true, "Room": true, "Class": true, "Case": true, "Token": true, "Permanent": true, "Card": true, "Outlaw": true,
	"Trap": true, "Arcane": true, "Lesson": true, "Adventure": true, "Omen": true}

func creatureType(t string) bool {
	return !notCreatureTypes[t] && t != "" && t[0] >= 'A' && t[0] <= 'Z'
}

func (d *CardDef) baseChars() Chars {
	c := Chars{Types: d.Types, Colors: d.Colors, Def: d.Key}
	c.P, _ = strconv.Atoi(d.P)
	c.T, _ = strconv.Atoi(d.T)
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
	if g.S.Cards[id].Zone != Battlefield && !g.off[id] {
		return &g.def(id).base
	}
	return &g.ch[id]
}

// change gives the characteristics of a card to be altered. Those of a card off
// the battlefield start being kept the first time anything alters them.
func (g *Game) alter(id int) *Chars {
	if g.S.Cards[id].Zone != Battlefield && !g.off[id] {
		if g.off == nil {
			g.off = map[int]bool{}
		}
		g.off[id], g.ch[id] = true, g.def(id).base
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

// recompute applies continuous effects in layer order: copies, types, colours,
// abilities, then power and toughness (characteristic-defining, set, modify and
// counters). Dependencies between effects inside one layer are not worked out;
// timestamps decide. Control is not a layer here: see control.
func (g *Game) recompute() {
	s := g.S
	if len(g.ch) < len(s.Cards) {
		g.ch = make([]Chars, len(s.Cards)+8)
	}
	g.fresh = true // so that filters used below read the partial result
	g.live = g.live[:0]
	clear(g.off)
	for _, id := range s.Field {
		c := &s.Cards[id]
		d := g.def(id)
		g.ch[id] = d.base
		for _, x := range d.Statics {
			if zoneIn(x.P.or("EffectZone", "Battlefield"), Battlefield) {
				g.live = append(g.live, live{x, rctx{src: g.ref(id), you: c.Ctrl, def: x.Def}, c.TS, id})
			}
		}
	}
	for p := range s.Players {
		for _, id := range s.Players[p].Grave {
			for _, x := range g.def(id).Statics {
				if x.P["EffectZone"] == "Graveyard" {
					g.live = append(g.live, live{x, rctx{src: g.ref(id), you: p, def: x.Def}, 0, id})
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
	for i := range s.Effects {
		e := &s.Effects[i]
		if c := &s.Cards[e.Ref.I]; e.Ref.K != "c" || c.Z != e.Ref.Z || c.Zone == NoZone {
			continue
		}
		x := change{ts: e.TS, e: e, hit: []int{e.Ref.I}, ready: true}
		if e.Copy {
			g.changeTypes(&x)
			g.changeAbilities(&x)
			if c := g.alter(e.Ref.I); e.Set {
				c.P, c.T = e.P, e.T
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
	for i := range cs {
		g.changeTypes(&cs[i])
	}
	for i := range cs {
		g.changeAbilities(&cs[i])
	}
	// Static abilities that were just granted or lost.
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
				cs = append(cs, change{ts: l.ts, l: &l})
			}
		}
	}
	order()
	for _, cda := range []bool{true, false} {
		for i := range cs {
			x := &cs[i]
			if x.e != nil {
				if x.e.Set && !cda {
					c := g.alter(x.e.Ref.I)
					c.P, c.T = x.e.P, x.e.T
				}
				continue
			}
			p := x.l.P
			if p.is("CharacteristicDefining") != cda || !p.has("SetPower") && !p.has("SetToughness") {
				continue
			}
			for _, id := range g.affected(x) {
				if v, ok := p["SetPower"]; ok {
					g.alter(id).P = g.amount(&x.l.rc, v)
				}
				if v, ok := p["SetToughness"]; ok {
					g.alter(id).T = g.amount(&x.l.rc, v)
				}
			}
		}
	}
	for _, id := range s.Field {
		if n := s.Cards[id].Counters; n != nil {
			g.ch[id].P += n["P1P1"] - n["M1M1"]
			g.ch[id].T += n["P1P1"] - n["M1M1"]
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
			dp, dt := g.amount(&x.l.rc, p.or("AddPower", "0")), g.amount(&x.l.rc, p.or("AddToughness", "0"))
			for _, id := range g.affected(x) {
				g.alter(id).P += dp
				g.alter(id).T += dt
			}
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
			in = append(in, g.zoneCards(zoneNames[z])...)
		}
	}
	switch p["AffectedDefined"] {
	case "Self":
		in = []int{x.l.src}
	case "Enchanted", "Equipped":
		in = nil
		if a := g.attachedTo(rc.src); a != nil && a.K == "c" && g.S.Cards[a.I].Zone == Battlefield {
			in = []int{a.I}
		}
	default:
		if !p.has("Affected") && p.is("CharacteristicDefining") {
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

func dropCreatureTypes(l []string) []string {
	return slices.DeleteFunc(slices.Clone(l), creatureType)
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
			c.Types = slices.DeleteFunc(slices.Clone(c.Types), func(t string) bool {
				return slices.Contains([]string{"Creature", "Artifact", "Enchantment", "Land", "Planeswalker"}, t)
			})
		}
		if noLand {
			c.Types = slices.DeleteFunc(slices.Clone(c.Types), func(t string) bool { return slices.Contains(basicTypes, t) })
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
		if e.Drop || e.NoCard || e.NonLeg || len(e.Types) > 0 || e.Color != 0 || e.Paint {
			apply(g.alter(e.Ref.I), e.Drop, e.NoCard, false, e.NonLeg, e.Types, e.Color, e.Paint)
		}
		return
	}
	p := x.l.P
	if !p.has("AddType") && !p.has("AddColor") && !p.has("SetColor") && !p.has("RemoveCreatureTypes") && !p.has("RemoveLandTypes") && !p.has("RemoveCardTypes") {
		return
	}
	add := names(p["AddType"])
	col, paint := parseColors(p["AddColor"]), false
	if v, ok := p["SetColor"]; ok {
		col, paint = parseColors(v), true
		if v == "ChosenColor" {
			col = g.notes(x.l.rc.src).Color
		}
	}
	for _, id := range g.affected(x) {
		apply(g.alter(id), p.is("RemoveCreatureTypes"), p.is("RemoveCardTypes"), p.is("RemoveLandTypes"), false, add, col, paint)
	}
}

func (g *Game) changeAbilities(x *change) {
	apply := func(c *Chars, lose bool, loseKW, kw KW, text []string, extra []Grant) {
		if lose {
			c.NoAbil, c.KW, c.Text = true, 0, nil
			c.Extra = slices.DeleteFunc(slices.Clone(c.Extra), func(e Grant) bool { return !strings.HasPrefix(e.Def, "kw:Basic ") })
		}
		c.KW = c.KW&^loseKW | kw
		if len(text) > 0 {
			c.Text = union(c.Text, text)
		}
		if len(extra) > 0 {
			c.Extra = append(slices.Clip(c.Extra), extra...)
		}
	}
	if e := x.e; e != nil {
		apply(g.alter(e.Ref.I), e.Lose, e.LoseKW, e.KW, e.Text, e.Grants)
		return
	}
	p := x.l.P
	has := false
	for _, k := range []string{"AddKeyword", "RemoveKeyword", "AddAbility", "AddTrigger", "AddStaticAbility", "AddReplacementEffect", "RemoveAllAbilities"} {
		has = has || p.has(k)
	}
	if !has {
		return
	}
	kw, text, extra := splitKeywords(p["AddKeyword"])
	lose, _, _ := splitKeywords(p["RemoveKeyword"])
	extra = append(extra, grants(x.l.Def, p, "AddAbility", "AddTrigger", "AddStaticAbility", "AddReplacementEffect")...)
	for _, id := range g.affected(x) {
		apply(g.alter(id), p.is("RemoveAllAbilities"), lose, kw, text, extra)
	}
}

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

// knowsKeyword reports whether a permanent can be granted a keyword.
func (db *DB) knowsKeyword(k string) bool {
	if _, ok := parseKW(k); ok || isTextKeyword(k) {
		return true
	}
	n, _, _ := strings.Cut(k, ":")
	if n == "Enchant" {
		return false
	}
	d := db.Get("kw:" + k)
	return len(d.problem) == 0 && len(db.Validate(d)) == 0
}

func union(a, b []string) []string {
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
	if f, ok := p["TopCardOfLibraryIs"]; ok {
		l := g.S.Players[rc.you].Library
		if len(l) == 0 || !getFilter(f).card(g, l[len(l)-1], rc) {
			return false
		}
	}
	return g.presentOK(rc, p)
}

// presentOK tests IsPresent and CheckSVar, which triggers, statics and activated abilities share.
func (g *Game) presentOK(rc *rctx, p Params) bool {
	if p.is("PlayerTurn") && g.S.Active != rc.you || p.is("OpponentTurn") && g.S.Active == rc.you {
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
			for _, z := range strings.Split(p.or("PresentZone", "Battlefield"), ",") {
				k += g.countValid(rc, f, zoneNames[z])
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
			for _, id := range g.affected(&x) {
				set(id, l.rc.you, l.ts)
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
			c.Ctrl, c.Sick = p, true
			g.leaveCombat(id)
			g.touch()
		}
	}
}
