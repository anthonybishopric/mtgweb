package engine

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file casts spells. A card may be castable in several ways: for its mana
// cost, for an alternative cost that one of its keywords or some other effect
// gives, or because something lets it be played from an unusual place.

// Cast is how a spell was cast. The permanent it becomes keeps it. It is shared
// between copies of a State and never changed once the spell is on the stack.
type Cast struct {
	Plus   []string `json:"plus,omitempty"` // counters that the mana spent on it adds
	By     int      `json:"by"`
	From   Zone     `json:"from"`
	How    string   `json:"how,omitempty"`  // the alternative cost, see way
	Opts   []string `json:"opts,omitempty"` // additional costs that were paid, with repeats
	Mana   int      `json:"mana,omitempty"` // how much mana was spent
	Colors uint8    `json:"col,omitempty"`  // and of which colours
	Life   int      `json:"life,omitempty"` // Phyrexian symbols paid with life
	Via    int      `json:"via,omitempty"`  // the card that allowed it, plus one
	Paid   []Ref    `json:"paid,omitempty"`
	Nth    int      `json:"nth,omitempty"`    // its caster's how-manieth spell this turn
	Helped []Ref    `json:"helped,omitempty"` // creatures tapped for convoke
	Storm  int      `json:"storm,omitempty"`  // spells cast this turn by everyone, this one included
	Srcs   []string `json:"srcs,omitempty"`   // the types of what made each mana spent, and "#" with its number
	Snow   int      `json:"snow,omitempty"`
	Fed    *Ref     `json:"fed,omitempty"`   // the creature sacrificed for emerge
	Each   [6]int   `json:"each"`            // how much of each colour was spent
	Loyal  *int     `json:"loyal,omitempty"` // the loyalty it starts with instead of its own
}

func (c *Cast) times(opt string) (n int) {
	if c != nil {
		for _, o := range c.Opts {
			if o == opt || strings.HasPrefix(o, opt+" ") {
				n++
			}
		}
	}
	return
}

func (c *Cast) kicks() int { return c.times("Kicker") + c.times("Multikicker") }

// castOf is how the source of an ability was cast, or nil if it was not.
func (g *Game) castOf(rc *rctx) *Cast {
	if rc.it != nil && rc.it.Cast != nil {
		return rc.it.Cast
	}
	if rc.src.K != "c" {
		return nil
	}
	if l := g.lastOf(rc.src); l != nil {
		return l.Cast
	}
	return g.S.Cards[rc.src.I].Cast
}

// way is how a card is cast.
type way struct {
	Side int
	// How is "" for the card's mana cost, "free", a key of altCosts,
	// "alt:<def>|<static>" for a cost that a static ability offers, or
	// "may:<n>" for the n-th permission to play a card from where it is.
	How   string
	Exile bool // it is exiled when it leaves the stack
}

// altCost is a keyword that gives another way to cast a card.
type altCost struct {
	from  Zone   // where it must be cast from, or NoZone for wherever it could be anyway
	plus  string // paid as well as the mana cost, for keywords without a cost of their own
	arg   int    // which of the keyword's arguments is the cost
	side  int
	exile bool // it is exiled when it leaves the stack
	slow  bool // only when a sorcery could be cast
	fast  bool // whenever an instant could be cast
	down  string
	when  func(g *Game, p, id int) bool
	label string
}

func hitThisTurn(g *Game, p int, f string) bool {
	return slices.ContainsFunc(g.S.Cards, func(c Card) bool {
		return c.Did&DidHit != 0 && c.Ctrl == p && c.Zone == Battlefield && getFilter(f).card(g, c.ID, &rctx{you: p, src: g.ref(c.ID)})
	})
}

var altCosts map[string]altCost

func init() {
	unblocked := func(g *Game, p, id int) bool {
		return g.S.Active == p && g.S.Phase == Blockers && len(g.matching(&rctx{you: p, src: g.ref(id)}, "Creature.YouCtrl+attacking+unblocked", Battlefield)) > 0
	}
	altCosts = map[string]altCost{
		"Flashback":  {from: Graveyard, exile: true},
		"Beam me up": {from: Graveyard, exile: true},
		"Harmonize":  {from: Graveyard, exile: true},
		"Jump-start": {from: Graveyard, exile: true, plus: "Discard<1/Card>"},
		"Retrace":    {from: Graveyard, plus: "Discard<1/Land>"},
		"Aftermath":  {from: Graveyard, exile: true, side: 1, plus: "0"},
		"Escape":     {from: Graveyard},
		"Disturb":    {from: Graveyard, side: 1},
		"Mayhem": {from: Graveyard, when: func(g *Game, _, id int) bool {
			return g.S.Cards[id].Did&WasDiscarded != 0
		}},
		"Foretell": {from: Exile, when: func(g *Game, _, id int) bool {
			c := &g.S.Cards[id]
			return c.marked("foretold") && c.Since < g.S.Turn
		}},
		"Plot": {from: Exile, plus: "free", slow: true, when: func(g *Game, _, id int) bool {
			c := &g.S.Cards[id]
			return c.marked("plotted") && c.Since < g.S.Turn
		}},
		"Evoke": {}, "Dash": {}, "Blitz": {}, "Overload": {}, "Cleave": {}, "Emerge": {}, "Bestow": {}, "Mutate": {}, "Warp": {}, "Prototype": {}, "Impending": {arg: 1}, "Awaken": {arg: 1},
		"Bargained": {},
		"Spectacle": {when: func(g *Game, p, _ int) bool { return g.anyFoe(p, func(q int) bool { return g.S.Players[q].Lost > 0 }) }},
		"Surge":     {when: func(g *Game, p, _ int) bool { return g.S.Players[p].Spells > 0 }},
		"Prowl": {when: func(g *Game, p, id int) bool {
			for _, t := range g.def(id).Types {
				if creatureType(t) && hitThisTurn(g, p, "Creature."+t) {
					return true
				}
			}
			return false
		}},
		"Freerunning": {when: func(g *Game, p, _ int) bool { return hitThisTurn(g, p, "Creature.Assassin") }},
		"Web-slinging": {when: func(g *Game, p, id int) bool {
			return len(g.matching(&rctx{you: p, src: g.ref(id)}, "Creature.YouCtrl+tapped", Battlefield)) > 0
		}},
		"Sneak":                   {when: unblocked, fast: true},
		"Offering":                {fast: true}, // its mana cost, less that of what is sacrificed
		"More Than Meets the Eye": {side: 1},
		"Morph":                   {down: "facedown", label: "face down"},
		"Megamorph":               {down: "facedown", label: "face down"},
		"Disguise":                {down: "facedown ward", label: "face down"},
		"Madness":                 {from: Exile, fast: true, when: func(*Game, int, int) bool { return false }}, // offered as it is discarded
		"Suspend":                 {plus: "free", when: func(*Game, int, int) bool { return false }},
		"Miracle":                 {when: func(*Game, int, int) bool { return false }, fast: true},
	}
}

// kwArg finds a keyword that a card has, printed or granted, and its argument.
func (g *Game) kwArg(id int, d *CardDef, name string) (string, bool) {
	c := g.Chars(id)
	if a, ok := d.kwArg(name); ok && !c.NoAbil {
		return a, true
	}
	for _, e := range c.Extra {
		if n, a, _ := strings.Cut(strings.TrimPrefix(e.Def, "kw:"), ":"); e.K == "K" && n == name {
			return a, true
		}
	}
	return g.lent(id, name)
}

// lent looks for a keyword that a card would have as a spell, which has to be
// known before it is one: with convoke, for example, more can be cast.
func (g *Game) lent(id int, name string) (arg string, ok bool) {
	c := &g.S.Cards[id]
	if c.Zone == Battlefield || c.Zone == StackZone || c.Zone == NoZone {
		return "", false
	}
	defer func(was *Cast, by int) { c.Cast, c.Ctrl = was, by }(c.Cast, c.Ctrl)
	g.anyStatic("Continuous", func(l *live) bool {
		add := l.P["AddKeyword"]
		if !strings.Contains(add, name) || !zoneIn(l.P["AffectedZone"], StackZone) || zoneIn(l.P["AffectedZone"], c.Zone) {
			return false
		}
		if c.Cast = (&Cast{By: c.Ctrl, From: c.Zone}); !g.about(l, "Affected", g.ref(id)) {
			return false
		}
		for _, k := range splitKW(add) {
			if n, a, _ := strings.Cut(k, ":"); n == name {
				arg, ok = a, true
			}
		}
		return ok
	})
	return
}

// costOf reads a cost that may say "its mana cost".
func (d *CardDef) costOf(s string) (Cost, error) {
	if s == "" || s == "ManaCost" {
		return Cost{Mana: d.Cost}, nil
	}
	return parseCost(strings.ReplaceAll(strings.ReplaceAll(s, "CardManaCost", d.CostStr), "ConvertedManaCost", strconv.Itoa(d.Cost.CMC())))
}

// permission is an effect that lets a player play a card from where it is.
type permission struct {
	key   string // for counting how often it has been used this turn
	src   int
	cost  string // instead of the mana cost: "free", a cost, or "" for no change
	any   bool   // mana of any type can be spent on it
	raise string // paid as well
	exile bool   // it is exiled when it leaves the stack
	price bool   // it only changes the cost of a card that can be cast anyway
	other bool   // it is for the Adventure of the card only
	after string // what the spell has to be
	flash bool   // it may be cast at any time
}

func (g *Game) permissions(p, id int) (out []permission) {
	c := &g.S.Cards[id]
	castable := c.Owner == p && (c.Zone == Hand || c.Zone == CommandZone || g.onAdventure(id) || g.warped(id))
	g.anyStatic("Continuous", func(l *live) bool {
		if v := l.P["ValidSA"]; v != "" && v != "Spell" {
			return false // see mayCastFor
		}
		if !l.P.is("MayPlay") || l.rc.you != p && !l.P.has("MayPlayPlayer") || l.P["MayPlayPlayer"] == "ActivePlayer" && p != g.S.Active || !zoneIn(l.P.or("AffectedZone", "Battlefield"), c.Zone) ||
			!g.staticOn(&l.rc, l.P) {
			return false
		}
		adventure := strings.HasSuffix(l.P["Affected"], "+Adventure")
		if adventure && !getFilter(l.P["Affected"]+"Card").card(g, id, &l.rc) || !adventure && !g.about(l, "Affected", g.ref(id)) {
			return false
		}
		if l.P["MayPlayPlayer"] == "CardOwner" && c.Owner != p {
			return false
		}
		m := permission{key: "may" + l.Def.Key + "|" + l.Key, src: l.rc.src.I, any: l.P.is("MayPlayIgnoreColor") || l.P.is("MayPlayIgnoreType"), exile: l.P.has("ReplaceGraveyard"), price: l.P.is("MayPlayDontGrantZonePermissions"), other: adventure, after: l.P["ValidAfterStack"], flash: l.P.is("MayPlayWithFlash")}
		if l.rc.it != nil {
			m.key += strconv.Itoa(l.rc.it.Eff)
		}
		if n, ok := l.P["MayPlayLimit"]; ok && m.src >= 0 && g.S.Cards[m.src].Used[m.key] >= g.amount(&l.rc, n) {
			return false
		}
		if g.def(id).Is("Land") { // it has no cost to replace
		} else if l.P.is("MayPlayWithoutManaCost") {
			m.cost = "free"
		} else if v, ok := l.P["MayPlayAltManaCost"]; ok {
			m.cost = v
		}
		if m.raise = l.P["RaiseCost"]; m.raise != "" {
			if _, ok := g.rcDef(&l.rc).SVars[m.raise]; ok || m.raise == "X" {
				m.raise = strconv.Itoa(g.amount(&l.rc, m.raise))
			}
		}
		if !slices.ContainsFunc(out, func(x permission) bool {
			return x.cost == m.cost && x.any == m.any && x.raise == m.raise && x.exile == m.exile && x.price == m.price && x.other == m.other && x.after == m.after && x.flash == m.flash
		}) {
			out = append(out, m)
		}
		return false
	})
	if !castable {
		if i := slices.IndexFunc(out, func(m permission) bool { return !m.price }); i < 0 {
			return nil
		} else if out[i].exile {
			for j := range out {
				out[j].exile = true
			}
		}
	}
	return
}

var cmcMost = regexp.MustCompile(`cmcLE(\d+)`)

// fits tests a spell that is yet to be cast against "Spell.Creature+powerGE4".
func (d *CardDef) fits(f string) bool {
	p, _ := strings.CutPrefix(f, "Spell.")
	for _, w := range strings.Split(p, "+") {
		switch {
		case strings.HasPrefix(w, "cmc") && len(w) > 5:
			if !compareTo(d.Cost.CMC(), w[3:]) && !(w[3:5] == "GE" && d.Cost.X > 0) {
				return false
			}
		case strings.HasPrefix(w, "power") && len(w) > 7:
			if !compareTo(d.base.P, w[5:]) {
				return false
			}
		default:
			if t, non := strings.CutPrefix(w, "non"); d.Is(t) == non {
				return false
			}
		}
	}
	return true
}

// compareTo is compare for a plain number.
func compareTo(n int, op string) bool {
	k, err := strconv.Atoi(op[2:])
	if err != nil {
		return false
	}
	return map[string]bool{"LE": n <= k, "GE": n >= k, "EQ": n == k, "LT": n < k, "GT": n > k, "NE": n != k}[op[:2]]
}

// onAdventure reports whether a card waits in exile to be cast as a creature.
func (g *Game) onAdventure(id int) bool {
	c := &g.S.Cards[id]
	return c.Zone == Exile && c.marked("adventure")
}

// warped reports whether a card that left after being warped can be cast again.
func (g *Game) warped(id int) bool {
	c := &g.S.Cards[id]
	return c.Zone == Exile && c.marked("warped") && c.Since < g.S.Turn
}

// mayCastFor reports whether an effect lets a card be cast from where it is, but
// only for the cost of one keyword.
func (g *Game) mayCastFor(p, id int, how string) bool {
	return g.anyStatic("Continuous", func(l *live) bool {
		return l.P.is("MayPlay") && slices.Contains(strings.Split(l.P["ValidSA"], ","), "Spell."+how) && l.rc.you == p &&
			zoneIn(l.P.or("AffectedZone", "Battlefield"), g.S.Cards[id].Zone) && g.about(l, "Affected", g.ref(id))
	})
}

// ways lists how a player could play a card from where it is, without looking
// at mana or timing.
func (g *Game) ways(p, id int) (out []way) {
	c := &g.S.Cards[id]
	d := g.def(id)
	sides := func(how string) {
		out = append(out, way{How: how})
		switch d.AltMode {
		case "Modal", "Split", "Adventure", "Omen":
			if d.Alt == nil || d.AltMode == "Adventure" && g.onAdventure(id) {
				break
			}
			if _, ok := d.Alt.kwArg("Aftermath"); !ok {
				out = append(out, way{Side: 1, How: how})
			}
		}
	}
	mine := c.Owner == p
	normal := (c.Zone == Hand || c.Zone == CommandZone) && mine
	if normal {
		sides("")
		if _, ok := d.kwArg("Fuse"); ok && d.Alt != nil && c.Zone == Hand {
			out = append(out, way{How: "Fuse"})
		}
	}
	for i, m := range g.permissions(p, id) {
		if m.cost == "" && !m.any && m.raise == "" && !m.other {
			if normal {
				continue
			}
			normal = true
		}
		if m.cost != "" && d.Is("Land") {
			continue
		}
		if m.other {
			out = append(out, way{Side: 1, How: "may:" + strconv.Itoa(i)})
			continue
		}
		sides("may:" + strconv.Itoa(i))
	}
	warped := mine && g.warped(id)
	if mine && g.onAdventure(id) || warped {
		sides("")
		normal = true
	}
	if _, ok := g.kwArg(id, d, "Mayhem"); ok && d.Is("Land") && mine && !normal && c.Zone == Graveyard && c.Did&WasDiscarded != 0 {
		sides("")
	}
	if _, down := d.kwArg("Morph"); d.Is("Land") && d.Alt == nil && !down {
		return
	}
	// Alternative costs.
	face := func(side int, d *CardDef) {
		for _, k := range altNames(g, id, d) {
			a := altCosts[k]
			if a.from != NoZone && (a.from != c.Zone || !mine) || a.from == NoZone && !normal && !g.mayCastFor(p, id, k) || a.when != nil && !a.when(g, p, id) ||
				k == "Warp" && warped { // that is only for casting it from the hand
				continue
			}
			s := max(side, a.side)
			if k == "Aftermath" {
				s = 1
			}
			out = append(out, way{Side: s, How: k, Exile: a.exile})
		}
	}
	face(0, d)
	if d.Alt != nil && !d.Back {
		if _, ok := d.Alt.kwArg("Aftermath"); ok {
			face(1, d.Alt)
		}
	}
	if normal || c.Zone == Graveyard && mine {
		g.eachStaticOn("AlternativeCost", p, id, d, func(l *live) {
			if (normal || l.P["EffectZone"] == "Graveyard") && g.about(l, "ValidCard", g.ref(id)) && g.about(l, "ValidPlayer", PlayerRef(p)) && g.about(l, "Activator", PlayerRef(p)) &&
				(!l.P.has("ValidSA") || g.actOK(l.P["ValidSA"], act{id: id, d: d, kind: "Spell", by: p}, &l.rc)) {
				out = append(out, way{How: "alt:" + l.Def.Key + "|" + l.Key})
			}
		})
	}
	return
}

func altNames(g *Game, id int, d *CardDef) (out []string) {
	for _, k := range d.Keywords {
		if n, _, _ := strings.Cut(k, ":"); hasAlt(n) {
			out = append(out, n)
		}
	}
	for _, e := range g.Chars(id).Extra {
		if n, _, _ := strings.Cut(strings.TrimPrefix(e.Def, "kw:"), ":"); e.K == "K" && hasAlt(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if g.S.Cards[id].marked("plotted") && !slices.Contains(out, "Plot") { // by another card
		out = append(out, "Plot")
	}
	if g.S.Cards[id].marked("foretold") && !slices.Contains(out, "Foretell") {
		out = append(out, "Foretell")
	}
	for _, n := range []string{"Blitz", "Emerge", "Freerunning", "Prowl"} { // those that other cards give to spells
		if arg, ok := g.lent(id, n); ok && !slices.Contains(out, n) {
			_, of, _ := strings.Cut(arg, ":")
			if of == "" || g.actOK(of, act{id: id, d: d, kind: "Spell", by: g.S.Cards[id].Owner}, &rctx{src: g.ref(id), you: g.S.Cards[id].Owner}) {
				out = append(out, n)
			}
		}
	}
	return
}

func hasAlt(n string) bool { _, ok := altCosts[n]; return ok }

// face is the definition a card has while it is being cast one way.
func (g *Game) face(id int, w way) *CardDef {
	if a := altCosts[w.How]; a.down != "" {
		return g.DB.Get(a.down)
	}
	if w.How == "Fuse" {
		return g.DB.Get(g.defKey(id) + fused)
	}
	if w.How == "Cleave" {
		return g.DB.Get(g.defKey(id) + cleft)
	}
	if w.How == "Prototype" {
		return g.DB.Get(g.defKey(id) + small)
	}
	return g.side(id, w.Side)
}

// castCost is the cost of casting a card one way, before any changes to it.
func (g *Game) castCost(p, id int, w way) (Cost, bool) {
	d := g.face(id, w)
	c := Cost{Mana: d.Cost}
	var err error
	switch a, isAlt := altCosts[w.How]; {
	case w.How == "", w.How == "Offering":
	case w.How == "free" || a.plus == "free":
		c.Mana = ManaCost{}
	case a.down != "":
		c.Mana = ManaCost{Generic: 3}
	case strings.HasPrefix(w.How, "cost:"):
		c, err = d.costOf(w.How[5:])
	case strings.HasPrefix(w.How, "less:"):
		n, _ := strconv.Atoi(w.How[5:])
		c.Mana.Generic = max(0, c.Mana.Generic-n)
	case strings.HasPrefix(w.How, "alt:"):
		def, key, _ := strings.Cut(w.How[4:], "|")
		if s := g.DB.Get(def).static(key); s != nil {
			c, err = d.costOf(s.P["Cost"])
		}
	case strings.HasPrefix(w.How, "may:"):
		i, _ := strconv.Atoi(w.How[4:])
		ms := g.permissions(p, id)
		if i >= len(ms) {
			return c, false
		}
		if ms[i].cost == "free" {
			c.Mana = ManaCost{}
		} else if ms[i].cost != "" {
			c, err = d.costOf(ms[i].cost)
		}
		if ms[i].any {
			c.Mana = ManaCost{Generic: c.Mana.CMC(), X: c.Mana.X, None: c.Mana.None}
		}
	case w.How == "any": // mana of any type can be spent
		c.Mana = ManaCost{Generic: c.Mana.CMC(), X: c.Mana.X, None: c.Mana.None}
	case isAlt && a.plus != "":
		var x Cost
		if x, err = parseCost(a.plus); a.plus != "0" {
			c.Parts = x.Parts
		}
	case isAlt:
		arg, _ := g.kwArg(id, g.def(id), w.How)
		args := strings.Split(arg, ":")
		if a.arg >= len(args) {
			return c, false
		}
		c, err = d.costOf(args[a.arg])
		if n, ok := strings.CutPrefix(at(args, 1), "ReduceCost$ "); ok && w.How == "Flashback" {
			c.Mana.Generic = max(0, c.Mana.Generic-g.amount(&rctx{src: g.ref(id), you: p, def: d}, n))
		}
		if w.How == "Foretell" && arg == "" { // given by another card: for {2} less
			c.Mana.Generic = max(0, c.Mana.Generic-2)
		}
		if w.How == "Miracle" && len(args) > 1 { // so much less
			n, _ := strconv.Atoi(args[1])
			c.Mana.Generic = max(0, c.Mana.Generic-n)
		}
	}
	if err != nil || c.Mana.None {
		return c, false
	}
	c.Mana.Generic += g.tax(id)
	if d.Spell != nil { // a spell ability's own Cost$ lists additional costs together with the mana cost
		c.Parts = append(slices.Clip(c.Parts), d.Spell.Cost.Parts...)
	}
	if w.How == "Web-slinging" {
		c.Parts = append(slices.Clip(c.Parts), CostPart{"Return", "1", "Creature.tapped"})
	} else if w.How == "Sneak" {
		c.Parts = append(slices.Clip(c.Parts), CostPart{"Return", "1", "Creature.attacking+unblocked"})
	} else if w.How == "Beam me up" {
		c.Parts = append(slices.Clip(c.Parts), CostPart{"Return", "1", "Creature.canBeBeamedUp"})
	}
	return c, true
}

// castBefore reports whether a player has cast a spell this turn of the kind that
// a static ability makes only the first of cheaper.
func (g *Game) castBefore(p int, l *live) bool {
	return slices.ContainsFunc(g.S.Players[p].Cast, func(r Ref) bool {
		// Whoever cast it controlled it then, wherever it is now.
		c := &g.S.Cards[r.I]
		was := c.Ctrl
		c.Ctrl = p
		defer func() { c.Ctrl = was }()
		if f, ok := l.P["ValidCard"]; ok && !getFilter(f).card(g, r.I, &l.rc) {
			return false
		}
		how := c.Cast
		if how == nil {
			how = c.Was
		}
		if how == nil && c.Last != nil {
			how = c.Last.Cast
		}
		v, ok := l.P["ValidSpell"]
		return !ok || g.actOK(v, act{id: r.I, d: g.def(r.I), it: &Item{Src: r, Ctrl: p, Cast: how}, by: p, kind: "Spell"}, &l.rc)
	})
}

// aimsAt is how many different targets a spell or ability has, or before they are chosen the
// most it could have, or the fewest.
func (g *Game) aimsAt(p, id int, d *CardDef, a *Ability, it *Item, ts []Ref, most bool) (n int) {
	if it != nil && len(it.Parts) > 0 {
		for i, r := range ts {
			if !slices.Contains(ts[:i], r) {
				n++
			}
		}
		return
	}
	if a == nil {
		a = d.Spell
	}
	for ; a != nil; a = a.Sub {
		if !a.P.has("ValidTgts") {
			continue
		}
		rc := &rctx{src: g.ref(id), you: p, def: a.Def, it: it}
		n += min(len(g.legalTargets(rc, a)), g.amount(rc, ternary(most, a.P.or("TargetMax", "1"), a.P.or("TargetMin", "1"))))
	}
	return
}

// guess stands for a spell that is not on the stack yet, with X and what is paid for it.
func guess(src Ref, p, x int, how string, opts ...string) *Item {
	return &Item{Kind: "spell", Src: src, Ctrl: p, X: x, Cast: &Cast{By: p, How: how, Opts: opts}}
}

// cheaper reports whether a spell that costs too much can be paid for by giving
// up something that makes it cost less.
func (g *Game) cheaper(p, id int, d *CardDef, full Cost, sp *spend) bool {
	src := g.ref(id)
	own := false // whether it says anything like that
	for _, s := range d.Statics {
		own = own || s.Mode == "ReduceCost" && s.P["ValidCard"] == "Card.Self" && (s.P.is("Relative") || s.P["ValidSpell"] == "Spell.Bargain")
	}
	for _, o := range g.optCosts(p, id, d) { // "you may pay 2 life. Those spells cost {G} less to cast if you do"
		if text, less, ok := strings.Cut(o.cost, "|"); ok {
			if x, err := d.costOf(text); err == nil && g.canPay(p, id, g.adjust(p, id, d, nil, full.plus(x).less(less), guess(src, p, 0, "", o.name)), sp) {
				return true
			}
		}
	}
	if !own {
		return false
	}
	for _, o := range g.optCosts(p, id, d) {
		if o.name == "Bargain" {
			x, err := d.costOf(o.cost)
			if err == nil && g.canPay(p, id, g.adjust(p, id, d, nil, full.plus(x), guess(src, p, 0, "", o.name)), sp) {
				return true
			}
		}
	}
	if full.Mana.X == 0 && full.hasX(d) {
		for x := 1; x <= 20; x++ {
			c := g.adjust(p, id, d, nil, full.withX(x), guess(src, p, x, ""))
			if !g.canPayParts(p, id, c) {
				break
			}
			if g.canPay(p, id, c, sp) {
				return true
			}
		}
	}
	return false
}

// adjustFor is adjust for a spell that could be cast in some way, like for its dash cost.
func (g *Game) adjustFor(how string, p, id int, d *CardDef, c Cost) Cost {
	defer func(was int, as Cast) { g.priced, g.asCast = was, as }(g.priced, g.asCast)
	g.priced, g.asCast = id+1, Cast{How: how}
	if down := altCosts[how].down; down != "" { // it costs what a face-down spell does
		x := &g.S.Cards[id]
		defer func(as string, was, side int) {
			x.As, x.Down, x.Side = as, was, side
			g.touch()
		}(x.As, x.Down, x.Side)
		x.As, x.Down, x.Side = down, p+1, 0
		g.touch()
	}
	return g.adjust(p, id, d, nil, c, nil)
}

// adjust applies what raises and lowers a cost. ts is what the spell or ability
// targets; before that is known, reductions for targets it could have count.
func (g *Game) adjust(p, id int, d *CardDef, a *Ability, c Cost, it *Item) Cost {
	up, down := 0, 0
	if z := g.S.Cards[id].Zone; a == nil && z != StackZone && z != Battlefield { // what a spell from there would cost
		defer func(was int, as Cast) { g.priced, g.asCast = was, as }(g.priced, g.asCast)
		how := ""
		if g.priced == id+1 {
			how = g.asCast.How
		}
		g.priced, g.asCast = id+1, Cast{From: z, By: p, How: how}
	}
	var ts []Ref
	if it != nil {
		for _, x := range it.Parts {
			ts = append(ts, x.Targets...)
		}
	}
	c.Mana.Pips = slices.Clone(c.Mana.Pips)
	c.Mana.Two = slices.Clone(c.Mana.Two)
	least := 0
	for _, mode := range []string{"RaiseCost", "ReduceCost"} {
		lower := mode == "ReduceCost"
		full := c.Mana.CMC() + up // a cost that is less than the least a reduction leaves stays so
		f := func(l *live) {
			if (l.P["Type"] == "Ability") != (a != nil) && l.P["Type"] != "" || !g.about(l, "ValidCard", g.ref(id)) || !g.about(l, "Activator", PlayerRef(p)) || l.P.has("Phases") && !g.inPhases(l.P["Phases"]) {
				return
			}
			if v, ok := l.P["ValidSpell"]; ok && !g.actOK(v, act{id: id, d: d, a: a, it: it, by: p, kind: ternary(a == nil, "Spell", "Activated")}, &l.rc) {
				return
			}
			if l.P.is("OnlyFirstSpell") && g.castBefore(p, l) {
				return
			}
			if v, ok := l.P["ValidTarget"]; ok {
				is := func(r Ref) bool {
					r = g.asCard(r)
					return r.K == "c" && getFilter(v).card(g, r.I, &l.rc) || r.K == "p" && getFilter(v).player(g, r.I, &l.rc)
				}
				spell := d.Spell
				if a != nil {
					spell = a
				}
				hit := slices.ContainsFunc(ts, is)
				if it == nil || len(it.Parts) == 0 { // the least it may cost: a target that makes it cheaper, and no dearer one if there is another
					for x := spell; x != nil; x = x.Sub {
						if !x.P.has("ValidTgts") || !lower && x.P.or("TargetMin", "1") == "0" {
							continue
						}
						rs := g.legalTargets(&rctx{src: g.ref(id), you: p}, x)
						if lower {
							hit = hit || slices.ContainsFunc(rs, is)
						} else {
							hit = hit || len(rs) > 0 && !slices.ContainsFunc(rs, func(r Ref) bool { return !is(r) })
						}
					}
				}
				if !hit {
					return
				}
			}
			rc := l.rc
			if l.P.is("Relative") {
				rc.src, rc.it = g.ref(id), it
				if x := d.Spell; it == nil && a == nil && lower && x != nil && x.P.has("TargetValidTargeting") { // it could be any of them
					rc.it = &Item{Src: g.ref(id), Ctrl: p, Parts: []Part{{Key: x.Key, Targets: g.legalTargets(&rctx{src: g.ref(id), you: p}, x)}}}
				}
			}
			n := 1
			v := l.P.or("Amount", "1")
			if perCard(v) {
				rc.def, rc.src, rc.host = g.rcDef(&l.rc), g.ref(id), refp(l.rc.src)
			}
			if g.rcDef(&l.rc).SVars[v] == "TargetedObjectsDistinct$Amount" {
				n = g.aimsAt(p, id, d, a, it, ts, lower)
			} else if !lower || v != "Undaunted" {
				n = g.amount(&rc, v)
			}
			if m, ok := l.P["MinMana"]; ok {
				least = max(least, min(full, g.amount(&rc, m)))
			}
			if col, ok := l.P["Color"]; ok || l.P.has("Cost") && !lower {
				if !ok {
					col = l.P["Cost"]
				}
				m, _ := ParseManaCost(col)
				for range max(1, ternary(l.P.has("Amount"), n, 1)) {
					if !lower {
						c.Mana = c.Mana.add(m)
						if x, err := parseCost(col); err == nil {
							c.Parts = append(slices.Clip(c.Parts), x.Parts...)
						}
						continue
					}
					for _, pip := range m.Pips {
						i := slices.Index(c.Mana.Pips, pip)
						if i < 0 { // half of a hybrid symbol will do
							i = slices.IndexFunc(c.Mana.Pips, func(x uint8) bool { return x&pip != 0 && x&phyrexian == 0 })
						}
						if i >= 0 {
							c.Mana.Pips = slices.Delete(c.Mana.Pips, i, i+1)
						} else if !l.P.is("IgnoreGeneric") { // what is more than its coloured mana comes off the rest
							down++
						}
					}
					down += m.Generic
				}
				return
			}
			if lower {
				down += n
			} else {
				up += max(0, n) // one more for each target but the first, and there may be none
			}
		}
		if a == nil {
			g.eachStaticOn(mode, p, id, d, f)
		} else {
			g.eachStatic(mode, f)
			if a.P.is("PowerUp") && lower && g.S.Cards[id].Since == g.S.Turn && g.S.Cards[id].Zone == Battlefield {
				for _, pip := range d.Cost.Pips {
					if i := slices.Index(c.Mana.Pips, pip); i >= 0 {
						c.Mana.Pips = slices.Delete(c.Mana.Pips, i, i+1)
					} else {
						down++
					}
				}
				down += d.Cost.Generic
			}
			if a.P.has("RaiseCost") && !lower {
				up += g.amount(&rctx{src: g.ref(id), you: p, def: a.Def}, a.P["RaiseCost"])
			}
			if a.P.has("ReduceCost") && lower {
				rc := &rctx{src: g.ref(id), you: p, def: a.Def, it: it}
				n := g.amount(rc, a.P["ReduceCost"])
				if x := a.Def.SVars[a.P["ReduceCost"]]; it == nil && (strings.HasPrefix(x, "Targeted$") || strings.HasPrefix(x, "AllTargeted$")) { // it could be any of them
					for _, r := range g.legalTargets(&rctx{src: g.ref(id), you: p}, a) {
						rc.it = &Item{Src: g.ref(id), Ctrl: p, Parts: []Part{{Key: a.Key, Targets: []Ref{r}}}}
						n = max(n, g.amount(rc, a.P["ReduceCost"]))
					}
				}
				if it == nil && a.Sub != nil && strings.Contains(a.Def.SVars["Y"], "AllTargeted$") { // or any two of them
					at := &rctx{src: g.ref(id), you: p}
					first, second := g.legalTargets(at, a), g.legalTargets(at, a.Sub)
					for _, r := range first[:min(8, len(first))] {
						for _, t := range second[:min(8, len(second))] {
							if r != t {
								rc.it = &Item{Src: g.ref(id), Ctrl: p, Parts: []Part{{Key: a.Key, Targets: []Ref{r}}, {Key: a.Sub.Key, Targets: []Ref{t}}}}
								n = max(n, g.amount(rc, a.P["ReduceCost"]))
							}
						}
					}
				}
				down += n
			}
		}
	}
	if a == nil && !strings.HasPrefix(d.Key, "facedown") {
		if x, ok := g.kwArg(id, d, "Affinity"); ok {
			f, _, _ := strings.Cut(x, ":")
			switch f {
			case "Affinity":
				f = "Permanent.withAffinity"
			case "Outlaw", "Historic":
				f = "Permanent." + f
			}
			down += g.countValid(&rctx{src: g.ref(id), you: p}, f+map[bool]string{true: "+", false: "."}[strings.Contains(f, ".")]+"YouCtrl", Battlefield)
		}
		if _, ok := g.kwArg(id, d, "Undaunted"); ok {
			down++
		}
	}
	have := c.Mana.Generic + up
	c.Mana.Generic = max(0, have-down)
	if t := c.Mana.CMC(); t < least {
		c.Mana.Generic += least - t
	}
	if a == nil {
		g.eachStaticOn("SetCost", p, id, d, func(l *live) { // no less than that
			if n := g.amount(&l.rc, l.P["Amount"]); g.about(l, "ValidCard", g.ref(id)) && l.P.is("RaiseTo") && c.Mana.CMC() < n {
				c.Mana.Generic += n - c.Mana.CMC()
			}
		})
	}
	return c
}

func at(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return ""
}

// less takes what w pays for off a cost. Its colours pay for the same colours,
// and whatever they do not find goes towards the generic part.
func (m ManaCost) less(w ManaCost) ManaCost {
	n := w.Generic
	m.Pips = slices.Clone(m.Pips)
	for _, p := range w.Pips {
		if i := slices.Index(m.Pips, p); i >= 0 {
			m.Pips = slices.Delete(m.Pips, i, i+1)
		} else {
			n++
		}
	}
	m.Generic = max(0, m.Generic-n)
	return m
}

// given is an additional cost of any number of cards, each of which makes the spell
// cost less: "you may exile any number of white cards from your hand".
type given struct {
	what  string
	tap   bool // creatures are tapped for it
	worth int
}

var giving = regexp.MustCompile(`Mode\$ RaiseCost \| ValidCard\$ Card\.Self \| Type\$ Spell \| Cost\$ (ExileFromHand|tapXType)<\w+/([^/>]+)`)

func (d *CardDef) parseGiven(l *lines) {
	for i, a := range l.abil {
		if !strings.Contains(a, "Announce$ Exiled") && !strings.Contains(a, "Announce$ Tapped") {
			continue
		}
		for j, x := range l.stat {
			if m := giving.FindStringSubmatch(x); m != nil && j+1 < len(l.stat) && strings.Contains(l.stat[j+1], "Mode$ ReduceCost | ValidCard$ Card.Self") {
				d.Gives = &given{m[2], m[1] == "tapXType", ternary(m[1] == "tapXType", 1, 2)}
				l.abil = slices.Clone(l.abil)
				l.abil[i] = strings.NewReplacer("Announce$ Exiled | ", "", "Announce$ Tapped | ", "").Replace(a)
				l.stat = slices.Delete(slices.Clone(l.stat), j, j+2)
				return
			}
		}
	}
}

// givables are the cards that could be given for a spell, those that make mana last.
func (g *Game) givables(p, id int, d *CardDef, sp *spend) (out []int) {
	t := d.Gives
	if t == nil {
		return
	}
	rc := &rctx{src: g.ref(id), you: p}
	if !t.tap {
		return slices.DeleteFunc(g.matching(rc, t.what+ternary(strings.Contains(t.what, "."), "+", ".")+"YouOwn", Hand), func(x int) bool { return x == id })
	}
	var late []int
	srcs := g.manaSources(p, -1, sp)
	for _, x := range g.matching(rc, t.what+".YouCtrl+untapped", Battlefield) {
		if slices.ContainsFunc(srcs, func(s manaSource) bool { return s.card == x }) {
			late = append(late, x)
		} else {
			out = append(out, x)
		}
	}
	return append(out, late...)
}

// payableGiving is canPay for a spell that cards can be given for.
func (g *Game) payableGiving(p, id int, d *CardDef, c Cost, sp *spend) bool {
	if g.canPay(p, id, c, sp) {
		return true
	}
	ids := g.givables(p, id, d, sp)
	for i, x := range ids {
		if d.Gives.tap {
			defer func(was bool) { g.S.Cards[x].Tapped = was; g.touch() }(g.S.Cards[x].Tapped)
			g.S.Cards[x].Tapped = true
			g.touch()
		}
		y := c
		y.Mana = c.Mana.less(ManaCost{Generic: d.Gives.worth * (i + 1)})
		if g.canPay(p, id, y, sp) {
			return true
		}
	}
	return false
}

// helpers are the permanents that Emerge or Offering can sacrifice, or that
// Harmonize can tap, to make a spell cheaper, and worth is by how much.
func (g *Game) helpers(p, id int, how string) (ids []int, worth func(id int) ManaCost) {
	switch how {
	case "Emerge":
		return g.givable(g.matching(&rctx{you: p, src: g.ref(id)}, "Creature.YouCtrl", Battlefield), p, true), func(id int) ManaCost { return ManaCost{Generic: g.CMC(id)} }
	case "Harmonize":
		return g.matching(&rctx{you: p, src: g.ref(id)}, "Creature.YouCtrl+untapped", Battlefield), func(id int) ManaCost { return ManaCost{Generic: max(0, g.Chars(id).P)} }
	case "Offering":
		f, _ := g.kwArg(id, g.def(id), how)
		return g.givable(g.matching(&rctx{you: p, src: g.ref(id)}, f+".YouCtrl", Battlefield), p, true), func(id int) ManaCost { return g.def(id).Cost }
	}
	return nil, nil
}

// offerings are the permanents whose sacrifice makes a cost payable.
func (g *Game) offerings(p, id int, ids []int, worth func(int) ManaCost, c Cost, sp *spend) (out []int) {
	for _, x := range ids {
		y := c
		y.Mana = c.Mana.less(worth(x))
		was := g.S.Cards[x].Tapped
		g.S.Cards[x].Tapped = true // it will not be there to make mana
		g.touch()
		if g.canPay(p, id, y, sp) {
			out = append(out, x)
		}
		g.S.Cards[x].Tapped = was
		g.touch()
	}
	return
}

// fast reports whether a card could be cast at a time when only instants can.
func (g *Game) fast(p, id int, w way) bool {
	d := g.face(id, w)
	a := altCosts[w.How]
	if a.slow {
		return false
	}
	if a.fast || d.Is("Instant") || g.side(id, w.Side).Is("Instant") && a.down != "" || d.base.Has(Flash) || a.down == "" && g.Chars(id).Has(Flash) {
		return true
	}
	if how, ok := strings.CutPrefix(w.How, "may:"); ok || w.How == "" {
		for i, m := range g.permissions(p, id) {
			if m.flash && (ok && how == strconv.Itoa(i) || !ok && !m.price && g.S.Cards[id].Zone != Hand && g.S.Cards[id].Zone != CommandZone) {
				return true
			}
		}
	}
	return g.anyStaticOn("CastWithFlash", p, id, d, func(l *live) bool {
		return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Caster", PlayerRef(p)) && (!l.P.has("Phases") || g.inPhases(l.P["Phases"])) && !(l.P.is("FoesTurn") && g.S.Active == p) &&
			(!l.P.has("ValidSA") || g.actOK(l.P["ValidSA"], act{id: id, d: d, kind: "Spell", by: p}, &l.rc))
	})
}

// flashCost is an extra cost that lets a card be cast as though it had flash, which
// may be one that is optional otherwise, as the name says.
func (g *Game) flashCost(p, id int, d *CardDef) (name, cost string, ok bool) {
	if s, ok := g.kwArg(id, d, "Teamwork"); ok && g.flashIf(p, id, d, "Spell.Teamwork") {
		return "Teamwork", "Crew<" + s + "/Creature>", true
	}
	if g.flashIf(p, id, d, flashX) {
		return "Flash", "0", true
	}
	if g.flashOn(p, id, d) != "" {
		return "Flash", "0", true
	}
	if _, ok := g.kwArg(id, d, "MayFlashSac"); ok {
		return "Flash", "0", true
	}
	cost, ok = g.kwArg(id, d, "MayFlashCost")
	return "Flash", cost, ok
}

// flashOn is what a card has to target to be cast as though it had flash, if there
// is such a thing to target: "if it targets a commander".
func (g *Game) flashOn(p, id int, d *CardDef) (valid string) {
	g.anyStaticOn("CastWithFlash", p, id, d, func(l *live) bool {
		f, ok := strings.CutPrefix(l.P["ValidSA"], "Spell.IsTargeting Valid ")
		if !ok || d.Spell == nil || !g.about(l, "ValidCard", g.ref(id)) || !g.about(l, "Caster", PlayerRef(p)) {
			return false
		}
		_, props, _ := strings.Cut(f, ".")
		var alts []string
		for _, x := range strings.Split(d.Spell.P["ValidTgts"], ",") {
			alts = append(alts, x+ternary(strings.Contains(x, "."), "+", ".")+props)
		}
		v := strings.Join(alts, ",")
		if len(g.legalTargets(&rctx{src: g.ref(id), you: p}, d.Spell.cloneWith("ValidTgts", v))) == 0 {
			return false
		}
		valid = v
		return true
	})
	return
}

// flashX is the condition of a card that has flash if X is small.
const flashX = "Spell.XCostLE3"

// flashIf tells whether a card has flash provided that it is cast in a certain way.
func (g *Game) flashIf(p, id int, d *CardDef, how string) bool {
	return g.anyStaticOn("CastWithFlash", p, id, d, func(l *live) bool {
		return l.P["ValidSA"] == how && g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Caster", PlayerRef(p))
	})
}

// hushed reports whether a spell with split second is on the stack, so that
// nothing but mana abilities can be used.
func (g *Game) hushed() bool {
	for i := range g.S.Stack {
		if it := &g.S.Stack[i]; it.Kind == "spell" {
			if _, ok := g.kwArg(it.Src.I, g.def(it.Src.I), "Split second"); ok {
				return true
			}
		}
	}
	return false
}

// cmcLimit is the highest mana value of what a player may still cast, perhaps by
// how many lands they have themselves.
func (g *Game) cmcLimit(l *live, p int) int {
	if l.P["cmcGT"] == "Land" {
		return g.countValid(&rctx{you: p}, "Land.YouCtrl", Battlefield)
	}
	return g.amount(&l.rc, l.P["cmcGT"])
}

// castableNow reports whether a card could be cast now, apart from timing.
func (g *Game) castableNow(p, id int, w way) bool { return g.castableWith(p, id, w, "") }

// castableWith is castableNow with one of the alternates, or with "" any of them,
// and perhaps with costs to be paid on top.
func (g *Game) castableWith(p, id int, w way, alt string, extra ...string) bool {
	d := g.face(id, w)
	if d.Is("Land") || g.hushed() || g.anyStaticOn("CantBeCast", p, id, d, func(l *live) bool {
		if n, ok := l.P["NumLimitEachTurn"]; ok && g.S.Players[p].Spells < g.amount(&l.rc, n) {
			return false
		}
		return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Caster", PlayerRef(p)) && (!l.P.has("Origin") || zoneIn(l.P["Origin"], g.S.Cards[id].Zone)) &&
			(!l.P.is("OnlySorcerySpeed") || !g.sorceryTime(p)) && (!l.P.has("Phases") || g.inPhases(l.P["Phases"])) && (!l.P.has("cmcGT") || d.Cost.CMC() > g.cmcLimit(l, p))
	}) {
		return false
	}
	if d.Is("Legendary") && (d.Is("Sorcery") || d.Is("Instant")) && len(g.matching(&rctx{you: p}, "Creature.Legendary+YouCtrl,Planeswalker.Legendary+YouCtrl", Battlefield)) == 0 {
		return false // only those who control a legendary creature or planeswalker can cast it
	}
	if s := d.Spell; s != nil && (!g.inTime(s.P) || !g.presentOK(&rctx{src: g.ref(id), you: p, def: s.Def}, s.P)) {
		return false // "cast this spell only ..."
	}
	c, ok := g.castCost(p, id, w)
	if !ok {
		return false
	}
	if n, ok := strings.CutPrefix(w.How, "may:"); ok {
		i, _ := strconv.Atoi(n)
		m := g.permissions(p, id)[i]
		if extra = append(extra, m.raise); m.after != "" && !d.fits(m.after) {
			return false
		}
	}
	for _, r := range extra {
		if r != "" {
			if x, err := d.costOf(r); err == nil {
				c = c.plus(x)
			}
		}
	}
	if d.Spell != nil && d.Spell.API == "Charm" { // the cheapest mode
		best := -1
		for _, m := range d.Spell.Modes {
			if v, ok := m.P["ModeCost"]; ok {
				if x, err := parseCost(v); err == nil && (best < 0 || x.Mana.CMC() < best) && g.targetable(p, id, m, true) {
					best = x.Mana.CMC()
				}
			}
		}
		c.Mana.Generic += max(0, best)
	}
	alts := g.alternates(p, id, d)
	if alt != "" {
		alts = []string{alt}
	}
	if alts != nil && len(alts) == 0 {
		return false
	}
	full := c
	c = g.adjustFor(w.How, p, id, d, c)
	if ids, worth := g.helpers(p, id, w.How); worth != nil {
		if w.How != "Harmonize" && len(ids) == 0 {
			return false
		}
		if w.How == "Offering" { // which is best depends on what mana there is
			if ids = g.offerings(p, id, ids, worth, c, &spend{id: id, d: d, w: w}); len(ids) == 0 {
				return false
			}
		}
		best := ManaCost{}
		for _, x := range ids {
			if m := worth(x); m.CMC() > best.CMC() || w.How == "Offering" {
				best = m
			}
		}
		c.Mana = c.Mana.less(best)
	}
	if sp := (&spend{id: id, d: d, w: w}); !g.payableGiving(p, id, d, c, sp) && !g.cheaper(p, id, d, full, sp) || len(alts) > 0 && !slices.ContainsFunc(alts, func(a string) bool {
		x, err := d.costOf(a[2:])
		return err == nil && g.canPay(p, id, c.plus(x), &spend{id: id, d: d, w: w})
	}) {
		return false
	}
	if w.How == "Mutate" && !g.targetable(p, id, d.Ability("V:Mutate"), true) {
		return false
	}
	if w.How == "Mutate" || w.How == "Overload" || w.How == "Bestow" || strings.HasPrefix(d.Key, "facedown") {
		return true
	}
	if d.Spell == nil || g.targetable(p, id, d.Spell, d.Is("Instant") || d.Is("Sorcery")) {
		return true
	}
	card := &g.S.Cards[id]
	defer func(was *Cast) { card.Cast = was }(card.Cast)
	for _, o := range g.optCosts(p, id, d) { // it may have other targets if more is paid
		text, _, _ := strings.Cut(o.cost, "|")
		var x Cost
		if o.cost != "" {
			var err error
			if x, err = d.costOf(text); err != nil {
				continue
			}
		}
		card.Cast = &Cast{Opts: []string{o.name}}
		if g.canPay(p, id, c.plus(x), &spend{id: id, d: d, w: w}) && g.targetable(p, id, d.Spell, true) {
			return true
		}
	}
	return false
}

// alternates lists the affordable choices of "as an additional cost, do this or
// that". It is nil for a card that has no such cost.
func (g *Game) alternates(p, id int, d *CardDef) (out []string) {
	for _, k := range d.Keywords {
		if s, ok := strings.CutPrefix(k, "AlternateAdditionalCost:"); ok {
			out = []string{}
			for i, c := range strings.Split(s, ":") {
				if x, err := d.costOf(c); err == nil && g.canPayParts(p, id, x) {
					out = append(out, strconv.Itoa(i+1)+" "+c)
				}
			}
		}
	}
	return
}

// optCost is an additional cost that may be paid.
type optCost struct {
	name, cost string
	many       bool
}

func (g *Game) optCosts(p, id int, d *CardDef) (out []optCost) {
	var ks []string
	ks = append(ks, d.Keywords...)
	for _, e := range g.Chars(id).Extra {
		if e.K == "K" {
			ks = append(ks, strings.TrimPrefix(e.Def, "kw:"))
		}
	}
	for _, k := range ks {
		n, arg, _ := strings.Cut(k, ":")
		switch n {
		case "Kicker":
			for i, c := range strings.Split(arg, ":") {
				out = append(out, optCost{"Kicker " + strconv.Itoa(i+1), c, false})
			}
		case "Multikicker", "Replicate", "Squad":
			out = append(out, optCost{n, arg, true})
		case "Buyback", "Entwine", "Offspring":
			out = append(out, optCost{n, arg, false})
		case "Bargain":
			out = append(out, optCost{n, "Sac<1/Artifact;Enchantment;Permanent.token>", false})
		case "Casualty":
			out = append(out, optCost{n, ternary(strings.HasPrefix(arg, "X"), "Sac<1/Creature>", "Sac<1/Creature.powerGE"+arg+">"), false})
		case "Conspire":
			out = append(out, optCost{n, "tapXType<2/Creature.sharesColorWith>", false})
		case "Gift":
			out = append(out, optCost{n, "", false})
		case "Teamwork":
			out = append(out, optCost{n, "Crew<" + arg + "/Creature>", false})
		}
	}
	g.eachStaticOn("OptionalCost", p, id, d, func(l *live) {
		if g.about(l, "ValidCard", g.ref(id)) && g.about(l, "ValidPlayer", PlayerRef(p)) && g.about(l, "Activator", PlayerRef(p)) &&
			(!l.P.has("ValidSA") || g.actOK(l.P["ValidSA"], act{id: id, d: d, kind: "Spell", by: p}, &l.rc)) {
			c := l.P["Cost"]
			if v, ok := l.P["ReduceColor"]; ok {
				c += "|" + v
			}
			out = append(out, optCost{"Optional", c, false})
		}
	})
	return
}

// readOnCast are the keywords that this file reads, which need no abilities of their own.
var readOnCast = map[string]string{ // to the kinds of their arguments
	"Kicker": "cost,cost", "Multikicker": "cost", "Buyback": "cost", "Entwine": "cost", "Bargain": "", "Strive": "cost", "Escalate": "cost", "Fuse": "", "Offering": "valid", "Rebound": "", "Cipher": "", "Spree": "", "Tiered": "",
	"AlternateAdditionalCost": "cost,cost,cost,cost", "MayFlashCost": "cost", "Convoke": "", "Improvise": "", "Delve": "", "Affinity": "valid,text", "Undaunted": "", "Teamwork": "num", "MayEffectFromOpeningHand": "text,text",
	"Splice": "valid,cost", "Flashback": "cost,less,text", "Beam me up": "cost", "Harmonize": "cost", "Jump-start": "", "Retrace": "", "Aftermath": "", "Escape": "cost", "Disturb": "cost", "Mayhem": "cost", "Overload": "cost", "Cleave": "cost", "Emerge": "cost",
	"Spectacle": "cost", "Surge": "cost", "Prowl": "cost", "Freerunning": "cost", "Web-slinging": "cost", "More Than Meets the Eye": "cost", "Bestow": "cost", "Mutate": "cost", "Sneak": "cost", "Prototype": "cost,text,text",
}

func (c Cost) plus(o Cost) Cost {
	return Cost{Mana: c.Mana.add(o.Mana), Tap: c.Tap || o.Tap, Untap: c.Untap || o.Untap, Parts: slices.Concat(c.Parts, o.Parts), Least: max(c.Least, o.Least), Most: max(c.Most, o.Most)}
}

// less takes away a mana symbol for each color that a list names.
func (c Cost) less(colors string) Cost {
	for _, x := range names(colors) {
		if i := slices.Index(c.Mana.Pips, colorOf(x)); i >= 0 {
			c.Mana.Pips = slices.Delete(slices.Clone(c.Mana.Pips), i, i+1)
		}
	}
	return c
}

// cast puts a card on the stack and pays for it. cancel allows the player to
// take the whole thing back, which only makes sense when nothing else is going on.
func (g *Game) cast(p, id int, w way, cancel bool) {
	s := g.S
	d := g.face(id, w)
	cost, ok := g.castCost(p, id, w)
	if !ok {
		panic(undo{ErrIllegal})
	}
	info := &Cast{By: p, From: s.Cards[id].Zone, How: w.How, Nth: s.Players[p].Spells + 1}
	with, surcharge, needFlash := "", "", !g.sorceryTime(p) && cancel && !g.fast(p, id, w)
	if needFlash {
		if with, surcharge, ok = g.flashCost(p, id, d); !ok {
			panic(undo{ErrIllegal})
		}
		if g.flashIf(p, id, d, flashX) {
			cost.Most = 3
		}
	}
	raise := "" // what a permission to play it costs on top
	if n, ok := strings.CutPrefix(w.How, "may:"); ok {
		i, _ := strconv.Atoi(n)
		m := g.permissions(p, id)[i]
		raise = m.raise
		if f := cmcMost.FindStringSubmatch(m.after); f != nil && cost.Mana.X > 0 { // it has to be as cheap with its X
			n, _ := strconv.Atoi(f[1])
			if cost.Most = (n - d.Cost.CMC()) / d.Cost.X; cost.Most <= 0 {
				cost.Most = -1
			}
		}
		w.Exile = w.Exile || m.exile
		if m.src >= 0 {
			s.Cards[m.src].Used = bump(s.Cards[m.src].Used, m.key)
			info.Via = m.src + 1
		}
	}
	alts := g.alternates(p, id, d)
	if can := slices.DeleteFunc(slices.Clone(alts), func(a string) bool { return !g.castableWith(p, id, w, a) }); len(can) > 0 {
		alts = can
	}
	sp := &spend{id: id, d: d, w: w}
	it := Item{Kind: "spell", Def: d.Key, Ctrl: p, Exile: w.Exile, Text: d.Name}
	as, drawn := s.Cards[id].As, s.Cards[id].Did&WasDrawn
	down := altCosts[w.How].down
	if down != "" && s.Cards[id].Zone == Hand {
		g.asked = p + 1
		g.slips(p, id)
	}
	ready := s.Cards[id].marked("readied")
	g.put(id, StackZone, false)
	c := &s.Cards[id]
	c.Ctrl, c.Side, c.As, c.Cast, c.Did = p, w.Side, as, info, drawn
	c.mark("readied", ready)
	if w.How == "Fuse" || w.How == "Prototype" {
		c.As = d.Key
	}
	g.touch()
	if down != "" {
		c.As, c.Down, c.Side = down, p+1, 0
	}
	it.Src = g.ref(id)
	add := func(name, text string) {
		x, err := d.costOf(text)
		if err != nil {
			panic(undo{ErrIllegal})
		}
		cost = cost.plus(x)
		info.Opts = append(slices.Clone(info.Opts), name)
	}
	if surcharge != "" {
		add(with, surcharge)
	}
	if raise != "" {
		add("Raise", raise)
	}
	if len(alts) > 0 {
		var labels []string
		for _, a := range alts {
			labels = append(labels, costText(a[2:]))
		}
		a := alts[g.chooseN(p, "extra cost", d.Name+": choose an additional cost", it.Src, labels)]
		add("Alternate "+a[:1], a[2:])
	}
	for _, o := range g.optCosts(p, id, d) {
		if o.name == with { // paid already
			continue
		}
		for n := 0; n < 20; n++ {
			text, less, _ := strings.Cut(o.cost, "|")
			x, err := d.costOf(text)
			if err != nil {
				break
			}
			if o.cost == "" {
				x = Cost{}
			}
			prompt := "Pay " + strings.TrimRight(o.name, " 12") + " (" + costText(strings.ReplaceAll(text, "CardManaCost", d.CostStr)) + ")?"
			switch o.name {
			case "Gift":
				prompt = ternary(len(s.Players) == 2, "Promise your opponent the gift?", "Promise an opponent the gift?")
			case "Optional", "Bargain", "Casualty", "Conspire", "Teamwork":
				prompt = d.Name + ": pay the additional cost (" + o.name + ")?"
			}
			if !g.canPay(p, id, g.adjust(p, id, d, nil, cost.plus(x).less(less), guess(it.Src, p, 0, w.How, append(slices.Clone(info.Opts), o.name)...)), sp) || !g.yes(p, "kicker", prompt, it.Src, cancel) {
				break
			}
			cost = cost.plus(x)
			info.Opts = append(slices.Clone(info.Opts), o.name)
			cost = cost.less(less)
			if !o.many {
				break
			}
		}
	}
	for _, o := range g.optCosts(p, id, d) { // "if you revealed a Dragon card or controlled a Dragon as you cast this spell"
		if t, ok := strings.CutPrefix(o.cost, "Reveal<1/"); ok && o.name == "Optional" &&
			(info.times("Optional") > 0 || g.countValid(&rctx{src: it.Src, you: p}, strings.TrimSuffix(t, ">")+".YouCtrl", Battlefield) > 0) {
			info.Opts = append(slices.Clone(info.Opts), "Presence")
		}
	}
	var cut ManaCost
	if ids, worth := g.helpers(p, id, w.How); len(ids) > 0 {
		lo := ternary(w.How == "Harmonize", 0, 1)
		if w.How == "Offering" {
			ids = g.offerings(p, id, ids, worth, g.adjustFor(w.How, p, id, d, cost), sp)
		}
		for _, x := range g.chooseFrom(Decision{Player: p, Why: ternary(lo == 1, "sacrifice", "crew"), Prompt: d.Name + ": " + ternary(lo == 1, "sacrifice something to pay less", "tap a creature to pay less"),
			Min: lo, Max: 1, Cancel: cancel, Harm: true, Source: &it.Src}, ids) {
			cut = worth(x)
			if lo == 1 {
				info.Fed = refp(g.ref(x))
				g.sacrifice(x)
			} else {
				g.tap(x)
			}
		}
	}
	if ids := g.givables(p, id, d, sp); len(ids) > 0 {
		verb := ternary(d.Gives.tap, "tap", "exile")
		for _, x := range g.chooseFrom(Decision{Player: p, Why: "crew", Prompt: d.Name + ": " + verb + " any number of these to pay {" + strconv.Itoa(d.Gives.worth) + "} less for each",
			Min: 0, Max: len(ids), Cancel: cancel, Harm: true, Source: &it.Src}, ids) {
			cut.Generic += d.Gives.worth
			if d.Gives.tap {
				g.tap(x)
			} else {
				g.put(x, Exile, false)
			}
		}
	}
	if cost.hasX(d) {
		it.X = g.chooseX(p, it.Src, cost, sp, cancel, func(c Cost, x int) Cost {
			c = g.adjust(p, id, d, nil, c, guess(it.Src, p, x, w.How, info.Opts...))
			c.Mana = c.Mana.less(cut)
			return c
		})
		cost = cost.withX(it.X)
		c.X = it.X
	}
	it.Cast = info
	switch {
	case down != "" || w.How == "Overload" && d.Spell == nil:
	case w.How == "Overload":
		it.Parts = flatten(d.Spell)
	case w.How == "Bestow" || w.How == "Mutate":
		g.buildParts(&it, d.Ability("V:"+w.How), cancel)
		it.Def = d.Key
	case d.Spell != nil:
		spell := d.Spell
		if needFlash {
			if f := g.flashOn(p, id, d); f != "" {
				spell = spell.cloneWith("ValidTgts", f)
			}
		}
		g.buildParts(&it, spell, cancel)
		if x, ok := g.splice(&it, d, cost, sp, cancel); ok {
			cost = x
		}
	}
	if w.How == "Awaken" {
		g.buildParts(&it, d.Ability("V:KwAwaken"), cancel)
	}
	for _, x := range g.extraByChoice(&it, d) {
		cost = cost.plus(x)
	}
	if d.xByTargets() {
		cost = cost.withX(g.amount(&rctx{src: it.Src, you: p, it: &it, def: d}, "X"))
	}
	cost = g.adjust(p, id, d, nil, cost, &it)
	cost.Mana = cost.Mana.less(cut)
	paid, r := g.payAll(p, id, cost, cancel, sp)
	paid = append(slices.Clip(paid), r.delved...)
	it.Paid = paid
	info.Paid, info.Mana, info.Colors, info.Life, info.Snow, info.Each, info.Helped, info.Srcs = paid, r.n, r.colors, r.life, r.snow, r.each, r.helped, r.srcs
	it.Sure = slices.ContainsFunc(r.sure, func(x spentTrigger) bool {
		of, not := strings.CutPrefix(x.Key, "!") // either True or !Permanent
		return of == "True" || getFilter(of).card(g, id, &rctx{src: x.src, you: p, def: x.Def}) != not
	})
	for _, x := range r.plus {
		if k, f, ok := strings.Cut(x.Key, "_"); ok && strings.HasPrefix(k, "KW:") {
			if g.maySpend(f, sp, &rctx{src: x.src, you: p, def: x.Def}) && !slices.Contains(info.Plus, k) {
				info.Plus = append(info.Plus, k)
			}
			continue
		}
		w := strings.Split(x.Key, "_")
		rc := &rctx{src: x.src, you: p, def: x.Def}
		if getFilter(w[0]).card(g, id, rc) {
			info.Plus = append(info.Plus, x.Def.Key+"_"+x.Key)
		}
	}
	info.Storm = 1
	for i := range s.Players {
		info.Storm += s.Players[i].Spells
	}
	g.S.Cards[id].Cast = info
	if m := g.commander(id); m != nil && info.From == CommandZone {
		m.Casts++
	}
	g.push(it)
	if w.How == "Bestow" {
		g.touch() // the spell is an Aura now
	}
	s.Players[p].Spells++
	s.Players[p].Casts++
	s.Players[p].Cast = append(slices.Clip(s.Players[p].Cast), g.ref(id))
	s.Players[p].Sides = append(slices.Clip(s.Players[p].Sides), s.Cards[id].Side)
	s.Players[p].Froms = append(slices.Clip(s.Players[p].Froms), info.From)
	n := s.Stack[len(s.Stack)-1].ID
	g.fire(Event{Mode: "SpellCast", Card: &it.Src, Player: p, From: info.From, Item: n, Aims: it.aims()})
	for _, t := range r.then {
		g.pull(t.Def.trigger(t.Key), rctx{src: t.src, you: p, def: t.Def}, Event{Mode: "SpellCast", Card: &it.Src, Player: p, From: info.From, Item: n}, nil)
	}
	g.trigger(Event{Mode: "SpellCastOrCopy", Card: &it.Src, Player: p, From: info.From, Item: n})
	g.trigger(Event{Mode: "SpellAbilityCast", Card: &it.Src, Player: p, From: info.From, Item: n, Seq: s.Seq})
	s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { // "the next spell you cast" was this one
		if l.Cast == "" {
			return false
		}
		rc := g.lastingCtx(&l)
		return getFilter(l.Cast).card(g, id, &rc)
	})
	g.touch()
	g.targeted(s.Stack[len(s.Stack)-1])
	g.expend(p, r.n)
	if needFlash {
		if _, ok := g.kwArg(id, d, "MayFlashSac"); ok {
			was := it.Src.next() // the permanent that it becomes
			g.last(Lasting{Item: Item{Kind: "trigger", Def: "rules", Src: was, Ctrl: p, Text: d.Name + " trigger"}, Trigs: []string{"V:FlashSac"}, Once: true, Turn: s.Turn, Until: "perm"})
		}
	}
}

// splice lets a player reveal cards from their hand to add their instructions to
// a spell that is being cast. It returns the cost with what that takes.
func (g *Game) splice(it *Item, d *CardDef, cost Cost, sp *spend, cancel bool) (Cost, bool) {
	p := it.Ctrl
	used := []int{it.Src.I}
	for {
		var can []int
		costs := map[int]Cost{}
		for _, id := range g.S.Players[p].Hand {
			arg, ok := g.kwArg(id, g.def(id), "Splice")
			onto, text, _ := strings.Cut(arg, ":")
			if !ok || slices.Contains(used, id) || !slices.ContainsFunc(strings.Split(onto, ","), d.Is) || !g.targetable(p, it.Src.I, g.def(id).Spell, true) {
				continue
			}
			x, err := g.def(id).costOf(text)
			if err != nil || !g.canPay(p, it.Src.I, g.adjust(p, it.Src.I, d, nil, cost.plus(x), it), sp) {
				continue
			}
			can, costs[id] = append(can, id), cost.plus(x)
		}
		if len(can) == 0 {
			return cost, len(used) > 1
		}
		got := g.chooseFrom(Decision{Player: p, Why: "splice", Prompt: d.Name + ": splice a card onto it?", Max: 1, Cancel: cancel, Source: &it.Src}, can)
		if len(got) == 0 {
			return cost, len(used) > 1
		}
		used, cost = append(used, got[0]), costs[got[0]]
		g.reveal(p, got, 0)
		it.Def += splicedOn + g.defKey(got[0])
		g.buildParts(it, g.DB.Get(it.Def).Ability("V:Splice"+strconv.Itoa(len(used)-1)), cancel)
	}
}

// extraByChoice is what the modes and targets that were picked add to a cost.
func (g *Game) extraByChoice(it *Item, d *CardDef) (out []Cost) {
	modes, targets := 0, 0
	for _, x := range it.Parts {
		a := g.DB.Get(it.Def).Ability(x.Key)
		if a == nil {
			continue
		}
		if v, ok := a.P["ModeCost"]; ok {
			if c, err := parseCost(v); err == nil {
				out = append(out, c)
			}
		}
		if d.Spell != nil && slices.Contains(d.Spell.Modes, a) {
			modes++
		}
		targets += len(x.Targets)
	}
	per := func(k string, n int) {
		if v, ok := d.kwArg(k); ok {
			c, _ := parseCost(v)
			for range max(0, n) {
				out = append(out, c)
			}
		}
	}
	per("Escalate", modes-1)
	per("Strive", targets-1)
	return
}
