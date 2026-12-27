package engine

import (
	"slices"
	"strconv"
	"strings"
)

// Chars is what a card is right now, after every continuous effect.
type Chars struct {
	P      int      `json:"p"`
	T      int      `json:"t"`
	Types  []string `json:"types,omitempty"`
	Colors uint8    `json:"col,omitempty"`
	KW     KW       `json:"kw,omitempty"`
	Text   []string `json:"text,omitempty"` // protection, landwalk
	NoAbil bool     `json:"noabil,omitempty"`
}

func (c *Chars) Is(t string) bool {
	if slices.Contains(c.Types, t) {
		return true
	}
	return c.KW&Changeling != 0 && creatureType(t)
}

func (c *Chars) Has(k KW) bool { return c.KW&k != 0 }

var notCreatureTypes = map[string]bool{"Creature": true, "Artifact": true, "Enchantment": true, "Land": true, "Instant": true, "Sorcery": true,
	"Planeswalker": true, "Battle": true, "Legendary": true, "Basic": true, "Snow": true, "World": true, "Kindred": true, "Tribal": true, "Plains": true,
	"Island": true, "Swamp": true, "Mountain": true, "Forest": true, "Equipment": true, "Aura": true, "Vehicle": true, "Gate": true,
	"Treasure": true, "Food": true, "Clue": true, "Blood": true, "Saga": true, "Curse": true, "Shrine": true, "Desert": true, "Cave": true,
	"Locus": true, "Lair": true, "Fortification": true, "Room": true, "Class": true, "Case": true, "Token": true, "Permanent": true, "Card": true, "Outlaw": true}

func creatureType(t string) bool {
	return !notCreatureTypes[t] && t != "" && t[0] >= 'A' && t[0] <= 'Z'
}

func (d *CardDef) baseChars() Chars {
	c := Chars{Types: d.Types, Colors: d.Colors}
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

// touch forgets the computed characteristics. Every change to the state that a
// continuous effect could depend on calls it.
func (g *Game) touch() { g.fresh = false }

// Chars returns a card's current characteristics.
func (g *Game) Chars(id int) *Chars {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield {
		return &g.DB.Get(c.Def).base
	}
	if !g.fresh {
		g.recompute()
	}
	return &g.ch[id]
}

// charsLast is Chars, or the last known ones if the card has left the battlefield since r was made.
func (g *Game) charsLast(r Ref) *Chars {
	c := &g.S.Cards[r.I]
	if c.Z != r.Z && c.Last != nil && c.Last.Z == r.Z {
		return &c.Last.Chars
	}
	return g.Chars(r.I)
}

func (g *Game) ctrlLast(r Ref) int {
	c := &g.S.Cards[r.I]
	if c.Z != r.Z && c.Last != nil && c.Last.Z == r.Z {
		return c.Last.Ctrl
	}
	return c.Ctrl
}

type liveStatic struct {
	src int
	p   Params
	ts  int
}

// recompute applies continuous effects in layer order: types and colours, then
// abilities, then power and toughness (characteristic-defining, set, modify,
// counters). Dependencies between effects inside one layer are not worked out;
// timestamps decide.
func (g *Game) recompute() {
	s := g.S
	if len(g.ch) < len(s.Cards) {
		g.ch = make([]Chars, len(s.Cards)+8)
	}
	g.fresh = true // so that filters used below read the partial result
	var st []liveStatic
	for _, id := range s.Field {
		c := &s.Cards[id]
		d := g.DB.Get(c.Def)
		g.ch[id] = d.base
		for _, x := range d.Statics {
			if x.P["Mode"] == "Continuous" {
				st = append(st, liveStatic{id, x.P, c.TS})
			}
		}
	}
	slices.SortStableFunc(st, func(a, b liveStatic) int { return a.ts - b.ts })

	// Types, colours.
	for _, e := range s.Effects {
		if c := g.effectOn(e); c != nil && len(e.Types) > 0 {
			c.Types = union(c.Types, e.Types)
		}
		if c := g.effectOn(e); c != nil && e.Color != 0 {
			c.Colors = e.Color
		}
	}
	for _, x := range st {
		if x.p.has("AddType") {
			g.eachAffected(x, func(c *Chars) { c.Types = union(c.Types, strings.Split(x.p["AddType"], " & ")) })
		}
	}
	// Abilities.
	for _, e := range s.Effects {
		if c := g.effectOn(e); c != nil {
			c.KW |= e.KW
			if len(e.Text) > 0 {
				c.Text = union(c.Text, e.Text)
			}
		}
	}
	for _, x := range st {
		if x.p.has("AddKeyword") {
			kws, text := splitKeywords(x.p["AddKeyword"])
			g.eachAffected(x, func(c *Chars) {
				c.KW |= kws
				if len(text) > 0 {
					c.Text = union(c.Text, text)
				}
			})
		}
	}
	// Power and toughness.
	for _, cda := range []bool{true, false} {
		for _, x := range st {
			if x.p.is("CharacteristicDefining") != cda || !(x.p.has("SetPower") || x.p.has("SetToughness")) {
				continue
			}
			rc := &rctx{src: Ref{K: "c", I: x.src, Z: s.Cards[x.src].Z}, you: s.Cards[x.src].Ctrl}
			g.eachAffected(x, func(c *Chars) {
				if v, ok := x.p["SetPower"]; ok {
					c.P = g.amount(rc, v)
				}
				if v, ok := x.p["SetToughness"]; ok {
					c.T = g.amount(rc, v)
				}
			})
		}
	}
	for _, e := range s.Effects {
		if c := g.effectOn(e); c != nil && e.Set {
			c.P, c.T = e.P, e.T
		}
	}
	for _, e := range s.Effects {
		if c := g.effectOn(e); c != nil && !e.Set {
			c.P, c.T = c.P+e.P, c.T+e.T
		}
	}
	for _, id := range s.Field {
		if n := s.Cards[id].Counters; n != nil {
			g.ch[id].P += n["P1P1"] - n["M1M1"]
			g.ch[id].T += n["P1P1"] - n["M1M1"]
		}
	}
	for _, x := range st {
		if !x.p.has("AddPower") && !x.p.has("AddToughness") {
			continue
		}
		rc := &rctx{src: Ref{K: "c", I: x.src, Z: s.Cards[x.src].Z}, you: s.Cards[x.src].Ctrl}
		p, t := g.amount(rc, x.p.or("AddPower", "0")), g.amount(rc, x.p.or("AddToughness", "0"))
		g.eachAffected(x, func(c *Chars) { c.P += p; c.T += t })
	}
}

func splitKeywords(s string) (k KW, text []string) {
	for _, n := range strings.Split(s, " & ") {
		if b, ok := parseKW(n); ok {
			k |= b
		} else {
			text = append(text, n)
		}
	}
	return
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

func (g *Game) effectOn(e Effect) *Chars {
	c := &g.S.Cards[e.Ref.I]
	if c.Zone != Battlefield || c.Z != e.Ref.Z {
		return nil
	}
	return &g.ch[e.Ref.I]
}

func (g *Game) eachAffected(x liveStatic, f func(*Chars)) {
	rc := &rctx{src: Ref{K: "c", I: x.src, Z: g.S.Cards[x.src].Z}, you: g.S.Cards[x.src].Ctrl}
	if !g.staticOn(rc, x.p) {
		return
	}
	aff := affected(x.p)
	fl := getFilter(aff)
	var hit []int
	for _, id := range g.S.Field {
		if fl.card(g, id, rc) {
			hit = append(hit, id)
		}
	}
	for _, id := range hit {
		f(&g.ch[id])
	}
}

// affected is the filter for what a static ability applies to.
func affected(p Params) string {
	switch p["AffectedDefined"] {
	case "Self":
		return "Card.Self"
	case "Enchanted", "Equipped":
		return "Card.AttachedBy"
	}
	if p["Affected"] == "" && p.is("CharacteristicDefining") {
		return "Card.Self"
	}
	return p["Affected"]
}

// staticOn tests the "as long as" conditions of a static ability.
func (g *Game) staticOn(rc *rctx, p Params) bool {
	if c, ok := p["Condition"]; ok {
		mine := g.S.Active == rc.you
		if c == "PlayerTurn" && !mine || c == "NotPlayerTurn" && mine {
			return false
		}
	}
	return g.presentOK(rc, p)
}

// presentOK tests IsPresent and CheckSVar, which triggers, statics and activated abilities share.
func (g *Game) presentOK(rc *rctx, p Params) bool {
	for _, n := range []string{"", "2"} {
		f, ok := p["IsPresent"+n]
		if !ok {
			continue
		}
		z := Battlefield
		if s, ok := p["PresentZone"]; ok {
			z = zoneNames[s]
		}
		if !compare(g, rc, g.countValid(rc, f, z), p.or("PresentCompare"+n, "GE1")) {
			return false
		}
	}
	if v, ok := p["CheckSVar"]; ok && !compare(g, rc, g.amount(rc, v), p.or("SVarCompare", "GE1")) {
		return false
	}
	return true
}

// compare tests n against a Forge comparison such as "GE3" or "LTX".
func compare(g *Game, rc *rctx, n int, op string) bool {
	if len(op) < 3 {
		return false
	}
	m := g.amount(rc, op[2:])
	switch op[:2] {
	case "GE":
		return n >= m
	case "LE":
		return n <= m
	case "EQ":
		return n == m
	case "GT":
		return n > m
	case "LT":
		return n < m
	case "NE":
		return n != m
	}
	return false
}
