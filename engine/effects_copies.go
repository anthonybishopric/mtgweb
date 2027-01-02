package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Effects about tokens, and copies of permanents.

func init() {
	api("Token", `RememberOriginalTokens TokenScript:token TokenAmount:num TokenOwner:who TokenTapped RememberTokens TokenPower,TokenToughness:num TokenAttacking:whoflag AtEOT:Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|SacrificeCombat|ExileCombat
		PumpKeywords:kw PumpDuration:dur AttachedTo,TokenBlocking,TokenRemembered:who ImprintTokens GiftDescription,LockTokenScript:text WithCountersType:counter WithCountersAmount:num`, (*Game).doToken)
	api("CopyPermanent", copyParams+` WithDifferentNames TokenBlocking:who WithCountersType:counter WithCountersAmount:num NumCopies:num AttachedTo:who TokenTapped TokenAttacking:whoflag RememberTokens ImprintTokens DefinedName:text AtEOTTrig:Sacrifice|Exile|You_Sacrifice|You_Exile AtEOTCondition:num AtEOTDesc:text AtEOT:SacrificeUpkeep|Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|SacrificeCombat|ExileCombat Controller:who
		Populate Choices:valid Chooser:who PumpDuration:dur DoesntHaveThisAbility RemoveCardTypes RemoveSubTypes TokenRemembered:who SetLoyalty:num`, (*Game).copyPermanent)
	api("Clone", copyParams+"Choices:valid ChoiceZone:zone CloneTarget:who Duration:dur Optional:optional GainThisAbility IntoPlayTapped RememberCloneOrigin ChoiceOptional ExcludeChosen RemoveCardTypes RemoveSubTypes RemoveCost", (*Game).doClone)
	api("Investigate", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			for range g.amount(rc, a.P.or("Num", "1")) {
				g.makeTokens(TokenKey("c_a_clue_draw"), 1, p, enterOpts{})
				g.fire(Event{Mode: "Investigated", Player: p})
			}
		}
	})
	api("ReplaceToken", "Type:Amount|AddToken|ReplaceToken Amount:Twice|HalfDown|HalfUp|Thrice|1|2 TokenScript:tokenchosen ValidChoices:valid", (*Game).replaceToken)
	api("Amass", "Type:text Num:num RememberAmass", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["Num"])
		t := strings.TrimSuffix(a.P["Type"], "s")
		t = ternary(t == "", "Zombie", t)
		for _, p := range g.players(rc, a, "You") {
			ids := g.matching(&rctx{src: rc.src, you: p}, "Army.YouCtrl", Battlefield)
			if len(ids) == 0 {
				ids = g.makeTokens(TokenKey("b_0_0_"+strings.ToLower(t)+"_army"), 1, p, enterOpts{})
			} else {
				ids = g.chooseCards(p, ids, 1, 1, "counter", "Amass", false)
			}
			for _, id := range ids {
				if !g.Chars(id).Is(t) {
					g.addEffect(Effect{Ref: g.ref(id), Types: []string{t}}, rc, a.cloneWith("Duration", "Permanent"))
				}
				g.addCounters(id, "P1P1", n)
				if a.P.is("RememberAmass") {
					g.remember(rc, g.ref(id))
				}
			}
		}
	})
	effects["Amass"].spec["Type"] = "Goblin|Sliver|Zombies|Orcs|Zombie|Orc|Slivers|Goblins"
	api("Myriad", "", func(g *Game, rc *rctx, a *Ability) { // a copy for each opponent who is not the one it attacks
		def, fx := g.copiedFrom(rc.src)
		var made []int
		for _, p := range g.S.Foes(rc.you) {
			if at := PlayerRef(p); !slices.Contains(g.defender(rc, true), at) && g.yes(rc.you, "may", g.name(rc.src.I)+": attack "+g.S.Players[p].Name+" with a copy?", rc.src, false) {
				made = append(made, g.makeTokens(def, 1, rc.you, enterOpts{tapped: true, attacked: true, at: &at, fx: fx})...)
			}
		}
		g.atEnd(rc, "ExileCombat", g.refs(made))
	})
	api("Endure", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Num", "1"))
		for _, r := range g.subjects(rc, a, "Self") {
			if n <= 0 || r.K != "c" {
				continue
			}
			p := g.ctrlLast(r)
			if g.onField(r) && g.chooseN(p, "mode", g.name(r.I)+" endures "+strconv.Itoa(n), r, []string{fmt.Sprintf("Put %d +1/+1 counters on it", n), fmt.Sprintf("Create a %d/%d Spirit", n, n)}) == 0 {
				g.addCounters(r.I, "P1P1", n)
				continue
			}
			g.makeTokens(TokenKey("w_x_x_spirit"), 1, p, enterOpts{fx: []Effect{{Copy: true, Set: true, Until: "perm", P: n, T: n}}})
		}
	})
	api("Recruit", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.draw(p, 1)
			for _, id := range g.chooseCards(p, g.S.Players[p].Hand, 1, 1, "discard", "Recruit: discard a card", true) {
				land := g.def(id).Is("Land")
				g.discard(id)
				if !land {
					g.makeTokens(TokenKey("w_1_1_human_soldier"), 1, p, enterOpts{})
				}
			}
		}
	})
	api("Incubate", "Amount,Times:num", func(g *Game, rc *rctx, a *Ability) {
		who := rc.you
		for _, p := range g.players(rc, a, "You") {
			who = p
		}
		for range g.amount(rc, a.P.or("Times", "1")) {
			g.makeTokens(TokenKey("incubator_c_0_0_a_phyrexian"), 1, who, enterOpts{counters: map[string]int{"P1P1": g.amount(rc, a.P.or("Amount", "1"))}})
		}
	})
	api("Meld", "Name,Primary,Secondary,SecondaryType:text Tapped Attacking", (*Game).meld)
}

// doToken is the effect Token.
func (g *Game) doToken(rc *rctx, a *Ability) {
	fights := a.P.or("TokenAttacking", "False") != "False"
	o := enterOpts{tapped: a.P.is("TokenTapped") || fights, attacked: fights, at: g.aim(rc, a.P["TokenAttacking"])}
	if a.P.has("TokenPower") || a.P.has("TokenToughness") {
		var is Chars // the size on the token itself, for one of the two that is not said
		if l := names(a.P["TokenScript"]); len(l) > 0 && g.DB.Get(TokenKey(l[0])) != nil {
			is = g.DB.Get(TokenKey(l[0])).base
		}
		x, y := a.P.or("TokenPower", strconv.Itoa(is.P)), a.P.or("TokenToughness", strconv.Itoa(is.T))
		p := g.amount(rc, x)
		o.fx = append(o.fx, Effect{Copy: true, Set: true, Until: "perm", P: p, T: ternary(x == y, p, g.amount(rc, y))}) // X may be random
	}
	o.counters = g.withCounters(rc, a)
	if v, ok := a.P["AttachedTo"]; ok {
		if rs := g.defined(rc, v); len(rs) > 0 && (rs[0].K == "p" || g.onField(rs[0])) {
			o.att = &rs[0]
		}
	}
	if rs := g.defined(rc, a.P["TokenBlocking"]); len(rs) > 0 {
		o.blocks = &rs[0]
	}
	n := g.amount(rc, a.P.or("TokenAmount", "1"))
	var made []int
	for _, r := range g.defined(rc, a.P.or("TokenOwner", "You")) {
		if r.K == "p" {
			for _, t := range names(a.P["TokenScript"]) {
				made = append(made, g.makeTokens(TokenKey(t), n, r.I, o)...)
			}
		}
	}
	g.madeTokens(rc, a, made)
}

// copyPermanent is the effect CopyPermanent.
func (g *Game) copyPermanent(rc *rctx, a *Ability) {
	var from []Ref
	choose := func(f string) {
		if ids := g.matching(rc, f, Battlefield); len(ids) > 0 {
			from = g.refs(g.chooseCards(rc.you, ids, 1, 1, "copy", g.name(rc.src.I)+": copy", false))
		}
	}
	if a.P.is("Populate") {
		choose("Creature.token+YouCtrl")
	} else if f, ok := a.P["Choices"]; ok && a.P.has("Defined") { // one of those
		var can []int
		for _, r := range g.subjects(rc, a, "Self") {
			if r.K == "c" && r == g.ref(r.I) && getFilter(f).card(g, r.I, rc) {
				can = append(can, r.I)
			}
		}
		from = g.refs(g.chooseCards(rc.you, can, min(1, len(can)), 1, "copy", g.name(rc.src.I)+": copy", false))
	} else if f, ok := a.P["Choices"]; ok && a.P.is("WithDifferentNames") { // any number of them
		ids := g.matching(rc, f, Battlefield)
		from = g.refs(g.chooseSome(rc.you, ids, len(ids), g.name(rc.src.I)+": copy", func(got []int, id int) bool {
			return !slices.ContainsFunc(got, func(x int) bool { return g.name(x) == g.name(id) })
		}))
	} else if f, ok := a.P["Choices"]; ok {
		choose(f)
	} else {
		from = g.subjects(rc, a, "Self")
	}
	if v, ok := a.P["DefinedName"]; ok { // a card that need not be in the game
		id := g.newToken(v, rc.you, NoZone)
		from = []Ref{g.ref(id)}
	}
	if v, ok := a.P["AtEOTTrig"]; ok {
		a = a.cloneWith("AtEOT", strings.Replace(v, "You_", "Your", 1))
	}
	n := g.amount(rc, a.P.or("NumCopies", "1"))
	var made []int
	for _, r := range from {
		if r.K != "c" {
			continue
		}
		def, fx := g.copiedFrom(r)
		if !g.DB.Get(def).IsPermanent() {
			continue
		}
		fights := a.P.or("TokenAttacking", "False") != "False"
		o := enterOpts{tapped: a.P.is("TokenTapped") || fights, attacked: fights, at: g.aim(rc, a.P["TokenAttacking"]), fx: fx}
		if rs := g.defined(rc, a.P["TokenBlocking"]); len(rs) > 0 {
			o.blocks = &rs[0]
		}
		o.counters = g.withCounters(rc, a)
		if v, ok := a.P["SetLoyalty"]; ok {
			n := g.amount(rc, v)
			o.loyal = &n
		}
		if rs := g.defined(rc, a.P["AttachedTo"]); a.P.has("AttachedTo") {
			if len(rs) == 0 || rs[0].K == "c" && !g.onField(rs[0]) {
				continue
			}
			o.att = &rs[0]
		}
		if e := g.copyChanges(rc, a.cloneWith("PumpKeywords", "")); e.changes() {
			o.fx = append(o.fx, e) // copies of copies would pile up empty ones
		}
		for _, p := range g.defined(rc, a.P.or("Controller", "You")) {
			if p.K == "p" {
				made = append(made, g.makeTokens(def, n, p.I, o)...)
			}
		}
	}
	g.madeTokens(rc, a, made)
}

// doClone is the effect Clone.
func (g *Game) doClone(rc *rctx, a *Ability) {
	var from Ref
	if f, ok := a.P["Choices"]; ok {
		var can []int
		for _, id := range g.matching(rc, f, zoneNames[a.P.or("ChoiceZone", "Battlefield")]) {
			if id != rc.src.I || rc.it.rep == nil {
				can = append(can, id)
			}
		}
		got := g.chooseCards(rc.you, can, ternary(a.P.is("ChoiceOptional"), 0, min(1, len(can))), 1, "copy", g.name(rc.src.I)+": copy", false)
		if len(got) == 0 {
			return
		}
		from = g.ref(got[0])
	} else {
		rs := g.subjects(rc, a, "Self")
		if d, ok := a.P["Defined"]; ok { // the targets may be what is to change
			rs = g.defined(rc, d)
		}
		if len(rs) == 0 || rs[0].K != "c" {
			return
		}
		from = rs[0]
	}
	if !g.optional(rc, a, rc.you) {
		return
	}
	if a.P.is("RememberCloneOrigin") {
		g.remember(rc, from)
	}
	for _, r := range g.defined(rc, a.P.or("CloneTarget", ternary(a.P.has("Choices") && a.P.has("ValidTgts"), "Targeted", "Self"))) {
		if r.K == "c" && r.I == rc.src.I && rc.it.rep != nil {
			r = g.ref(r.I)
		}
		if !g.onField(r) || a.P.is("ExcludeChosen") && r == from {
			continue
		}
		def, fx := g.copiedFrom(from)
		c := &g.S.Cards[r.I]
		if k, ok := strings.CutPrefix(a.P["AddKeywords"], "IfNew "); ok { // unless what it copies has it
			n, _, _ := strings.Cut(k, ":")
			a = a.cloneWith("AddKeywords", ternary(g.hasKeyword(g.Chars(from.I), n), "", k))
		}
		if a.P.is("Embalm") && !g.costless(r) { // what it would be if it had been embalmed
			a = a.cloneWith("Embalm", "False", "RemoveCost", "False", "SetColor", "", "AddTypes", "")
		}
		e := g.copyChanges(rc, a)
		e.Ref, e.Copy = r, true
		if a.P.is("GainThisAbility") && len(rc.it.Parts) > 0 {
			if rc.it.TKey != "" {
				e.Grants = append(e.Grants, Grant{K: "T", Def: rc.it.Def, Key: rc.it.TKey})
			} else {
				e.Grants = append(e.Grants, Grant{K: "A", Def: rc.it.Def, Key: rc.it.Parts[0].Key})
			}
		}
		if a.P.has("Duration") {
			e.Was = new(string)
			*e.Was = c.As
		}
		if from != r {
			if c.As, e.Over = def, g.S.Clock; rc.it.rep != nil {
				c.X = 0 // what was paid for X was not for this one
			}
		}
		dur := a.cloneWith("Duration", a.P.or("Duration", "Permanent"))
		for _, x := range fx {
			if from != r {
				x.Ref = r
				g.addEffect(x, rc, dur)
			}
		}
		g.addEffect(e, rc, dur)
		if a.P.is("IntoPlayTapped") {
			c.Tapped = true
		}
		if from != r {
			g.event(Event{Mode: "Copied", Card: &r, Target: &from, Player: rc.you})
		}
	}
}

// copyChanges is the "except it's a Zombie in addition to its other types" part of a copy.
func (g *Game) copyChanges(rc *rctx, a *Ability) (e Effect) {
	p := a.P
	kw := p["AddKeywords"]
	if k := p["PumpKeywords"]; k != "" {
		kw = strings.Trim(kw+" & "+k, " &")
	}
	k, text, extra := splitKeywords(kw)
	e = Effect{Copy: true, NoCost: p.is("RemoveCost") || p.is("Embalm") || p.is("Eternalize"), Until: "perm", By: rc.you, KW: k, Text: text, Types: names(p["AddTypes"]), NonLeg: p.is("NonLegendary")}
	e.Name = p["NewName"]
	e.Grants = append(extra, grants(a.Def, p, "AddAbilities", "AddTriggers", "AddStaticAbilities", "AddReplacementEffects")...)
	if t := p["SetCreatureTypes"]; t != "" {
		e.Drop, e.Types = true, append(e.Types, names(t)...)
	}
	if c := p["SetColor"]; c != "" {
		e.Paint, e.Color = true, parseColors(c)
	} else if c := p["AddColors"]; c != "" {
		e.Color = parseColors(c)
	}
	e.NoCard, e.Drop = p.is("RemoveCardTypes"), e.Drop || p.is("RemoveSubTypes")
	if p.is("DoesntHaveThisAbility") {
		e.NoTrig = rc.it.Def + "|" + rc.it.TKey
	}
	if p.has("SetPower") || p.has("SetToughness") {
		e.Set, e.P, e.T = true, g.amount(rc, p.or("SetPower", "0")), g.amount(rc, p.or("SetToughness", "0"))
	}
	return
}

// changes reports whether a copy effect makes the copy any different.
func (e *Effect) changes() bool {
	return e.KW != 0 || len(e.Text)+len(e.Types)+len(e.Grants) > 0 || e.NonLeg || e.NoCost || e.Name != "" || e.Drop || e.Paint || e.Color != 0 || e.Set || e.NoCard || e.NoTrig != ""
}

// costless reports whether a permanent is a copy without a mana cost, as of a card that was embalmed.
func (g *Game) costless(r Ref) bool {
	return slices.ContainsFunc(g.S.Effects, func(e Effect) bool { return e.NoCost && e.Ref == r && !g.copiedOver(&e) })
}

// copiedOver reports whether what a copy effect changed no longer counts, because
// its permanent has since become a copy of something else.
func (g *Game) copiedOver(e *Effect) bool {
	return slices.ContainsFunc(g.S.Effects, func(x Effect) bool { return x.Over >= e.TS && x.Ref == e.Ref })
}

// copiedFrom is what a copy of r is: its definition, and the changes that r's own copy effect made.
func (g *Game) copiedFrom(r Ref) (def string, fx []Effect) {
	def = g.charsLast(r).Def
	if was := g.mixed[r.I]; was != "" && g.S.Cards[r.I].Zone == Library {
		def = was // it was shuffled away by what makes the copy
	}
	for _, e := range g.S.Effects {
		if e.Copy && e.Ref == r && !g.copiedOver(&e) {
			e.Until, e.Was, e.Over = "perm", nil, 0
			fx = append(fx, e)
		}
	}
	return
}

// madeTokens does what token effects have in common once the tokens exist.
func (g *Game) madeTokens(rc *rctx, a *Ability, ids []int) {
	rs := slices.DeleteFunc(g.refs(ids), func(r Ref) bool { return !g.onField(r) })
	if a.P.is("RememberTokens") || a.P.is("RememberOriginalTokens") {
		g.remember(rc, rs...)
	}
	if a.P.is("ImprintTokens") {
		g.imprint(rc, rs...)
	}
	if v, ok := a.P["TokenRemembered"]; ok { // what their own abilities are about
		mem := slices.Clone(g.defined(rc, v))
		for _, r := range rs {
			g.note(r).Mem = mem
		}
	}
	if k := a.P["PumpKeywords"]; k != "" {
		kw, text, extra := splitKeywords(k)
		dur := a.cloneWith("Duration", a.P.or("PumpDuration", "Permanent"))
		for _, r := range rs {
			g.addEffect(Effect{Ref: r, KW: kw, Text: text, Grants: extra}, rc, dur)
		}
	}
	if a.P.has("AtEOTCondition") && len(rs) > 0 {
		g.last(Lasting{Item: Item{Kind: "trigger", Def: a.Def.Key, Src: rc.src, Ctrl: rc.you, Own: rs, Text: g.name(rc.src.I) + " trigger"},
			Trigs: []string{"V:EndIf"}, Once: true, Turn: g.S.Turn, Until: "perm"})
		return
	}
	g.atEnd(rc, a.P["AtEOT"], rs)
}

// replaceToken changes which tokens an effect is making, or how many.
func (g *Game) replaceToken(rc *rctx, a *Ability) {
	e := rc.it.rep
	if e == nil {
		return
	}
	e.upd = true
	var defs []string
	for _, t := range names(a.P["TokenScript"]) {
		if t != "Chosen" {
			defs = append(defs, TokenKey(t))
		} else if ids := g.matching(rc, a.P.or("ValidChoices", "Creature"), Battlefield); len(ids) > 0 {
			for _, id := range g.chooseCards(rc.you, ids, 1, 1, "copy", g.name(rc.src.I)+": make copies of", false) {
				def, _ := g.copiedFrom(g.ref(id))
				defs = append(defs, def)
			}
		}
	}
	all := func(f func(def string, n int) []string) { // both the tokens it began with and those added since
		out := f(e.Text, e.N)
		by := map[string]int{}
		var kinds []string
		for _, t := range e.tokens {
			if by[t]++; by[t] == 1 {
				kinds = append(kinds, t)
			}
		}
		e.tokens = nil
		for _, k := range kinds {
			out = append(out, f(k, by[k])...)
		}
		if e.N = 0; len(out) > 0 {
			e.Text = out[0]
			for _, t := range out[:min(len(out), 2*maxTokens)] {
				if t == e.Text {
					e.N++
				} else {
					e.tokens = append(e.tokens, t)
				}
			}
		}
	}
	switch a.P["Type"] {
	case "AddToken":
		n := min(e.N+len(e.tokens), maxTokens) // that many
		if v, ok := a.P["Amount"]; ok {
			n = g.amount(rc, v)
		}
		for range n {
			e.tokens = append(e.tokens, defs...)
		}
	case "ReplaceToken":
		if len(defs) == 0 {
			return
		}
		first := g.DB.Get(e.Text)
		all(func(def string, n int) (out []string) {
			if def != first.Key && !slices.Contains(defs, def) && !(first.Is("Creature") && g.DB.Get(def).Is("Creature")) {
				return slices.Repeat([]string{def}, n) // it is not about these
			}
			return slices.Repeat(defs, n)
		})
	default:
		all(func(def string, n int) []string {
			switch a.P.or("Amount", "Twice") {
			case "Twice":
				n *= 2
			case "Thrice":
				n *= 3
			case "HalfDown":
				n /= 2
			case "HalfUp":
				n = (n + 1) / 2
			}
			return slices.Repeat([]string{def}, min(n, 2*maxTokens))
		})
	}
}
