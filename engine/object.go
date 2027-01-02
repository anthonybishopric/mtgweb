package engine

import (
	"slices"
	"strings"
)

// A card that changes zones becomes a new object, and what was said about the
// old one is not about the new one. A Ref names the object: the card, and how
// often it had moved by then. So there are three things that a Ref to a card
// can be used for, and everything that needs one of them asks here:
//
//   - the object itself, if it still exists (same, onField);
//   - the object as it was before it went (lastOf, attachedTo, asTheyWere);
//   - what it has become (moved, became, followed), which is only right where the
//     rules let something keep track of it: an ability that moves a card can go on
//     about it, and so can what was paid for with it.
//
// Comparing or changing Z anywhere else is a mistake waiting to happen.

func (g *Game) ref(id int) Ref { return Ref{K: "c", I: id, Z: g.S.Cards[id].Z} }

// next is the object that a card becomes when it moves, and before the one it was.
func (r Ref) next() Ref   { r.Z++; return r }
func (r Ref) before() Ref { r.Z--; return r }

// same reports whether the card is still the object that r names.
func (g *Game) same(r Ref) bool { return r.K == "c" && g.S.Cards[r.I].Z == r.Z }

// moved reports whether the card has changed zones once since.
func (g *Game) moved(r Ref) bool { return r.K == "c" && g.S.Cards[r.I].Z == r.Z+1 }

// became is the card where it is now, if it got there with one move and it is one
// of these zones; otherwise it is r itself.
func (g *Game) became(r Ref, in ...Zone) Ref {
	if g.moved(r) && slices.Contains(in, g.S.Cards[r.I].Zone) {
		return r.next()
	}
	return r
}

func (g *Game) onField(r Ref) bool {
	c := &g.S.Cards[r.I]
	return r.K == "c" && c.Zone == Battlefield && c.Z == r.Z
}

// lastOf is what a card was like when it left the battlefield, if r refers to it as it was there.
func (g *Game) lastOf(r Ref) *Last {
	if r.K != "c" || g.same(r) {
		return nil
	}
	if c := &g.S.Cards[r.I]; c.Last != nil && c.Last.Z == r.Z {
		return c.Last
	}
	return nil
}

// attachedTo is what a card is attached to, or was when it left.
func (g *Game) attachedTo(r Ref) *Ref {
	if l := g.lastOf(r); l != nil {
		return l.Att
	}
	return g.S.Cards[r.I].Att
}

// asTheyWere makes references to what a trigger is about mean the permanents
// that left the battlefield, if they did, and not the cards that they are now.
func (g *Game) asTheyWere(rc *rctx, rs []Ref) []Ref {
	if rc.it == nil || rc.it.Trig == nil || rc.it.Trig.From != Battlefield {
		return rs
	}
	rs = slices.Clone(rs)
	for i, r := range rs {
		if was := r.before(); g.lastOf(was) != nil {
			rs[i] = was
		}
	}
	return rs
}

// asPermanent is the permanent that a card was, if r is the card that it became when it left.
func (g *Game) asPermanent(r Ref) Ref {
	if c := &g.S.Cards[r.I]; c.Last != nil && g.same(r) && c.Zone != Battlefield {
		r.Z = c.Last.Z
	}
	return r
}

// returned reports whether a target was put onto the battlefield by an earlier
// part of what is resolving, which can go on about it.
func (g *Game) returned(rc *rctx, r Ref) bool {
	return g.S.Cards[r.I].Zone == Battlefield && g.carried(rc, r)
}

// carried is the same for any zone.
func (g *Game) carried(rc *rctx, r Ref) bool {
	c := &g.S.Cards[r.I]
	if rc.it == nil || !g.moved(r) {
		return false
	}
	for _, x := range rc.it.Parts[:min(rc.part, len(rc.it.Parts))] {
		if a := g.rcDef(rc).Ability(x.Key); a != nil && a.API == "ChangeZone" && zoneNames[a.P["Destination"]] == c.Zone && (slices.Contains(x.Targets, r) || a.P["Defined"] == "Self" && r == rc.src || strings.HasPrefix(a.P["Defined"], "DelayTriggerRemembered") && slices.Contains(rc.it.Own, r)) {
			return true
		}
	}
	return false
}

// followed is r, or what it became if that was done by an earlier part of what is
// resolving, or to pay for it.
func (g *Game) followed(rc *rctx, r Ref) Ref {
	if g.moved(r) && (g.carried(rc, r) || r == rc.src && rc.it != nil && slices.Contains(rc.it.Paid, r)) {
		return r.next()
	}
	return r
}
