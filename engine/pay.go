package engine

import (
	"cmp"
	"errors"
	"fmt"
	"math/bits"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file pays costs: the mana part, with everything that can stand in for
// mana, and the other parts such as sacrifices.

// ---- mana

// spend is what mana is wanted for, since some mana may be spent only on some things.
type spend struct {
	id int
	d  *CardDef // the face being cast
	a  *Ability // the ability being activated, nil for a spell
	w  way
}

// restrictions are the words, besides Spell and Activated filters, that limit
// what mana can be spent on.
var restrictions = map[string]func(g *Game, sp *spend, p int) bool{
	"CantCastNonArtifactSpells": func(g *Game, sp *spend, p int) bool { return sp.a != nil || sp.d.Is("Artifact") },
	"CantCastSpellFromHand":     func(g *Game, sp *spend, p int) bool { return sp.a != nil || g.S.Cards[sp.id].Zone != Hand },
	"CostContainsX": func(g *Game, sp *spend, p int) bool {
		return sp.a == nil && sp.d.Cost.X > 0 || sp.a != nil && sp.a.Cost.Mana.X > 0
	},
	"CantPayGenericCosts":           func(*Game, *spend, int) bool { return true }, // see onlyPips
	"Spell.isCastFaceDown":          castDown,
	"Spell.isCastFaceDown+Creature": castDown,
	"Static.isTurnFaceUp":           func(_ *Game, sp *spend, _ int) bool { return sp.a != nil && sp.a.P.has("FaceUp") },
	"Static.isTurnFaceUp+Creature": func(g *Game, sp *spend, _ int) bool {
		return sp.a != nil && sp.a.P.has("FaceUp") && g.Chars(sp.id).Is("Creature")
	},
	"Static.ManifestUp+Creature": func(g *Game, sp *spend, _ int) bool {
		return sp.a != nil && sp.a.P["FaceUp"] == "Manifest" && g.Chars(sp.id).Is("Creature")
	},
	"Static.MorphUp": func(_ *Game, sp *spend, _ int) bool {
		return sp.a != nil && strings.HasSuffix(sp.a.P["FaceUp"], "orph")
	},
	"nonSpell":        func(_ *Game, sp *spend, _ int) bool { return sp.a != nil },
	"OnlySecondSpell": func(g *Game, sp *spend, p int) bool { return sp.a == nil && g.S.Players[p].Spells == 1 },
}

func castDown(_ *Game, sp *spend, _ int) bool {
	return sp.a == nil && (altCosts[sp.w.How].down != "" || strings.HasPrefix(sp.d.Key, "facedown"))
}

// upBy is the ability that turning a face-down permanent up counts as when it is paid for.
func (g *Game) upBy(id int) *Ability {
	d, by := g.DB.Get(g.S.Cards[id].Def), "Manifest"
	for _, k := range []string{"Morph", "Megamorph", "Disguise"} {
		if _, ok := d.kwArg(k); ok {
			by = k
		}
	}
	return &Ability{P: Params{"FaceUp": by}}
}

func (g *Game) maySpend(restrict string, sp *spend, rc *rctx) bool {
	if restrict == "" {
		return true
	}
	if sp == nil {
		return false
	}
	if z := g.S.Cards[sp.id].Zone; sp.a == nil && z != StackZone { // it would be cast from there
		defer func(was int, as Cast) { g.priced, g.asCast = was, as }(g.priced, g.asCast)
		g.priced, g.asCast = sp.id+1, Cast{From: z, By: rc.you}
	}
	for _, w := range strings.Split(restrict, ",") {
		k, props, has := strings.Cut(w, ".")
		f := restrictions[w]
		switch {
		case f != nil || k != "Spell" && k != "Activated":
			if f != nil && f(g, sp, rc.you) {
				return true
			}
		case (k == "Spell") != (sp.a == nil):
		case !has || getFilter("Card."+props).card(g, sp.id, rc) || getFilter(props).err == nil && getFilter(props).card(g, sp.id, rc):
			return true
		}
	}
	return false
}

func isMana(a *Ability) bool {
	return (a.API == "Mana" || a.API == "ManaReflected") && !a.P.has("ValidTgts") && !a.P.is("Planeswalker")
}

// marked reports whether mana does something for the spell that it is spent on.
func marked(a *Ability) bool {
	return a.P.has("TriggersWhenSpent") || a.P.has("AddsCounters") || a.P.has("AddsKeywords")
}

// automatic reports whether paying for something may use this mana ability by
// itself. The others cost something a player should decide on, and are offered
// as actions that add to the mana pool.
func automatic(a *Ability) bool {
	if !isMana(a) || a.P["Produced"] == doubled || a.P.has("ActivationZone") || a.Cost.Mana.X > 0 {
		return false
	}
	for _, p := range a.Cost.Parts {
		switch p.Kind {
		case "PayLife", "SubCounter", "PayEnergy", "Mill", "Exert":
			if p.N == "X" {
				return false
			}
		case "Sac", "Exile":
			if p.Filter != "CARDNAME" && p.Filter != "NICKNAME" {
				return false
			}
		default:
			return false
		}
	}
	return a.Cost.Tap || len(a.Cost.Parts) > 0 || a.Cost.Mana.CMC() > 0
}

// makes is the mana an ability would produce, each unit as the colours it may be.
func (g *Game) makes(rc *rctx, a *Ability) (out []uint8) {
	var u []uint8
	if a.API == "ManaReflected" {
		if c := g.reflected(rc, a); c != 0 {
			u = []uint8{c}
		}
	} else if v := a.P["Produced"]; strings.Contains(v, "Chosen") {
		c := g.hue(rc)
		for _, w := range strings.Fields(v) {
			if u, ok := parseProduced(w); ok {
				c |= u[0]
			}
		}
		if c != 0 {
			u = []uint8{c}
		}
	} else if v == doubled {
		pl := &g.S.Players[rc.you]
		n := pl.Pool
		for _, h := range pl.Held {
			n[h.C] += h.N
		}
		for c, k := range n {
			u = append(u, slices.Repeat([]uint8{1 << c}, k)...)
		}
		return u
	} else if v == notedMana {
		for i := range 6 {
			u = append(u, slices.Repeat([]uint8{1 << i}, g.notes(rc.src).Vars["spent:"+manaLetters[i:i+1]])...)
		}
	} else if v == colorIdentity {
		if c := g.S.Players[rc.you].Identity; c != 0 {
			u = []uint8{c}
		}
	} else if who, ok := strings.CutPrefix(v, eachColor); ok {
		c := uint8(0)
		for _, r := range g.defined(rc, who) {
			if r.K == "c" {
				c |= g.charsLast(r).Colors
			}
		}
		for i := range 5 {
			if c&(1<<i) != 0 {
				u = append(u, 1<<i)
			}
		}
	} else {
		u, _ = parseProduced(v)
	}
	for n := min(g.amount(rc, a.P.or("Amount", a.P.or("Each", "1"))), 40); n > 0; n-- {
		out = append(out, u...)
	}
	return
}

// oneColor reports whether the units an ability makes, now or before something
// multiplied them, are of one colour that is chosen for all: "three mana of any
// one color" and not "in any combination of colors".
func oneColor(a *Ability, made, now []uint8) bool {
	return len(now) > 1 && now[0]&(now[0]-1)&^snowMana != 0 && !slices.ContainsFunc(now, func(u uint8) bool { return u != now[0] }) &&
		(len(made) == 1 || a.P["Produced"] == "Any" || a.P.has("Each") || a.API == "ManaReflected" && a.P["Produced"] != "Combo")
}

// reflected is the colours of "any colour that a land you control could produce" and the like.
func (g *Game) reflected(rc *rctx, a *Ability) (c uint8) {
	mask := uint8(AnyColor)
	if a.P["ColorOrType"] == "Type" {
		mask |= Colorless
	}
	if a.P["ReflectProperty"] == "Produced" {
		if rc.it != nil && rc.it.Trig != nil {
			return uint8(rc.it.Trig.N) & mask
		}
		return 0
	}
	var ids []int
	if d, ok := strings.CutPrefix(a.P["Valid"], "Defined."); ok {
		for _, r := range g.defined(rc, d) {
			if r.K == "c" {
				ids = append(ids, r.I)
			}
		}
	} else {
		ids = g.matching(rc, a.P["Valid"], Battlefield)
	}
	for _, id := range ids {
		if a.P["ReflectProperty"] == "Is" {
			if x := g.Chars(id).Colors; x != 0 {
				c |= x
			} else {
				c |= Colorless
			}
			continue
		}
		for _, b := range g.Abils(g.Chars(id)) {
			if b.API == "Mana" {
				for _, u := range g.makes(&rctx{src: g.ref(id), you: g.S.Cards[id].Ctrl, def: b.Def}, b) {
					c |= u
				}
			}
		}
	}
	return c & mask
}

// bonus is the extra mana that "whenever this land is tapped for mana" abilities add.
func (g *Game) bonus(p, id int, units []uint8) (out []uint8) {
	g.eachBonus(p, id, units, func(rc *rctx, a *Ability) { out = append(out, g.makes(rc, a)...) })
	return
}

// eachBonus goes through the triggers that add mana when a permanent is tapped for some.
func (g *Game) eachBonus(p, id int, units []uint8, do func(rc *rctx, a *Ability)) {
	if len(units) == 0 {
		return
	}
	e := Event{Mode: "TapsForMana", Card: refp(g.ref(id)), Player: p}
	for _, u := range units {
		e.N |= int(u)
	}
	look := func(t *Trigger, rc rctx) {
		if t.Mode == "TapsForMana" && addsMana(t) && g.eventOK(triggerModes[t.Mode].spec, t.P, &rc, &e) && g.presentOK(&rc, t.P) {
			it := &Item{Trig: &e, Def: t.Def.Key, Src: rc.src, Ctrl: rc.you}
			rc.it = it
			do(&rc, t.Def.Ability(t.Exec))
		}
	}
	for _, x := range g.S.Field {
		ch := g.Chars(x)
		if len(ch.Extra) == 0 && len(g.DB.Get(ch.Def).Triggers) == 0 {
			continue
		}
		for _, t := range g.triggers(ch) {
			look(t, rctx{src: g.ref(x), you: g.S.Cards[x].Ctrl, def: t.Def})
		}
	}
	for i := range g.S.Lasting {
		l := &g.S.Lasting[i]
		for _, k := range l.Trigs {
			rc := g.lastingCtx(l)
			look(rc.def.trigger(k), rc)
		}
	}
}

// addsMana reports whether a trigger is one that bonus has already counted.
func addsMana(t *Trigger) bool {
	a := t.Def.Ability(t.Exec)
	return t.Mode == "TapsForMana" && a != nil && isMana(a)
}

// manaCost is the cost of a mana ability with what its own card adds to it.
func (g *Game) manaCost(id int, a *Ability) Cost {
	c := a.Cost
	for _, s := range g.def(id).Statics {
		if s.Mode != "RaiseCost" || s.P["ValidSpell"] != "Activated.ManaAbility" {
			continue
		}
		// It may have lost that.
		g.eachStatic("RaiseCost", func(l *live) {
			if l.src == id && l.P["ValidSpell"] == "Activated.ManaAbility" {
				if x, err := parseCost(l.P["Cost"]); err == nil {
					c.Parts = append(slices.Clip(c.Parts), x.Parts...)
				}
			}
		})
		break
	}
	return c
}

// manaSources lists what a player could pay mana with, except the card that is
// itself being tapped for something.
func (g *Game) manaSources(p, except int, sp *spend) (out []manaSource) {
	for _, id := range g.S.Field {
		c := &g.S.Cards[id]
		if c.Ctrl != p || id == except {
			continue
		}
		ch := g.Chars(id)
		creature := ch.Is("Creature")
		first := len(out)
		for _, a := range g.Abils(ch) {
			if !automatic(a) || !g.canActivate(p, id, a, false) {
				continue
			}
			rc := &rctx{src: g.ref(id), you: p, def: a.Def}
			if !g.maySpend(a.P["RestrictValid"], sp, rc) {
				continue
			}
			made := g.makes(rc, a)
			units := made
			if a.Cost.Tap {
				units = g.produced(p, id, a, made)
			}
			own, one := len(units), oneColor(a, made, units)
			if a.Cost.Tap {
				units = append(slices.Clip(units), g.bonus(p, id, units)...)
			}
			cost := g.manaCost(id, a)
			if len(units) == 0 || len(cost.Parts) > 0 && !g.canPayParts(p, id, cost) {
				continue
			}
			if ch.Is("Snow") {
				for i := range units {
					units[i] |= snowMana
				}
			}
			if a.P["RestrictValid"] == "CantPayGenericCosts" {
				for i := range units {
					units[i] |= onlyPips
				}
			}
			rank := 0
			if slices.ContainsFunc(cost.Parts, func(p CostPart) bool { return p.Kind != "Exert" }) {
				rank = 9 // giving something up is a last resort
			} else if a.Sub != nil {
				rank = 4 // so is a pain land's damage, less so
			}
			if creature {
				rank += 2
			}
			if a.P.has("RestrictValid") {
				rank = -1 // it is no use for much else
			} else if sp != nil && sp.a != nil && sp.id == id && sp.a.API == "Animate" && !creature {
				rank += 5 // a land about to become a creature would rather attack or block
			}
			need := a.Cost.Mana
			if a.P["Produced"] == anyDifferent && own == 2 { // so is each pair
				for i := range 4 {
					for j := i + 1; j < 5; j++ {
						us := slices.Clone(units)
						us[0], us[1] = us[0]&^(AnyColor)|1<<i, us[1]&^(AnyColor)|1<<j
						out = append(out, manaSource{card: id, abil: a, units: us, rank: rank, need: need, of: AnyColor})
					}
				}
				continue
			}
			if one { // each colour is an alternative
				for of := units[0] & (AnyColor | Colorless); of != 0; of &= of - 1 {
					us := slices.Clone(units)
					for i := range own {
						us[i] = us[i]&^(AnyColor|Colorless) | of&-of
					}
					out = append(out, manaSource{card: id, abil: a, units: us, rank: rank, need: need, of: units[0] & AnyColor})
				}
				continue
			}
			of := uint8(0)
			// Free abilities that make as much mana as each other are one source
			// with more colours. Others are alternatives that solveMana picks between.
			if n := len(out) - 1; n >= first && need.CMC() == 0 && out[n].need.CMC() == 0 && out[n].rank == rank && a.Sub == nil && len(cost.Parts) == 0 && len(out[n].units) == len(units) && !marked(a) && !marked(out[n].abil) {
				differ, all := 0, uint8(0)
				for i := range units {
					if all |= units[i] | out[n].units[i]; units[i] != out[n].units[i] {
						differ++
					}
				}
				if differ < 2 {
					for i := range units {
						out[n].units[i] |= units[i]
					}
					continue
				}
				of = all & AnyColor // three of one or three of the other, and no mixture
				out[n].of = of
			}
			out = append(out, manaSource{card: id, abil: a, units: units, rank: rank, need: need, of: of})
		}
	}
	for i, h := range g.S.Players[p].Held {
		a := g.DB.Get(h.Def).Ability(h.Key)
		if a == nil || !g.maySpend(a.P["RestrictValid"], sp, &rctx{src: h.Src, you: p, def: a.Def}) {
			continue
		}
		u := uint8(1) << h.C
		if a.P["RestrictValid"] == "CantPayGenericCosts" {
			u |= onlyPips
		}
		for k := range h.N { // each a source of its own, that no other goes with
			out = append(out, manaSource{card: -2 - 64*i - k, abil: a, units: []uint8{u}, rank: -2, via: "held", held: i})
		}
	}
	if sp != nil {
		out = append(out, g.standIns(p, sp, out)...)
	}
	return
}

// setAside holds what a player's pool has got since it was as given, if the
// ability that made it says what it may be spent on.
func (g *Game) setAside(p int, had [6]int, src Ref, a *Ability) {
	if !a.P.has("RestrictValid") {
		return
	}
	pl := &g.S.Players[p]
	text := ""
	if _, s, ok := strings.Cut(a.P["SpellDescription"], "Spend this mana only "); ok {
		text, _, _ = strings.Cut(s, ".")
	}
	for c := range pl.Pool {
		if n := pl.Pool[c] - had[c]; n > 0 {
			pl.Pool[c] = had[c]
			h := Held{C: c, Src: src, Def: a.Def.Key, Key: a.Key, Keep: a.P.is("PersistentMana") || a.P.is("CombatMana"), Fight: a.P.is("CombatMana"), Text: text}
			i := slices.IndexFunc(pl.Held, func(x Held) bool { h.N = x.N; return x == h })
			if i < 0 {
				h.N = 0
				i, pl.Held = len(pl.Held), append(pl.Held, h)
			}
			pl.Held[i].N += min(n, 64-pl.Held[i].N)
		}
	}
}

// standIns are things that pay for mana without being mana: creatures for
// convoke, artifacts for improvise, and cards in the graveyard for delve.
func (g *Game) standIns(p int, sp *spend, have []manaSource) (out []manaSource) {
	add := func(ids []int, how string, rank int, pays func(id int) uint8) {
		for _, id := range ids {
			if c := &g.S.Cards[id]; id == sp.id || c.Tapped && c.Zone == Battlefield || c.Zone == Battlefield && c.Ctrl != p {
				continue
			}
			out = append(out, manaSource{card: id, units: []uint8{pays(id)}, rank: rank, via: how})
		}
	}
	rc := &rctx{src: g.ref(sp.id), you: p}
	water := sp.a != nil && slices.ContainsFunc(sp.a.Cost.Parts, func(c CostPart) bool { return c.Kind == "Waterbend" }) ||
		sp.a == nil && sp.d.Spell != nil && slices.ContainsFunc(sp.d.Spell.Cost.Parts, func(c CostPart) bool { return c.Kind == "Waterbend" })
	if sp.a == nil {
		if _, ok := g.kwArg(sp.id, sp.d, "Convoke"); ok {
			add(g.matching(rc, "Creature.YouCtrl", Battlefield), "tap", 3, func(id int) uint8 { return g.Chars(id).Colors })
		}
		if _, ok := g.kwArg(sp.id, sp.d, "Improvise"); ok {
			add(g.matching(rc, "Artifact.YouCtrl", Battlefield), "tap", 3, func(int) uint8 { return 0 })
		}
		if _, ok := g.kwArg(sp.id, sp.d, "Delve"); ok {
			add(g.S.Players[p].Grave, "exile", -1, func(int) uint8 { return 0 })
		}
	}
	if sp.a != nil && sp.a.P.is("TapCreaturesForMana") {
		add(g.matching(rc, "Creature.YouCtrl", Battlefield), "tap", 3, func(int) uint8 { return 0 })
	}
	if water {
		add(g.matching(rc, "Artifact.YouCtrl,Creature.YouCtrl", Battlefield), "tap", 3, func(int) uint8 { return 0 })
	}
	return
}

// step is one source to use, or one payment for a source that itself costs mana.
type manaPlan struct {
	use  []int // indexes of sources, in the order to use them
	left [6]int
}

// planMana works out how to pay for m. Sources that cost mana themselves, such
// as signets, are only tried when the plain ones are not enough.
func planMana(m ManaCost, pool [6]int, srcs []manaSource) (manaPlan, bool) {
	var plain, conv []int
	for i := range srcs {
		if srcs[i].need.CMC() > 0 {
			conv = append(conv, i)
		} else {
			plain = append(plain, i)
		}
	}
	at := func(idx []int) (l []manaSource) {
		for _, i := range idx {
			l = append(l, srcs[i])
		}
		return
	}
	if used, left, ok := solveMana(m, pool, at(plain)); ok {
		var p manaPlan
		p.left = left
		for _, k := range used {
			p.use = append(p.use, plain[k])
		}
		return p, true
	}
	if len(conv) == 0 || len(conv) > 12 {
		return manaPlan{}, false
	}
	for n, i := range conv {
		// Its mana goes towards the cost, and what is left over must pay for it.
		c := srcs[i]
		c.need, c.rank = ManaCost{}, -5
		first := append([]manaSource{c}, at(plain)...)
		used, left, ok := solveMana(m, pool, first)
		if !ok || !slices.Contains(used, 0) {
			// Perhaps two of them together do it.
			for _, j := range conv[n+1:] {
				rest := append(slices.Clone(plain), i, j)
				two := at(rest)
				two[len(two)-1].need, two[len(two)-2].need = ManaCost{}, ManaCost{}
				used, left, ok := solveMana(m, pool, two)
				if !ok {
					continue
				}
				var after []int
				p := manaPlan{left: left}
				for k, x := range rest {
					if !slices.Contains(used, k) && x != i && x != j {
						after = append(after, x)
					}
				}
				u2, _, ok := solveMana(srcs[i].need.add(srcs[j].need), [6]int{}, at(after))
				if !ok {
					continue
				}
				for _, k := range u2 {
					p.use = append(p.use, after[k])
				}
				for _, k := range used {
					p.use = append(p.use, rest[k])
				}
				return p, true
			}
			continue
		}
		var rest []int
		p := manaPlan{left: left}
		for k, x := range plain {
			if !slices.Contains(used, k+1) && srcs[x].card != srcs[i].card {
				rest = append(rest, x)
			}
		}
		u2, _, ok := solveMana(srcs[i].need, [6]int{}, at(rest))
		if !ok {
			continue
		}
		for _, k := range u2 {
			p.use = append(p.use, rest[k])
		}
		p.use = append(p.use, i)
		for _, k := range used {
			if k > 0 {
				p.use = append(p.use, plain[k-1])
			}
		}
		return p, true
	}
	return manaPlan{}, false
}

// form is one way of settling a cost's Phyrexian and two-or-a-colour symbols.
type form struct {
	mana ManaCost
	life int
}

func (m ManaCost) forms() []form {
	out := []form{{mana: ManaCost{Generic: m.Generic, X: m.X}}}
	for _, p := range m.Pips {
		n := len(out)
		for i := range n {
			if p&phyrexian != 0 {
				l := out[i]
				l.life += 2
				out = append(out, l)
			}
			out[i].mana.Pips = append(slices.Clip(out[i].mana.Pips), p&^phyrexian)
		}
		out = distinct(out)
	}
	for _, p := range m.Two {
		n := len(out)
		for i := range n {
			l := out[i]
			if p&phyrexian != 0 {
				l.life += 2
				out = append(out, l)
				l = out[i]
			}
			l.mana.Generic += 2
			out = append(out, l)
			out[i].mana.Pips = append(slices.Clip(out[i].mana.Pips), p&^phyrexian)
		}
		out = distinct(out)
	}
	slices.SortStableFunc(out, func(a, b form) int { return a.life - b.life })
	return out
}

// distinct leaves out ways that are like others, of which several equal symbols make many.
func distinct(l []form) []form {
	seen := map[string]bool{}
	return slices.DeleteFunc(l, func(f form) bool {
		k := fmt.Sprint(f.life, f.mana.Generic, slices.Sorted(slices.Values(f.mana.Pips)))
		had := seen[k]
		seen[k] = true
		return had
	})
}

// forLife is m for a player who may pay 2 life rather than mana of some colors, which
// makes those symbols like Phyrexian ones.
func (g *Game) forLife(p int, m ManaCost) ManaCost {
	_, text := g.playerKeywords(p)
	for _, t := range text {
		c, ok := strings.CutPrefix(t, lifeInstead)
		if !ok {
			continue
		}
		of, _ := ParseManaCost(c)
		may := func(l []uint8) []uint8 {
			l = slices.Clone(l)
			for i := range l {
				if slices.ContainsFunc(of.Pips, func(x uint8) bool { return l[i]&x&AnyColor != 0 }) {
					l[i] |= phyrexian
				}
			}
			return l
		}
		m.Pips, m.Two = may(m.Pips), may(m.Two)
	}
	return m
}

const lifeInstead = "PayLifeInsteadOf:"

func (m ManaCost) simple() bool {
	return len(m.Two) == 0 && !slices.ContainsFunc(m.Pips, func(p uint8) bool { return p&phyrexian != 0 })
}

// affordable is the first way of paying m for each amount of life it could take.
func (g *Game) affordable(p int, m ManaCost, srcs []manaSource) (out []form) {
	pool := g.S.Players[p].Pool
	if m.simple() {
		if _, ok := planMana(m, pool, srcs); ok {
			return []form{{mana: m}}
		}
		return nil
	}
	for _, f := range m.forms() {
		if len(out) > 0 && out[len(out)-1].life == f.life || f.life > g.S.Players[p].Life || f.life > 0 && g.lifeLocked(p) {
			continue
		}
		if _, ok := planMana(f.mana, pool, srcs); ok {
			out = append(out, f)
		}
	}
	return
}

// receipt records what mana was spent on something.
type receipt struct {
	n      int   // how much
	colors uint8 // which colours
	life   int   // Phyrexian symbols paid with life
	from   []Ref // what made it
	helped []Ref // creatures tapped for convoke
	delved []Ref // cards exiled for delve
	snow   int
	srcs   []string
	less   int // counters removed
	each   [6]int
	then   []spentTrigger
	plus   []spentTrigger // counters to enter with
	sure   []spentTrigger // the spells that it keeps from being countered
}

// spentTrigger is a trigger that comes with mana, for when it is spent on a spell.
type spentTrigger struct {
	Key string
	Def *CardDef
	src Ref
}

// mark notes what the mana of an ability does for the spell that it is spent on.
func (r *receipt) mark(a *Ability, src Ref) {
	for _, n := range names(a.P["TriggersWhenSpent"]) {
		r.then = append(r.then, spentTrigger{"V:" + n, a.Def, src})
	}
	if v, ok := a.P["AddsCounters"]; ok {
		r.plus = append(r.plus, spentTrigger{v, a.Def, src})
	}
	if v, ok := a.P["AddsKeywords"]; ok {
		r.plus = append(r.plus, spentTrigger{"KW:" + v + ternary(a.P.has("AddsKeywordsUntil"), ":eot", ":perm") + "_" + a.P["AddsKeywordsValid"], a.Def, src})
	}
	if v, ok := a.P["AddsNoCounter"]; ok {
		r.sure = append(r.sure, spentTrigger{v, a.Def, src})
	}
}

func (g *Game) payMana(p int, m ManaCost, src int, c Cost, sp *spend) (r receipt) {
	srcs := g.sparing(p, src, c, m, g.manaSources(p, ternary(c.Tap, src, -1), sp))
	fs := g.affordable(p, m, srcs)
	if len(fs) == 0 {
		panic(undo{errors.New("you cannot pay for that")})
	}
	f := fs[0]
	if len(fs) > 1 {
		var opts []string
		for _, x := range fs {
			opts = append(opts, ternary(x.life == 0, "Pay with mana", fmt.Sprintf("Pay %d life", x.life)))
		}
		f = fs[g.chooseN(p, "phyrexian", "Pay for "+ternary(sp != nil && sp.d != nil, sp.d.Name, "this"), g.ref(sp.id), opts)]
	}
	pl := &g.S.Players[p]
	before := pl.Pool
	plan := g.bestPlan(p, f.mana, srcs, sp)
	pl.Pool = plan.left
	g.pooled()
	r.n, r.life = f.mana.CMC(), f.life/2
	from := func(k int) Ref {
		if srcs[k].via == "held" {
			return pl.Held[srcs[k].held].Src
		}
		return g.ref(srcs[k].card)
	}
	for _, k := range plan.use {
		r.from = append(r.from, from(k))
	}
	units := spentUnits(before, plan, srcs)
	for i, u := range units { // a unit that could be several colours is a new one if it can
		if i >= r.n {
			break
		}
		if u&snowMana != 0 {
			r.snow++
		}
		x := u & AnyColor &^ r.colors
		if x == 0 {
			x = u &^ snowMana
		}
		x &= -x
		r.colors |= x & AnyColor
		for i := range r.each {
			if x == 1<<i {
				r.each[i]++
			}
		}
	}
	for _, k := range plan.use {
		if srcs[k].via == "" || srcs[k].via == "held" {
			for range srcs[k].units {
				r.srcs = append(r.srcs, strings.Join(g.Chars(from(k).I).Types, " ")+" #"+strconv.Itoa(from(k).I))
			}
		}
		if srcs[k].via == "tap" {
			r.helped = append(r.helped, g.ref(srcs[k].card))
		}
		if srcs[k].via == "exile" {
			r.delved = append(r.delved, g.ref(srcs[k].card))
		}
		if a := srcs[k].abil; a != nil {
			r.mark(a, from(k))
		}
		if a := srcs[k].abil; a != nil && srcs[k].via == "" && len(srcs[k].units) > 1 { // what is left of it is for the same things
			had := pl.Pool
			for c := range had {
				had[c] -= min(max(0, had[c]-before[c]), len(srcs[k].units))
			}
			g.setAside(p, had, from(k), a)
		}
		g.useMana(p, srcs[k])
	}
	pl.Held = slices.DeleteFunc(pl.Held, func(h Held) bool { return h.N <= 0 })
	for i := range g.S.Taps { // the same for what was tapped by hand
		t := &g.S.Taps[i]
		if t.Player != p || !slices.ContainsFunc([]int{0, 1, 2, 3, 4, 5}, func(c int) bool { return t.Mana[c] > 0 && before[c] > plan.left[c] }) {
			continue
		}
		if a := g.AbilityOf(t.Card.I, t.Key); a != nil && (a.P.has("AddsNoCounter") || marked(a)) {
			r.mark(a, t.Card)
			for c := range t.Mana { // what is left of it does the same for the next spell
				t.Mana[c] = min(t.Mana[c], plan.left[c])
			}
			t.Undo = false
		}
	}
	if f.life > 0 {
		g.loseLife(p, f.life)
		g.trigger(Event{Mode: "PayLife", Player: p, N: f.life})
	}
	return
}

// want is something that a player may like to pay for next.
type want struct {
	mana  ManaCost
	worth int
}

// wants are the spells in a player's hand, as far as they are known, and their
// commanders. Those that can still be cast later this turn, whoever's it is, count most.
func (g *Game) wants(p int, sp *spend) (out []want) {
	s := g.S
	now := s.Active == p && s.Phase <= Main2
	add := func(id, tax int) {
		if s.Cards[id].Def == "" || sp != nil && sp.a == nil && id == sp.id {
			return
		}
		d := g.def(id)
		if d.Is("Land") || d.Cost.None {
			return
		}
		m := d.Cost.forms()[0].mana // without paying life
		m.Generic += tax
		if d.Is("Instant") || d.base.Has(Flash) {
			out = append(out, want{m, 3})
		} else if now {
			out = append(out, want{m, 2})
		}
	}
	for _, id := range s.Players[p].Hand {
		add(id, 0)
	}
	for _, m := range s.Commanders {
		if m.ID >= 0 && s.Cards[m.ID].Owner == p && s.Cards[m.ID].Zone == CommandZone {
			add(m.ID, 2*m.Casts)
		}
	}
	return
}

// spentUnits is the mana a plan spends, what could be fewest colors first.
func spentUnits(before [6]int, plan manaPlan, srcs []manaSource) (units []uint8) {
	for i, n := range before {
		for range n - plan.left[i] {
			units = append(units, 1<<i)
		}
	}
	for _, k := range plan.use {
		for _, u := range srcs[k].units {
			units = append(units, u&^onlyPips)
		}
	}
	slices.SortFunc(units, func(a, b uint8) int { return bits.OnesCount8(a) - bits.OnesCount8(b) })
	return
}

// askColors turns generic mana in the cost of a spell that looks at the colors
// of the mana spent on it into the colors that serve it, as far as they are to be
// had without giving up more: many different ones (converge, sunburst), three of
// one (adamant) or those that it names ("if {R} was spent to cast this spell").
func askColors(m ManaCost, pool [6]int, srcs []manaSource, sp *spend) ManaCost {
	if sp == nil || sp.d == nil || sp.a != nil || m.Generic == 0 {
		return m
	}
	var ask []uint8
	if strings.Contains(sp.d.Raw, "Count$Converge") || strings.Contains(sp.d.Raw, "Sunburst") {
		for c := uint8(White); c <= Green; c <<= 1 {
			if !slices.Contains(m.Pips, c) {
				ask = append(ask, c)
			}
		}
	}
	for n, c := range colorNames {
		if strings.Contains(sp.d.Raw, "at least three "+n+" mana") {
			for i := len(slices.DeleteFunc(slices.Clone(m.Pips), func(x uint8) bool { return x != c })); i < 3; i++ {
				ask = append(ask, c)
			}
		}
	}
	for s := strings.ReplaceAll(sp.d.Raw, "ManaNotSpent$ ", "ManaSpent$ "); ; {
		var ok bool
		if _, s, ok = strings.Cut(s, "ManaSpent$ "); !ok {
			break
		}
		v, _, _ := strings.Cut(s, "|")
		v, _, _ = strings.Cut(v, "\n")
		for _, x := range strings.Fields(v) {
			if i := strings.Index("WUBRG", x); i >= 0 && len(x) == 1 && !slices.Contains(m.Pips, 1<<i) {
				ask = append(ask, 1<<i)
			}
		}
	}
	price := func(pl manaPlan) (n int) {
		for _, k := range pl.use {
			n += max(0, srcs[k].rank)
		}
		return
	}
	if len(ask) == 0 {
		return m
	}
	pl, _ := planMana(m, pool, srcs)
	most := price(pl)
	for _, c := range ask {
		x := m
		x.Pips = slices.Clone(m.Pips)
		if i := slices.IndexFunc(x.Pips, func(h uint8) bool { return h&c != 0 && h != c }); i >= 0 { // either of two
			x.Pips[i] = c
		} else if m.Generic == 0 {
			break
		} else {
			x.Generic, x.Pips = m.Generic-1, append(x.Pips, c)
		}
		if pl, ok := planMana(x, pool, srcs); ok && price(pl) <= most {
			m = x
		}
	}
	return m
}

// bestPlan pays for m, which must be possible, with what leaves the player best
// off: able to cast the most of what they have, then with the most mana, and
// then with the most colours. It starts from the usual plan and holds back one
// kind of source after another for as long as that helps. It never gives up more
// than the usual plan does, such as life or a creature that could attack.
func (g *Game) bestPlan(p int, m ManaCost, srcs []manaSource, sp *spend) manaPlan {
	pool := g.S.Players[p].Pool
	m = askColors(m, pool, srcs, sp)
	best, _ := planMana(m, pool, srcs)
	kind := func(s manaSource) string {
		if s.of != 0 {
			return s.via + string(rune(s.rank+100)) + "=" + string(s.of) + strconv.Itoa(len(s.units))
		}
		return s.via + string(rune(s.rank+100)) + string(s.units)
	}
	kinds := map[string]bool{}
	for _, s := range srcs {
		kinds[kind(s)] = true
	}
	if len(kinds) < 2 || len(best.use) == 0 || len(best.use) == len(srcs) {
		return best
	}
	wants := g.wants(p, sp)
	type score struct{ price, worth, mana, colors int }
	rate := func(pl manaPlan) (v score) {
		used := map[int]bool{}
		for _, k := range pl.use {
			used[srcs[k].card] = true
			v.price += max(0, srcs[k].rank)
		}
		var rest []manaSource
		one := -1 // the card whose colours have been counted
		for _, s := range srcs {
			// What only pays for this is of no use for anything else.
			if !used[s.card] && s.via == "" && s.rank >= 0 {
				rest = append(rest, s)
				if s.of == 0 || s.card != one {
					v.mana, v.colors = v.mana+len(s.units), v.colors+s.flex()
				}
				if s.of != 0 {
					one = s.card
				}
			}
		}
		for _, w := range wants {
			if _, ok := planMana(w.mana, pl.left, rest); ok {
				v.worth += w.worth
			}
		}
		return
	}
	better := func(a, b score) bool {
		return a.price <= b.price && cmp.Or(a.worth-b.worth, a.mana-b.mana, a.colors-b.colors) > 0
	}
	top, tried := rate(best), slices.Clone(srcs)
	for range 4 {
		var next []manaSource
		seen := map[string]bool{}
		for _, k := range best.use {
			hold := kind(srcs[k])
			if seen[hold] {
				continue
			}
			seen[hold] = true
			try := slices.Clone(tried)
			for i := range try {
				if kind(try[i]) == hold {
					try[i].keep++
				}
			}
			if pl, ok := planMana(m, pool, try); ok {
				if v := rate(pl); better(v, top) {
					best, top, next = pl, v, try
				}
			}
		}
		if next == nil {
			break
		}
		tried = next
	}
	return best
}

func (g *Game) useMana(p int, src manaSource) {
	switch src.via {
	case "held":
		g.S.Players[p].Held[src.held].N--
		return
	case "tap":
		g.tap(src.card)
		return
	case "exile":
		g.put(src.card, Exile, false)
		return
	}
	a, r := src.abil, g.ref(src.card)
	c := &g.S.Cards[src.card]
	c.Used = bump(c.Used, g.abilityKey(src.card, a))
	if a.Cost.Tap {
		g.tap(src.card)
		g.tapped(p, src.card, src.units)
	}
	g.pay(p, src.card, Cost{Parts: g.manaCost(src.card, a).Parts}, false, nil)
	g.trigger(Event{Mode: "AbilityCast", Card: &r, Player: p})
	if a.Sub != nil { // a pain land's damage
		it := &Item{Kind: "ability", Def: a.Def.Key, Src: r, Ctrl: p, Parts: flatten(a.Sub)}
		g.runParts(it, 0)
	}
}

func (g *Game) tapped(p, id int, units []uint8) {
	e := Event{Mode: "TapsForMana", Card: refp(g.ref(id)), Player: p}
	for _, u := range units {
		e.N |= int(u &^ (snowMana | onlyPips))
	}
	var more []*Item // what such a trigger does besides adding mana
	g.eachBonus(p, id, units, func(rc *rctx, a *Ability) {
		if a.Sub != nil {
			rc.it.Kind, rc.it.Parts = "trigger", flatten(a.Sub)
			more = append(more, rc.it)
		}
	})
	for _, it := range more {
		g.runParts(it, 0)
	}
	g.trigger(e)
}

// tapForMana uses a mana ability on its own, putting what it makes in the pool.
func (g *Game) tapForMana(p, id int, a *Ability) {
	c := &g.S.Cards[id]
	c.Used = bump(c.Used, g.abilityKey(id, a))
	it := &Item{Kind: "ability", Def: a.Def.Key, Src: g.ref(id), Ctrl: p}
	cost := g.manaCost(id, a)
	if cost.hasX(a.Def) {
		it.X = g.chooseX(p, it.Src, cost, &spend{id: id, a: a, d: g.def(id)}, true, func(c Cost, _ int) Cost { return c })
		cost = cost.withX(it.X)
	}
	it.Parts = flatten(a)
	it.Paid = g.pay(p, id, cost, true, &spend{id: id, a: a, d: g.def(id)})
	if cost.Tap {
		units := g.makes(&rctx{src: it.Src, you: p, it: it, def: a.Def}, a)
		if now := g.produced(p, id, a, units); !slices.Equal(now, units) {
			if oneColor(a, units, now) {
				now = g.sameColor(p, it.Src, now)
			}
			units = now
			had := g.S.Players[p].Pool
			g.addUnits(p, it.Src, units)
			g.setAside(p, had, it.Src, a)
			it.Parts = it.Parts[1:]
		}
		g.addUnits(p, it.Src, g.bonus(p, id, units))
		g.tapped(p, id, units)
	}
	g.runParts(it, 0)
	g.trigger(Event{Mode: "AbilityCast", Card: &it.Src, Player: p})
}

// taps are the mana abilities that paying would use by itself, for a player who
// wants to use them first, and the ones that can still be taken back.
func (g *Game) taps(p int) (out []Option) {
	for _, t := range g.S.Taps {
		if t.Player == p && t.Undo {
			out = append(out, Option{Label: "Untap " + g.name(t.Card.I), Act: "untap", Ref: refp(t.Card), Key: t.Key})
		}
	}
	var some []Option // only for some things: last, so that what was picked in older games stays the same
	for _, id := range g.S.Field {
		if g.S.Cards[id].Ctrl != p {
			continue
		}
		var seen []string
		for _, a := range g.Abils(g.Chars(id)) {
			if !automatic(a) || a.Cost.Mana.CMC() > 0 || !g.canActivate(p, id, a, false) {
				continue
			}
			k := g.abilityKey(id, a)
			if slices.Contains(seen, k) || !g.canPay(p, id, g.manaCost(id, a), &spend{id: id, d: g.def(id), a: a}) {
				continue
			}
			seen = append(seen, k)
			how, text := "use", g.abilityText(id, a) // it costs or does something else as well
			if len(g.manaCost(id, a).Parts) == 0 && a.Sub == nil {
				how = "tap"
				if units := g.makes(&rctx{src: g.ref(id), you: p, def: a.Def}, a); len(units) > 0 && len(units) < 5 && !a.P.has("RestrictValid") && !oneColor(a, nil, units) {
					text = "Add "
					for _, u := range units {
						var l []string
						for i, c := range "WUBRGC" {
							if u&(1<<i) != 0 {
								l = append(l, "{"+string(c)+"}")
							}
						}
						text += strings.Join(l, "/")
					}
				}
			}
			o := Option{Label: g.name(id) + ": " + text, Act: "mana", Ref: refp(g.ref(id)), Key: k, How: how}
			if a.P.has("RestrictValid") {
				some = append(some, o)
			} else {
				out = append(out, o)
			}
		}
	}
	return append(out, some...)
}

func (g *Game) tapByHand(p int, o Option) {
	pl := &g.S.Players[p]
	had, held, kept, life, waiting := pl.Pool, slices.Clone(pl.Held), pl.Keep, pl.Life, len(g.S.Waiting)
	g.tapForMana(p, o.Ref.I, g.AbilityOf(o.Ref.I, o.Key))
	t := Tap{Player: p, Card: *o.Ref, Key: o.Key, Mana: pl.Pool}
	for i, n := range had {
		t.Mana[i] -= n
	}
	for _, h := range pl.Held {
		if i := slices.IndexFunc(held, func(x Held) bool { x.N = h.N; return x == h }); i >= 0 {
			h.N -= held[i].N
		}
		if h.N > 0 {
			t.Held = append(t.Held, h)
		}
	}
	t.Undo = o.How == "tap" && pl.Keep == kept && pl.Life == life && len(g.S.Waiting) == waiting && g.ref(o.Ref.I) == *o.Ref
	g.S.Taps = append(g.S.Taps, t)
}

// untapByHand takes back tapping a card for mana, as if it had not happened.
func (g *Game) untapByHand(p int, o Option) {
	i := slices.IndexFunc(g.S.Taps, func(t Tap) bool { return t.Undo && t.Player == p && t.Card == *o.Ref })
	t := g.S.Taps[i]
	g.S.Taps = slices.Delete(g.S.Taps, i, i+1)
	for c, n := range t.Mana {
		g.S.Players[p].Pool[c] -= n
	}
	pl := &g.S.Players[p]
	for _, h := range t.Held {
		for i := range pl.Held {
			if x := pl.Held[i]; x.Src == h.Src && x.Key == h.Key && x.Def == h.Def && x.C == h.C {
				pl.Held[i].N -= h.N
			}
		}
	}
	pl.Held = slices.DeleteFunc(pl.Held, func(h Held) bool { return h.N <= 0 })
	c := &g.S.Cards[t.Card.I]
	c.Tapped = false
	c.Used[t.Key]--
	g.touch()
}

// pooled is called as the mana in a pool has changed, which a few permanents count.
func (g *Game) pooled() {
	if slices.ContainsFunc(g.S.Field, func(id int) bool {
		for _, v := range g.def(id).SVars {
			if strings.HasPrefix(v, "Count$ManaPool:") {
				return true
			}
		}
		return false
	}) {
		g.touch()
	}
}

// sameColor is units with one colour chosen for them all.
func (g *Game) sameColor(p int, src Ref, units []uint8) []uint8 {
	c := g.chooseColor(p, src, units[0]&^snowMana)
	return slices.Repeat([]uint8{c}, len(units))
}

// addUnits puts mana in a pool, asking for the colour of any that could be several.
func (g *Game) addUnits(p int, src Ref, units []uint8) {
	for _, m := range units {
		if m &^= snowMana; m&(m-1) != 0 {
			m = g.chooseColor(p, src, m)
		}
		for i := range 6 {
			if m&(1<<i) != 0 {
				g.S.Players[p].Pool[i]++
			}
		}
	}
	g.pooled()
}

// ---- everything else

// costKind is one word of Forge's cost language.
type costKind struct {
	kind string // how N and the filter are read: cards, counter, or num for just a number
	zone []Zone // where cards come from
	verb string
	do   func(g *Game, p, src int, r Ref)
}

func (k costKind) cards() bool { return k.kind == "cards" }

var costKinds map[string]costKind

func init() {
	exile := func(g *Game, _, _ int, r Ref) { g.put(r.I, Exile, false) }
	costKinds = map[string]costKind{
		"Sac":              {"cards", []Zone{Battlefield}, "Sacrifice", func(g *Game, _, _ int, r Ref) { g.sacrifice(r.I) }},
		"Discard":          {"cards", []Zone{Hand}, "Discard", func(g *Game, _, _ int, r Ref) { g.discard(r.I) }},
		"Return":           {"cards", []Zone{Battlefield}, "Return", func(g *Game, _, _ int, r Ref) { g.put(r.I, Hand, false) }},
		"ExileFromGrave":   {"cards", []Zone{Graveyard}, "Exile", exile},
		"ExileFromStack":   {"cards", []Zone{StackZone}, "Exile", exile},
		"ExileAnyGrave":    {"cards", []Zone{Graveyard}, "Exile", exile},
		"ExileFromHand":    {"cards", []Zone{Hand}, "Exile", exile},
		"Exile":            {"cards", []Zone{Battlefield}, "Exile", exile},
		"ExileCtrlOrGrave": {"cards", []Zone{Battlefield, Graveyard}, "Exile", exile},
		"ExiledMoveToGrave": {"cards", []Zone{Exile}, "Return to its owner's graveyard", func(g *Game, _, _ int, r Ref) {
			g.put(r.I, Graveyard, false)
		}},
		"PutCardToLibFromHand":        {"lib", []Zone{Hand}, "Put on your library", nil},
		"PutCardToLibFromBattlefield": {"lib", []Zone{Battlefield}, "Put into your library", nil},
		"PutCardToLibFromGrave":       {"lib", []Zone{Graveyard}, "Put on your library", nil},
		"tapXType":                    {"cards", []Zone{Battlefield}, "Tap", func(g *Game, _, _ int, r Ref) { g.tap(r.I) }},
		"untapYType":                  {"cards", []Zone{Battlefield}, "Untap", func(g *Game, _, _ int, r Ref) { g.untap(r.I) }},
		"Reveal":                      {"cards", []Zone{Hand}, "Reveal", func(g *Game, p, _ int, r Ref) { g.reveal(p, []int{r.I}, 0) }},
		"Behold": {"cards", []Zone{Battlefield, Hand}, "Behold", func(g *Game, p, _ int, r Ref) {
			if g.S.Cards[r.I].Zone == Hand {
				g.reveal(p, []int{r.I}, 0)
			}
		}},
		"RevealOrChoose": {"cards", []Zone{Battlefield, Hand}, "Reveal or choose", func(g *Game, p, _ int, r Ref) {
			if g.S.Cards[r.I].Zone == Hand {
				g.reveal(p, []int{r.I}, 0)
			}
		}},
		"BeholdExile":        {"cards", []Zone{Battlefield, Hand}, "Exile", exile},
		"Exert":              {"cards", []Zone{Battlefield}, "Exert", func(g *Game, p, _ int, r Ref) { g.exert(p, r.I) }},
		"Unattach":           {"cards", []Zone{Battlefield}, "Unattach", func(g *Game, _, _ int, r Ref) { g.detach(r.I) }},
		"PayLife":            {kind: "num"},
		"PayEnergy":          {kind: "num"},
		"PayShards":          {kind: "num"},
		"SubCounter":         {kind: "counter"},
		"AddCounter":         {kind: "counter"},
		"Draw":               {kind: "num"},
		"Mill":               {kind: "num"},
		"AddCounterYou":      {kind: "num"},
		"ExileSameGrave":     {"cards", []Zone{Graveyard}, "Exile", exile},
		"RevealChosen":       {kind: "none"},
		"FlipCoin":           {kind: "num"},
		"GainLife":           {kind: "num"},
		"DamageYou":          {kind: "num"},
		"AddMana":            {kind: "num"},
		"ExileFromTop":       {kind: "num"},
		"Crew":               {kind: "num"},
		"Blight":             {kind: "num"},
		"Waterbend":          {kind: "num"},
		"CollectEvidence":    {kind: "num"},
		"RemoveAnyCounter":   {kind: "anycounter"},
		"Forage":             {kind: "none"},
		"ChooseCreatureType": {kind: "none"},
	}
}

func (g *Game) exert(p, id int) {
	g.addEffect(Effect{Ref: g.ref(id), KW: SkipUntap}, &rctx{src: g.ref(id), you: p}, &Ability{P: Params{"Duration": "Permanent"}})
	g.S.Cards[id].Did |= DidExert
	g.fire(Event{Mode: "Exerted", Card: refp(g.ref(id)), Player: p})
}

func isSelf(filter string) bool {
	return filter == "CARDNAME" || filter == "NICKNAME" || filter == "OriginalHost"
}

// costCandidates lists the cards that could be used for part of a cost.
func (g *Game) costCandidates(p, src int, part CostPart, tapping bool) (out []int) {
	k := costKinds[part.Kind]
	c := &g.S.Cards[src]
	if (isSelf(part.Filter) || part.Filter == "Card.Self") && part.Filter != "OriginalHost" {
		if part.Kind == "Unattach" && c.Att == nil {
			return nil
		}
		if slices.Contains(k.zone, c.Zone) || c.Zone == StackZone && len(k.zone) == 1 && k.zone[0] == Hand {
			return []int{src}
		}
		return nil
	}
	if part.Kind == "Crew" {
		k.zone = []Zone{Battlefield}
	}
	if part.Filter == "OriginalHost" { // the Equipment that gave the ability
		for _, id := range g.S.Field {
			if a := g.S.Cards[id].Att; a != nil && *a == g.ref(src) && g.S.Cards[id].Ctrl == p && slices.ContainsFunc(g.def(id).Statics, func(s *Static) bool { return s.P.has("AddAbility") || s.P.has("AddTrigger") }) {
				out = append(out, id)
			}
		}
		return
	}
	if part.akin() {
		hue := part.Filter == "SameColor"
		part.Filter = ternary(hue, "Card", strings.TrimSuffix(part.Filter, akin))
		all := g.costCandidates(p, src, part, tapping)
		for _, id := range all {
			if len(g.kin(id, all, hue)) > 0 {
				out = append(out, id)
			}
		}
		return
	}
	fl := getFilter(costFilter.Replace(totals.ReplaceAllString(part.Filter, "")))
	rc := g.payer(p, src)
	for _, z := range k.zone {
		for _, id := range g.zoneCards(z) {
			c := &g.S.Cards[id]
			mine := c.Owner == p
			if z == Battlefield {
				mine = c.Ctrl == p
			}
			switch part.Kind {
			case "ExileAnyGrave", "ExiledMoveToGrave":
				mine = true
			case "ExileSameGrave": // where there are enough of them
				n, _ := strconv.Atoi(part.N)
				k := 0
				for _, x := range g.S.Players[c.Owner].Grave {
					k += ternary(fl.card(g, x, rc), 1, 0)
				}
				mine = k >= n
			case "Sac":
				mine = mine && !g.unsac(id, true)
			case "tapXType", "Crew":
				mine = mine && !c.Tapped && !(tapping && id == src) && !(strings.Contains(part.Filter, "!") && slices.Contains(g.declared, id)) && !(part.Kind == "Crew" && (id == src || g.restricted("CantCrew", id)))
			case "untapYType":
				mine = (mine || strings.Contains(part.Filter, "OppCtrl")) && c.Tapped
			}
			if mine && !(z == Hand && id == g.lifting-1) && (part.Filter == "Random" || part.Filter == "Hand" || part.Filter == "" || fl.card(g, id, rc)) {
				out = append(out, id)
			}
		}
	}
	return
}

var totals = regexp.MustCompile(`\+with(TotalPower|TotalCMC|Types|TotalManaSymbols_(White|Blue|Black|Red|Green)_)GE(\d+)`)

// total is how much the cards that pay for a part need to have together, and how
// much some cards do have: their power, their mana value, or how many card types or
// symbols of a color there are among them.
func (p CostPart) total(g *Game, ids []int) (sum, need int) {
	m := totals.FindStringSubmatch(p.Filter)
	if m == nil {
		return 0, 0
	}
	need, _ = strconv.Atoi(m[3])
	if g == nil {
		return 0, need
	}
	for _, id := range ids {
		switch {
		case m[1] == "TotalPower":
			sum += max(0, g.Chars(id).P)
		case m[1] == "TotalCMC":
			sum += g.CMC(id)
		case m[2] != "":
			hue := parseColors(strings.ToLower(m[2]))
			for _, x := range g.def(id).Cost.Pips {
				if x&hue != 0 {
					sum++
				}
			}
		}
	}
	if m[1] == "Types" {
		for _, t := range cardTypes {
			if slices.ContainsFunc(ids, func(id int) bool { return g.Chars(id).Is(t) }) {
				sum++
			}
		}
	}
	return
}

func (p CostPart) totals() bool {
	_, need := p.total(nil, nil)
	return need > 0
}

// payer is who pays a cost and for what: when something that is resolving asks
// for it, the cost may name what set that off, like "sacrifice that creature".
func (g *Game) payer(p, src int) *rctx {
	rc := &rctx{src: g.ref(src), you: p}
	if it := g.owed; it != nil && it.Src.I == src {
		rc.it, rc.part = it, g.owedAt
	}
	return rc
}

// anyCounters lists the permanents that counters could be removed from for "remove a counter from ...".
func (g *Game) anyCounters(p, src int, part CostPart) (ids []int, total int) {
	kind, f, _ := strings.Cut(part.Filter, "/")
	from := g.S.Field
	if strings.Contains(f, "suspended") {
		from = append(slices.Clip(from), g.S.Players[p].Exile...)
	}
	for _, id := range from {
		if g.S.Cards[id].Ctrl != p || isSelf(f) && id != src || !isSelf(f) && !getFilter(costFilter.Replace(f)).card(g, id, g.payer(p, src)) {
			continue
		}
		n := 0
		for k, v := range g.S.Cards[id].Counters {
			if kind == "Any" || kind == k {
				n += v
			}
		}
		if n > 0 {
			ids, total = append(ids, id), total+n
		}
	}
	return
}

// apart tells whether the cards that pay this must have different names.
func (c CostPart) apart() bool { return strings.HasSuffix(c.Filter, "WithDifferentNames") }

const akin = ".sharesCreatureTypeWith"

// akin tells whether the two creatures that pay this must share a creature type, or the two cards a color.
func (c CostPart) akin() bool {
	return c.N == "2" && (strings.HasSuffix(c.Filter, akin) || c.Filter == "SameColor")
}

// kin are the others of some creatures that share a creature type with one, or of some cards that share a color.
func (g *Game) kin(id int, all []int, hue bool) []int {
	if hue {
		return slices.DeleteFunc(slices.Clone(all), func(x int) bool { return x == id || g.Chars(x).Colors&g.Chars(id).Colors == 0 })
	}
	fl := getFilter("Creature.Other+sharesCreatureTypeWith Self")
	return slices.DeleteFunc(slices.Clone(all), func(x int) bool { return !fl.card(g, x, &rctx{src: g.ref(id)}) })
}

// crewPower is a creature's power for crewing or saddling something, or with
// station for stationing it.
func (g *Game) crewPower(id, src int, station bool) int {
	what := "Crew"
	if station {
		what = "Station"
	} else if !g.Chars(src).Is("Vehicle") {
		what = "Saddle"
	}
	x := act{id: src, d: g.def(src), a: &Ability{P: Params{what: "True"}}, kind: "Activated", by: g.S.Cards[id].Ctrl}
	n, more := g.Chars(id).P, 0
	g.eachStatic("TapPowerValue", func(l *live) {
		if !g.about(l, "ValidCard", g.ref(id)) || !g.actOK(l.P["ValidSA"], x, &l.rc) {
			return
		}
		if v := l.P["Value"]; v == "Toughness" {
			n = g.Chars(id).T
		} else {
			rc := l.rc
			rc.src = g.ref(id)
			more += g.amount(&rc, v)
		}
	})
	return n + more
}

func (g *Game) cmcOf(ids []int) (n int) {
	for _, id := range ids {
		n += g.CMC(id)
	}
	return
}

// costFilter turns a filter as it is in a cost, where a semicolon stands between
// alternatives and a comma belongs to a name, into one as it is elsewhere.
var costFilter = strings.NewReplacer(", ", "; ", ";", ",")

// payableTypes is for a cost that has a creature type chosen and then needs cards
// of it: which types there are enough of, and the cost with any creature in
// place of those. Without such a cost it returns nil.
func (g *Game) payableTypes(p, src int, c Cost) (func(string) bool, []CostPart) {
	if !slices.ContainsFunc(c.Parts, func(x CostPart) bool { return x.Kind == "ChooseCreatureType" }) {
		return nil, nil
	}
	k := slices.IndexFunc(c.Parts, func(x CostPart) bool { return strings.HasSuffix(x.Filter, ".ChosenType") })
	if k < 0 {
		return nil, nil
	}
	parts := slices.Clone(c.Parts)
	parts[k].Filter = strings.TrimSuffix(parts[k].Filter, ".ChosenType")
	n, ids := g.amount(g.payer(p, src), parts[k].N), g.costCandidates(p, src, parts[k], c.Tap)
	return func(t string) bool {
		k := 0
		for _, id := range ids {
			if g.Chars(id).Is(t) {
				k++
			}
		}
		return k >= n
	}, parts
}

// canPayParts tests everything in a cost but the mana.
func (g *Game) canPayParts(p, src int, c Cost) bool {
	rc := g.payer(p, src)
	pl := &g.S.Players[p]
	if types, any := g.payableTypes(p, src, c); types != nil { // the type has not been chosen yet
		if !slices.ContainsFunc(g.creatureTypes(p), types) {
			return false
		}
		c.Parts = any
	}
	for _, part := range c.Parts {
		if part.totals() {
			if sum, need := part.total(g, g.costCandidates(p, src, part, c.Tap)); sum < need {
				return false
			}
		}
		if part.N == "X" && c.Least > 0 {
			part.N = strconv.Itoa(c.Least) // it will be chosen, and be at least this
		}
		if part.N == "Any" || part.N == "X" && g.rcDef(rc).payX() {
			continue // it will be chosen
		}
		if g.rcDef(rc).payX() { // so will this
			part.Filter = strings.ReplaceAll(part.Filter, "+cmcEQX", "")
			part.Filter = strings.ReplaceAll(part.Filter, ".cmcEQX", "")
		}
		n := g.costN(p, src, part, c.Tap)
		switch part.Kind {
		case "PayLife":
			if pl.Life < n || n > 0 && g.lifeLocked(p) || n > 0 && g.anyStatic("CantPayLife", func(l *live) bool {
				return g.about(l, "ValidPlayer", PlayerRef(p)) && !(l.P.is("ForCost") && g.now != nil)
			}) {
				return false
			}
		case "PayEnergy":
			if pl.Counters["ENERGY"] < n {
				return false
			}
		case "PayShards":
			if pl.Shards < n {
				return false
			}
		case "SubCounter":
			if g.S.Cards[src].Counters[part.Filter] < n {
				return false
			}
		case "RemoveAnyCounter":
			if _, total := g.anyCounters(p, src, part); total < n {
				return false
			}
		case "Mill", "ExileFromTop":
			if len(pl.Library) < n {
				return false
			}
		case "Crew":
			sum := 0
			for _, id := range g.costCandidates(p, src, part, c.Tap) {
				sum += max(0, g.crewPower(id, src, false))
			}
			if sum < n {
				return false
			}
		case "CollectEvidence":
			left := slices.Clone(pl.Grave)
			for _, x := range c.Parts { // not with a card that is exiled for another part
				if x.Kind != "ExileAnyGrave" {
					continue
				}
				if ids := g.costCandidates(p, src, x, c.Tap); len(ids) == g.amount(rc, x.N) {
					left = slices.DeleteFunc(left, func(id int) bool { return slices.Contains(ids, id) })
				}
			}
			if g.cmcOf(left) < n {
				return false
			}
		case "AddCounter":
			if _, f, ok := strings.Cut(part.Filter, "/"); ok && g.countValid(rc, f, Battlefield) == 0 {
				return false
			}
		case "Blight":
			if g.countValid(rc, "Creature.YouCtrl", Battlefield) == 0 {
				return false
			}
		case "Forage":
			if len(pl.Grave) < 3 && len(g.sacrificeable(g.matching(rc, "Food.YouCtrl", Battlefield), p)) == 0 {
				return false
			}
		default:
			if k := costKinds[part.Kind]; (k.cards() || k.kind == "lib") && part.Filter != "Hand" {
				can := g.costCandidates(p, src, part, c.Tap)
				if part.apart() {
					names := map[string]bool{}
					for _, id := range can {
						names[g.name(id)] = true
					}
					if len(names) < n {
						return false
					}
				}
				if len(can) < n {
					return false
				}
			}
		}
	}
	return g.fits(p, src, c.Tap, c.Parts, -1)
}

// fits tells whether each part of a cost can have cards of its own: a Bayou is
// a Swamp or a Forest to sacrifice, but not both. One card can be left out.
func (g *Game) fits(p, src int, tapping bool, parts []CostPart, without int) bool {
	var slots [][]int
	for i, x := range parts {
		same := func(y CostPart) bool { return y.Kind == x.Kind }
		if k := costKinds[x.Kind]; !k.cards() || x.Filter == "Hand" || without < 0 && !slices.ContainsFunc(parts[:i], same) && !slices.ContainsFunc(parts[i+1:], same) {
			continue
		}
		n, err := strconv.Atoi(x.N)
		if err != nil {
			continue
		}
		cand := g.costCandidates(p, src, x, tapping)
		if without >= 0 {
			cand = slices.DeleteFunc(slices.Clone(cand), func(id int) bool { return id == without })
		}
		for range n {
			slots = append(slots, cand)
		}
	}
	taken := map[int]int{} // the slot each card is in
	var place func(slot int, tried map[int]bool) bool
	place = func(slot int, tried map[int]bool) bool {
		for _, id := range slots[slot] {
			if tried[id] {
				continue
			}
			tried[id] = true
			if s, ok := taken[id]; !ok || place(s, tried) {
				taken[id] = slot
				return true
			}
		}
		return false
	}
	for s := range slots {
		if !place(s, map[int]bool{}) {
			return false
		}
	}
	return true
}

func (c Cost) free() bool { return c.Mana.CMC() == 0 && c.Mana.X == 0 }

// canPay tests a whole cost.
func (g *Game) canPay(p, src int, c Cost, sp *spend) bool {
	if sp != nil && sp.a == nil && g.S.Cards[src].Zone == Hand { // it will be on the stack
		defer func(was int) { g.lifting = was }(g.lifting)
		g.lifting = src + 1
	}
	if !g.canPayParts(p, src, c) {
		return false
	}
	if c.free() {
		return true
	}
	m := g.convert(p, g.withWater(c), sp)
	return len(g.affordable(p, m, g.sparing(p, src, c, m, g.manaSources(p, ternary(c.Tap, src, -1), sp)))) > 0
}

// drawers are who draws the cards of a cost: most often who pays it, but "have
// target opponent draw three cards" is a cost as well.
func (g *Game) drawers(rc *rctx, who string) []Ref {
	switch who, _ = strings.CutPrefix(who, "Player."); {
	case rc.it == nil || who == "" || who == "You":
		return []Ref{PlayerRef(rc.you)}
	case who == "Activator":
		return []Ref{PlayerRef(rc.it.Ctrl)}
	case who == "targetedBy":
		return targets(rc, rc.part, "p")
	}
	return g.defined(rc, who)
}

// sparing leaves out the sources of mana that have to stay untapped because
// tapping them for themselves is another part of the cost, if it can be paid so.
func (g *Game) sparing(p, src int, c Cost, m ManaCost, srcs []manaSource) []manaSource {
	for _, part := range c.Parts {
		if part.Kind != "tapXType" || part.N == "Any" || part.totals() || m.CMC() == 0 {
			continue
		}
		need := g.amount(g.payer(p, src), part.N)
		var both []int // those that make mana as well
		for _, id := range g.costCandidates(p, src, part, c.Tap) {
			if slices.ContainsFunc(srcs, func(s manaSource) bool { return s.card == id }) {
				both = append(both, id)
			} else {
				need--
			}
		}
		for _, id := range both {
			if need <= 0 {
				break
			}
			rest := slices.DeleteFunc(slices.Clone(srcs), func(s manaSource) bool { return s.card == id })
			if len(g.affordable(p, m, rest)) > 0 {
				srcs = rest
				need--
			}
		}
		if need > 0 {
			return nil
		}
	}
	return srcs
}

// withWater is a cost's mana, waterbending included.
func (g *Game) withWater(c Cost) ManaCost {
	m := c.Mana
	for _, p := range c.Parts {
		if n, err := strconv.Atoi(p.N); p.Kind == "Waterbend" && err == nil {
			m.Generic += n
		}
	}
	return m
}

func (g *Game) payFor(p, src int, c Cost, cancel bool, sp *spend) (r receipt) {
	if m := g.convert(p, g.withWater(c), sp); m.CMC() > 0 {
		r := g.payMana(p, m, src, c, sp)
		printed := 0 // other symbols may have been paid with life as well, see forLife
		for _, x := range c.Mana.Pips {
			printed += ternary(x&phyrexian != 0, 1, 0)
		}
		r.life = min(r.life, printed)
		return r
	}
	return
}

// pay pays a cost or undoes the action. It returns the cards given up.
func (g *Game) pay(p, src int, c Cost, cancel bool, sp *spend) (paid []Ref) {
	paid, _ = g.payAll(p, src, c, cancel, sp)
	return
}

// costN is how much of something is given up as part of a cost, which may be all
// that there is of it.
func (g *Game) costN(p, src int, part CostPart, tapping bool) int {
	if part.N != "All" {
		return g.amount(g.payer(p, src), part.N)
	}
	switch part.Kind {
	case "SubCounter":
		return g.S.Cards[src].Counters[part.Filter]
	case "RemoveAnyCounter":
		_, n := g.anyCounters(p, src, part)
		return n
	}
	return len(g.costCandidates(p, src, part, tapping))
}

func (g *Game) payAll(p, src int, c Cost, cancel bool, sp *spend) (paid []Ref, r receipt) {
	rc := g.payer(p, src)
	name := g.name(src)
	defer func(was int, paying bool) { g.actor, g.paying = was, paying }(g.actor, g.paying)
	g.actor, g.paying = p, true
	g.cycling = sp != nil && sp.a != nil && sp.a.P.is("Cycling")
	defer func() { g.cycling = false }()
	r = g.payFor(p, src, c, cancel, sp)
	if c.Tap {
		g.tap(src)
	}
	if c.Untap {
		g.untap(src)
	}
	pl := &g.S.Players[p]
	pick := func(why, prompt string, lo, hi int, harm bool, ids []int) []int {
		return g.chooseFrom(Decision{Player: p, Why: why, Prompt: name + ": " + prompt, Min: lo, Max: hi, Cancel: cancel, Harm: harm, Source: refp(g.ref(src))}, ids)
	}
	// tally picks cards one at a time until their values add up.
	tally := func(n int, prompt string, ids []int, val func(id int) int, do func(id int)) {
		ids = slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return val(id) <= 0 })
		for sum := 0; sum < n; {
			if len(ids) == 0 {
				panic(undo{ErrIllegal})
			}
			id := pick("crew", fmt.Sprintf("%s (%d of %d)", prompt, sum, n), 1, 1, true, ids)[0]
			sum += val(id)
			ids = slices.DeleteFunc(ids, func(x int) bool { return x == id })
			paid = append(paid, g.ref(id))
			do(id)
		}
	}
	for i, part := range c.Parts {
		n := 0
		if part.N != "Any" {
			n = g.costN(p, src, part, c.Tap)
		}
		k := costKinds[part.Kind]
		switch part.Kind {
		case "PayLife":
			if g.loseLife(p, n); n > 0 {
				g.trigger(Event{Mode: "PayLife", Player: p, N: n})
			}
		case "PayEnergy":
			g.playerCounters(p, "ENERGY", -n)
		case "PayShards":
			g.S.Players[p].Shards -= n
		case "SubCounter":
			g.addCounters(src, part.Filter, -n)
			r.less += n
		case "AddCounter":
			kind, f, ok := strings.Cut(part.Filter, "/")
			if !ok {
				g.addCounters(src, kind, n)
				break
			}
			_, _, sizes := sizeCounter(kind)
			what := ternary(sizes, strings.NewReplacer("P", "+", "M", "-").Replace(kind[:2])+"/"+strings.NewReplacer("P", "+", "M", "-").Replace(kind[2:]), strings.ToLower(kind))
			for _, id := range pick("counter", "put a "+what+" counter on", 1, 1, kind[0] == 'M', g.matching(rc, f, Battlefield)) {
				g.addCounters(id, kind, n)
				paid = append(paid, g.ref(id))
			}
		case "Draw":
			for _, r := range g.drawers(rc, part.Filter) {
				g.draw(r.I, n)
			}
		case "GainLife":
			g.gainLife(g.pickFoe(p, "Who gains the life?", g.ref(src)), n)
		case "AddCounterYou":
			g.playerCounters(p, part.Filter, n)
		case "FlipCoin":
			for range n {
				g.flip(rc)
			}
		case "DamageYou":
			g.damage(g.ref(src), PlayerRef(p), n, false)
		case "AddMana":
			if u, ok := parseProduced(part.Filter); ok {
				g.addUnits(p, g.ref(src), slices.Repeat(u, n))
			}
		case "Mill", "ExileFromTop":
			for _, id := range g.top(p, n) {
				g.putFor(id, ternary(part.Kind == "Mill", Graveyard, Exile), false, ternary(part.Kind == "Mill", "mill", ""))
				paid = append(paid, g.ref(id))
			}
		case "Crew":
			tally(n, "tap creatures with total power "+strconv.Itoa(n), g.costCandidates(p, src, part, c.Tap), func(id int) int { return g.crewPower(id, src, false) }, g.tap)
		case "CollectEvidence":
			tally(n, "exile cards with total mana value "+strconv.Itoa(n), pl.Grave, g.CMC, func(id int) { g.put(id, Exile, false) })
			g.trigger(Event{Mode: "CollectEvidence", Player: p})
		case "Waterbend", "RevealChosen":
		case "Blight":
			for _, id := range pick("counter", fmt.Sprintf("put %d -1/-1 counters on a creature you control", n), 1, 1, true, g.matching(rc, "Creature.YouCtrl", Battlefield)) {
				g.addCounters(id, "M1M1", n)
				paid = append(paid, g.ref(id))
			}
		case "ChooseCreatureType":
			opts := g.creatureTypes(p)
			if can, _ := g.payableTypes(p, src, c); can != nil {
				opts = slices.DeleteFunc(slices.Clone(opts), func(t string) bool { return !can(t) })
			}
			g.note(rc.src).Type = opts[g.chooseN(p, "type", name+": choose a creature type", rc.src, opts)]
		case "Forage":
			food := g.sacrificeable(g.matching(rc, "Food.YouCtrl", Battlefield), p)
			if len(food) > 0 && (len(pl.Grave) < 3 || g.yes(p, "pay", name+": sacrifice a Food instead of exiling three cards?", rc.src, cancel)) {
				g.sacrifice(pick("sacrifice", "sacrifice a Food", 1, 1, true, food)[0])
			} else {
				g.putAll(pick("exile", "exile three cards from your graveyard", 3, 3, true, pl.Grave), Exile, false)
			}
			g.trigger(Event{Mode: "Forage", Player: p})
		case "RemoveAnyCounter":
			for r.less += n; n > 0; n-- {
				ids, _ := g.anyCounters(p, src, part)
				if len(ids) == 0 {
					panic(undo{ErrIllegal})
				}
				id := pick("uncounter", "remove a counter from", 1, 1, true, ids)[0]
				want, _, _ := strings.Cut(part.Filter, "/")
				ks := sortedKeys(g.S.Cards[id].Counters)
				if want != "Any" {
					ks = []string{want}
				}
				g.addCounters(id, g.kindOf(p, name+": remove which counter?", rc.src, ks), -1)
			}
		case "PutCardToLibFromHand", "PutCardToLibFromGrave", "PutCardToLibFromBattlefield":
			pos, f, _ := strings.Cut(part.Filter, "/")
			for _, id := range pick("bottom", "put on your library", n, n, true, g.costCandidates(p, src, CostPart{part.Kind, part.N, f}, false)) {
				g.put(id, Library, pos == "-1")
			}
		default:
			cand := g.costCandidates(p, src, part, c.Tap)
			if later := slices.DeleteFunc(slices.Clone(c.Parts[i+1:]), func(x CostPart) bool { return x.Kind != part.Kind }); len(later) > 0 {
				// what the rest of the cost needs isn't there to be chosen
				cand = slices.DeleteFunc(slices.Clone(cand), func(id int) bool { return !g.fits(p, src, c.Tap, later, id) })
			}
			lo := n
			if part.N == "Any" {
				lo, n = 0, len(cand)
			}
			if part.Filter == "Hand" {
				lo, n = len(cand), len(cand)
			} else if part.Filter == "Random" {
				cand = g.random(cand, n)
			}
			if len(cand) < lo {
				panic(undo{ErrIllegal})
			}
			if n == 0 {
				cand = nil
			} else if part.apart() { // one after another, each with a name of its own
				left := slices.Clone(cand)
				for cand = nil; len(cand) < n; {
					if len(left) == 0 {
						panic(undo{ErrIllegal})
					}
					id := pick(strings.ToLower(k.verb), fmt.Sprintf("%s (%d of %d, with different names)", strings.ToLower(k.verb), len(cand)+1, n), 1, 1, true, left)[0]
					cand = append(cand, id)
					left = slices.DeleteFunc(left, func(x int) bool { return g.name(x) == g.name(id) })
				}
			} else if part.akin() && len(cand) > lo {
				one := func(among []int) int {
					return pick(strings.ToLower(k.verb), strings.ToLower(k.verb)+ternary(part.Filter == "SameColor", " two that share a color", " two that share a creature type"), 1, 1, true, among)[0]
				}
				id := one(cand)
				cand = []int{id, one(g.kin(id, cand, part.Filter == "SameColor"))}
			} else if part.Kind == "ExileSameGrave" {
				all := cand
				for cand = nil; len(cand) < n; {
					id := pick("exile", fmt.Sprintf("exile from one graveyard (%d of %d)", len(cand)+1, n), 1, 1, true, all)[0]
					cand = append(cand, id)
					all = slices.DeleteFunc(slices.Clone(all), func(x int) bool { return x == id || g.S.Cards[x].Owner != g.S.Cards[id].Owner })
				}
			} else if len(cand) > lo {
				cand = pick(strings.ToLower(k.verb), fmt.Sprintf("%s %s", strings.ToLower(k.verb), ternary(lo < n, "any number", strconv.Itoa(n))), lo, n, part.Kind != "Reveal" && part.Kind != "Behold", cand)
			}
			if sum, need := part.total(g, cand); sum < need {
				panic(undo{ErrIllegal})
			}
			for _, r := range g.refs(cand) {
				paid = append(paid, r)
				k.do(g, p, src, r)
			}
		}
	}
	return
}

// playerCounters gives a player counters, or with a negative number takes them away.
func (g *Game) playerCounters(p int, kind string, n int) {
	pl := &g.S.Players[p]
	if n > 0 {
		e := Event{Mode: "AddCounter", Player: p, N: n, Text: kind}
		if !g.replace(&e) || g.anyStatic("CantPutCounter", func(l *live) bool {
			return l.P.has("ValidPlayer") && g.about(l, "ValidPlayer", PlayerRef(p)) && l.P.or("CounterType", kind) == kind
		}) {
			return
		}
		n = e.N
	}
	if kind == "POISON" {
		pl.Poison = max(0, pl.Poison+n)
	} else {
		m := map[string]int{}
		for k, v := range pl.Counters {
			m[k] = v
		}
		if m[kind] = max(0, m[kind]+n); m[kind] == 0 {
			delete(m, kind)
		}
		pl.Counters = m
	}
	g.touch()
	g.fire(Event{Mode: "PlayerCounter", Player: p, N: n, Text: kind})
	if n > 0 {
		e := Event{Mode: "CounterAddedOnce", Player: p, N: n, Text: kind, Seq: g.S.Seq, Source: refp(PlayerRef(p))} // whoever gets them
		g.trigger(e)
		e.Mode, e.Source = "CounterPlayerAddedAll", refp(PlayerRef(g.actor)) // whoever gives them
		g.trigger(e)
	}
}

// chooseX asks for X, up to what can be paid. all adds to a cost with X chosen what
// changes it, which has to come last: a reduction may pay for a part of X.
func (g *Game) chooseX(p int, src Ref, cost Cost, sp *spend, cancel bool, all func(Cost, int) Cost) int {
	srcs := g.manaSources(p, ternary(cost.Tap, src.I, -1), sp)
	var opts []Option
	a, most := sp.a, 60
	if a == nil && sp.d != nil {
		a = sp.d.Spell
	}
	if a != nil && a.P.has("XMax") {
		most = max(0, g.amount(&rctx{src: src, you: p, def: a.Def}, a.P["XMax"]))
	}
	given := slices.ContainsFunc(cost.Parts, func(p CostPart) bool { return worthX.MatchString(p.Filter) }) // what is given up says which X there can be
	for x := 0; x <= most; x++ {
		c := all(cost.withX(x), x)
		if !g.canPayParts(p, src.I, c) {
			if given && x < 20 {
				continue
			}
			break
		}
		if m := g.convert(p, g.withWater(c), sp); !c.free() && len(g.affordable(p, m, g.sparing(p, src.I, c, m, srcs))) == 0 {
			if cost.Mana.X == 0 && x < 20 { // giving up more may make it cheaper
				continue
			}
			break
		}
		if cost.Most > 0 && x > cost.Most || cost.Most < 0 && x > 0 {
			break
		}
		if x >= cost.Least {
			opts = append(opts, Option{Label: fmt.Sprint(x), N: x})
		}
		if x > 0 && cost.Mana.X == 0 && !given && !slices.ContainsFunc(cost.Parts, func(c CostPart) bool { return c.N == "X" }) {
			break
		}
	}
	if len(opts) == 0 {
		panic(undo{ErrIllegal})
	}
	return opts[g.ask(Decision{Player: p, Kind: "choose", Why: "x", Prompt: "Choose X", Options: opts, Min: 1, Max: 1, Cancel: cancel, Source: &src}).Picks[0]].N
}
