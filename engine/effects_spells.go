package engine

import (
	"slices"
	"strings"
)

// Effects about spells and abilities on the stack.

func init() {
	api("CopySpellAbility", "ChooseOnlyOne AddTypes:text SetPower,SetToughness:num CantCopy DefinedTarget:who CopyForEachCanTarget:valid RememberCopies NonLegendary SetColor:colors SetLoyalty:Casualty RememberNewCard TargetType:sa MayChooseTarget Amount:num Controller:who Optional:optional", (*Game).copySpellAbility)
	api("ControlSpell", "Mode:Gain|Exchange NewController:who Remember", func(g *Game, rc *rctx, a *Ability) {
		p := rc.you
		for _, r := range g.defined(rc, a.P["NewController"]) {
			p = r.I
		}
		for _, r := range g.subjects(rc, a, "Targeted") {
			if it := g.item(r); it != nil {
				if a.P["Mode"] == "Exchange" { // for the permanent that this is an ability of
					if !g.onField(rc.src) || g.S.Cards[rc.src.I].Ctrl != p || it.Ctrl == p {
						continue
					}
					g.addEffect(Effect{Ref: rc.src, Ctl: it.Ctrl + 1}, rc, a.cloneWith("Duration", "Permanent"))
					if a.P.is("Remember") {
						g.remember(rc, rc.src, it.Src)
					}
				}
				if it.Ctrl = p; it.Kind == "spell" {
					g.S.Cards[it.Src.I].Ctrl = p
				}
				g.touch()
			}
		}
	})
	api("ChangeTargets", "Different TargetType:sa Optional:optional DefinedMagnet,Chooser:who ChangeSingleTarget RandomTarget RandomTargetRestriction:valid", func(g *Game, rc *rctx, a *Ability) {
		if v, ok := a.P["DefinedMagnet"]; ok {
			if to := g.defined(rc, v); len(to) > 0 && (to[0].K != "c" || g.onField(to[0])) && g.optional(rc, a, rc.you) {
				for _, r := range g.subjects(rc, a, "Targeted") {
					g.redirect(rc, r, to[0], a.P.is("ChangeSingleTarget"))
				}
			}
			return
		}
		for _, r := range g.subjects(rc, a, "Targeted") {
			for i := range g.S.Stack {
				if g.S.Stack[i].ID == r.I {
					it, who := g.S.Stack[i], rc.you
					for _, c := range g.defined(rc, a.P["Chooser"]) {
						who = c.I
					}
					if a.P.is("RandomTarget") {
						g.scatter(rc, &it, a.P["RandomTargetRestriction"])
					} else {
						g.retarget(&it, who)
					}
					g.S.Stack[i] = it
				}
			}
		}
	})
	api("Counter", "TargetType:sa DestroyPermanent Destination:Graveyard|Exile|Hand|TopOfLibrary|BottomOfLibrary|Battlefield RememberCountered RememberCounteredCMC RememberForCounter RememberCounteredSA", (*Game).doCounter)
	api("ChangeX", "Value:text", func(g *Game, rc *rctx, a *Ability) { // X of a spell or ability becomes something else
		for _, r := range g.subjects(rc, a, "TriggeredSpellAbility") {
			it := g.item(r)
			if it == nil {
				continue
			}
			x := it.X * 2
			if v := a.P["Value"]; !strings.HasSuffix(v, ">Count$xPaid/Twice") {
				x = g.amount(rc, v)
			}
			if it.X = x; it.Kind == "spell" {
				g.S.Cards[it.Src.I].X = x
			}
			g.touch()
		}
	})
}

// copySpellAbility is the effect CopySpellAbility.
func (g *Game) copySpellAbility(rc *rctx, a *Ability) {
	n := g.amount(rc, a.P.or("Amount", "1"))
	for _, r := range g.subjects(rc, a, "TriggeredSpellAbility") {
		it := g.item(r)
		if it == nil { // countered by now, but what it was is known
			it = g.left(r)
		}
		if it == nil && r.K == "c" { // "the spell countered this way"
			if i := slices.IndexFunc(g.S.Gone, func(x Item) bool { return x.Src.K == "c" && x.Src.I == r.I }); i >= 0 {
				it = &g.S.Gone[i]
			}
		}
		if a.P["Defined"] == "Parent" { // the spell copies itself as it resolves
			x := *rc.it
			it = &x
		}
		if it == nil || !g.optional(rc, a, rc.you) {
			continue
		}
		for _, p := range g.defined(rc, a.P.or("Controller", "You")) {
			if f, ok := a.P["CopyForEachCanTarget"]; ok {
				if a.P.is("ChooseOnlyOne") {
					for _, id := range g.chooseCards(p.I, g.matching(rc, f, Battlefield), 1, 1, "target", g.name(rc.src.I)+": choose what the copy targets", false) {
						g.copyAt(*it, p.I, func(x Ref) bool { return x == g.ref(id) })
					}
					continue
				}
				had := len(g.S.Stack)
				g.copyAround(rc, *it, p.I, f)
				if k := len(g.S.Stack) - had; k > 0 {
					for range g.copies(it, p.I, k) - k {
						g.copyItem(*it, p.I, true)
					}
				}
				continue
			}
			if v, ok := a.P["DefinedTarget"]; ok {
				for _, r := range g.defined(rc, v) {
					for range min(g.copies(it, p.I, n), 40) {
						g.copyAt(*it, p.I, func(x Ref) bool { return x == r })
					}
				}
				continue
			}
			for i := range min(g.copies(it, p.I, n), 40) {
				had := len(g.S.Stack)
				g.copyItem(*it, p.I, a.P.is("MayChooseTarget") || i >= n)
				if a.P.has("SetLoyalty") && len(g.S.Stack) > had { // the power of what was sacrificed for it
					for _, r := range it.Paid {
						if l := g.lastOf(r); l != nil && l.Chars.Is("Creature") {
							x := *it.Cast
							x.Loyal = new(int)
							*x.Loyal = max(0, l.Chars.P)
							top := &g.S.Stack[len(g.S.Stack)-1]
							top.Cast, g.S.Cards[top.Src.I].Cast = &x, &x
						}
					}
				}
				if v, ok := a.P["SetColor"]; ok && len(g.S.Stack) > had {
					g.addEffect(Effect{Ref: g.S.Stack[len(g.S.Stack)-1].Src, Paint: true, Color: parseColors(v), Copy: true, Until: "perm"}, rc, a.cloneWith("Duration", "Permanent"))
				}
				if (a.P.has("AddTypes") || a.P.has("SetPower")) && len(g.S.Stack) > had {
					r := g.S.Stack[len(g.S.Stack)-1].Src
					for _, r := range []Ref{r, r.next()} { // the spell, and the token that it becomes
						e := Effect{Ref: r, Types: strings.Fields(a.P["AddTypes"]), Copy: true, Until: "perm"}
						if a.P.has("SetPower") {
							e.Set, e.P, e.T = true, g.amount(rc, a.P["SetPower"]), g.amount(rc, a.P["SetToughness"])
						}
						g.addEffect(e, rc, a.cloneWith("Duration", "Permanent"))
					}
				}
				if a.P.is("NonLegendary") && len(g.S.Stack) > had {
					r := g.S.Stack[len(g.S.Stack)-1].Src
					g.addEffect(Effect{Ref: r, NonLeg: true, Copy: true, Until: "perm"}, rc, a.cloneWith("Duration", "Permanent"))
					// and as the token that it becomes
					g.addEffect(Effect{Ref: r.next(), NonLeg: true, Copy: true, Until: "perm"}, rc, a.cloneWith("Duration", "Permanent"))
				}
				if a.P.is("RememberCopies") && len(g.S.Stack) > had {
					g.remember(rc, Ref{K: "s", I: g.S.Stack[len(g.S.Stack)-1].ID})
				}
				if a.P.is("RememberNewCard") && len(g.S.Stack) > 0 {
					g.remember(rc, g.S.Stack[len(g.S.Stack)-1].Src)
				}
			}
		}
	}
}

// doCounter is the effect Counter.
func (g *Game) doCounter(rc *rctx, a *Ability) {
	for _, r := range g.subjects(rc, a, "Targeted") {
		i := slices.IndexFunc(g.S.Stack, func(it Item) bool { return r.K == "s" && it.ID == r.I })
		if i < 0 {
			continue
		}
		it := g.S.Stack[i]
		if a.P.is("RememberCounteredCMC") { // whether or not it can be countered
			g.setVar(rc.src, "RememberedNumber", g.CMC(it.Src.I))
		}
		if it.Kind == "spell" && (it.Sure || g.DB.Get(it.Def).base.Has(Uncounterable)) || !g.replace(&Event{Mode: "Counter", Card: &it.Src, Player: it.Ctrl, Item: it.ID}) {
			if a.P.is("RememberForCounter") {
				g.remember(rc, it.Src)
			}
			continue
		}
		g.gone(it)
		g.S.Stack = slices.Delete(slices.Clone(g.S.Stack), i, i+1)
		if a.P.is("RememberCounteredSA") {
			g.remember(rc, r)
		}
		g.fire(Event{Mode: "Countered", Card: &it.Src, Player: it.Ctrl, Item: it.ID, Text: it.Text, Combat: it.Kind == "spell"})
		if a.P.is("DestroyPermanent") && it.Kind != "spell" && g.onField(it.Src) {
			g.destroy([]int{it.Src.I}, false)
		}
		if it.Kind == "spell" {
			to, d := Graveyard, a.P["Destination"]
			switch {
			case it.Exile || d == "Exile":
				to = Exile
			case d == "Hand":
				to = Hand
			case strings.HasSuffix(d, "Library"):
				to = Library
			}
			if d == "Battlefield" {
				g.enter(it.Src.I, rc.you, enterOpts{})
			} else {
				g.put(it.Src.I, to, d == "BottomOfLibrary")
			}
			if a.P.is("RememberCountered") || a.P.is("RememberForCounter") {
				g.remember(rc, g.ref(it.Src.I))
			}
		} else if a.P.is("RememberCountered") { // what the ability is of
			g.remember(rc, it.Src)
		}
	}
}

// item finds something on the stack. The pointer is good until the stack changes.
func (g *Game) item(r Ref) *Item {
	for i := range g.S.Stack {
		if r.K == "s" && g.S.Stack[i].ID == r.I || r.K == "c" && g.S.Stack[i].Kind == "spell" && g.S.Stack[i].Src.I == r.I {
			return &g.S.Stack[i]
		}
	}
	return nil
}

// left is a spell or ability that has been countered, if it is still known.
func (g *Game) left(r Ref) *Item {
	if i := slices.IndexFunc(g.S.Gone, func(x Item) bool { return r.K == "s" && x.ID == r.I }); i >= 0 {
		return &g.S.Gone[i]
	}
	return nil
}

// gone keeps what leaves the stack without resolving, for whatever it set off
// and is still to come, such as an ability that copies it, or for what does
// more than countering it.
func (g *Game) gone(it Item) {
	s := g.S
	about := func(x Item) bool { return x.Trig != nil && x.Trig.Item == it.ID }
	aimed := func(x Item) bool { // what countered it has more to say about it
		return slices.ContainsFunc(x.Parts, func(p Part) bool { return slices.Contains(p.Targets, Ref{K: "s", I: it.ID}) })
	}
	if slices.ContainsFunc(s.Stack, about) || slices.ContainsFunc(s.Waiting, about) || g.now != nil && (about(*g.now) || aimed(*g.now)) {
		if it.Kind == "spell" {
			it.MV = g.CMC(it.Src.I)
			c := &s.Cards[it.Src.I]
			it.X, it.Cast = c.X, c.Cast
		}
		s.Gone = append(s.Gone, it)
	}
}

// copies is how many copies somebody makes who is told to make n: "instead copy
// it that many times plus an additional time".
func (g *Game) copies(it *Item, p, n int) int {
	if len(it.Parts) > 0 && g.DB.Get(it.Def).Ability(it.Parts[0].Key).P.is("CantCopy") { // it says so itself
		return 0
	}
	if n < 1 || it.Kind != "spell" {
		return n
	}
	e := Event{Mode: "CopySpell", Card: &it.Src, Player: p, N: n, Item: it.ID}
	if !g.replace(&e) {
		return 0
	}
	return e.N
}

// copyItem puts a copy of a spell or ability on the stack.
func (g *Game) copyItem(it Item, ctrl int, retarget bool) {
	if g.restricted("CantBeCopied", it.Src.I) {
		return
	}
	it.Ctrl = ctrl
	if it.Kind == "spell" {
		old := g.S.Cards[it.Src.I]
		id := g.newToken(it.Def, ctrl, StackZone)
		c := &g.S.Cards[id]
		if c.X, c.Cast = old.X, nil; old.Zone != StackZone && it.Cast != nil {
			c.X, old.Cast = it.X, it.Cast
		}
		if old.Cast != nil {
			n := *old.Cast
			n.By, n.From = ctrl, NoZone // a copy was not cast
			c.Cast = &n
		}
		it.Src, it.Exile, it.Sure, it.Cast = g.ref(id), false, false, c.Cast
	}
	if retarget {
		g.retarget(&it, ctrl)
	}
	g.push(it)
	g.event(Event{Mode: "CopySpell", Card: &it.Src, Player: ctrl, Item: g.S.Stack[len(g.S.Stack)-1].ID, Text: it.Text})
	if it.Kind == "spell" {
		g.trigger(Event{Mode: "SpellCopy", Card: &it.Src, Player: ctrl, Item: g.S.Stack[len(g.S.Stack)-1].ID})
	}
	g.trigger(Event{Mode: "SpellCastOrCopy", Card: &it.Src, Player: ctrl, Item: g.S.Stack[len(g.S.Stack)-1].ID})
}

// retarget lets a player choose new targets for something on the stack.
// copyAround copies a spell or ability with one target for everything else of a
// kind that it could have targeted.
func (g *Game) copyAround(rc *rctx, it Item, p int, f string) {
	fl := getFilter(f)
	g.copyAt(it, p, func(r Ref) bool {
		return !slices.ContainsFunc(it.Parts, func(x Part) bool { return slices.Contains(x.Targets, r) }) &&
			(r.K == "p" && fl.player(g, r.I, rc) || r.K == "c" && fl.card(g, r.I, rc))
	})
}

// scatter gives a spell or ability new targets of a kind at random.
func (g *Game) scatter(rc *rctx, it *Item, f string) {
	it.Parts = slices.Clone(it.Parts)
	for i, x := range it.Parts {
		n := len(x.Targets)
		rs := slices.DeleteFunc(g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: it, part: i}, g.DB.Get(it.Def).Ability(x.Key)), func(r Ref) bool { return f != "" && !g.refFits(f, &r, rc) })
		if n == 0 || len(rs) < n {
			continue
		}
		var to []Ref
		for range n {
			k := g.S.rand(len(rs))
			to, rs = append(to, rs[k]), slices.Delete(rs, k, k+1)
		}
		it.Parts[i].Targets = to
		for _, r := range to {
			g.event(Event{Mode: "Retargeted", Card: &it.Src, Target: &r, Player: rc.you, Item: it.ID, Text: it.Text})
			g.trigger(Event{Mode: "BecomesTarget", Target: &r, Source: &it.Src, Player: it.Ctrl, Item: it.ID, Seq: g.S.Seq})
		}
	}
}

// copyAt copies a spell or ability with one target for each legal target that is wanted.
func (g *Game) copyAt(it Item, p int, want func(r Ref) bool) {
	at := slices.IndexFunc(it.Parts, func(x Part) bool { return len(x.Targets) > 0 })
	if at < 0 {
		return
	}
	x := it
	x.Ctrl = p
	for _, r := range g.legalTargets(&rctx{src: it.Src, you: p, it: &x, part: at}, g.DB.Get(it.Def).Ability(it.Parts[at].Key)) {
		if !want(r) {
			continue
		}
		c := it
		c.Parts = slices.Clone(it.Parts)
		for i := range c.Parts { // later parts may be about the same target
			if len(c.Parts[i].Targets) > 0 {
				c.Parts[i].Targets = []Ref{r}
			}
		}
		g.copyItem(c, p, false)
	}
}

// radiant adds every other creature that shares a color with the target.
func (g *Game) radiant(rc *rctx, a *Ability, rs []Ref) []Ref {
	if !a.P.is("Radiance") || len(rs) == 0 || rs[0].K != "c" {
		return rs
	}
	out := slices.Clone(rs)
	for _, id := range g.matching(rc, "Creature", Battlefield) {
		if g.Chars(id).Colors&g.charsLast(rs[0]).Colors != 0 && !slices.Contains(out, g.ref(id)) {
			out = append(out, g.ref(id))
		}
	}
	return out
}

func (g *Game) retarget(it *Item, p int) {
	if !slices.ContainsFunc(it.Parts, func(x Part) bool { return len(x.Targets) > 0 }) || !g.yes(p, "retarget", "Choose new targets for "+it.Text+"?", it.Src, false) {
		return
	}
	it.Parts = slices.Clone(it.Parts)
	for i := range it.Parts {
		n := len(it.Parts[i].Targets)
		if n == 0 {
			continue
		}
		a := g.DB.Get(it.Def).Ability(it.Parts[i].Key)
		rs := g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: it, part: i}, a)
		if len(rs) >= n {
			it.Parts[i].Targets = g.chooseRef(Decision{Player: p, Why: "target", Prompt: it.Text + ": choose a new target", Min: n, Max: n, Harm: harmful(a), Source: &it.Src}, rs)
		}
	}
}

// redirect makes something a target of a spell or ability in place of one of its
// targets, or of all that one instruction has, as far as it could be chosen for that.
func (g *Game) redirect(rc *rctx, item, to Ref, one bool) {
	i := slices.IndexFunc(g.S.Stack, func(it Item) bool { return item.K == "s" && it.ID == item.I })
	if i < 0 {
		return
	}
	it := g.S.Stack[i]
	it.Parts = slices.Clone(it.Parts)
	var at [][2]int
	var was []string
	for k, x := range it.Parts {
		if len(x.Targets) == 0 || slices.Contains(x.Targets, to) ||
			!slices.Contains(g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: &it, part: k}, g.DB.Get(it.Def).Ability(x.Key)), to) {
			continue
		}
		if !one {
			sum := 0
			for _, n := range x.Div {
				sum += n
			}
			it.Parts[k].Targets = []Ref{to}
			if x.Div != nil {
				it.Parts[k].Div = []int{sum}
			}
		}
		for n, r := range x.Targets {
			at, was = append(at, [2]int{k, n}), append(was, g.refName(r))
		}
	}
	if len(at) == 0 {
		return
	}
	if one {
		c := at[0]
		if len(at) > 1 {
			c = at[g.chooseN(rc.you, "retarget", g.name(rc.src.I)+": change which target of "+it.Text+"?", rc.src, was)]
		}
		ts := slices.Clone(it.Parts[c[0]].Targets)
		ts[c[1]] = to
		it.Parts[c[0]].Targets = ts
	}
	g.S.Stack[i] = it
	g.event(Event{Mode: "Retargeted", Card: &it.Src, Target: &to, Player: rc.you, Item: it.ID, Text: it.Text})
	g.trigger(Event{Mode: "BecomesTarget", Target: &to, Source: &it.Src, Player: it.Ctrl, Item: it.ID, Seq: g.S.Seq})
}

// attempt does something that may turn out to be impossible half way, such as
// casting a spell whose chosen target makes it cost more. Then nothing happens.
func (g *Game) attempt(f func()) (ok bool) {
	was := g.S.Clone()
	defer func() {
		if r := recover(); r != nil {
			if _, isUndo := r.(undo); !isUndo {
				panic(r)
			}
			g.S = was
			g.touch()
			ok = false
		}
	}()
	f()
	return true
}
