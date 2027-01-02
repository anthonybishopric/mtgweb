package engine

import (
	"slices"
	"strings"
)

// This file makes cards that were not in the game when it began, and changes
// who decides things: whom creatures attack and who plays somebody's turn.

func init() {
	api("MakeCard", "Conjure RememberMade AtRandom Name,Names,DefinedName,Spellbook:text Zone:zone Amount,WithCounterNum:num WithCounter:counter", func(g *Game, rc *rctx, a *Ability) {
		zone, n := zoneNames[a.P.or("Zone", "Library")], g.amount(rc, a.P.or("Amount", "1"))
		ps := g.players(rc, a, "You")
		if len(ps) == 0 && a.P.has("ValidTgts") && !a.P.has("DefinedPlayer") && !a.P.has("Defined") {
			ps = []int{rc.you} // the target is what it copies
		}
		for _, p := range ps {
			var names []string
			switch {
			case a.P["Name"] == "ChosenName":
				names = []string{g.notes(rc.src).Name}
			case a.P.has("Name"):
				names = []string{a.P["Name"]}
			case a.P.has("DefinedName"):
				for _, r := range g.defined(rc, a.P["DefinedName"]) {
					if r.K == "c" {
						names = append(names, g.S.Cards[r.I].Def)
					}
				}
			case a.P.has("Names"):
				names = g.book(a.P["Names"])
			default:
				if from := g.book(a.P["Spellbook"]); len(from) > 0 {
					i := 0
					if a.P.is("AtRandom") {
						i = g.S.rand(len(from))
					} else {
						i = g.chooseN(p, "conjure", g.name(rc.src.I)+": choose a card", rc.src, from)
					}
					names = []string{from[i]}
				}
			}
			for _, name := range names {
				for range min(n, maxTokens) {
					g.conjure(rc, a, name, p, zone)
				}
			}
			if zone == Library {
				g.shuffle(p)
			}
		}
	})
	// To draft a card is to choose one of three from a spellbook, which goes to hand.
	api("Draft", "Conjure RememberDrafted Spellbook:text Zone:zone", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			from := g.book(a.P["Spellbook"])
			for i := range min(3, len(from)) {
				j := i + g.S.rand(len(from)-i)
				from[i], from[j] = from[j], from[i]
			}
			if from = from[:min(3, len(from))]; len(from) > 0 {
				g.conjure(rc, a, from[g.chooseN(p, "conjure", g.name(rc.src.I)+": draft a card", rc.src, from)], p, zoneNames[a.P.or("Zone", "Hand")])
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

// book is the cards of a spellbook that there are. A semicolon in it is a comma in a name.
func (g *Game) book(list string) []string {
	return slices.DeleteFunc(splitBook(list), func(n string) bool { return g.DB.Get(n) == unknownCard })
}

func splitBook(list string) (out []string) {
	for _, n := range strings.Split(list, ",") {
		if n = strings.TrimSpace(strings.ReplaceAll(n, ";", ",")); n != "" {
			out = append(out, n)
		}
	}
	return
}

// conjure makes a card that was not in the game, but is no token.
func (g *Game) conjure(rc *rctx, a *Ability, name string, p int, z Zone) {
	if g.DB.Get(name) == unknownCard {
		return
	}
	id := g.newToken(name, p, NoZone)
	g.S.Cards[id].Token = false
	var with map[string]int
	if k := a.P["WithCounter"]; k != "" {
		with = map[string]int{k: g.amount(rc, a.P.or("WithCounterNum", "1"))}
	}
	if z == Battlefield {
		g.enter(id, p, enterOpts{counters: with})
	} else {
		g.put(id, z, false)
		for k, n := range with {
			g.addCounters(id, k, n)
		}
	}
	if a.P.is("RememberMade") || a.P.is("RememberDrafted") {
		g.remember(rc, g.ref(id))
	}
}

// ExtraKey is where a card is that only an adventure has, such as what an item puts
// into the command zone. No deck has it, and nobody finds it by chance.
func ExtraKey(name string) string { return "extra:" + name }

// anyCard is the name of a random card out of all there are, or "" if none matches.
func (g *Game) anyCard(rc *rctx, f string) string {
	keys := g.nameable(g.DB.names(), f, rc)
	if len(keys) == 0 {
		return ""
	}
	return keys[g.S.rand(len(keys))]
}

// nameable are those of some cards, by name, that a filter lets through.
func (g *Game) nameable(keys []string, f string, rc *rctx) []string {
	// The filter needs a card to look at, so one takes each of them on in turn.
	id := g.newToken("", rc.you, NoZone)
	fl := getFilter(f)
	keys = slices.DeleteFunc(keys, func(k string) bool {
		if !g.DB.Has(k) {
			return true
		}
		g.S.Cards[id].Def = k
		delete(g.sized, id) // what it was before, such as a creature with */*, says nothing
		delete(g.off, id)
		return !fl.card(g, id, rc)
	})
	g.S.Cards = g.S.Cards[:id]
	g.touch()
	return keys
}

// names lists the cards that there are, in order.
func (db *DB) names() []string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return slices.DeleteFunc(sortedKeys(db.Cards), func(k string) bool {
		return strings.HasPrefix(k, "token:") || strings.HasPrefix(k, "kw:") || strings.HasPrefix(k, "facedown") || strings.HasPrefix(k, ExtraKey("")) ||
			strings.HasSuffix(k, "//2") || strings.HasSuffix(k, fused) || strings.HasSuffix(k, cleft) || strings.HasSuffix(k, small) || strings.HasSuffix(k, mergedEnd) || strings.Contains(k, splicedOn) || db.Cards[k].Raw == ""
	})
}

// Books lists the cards that a card makes by name, in groups of which one must exist for it to work.
func (d *CardDef) Books() (out [][]string) {
	for _, a := range d.subs {
		if n := a.P["Name"]; a.API == "MakeCard" && n != "" && n != "ChosenName" {
			out = append(out, []string{n})
		}
		if n := a.P["ChooseFromList"]; n != "" && a.API == "NameCard" && a.P.is("AtRandom") {
			out = append(out, names(n))
		}
		for _, k := range []string{"Names", "Spellbook"} {
			if l := splitBook(a.P[k]); len(l) > 0 && (a.API == "MakeCard" || a.API == "Draft") {
				out = append(out, l)
			}
		}
	}
	return
}

// Conjures lists the cards that a card names in order to make them.
func (d *CardDef) Conjures() (out []string) {
	for _, f := range []*CardDef{d, d.Alt} {
		if f == nil {
			continue
		}
		for _, a := range f.subs {
			made := a.API == "MakeCard" || a.API == "Draft"
			if n := a.P["DefinedName"]; n != "" && !made {
				out = append(out, n)
			}
			if made {
				if n := a.P["Name"]; n != "" && n != "ChosenName" {
					out = append(out, n)
				}
				out = append(append(out, splitBook(a.P["Spellbook"])...), splitBook(a.P["Names"])...)
			}
			if a.API == "NameCard" {
				out = append(out, names(a.P["ChooseFromList"])...)
			}
		}
	}
	return
}
