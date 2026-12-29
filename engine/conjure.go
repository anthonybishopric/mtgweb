package engine

import (
	"slices"
	"strings"
)

// This file makes cards that were not in the game when it began, and changes
// who decides things: whom creatures attack and who plays somebody's turn.

func init() {
	api("MakeCard", "Conjure RememberMade Name:text Zone:zone", func(g *Game, rc *rctx, a *Ability) {
		name := a.P["Name"]
		if name == "ChosenName" {
			name = g.notes(rc.src).Name
		}
		if g.DB.Get(name) == unknownCard {
			return
		}
		for _, p := range g.players(rc, a, "You") {
			id := g.newToken(name, p, NoZone)
			g.S.Cards[id].Token = false
			if z := zoneNames[a.P.or("Zone", "Hand")]; z == Battlefield {
				g.enter(id, p, enterOpts{})
			} else {
				g.put(id, z, false)
			}
			if a.P.is("RememberMade") {
				g.remember(rc, g.ref(id))
			}
		}
	})
	api("ChangeCombatants", "Attacking:whoflag", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Targeted") {
			i := g.attackIndex(id)
			if i < 0 {
				continue
			}
			ctrl := g.S.Cards[id].Ctrl
			var can []Ref
			if v := a.P["Attacking"]; v == "True" {
				can = playerRefs(g.S.Foes(ctrl))
				for _, x := range g.S.Field {
					if walker := g.Chars(x).Is("Planeswalker"); g.S.Cards[x].Ctrl != ctrl && walker || g.Chars(x).Is("Siege") && g.protector(x) != ctrl {
						can = append(can, g.ref(x))
					}
				}
			} else {
				for _, p := range g.S.Foes(ctrl) {
					if slices.Contains(g.defined(rc, v), PlayerRef(p)) {
						can = append(can, PlayerRef(p))
					}
				}
			}
			if len(can) > 0 {
				g.S.Attacks[i].Target = g.chooseRef(Decision{Player: rc.you, Why: "target", Prompt: g.name(rc.src.I) + ": what does " + g.name(id) + " attack?", Min: 1, Max: 1, Source: &rc.src}, can)[0]
			}
		}
	})
	api("ControlPlayer", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "Targeted") {
			if p != rc.you {
				g.S.Players[p].Ruler = rc.you + 1
			}
		}
	})
}

// anyCard is the name of a random card out of all there are, or "" if none matches.
func (g *Game) anyCard(rc *rctx, f string) string {
	keys := g.DB.names()
	// The filter needs a card to look at, so one takes each of them on in turn.
	id := g.newToken("", rc.you, NoZone)
	fl := getFilter(f)
	keys = slices.DeleteFunc(keys, func(k string) bool {
		g.S.Cards[id].Def = k
		return !fl.card(g, id, rc)
	})
	g.S.Cards = g.S.Cards[:id]
	g.touch()
	if len(keys) == 0 {
		return ""
	}
	return keys[g.S.rand(len(keys))]
}

// names lists the cards that there are, in order.
func (db *DB) names() []string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return slices.DeleteFunc(sortedKeys(db.Cards), func(k string) bool {
		return strings.HasPrefix(k, "token:") || strings.HasPrefix(k, "kw:") || strings.HasPrefix(k, "facedown") ||
			strings.HasSuffix(k, "//2") || strings.HasSuffix(k, "//f") || db.Cards[k].Raw == ""
	})
}

// Conjures lists the cards that a card names in order to make them.
func (d *CardDef) Conjures() (out []string) {
	for _, f := range []*CardDef{d, d.Alt} {
		if f == nil {
			continue
		}
		for _, a := range f.subs {
			if n := a.P["DefinedName"]; n != "" {
				out = append(out, n)
			}
			if n := a.P["Name"]; a.API == "MakeCard" && n != "ChosenName" {
				out = append(out, n)
			}
		}
	}
	return
}
