package engine

import (
	"fmt"
	"slices"
)

func (g *Game) attackIndex(id int) int {
	return slices.IndexFunc(g.S.Attacks, func(a Attack) bool { return a.Card.I == id })
}

// blocking returns which attack a creature is blocking, or -1.
func (g *Game) blocking(id int) int {
	return slices.IndexFunc(g.S.Attacks, func(a Attack) bool {
		return slices.ContainsFunc(a.Blockers, func(r Ref) bool { return r.I == id })
	})
}

// CanAttack reports whether a creature may attack at all.
func (g *Game) CanAttack(id int) bool {
	c, ch := &g.S.Cards[id], g.Chars(id)
	if !ch.Is("Creature") || c.Tapped || c.Sick && !ch.Has(Haste) || ch.Has(CantAttack) || ch.Has(Defender) && !g.restricted("CanAttackDefender", id) || g.restricted("CantAttack", id) {
		return false
	}
	return len(g.attackTargets(id)) > 0
}

// attackTargets lists the player and planeswalkers a creature may attack.
func (g *Game) attackTargets(id int) (out []Ref) {
	p := 1 - g.S.Cards[id].Ctrl
	all := []Ref{PlayerRef(p)}
	for _, x := range g.S.Field {
		if g.S.Cards[x].Ctrl == p && g.Chars(x).Is("Planeswalker") {
			all = append(all, g.ref(x))
		}
	}
	for _, r := range all {
		if !g.anyStatic("CantAttack", func(l *live) bool {
			return l.P.has("Target") && g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Target", r)
		}) {
			out = append(out, r)
		}
	}
	return
}

// CanBlock tests one blocker against one attacker, leaving out menace.
func (g *Game) CanBlock(blk, atk int) bool {
	b, a := g.Chars(blk), g.Chars(atk)
	if !b.Is("Creature") || g.S.Cards[blk].Tapped || b.Has(CantBlock) || a.Has(Unblockable) || g.restricted("CantBlock", blk) {
		return false
	}
	if a.Has(Flying) && !b.Has(Flying|Reach) || a.Has(Shadow) != b.Has(Shadow) || a.Has(Horsemanship) && !b.Has(Horsemanship) ||
		a.Has(Skulk) && b.P > a.P || g.protected(atk, g.ref(blk), false) {
		return false
	}
	if a.Has(Fear) && !b.Is("Artifact") && b.Colors&Black == 0 || a.Has(Intimidate) && !b.Is("Artifact") && b.Colors&a.Colors == 0 {
		return false
	}
	def := g.S.Cards[blk].Ctrl
	for _, t := range a.Text {
		if land, ok := landwalk(t); ok {
			for _, id := range g.S.Field {
				if g.S.Cards[id].Ctrl == def && getFilter(land).card(g, id, &rctx{src: g.ref(atk), you: g.S.Cards[atk].Ctrl}) {
					return false
				}
			}
		}
	}
	return !g.anyStatic("CantBlockBy", func(l *live) bool {
		if !l.P.has("ValidAttacker") && l.src != atk {
			return false
		}
		return g.about(l, "ValidAttacker", g.ref(atk)) && g.about(l, "ValidBlocker", g.ref(blk))
	})
}

// blockLimits is how few and how many creatures may block an attacker together.
func (g *Game) blockLimits(atk int) (lo, hi int) {
	lo, hi = 1, 1000
	if g.Chars(atk).Has(Menace) {
		lo = 2
	}
	g.anyStatic("MinMaxBlocker", func(l *live) bool {
		if g.about(l, "ValidCard", g.ref(atk)) && g.staticOn(&l.rc, l.P) {
			if v, ok := l.P["Min"]; ok {
				lo = max(lo, g.amount(&l.rc, v))
			}
			if v, ok := l.P["Max"]; ok {
				hi = min(hi, g.amount(&l.rc, v))
			}
		}
		return false
	})
	return
}

func (g *Game) declareAttackers() {
	s := g.S
	p := s.Active
	var ids []int
	forced := map[int]bool{}
	for _, id := range s.Field {
		if s.Cards[id].Ctrl == p && g.CanAttack(id) {
			ids = append(ids, id)
			forced[id] = g.Chars(id).Has(MustAttack) || g.restricted("MustAttack", id)
		}
	}
	if len(ids) == 0 {
		return
	}
	d := Decision{Player: p, Kind: "attack", Prompt: "Choose attackers", Max: len(ids)}
	for _, id := range ids {
		d.Options = append(d.Options, Option{Label: g.name(id), Ref: refp(g.ref(id)), N: ternary(forced[id], 1, 0)})
	}
	picked := map[int]bool{}
	for _, i := range g.ask(d).Picks {
		picked[ids[i]] = true
	}
	var going []int
	for _, id := range ids {
		if picked[id] || forced[id] {
			going = append(going, id)
		}
	}
	if len(going) == 1 && g.Chars(going[0]).Has(NotAlone) {
		going = nil
	}
	for _, id := range going {
		at := g.attackTargets(id)
		to := at[0]
		if len(at) > 1 {
			to = g.chooseRef(Decision{Player: p, Why: "defender", Prompt: g.name(id) + " attacks", Min: 1, Max: 1, Harm: true, Source: refp(g.ref(id))}, at)[0]
		}
		s.Attacks = append(s.Attacks, Attack{Card: g.ref(id), Target: to})
		s.Cards[id].Did |= DidAttack
	}
	g.touch()
	for _, a := range slices.Clone(s.Attacks) {
		if !g.Chars(a.Card.I).Has(Vigilance) {
			g.tap(a.Card.I)
		}
	}
	all := Event{Mode: "AttackersDeclared", Player: p, N: len(s.Attacks)}
	for _, a := range slices.Clone(s.Attacks) {
		all.Cards = append(all.Cards, a.Card)
		g.fire(Event{Mode: "Attacks", Card: refp(a.Card), Target: refp(a.Target), Player: p, Alone: len(s.Attacks) == 1})
	}
	if len(all.Cards) > 0 {
		g.fire(all)
	}
}

func (g *Game) declareBlockers() {
	s := g.S
	p := 1 - s.Active
	who := p
	g.anyStatic("Continuous", func(l *live) bool {
		if l.P["DeclaresBlockers"] == "You" && g.staticOn(&l.rc, l.P) {
			who = l.rc.you
		}
		return false
	})
	d := Decision{Player: who, Kind: "block", Prompt: "Choose blockers"}
	for _, id := range s.Field {
		if s.Cards[id].Ctrl != p {
			continue
		}
		var can []int
		for _, a := range s.Attacks {
			if g.CanBlock(id, a.Card.I) {
				can = append(can, a.Card.I)
			}
		}
		if len(can) > 0 {
			d.Options = append(d.Options, Option{Label: g.name(id), Ref: refp(g.ref(id)), Can: can})
		}
	}
	if len(d.Options) > 0 {
		d.Max = len(d.Options)
		busy := map[int]bool{}
		for _, pr := range g.ask(d).Pairs {
			i := g.attackIndex(pr[1])
			s.Attacks[i].Blockers = append(s.Attacks[i].Blockers, g.ref(pr[0]))
			busy[pr[0]] = true
		}
		for _, o := range d.Options { // creatures that must block, and were not told what
			if busy[o.Ref.I] || !g.restricted("MustBlock", o.Ref.I) {
				continue
			}
			for _, atk := range o.Can {
				i := g.attackIndex(atk)
				if lo, hi := g.blockLimits(atk); len(s.Attacks[i].Blockers)+1 >= lo && len(s.Attacks[i].Blockers) < hi {
					s.Attacks[i].Blockers = append(s.Attacks[i].Blockers, *o.Ref)
					busy[o.Ref.I] = true
					break
				}
			}
		}
		if len(busy) == 1 {
			for i := range s.Attacks {
				s.Attacks[i].Blockers = slices.DeleteFunc(s.Attacks[i].Blockers, func(r Ref) bool { return g.Chars(r.I).Has(NotAlone) })
			}
		}
	}
	for i := range s.Attacks {
		a := &s.Attacks[i]
		lo, hi := g.blockLimits(a.Card.I)
		if n := len(a.Blockers); n > 0 && n < lo {
			panic(undo{fmt.Errorf("%s has to be blocked by %d or more creatures, or none", g.name(a.Card.I), lo)})
		} else if n > hi {
			a.Blockers = a.Blockers[:hi]
		}
		a.Blocked = len(a.Blockers) > 0
		for _, b := range a.Blockers {
			s.Cards[b.I].Did |= DidBlock
		}
	}
	g.touch()
	for _, a := range slices.Clone(s.Attacks) {
		for _, b := range a.Blockers {
			g.fire(Event{Mode: "Blocks", Card: refp(b), Target: refp(a.Card), Player: p})
			g.trigger(Event{Mode: "AttackerBlockedByCreature", Card: refp(a.Card), Target: refp(b), Player: s.Active})
		}
		g.fire(Event{Mode: ternary(a.Blocked, "AttackerBlocked", "AttackerUnblocked"), Card: refp(a.Card), Player: s.Active, N: len(a.Blockers), Cards: a.Blockers})
	}
}

type hit struct {
	src, to Ref
	n       int
}

// combatDamage deals one of the two combat damage steps. An attacker's damage is
// divided automatically: enough to kill each blocker in turn, starting with the
// ones it can kill, and the rest to the last one or, with trample, the player.
func (g *Game) combatDamage(first bool) {
	s := g.S
	var hits []hit
	deals := func(r Ref) bool {
		c := g.Chars(r.I)
		if first {
			return c.Has(FirstStrike | DoubleStrike)
		}
		return c.Has(DoubleStrike) || !slices.Contains(s.FirstHit, r.I)
	}
	for _, a := range s.Attacks {
		if !g.onField(a.Card) {
			continue
		}
		if deals(a.Card) && g.hits(a.Card.I) > 0 {
			hits = append(hits, g.assign(a)...)
			if first {
				s.FirstHit = append(s.FirstHit, a.Card.I)
			}
		}
		for _, b := range a.Blockers {
			if g.onField(b) && deals(b) {
				hits = append(hits, hit{b, a.Card, g.hits(b.I)})
				if first {
					s.FirstHit = append(s.FirstHit, b.I)
				}
			}
		}
	}
	for _, h := range hits {
		g.damage(h.src, h.to, h.n, true)
	}
}

// hits is how much combat damage a creature deals.
func (g *Game) hits(id int) int {
	if g.restricted("CombatDamageToughness", id) {
		return g.Chars(id).T
	}
	return g.Chars(id).P
}

func (g *Game) assign(a Attack) (hits []hit) {
	ac := g.Chars(a.Card.I)
	left := g.hits(a.Card.I)
	player := a.Target
	if !a.Blocked {
		return []hit{{a.Card, player, left}}
	}
	type tgt struct {
		r    Ref
		need int
	}
	var ts []tgt
	for _, b := range a.Blockers {
		if g.onField(b) {
			need := max(0, g.Chars(b.I).T-g.S.Cards[b.I].Dmg)
			if ac.Has(Deathtouch) {
				need = min(need, 1)
			}
			ts = append(ts, tgt{b, need})
		}
	}
	slices.SortStableFunc(ts, func(x, y tgt) int { return x.need - y.need })
	for i, t := range ts {
		n := min(left, t.need)
		if i == len(ts)-1 && !ac.Has(Trample) {
			n = left
		}
		if n > 0 {
			hits = append(hits, hit{a.Card, t.r, n})
		}
		left -= n
	}
	if left > 0 && ac.Has(Trample) {
		hits = append(hits, hit{a.Card, player, left})
	}
	return
}
