package ai

import (
	"strconv"

	"github.com/anthonybishopric/mtgweb/engine"
)

// A planeswalker that can add loyalty keeps what it has: each loyalty is worth the
// same. One that can only spend it, such as a Jace token, is worth what it buys.

const (
	perLoyalty = 20 // where it goes toward something; three are a little less than a card
	spare      = 12 // of what is left over, which still buys a look at the library
	look       = 15 // to surveil or scry one card
)

func ternary[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}

// spender says whether a planeswalker can spend loyalty but not add any, and what
// the cheapest thing costs that does more than look at the library, or 0.
func spender(d *engine.CardDef) (cost int, ok bool) {
	for _, a := range d.Abils {
		if a.P["Planeswalker"] == "" {
			continue
		}
		for _, c := range a.Cost.Parts {
			n, err := strconv.Atoi(c.N)
			switch {
			case c.Kind == "AddCounter" && (err != nil || n > 0):
				return 0, false
			case c.Kind == "SubCounter":
				ok = true
				if err != nil { // X
					n = 1
				}
				if n > 0 && a.API != "Surveil" && a.API != "Scry" && (cost == 0 || n < cost) {
					cost = n
				}
			}
		}
	}
	return cost, ok
}

// loyaltyValue is what the loyalty of such a planeswalker is worth. Each time it
// can use its ability again counts for less, so that it is not only collected.
func loyaltyValue(g *engine.Game, id, cost int) int {
	n, v := g.S.Cards[id].Counters["LOYALTY"], 0
	if cost > 0 {
		for chunk := cost * perLoyalty; n >= cost; n -= cost {
			v += chunk
			chunk = max(chunk*17/20, cost*perLoyalty/2)
		}
	}
	if n > 0 && cost > 0 && empowersSoon(g, g.S.Cards[id].Ctrl) {
		return v + n*perLoyalty // it goes toward the next
	}
	return v + n*spare
}

// empowersSoon says whether a player is known to have something that will add
// loyalty to a Jace.
func empowersSoon(g *engine.Game, p int) bool {
	for _, id := range g.S.Players[p].Hand {
		if g.S.Cards[id].Def != "" && g.Def(id).Does("Empower") {
			return true
		}
	}
	for _, id := range g.S.Field {
		if g.S.Cards[id].Ctrl == p && g.Chars(id).Is("Enchantment") && g.Def(id).Does("Empower") {
			return true
		}
	}
	return false
}

// spends is the ability of an option that spends the loyalty of such a planeswalker.
func spends(g *engine.Game, o engine.Option) *engine.Ability {
	if o.Act != "ability" || o.Ref == nil || o.Ref.K != "c" || !g.Chars(o.Ref.I).Is("Planeswalker") {
		return nil
	}
	if _, ok := spender(g.Def(o.Ref.I)); !ok {
		return nil
	}
	a := g.AbilityOf(o.Ref.I, o.Key)
	if a == nil || a.P["Planeswalker"] == "" {
		return nil
	}
	return a
}
