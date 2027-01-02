package engine

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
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

// was is a permanent as it is, or as it was when it left the battlefield.
func (g *Game) was(id int) Ref {
	r := g.ref(id)
	if c := &g.S.Cards[id]; c.Zone != Battlefield && c.Last != nil {
		r.Z = c.Last.Z
	}
	return r
}

// attackOf is the attack that a creature is making, or was making when it left
// the battlefield in this combat.
func (g *Game) attackOf(id int) *Attack {
	if i := g.attackIndex(id); i >= 0 {
		return &g.S.Attacks[i]
	}
	if g.S.Cards[id].Zone != Battlefield {
		r := g.was(id)
		if i := slices.IndexFunc(g.S.Fell, func(a Attack) bool { return a.Card == r }); i >= 0 {
			return &g.S.Fell[i]
		}
	}
	return nil
}

// facing are the attackers that a creature is blocking, or was when it or they
// left the battlefield in this combat. It is still blocking when they have left.
func (g *Game) facing(id int) (out []Ref) {
	r := g.was(id)
	for _, l := range [][]Attack{g.S.Attacks, g.S.Fell} {
		for _, a := range l {
			if slices.Contains(a.Blockers, r) && !slices.Contains(out, a.Card) {
				out = append(out, a.Card)
			}
		}
	}
	return
}

// CanAttack reports whether a creature may attack at all.
func (g *Game) CanAttack(id int) bool {
	c, ch := &g.S.Cards[id], g.Chars(id)
	if !ch.Is("Creature") || ch.Is("Battle") || c.Tapped || ch.Has(CantAttack) || ch.Has(Defender) && !g.restricted("CanAttackDefender", id) || g.restricted("CantAttack", id) {
		return false
	}
	return len(g.attackTargets(id)) > 0
}

// attackTargets lists the player and planeswalkers a creature may attack.
func (g *Game) attackTargets(id int) (out []Ref) {
	me := g.S.Cards[id].Ctrl
	all := playerRefs(g.S.Foes(me))
	for _, x := range g.S.Field {
		// A Siege is protected by an opponent of its controller, whom others attack for it.
		if g.S.Cards[x].Ctrl != me && g.Chars(x).Is("Planeswalker") || g.Chars(x).Is("Battle") && g.Chars(x).Is("Siege") && g.protector(x) != me {
			all = append(all, g.ref(x))
		}
	}
	if g.S.Cards[id].Sick && !g.Chars(id).Has(Haste) { // but for what it can attack as though it had haste
		all = slices.DeleteFunc(all, func(r Ref) bool {
			return !g.anyStatic("CanAttackIfHaste", func(l *live) bool {
				return (l.P.has("ValidCard") || l.P.has("ValidTarget")) && g.about(l, "ValidCard", g.ref(id)) && g.about(l, "ValidTarget", r)
			})
		})
	}
	for _, r := range all {
		p := g.attacked(r)
		if !g.anyStatic("CantAttack", func(l *live) bool {
			if l.P.has("DefenderNotNearestToYouInChosenDirection") {
				return p != g.nextTo(me, g.notes(l.rc.src).Vars["direction"])
			}
			if v, ok := l.P["UnlessDefender"]; ok && getFilter("Player."+v).player(g, p, &l.rc) || !ok && !l.P.has("Target") {
				return false
			}
			return (l.P.has("ValidCard") || l.src == id) && g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Target", r)
		}) {
			out = append(out, r)
		}
	}
	return
}

// CanBlock tests one blocker against one attacker, leaving out menace.
func (g *Game) CanBlock(blk, atk int) bool {
	b, a := g.Chars(blk), g.Chars(atk)
	if !b.Is("Creature") || b.Is("Battle") || g.S.Cards[blk].Tapped && !g.restricted("BlockTapped", blk) || b.Has(CantBlock) || a.Has(Unblockable) || g.restricted("CantBlock", blk) {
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
		if land, ok := landwalk(t); ok && !g.anyStatic("IgnoreLandWalk", func(l *live) bool {
			return g.about(l, "ValidAttacker", g.ref(atk)) && g.about(l, "ValidBlocker", g.ref(blk)) && (!l.P.has("ValidKeyword") || strings.HasPrefix(t, l.P["ValidKeyword"]))
		}) {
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
		return g.about(l, "ValidAttacker", g.ref(atk)) && g.about(l, "ValidBlocker", g.ref(blk)) && g.about(l, "ValidDefender", PlayerRef(g.S.Cards[blk].Ctrl))
	})
}

// attacked is the player who is attacked, or whose planeswalker or battle is.
func (g *Game) attacked(r Ref) int {
	if r.K != "c" {
		return r.I
	}
	return ternary(g.Chars(r.I).Is("Battle"), g.protector(r.I), g.S.Cards[r.I].Ctrl)
}

// blockLimits is how few and how many creatures may block an attacker together.
func (g *Game) blockLimits(atk int) (lo, hi int) {
	lo, hi = 1, 1000
	if g.Chars(atk).Has(Menace) {
		lo = 2
	}
	g.anyStatic("MinMaxBlocker", func(l *live) bool {
		if g.about(l, "ValidCard", g.ref(atk)) && g.staticOn(&l.rc, l.P) {
			if l.P["Min"] == "All" { // the creatures of the player who could block it
				for _, a := range g.S.Attacks {
					if a.Card.I == atk {
						lo = max(lo, g.countValid(&rctx{you: g.attacked(a.Target)}, "Creature.YouCtrl", Battlefield))
					}
				}
			} else if v, ok := l.P["Min"]; ok {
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

// blockCount is how many attackers a creature may block at once.
func (g *Game) blockCount(id int) int {
	n := 1
	g.eachStatic("Continuous", func(l *live) {
		if !l.P.has("CanBlockAmount") && !l.P.has("CanBlockAny") {
			return
		}
		x := change{l: l}
		if slices.Contains(g.affected(&x), id) {
			n += ternary(l.P.has("CanBlockAny"), 1000, g.amount(&l.rc, l.P.or("CanBlockAmount", "0")))
		}
	})
	for _, e := range g.S.Effects {
		if e.Ref == g.ref(id) {
			n += e.Blocks
		}
	}
	return n
}

// toll offers what a player must pay for one of their creatures to attack or block.
func (g *Game) toll(mode string, p, id int, at Ref) bool {
	var costs []string // all of them before any is paid, which may change what there is
	g.eachStatic(mode, func(l *live) {
		if (l.P.has("ValidCard") || l.src == id) && g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Target", at) && g.about(l, "Attacker", at) {
			cost, rc := l.P["Cost"], l.rc
			if l.P.is("RememberingAttacker") {
				rc.own = []Ref{g.ref(id)}
			}
			if _, isVar := g.rcDef(&rc).SVars[cost]; isVar {
				cost = strconv.Itoa(g.amount(&rc, cost))
			}
			costs = append(costs, cost)
		}
	})
	for _, cost := range costs {
		if !g.offerCost(p, id, cost, g.name(id)+": "+payText(cost)+ternary(mode == "CantAttackUnless", " to attack?", " to block?")) {
			return false
		}
	}
	return true
}

// unfilled leaves of what a creature may attack the players and planeswalkers that
// aren't under attack yet by as many creatures as can attack them.
func (g *Game) unfilled(at []Ref) []Ref {
	return slices.DeleteFunc(slices.Clone(at), func(r Ref) bool {
		full := false
		g.eachStatic("AttackRestrict", func(l *live) {
			if !l.P.has("ValidDefender") || !g.about(l, "ValidDefender", r) {
				return
			}
			n := 0
			for _, a := range g.S.Attacks {
				if a.Target == r {
					n++
				}
			}
			full = full || n >= g.amount(&l.rc, l.P["MaxAttackers"])
		})
		return full
	})
}

// elsewhere narrows what a creature may attack at a table of several: a goaded
// creature attacks someone else than whoever goaded it if it can.
func (g *Game) elsewhere(id int, at []Ref) []Ref {
	by := map[int]bool{}
	for _, e := range g.S.Effects {
		if e.KW&Goaded != 0 && e.Ref == g.ref(id) {
			by[e.By] = true
		}
	}
	if len(by) > 0 {
		var others []Ref
		for _, r := range at {
			if r.K == "p" && !by[r.I] {
				others = append(others, r)
			}
		}
		if len(others) > 0 {
			return others
		}
	}
	return at
}

// mayAttack is what a creature can be sent at now, with everything that forces it to somebody.
func (g *Game) mayAttack(id int) []Ref {
	at := g.unfilled(g.attackTargets(id))
	if len(at) > 1 && len(g.S.Players) > 2 {
		at = g.elsewhere(id, at)
	}
	if len(at) > 1 {
		g.eachStatic("MustAttack", func(l *live) {
			if !(l.P.has("ValidCreature") || l.src == id) || !g.about(l, "ValidCreature", g.ref(id)) || !l.P.has("MustAttack") {
				return
			}
			who := g.defined(&l.rc, l.P["MustAttack"])
			if must := slices.DeleteFunc(slices.Clone(at), func(r Ref) bool { return !slices.Contains(who, r) }); len(must) > 0 {
				at = must
			}
		})
	}
	return at
}

func (g *Game) declareAttackers() {
	s := g.S
	p := s.Active
	var ids []int
	forced := map[int]bool{}
	for _, id := range s.Field {
		if s.Cards[id].Ctrl == p && g.CanAttack(id) {
			ids = append(ids, id)
			forced[id] = g.Chars(id).Has(MustAttack|Goaded) || g.restricted("MustAttack", id)
			if forced[id] && g.anyStatic("CantAttackUnless", func(l *live) bool { return (l.P.has("ValidCard") || l.src == id) && g.about(l, "ValidCard", g.ref(id)) }) {
				forced[id] = false // nobody has to pay
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	d := Decision{Player: p, Kind: "attack", Prompt: "Choose attackers", Max: len(ids)}
	for _, id := range ids {
		d.Options = append(d.Options, Option{Label: g.name(id), Ref: refp(g.ref(id)), N: ternary(forced[id], 1, 0), At: g.mayAttack(id)})
	}
	picked, aims := map[int]bool{}, map[int]Ref{}
	ans := g.ask(d)
	for n, i := range ans.Picks {
		picked[ids[i]] = true
		if n < len(ans.At) {
			aims[ids[i]] = ans.At[n]
		}
	}
	var going []int
	for _, id := range ids {
		if picked[id] || forced[id] {
			going = append(going, id)
		}
	}
	g.eachStatic("AttackRequirement", func(l *live) { // if one of those attacks, so do these
		if slices.ContainsFunc(going, func(id int) bool { return g.about(l, "ValidAttacker", g.ref(id)) }) {
			for _, id := range ids {
				if !slices.Contains(going, id) && g.about(l, "ValidCard", g.ref(id)) {
					going = append(going, id)
				}
			}
		}
	})
	if len(going) > 1 {
		going = slices.DeleteFunc(going, func(id int) bool { return g.hasKeyword(g.Chars(id), onlyAlone) })
	}
	if len(going) == 1 && g.Chars(going[0]).Has(NotAlone|LoneAttack) {
		going = nil
	}
	g.eachStatic("AttackRestrict", func(l *live) {
		if l.P.has("ValidDefender") {
			return // it depends on what they attack
		}
		if n := g.amount(&l.rc, l.P["MaxAttackers"]); len(going) > n {
			going = going[:max(0, n)]
		}
	})
	extra := map[int][]*live{}
	g.declared = going
	for _, id := range going {
		at := g.mayAttack(id)
		if len(at) == 0 {
			continue
		}
		to := at[0]
		if slices.Contains(at, aims[id]) {
			to = aims[id]
		} else if len(at) > 1 {
			to = g.chooseRef(Decision{Player: p, Why: "defender", Prompt: g.name(id) + " attacks", Min: 1, Max: 1, Harm: true, Source: refp(g.ref(id))}, at)[0]
		}
		if !g.toll("CantAttackUnless", p, id, to) || s.Cards[id].Zone != Battlefield {
			continue
		}
		s.Attacks = append(s.Attacks, Attack{Card: g.ref(id), Target: to})
		s.Cards[id].Did = s.Cards[id].Did&^HadTo | DidAttack | ternary(forced[id], HadTo, 0)
		if to.K == "p" {
			m := maps.Clone(s.Players[p].Marks)
			if m == nil {
				m = map[string]int{}
			}
			m["hit"] = s.Turn
			s.Players[p].Marks = m
		}
		s.Cards[id].Hit = s.Turn
		g.eachStatic("OptionalAttackCost", func(l *live) {
			if (l.P.has("ValidCard") || l.src == id) && g.about(l, "ValidCard", g.ref(id)) {
				extra[id] = append(extra[id], l)
			}
		})
	}
	g.declared = nil
	g.bands(p)
	g.touch()
	for _, a := range slices.Clone(s.Attacks) {
		if !g.Chars(a.Card.I).Has(Vigilance) {
			g.tapFor(a.Card.I, true)
		}
	}
	for _, a := range slices.Clone(s.Attacks) {
		for _, l := range extra[a.Card.I] {
			it := Item{Kind: "trigger", Def: l.Def.Key, Src: a.Card, Ctrl: p, Exec: "V:" + l.P["Trigger"], Text: g.name(a.Card.I) + " trigger",
				Trig: &Event{Mode: "Attacks", Card: refp(a.Card), Target: refp(a.Target), Player: p}}
			if ok, paid := g.offer(p, a.Card.I, l.P["Cost"], g.name(a.Card.I)+": "+costText(l.P["Cost"])+" as it attacks?"); ok && l.P.has("Trigger") {
				it.Paid = paid
				s.Waiting = append(s.Waiting, it)
			}
		}
	}
	all := Event{Mode: "AttackersDeclared", Player: p, N: len(s.Attacks)}
	for _, a := range slices.Clone(s.Attacks) {
		all.Cards = append(all.Cards, a.Card)
		g.fire(Event{Mode: "Attacks", Card: refp(a.Card), Target: refp(a.Target), Player: p, Alone: len(s.Attacks) == 1})
	}
	if len(all.Cards) > 0 {
		g.fire(all)
		for _, a := range s.Attacks { // once for each player or planeswalker under attack
			one := Event{Mode: "AttackersDeclaredOneTarget", Player: p, Target: refp(a.Target), Seq: s.Seq}
			first := true
			for _, b := range s.Attacks {
				if b.Target == a.Target {
					first = first && (len(one.Cards) > 0 || b.Card == a.Card)
					one.Cards = append(one.Cards, b.Card)
				}
			}
			if first {
				one.N = len(one.Cards)
				g.trigger(one)
			}
		}
	}
}

// mustBlock lists the attackers a creature has to block if it can.
func (g *Game) mustBlock(id int, can []int) (out []int) {
	for _, atk := range can {
		if g.Chars(atk).Has(LureAll) || slices.ContainsFunc(g.S.Effects, func(e Effect) bool { return e.Blk != nil && e.Ref == g.ref(id) && *e.Blk == g.ref(atk) }) {
			out = append(out, atk)
		}
	}
	if len(out) == 0 && g.restricted("MustBlock", id) {
		return can
	}
	return
}

func (g *Game) declareBlockers() {
	for _, p := range g.defending() {
		g.blocks(p)
	}
	g.settleBlocks()
}

// blocks has one of the players under attack choose blockers.
func (g *Game) blocks(p int) {
	s := g.S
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
			if g.Defends(a.Target) == p && g.CanBlock(id, a.Card.I) {
				can = append(can, a.Card.I)
			}
		}
		if len(can) > 0 {
			d.Options = append(d.Options, Option{Label: g.name(id), Ref: refp(g.ref(id)), Can: can, N: g.blockCount(id)})
		}
	}
	most := 1000
	g.eachStatic("BlockRestrict", func(l *live) {
		if g.about(l, "ValidDefender", PlayerRef(p)) {
			most = min(most, g.amount(&l.rc, l.P["MaxBlockers"]))
		}
	})
	if len(d.Options) > 0 {
		d.Max = len(d.Options)
		for _, a := range s.Attacks {
			if lo, _ := g.blockLimits(a.Card.I); lo > 1 && slices.ContainsFunc(d.Options, func(o Option) bool { return slices.Contains(o.Can, a.Card.I) }) {
				d.Need = append(d.Need, [2]int{a.Card.I, lo})
			}
		}
		busy := map[int]bool{}
		pairs := g.ask(d).Pairs
		for _, pr := range pairs {
			g.declared = append(g.declared, pr[0])
		}
		for _, pr := range pairs {
			i := g.attackIndex(pr[1])
			if i < 0 || !busy[pr[0]] && len(busy) >= most || !g.toll("CantBlockUnless", p, pr[0], s.Attacks[i].Card) || !g.onField(g.ref(pr[0])) {
				continue
			}
			s.Attacks[i].Blockers = append(s.Attacks[i].Blockers, g.ref(pr[0]))
			busy[pr[0]] = true
		}
		g.declared = nil
		// Creatures that must block. One that blocks something else is moved.
		for _, o := range d.Options {
			must := g.mustBlock(o.Ref.I, o.Can)
			at := g.blocking(o.Ref.I)
			if len(must) == 0 || at >= 0 && slices.Contains(must, s.Attacks[at].Card.I) || at < 0 && len(busy) >= most {
				continue
			}
			for _, atk := range must {
				i := g.attackIndex(atk)
				if lo, hi := g.blockLimits(atk); len(s.Attacks[i].Blockers)+1 >= lo && len(s.Attacks[i].Blockers) < hi {
					if at >= 0 && o.N < 2 {
						if lo, _ := g.blockLimits(s.Attacks[at].Card.I); lo > 1 {
							break // it would leave an illegal block behind
						}
						s.Attacks[at].Blockers = slices.DeleteFunc(s.Attacks[at].Blockers, func(r Ref) bool { return r == *o.Ref })
					}
					s.Attacks[i].Blockers = append(s.Attacks[i].Blockers, *o.Ref)
					busy[o.Ref.I] = true
					break
				}
			}
		}
		for i := range s.Attacks { // attackers that must be blocked by something
			a := &s.Attacks[i]
			if !g.Chars(a.Card.I).Has(LureOne) || len(a.Blockers) > 0 || len(busy) >= most || g.Defends(a.Target) != p {
				continue
			}
			if lo, _ := g.blockLimits(a.Card.I); lo > 1 {
				continue
			}
			for _, o := range d.Options {
				if !busy[o.Ref.I] && slices.Contains(o.Can, a.Card.I) {
					a.Blockers = append(a.Blockers, *o.Ref)
					busy[o.Ref.I] = true
					break
				}
			}
		}
		if len(busy) == 1 {
			for i := range s.Attacks {
				s.Attacks[i].Blockers = slices.DeleteFunc(s.Attacks[i].Blockers, func(r Ref) bool { return busy[r.I] && g.Chars(r.I).Has(NotAlone|LoneBlock) })
			}
		}
	}
}

// settleBlocks checks the blocks that everybody chose, and lets things react to them.
func (g *Game) settleBlocks() {
	s := g.S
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
	all := map[int][]Ref{} // what blocks one of a band blocks all of it
	for _, a := range s.Attacks {
		for _, b := range a.Blockers {
			if a.Band > 0 && !slices.Contains(all[a.Band], b) {
				all[a.Band] = append(all[a.Band], b)
			}
		}
	}
	for i := range s.Attacks {
		if a := &s.Attacks[i]; a.Band > 0 {
			a.Blockers = slices.Clone(all[a.Band])
			a.Blocked = len(a.Blockers) > 0
		}
	}
	g.touch()
	for _, a := range slices.Clone(s.Attacks) {
		for _, b := range a.Blockers {
			g.fire(Event{Mode: "Blocks", Card: refp(b), Target: refp(a.Card), Player: g.Defends(a.Target)})
			g.trigger(Event{Mode: "AttackerBlockedByCreature", Card: refp(a.Card), Target: refp(b), Player: s.Active})
		}
		g.fire(Event{Mode: ternary(a.Blocked, "AttackerBlocked", "AttackerUnblocked"), Card: refp(a.Card), Target: refp(a.Target), Player: s.Active, N: len(a.Blockers), Cards: a.Blockers})
	}
	if slices.ContainsFunc(s.Attacks, func(a Attack) bool { return !a.Blocked }) {
		g.trigger(Event{Mode: "AttackerUnblockedOnce", Player: s.Active, Seq: s.Seq})
	}
	var met []Ref
	for _, a := range s.Attacks {
		if a.Blocked {
			met = append(met, a.Card)
		}
	}
	if len(met) > 0 {
		g.trigger(Event{Mode: "AttackerBlockedOnce", Player: s.Active, Cards: met})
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
	struck := map[int]bool{}
	for _, a := range s.Attacks {
		if !g.onField(a.Card) {
			continue
		}
		if deals(a.Card) && g.hits(a.Card.I) > 0 && !g.restricted("AssignNoCombatDamage", a.Card.I) {
			hits = append(hits, g.assign(a)...)
			if first {
				s.FirstHit = append(s.FirstHit, a.Card.I)
			}
		}
		for _, b := range a.Blockers {
			if g.onField(b) && deals(b) && !g.restricted("AssignNoCombatDamage", b.I) {
				if struck[b.I] { // what it blocks besides, it has dealt with already
					continue
				}
				struck[b.I] = true
				if met := g.metBy(b); len(met) > 1 {
					hits = append(hits, g.share(b, met, g.hits(b.I))...)
				} else {
					hits = append(hits, hit{b, a.Card, g.hits(b.I)})
				}
				if first {
					s.FirstHit = append(s.FirstHit, b.I)
				}
			}
		}
	}
	g.linked = []linked{}
	for _, h := range hits {
		g.damage(h.src, h.to, h.n, true)
	}
	g.linkUp()
}

// hits is how much combat damage a creature deals.
func (g *Game) hits(id int) int {
	if g.restricted("CombatDamageToughness", id) {
		return g.Chars(id).T
	}
	n := g.Chars(id).P
	if n < 0 && g.restricted("CombatDamageNegatePower", id) {
		return -n
	}
	return n
}

func (g *Game) assign(a Attack) (hits []hit) {
	ac := g.Chars(a.Card.I)
	left := g.hits(a.Card.I)
	player := a.Target
	if !a.Blocked {
		return []hit{{a.Card, player, left}}
	}
	asUnblocked, ask := false, false
	g.eachStatic("AssignCombatDamageAsUnblocked", func(l *live) {
		if (l.P.has("ValidCard") || l.src == a.Card.I) && g.about(l, "ValidCard", a.Card) {
			asUnblocked, ask = true, l.P.is("Optional")
		}
	})
	if asUnblocked && (!ask || g.yes(g.S.Cards[a.Card.I].Ctrl, "may", g.name(a.Card.I)+": deal its damage as though it weren't blocked?", a.Card, false)) {
		return []hit{{a.Card, player, left}}
	}
	if hits = g.share(a.Card, a.Blockers, left); len(hits) > 0 {
		for _, h := range hits {
			left -= h.n
		}
	}
	if left > 0 && ac.Has(Trample) {
		hits = append(hits, hit{a.Card, player, left})
	}
	return
}

// share divides a creature's combat damage among those it fights: enough to kill
// each in turn, in the order that its controller wants if it can't kill them all,
// and the rest to the last one unless it can trample on. With banding among them,
// the other side divides it as it likes.
func (g *Game) share(src Ref, among []Ref, left int) (hits []hit) {
	s, c := g.S, g.Chars(src.I)
	type tgt struct {
		r    Ref
		need int
	}
	var ts []tgt
	sum, band := 0, false
	for _, b := range among {
		if g.onField(b) {
			need := max(0, g.lethal(b.I))
			if c.Has(Deathtouch) {
				need = min(need, 1)
			}
			ts = append(ts, tgt{b, need})
			sum += need
			band = band || g.Chars(b.I).Has(Banding)
		}
	}
	slices.SortStableFunc(ts, func(x, y tgt) int { return x.need - y.need })
	attacks := g.attackIndex(src.I) >= 0
	if len(ts) > 1 && band && left > 0 {
		var ids []int
		for _, t := range ts {
			ids = append(ids, t.r.I)
		}
		by := s.Cards[ids[0]].Ctrl
		to := g.refs(g.chooseCards(by, ids, 1, min(left, len(ids)), "divide", fmt.Sprintf("%s: who is dealt its %d damage?", g.name(src.I), left), true))
		for i, n := range g.divide(&Item{Src: src, Ctrl: by}, to, left, false) {
			hits = append(hits, hit{src, to[i], n})
		}
		return
	}
	alike := !slices.ContainsFunc(ts, func(t tgt) bool { return t.need != ts[0].need || g.defKey(t.r.I) != g.defKey(ts[0].r.I) })
	if s.Deal && len(ts) > 1 && left > 1 && sum > left && !alike {
		d := Decision{Player: s.Cards[src.I].Ctrl, Kind: "choose", Why: "order", Prompt: fmt.Sprintf("%s: deal its %d damage to which first?", g.name(src.I), left), Min: len(ts), Max: len(ts), Source: refp(src)}
		for _, t := range ts {
			d.Options = append(d.Options, Option{Label: fmt.Sprintf("%s %d/%d", g.name(t.r.I), g.Chars(t.r.I).P, g.Chars(t.r.I).T-g.S.Cards[t.r.I].Dmg), Ref: refp(t.r)})
		}
		was := slices.Clone(ts)
		for i, k := range g.ask(d).Picks {
			ts[i] = was[k]
		}
	}
	for i, t := range ts {
		n := min(left, t.need)
		if i == len(ts)-1 && !(attacks && c.Has(Trample)) {
			n = left
		}
		if n > 0 {
			hits = append(hits, hit{src, t.r, n})
		}
		left -= n
	}
	return
}

// metBy lists the attackers that a creature blocks.
func (g *Game) metBy(b Ref) (out []Ref) {
	for _, a := range g.S.Attacks {
		if slices.Contains(a.Blockers, b) && g.onField(a.Card) {
			out = append(out, a.Card)
		}
	}
	return
}

// bands lets creatures with banding attack together, with up to one that has none.
func (g *Game) bands(p int) {
	s := g.S
	for n := 1; ; n++ {
		var ids []int
		has := false
		for _, a := range s.Attacks {
			if a.Band == 0 {
				ids = append(ids, a.Card.I)
				has = has || g.Chars(a.Card.I).Has(Banding)
			}
		}
		if !has || len(ids) < 2 {
			return
		}
		var in []int
		other := false
		for _, id := range g.chooseCards(p, ids, 0, len(ids), "band", "Attack as a band? Any number with banding, and up to one without", false) {
			if b := g.Chars(id).Has(Banding); b || !other {
				if at := g.attackIndex(id); len(in) > 0 && s.Attacks[at].Target != s.Attacks[g.attackIndex(in[0])].Target {
					continue
				}
				in, other = append(in, id), other || !b
			}
		}
		if len(in) < 2 || len(in) == 2 && !g.Chars(in[0]).Has(Banding) && !g.Chars(in[1]).Has(Banding) {
			return
		}
		for _, id := range in {
			s.Attacks[g.attackIndex(id)].Band = n
		}
	}
}
