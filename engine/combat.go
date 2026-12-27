package engine

import (
	"errors"
	"slices"
	"strings"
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

// restricted reports whether a static ability on the battlefield with the given
// mode applies to a creature. Modes can be joined, as in "CantAttack,CantBlock".
func (g *Game) restricted(mode string, id int) bool {
	for _, src := range g.S.Field {
		for _, x := range g.DB.Get(g.S.Cards[src].Def).Statics {
			if !strings.Contains(x.P["Mode"], mode) || x.P["Mode"] == "CantBlockBy" || x.P["Mode"] == "Continuous" {
				continue
			}
			rc := &rctx{src: g.ref(src), you: g.S.Cards[src].Ctrl}
			f := x.P.or("ValidCard", x.P.or("ValidCreature", "Card.Self"))
			if getFilter(f).card(g, id, rc) && g.staticOn(rc, x.P) {
				return true
			}
		}
	}
	return false
}

func (g *Game) CanAttack(id int) bool {
	c, ch := &g.S.Cards[id], g.Chars(id)
	return ch.Is("Creature") && !c.Tapped && (!c.Sick || ch.Has(Haste)) && !ch.Has(Defender|CantAttack) && !g.restricted("CantAttack", id)
}

// CanBlock tests one blocker against one attacker, leaving out menace.
func (g *Game) CanBlock(blk, atk int) bool {
	b, a := g.Chars(blk), g.Chars(atk)
	if !b.Is("Creature") || g.S.Cards[blk].Tapped || b.Has(CantBlock) || a.Has(Unblockable) || g.restricted("CantBlock", blk) {
		return false
	}
	if a.Has(Flying) && !b.Has(Flying|Reach) || a.Has(Shadow) != b.Has(Shadow) || a.Has(Horsemanship) && !b.Has(Horsemanship) ||
		a.Has(Skulk) && b.P > a.P || protected(a, b.Colors) {
		return false
	}
	if a.Has(Fear) && !b.Is("Artifact") && b.Colors&Black == 0 || a.Has(Intimidate) && !b.Is("Artifact") && b.Colors&a.Colors == 0 {
		return false
	}
	def := g.S.Cards[blk].Ctrl
	for _, t := range a.Text {
		if land, ok := landwalk(t); ok {
			for _, id := range g.S.Field {
				if g.S.Cards[id].Ctrl == def && g.Chars(id).Is(land) {
					return false
				}
			}
		}
	}
	for _, src := range g.S.Field {
		for _, x := range g.DB.Get(g.S.Cards[src].Def).Statics {
			if x.P["Mode"] != "CantBlockBy" {
				continue
			}
			rc := &rctx{src: g.ref(src), you: g.S.Cards[src].Ctrl}
			if getFilter(x.P.or("ValidAttacker", "Card.Self")).card(g, atk, rc) && getFilter(x.P.or("ValidBlocker", "Creature")).card(g, blk, rc) && g.staticOn(rc, x.P) {
				return false
			}
		}
	}
	return true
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
	for _, id := range ids {
		if picked[id] || forced[id] {
			s.Attacks = append(s.Attacks, Attack{Card: g.ref(id)})
		}
	}
	g.touch()
	for _, a := range slices.Clone(s.Attacks) {
		if !g.Chars(a.Card.I).Has(Vigilance) {
			g.tap(a.Card.I)
		}
	}
	for _, a := range slices.Clone(s.Attacks) {
		g.fire(Event{Mode: "Attacks", Card: refp(a.Card), Player: p, Alone: len(s.Attacks) == 1})
	}
	if len(s.Attacks) > 0 {
		g.fire(Event{Mode: "AttackersDeclared", Player: p, N: len(s.Attacks)})
	}
}

func (g *Game) declareBlockers() {
	s := g.S
	p := 1 - s.Active
	d := Decision{Player: p, Kind: "block", Prompt: "Choose blockers"}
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
		for _, pr := range g.ask(d).Pairs {
			i := g.attackIndex(pr[1])
			s.Attacks[i].Blockers = append(s.Attacks[i].Blockers, g.ref(pr[0]))
		}
	}
	for i := range s.Attacks {
		a := &s.Attacks[i]
		if len(a.Blockers) == 1 && g.Chars(a.Card.I).Has(Menace) {
			panic(undo{errors.New(g.name(a.Card.I) + " has menace: block it with two or more creatures, or none")})
		}
		a.Blocked = len(a.Blockers) > 0
	}
	g.touch()
	for _, a := range slices.Clone(s.Attacks) {
		for _, b := range a.Blockers {
			g.fire(Event{Mode: "Blocks", Card: refp(b), Target: refp(a.Card), Player: p})
		}
		g.fire(Event{Mode: ternary(a.Blocked, "AttackerBlocked", "AttackerUnblocked"), Card: refp(a.Card), Player: s.Active, N: len(a.Blockers)})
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
		ac := g.Chars(a.Card.I)
		if deals(a.Card) && ac.P > 0 {
			hits = append(hits, g.assign(a)...)
			if first {
				s.FirstHit = append(s.FirstHit, a.Card.I)
			}
		}
		for _, b := range a.Blockers {
			if g.onField(b) && deals(b) {
				hits = append(hits, hit{b, a.Card, g.Chars(b.I).P})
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

func (g *Game) assign(a Attack) (hits []hit) {
	ac := g.Chars(a.Card.I)
	left := ac.P
	player := PlayerRef(1 - g.S.Cards[a.Card.I].Ctrl)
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
