package engine

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file runs the stack: it resolves spells and abilities, and walks their
// chains of effects.

func (g *Game) conditionOK(rc *rctx, p Params) bool {
	if p.has("ConditionPlayerTurn") && p.is("ConditionPlayerTurn") != (g.S.Active == rc.you) || p.is("ConditionOpponentTurn") && g.S.Active == rc.you || p.is("ConditionFirstCombat") && g.S.Combats > 1 {
		return false
	}
	if v, ok := p["ConditionPhases"]; ok && !g.inPhases(v) {
		return false
	}
	if w, ok := p["ConditionLifeTotal"]; ok && !g.lifeIs(rc, w, p["ConditionLifeAmount"]) {
		return false
	}
	if v, ok := p["ResolvedLimit"]; ok && rc.it != nil && g.S.Cards[rc.src.I].Used["R"+rc.it.TKey+partKey(rc.it)] > g.amount(rc, v) {
		return false
	}
	for _, k := range []string{"ConditionManaSpent", "ConditionManaNotSpent"} {
		if v, ok := p[k]; ok {
			m, _ := ParseManaCost(v)
			c, enough := g.castOf(rc), true
			need := map[uint8]int{}
			for _, pip := range m.Pips {
				need[pip&^phyrexian]++
			}
			for pip, n := range need {
				have := 0
				for i := range 6 {
					if c != nil && pip&(1<<i) != 0 {
						have += c.Each[i]
					}
				}
				if pip&snowMana != 0 && c != nil {
					have = c.Snow
				}
				enough = enough && have >= n
			}
			if enough == (k == "ConditionManaNotSpent") {
				return false
			}
		}
	}
	if c, ok := p["If"]; ok && !conditions[c](g, rc) {
		return false
	}
	if v, ok := p["ConditionPlayerDefined"]; ok {
		f := getFilter(p.or("ConditionPlayerContains", "Player"))
		if !slices.ContainsFunc(g.defined(rc, v), func(r Ref) bool { return r.K == "p" && f.player(g, r.I, rc) }) {
			return false
		}
	}
	f, ok := p["ConditionPresent"]
	none, not := p["ConditionNotPresent"]
	if f += none; ok || not {
		n := 0
		if d, ok := p["ConditionDefined"]; ok {
			for _, r := range g.defined(rc, d) {
				if r = g.asCard(r); r.K == "c" && g.refMatches(getFilter(f), r, rc) || r.K == "p" && getFilter(f).player(g, r.I, rc) {
					n++
				}
			}
		} else {
			who := g.defined(rc, p["PresentPlayer"])
			for _, z := range strings.Split(p.or("ConditionZone", "Battlefield"), ",") {
				ids := g.matching(rc, f, zoneNames[z])
				if z == "Stack" && rc.it != nil && rc.it.Kind == "spell" && rc.src.K == "c" && g.S.Cards[rc.src.I].Zone == StackZone &&
					!slices.Contains(ids, rc.src.I) && getFilter(f).card(g, rc.src.I, rc) { // the spell that is resolving is still there
					ids = append(slices.Clone(ids), rc.src.I)
				}
				for _, id := range ids {
					if c := &g.S.Cards[id]; !g.arriving(id, rc, f) && (who == nil || slices.Contains(who, PlayerRef(ternary(c.Zone == Battlefield, c.Ctrl, c.Owner)))) {
						n++
					}
				}
			}
		}
		if !compare(g, rc, n, p.or("ConditionCompare", ternary(not, "EQ0", "GE1"))) {
			return false
		}
	}
	if v, ok := p["ConditionCheckSVar"]; ok && !compare(g, rc, g.amount(rc, v), p.or("ConditionSVarCompare", "GE1")) {
		return false
	}
	if c, ok := p["Condition"]; ok && !conditions[c](g, rc) {
		return false
	}
	return true
}

func (g *Game) resolveTop() {
	s := g.S
	g.asked, g.bared = 0, nil
	it := s.Stack[len(s.Stack)-1]
	s.Stack = s.Stack[:len(s.Stack)-1]
	d := g.DB.Get(it.Def)

	// Drop targets that have become illegal; if there were targets and none is
	// left, the whole thing does nothing.
	had, have := false, false
	it.Parts = slices.Clone(it.Parts)
	for i := range it.Parts {
		p := &it.Parts[i]
		if len(p.Targets) == 0 {
			continue
		}
		had = true
		if d.Ability(p.Key) == nil {
			panic(fmt.Sprintf("no %s in %s for %+v", p.Key, it.Def, it))
		}
		legal := g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: &it, part: i}, d.Ability(p.Key))
		var ts []Ref
		var div []int
		for k, r := range p.Targets {
			if slices.Contains(legal, r) {
				ts = append(ts, r)
				if k < len(p.Div) {
					div = append(div, p.Div[k])
				}
			}
		}
		p.Targets, p.Div = ts, div
		have = have || len(ts) > 0
	}
	fizzled := had && !have
	if len(it.Parts) > 0 && d.Ability(it.Parts[0].Key) != nil && d.Ability(it.Parts[0].Key).P.is("CantFizzle") {
		fizzled = false
	}
	g.event(Event{Mode: ternary(fizzled, "Fizzle", "Resolve"), Card: &it.Src, Player: it.Ctrl, Item: it.ID, Text: it.Text})

	if it.Kind == "spell" {
		g.resolveSpell(&it, d, fizzled)
		return
	}
	if fizzled {
		return
	}
	if len(it.Parts) > 0 { // how often this ability has resolved, for those that care
		c := &g.S.Cards[it.Src.I]
		c.Used = bump(c.Used, "R"+it.TKey+it.Parts[0].Key)
	}
	if it.TKey != "" {
		t := d.trigger(it.TKey)
		rc := &rctx{src: it.Src, you: it.Ctrl, it: &it}
		// An "if" condition is checked again as the trigger resolves.
		if t.Def.Ability(it.TKey) == nil && !t.P.is("NoResolvingCheck") && !g.presentOK(rc, t.recheck()) {
			return
		}
		once := "did:" + it.Def + it.TKey // "do this only once each turn"
		if g.usedUp(t, once, rc) {
			return
		}
		if w, ok := t.P["OptionalDecider"]; ok {
			for _, r := range g.defined(rc, ternary(w == "True", "You", w)) {
				if r.K == "p" && !g.yes(r.I, "may", d.called(cmp.Or(t.says(d.does(&it)), d.Name+": use it?"), d.Name), it.Src, false) {
					return
				}
			}
		}
		if t.P.has("ResolvedLimit") {
			c := &g.S.Cards[it.Src.I]
			c.Used = bump(c.Used, once)
		}
	}
	if len(it.Parts) > 0 && it.Kind == "trigger" {
		if a := d.Ability(it.Parts[0].Key); a.Kind == "AB" && a.P.has("Cost") && a.P["Cost"] != "0" {
			g.owed, g.owedAt = &it, 0
			prompt := d.Name + ": " + payText(a.P["Cost"]) + "?"
			var ok bool
			var paid []Ref
			if a.Cost.hasX(d) && !(a.Cost.Mana.X > 0 && d.setX()) && g.S.Cards[it.Src.I].X == 0 { // X is chosen now
				sp := &spend{id: it.Src.I, d: g.def(it.Src.I), a: a}
				if ok = g.canPay(it.Ctrl, it.Src.I, a.Cost.withX(0), sp) && g.yes(it.Ctrl, "pay", prompt, it.Src, false); ok {
					it.X = g.chooseX(it.Ctrl, it.Src, a.Cost, sp, false, func(c Cost, _ int) Cost { return c })
					paid = g.pay(it.Ctrl, it.Src.I, a.Cost.withX(it.X), false, sp)
				}
			} else {
				ok, paid = g.offer(it.Ctrl, it.Src.I, a.P["Cost"], prompt)
			}
			g.owed = nil
			if !ok {
				return
			}
			if len(paid) > 0 {
				it.Paid = paid
			}
		}
	}
	g.runParts(&it, 0)
	g.now = nil
	if it.Kind != "spell" {
		g.trigger(Event{Mode: "AbilityResolves", Card: &it.Src, Player: it.Ctrl, Item: it.ID, cause: &it})
	}
}

// recheck is what has to be true still as a trigger resolves, which may be less
// than what sets it off: "when an opponent has 10 or less life, if this is an
// enchantment".
func (t *Trigger) recheck() Params {
	k, ok := t.P["ResolvingCheck"]
	if !ok {
		return t.P
	}
	n := strings.TrimPrefix(k, "IsPresent")
	p := Params{"IsPresent": t.P[k]}
	if v, ok := t.P["PresentCompare"+n]; ok {
		p["PresentCompare"] = v
	}
	return p
}

// usedUp reports whether a trigger has done all that it can do in a turn.
func (g *Game) usedUp(t *Trigger, key string, rc *rctx) bool {
	n, ok := t.P["ResolvedLimit"]
	return ok && g.S.Cards[rc.src.I].Used[key] >= g.amount(rc, n)
}

// rebound exiles a spell as it resolves, to be cast again at its controller's next upkeep.
func (g *Game) rebound(it *Item, d *CardDef) {
	g.put(it.Src.I, Exile, false)
	if r := g.ref(it.Src.I); g.S.Cards[r.I].Zone == Exile {
		g.last(Lasting{Item: Item{Kind: "trigger", Def: "rules", Src: r, Ctrl: it.Ctrl, Own: []Ref{r}, Text: d.Name + " trigger"}, Trigs: []string{"V:Rebound"}, Once: true, Until: "perm"})
	}
}

func (g *Game) resolveSpell(it *Item, d *CardDef, fizzled bool) {
	id := it.Src.I
	c := &g.S.Cards[id]
	bestowed := it.Cast != nil && it.Cast.How == "Bestow"
	if it.Cast != nil && it.Cast.How == "Mutate" {
		if !fizzled {
			g.mutate(it)
			return
		}
		bestowed = true // it is an ordinary creature spell then
	}
	_, rebound := g.kwArg(id, d, "Rebound")
	if rebound = rebound && !fizzled && it.Cast != nil && it.Cast.From == Hand && !c.Token; rebound && d.IsPermanent() {
		g.rebound(it, d)
		return
	}
	if d.IsPermanent() && (!fizzled || bestowed) {
		o := enterOpts{side: c.Side, as: c.As, down: c.Down, tapped: it.Cast != nil && it.Cast.How == "Sneak"}
		for _, e := range g.S.Effects { // what the spell was given, the permanent has (rule 400.7a)
			if e.Ref == it.Src && e.Until != "ever" {
				o.fx = append(o.fx, e)
			}
		}
		if _, own := d.kwArg("Suspend"); it.Cast != nil && it.Cast.How == "Suspend" && !own { // it was only given suspend
			o.fx = append(o.fx, Effect{Until: "perm", By: it.Ctrl, KW: Haste})
		}
		for _, k := range []string{"Blitz", "Evoke", "Warp"} {
			if _, own := d.kwArg(k); it.Cast != nil && it.Cast.How == k && !own { // another card gave it that
				_, text, extra := splitKeywords(k + ":0")
				o.fx = append(o.fx, Effect{Until: "perm", By: it.Ctrl, Text: text, Grants: extra})
			}
		}
		for _, x := range it.Paid { // what was exiled to cast it is "the exiled card"
			if x.K == "c" && g.S.Cards[x.I].Zone == Exile && g.S.Cards[x.I].Z == x.Z+1 {
				o.with = append(o.with, g.ref(x.I))
			}
		}
		if len(it.Parts) > 0 && len(it.Parts[0].Targets) > 0 && (d.Is("Aura") || it.Cast != nil && it.Cast.How == "Bestow") {
			o.att = &it.Parts[0].Targets[0]
		}
		for _, e := range g.Chars(id).Extra { // a keyword that only the spell was given, and whose cost was paid
			if n, _, _ := strings.Cut(strings.TrimPrefix(e.Def, "kw:"), ":"); e.K == "K" && it.Cast.times(n) > 0 {
				o.fx = append(o.fx, Effect{Until: "perm", By: it.Ctrl, Grants: []Grant{e}})
			}
		}
		if it.Cast != nil {
			for _, x := range it.Cast.Plus {
				if k, ok := strings.CutPrefix(x, "KW:"); ok { // mana gave it a keyword
					i := strings.LastIndex(k, ":")
					kw, text, extra := splitKeywords(k[:i])
					o.fx = append(o.fx, Effect{Until: k[i+1:], By: it.Ctrl, KW: kw, Text: text, Grants: extra})
					continue
				}
				w := strings.Split(x, "_")
				if o.counters == nil {
					o.counters = map[string]int{}
				}
				o.counters[w[2]] += g.amount(&rctx{src: it.Src, you: it.Ctrl, def: g.DB.Get(w[0])}, w[3])
			}
		}
		g.enter(id, it.Ctrl, o)
		if it.Cast.times("Gift") > 0 {
			g.give(it, d)
		}
		return
	}
	if !fizzled && !d.IsPermanent() {
		if slices.Contains(d.Keywords, "Ascend") {
			g.ascend(&rctx{you: it.Ctrl})
		}
		if it.Cast.times("Gift") > 0 {
			g.give(it, d)
		}
		if it.Cast != nil && it.Cast.How == "Overload" { // every "target" becomes "each"
			for i := range it.Parts {
				if f, ok := d.Ability(it.Parts[i].Key).P["ValidTgts"]; ok {
					rc := &rctx{src: it.Src, you: it.Ctrl, it: it}
					all := g.refs(g.matching(rc, f, Battlefield))
					for _, p := range g.S.Around(g.S.Active) {
						if getFilter(f).player(g, p, rc) {
							all = append(all, PlayerRef(p))
						}
					}
					it.Parts[i].Targets = all
				}
			}
		}
		g.runParts(it, 0)
		if slices.Contains(d.Keywords, "Epic") {
			g.runSub(&rctx{src: it.Src, you: it.Ctrl, it: it}, "V:KwEpic")
		}
	}
	c = &g.S.Cards[id]
	if c.Zone != StackZone || c.Z != it.Src.Z {
		return
	}
	switch {
	case it.Cast.times("Buyback") > 0 && !fizzled:
		g.put(id, Hand, false)
	case it.Exile:
		g.put(id, Exile, false)
	case rebound:
		g.rebound(it, d)
	case d.Back && d.AltMode == "Adventure" && !fizzled && !c.Token:
		g.put(id, Exile, false)
		g.S.Cards[id].Mark = "adventure"
	case !fizzled && !c.Token && slices.Contains(d.Keywords, "Paradigm"):
		g.put(id, Exile, false)
		g.last(Lasting{Item: Item{Kind: "trigger", Def: "rules", Src: g.ref(id), Ctrl: it.Ctrl, Own: []Ref{g.ref(id)}, Text: d.Name + " trigger"}, Trigs: []string{"V:Paradigm"}, Turn: g.S.Turn + 1, Until: "perm"})
	case it.Cast != nil && strings.HasPrefix(it.Cast.How, "Suspend") && c.Token:
		g.put(id, Exile, false)
	case d.Back && d.AltMode == "Omen" && !fizzled && !c.Token:
		g.put(id, Library, false)
		g.shuffle(c.Owner)
	case !fizzled && !c.Token && slices.Contains(d.Keywords, "Cipher"):
		on := g.chooseCards(it.Ctrl, g.matching(&rctx{you: it.Ctrl, src: it.Src}, "Creature.YouCtrl", Battlefield), 0, 1, "copy", d.Name+": cipher: exile it encoded on a creature?", false)
		if len(on) == 0 {
			g.putFor(id, Graveyard, false, "resolve")
			break
		}
		g.put(id, Exile, false)
		g.last(Lasting{Item: Item{Kind: "trigger", Def: "rules", Src: g.ref(id), Ctrl: it.Ctrl, Own: []Ref{g.ref(on[0])}, Text: d.Name + " trigger"}, Trigs: []string{"V:Cipher"}, Until: "perm"})
	default:
		g.putFor(id, Graveyard, false, ternary(fizzled, "", "resolve"))
	}
}

// alsoOthers reports whether an effect with targets does something even if
// none was chosen: "this creature and up to one target creature".
func alsoOthers(a *Ability) bool {
	return strings.HasSuffix(a.P["Defined"], " & Targeted") || a.P["Defined"] == "You" && a.P["TargetMin"] == "0"
}

// runParts runs an item's effects from the given one on.
func (g *Game) runParts(it *Item, from int) {
	defer func(was int, now *Item, asking *rctx) { g.actor, g.now, g.asking = was, now, asking }(g.actor, g.now, g.asking)
	mine, more := false, false // the damage of this part, and of more after it, is dealt at once
	for i := from; i < len(it.Parts); i++ {
		a := g.DB.Get(it.Def).Ability(it.Parts[i].Key)
		rc := &rctx{src: it.Src, you: it.Ctrl, it: it, part: i}
		g.actor, g.now, g.asking = it.Ctrl, it, rc
		if a.P.has("ValidTgts") && len(it.Parts[i].Targets) == 0 && !a.P.has("ThisDefinedAndTgts") && !alsoOthers(a) || !g.conditionOK(rc, a.P) {
			continue
		}
		e := effects[a.API]
		if a.P.has("OptionalDecider") || a.P.has("Optional") && e.spec["Optional"] == "" {
			ok := true
			w := a.P.or("OptionalDecider", a.P["Optional"])
			for _, r := range g.defined(rc, ternary(w == "True", "You", w)) {
				ok = ok && (r.K != "p" || g.yes(r.I, "may", g.name(it.Src.I)+": "+optionText(g, rc, a)+"?", it.Src, false))
			}
			if !ok {
				continue
			}
		}
		if u, ok := a.P["UnlessCost"]; ok {
			paid := false
			if t, ok := a.P["UnlessTimes"]; ok { // all of it at once, since a part of it does not help
				u = timesCost(u, g.amount(rc, t))
			}
			// Numbers in it are those of this ability, not of the player who pays.
			u = costNumber.ReplaceAllStringFunc(u, func(s string) string {
				if v := strings.Trim(s, "</>"); g.rcDef(rc).SVars[v] != "" {
					return strings.Replace(s, v, strconv.Itoa(g.amount(rc, v)), 1)
				}
				return s
			})
			for _, r := range g.defined(rc, a.P.or("UnlessPayer", "TargetedController")) {
				if r.K == "p" && !paid {
					if _, isVar := g.rcDef(rc).SVars[u]; isVar || u == "X" {
						u = fmt.Sprint(g.amount(rc, u))
					}
					u := u
					if u == "LifeTotalHalfUp" {
						u = fmt.Sprintf("PayLife<%d>", (g.S.Players[r.I].Life+1)/2)
					}
					g.owed, g.owedAt = it, i
					ok, gave := g.offer(r.I, it.Src.I, u, g.name(it.Src.I)+": "+payText(u)+"?")
					g.owed = nil
					if paid = ok; len(gave) > 0 {
						it.Paid = gave
					}
				}
			}
			ok := paid
			if ok != a.P.is("UnlessSwitched") {
				if w := a.P["UnlessResolveSubs"]; w == "WhenPaid" && !ok || w == "WhenNotPaid" && ok {
					break // the rest of the chain depends on it
				}
				continue
			}
			if w := a.P["UnlessResolveSubs"]; w == "WhenPaid" && !ok || w == "WhenNotPaid" && ok {
				if e.run != nil {
					e.run(g, rc, a)
				}
				break
			}
		}
		if a.P.is("ForgetOtherTargets") {
			g.memo(rc, func([]Ref) []Ref { return nil })
		}
		if a.P.is("RememberTargets") {
			g.remember(rc, it.Parts[i].Targets...)
		}
		if g.linked == nil && (deals[a.API] || a.P.has("DamageMap")) {
			g.linked, mine, more = []linked{}, true, deals[a.API] && a.P.has("DamageMap")
		}
		if e.run != nil {
			if gathers[a.API] {
				g.atOnce(func() { e.run(g, rc, a) })
			} else {
				e.run(g, rc, a)
			}
		}
		g.touch()
		if mine && (!more || a.API == "DamageResolve") {
			g.linkUp()
			mine = false
		}
		if g.linked == nil {
			g.flush()
		}
	}
	if mine {
		g.linkUp()
		g.flush()
	}
}

// deals are the effects that deal damage.
var deals = map[string]bool{"DealDamage": true, "DamageAll": true, "EachDamage": true, "Fight": true}

// gathers are the effects that put what they put onto the battlefield there all
// at once.
var gathers = map[string]bool{"Token": true, "CopyPermanent": true, "ChangeZone": true, "ChangeZoneAll": true, "Dig": true, "DigUntil": true, "DigMultiple": true, "Myriad": true}

// optionText describes an effect for a question about whether to use it.
func optionText(g *Game, rc *rctx, a *Ability) string {
	s := a.P["SpellDescription"]
	if s == "" && rc.it != nil { // what it is a part of says it
		if d := g.DB.Get(rc.it.Def); rc.it.TKey != "" {
			if t := d.trigger(rc.it.TKey); t != nil {
				s = t.says("")
			}
		} else if len(rc.it.Parts) > 0 {
			if x := d.Ability(rc.it.Parts[0].Key); x != nil {
				s = x.P["SpellDescription"]
			}
		}
	}
	if s != "" && s != "None" {
		return strings.TrimSuffix(g.called(s, rc.src.I), ".")
	}
	return strings.ToLower(a.API)
}

// runSub runs another chain in the middle of an effect, as part of the same
// item, so that it sees the same targets and memory. Targets that such a chain
// asks for itself are chosen now.
func (g *Game) runSub(rc *rctx, key string) {
	a := g.rcDef(rc).Ability(key)
	if a == nil {
		return
	}
	it := *rc.it
	it.Parts = slices.Clone(rc.it.Parts[:rc.part+1])
	from := len(it.Parts)
	if !g.tryParts(&it, a) {
		return
	}
	g.runParts(&it, from)
	rc.it.Own = it.Own
}

// tryParts is buildParts for something that is simply dropped when it has no legal target.
func (g *Game) tryParts(it *Item, a *Ability) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if u, isUndo := r.(undo); isUndo && u.err == ErrIllegal {
				ok = false
				return
			}
			panic(r)
		}
	}()
	g.buildParts(it, a, false)
	return true
}

// memo changes what the running ability's source remembers.
func (g *Game) memo(rc *rctx, f func([]Ref) []Ref) {
	if n := rc.it.Eff; n != 0 {
		rc.it.Own = f(slices.Clone(rc.it.Own))
		for i := range g.S.Lasting {
			if g.S.Lasting[i].ID == n {
				g.S.Lasting[i].Item.Own = rc.it.Own
			}
		}
		return
	}
	n := g.note(rc.src)
	n.Mem = f(slices.Clone(n.Mem))
}

func (g *Game) remember(rc *rctx, rs ...Ref) {
	if len(rs) > 0 {
		g.memo(rc, func(m []Ref) []Ref { // each thing once
			for _, r := range rs {
				if !slices.Contains(m, r) {
					m = append(m, r)
				}
			}
			return m
		})
	}
}

// laterItem makes the stack item for a delayed or reflexive trigger.
func (g *Game) laterItem(rc *rctx, a *Ability) Item {
	it := Item{Kind: "trigger", Def: a.Def.Key, Src: rc.src, Ctrl: rc.you, Text: g.name(rc.src.I) + " trigger",
		Trig: rc.it.Trig, X: rc.it.X, Cast: g.castOf(rc), Paid: rc.it.Paid}
	if d, ok := a.P["RememberObjects"]; ok {
		if it.Own = slices.Clone(g.defined(rc, d)); d == "TriggeredCardLKICopy" {
			it.Own = g.asTheyWere(rc, it.Own)
		}
		if d == "Targeted" { // "return target card to the battlefield. When you do, it fights …"
			for i, r := range it.Own {
				if r.K == "c" && g.S.Cards[r.I].Zone == Battlefield && g.S.Cards[r.I].Z == r.Z+1 {
					it.Own[i] = g.ref(r.I)
				}
			}
		}
	}
	return it
}

// last adds a lasting effect to the game.
func (g *Game) last(l Lasting) {
	g.S.Clock++
	g.S.NextItem++
	l.TS, l.ID = g.S.Clock, g.S.NextItem
	if l.Item.Eff != 0 {
		l.Item.Eff = l.ID
	}
	g.S.Lasting = append(g.S.Lasting, l)
	g.touch()
}

// atEnd sets up "sacrifice it at the beginning of the next end step" and the like.
func (g *Game) atEnd(rc *rctx, what string, rs []Ref) {
	if what == "" || len(rs) == 0 {
		return
	}
	g.last(Lasting{Item: Item{Kind: "trigger", Def: "rules", Src: rc.src, Ctrl: rc.you, Own: rs, Text: g.name(rc.src.I) + " trigger"},
		Trigs: []string{"V:End" + what}, Once: true, Turn: g.S.Turn, Until: "perm"})
}

// addEffect starts a continuous effect with the duration its ability gives.
func (g *Game) addEffect(e Effect, rc *rctx, a *Ability) {
	e.By = rc.you
	g.S.Clock++
	e.TS = g.S.Clock
	switch d := durations[a.P["Duration"]]; d {
	case "host", "eothost", "hostctl":
		if !g.onField(rc.src) {
			return // the source left before this resolved
		}
		src := rc.src
		e.While, e.Until = &src, ternary(d == "eothost", "eot", "perm")
		if d == "hostctl" {
			e.Held = "LoseControl"
		}
	case "hosttap":
		if !g.onField(rc.src) || !g.S.Cards[rc.src.I].Tapped {
			return
		}
		e.While, e.Held, e.Until = refp(rc.src), "Untap", "perm"
	case "unattached":
		if a := g.attachedTo(rc.src); a == nil || *a != e.Ref {
			return
		}
		e.While, e.Held, e.Until = refp(rc.src), "Unattached", "perm"
	default:
		e.Until = d
	}
	g.S.Effects = append(g.S.Effects, e)
	g.touch()
}

// reveal shows cards to both players, or to one.
func (g *Game) reveal(p int, ids []int, only int) {
	if len(ids) == 0 {
		return
	}
	e := Event{Mode: "Reveal", Player: p, Only: only, N: len(ids)}
	for _, id := range ids {
		e.Cards = append(e.Cards, g.ref(id))
		e.Defs = append(e.Defs, g.defKey(id))
	}
	if only != 0 {
		g.sees(1<<(only-1), ids)
	} else {
		if g.bared == nil {
			g.bared = map[int]bool{}
		}
		for _, id := range ids {
			g.bared[id] = true
		}
		g.sees(3, ids)
	}
	g.event(e)
}

func (g *Game) refs(ids []int) (out []Ref) {
	for _, id := range ids {
		out = append(out, g.ref(id))
	}
	return
}

func (g *Game) chooseRef(d Decision, rs []Ref) (out []Ref) {
	d.Kind = "choose"
	for i := range rs {
		d.Options = append(d.Options, Option{Label: g.refName(rs[i]), Ref: refp(rs[i])})
	}
	for _, i := range g.ask(d).Picks {
		out = append(out, rs[i])
	}
	return
}

// chooseN asks for one of some labels and returns its index.
func (g *Game) chooseN(p int, why, prompt string, src Ref, labels []string) int {
	var opts []Option
	for i, l := range labels {
		opts = append(opts, Option{Label: l, N: i})
	}
	return g.ask(Decision{Player: p, Kind: "choose", Why: why, Prompt: prompt, Options: opts, Min: 1, Max: 1, Source: &src}).Picks[0]
}

// kindOf has a player choose one of several kinds of counters.
func (g *Game) kindOf(p int, prompt string, src Ref, kinds []string) string {
	labels := make([]string, len(kinds))
	for i, k := range kinds {
		labels[i] = counterName(k)
	}
	return kinds[g.chooseN(p, "which counter", prompt, src, labels)]
}

func counterName(k string) string {
	return ternary(k == "P1P1", "+1/+1", ternary(k == "M1M1", "-1/-1", strings.ToLower(k)))
}

// give hands over the gift that was promised as a spell was cast.
func (g *Game) give(it *Item, d *CardDef) {
	if a := d.Ability("V:GiftAbility"); a != nil {
		x := *it
		x.Parts = flatten(a)
		g.runParts(&x, 0)
		g.trigger(Event{Mode: "GiveGift", Player: it.Ctrl, Card: &it.Src})
	}
}

var costNumber = regexp.MustCompile(`<[A-Z]\w*[/>]`)
