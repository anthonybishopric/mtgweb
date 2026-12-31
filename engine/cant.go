package engine

import (
	"slices"
	"strings"
)

// Cant is something that a player sees beside their options but cannot choose now.
type Cant struct {
	Label string `json:"label"`
	Why   string `json:"why,omitempty"`
	At    int    `json:"at"` // its place among the options and these, all told
}

// noMode describes the modes that cannot be chosen: those that ok has no index for.
func (g *Game) noMode(it *Item, all, can []*Ability, why string) (out []Cant) {
	for i, m := range all {
		if !slices.Contains(can, m) {
			out = append(out, Cant{modeText(g, it, m), why, i})
		}
	}
	return
}

func modeText(g *Game, it *Item, m *Ability) string {
	price := ""
	if c, ok := m.P["ModeCost"]; ok { // choosing it costs more
		price = "{" + strings.ReplaceAll(c, " ", "}{") + "}: "
	}
	return price + strings.ReplaceAll(m.P.or("SpellDescription", m.API), "CARDNAME", g.name(it.Src.I))
}

// Beside lists what else is on the cards that a player with priority can use, by
// card, for the page to show when it asks what to do with one. If there is only
// one thing to do, and it leaves a chance to think again, there is no need to ask,
// and the card is not in it. One that costs a creature at once is, even if there is
// nothing else to list. It is only for people, as it plays such options out.
func (g *Game) Beside() map[int][]Cant {
	if g.D == nil || g.D.Kind != "priority" {
		return nil
	}
	p := g.D.Player
	can := map[int][]int{} // the options for each card
	for i, o := range g.D.Options {
		if o.Ref != nil && o.Ref.K == "c" {
			can[o.Ref.I] = append(can[o.Ref.I], i)
		}
	}
	out := map[int][]Cant{}
	for id, l := range can {
		var opts []Option
		for _, i := range l {
			opts = append(opts, g.D.Options[i])
		}
		if len(l) == 1 && (opts[0].How == "tap" || opts[0].Act == "untap") {
			continue // which can be undone
		}
		no := g.beside(p, id, opts)
		dear := len(l) == 1 && opts[0].Act == "ability" && g.sacrifices(id, opts[0].Key)
		if len(no) == 0 && !dear {
			continue
		}
		if len(l) == 1 && opts[0].How != "use" {
			f := g.Fork()
			if err := f.Submit(p, Answer{Picks: l}); err != nil || f.D != nil && f.D.Cancel {
				continue
			}
			if dear && !slices.ContainsFunc(g.S.Field, func(x int) bool {
				return g.S.Cards[x].Ctrl == p && g.Chars(x).Is("Creature") && f.S.Cards[x].Z != g.S.Cards[x].Z
			}) && len(no) == 0 {
				continue
			}
		}
		out[id] = append([]Cant{}, no...) // for the page this is not nothing
	}
	return out
}

// sacrifices reports whether something is sacrificed for an ability of a permanent.
func (g *Game) sacrifices(id int, key string) bool {
	return slices.ContainsFunc(g.Abils(g.Chars(id)), func(a *Ability) bool {
		return g.abilityKey(id, a) == key && slices.ContainsFunc(a.Cost.Parts, func(x CostPart) bool { return x.Kind == "Sac" })
	})
}

func (g *Game) beside(p, id int, opts []Option) (out []Cant) {
	z := g.S.Cards[id].Zone
	slow := g.sorceryTime(p)
	at := 0
	if z == Hand || z == CommandZone {
		for _, w := range g.ways(p, id) {
			if w.How != "" {
				continue
			}
			if slices.ContainsFunc(opts, func(o Option) bool { return (o.Act == "cast" || o.Act == "land") && o.Side == w.Side }) {
				at++
				continue
			}
			d := g.face(id, w)
			why := "not now"
			if c, ok := g.castCost(p, id, w); d.Is("Land") {
				if slow {
					why = "no land drop left"
				}
			} else if ok && (slow || g.fast(p, id, w)) {
				if c = g.adjust(p, id, d, nil, c, nil); !g.canPay(p, id, c, &spend{id: id, d: d}) {
					why = "not enough mana"
				} else if d.Spell != nil && !g.targetable(p, id, d.Spell, true) {
					why = "no legal target"
				}
			}
			out = append(out, Cant{g.side(id, w.Side).Name, why, at})
			at++
		}
	} else if z != Battlefield {
		return nil
	}
	var seen []string
	for _, a := range g.Abils(g.Chars(id)) {
		k := g.abilityKey(id, a)
		if !zoneIn(a.P.or("ActivationZone", "Battlefield"), z) || a.P.has("Activator") || slices.Contains(seen, k) {
			continue
		}
		seen = append(seen, k)
		if !isMana(a) && !slices.ContainsFunc(opts, func(o Option) bool { return o.Act == "ability" && o.Key == k }) {
			out = append(out, Cant{g.name(id) + ": " + g.abilityText(id, a), g.whyNot(p, id, a, slow), at})
		}
		at++
	}
	return
}

// whyNot says why an ability cannot be activated.
func (g *Game) whyNot(p, id int, a *Ability, slow bool) string {
	c := &g.S.Cards[id]
	if g.canActivate(p, id, a, slow) {
		cost := g.adjust(p, id, g.def(id), a, a.Cost, nil)
		if !g.canPayParts(p, id, cost) {
			return ternary(a.P.is("Planeswalker"), "not enough loyalty", "you cannot pay its cost")
		} else if !g.canPay(p, id, cost, &spend{id: id, d: g.def(id), a: a}) {
			return "not enough mana"
		}
		return "no legal target"
	}
	k := g.abilityKey(id, a)
	switch {
	case a.P.is("Planeswalker") && c.Used["loyalty"] >= g.loyalties(id):
		return "one was used this turn"
	case (a.P.is("Planeswalker") || a.P.is("SorcerySpeed")) && !slow:
		return "only when you could cast a sorcery"
	case a.Cost.Tap && c.Tapped:
		return "it is tapped"
	case a.Cost.Tap && c.Sick && g.Chars(id).Is("Creature") && !g.Chars(id).Has(Haste):
		return "it came this turn"
	case c.Used["once:"+k] > 0 || c.Used[k] > 0 && a.P.has("ActivationLimit"):
		return "used already"
	}
	return "not now"
}
