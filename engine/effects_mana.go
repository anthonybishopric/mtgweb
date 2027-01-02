package engine

import (
	"slices"
	"strings"
)

// Effects about mana.

func init() {
	api("DrainMana", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.S.Players[p].Pool, g.S.Players[p].Held = [6]int{}, nil
		}
	})
	api("Mana", "Produced:produced Amount,Each:num Chooser:who RestrictValid:restrict AddsNoCounter:text CombatMana PersistentMana TriggersWhenSpent:trigs AddsCounters:plus AddsKeywords:kw AddsKeywordsValid:restrict AddsKeywordsUntil:UntilEOT", func(g *Game, rc *rctx, a *Ability) {
		// Only spells such as Dark Ritual and triggers come here; permanents' mana
		// abilities are used by the payer without the stack.
		n := g.amount(rc, a.P.or("Amount", a.P.or("Each", "1")))
		for _, p := range g.players(rc, a, "You") {
			had := g.S.Players[p].Pool
			if v, ok := a.P["Chooser"]; ok { // another player says which color
				for _, r := range g.defined(rc, v) {
					g.addUnits(p, rc.src, g.sameColor(r.I, rc.src, slices.Repeat([]uint8{AnyColor}, max(0, n))))
				}
				continue
			}
			g.addMana(p, rc.src, a, n)
			if a.P.is("PersistentMana") || a.P.is("CombatMana") {
				for i, n := range g.S.Players[p].Pool {
					g.S.Players[p].Keep[i] += n - had[i]
					if a.P.is("CombatMana") {
						g.S.Players[p].Fight[i] += n - had[i]
					}
				}
			}
		}
	})
	api("ManaReflected", "ColorOrType:Color|Type Valid:text ReflectProperty:Is|Produce|Produced Produced:Combo Amount:num RestrictValid:restrict", func(g *Game, rc *rctx, a *Ability) {
		units := g.makes(rc, a)
		for _, p := range g.players(rc, a, "You") {
			if oneColor(a, nil, units) {
				units = g.sameColor(p, rc.src, units)
			}
			g.addUnits(p, rc.src, units)
		}
	})
	api("ReplaceMana", "ReplaceType:text ReplaceMana:text ReplaceColor:text ReplaceAmount:num ReplaceOnly:text", noEffect) // see produced
	effects["ReplaceMana"].spec["ReplaceType"] = "W|U|B|R|G|C|Red|Black|Any"
	effects["ReplaceMana"].spec["ReplaceMana"] = "W|U|B|R|G|C|Any"
	effects["ReplaceMana"].spec["ReplaceColor"] = "W|U|B|R|G|C|Any"
	effects["ReplaceMana"].spec["ReplaceOnly"] = "W|U|B|R|G|C"
}

func (g *Game) addMana(p int, src Ref, a *Ability, n int) {
	u, _ := parseProduced(a.P["Produced"])
	if v := a.P["Produced"]; strings.Contains(v, "Chosen") || v == colorIdentity || v == doubled || v == notedMana || strings.HasPrefix(v, eachColor) {
		u = g.makes(&rctx{src: src, you: p, def: a.Def}, a.cloneWith("Amount", ""))
	}
	if a.P["Produced"] == doubled {
		n = 1
	}
	if a.P["Produced"] == anyDifferent {
		for left := AnyColor; n > 0 && left != 0; n-- {
			c := g.chooseColor(p, src, left)
			left &^= c
			had := g.S.Players[p].Pool
			g.addUnits(p, src, slices.Repeat([]uint8{c}, max(1, g.amount(&rctx{src: src, you: p, def: a.Def}, a.P.or("Each", "1")))))
			g.setAside(p, had, src, a)
		}
		return
	}
	if u = slices.Repeat(u, max(0, n)); (a.P["Produced"] == "Any" || a.P.has("Each")) && oneColor(a, nil, u) {
		u = g.sameColor(p, src, u)
	}
	had := g.S.Players[p].Pool
	g.addUnits(p, src, u)
	g.setAside(p, had, src, a)
}

// produced applies what changes the mana a permanent makes when tapped.
func (g *Game) produced(p, id int, a *Ability, units []uint8) []uint8 {
	if len(units) == 0 {
		return units
	}
	e := Event{Mode: "ProduceMana", Card: refp(g.ref(id)), Player: p, N: len(units)}
	for _, r := range g.replacements(&e, map[string]bool{}) {
		if r.Body == nil || r.Body.API != "ReplaceMana" {
			continue
		}
		units = slices.Clone(units)
		b := r.Body.P
		to := b.or("ReplaceType", b.or("ReplaceMana", b["ReplaceColor"]))
		if to != "" {
			c := AnyColor
			if i := strings.Index(manaLetters, to); i >= 0 && to != "Any" {
				c = 1 << i
			}
			for i := range units {
				if only := b["ReplaceOnly"]; only == "" || units[i]&(1<<strings.Index(manaLetters, only)) != 0 {
					units[i] = uint8(c)
				}
			}
		}
		if v, ok := b["ReplaceAmount"]; ok {
			n := g.amount(&r.rc, v)
			var more []uint8
			for range max(0, n) {
				more = append(more, units...)
			}
			units = more
		}
		if b.has("ReplaceMana") && len(units) > 1 { // that much instead of any other amount
			units = units[:1]
		}
	}
	return units
}
