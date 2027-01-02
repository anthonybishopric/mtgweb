package engine

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Effects about choices that are remembered, votes, coins and dice.

func init() {
	api("ChooseEvenOdd", "", func(g *Game, rc *rctx, a *Ability) {
		g.note(rc.src).Name = []string{"Even", "Odd"}[g.chooseN(rc.you, "mode", g.name(rc.src.I)+": choose odd or even", rc.src, []string{"Even", "Odd"})]
	})
	// The planar die is for games with planes, which these are not.
	api("RollPlanarDice", "", func(*Game, *rctx, *Ability) {})
	api("ChooseCard", "Choices:valid ChoiceZone:zone Amount,MinAmount:num Mandatory ChoiceTitle,ChoiceDesc:text RememberChosen ImprintChosen AtRandom DefinedCards:who Optional:optional Reveal ControlledByPlayer:Chooser|Left|Remembered StartingWith:You|Opponent ChoiceTitleAppend:text WithTotalPower:num EachDifferentPower ChooseEach:text Secretly ForgetChosen ForgetOtherRemembered WithDifferentPowers", (*Game).chooseCard)
	api("ChoosePlayer", "Secretly Choices:valid ChoiceTitle:text Random RememberChosen ChooseSubAbility,CantChooseSubAbility:sub", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			var can []Ref
			for _, x := range append(g.S.Foes(p), p) {
				if getFilter(a.P.or("Choices", "Player")).player(g, x, rc) {
					can = append(can, PlayerRef(x))
				}
			}
			if len(can) == 0 {
				if v, ok := a.P["CantChooseSubAbility"]; ok {
					g.runSub(rc, "V:"+v)
				}
				continue
			}
			r := can[0]
			if a.P.is("Random") {
				r = can[g.S.rand(len(can))]
			} else {
				r = g.chooseRef(Decision{Player: p, Why: "player", Prompt: g.name(rc.src.I) + ": choose a player", Min: 1, Max: 1, Source: &rc.src}, can)[0]
			}
			g.note(rc.src).Player = r.I + 1
			if a.P.is("RememberChosen") {
				g.remember(rc, r)
			}
			if v, ok := a.P["ChooseSubAbility"]; ok {
				g.runSub(rc, "V:"+v)
			}
		}
	})
	api("ChooseColor", "Exclude:colors TwoColors,OrColors Random", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			left := AnyColor &^ parseColors(a.P["Exclude"])
			if a.P.is("Random") {
				for left != 0 {
					if c := uint8(1 << g.S.rand(5)); left&c != 0 {
						g.note(rc.src).Color = c
						break
					}
				}
				continue
			}
			c := g.chooseColor(p, rc.src, left)
			if a.P.is("TwoColors") {
				c |= g.chooseColor(p, rc.src, AnyColor&^c)
			}
			for a.P.is("OrColors") && c != AnyColor && g.yes(p, "may", g.name(rc.src.I)+": choose another color?", rc.src, false) {
				c |= g.chooseColor(p, rc.src, AnyColor&^c)
			}
			g.note(rc.src).Color = c
		}
	})
	api("ChooseType", "Type:Creature|Land|Card|Basic_Land|Nonbasic_Land ValidTypes,InvalidTypes:text AtRandom TypesFromDefined:who Note ChooseType2", (*Game).chooseType)
	api("ChooseNumber", `ChooseAnyNumber Min,Max:num ListTitle:text Random Secretly,KeepSecret,RememberChosen,RememberHighest RemoveChoices:Remembered
		Guesser:who GuessWrong,GuessCorrect,ChooseNumberSubAbility,Lowest,NotLowest,Highest,MatchedAbility,UnmatchedAbility:sub`, (*Game).chooseNumber)
	api("AssignGroup", "Choices:subs", func(g *Game, rc *rctx, a *Ability) { // each player is put into one of the groups
		ks := names(a.P["Choices"])
		in := make([][]Ref, len(ks))
		for _, p := range g.players(rc, a, "You") {
			order := seq(len(ks)) // a friend comes first for oneself, and a foe for the others
			if p != rc.you {
				slices.Reverse(order)
			}
			var labels []string
			for _, i := range order {
				labels = append(labels, g.rcDef(rc).subs["V:"+ks[i]].P.or("SpellDescription", ks[i]))
			}
			i := order[g.chooseN(rc.you, "group", g.name(rc.src.I)+": friend or foe? "+g.S.Players[p].Name, rc.src, labels)]
			in[i] = append(in[i], PlayerRef(p))
		}
		for i, k := range ks {
			if len(in[i]) > 0 {
				g.memo(rc, func([]Ref) []Ref { return in[i] })
				g.runSub(rc, "V:"+k)
			}
		}
		g.memo(rc, func([]Ref) []Ref { return nil })
	})
	api("FlipACoin", "WinSubAbility,LoseSubAbility:sub HeadsSubAbility,TailsSubAbility:sub NoCall Amount:num RememberNumber:Wins", (*Game).flipCoin)
	api("FlipCoin", "ForEachPlayer:who Flipper:who RememberResult FlipUntilYouLose WinSubAbility,LoseSubAbility:sub HeadsSubAbility,TailsSubAbility:sub NoCall Amount:num RememberNumber:Wins", (*Game).flipCoin)
	api("RollDice", "SubsForEach,NoteDoubles Sides,Amount:num ResultSubAbilities:ranges ResultSVar,ChosenSVar,OtherSVar:text Modifier:num MaxRollsResults,EvenOddResults,RememberHighestPlayer", (*Game).rollDice)
	api("Vote", "Choices:subs VotePlayer:Player|Other StoreVoteNum VoteTiedAbility,VoteSubAbility:sub RememberVotedObjects EachVote Secretly VoteCard:valid Zone:zone UpTo", (*Game).vote)
	api("NameCard", "ExcludeChosen ValidCards:valid ChooseFromList,SelectPrompt:text AtRandom", (*Game).doNameCard)
	api("ChooseDirection", "", func(g *Game, rc *rctx, a *Ability) {
		g.setVar(rc.src, "direction", g.chooseN(rc.you, "direction", g.name(rc.src.I)+": choose a direction", rc.src, []string{"Left", "Right"}))
	})
}

// chooseCard is the effect ChooseCard.
func (g *Game) chooseCard(rc *rctx, a *Ability) {
	var got []Ref
	who := g.players(rc, a, "You")
	if a.P.has("StartingWith") {
		rs := playerRefs(who)
		g.startWith(rc, a, rs)
		for i, r := range rs {
			who[i] = r.I
		}
	}
	for _, p := range who {
		var can []int
		if d, ok := a.P["DefinedCards"]; ok {
			for _, r := range g.defined(rc, d) {
				if r.K == "c" && getFilter(a.P.or("Choices", "Card")).card(g, r.I, rc) {
					can = append(can, r.I)
				}
			}
		} else {
			for _, z := range strings.Split(a.P.or("ChoiceZone", "Battlefield"), ",") {
				can = append(can, g.matching(rc, a.P.or("Choices", "Card"), zoneNames[z])...)
			}
		}
		if a.P.has("ControlledByPlayer") || a.P.has("WithTotalPower") {
			of := []Ref{PlayerRef(p)}
			if a.P["ControlledByPlayer"] == "Remembered" {
				of = g.defined(rc, "RememberedPlayer")
			}
			can = slices.DeleteFunc(can, func(id int) bool { return !slices.Contains(of, PlayerRef(g.S.Cards[id].Ctrl)) })
		}
		if v, ok := a.P["WithTotalPower"]; ok {
			most := g.amount(rc, v)
			can = slices.DeleteFunc(can, func(id int) bool { return !g.Chars(id).Is("Creature") })
			got = append(got, g.refs(g.chooseSome(p, can, len(can), g.name(rc.src.I)+": choose creatures with total power "+strconv.Itoa(most)+" or less", func(so []int, id int) bool {
				sum := g.Chars(id).P
				for _, x := range so {
					sum += g.Chars(x).P
				}
				return sum <= most
			}))...)
			continue
		}
		if a.P.is("EachDifferentPower") { // one of each
			for len(can) > 0 {
				of := slices.DeleteFunc(slices.Clone(can), func(id int) bool { return g.Chars(id).P != g.Chars(can[0]).P })
				got = append(got, g.refs(g.chooseCards(p, of, 1, 1, "card", g.name(rc.src.I)+": choose one with power "+strconv.Itoa(g.Chars(can[0]).P), false))...)
				can = slices.DeleteFunc(can, func(id int) bool { return slices.Contains(of, id) })
			}
			continue
		}
		if v, ok := a.P["ChooseEach"]; ok {
			var each []int
			for _, t := range splitKW(v) {
				var of []int
				for _, id := range can {
					if getFilter(t).card(g, id, rc) && !slices.Contains(each, id) {
						of = append(of, id)
					}
				}
				each = append(each, g.chooseCards(p, of, min(1, len(of)), 1, "card", g.name(rc.src.I)+": choose "+t, false)...)
			}
			got = append(got, g.refs(each)...)
			continue
		}
		n := min(g.amount(rc, a.P.or("Amount", "1")), len(can))
		lo := 0
		if v, ok := a.P["MinAmount"]; ok {
			lo = min(g.amount(rc, v), n)
		} else if a.P.is("Mandatory") {
			lo = n
		}
		if n <= 0 {
			continue
		} else if a.P.is("AtRandom") {
			can = g.random(can, n)
		} else if a.P.is("WithDifferentPowers") {
			var one []int
			for len(one) < n {
				more := g.chooseCards(p, can, 0, 1, "card", g.name(rc.src.I)+": choose creatures with different powers, one at a time", false)
				if len(more) == 0 {
					break
				}
				one = append(one, more[0])
				can = slices.DeleteFunc(slices.Clone(can), func(id int) bool { return g.Chars(id).P == g.Chars(more[0]).P })
			}
			can = one
		} else {
			what := "choose a card"
			if t := g.notes(rc.src).Type; t != "" && strings.Contains(a.P["Choices"], "ChosenType") {
				what += " (" + t + ")"
			}
			can = g.chooseCards(p, can, lo, n, "card", g.name(rc.src.I)+": "+g.called(a.P.or("ChoiceTitle", what), rc.src.I), false)
		}
		got = append(got, g.refs(can)...)
	}
	g.note(rc.src).Cards = got
	if a.P.is("RememberChosen") {
		g.remember(rc, got...)
	}
	if a.P.is("ForgetOtherRemembered") { // but for those chosen
		g.memo(rc, func(m []Ref) []Ref {
			return slices.DeleteFunc(m, func(r Ref) bool { return !slices.Contains(got, r) })
		})
	}
	if a.P.is("ForgetChosen") {
		g.memo(rc, func(m []Ref) []Ref {
			return slices.DeleteFunc(m, func(r Ref) bool { return slices.Contains(got, r) })
		})
	}
	if a.P.is("ImprintChosen") {
		g.imprint(rc, got...)
	}
}

// chooseType is the effect ChooseType.
func (g *Game) chooseType(rc *rctx, a *Ability) {
	for _, p := range g.players(rc, a, "You") {
		opts := basicTypes
		if v := a.P["ValidTypes"]; v != "" {
			opts = names(v)
		} else if a.P["Type"] == "Creature" {
			opts = g.creatureTypes(p)
		} else if a.P["Type"] == "Card" {
			opts = cardTypes[:len(cardTypes)-1]
		} else if a.P["Type"] == "Nonbasic_Land" {
			opts = []string{"Cave", "Desert", "Gate", "Lair", "Locus", "Sphere", "Town"}
		} else if a.P["Type"] == "Land" {
			opts = append(slices.Clone(basicTypes), "Cave", "Desert", "Gate", "Lair", "Locus", "Mine", "Power-Plant", "Sphere", "Tower", "Town", "Urza's")
		}
		if v, ok := a.P["TypesFromDefined"]; ok {
			var of []string
			for _, r := range g.defined(rc, v) {
				if r = g.asCard(r); r.K == "c" {
					ch := g.charsLast(r)
					if of = append(of, slices.DeleteFunc(slices.Clone(ch.Types), func(t string) bool { return !creatureType(t) })...); ch.Has(Changeling) {
						of = opts
					}
				}
			}
			opts = of
		}
		if a.P.is("Note") { // only what has not been noted yet
			had := g.notes(rc.src).Vars
			opts = slices.DeleteFunc(slices.Clone(opts), func(t string) bool { return had["noted:"+t] > 0 })
			if len(opts) > 0 {
				g.setVar(rc.src, "noted:"+opts[g.chooseN(p, "type", g.name(rc.src.I)+": note a type", rc.src, opts)], 1)
			}
			continue
		}
		bad := names(a.P["InvalidTypes"])
		opts = slices.DeleteFunc(slices.Clone(opts), func(t string) bool { return slices.Contains(bad, t) })
		if a.P.is("AtRandom") {
			g.note(rc.src).Type = opts[g.S.rand(len(opts))]
			continue
		}
		t := opts[g.chooseN(p, "type", g.name(rc.src.I)+": choose a type", rc.src, opts)]
		if a.P.is("ChooseType2") {
			g.note(rc.src).Type2 = t
		} else {
			g.note(rc.src).Type = t
		}
	}
}

// chooseNumber is the effect ChooseNumber.
func (g *Game) chooseNumber(rc *rctx, a *Ability) {
	lo, hi := g.amount(rc, a.P.or("Min", "0")), g.amount(rc, a.P.or("Max", "20"))
	if a.P.is("Random") {
		g.note(rc.src).N = lo + g.S.rand(max(1, hi-lo+1))
		return
	}
	said := map[int]int{}
	who := g.players(rc, a, "You")
	for _, p := range who {
		var opts []string
		for n := lo; n <= hi && n < lo+60; n++ {
			if !a.P.has("RemoveChoices") || g.notes(rc.src).Vars["said:"+strconv.Itoa(n)] == 0 {
				opts = append(opts, strconv.Itoa(n))
			}
		}
		if len(opts) == 0 {
			continue
		}
		pick := func(p int, ask string) int {
			n, _ := strconv.Atoi(opts[g.chooseN(p, "number", g.name(rc.src.I)+": "+ask, rc.src, opts)])
			return n
		}
		n := pick(p, a.P.or("ListTitle", "choose a number"))
		said[p] = n
		if v, ok := a.P["Guesser"]; ok {
			can := slices.Clone(g.defined(rc, v))
			if len(can) == 0 {
				continue
			}
			q := can[0]
			if len(can) > 1 {
				var labels []string
				for _, r := range can {
					labels = append(labels, g.refName(r))
				}
				q = can[g.chooseN(p, "player", g.name(rc.src.I)+": who guesses?", rc.src, labels)]
			}
			m := pick(q.I, "which number was chosen?")
			if a.P.is("RememberChosen") {
				g.setVar(rc.src, "said:"+strconv.Itoa(n), 1)
			}
			g.note(rc.src).N = m
			g.memo(rc, func([]Ref) []Ref { return []Ref{q} })
			g.runSub(rc, "V:"+a.P[ternary(m == n, "GuessCorrect", "GuessWrong")])
			g.memo(rc, func([]Ref) []Ref { return nil })
			return
		}
		if a.P.is("KeepSecret") {
			g.note(rc.src).Hush = p + 1
		}
		if !a.P.is("Secretly") || a.P.is("KeepSecret") {
			g.note(rc.src).N = n
		}
	}
	if !a.P.is("Secretly") || a.P.is("KeepSecret") || len(said) == 0 {
		return
	}
	least, most := said[who[0]], said[who[0]]
	for _, n := range said {
		least, most = min(least, n), max(most, n)
	}
	each := func(key string, fits func(int) bool) {
		if !a.P.has(key) {
			return
		}
		for _, p := range who {
			if fits(said[p]) {
				g.memo(rc, func([]Ref) []Ref { return []Ref{PlayerRef(p)} })
				g.note(rc.src).N = said[p]
				g.runSub(rc, "V:"+a.P[key])
				g.memo(rc, func([]Ref) []Ref { return nil })
			}
		}
	}
	each("ChooseNumberSubAbility", func(int) bool { return true })
	each("Lowest", func(n int) bool { return n == least })
	each("NotLowest", func(n int) bool { return n != least })
	each("Highest", func(n int) bool { return n == most })
	if a.P.is("RememberHighest") {
		for _, p := range who {
			if said[p] == most {
				g.remember(rc, PlayerRef(p))
			}
		}
	}
	if k := ternary(least == most, "MatchedAbility", "UnmatchedAbility"); a.P.has(k) {
		g.runSub(rc, "V:"+a.P[k])
	}
}

// doNameCard is the effect NameCard.
func (g *Game) doNameCard(rc *rctx, a *Ability) {
	if a.P.is("AtRandom") {
		if l := slices.DeleteFunc(names(a.P["ChooseFromList"]), func(k string) bool { return !g.DB.Has(k) }); len(l) > 0 {
			g.note(rc.src).Name = l[g.S.rand(len(l))]
			return
		}
		g.note(rc.src).Name = g.anyCard(rc, a.P.or("ValidCards", "Card"))
		return
	}
	for _, p := range g.players(rc, a, "You") {
		opts := names(a.P["ChooseFromList"])
		if a.P.is("ExcludeChosen") {
			if opts = slices.DeleteFunc(slices.Clone(opts), func(n string) bool { return g.notes(rc.src).Vars["named:"+n] > 0 }); len(opts) == 0 {
				g.note(rc.src).Name = ""
				continue
			}
		}
		name := ""
		if len(opts) == 0 {
			name = g.nameCard(p, a.P.or("ValidCards", "Card"), rc)
		} else {
			name = opts[g.chooseN(p, "name", g.name(rc.src.I)+": name a card", rc.src, opts)]
		}
		if name != "" {
			g.event(Event{Mode: "Named", Card: refp(rc.src), Player: p, Text: name})
			if was := g.notes(rc.src).Name; a.P["Defined"] == "ChosenPlayer" && was != "" && was != name { // one each
				name = was + "\n" + name
			}
			g.note(rc.src).Name = name
			if a.P.is("ExcludeChosen") {
				g.setVar(rc.src, "named:"+name, 1)
			}
		}
	}
}

func (g *Game) flipCoin(rc *rctx, a *Ability) {
	if v, ok := a.P["ForEachPlayer"]; ok {
		for _, r := range g.defined(rc, v) {
			g.memo(rc, func([]Ref) []Ref { return []Ref{r} })
			g.flipCoin(rc, a.cloneWith("ForEachPlayer", ""))
		}
		g.memo(rc, func([]Ref) []Ref { return nil })
		return
	}
	if v, ok := a.P["Flipper"]; ok { // somebody else does, whose abilities about that count
		for _, r := range g.defined(rc, v) {
			if x := *rc; r.K == "p" {
				x.you = r.I
				win := g.flip(&x)
				if a.P.is("RememberResult") {
					g.setVar(rc.src, "tails:"+strconv.Itoa(r.I), ternary(win, 0, 1))
				}
				if k := ternary(win, a.P.or("WinSubAbility", a.P["HeadsSubAbility"]), a.P.or("LoseSubAbility", a.P["TailsSubAbility"])); k != "" {
					g.runSub(rc, "V:"+k)
				}
			}
		}
		return
	}
	if v, ok := a.P["Amount"]; ok && a.P.has("RememberNumber") { // all of them, and then what follows from how many
		n, wins := min(100, g.amount(rc, v)), 0
		for range n {
			wins += ternary(g.flip(rc), 1, 0)
		}
		g.setVar(rc.src, "RememberedNumber", wins)
		g.setVar(rc.src, "Wins", wins)
		g.setVar(rc.src, "Losses", n-wins)
		if k := a.P["WinSubAbility"]; wins > 0 && k != "" {
			g.runSub(rc, "V:"+k)
		}
		if k := a.P["LoseSubAbility"]; wins < n && k != "" {
			g.runSub(rc, "V:"+k)
		}
		return
	} else if ok {
		for range min(100, g.amount(rc, v)) {
			g.flipCoin(rc, a.cloneWith("Amount", ""))
		}
		return
	}
	if a.P.is("FlipUntilYouLose") {
		n := 0
		for n < 100 && g.flip(rc) {
			n++
		}
		if k := a.P["WinSubAbility"]; n > 0 && k != "" {
			g.setVar(rc.src, "Wins", n)
			g.runSub(rc, "V:"+k)
		}
		return
	}
	win := g.flip(rc)
	k := ternary(win, a.P.or("WinSubAbility", a.P["HeadsSubAbility"]), a.P.or("LoseSubAbility", a.P["TailsSubAbility"]))
	if k != "" {
		g.runSub(rc, "V:"+k)
	}
}

// flip flips one coin.
// itemID is what is resolving, by which several things it does together are known.
func itemID(rc *rctx) int {
	if rc.it == nil {
		return 0
	}
	return rc.it.ID
}

func (g *Game) flip(rc *rctx) bool {
	win := g.S.rand(2) == 0
	g.eachStatic("FlipCoinDoubler", func(l *live) { // the better one of two counts
		if g.about(l, "ValidPlayer", PlayerRef(rc.you)) {
			win = g.S.rand(2) == 0 || win
		}
	})
	g.eachStatic("FlipCoinMod", func(l *live) {
		if g.about(l, "ValidPlayer", PlayerRef(rc.you)) && g.past("FlippedCoin", func(e *Event) bool { return e.Player == rc.you && (rc.it == nil || e.Item != rc.it.ID) }) == 0 {
			win = l.P.is("Result")
		}
	})
	g.event(Event{Mode: "Coin", Player: rc.you, N: ternary(win, 1, 0), Text: ternary(win, "won", "lost")})
	g.trigger(Event{Mode: "FlippedCoin", Player: rc.you, Item: itemID(rc), Text: ternary(win, "Win", "Lose")})
	return win
}

func (g *Game) chooseColor(p int, src Ref, among uint8) uint8 {
	var opts []string
	var bits []uint8
	for i, n := range colorList {
		if among&(1<<i) != 0 {
			opts, bits = append(opts, n), append(bits, 1<<i)
		}
	}
	if among&Colorless != 0 {
		opts, bits = append(opts, "colorless"), append(bits, Colorless)
	}
	if len(bits) == 0 {
		return 0
	}
	return bits[g.chooseN(p, "color", g.name(src.I)+": choose a color", src, opts)]
}

// creatureTypes lists the types a player may name: those of their own cards first, what else lies in sight last.
func (g *Game) creatureTypes(p int) []string {
	n := map[string]int{}
	for i := range g.S.Cards {
		if c := &g.S.Cards[i]; c.Owner == p && !c.Token {
			for _, t := range g.DB.Get(c.Def).Types {
				if creatureType(t) {
					n[t]++
				}
			}
		}
	}
	for _, t := range commonTypes {
		n[t] += 0
	}
	out := sortedKeys(n)
	slices.SortStableFunc(out, func(a, b string) int { return n[b] - n[a] })
	for _, id := range slices.Concat(g.zoneCards(Battlefield), g.zoneCards(Graveyard)) {
		types := g.DB.Get(g.S.Cards[id].Def).Types
		if g.S.Cards[id].Zone == Battlefield { // what it is now: nobody is told what lies face down
			types = g.Chars(id).Types
		}
		for _, t := range types {
			if creatureType(t) && !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// eachTypes splits "EACH Island & Swamp", which asks for one card of each kind.
func eachTypes(s string) []string {
	if r, ok := strings.CutPrefix(s, "EACH "); ok {
		return splitKW(r)
	}
	return []string{s}
}

func (g *Game) rollDice(rc *rctx, a *Ability) {
	sides := g.amount(rc, a.P.or("Sides", "6"))
	mod := g.amount(rc, a.P.or("Modifier", "0"))
	n := max(1, g.amount(rc, a.P.or("Amount", "1")))
	if a.P.has("Amount") && g.amount(rc, a.P["Amount"]) <= 0 {
		return
	}
	var best []Ref // who rolled the most
	most := math.MinInt
	for _, p := range g.players(rc, a, "You") {
		sum := 0
		var rolls []int
		e := Event{Mode: "RollDice", Player: p, N: n}
		if !g.replace(&e) {
			continue
		}
		for range min(e.N, 40) {
			rolls = append(rolls, g.S.rand(max(1, sides))+1+mod)
		}
		for range min(e.Item, len(rolls)-1) { // as if it had not been rolled
			i := slices.Index(rolls, slices.Min(rolls))
			rolls = slices.Delete(rolls, i, i+1)
		}
		even, top := 0, 0
		for _, r := range rolls {
			sum += r
			even += ternary(r%2 == 0, 1, 0)
			top += ternary(r == sides, 1, 0)
			g.fire(Event{Mode: "RolledDie", Player: p, N: r, Item: sides, Text: strconv.Itoa(r - mod)})
		}
		if a.P.is("NoteDoubles") {
			g.setVar(rc.src, "Doubles", ternary(len(rolls) > 1 && slices.Min(rolls) == slices.Max(rolls), 1, 0))
		}
		g.trigger(Event{Mode: "RolledDieOnce", Player: p, N: sum, Item: sides})
		if v := a.P["ChosenSVar"]; v != "" && len(rolls) == 2 {
			i := g.chooseN(p, "number", g.name(rc.src.I)+": choose a result", rc.src, []string{strconv.Itoa(rolls[0]), strconv.Itoa(rolls[1])})
			g.setVar(rc.src, v, rolls[i])
			g.setVar(rc.src, a.P.or("OtherSVar", "Other"), rolls[1-i])
		}
		if v := a.P["ResultSVar"]; v != "" {
			g.setVar(rc.src, v, sum)
		}
		if a.P.is("EvenOddResults") {
			g.setVar(rc.src, "EvenResults", even)
			g.setVar(rc.src, "OddResults", len(rolls)-even)
		}
		if a.P.is("MaxRollsResults") {
			g.setVar(rc.src, "MaxRolls", top)
		}
		if sum > most {
			best, most = nil, sum
		}
		if sum == most {
			best = append(best, PlayerRef(p))
		}
		for _, r := range rolls {
			if k := inRange(a.P["ResultSubAbilities"], r); k != "" {
				g.runSub(rc, "V:"+k)
			}
		}
	}
	if a.P.is("RememberHighestPlayer") {
		g.remember(rc, best...)
	}
}

// inRange finds the effect for a number in "1-9:Low,10-20:High,Else:Other".
func inRange(s string, n int) string {
	for _, w := range strings.Split(s, ",") {
		r, k, _ := strings.Cut(strings.TrimSpace(w), ":")
		lo, hi, ok := strings.Cut(r, "-")
		a, err := strconv.Atoi(lo)
		b := a
		if ok {
			b, _ = strconv.Atoi(hi)
		}
		if r == "Else" || err == nil && n >= a && n <= b {
			return k
		}
	}
	return ""
}

func (g *Game) vote(rc *rctx, a *Ability) {
	if a.P.has("VoteCard") {
		g.voteCard(rc, a)
		return
	}
	if a.P.has("VotePlayer") {
		g.votePlayer(rc, a)
		return
	}
	keys := names(a.P["Choices"])
	var labels []string
	for _, k := range keys {
		labels = append(labels, a.Def.Ability("V:"+k).P.or("SpellDescription", k))
	}
	var chose []string // who voted for what
	count, by := make([]int, len(keys)), make([][]Ref, len(keys))
	order := g.S.Around(rc.you)
	ps := g.players(rc, a, "Player")
	for _, p := range order {
		if slices.Contains(ps, p) {
			for k := range 1 + g.mustVote(p) + g.moreVotes(p) {
				opts := labels
				if k > g.mustVote(p) {
					opts = append(slices.Clone(labels), "Do not vote again")
				}
				i := g.chooseN(p, "vote", g.name(rc.src.I)+": vote", rc.src, opts)
				if i == len(labels) {
					break
				}
				count[i]++
				chose = append(chose, fmt.Sprint(p, ":", i))
				by[i] = append(by[i], PlayerRef(p))
				g.event(Event{Mode: "Voted", Player: p, Text: labels[i]})
			}
		}
	}
	g.trigger(Event{Mode: "Vote", Player: rc.you, Text: strings.Join(chose, " ")})
	if a.P.is("EachVote") { // once for each vote, about who cast it
		for i, k := range keys {
			for _, r := range by[i] {
				g.remember(rc, r)
				g.runSub(rc, "V:"+k)
				g.memo(rc, func(m []Ref) []Ref { return slices.DeleteFunc(slices.Clone(m), func(x Ref) bool { return x == r }) })
			}
		}
		return
	}
	if a.P.is("StoreVoteNum") {
		for i, k := range keys {
			if count[i] > 0 {
				g.setVar(rc.src, "VoteNum", count[i])
				g.runSub(rc, "V:"+k)
			}
		}
		return
	}
	best := slices.Max(count)
	var won []int
	for i, n := range count {
		if n == best {
			won = append(won, i)
		}
	}
	if k := a.P["VoteTiedAbility"]; k != "" && len(won) > 1 {
		g.runSub(rc, "V:"+k)
		return
	}
	for _, i := range won {
		g.runSub(rc, "V:"+keys[i])
	}
}

// votedLike is the opponents of a player who voted for something that the player voted for,
// or for something else.
func (g *Game) votedLike(p int, votes string, same bool) (out []Ref) {
	mine := map[string]bool{}
	for _, v := range strings.Fields(votes) {
		if who, what, _ := strings.Cut(v, ":"); who == strconv.Itoa(p) {
			mine[what] = true
		}
	}
	for _, v := range strings.Fields(votes) {
		who, what, _ := strings.Cut(v, ":")
		if q, _ := strconv.Atoi(who); q != p && mine[what] == same && !slices.Contains(out, PlayerRef(q)) {
			out = append(out, PlayerRef(q))
		}
	}
	return
}

// mustVote is how many more votes than one a player has, and moreVotes how many they may cast after those.
func (g *Game) mustVote(p int) int { return g.votesBy(p, "AdditionalVote") }

func (g *Game) moreVotes(p int) int { return g.votesBy(p, "AdditionalOptionalVote") }

func (g *Game) votesBy(p int, k string) (n int) {
	g.eachStatic("Continuous", func(l *live) {
		if v, ok := l.P[k]; ok && g.about(l, "Affected", PlayerRef(p)) {
			n += g.amount(&l.rc, v)
		}
	})
	return
}

// votePlayer has players vote for players. What follows asks for the number of votes of each.
func (g *Game) votePlayer(rc *rctx, a *Ability) {
	ps, votes := g.players(rc, a, "Player"), map[int]int{}
	var said []Event
	var chose []string // who voted for what
	for _, p := range g.S.Around(rc.you) {
		if !slices.Contains(ps, p) {
			continue
		}
		can := playerRefs(g.S.Around(p))
		if a.P["VotePlayer"] == "Other" {
			can = can[1:]
		}
		for k := range 1 + g.mustVote(p) + g.moreVotes(p) {
			for _, r := range g.chooseRef(Decision{Player: p, Why: "vote", Prompt: g.name(rc.src.I) + ": vote for a player", Min: ternary(k > g.mustVote(p), 0, 1), Max: 1, Source: &rc.src}, can) {
				votes[r.I]++
				chose = append(chose, fmt.Sprint(p, ":", r.I))
				e := Event{Mode: "Voted", Player: p, Text: g.S.Players[r.I].Name}
				if said = append(said, e); !a.P.is("Secretly") {
					g.event(e)
				}
			}
		}
	}
	if a.P.is("Secretly") {
		for _, e := range said {
			g.event(e)
		}
	}
	g.trigger(Event{Mode: "Vote", Player: rc.you, Text: strings.Join(chose, " ")})
	for p := range g.S.Players {
		g.setVar(rc.src, votesFor(PlayerRef(p)), votes[p])
	}
}

// voteCard has players vote for a card, and then something happens to those with
// the most votes.
func (g *Game) voteCard(rc *rctx, a *Ability) {
	can := g.matching(rc, a.P["VoteCard"], zoneNames[a.P.or("Zone", "Battlefield")])
	if len(can) == 0 {
		return
	}
	ps, votes := g.players(rc, a, "Player"), map[int]int{}
	var said []Event
	var chose []string // who voted for what
	for _, p := range g.S.Around(rc.you) {
		if !slices.Contains(ps, p) {
			continue
		}
		for k := range 1 + g.mustVote(p) + g.moreVotes(p) {
			for _, id := range g.chooseCards(p, can, ternary(a.P.is("UpTo") || k > g.mustVote(p), 0, 1), 1, "vote", g.name(rc.src.I)+": vote", true) {
				votes[id]++
				chose = append(chose, fmt.Sprint(p, ":", id))
				e := Event{Mode: "Voted", Player: p, Text: g.name(id)}
				if said = append(said, e); !a.P.is("Secretly") {
					g.event(e)
				}
			}
		}
	}
	if a.P.is("Secretly") {
		for _, e := range said {
			g.event(e)
		}
	}
	g.trigger(Event{Mode: "Vote", Player: rc.you, Text: strings.Join(chose, " ")})
	if a.P.is("RememberVotedObjects") { // and what follows is about each of them
		for _, id := range can {
			if n := votes[id]; n > 0 {
				g.setVar(rc.src, votesFor(g.ref(id)), n)
				g.remember(rc, g.ref(id))
			}
		}
		return
	}
	most := 0
	for _, n := range votes {
		most = max(most, n)
	}
	for _, id := range can {
		if most > 0 && votes[id] == most {
			g.remember(rc, g.ref(id))
		}
	}
	g.runSub(rc, "V:"+a.P["VoteSubAbility"])
	g.memo(rc, func([]Ref) []Ref { return nil })
}

// nameCard has a player name a card that matches a filter. The options are only
// those of cardNames, but it can be any card there is.
func (g *Game) nameCard(p int, f string, rc *rctx) string {
	opts := g.cardNames(p, f, rc)
	d := Decision{Player: p, Kind: "choose", Why: "name", Prompt: g.name(rc.src.I) + ": name a card", Min: 1, Max: 1, Source: &rc.src, Any: true, Among: g.inSearch(f, rc)}
	for i, l := range opts {
		d.Options = append(d.Options, Option{Label: l, N: i})
	}
	if len(opts) == 0 && (g.Agent != nil || g.S.Players[p].Out) { // who can only pick
		return ""
	}
	a := g.ask(d)
	if a.Name == "" {
		return opts[a.Picks[0]]
	}
	if !slices.Contains(g.nameable([]string{a.Name}, f, rc), a.Name) {
		panic(undo{fmt.Errorf("%s is no card that can be named here", a.Name)})
	}
	return a.Name
}

// inSearch puts a filter of NameCard as a search. What it does not know it leaves
// out, as the answer is checked anyway.
func (g *Game) inSearch(f string, rc *rctx) string {
	var out []string
	for _, p := range strings.FieldsFunc(f, func(r rune) bool { return r == '.' || r == '+' }) {
		not, n := "", p
		if x, ok := strings.CutPrefix(p, "non"); ok {
			not, n = "-", x
		}
		if x, ok := strings.CutPrefix(p, "cmcEQ"); ok {
			out = append(out, fmt.Sprintf("mv=%d", g.amount(rc, x)))
		} else if n == "Basic" || slices.Contains(cardTypes, n) {
			out = append(out, not+"t:"+strings.ToLower(n))
		}
	}
	return strings.Join(out, " ")
}

// cardNames are the names a player is offered: those of their own cards
// and of every card that everyone can see.
func (g *Game) cardNames(p int, f string, rc *rctx) []string {
	seen := map[string]int{}
	fl := getFilter(f)
	for id := range g.S.Cards {
		c := &g.S.Cards[id]
		open := c.Zone == Battlefield || c.Zone == Graveyard || c.Zone == StackZone || c.Zone == Exile
		if c.Token || c.Down != 0 || c.Owner != p && !open || !fl.card(g, id, rc) {
			continue
		}
		seen[g.DB.Get(c.Def).Name] += ternary(c.Owner == p, 0, 1)
	}
	out := sortedKeys(seen)
	slices.SortStableFunc(out, func(a, b string) int { return seen[b] - seen[a] })
	return out
}

func upTo(n int) (out []string) {
	for i := 0; i <= n; i++ {
		out = append(out, strconv.Itoa(i))
	}
	return
}

// chooseSome has a player choose up to n cards one at a time, each of which has
// to fit with those already chosen.
func (g *Game) chooseSome(p int, ids []int, n int, prompt string, fits func(got []int, id int) bool) (got []int) {
	for len(got) < n {
		left := slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return slices.Contains(got, id) || !fits(got, id) })
		one := g.chooseCards(p, left, 0, 1, "search", prompt, false)
		if len(one) == 0 {
			break
		}
		got = append(got, one...)
	}
	return
}

// within is a limit on the total mana value of the cards for chooseSome.
func (g *Game) within(most int) func(got []int, id int) bool {
	return func(got []int, id int) bool {
		sum := g.CMC(id)
		for _, x := range got {
			sum += g.CMC(x)
		}
		return sum <= most
	}
}
