package engine

// Who knows which hidden card. A player who has seen a card in a hand or a library
// goes on knowing it for as long as somebody at a table could keep track of it:
// until the library is shuffled, or its owner may have hidden another in its place.
// Card.Seen holds this. It decides only what a player is shown, never what happens.

// sees records that players, as bits, know some cards.
func (g *Game) sees(players uint8, ids []int) {
	for _, id := range ids {
		g.S.Cards[id].Seen |= players
	}
}

// forget is for cards that nobody can tell apart any more, such as ones put
// back in a random order.
func (g *Game) forget(ids []int) {
	if len(ids) > 1 {
		for _, id := range ids {
			g.S.Cards[id].Seen = 0
		}
	}
}

// asks records what a player learns from being offered cards. What becomes of
// those in a library is a secret from the other, unless all of them were revealed.
func (g *Game) asks(d *Decision) {
	if g.asked = d.Player + 1; d.Kind != "choose" {
		return
	}
	for _, o := range d.Options {
		if o.Ref == nil || o.Ref.K != "c" {
			continue
		}
		if c := &g.S.Cards[o.Ref.I]; c.Zone == Library || c.Zone == Hand {
			if c.Zone == Library && (d.Why == "order" || !g.bared[o.Ref.I]) {
				c.Seen = 0
			}
			c.Seen |= 1 << d.Player
		}
	}
}

// slips is for a card that leaves player p's hand without being shown: whoever
// knew some of that hand cannot tell which card it was, except the one who chose it.
func (g *Game) slips(p, id int) {
	for q := range g.S.Players {
		if q == p || g.asked == q+1 {
			continue
		}
		g.S.Cards[id].Seen &^= 1 << q
		for _, x := range g.S.Players[p].Hand {
			g.S.Cards[x].Seen &^= 1 << q
		}
	}
}

// follows keeps track of a card that has moved to a hand or a library.
func (g *Game) follows(id int, from Zone, down int) {
	c := &g.S.Cards[id]
	switch {
	case from == Hand && c.Zone == Library:
		g.slips(c.Owner, id)
	case from == Hand || from == Library || from == Sideboard || from == NoZone:
	case from == Exile && down != 0:
		c.Seen = 1 << (down - 1)
	default: // it was there for all to see
		c.Seen = 3
	}
}
