package engine

import (
	"slices"
	"strings"
)

// Effects about dealing and preventing damage.

func init() {
	api("DealDamage", "Radiance NumDmg:num DamageSource:who DividedAsYouChoose:num DamageMap RememberDamaged,RememberAmount ReplaceDyingDefined:who NoPrevention:text ExcessDamage:who ExcessDamageCondition:valid ExcessSVar:text ExcessSVarCondition:valid DivideEvenly:RoundedDown DividerOnResolution:who", (*Game).dealDamage)
	api("DamageAll", "ReplaceDyingDefined:who NumDmg:num ValidCards,ValidPlayers:valid DamageSource:who DamageMap RememberDamaged", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["NumDmg"])
		src := rc.src
		if rs := g.defined(rc, a.P["DamageSource"]); len(rs) > 0 {
			src = rs[0]
		}
		if f, ok := a.P["ValidCards"]; ok {
			for _, r := range g.refs(g.among(rc, a, f, Battlefield)) {
				g.damage(src, r, n, false)
				if g.dealt > 0 && a.P.is("RememberDamaged") {
					g.remember(rc, r)
				}
			}
		}
		if f, ok := a.P["ValidPlayers"]; ok {
			for p := range g.S.Players {
				if getFilter(f).player(g, p, rc) {
					g.damage(src, PlayerRef(p), n, false)
				}
			}
		}
		g.exileDying(rc, a) // those that it remembers, perhaps
	})
	api("EachDamage", "EachToItself NumDmg:num DefinedDamagers:who ValidCards:valid DamageMap DamageDesc:text", (*Game).eachDamage)
	api("DamageResolve", "", func(*Game, *rctx, *Ability) {}) // damage is dealt as each effect says so
	api("PreventDamage", "Amount:num DividedAsYouChoose:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["Amount"])
		for i, r := range g.subjects(rc, a, "Self") {
			g.addEffect(Effect{Ref: r, Shield: share(rc, a, i, n)}, rc, a)
		}
	})
	api("Fog", "", func(g *Game, rc *rctx, a *Ability) {
		g.last(Lasting{Item: Item{Def: "rules", Src: rc.src, Ctrl: rc.you, Eff: 1}, Repls: []string{"V:Fog"}, Until: "eot"})
	})
	api("HealDamage", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			g.S.Cards[id].Dmg, g.S.Cards[id].DT = 0, false
		}
	})
	api("Fight", "ReplaceDyingDefined:who ExcessSVar:text ExcessSVarCondition:valid", (*Game).fight)
	api("ReplaceDamage", "Amount:num", func(g *Game, rc *rctx, a *Ability) {
		if e := rc.it.rep; e != nil {
			n := g.amount(rc, a.P["Amount"])
			// A plain number that has a name is how much there is in all, as in "the next 3 damage".
			if v := g.rcDef(rc).SVars[a.P["Amount"]]; strings.HasPrefix(v, "Number$") {
				k := min(e.N, g.nextDamage(rc, n))
				g.useUp(rc, n, k)
				n = k
			}
			e.N, e.upd = max(0, e.N-n), true
		}
	})
	api("ChooseSource", "Choices:valid RememberChosen", func(g *Game, rc *rctx, a *Ability) {
		f := strings.TrimSuffix(a.P.or("Choices", "Card"), ",Emblem")
		rs := g.refs(slices.Concat(g.matching(rc, f, Battlefield), g.matching(rc, f, StackZone)))
		for i := range g.S.Stack { // and what an ability came from, wherever that is now
			r := g.S.Stack[i].Src
			if r.K != "c" || slices.Contains(rs, r) {
				continue
			}
			as := *rc
			if as.last = g.lastOf(r) != nil; (as.last || g.same(r)) && getFilter(f).card(g, r.I, &as) {
				rs = append(rs, r)
			}
		}
		if len(rs) > 0 {
			got := g.chooseRef(Decision{Player: rc.you, Why: "card", Prompt: g.name(rc.src.I) + ": choose a source of damage", Min: 1, Max: 1, Harm: true}, rs)
			g.note(rc.src).Cards = got
			if a.P.is("RememberChosen") {
				g.remember(rc, got...)
			}
		}
	})
	api("ReplaceSplitDamage", "DamageTarget:who VarName:num", func(g *Game, rc *rctx, a *Ability) {
		e := rc.it.rep
		if e == nil {
			return
		}
		for _, r := range g.defined(rc, a.P["DamageTarget"]) {
			n := g.nextDamage(rc, g.amount(rc, a.P.or("VarName", "1")))
			n = min(e.N, n)
			if n <= 0 || r.K == "c" && !g.onField(r) || r == *e.Target {
				continue
			}
			g.useUp(rc, g.amount(rc, a.P.or("VarName", "1")), n)
			e.N -= n
			e.upd = e.N > 0
			g.damage(*e.Source, r, n, e.Combat)
			return
		}
		e.upd = true
	})
}

// dealDamage is the effect DealDamage.
func (g *Game) dealDamage(rc *rctx, a *Ability) {
	over := 0
	if v, ok := a.P["ExcessSVar"]; ok {
		defer func() { g.setVar(rc.src, v, over) }()
	}
	if a.P.is("NoPrevention") {
		g.sure = true
		defer func() { g.sure = false }()
	}
	n := g.amount(rc, a.P["NumDmg"])
	src := rc.src
	if d, ok := a.P["DamageSource"]; ok {
		if rs := g.defined(rc, d); len(rs) > 0 {
			src = rs[0]
		}
	}
	total := 0
	if a.P.is("RememberAmount") {
		defer func() { g.setVar(rc.src, "RememberedNumber", total) }()
	}
	to := g.radiant(rc, a, g.subjects(rc, a, "Self"))
	if a.P.has("DivideEvenly") && len(to) > 0 { // among the targets that are still legal
		n /= len(to)
	}
	var parts []int
	if v, ok := a.P["DividerOnResolution"]; ok { // among any number of them
		by := rc.you
		for _, r := range g.defined(rc, v) {
			by = r.I
		}
		var can []int
		for _, r := range to {
			if g.onField(r) {
				can = append(can, r.I)
			}
		}
		most := max(0, min(n, len(can)))
		to = g.refs(g.chooseCards(by, can, min(1, most), most, "divide", g.name(rc.src.I)+": what is dealt the damage?", true))
		x := *rc.it
		x.Ctrl = by
		parts = g.divide(&x, to, n, false)
	}
	for i, r := range to {
		k, rest := share(rc, a, i, n), 0
		if parts != nil {
			k = parts[i]
		}
		if a.P.has("ExcessDamage") && r.K == "c" && g.onField(r) && (!a.P.has("ExcessDamageCondition") || g.refMatches(getFilter(a.P["ExcessDamageCondition"]), src, rc)) {
			if room := g.room(src, r.I); k > room { // the rest goes to somebody else
				k, rest = room, k-room
			}
		}
		extra := g.damage(src, r, k, false)
		dealt := g.dealt > 0
		total += g.dealt
		if rest > 0 {
			for _, x := range g.defined(rc, a.P["ExcessDamage"]) {
				g.damage(src, x, rest, false)
				total += g.dealt
			}
		}
		if f, ok := a.P["ExcessSVarCondition"]; !ok || r.K == "c" && getFilter(f).card(g, r.I, rc) {
			over += extra
		}
		if dealt && a.P.is("RememberDamaged") {
			g.remember(rc, r)
		}
	}
	g.exileDying(rc, a) // those that it remembers, perhaps
}

// eachDamage is the effect EachDamage.
func (g *Game) eachDamage(rc *rctx, a *Ability) {
	from := g.defined(rc, a.P["DefinedDamagers"])
	if strings.HasPrefix(a.P["DefinedDamagers"], "Targeted.") { // chosen for the parts before this one
		for i := range rc.part {
			x := *rc
			x.part = i
			for _, r := range g.defined(&x, a.P["DefinedDamagers"]) {
				if len(rc.it.Parts[i].Targets) > 0 && !slices.Contains(from, r) {
					from = append(from, r)
				}
			}
		}
	}
	if f, ok := a.P["ValidCards"]; ok {
		from = g.refs(g.matching(rc, f, Battlefield))
	}
	for _, s := range from {
		x := *rc
		x.src = s
		n := g.amount(&x, a.P["NumDmg"])
		if s.K == "c" {
			if a.P.is("EachToItself") {
				g.damage(s, s, n, false)
				continue
			}
			for _, r := range g.subjects(rc, a, "Targeted") {
				g.damage(s, r, n, false)
			}
		}
	}
}

// fight is the effect Fight.
func (g *Game) fight(rc *rctx, a *Ability) {
	g.exileDying(rc, a)
	// The fighters are Defined$ and the target, or two targets, or the
	// previous effect's target and this one's.
	var in []Ref
	if d, ok := a.P["Defined"]; ok {
		in = append(in, g.defined(rc, d)...)
	}
	if a.P.has("ValidTgts") {
		in = append(in, rc.it.Parts[rc.part].Targets...)
	}
	if len(in) == 1 {
		in = append(slices.Clone(targets(rc, rc.part-1, "c")), in...)
	}
	if len(in) < 2 || !g.onField(in[0]) || !g.onField(in[1]) || !g.Chars(in[0].I).Is("Creature") || !g.Chars(in[1].I).Is("Creature") {
		return
	}
	p, q := g.Chars(in[0].I).P, g.Chars(in[1].I).P
	over := g.damage(in[0], in[1], p, false)
	if v, ok := a.P["ExcessSVar"]; ok {
		g.setVar(rc.src, v, over)
	}
	g.damage(in[1], in[0], q, false)
	for i := range 2 {
		g.S.Cards[in[i].I].Did |= Fought
		g.trigger(Event{Mode: "Fight", Card: &in[i], Target: &in[1-i], Player: g.ctrlLast(in[i])})
	}
	g.trigger(Event{Mode: "FightOnce", Cards: slices.Clone(in[:2]), Player: rc.you})
}

// share is how much of a divided amount the i-th target gets.
func share(rc *rctx, a *Ability, i, n int) int {
	if d := rc.it.Parts[rc.part].Div; a.P.has("DividedAsYouChoose") && i < len(d) {
		return d[i]
	}
	return n
}

// nextDamage is what is left of a lasting effect about the next n damage.
func (g *Game) nextDamage(rc *rctx, n int) int {
	for _, l := range g.S.Lasting {
		if rc.it.Eff != 0 && l.ID == rc.it.Eff {
			return max(0, n-l.Used)
		}
	}
	return n
}

// useUp takes k away from it. When nothing is left, the effect is over.
func (g *Game) useUp(rc *rctx, n, k int) {
	for i := range g.S.Lasting {
		if l := &g.S.Lasting[i]; rc.it.Eff != 0 && l.ID == rc.it.Eff {
			if l.Used += k; l.Used >= n {
				g.S.Lasting = slices.Delete(slices.Clone(g.S.Lasting), i, i+1)
			}
			return
		}
	}
}
