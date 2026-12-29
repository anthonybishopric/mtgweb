package ai

import (
	"slices"

	"github.com/anthonybishopric/mtgweb/engine"
)

// strikes works out one attacker against one blocker: who dies.
func strikes(g *engine.Game, atk, blk int) (atkDies, blkDies bool) {
	a, b := g.Chars(atk), g.Chars(blk)
	need := func(id int, c *engine.Chars, by *engine.Chars) int {
		n := c.T - g.S.Cards[id].Dmg
		if by.Has(engine.Deathtouch) {
			n = min(n, 1)
		}
		if c.Has(engine.Indestructible) {
			n = 1 << 20
		}
		return n
	}
	an, bn := need(atk, a, b), need(blk, b, a)
	first := func(c *engine.Chars) bool { return c.Has(engine.FirstStrike | engine.DoubleStrike) }
	hits := func(c *engine.Chars) int {
		if c.Has(engine.DoubleStrike) {
			return c.P * 2
		}
		return c.P
	}
	atkDies, blkDies = b.P > 0 && hits(b) >= an, a.P > 0 && hits(a) >= bn
	if first(a) && !first(b) && a.P >= bn && a.P > 0 {
		atkDies = false
	}
	if first(b) && !first(a) && b.P >= an && b.P > 0 {
		blkDies = false
	}
	return
}

// prey is the opponent that player p would attack: the one who is the easiest to
// finish, going by their life and what they could block with.
func prey(g *engine.Game, p int) int {
	best, least := g.S.After(p), 1<<30
	for _, q := range g.S.Foes(p) {
		v := 2 * g.S.Players[q].Life
		for _, id := range g.S.Field {
			if c := &g.S.Cards[id]; c.Ctrl == q && !c.Tapped && g.Chars(id).Is("Creature") {
				v += 2 + g.Chars(id).T
			}
		}
		if v < least {
			best, least = q, v
		}
	}
	return best
}

// chooseAttackers follows Forge's AiAttackController: each attacker is judged
// against the creatures that could block it, and the aggression level says how
// good the outcome must be. 0 attacks with nothing and 5 with everything.
func chooseAttackers(g *engine.Game, p int, ids []int, aggression int) (out []int) {
	if aggression >= 5 {
		return ids
	}
	var blockers []int
	foe := prey(g, p)
	for _, id := range g.S.Field {
		if g.S.Cards[id].Ctrl == foe && g.Chars(id).Is("Creature") && !g.S.Cards[id].Tapped {
			blockers = append(blockers, id)
		}
	}
	for _, a := range ids {
		if g.Chars(a).P <= 0 {
			continue
		}
		val := creatureValue(g, a)
		n, canDie, killsAll, worthLess := 0, false, true, true
		deaths := 0
		for _, b := range blockers {
			if !g.CanBlock(b, a) {
				continue
			}
			n++
			ad, bd := strikes(g, a, b)
			if ad {
				canDie = true
				deaths++
				if creatureValue(g, b)+30 < val {
					worthLess = false
				}
			}
			killsAll = killsAll && bd
		}
		if g.Chars(a).Has(engine.Menace) && n < 2 {
			n = 0
		}
		ok := n == 0
		switch {
		case ok:
		case aggression == 4:
			ok = killsAll || !canDie
		case aggression == 3:
			ok = killsAll && worthLess || !canDie
		case aggression == 2:
			ok = killsAll && !canDie || !canDie && n == 1
		case aggression == 1:
			ok = n == 1 && killsAll && !canDie
		}
		if ok && aggression > 0 {
			out = append(out, a)
		}
	}
	if aggression > 0 && overwhelming(g, p, ids, len(blockers)) {
		return ids
	}
	return
}

// overwhelming reports whether an attack with everything is enough for the win
// even if every untapped blocker stops one attacker.
func overwhelming(g *engine.Game, p int, ids []int, blockers int) bool {
	dmg := 0
	byPower := slices.Clone(ids)
	slices.SortFunc(byPower, func(x, y int) int { return g.Chars(y).P - g.Chars(x).P })
	for i, a := range byPower {
		if i >= blockers {
			dmg += max(0, g.Chars(a).P)
		}
	}
	return dmg >= g.S.Players[prey(g, p)].Life
}

// attacks lists the attacks worth playing forward, in the order to do so: on a
// crowded table or a slow phone there may be no time for more than the first two.
// Those are to stay at home and what a sensible player would do, which is to
// attack with everything if that wins.
func attacks(g *engine.Game, p int, ids []int) (out [][]int) {
	add := func(try []int) {
		if !slices.ContainsFunc(out, func(x []int) bool { return slices.Equal(x, try) }) {
			out = append(out, try)
		}
	}
	for _, aggression := range []int{0, 3, 5, 4, 2, 1} {
		add(chooseAttackers(g, p, ids, aggression))
	}
	for _, id := range ids {
		add([]int{id})
	}
	return
}

// chooseBlocks follows the order of Forge's AiBlockController: good blocks, then
// gang blocks, then trades, then chump blocks if life is in danger. caution
// raises the life total that counts as danger.
func chooseBlocks(g *engine.Game, d *engine.Decision, caution int) (pairs [][2]int) {
	s := g.S
	life := s.Players[d.Player].Life
	free := map[int][]int{}
	for _, o := range d.Options {
		free[o.Ref.I] = o.Can
	}
	order := func(ids []int) []int {
		slices.SortFunc(ids, func(a, b int) int {
			if x := creatureValue(g, a) - creatureValue(g, b); x != 0 {
				return x
			}
			return a - b
		})
		return ids
	}
	can := func(a int) (out []int) {
		for b, as := range free {
			if slices.Contains(as, a) {
				out = append(out, b)
			}
		}
		return order(out)
	}
	blocked := map[int]bool{}
	use := func(b, a int) {
		pairs = append(pairs, [2]int{b, a})
		delete(free, b)
		blocked[a] = true
	}
	var atk []int
	for _, a := range s.Attacks {
		if len(s.Players) == 2 || g.Defends(a.Target) == d.Player {
			atk = append(atk, a.Card.I)
		}
	}
	slices.SortStableFunc(atk, func(a, b int) int { return creatureValue(g, b) - creatureValue(g, a) })
	incoming := func() (n int) {
		for _, a := range atk {
			if !blocked[a] {
				k := max(0, g.Chars(a).P)
				if g.Chars(a).Has(engine.DoubleStrike) {
					k *= 2
				}
				n += k
			}
		}
		return
	}
	menace := func(a int) bool { return g.Chars(a).Has(engine.Menace) }

	for _, a := range atk { // blocks that lose nothing, or gain on the exchange
		if menace(a) {
			continue
		}
		best, rank := -1, 0
		for _, b := range can(a) {
			ad, bd := strikes(g, a, b)
			r := 0
			switch {
			case !bd && ad:
				r = 3
			case !bd:
				r = 2
			case ad && creatureValue(g, a) > creatureValue(g, b)+10:
				r = 1
			}
			if r > rank {
				best, rank = b, r
			}
		}
		if best >= 0 {
			use(best, a)
		}
	}
	for _, a := range atk { // two blockers that together kill an attacker
		if blocked[a] {
			continue
		}
		bs := can(a)
		ac := g.Chars(a)
	gang:
		for i := range bs {
			for j := i + 1; j < len(bs); j++ {
				x, y := g.Chars(bs[i]), g.Chars(bs[j])
				if ac.Has(engine.Indestructible) || x.P+y.P < ac.T-s.Cards[a].Dmg {
					continue
				}
				if ac.P >= x.T+y.T || creatureValue(g, a) < creatureValue(g, bs[j]) {
					continue // both would die, or the better one is worth more
				}
				use(bs[i], a)
				use(bs[j], a)
				break gang
			}
		}
	}
	danger := func() bool { return life-incoming() < 4+caution }
	if danger() {
		for _, a := range atk { // even trades
			if blocked[a] || menace(a) {
				continue
			}
			for _, b := range can(a) {
				if ad, _ := strikes(g, a, b); ad {
					use(b, a)
					break
				}
			}
		}
	}
	slices.SortStableFunc(atk, func(a, b int) int { return g.Chars(b).P - g.Chars(a).P })
	for _, a := range atk { // chump blocks
		if !danger() {
			break
		}
		if bs := can(a); !blocked[a] && len(bs) > 0 {
			if !menace(a) {
				use(bs[0], a)
			} else if len(bs) > 1 {
				use(bs[0], a)
				use(bs[1], a)
			}
		}
	}
	return
}
