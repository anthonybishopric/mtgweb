// Package ai chooses moves. It takes its judgement from Forge (how to value a
// creature, when to attack, which blocks to make) and checks that judgement by
// playing candidate moves forward on the real rules engine.
//
// It only ever sees an engine.View, the same thing a person in its seat would.
package ai

import "github.com/anthonybishopric/mtgweb/engine"

// creatureValue is a port of Forge's CreatureEvaluator, for the keywords the
// engine implements.
func creatureValue(g *engine.Game, id int) int {
	ch := g.Chars(id)
	d := g.Def(id)
	p, t := max(0, ch.P), ch.T
	v := 80
	if !d.Token {
		v += 20
	}
	v += p*15 + t*10 + d.Cost.CMC()*5
	if ch.Has(engine.Flying) || ch.Has(engine.Horsemanship) {
		v += p * 10
	}
	switch {
	case ch.Has(engine.Unblockable):
		v += p * 10
	default:
		if ch.Has(engine.Fear | engine.Intimidate) {
			v += p * 6
		}
		if ch.Has(engine.Menace) {
			v += p * 4
		}
		if ch.Has(engine.Skulk) {
			v += p * 3
		}
	}
	if p > 0 {
		if ch.Has(engine.DoubleStrike) {
			v += 10 + p*15
		} else if ch.Has(engine.FirstStrike) {
			v += 10 + p*5
		}
		if ch.Has(engine.Deathtouch) {
			v += 25
		}
		if ch.Has(engine.Lifelink) {
			v += p * 10
		}
		if ch.Has(engine.Trample) {
			v += (p - 1) * 5
		}
		if ch.Has(engine.Vigilance) {
			v += p*5 + t*5
		}
		if ch.Has(engine.Infect) {
			v += p * 15
		} else if ch.Has(engine.Wither) {
			v += p * 10
		}
	}
	if ch.Has(engine.Reach) && !ch.Has(engine.Flying) {
		v += 5
	}
	if ch.Has(engine.Indestructible) {
		v += 70
	}
	if ch.Has(engine.Hexproof) {
		v += 35
	} else if ch.Has(engine.Shroud) {
		v += 30
	}
	if ch.Has(engine.Persist | engine.Undying) {
		v += 30
	}
	if ch.Has(engine.Defender | engine.CantAttack) {
		v -= p*9 + 40
	}
	if ch.Has(engine.CantBlock) {
		v -= 10
	}
	if ch.Has(engine.CantAttack) && ch.Has(engine.CantBlock) {
		v = 50 + d.Cost.CMC()*5
	}
	if ch.Has(engine.NoUntap) {
		v -= 50
	}
	v += 10 * len(d.Abils)
	v += 8 * len(d.Triggers)
	return max(v, 10)
}

// permanentValue is what a permanent is worth to its controller.
func permanentValue(g *engine.Game, id int) int {
	ch := g.Chars(id)
	d := g.Def(id)
	switch {
	case ch.Is("Creature"):
		return creatureValue(g, id)
	case ch.Is("Planeswalker"):
		if cost, ok := spender(d); ok {
			return ternary(d.Token, 0, 60+5*d.Cost.CMC()) + loyaltyValue(g, id, cost)
		}
		return 60 + 25*g.S.Cards[id].Counters["LOYALTY"] + 5*d.Cost.CMC()
	case ch.Is("Land"):
		return 70 + 10*max(0, len(d.Abils)-1)
	case d.Token:
		return 25
	case ch.Is("Aura"):
		// Its effect already shows in the value of what it enchants, except for
		// auras that hold something down.
		return 15 + d.Cost.CMC()*3
	}
	return 40 + d.Cost.CMC()*20
}

// cardValue is what a card is worth in hand.
func cardValue(g *engine.Game, id, p int) int {
	d := g.Def(id)
	lands := 0
	for _, x := range g.S.Field {
		if g.S.Cards[x].Ctrl == p && g.Chars(x).Is("Land") {
			lands++
		}
	}
	if d.Is("Land") {
		if lands < 4 {
			return 200 - 20*lands
		}
		return 30
	}
	v := 60 + 12*d.Cost.CMC()
	if d.Cost.CMC() > lands+3 {
		v -= 40
	}
	return v
}

// unseen is what a card in a hand is worth when nothing is known about it.
const unseen = 75

// heldValue is what a card in hand adds to a position. An ordinary card is worth
// as much as an unseen one, or a player would look better off for being known.
func heldValue(g *engine.Game, id int) int {
	c := &g.S.Cards[id]
	if c.Def == "" {
		return unseen
	}
	d := g.Def(id)
	lands := 0
	for _, x := range g.S.Field {
		if g.S.Cards[x].Ctrl == c.Owner && g.Chars(x).Is("Land") {
			lands++
		}
	}
	if d.Is("Land") {
		switch {
		case lands < 4:
			return 90
		case lands < 6:
			return 60
		}
		return 35
	}
	v := 45 + 10*min(d.Cost.CMC(), 7)
	if d.Cost.CMC() > lands+3 {
		v -= 20
	}
	return v
}

// pickOf is how much better than an unseen card the best of n of them is likely
// to be, for a player who may look at a hand and choose.
func pickOf(n int) int {
	return []int{0, 0, 14, 21, 26, 29, 32}[min(n, 6)]
}

func lifeValue(l int) int {
	if l <= 0 {
		return -100000
	}
	v := 0
	for i := 1; i <= min(l, 40); i++ {
		switch {
		case i <= 5:
			v += 40
		case i <= 10:
			v += 20
		case i <= 20:
			v += 10
		default:
			v += 4
		}
	}
	return v
}

// score rates a position for player p.
func score(g *engine.Game, p int) int {
	s := g.S
	if s.Over {
		switch s.Winner {
		case p:
			return 1000000 - s.Turn*100
		case -1:
			return 0
		}
		return -1000000 + s.Turn*100
	}
	if s.Players[p].Out {
		return -1000000 + s.Turn*100
	}
	title := func(who int) int {
		if who == p+1 {
			return 60
		} else if who != 0 {
			return -60
		}
		return 0
	}
	// The others' boards count against p. With several of them each counts for less,
	// as they are in each other's way too, and one who is out is good news.
	theirs, foes := 0, s.Foes(p)
	v := title(s.Monarch) + title(s.Holder) + lifeValue(s.Players[p].Life) - s.Players[p].Poison*40
	for _, id := range s.Players[p].Hand {
		v += heldValue(g, id)
	}
	for _, q := range foes {
		theirs += lifeValue(s.Players[q].Life) - s.Players[q].Poison*40
		for _, id := range s.Players[q].Hand {
			theirs += heldValue(g, id)
		}
	}
	for _, m := range s.Commanders { // one that can be cast again is like a card in hand, but for the tax
		if m.ID < 0 {
			continue
		}
		if c := &s.Cards[m.ID]; c.Zone == engine.CommandZone {
			if x := 75 - 10*min(m.Casts, 5); c.Owner == p {
				v += x
			} else {
				theirs += x
			}
		}
	}
	lands := [engine.MaxPlayers]int{}
	for _, id := range s.Field {
		c := s.Cards[id].Ctrl
		x := permanentValue(g, id)
		if g.Chars(id).Is("Land") {
			if lands[c]++; lands[c] > 7 {
				x = 20
			} else {
				x += 20 // a land in play beats one in hand
			}
		}
		if c == p {
			v += x
		} else {
			theirs += x
		}
	}
	if n := len(s.Players); n > 2 {
		return v - theirs*2/n + 250*(n-1-len(foes))
	}
	return v - theirs
}
