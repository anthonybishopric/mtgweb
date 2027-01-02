package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Effects about looking at cards, in libraries most of all, and playing them.

func init() {
	api("Scry", "ScryNum:num", func(g *Game, rc *rctx, a *Ability) { g.scry(rc, a, a.P.or("ScryNum", "1"), "scry") })
	api("Surveil", "RememberMoved RememberKept Amount:num", func(g *Game, rc *rctx, a *Ability) { g.scry(rc, a, a.P.or("Amount", "1"), "surveil") })
	api("RearrangeTopOfLibrary", "NumCards:num MayShuffle AIRespondsToOwnAbility:text", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			top := g.top(p, g.amount(rc, a.P["NumCards"]))
			g.orderTop(rc.you, p, top, g.name(rc.src.I)+": put these back, top card first")
			if a.P.is("MayShuffle") && g.yes(rc.you, "may", "Shuffle?", rc.src, false) {
				g.shuffle(p)
			}
		}
	})
	api("PeekAndReveal", "PeekAmount:num NoPeek NoReveal RevealValid:valid RevealOptional RememberRevealed RememberPeeked ImprintRevealed", (*Game).peekAndReveal)
	api("RevealHand", "ImprintRevealed Look RememberRevealed", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "Opponent") {
			g.reveal(p, g.S.Players[p].Hand, ternary(a.P.is("Look"), rc.you+1, 0))
			if a.P.is("RememberRevealed") {
				g.remember(rc, g.refs(g.S.Players[p].Hand)...)
			}
			if a.P.is("ImprintRevealed") {
				g.imprint(rc, g.refs(g.S.Players[p].Hand)...)
			}
		}
	})
	api("Reveal", "RememberRevealed RevealValid:valid RevealDefined:who Random AnyNumber NumCards:num Optional:optional RevealAllValid:valid", (*Game).doReveal)
	api("TwoPiles", "DefinedPiles:text DefinedCards:who Zone:zone ValidCards:valid Separator,Chooser:who ChosenPile,UnchosenPile:sub RememberChosen FaceDown:One", (*Game).twoPiles)
	api("Dig", `RememberMovedToZone:2 SetChosenPlayer,ForEachColorPair FromBottom,ImprintRevealed GainControl,FaceDown FaceDownSetType:text FaceDownPower,FaceDownToughness:num ExileWithCounters:counter RevealOptional ChangeType:text DigNum:num ChangeNum:numany ChangeValid:valid ChangeValidDesc:text DestinationZone,DestinationZone2:zone LibraryPosition,LibraryPosition2:libpos RestRandomOrder Reveal NoReveal Tapped
		RememberChanged ForceRevealToController SkipReorder Optional:optional ExileFaceDown Imprint RememberRevealed Choser:who WithMayLook PromptToSkipOptionalAbility:text
		OptionalAbilityPrompt:text NoLooking ForgetOtherRemembered Attacking:whoflag WithCounters:counter WithCountersAmount:num DestZone2Optional:text ForceReveal,DefinedExiler:who WithTotalCMC:num`, (*Game).dig)
	api("DigUntil", `Attacking OptionalNoDestination:zone Valid:valid ValidDescription:text Amount:num FoundDestination,RevealedDestination:zone FoundLibraryPosition,RevealedLibraryPosition:libpos RememberFound
		RememberRevealed RevealRandomOrder Shuffle Tapped GainControl ImprintFound NoMoveRevealed OptionalFoundMove NoPutDesc:text MinTotalCMC:num ImprintRevealed ForgetOtherRemembered`, (*Game).digUntil)
	api("Play", `ReplaceGraveyardValid:valid CopyFromChosenName Valid:valid ValidZone:zone ValidSA:valid WithoutManaCost Optional:optional Amount:numall CopyCard RememberPlayed ForgetPlayed RememberObjects:Remembered ForgetRemembered ReplaceGraveyard:Exile
		Controller:who DefinedDesc:text CastHow:Suspend|Madness|Miracle|Transformed PlayCost:cost AllowRepeats ImprintPlayed WithTotalCMC:num PlayReduceCost:num ManaConversion:AnyType->AnyType|AnyType->AnyColor ShowCardToActivator,ShowCards:text`, (*Game).play)
	api("Shuffle", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.shuffle(p)
		}
	})
	api("Explore", "Num:num", (*Game).explore)
	api("Ripple", "Num:num", (*Game).ripple)
	api("Discover", "Num:num Cascade RememberDiscovered", (*Game).discover)
	api("Clash", "WinSubAbility,OtherwiseSubAbility:sub", func(g *Game, rc *rctx, a *Ability) {
		opp := g.pickFoe(rc.you, g.name(rc.src.I)+": clash with whom?", rc.src)
		score := [MaxPlayers]int{-1, -1, -1, -1}
		for _, p := range []int{rc.you, opp} {
			if top := g.top(p, 1); len(top) > 0 {
				g.reveal(p, top, 0)
				score[p] = g.CMC(top[0])
				if g.yes(p, "bottom", "Put "+g.name(top[0])+" on the bottom of your library?", rc.src, false) {
					g.put(top[0], Library, true)
				}
			}
		}
		won := score[rc.you] > score[opp]
		g.trigger(Event{Mode: "Clashed", Player: rc.you, Combat: won})
		g.trigger(Event{Mode: "Clashed", Player: opp, Combat: score[opp] > score[rc.you]})
		if k := a.P[ternary(won, "WinSubAbility", "OtherwiseSubAbility")]; k != "" {
			g.runSub(rc, "V:"+k)
		}
	})
	api("DigMultiple", "SourceZone:Library DigNum:num ChangeValid:valid Reveal,RestRandomOrder Optional:optional DestinationZone,DestinationZone2:zone RememberChanged,ChangeLater,ImprintRest LibraryPosition:libpos ChooseAmount:never", (*Game).digMultiple)
	api("Cascade", "", func(g *Game, rc *rctx, a *Ability) { g.discover(rc, a) })
	delete(effects, "Cascade")
}

// peekAndReveal is the effect PeekAndReveal.
func (g *Game) peekAndReveal(rc *rctx, a *Ability) {
	for _, p := range g.players(rc, a, "You") {
		top := g.top(p, g.amount(rc, a.P.or("PeekAmount", "1")))
		if len(top) == 0 {
			continue
		}
		if !a.P.is("NoPeek") {
			g.reveal(p, top, rc.you+1)
		}
		if a.P.is("RememberPeeked") {
			g.remember(rc, g.refs(top)...)
		}
		if a.P.is("NoReveal") {
			continue
		}
		if f, ok := a.P["RevealValid"]; ok {
			top = slices.DeleteFunc(top, func(id int) bool { return !getFilter(f).card(g, id, rc) })
		}
		if len(top) == 0 || a.P.is("RevealOptional") && !g.yes(rc.you, "may", g.name(rc.src.I)+": reveal "+g.name(top[0])+"?", rc.src, false) {
			continue
		}
		g.reveal(p, top, 0)
		if a.P.is("RememberRevealed") {
			g.remember(rc, g.refs(top)...)
		}
		if a.P.is("ImprintRevealed") {
			g.imprint(rc, g.refs(top)...)
		}
	}
}

// doReveal is the effect Reveal.
func (g *Game) doReveal(rc *rctx, a *Ability) {
	show := func(p int, rs []Ref) {
		var ids []int
		for _, r := range rs {
			if r.K == "c" {
				ids = append(ids, r.I)
			}
		}
		g.reveal(p, ids, 0)
		if a.P.is("RememberRevealed") {
			g.remember(rc, rs...)
		}
	}
	if d, ok := a.P["RevealDefined"]; ok {
		show(rc.you, g.defined(rc, d))
		return
	}
	for _, p := range g.players(rc, a, "You") {
		var can []int
		for _, id := range g.S.Players[p].Hand {
			if getFilter(a.P.or("RevealValid", a.P.or("RevealAllValid", "Card"))).card(g, id, rc) {
				can = append(can, id)
			}
		}
		n := min(g.amount(rc, a.P.or("NumCards", "1")), len(can))
		switch {
		case a.P.has("RevealAllValid"):
		case a.P.is("Random"):
			can = g.random(can, n)
		case a.P.is("AnyNumber"):
			can = g.chooseCards(p, can, 0, len(can), "reveal", g.name(rc.src.I)+": reveal any number", false)
		default:
			can = g.chooseCards(p, can, ternary(a.P.has("Optional"), 0, n), n, "reveal", g.name(rc.src.I)+": reveal", false)
		}
		show(p, g.refs(can))
	}
}

// twoPiles is the effect TwoPiles.
func (g *Game) twoPiles(rc *rctx, a *Ability) {
	who := func(p string, def int) int {
		for _, r := range g.single(rc, g.defined(rc, a.P[p]), ternary(p == "Chooser", "Who chooses a pile?", "Who makes the piles?")) {
			if r.K == "p" {
				return r.I
			}
		}
		return def
	}
	// Whose cards they are also chooses, unless it says otherwise.
	for _, p := range g.players(rc, a, "You") {
		all := slices.Clone(g.defined(rc, a.P["DefinedCards"]))
		if !a.P.has("DefinedCards") {
			for _, id := range g.matching(rc, a.P.or("ValidCards", "Card"), zoneNames[a.P["Zone"]]) {
				if c := &g.S.Cards[id]; ternary(c.Zone == Battlefield, c.Ctrl, c.Owner) == p {
					all = append(all, g.ref(id))
				}
			}
			if len(all) == 0 {
				continue
			}
		}
		var one, two []Ref
		if x, y, ok := strings.Cut(a.P["DefinedPiles"], ","); ok { // they have been made
			one, two = slices.Clone(g.defined(rc, x)), slices.Clone(g.defined(rc, y))
		} else {
			one = g.chooseRef(Decision{Player: who("Separator", rc.you), Why: "pile", Prompt: "Choose the cards for the " + ternary(a.P.has("FaceDown"), "face-down", "first") + " pile", Max: len(all), Source: &rc.src}, all)
			two = slices.DeleteFunc(slices.Clone(all), func(r Ref) bool { return slices.Contains(one, r) })
		}
		d := Decision{Player: who("Chooser", p), Kind: "choose", Why: "pick pile", Prompt: "Choose a pile", Min: 1, Max: 1, Source: &rc.src}
		if x := g.rcDef(rc).Ability("V:" + a.P["ChosenPile"]); x != nil && slices.Contains([]string{"Destroy", "DestroyAll", "Sacrifice", "SacrificeAll"}, x.API) {
			d.Harm = true
			d.Prompt = "Choose the pile to lose"
		}
		for i, rs := range [][]Ref{one, two} {
			if i == 0 && a.P.has("FaceDown") {
				d.Options = append(d.Options, Option{Label: fmt.Sprintf("The face-down pile (%d)", len(rs)), Can: []int{}})
				continue
			}
			var n []string
			o := Option{Can: []int{}}
			for _, r := range rs {
				n = append(n, g.name(r.I))
				o.Can = append(o.Can, r.I)
			}
			o.Label = "Pile: " + ternary(len(n) == 0, "nothing", strings.Join(n, ", "))
			d.Options = append(d.Options, o)
		}
		if g.ask(d).Picks[0] == 1 {
			one, two = two, one
		}
		for _, x := range []struct {
			key string
			rs  []Ref
		}{{"ChosenPile", one}, {"UnchosenPile", two}} {
			if k := a.P[x.key]; k != "" {
				g.memo(rc, func([]Ref) []Ref { return x.rs })
				g.runSub(rc, "V:"+k)
			}
		}
		if a.P.is("RememberChosen") {
			g.remember(rc, one...)
			continue
		}
		g.memo(rc, func([]Ref) []Ref { return nil })
	}
}

// explore is the effect Explore.
func (g *Game) explore(rc *rctx, a *Ability) {
	for range g.amount(rc, a.P.or("Num", "1")) {
		for _, r := range g.subjects(rc, a, "Self") {
			if r.K != "c" {
				continue
			}
			p := g.ctrlLast(r)
			if !g.replace(&Event{Mode: "Explore", Player: p, Card: refp(r), N: 1}) {
				continue
			}
			top := g.top(p, 1)
			if len(top) == 0 {
				continue
			}
			g.reveal(p, top, 0)
			if g.def(top[0]).Is("Land") {
				g.put(top[0], Hand, false)
			} else {
				if g.onField(r) {
					g.addCounters(r.I, "P1P1", 1)
				}
				if g.yes(p, "may", "Put "+g.name(top[0])+" into your graveyard?", rc.src, false) {
					g.put(top[0], Graveyard, false)
				}
			}
			g.trigger(Event{Mode: "Explores", Card: &r, Player: p, Cards: g.refs(top)})
		}
	}
}

// ripple is the effect Ripple.
func (g *Game) ripple(rc *rctx, a *Ability) {
	n := g.amount(rc, a.P["Num"])
	top := g.top(rc.you, n)
	if len(top) == 0 || !g.yes(rc.you, "may", fmt.Sprintf("%s: reveal the top %d cards of your library?", g.name(rc.src.I), n), rc.src, false) {
		return
	}
	name := g.name(rc.src.I)
	for _, r := range g.defined(rc, "TriggeredCard") {
		name = g.name(r.I)
	}
	g.reveal(rc.you, top, 0)
	w, left := way{How: "free"}, slices.Clone(top)
	for {
		can := slices.DeleteFunc(slices.Clone(left), func(id int) bool { return g.name(id) != name || !g.castableNow(rc.you, id, w) })
		pick := g.chooseCards(rc.you, can, 0, min(1, len(can)), "play", "Ripple: cast a spell without paying its mana cost", false)
		if len(pick) == 0 {
			break
		}
		left = remove(left, pick[0])
		if !g.attempt(func() { g.cast(rc.you, pick[0], w, false) }) {
			left = append(left, pick[0])
			break
		}
	}
	for _, id := range left {
		g.put(id, Library, true)
	}
}

// digMultiple is the effect DigMultiple.
func (g *Game) digMultiple(rc *rctx, a *Ability) {
	for _, p := range g.players(rc, a, "You") {
		top := g.top(p, g.amount(rc, a.P["DigNum"]))
		g.reveal(p, top, ternary(a.P.is("Reveal"), 0, p+1))
		var got []int
		for _, kind := range strings.Split(a.P["ChangeValid"], ",") {
			var can []int
			for _, id := range top {
				if !slices.Contains(got, id) && getFilter(kind).card(g, id, rc) {
					can = append(can, id)
				}
			}
			got = append(got, g.chooseCards(p, can, ternary(a.P.has("Optional") || a.P.is("ChangeLater"), 0, min(1, len(can))), 1, "search", g.name(rc.src.I)+": take a card ("+strings.TrimPrefix(kind, "Card.")+")", false)...)
		}
		if a.P.is("ChangeLater") { // what follows says where they go
			g.remember(rc, g.refs(got)...)
			g.imprint(rc, g.refs(slices.DeleteFunc(top, func(id int) bool { return slices.Contains(got, id) }))...)
			continue
		}
		for _, id := range top {
			if slices.Contains(got, id) {
				if to := zoneNames[a.P.or("DestinationZone", "Hand")]; to == Battlefield {
					g.enter(id, p, enterOpts{})
				} else {
					g.put(id, to, false)
				}
				if a.P.is("RememberChanged") {
					g.remember(rc, g.ref(id))
				}
			} else {
				g.put(id, zoneNames[a.P.or("DestinationZone2", "Library")], true)
			}
		}
		if a.P.is("RestRandomOrder") {
			g.forget(slices.DeleteFunc(top, func(id int) bool { return slices.Contains(got, id) }))
		}
	}
}

// top is the first n cards of a library, top card first.
func (g *Game) top(p, n int) []int {
	l := g.S.Players[p].Library
	n = max(0, min(n, len(l)))
	t := slices.Clone(l[len(l)-n:])
	slices.Reverse(t)
	return t
}

// orderTop lets a player arrange cards that are on top of a library.
func (g *Game) orderTop(chooser, p int, top []int, prompt string) {
	g.sees(1<<chooser, top)
	if len(top) < 2 {
		return
	}
	got := g.chooseFrom(Decision{Player: chooser, Why: "order", Prompt: prompt, Min: len(top), Max: len(top)}, top)
	l := g.S.Players[p].Library
	slices.Reverse(got)
	copy(l[len(l)-len(got):], got)
}

func (g *Game) random(ids []int, n int) []int {
	h := slices.Clone(ids)
	for i := range min(n, len(h)) {
		j := i + g.S.rand(len(h)-i)
		h[i], h[j] = h[j], h[i]
	}
	return h[:min(n, len(h))]
}

func (g *Game) scry(rc *rctx, a *Ability, num, why string) {
	want := g.amount(rc, num)
	for _, p := range g.players(rc, a, "You") {
		if why == "scry" {
			e := Event{Mode: "Scry", Player: p, N: want}
			if !g.replace(&e) {
				continue
			}
			want = e.N
		} else {
			g.eachStatic("SurveilNum", func(l *live) {
				if g.about(l, "ValidPlayer", PlayerRef(p)) {
					want += g.amount(&l.rc, l.P["Num"])
				}
			})
		}
		top := g.top(p, want)
		n := len(top)
		if n <= 0 {
			continue
		}
		where := ternary(why == "scry", "the bottom of your library", "your graveyard")
		away := g.chooseFrom(Decision{Player: p, Why: why, Prompt: fmt.Sprintf("%s %d: choose cards to put into %s", ternary(why == "scry", "Scry", "Surveil"), n, where), Max: n}, top)
		for _, id := range away {
			g.put(id, ternary(why == "scry", Library, Graveyard), true)
			if a.P.is("RememberMoved") && g.S.Cards[id].Zone == Graveyard {
				g.remember(rc, g.ref(id))
			}
		}
		kept := slices.DeleteFunc(top, func(id int) bool { return slices.Contains(away, id) })
		g.orderTop(p, p, kept, "Put the rest back, top card first")
		if a.P.is("RememberKept") {
			g.remember(rc, g.refs(kept)...)
		}
		g.fire(Event{Mode: ternary(why == "scry", "Scry", "Surveil"), Player: p, N: n, Item: ternary(why == "scry", len(away), 0)})
	}
}

func zoneName(z Zone) string {
	for n, x := range zoneNames {
		if x == z {
			return n
		}
	}
	return ""
}

func (g *Game) dig(rc *rctx, a *Ability) {
	whose := g.players(rc, a, "You")
	if d, ok := a.P["Defined"]; ok { // even if it targets someone else
		whose = nil
		for _, r := range g.defined(rc, d) {
			if r.K == "p" {
				whose = append(whose, r.I)
			}
		}
	}
	for _, p := range whose {
		top := g.top(p, g.amount(rc, a.P["DigNum"]))
		if a.P.is("FromBottom") {
			l := g.S.Players[p].Library
			top = slices.Clone(l[:min(len(l), len(top))])
		}
		if a.P.is("ImprintRevealed") {
			shown := slices.Clone(top)
			defer func() { g.imprint(rc, g.refs(shown)...) }() // as the cards that they have become
		}
		if a.P.has("Optional") && a.P["ChangeNum"] == "All" && a.P.is("PromptToSkipOptionalAbility") && !a.P.has("ChangeValid") {
			if len(top) == 0 || !g.yes(p, "may", fmt.Sprintf("%s: exile the top %d of your library?", g.name(rc.src.I), len(top)), rc.src, false) {
				continue
			}
			for _, id := range top {
				g.put(id, zoneNames[a.P["DestinationZone"]], false)
			}
			if a.P.is("RememberChanged") {
				g.remember(rc, g.refs(top)...)
			}
			continue
		}
		if len(top) == 0 || a.P.is("RevealOptional") && !g.yes(rc.you, "may", g.name(rc.src.I)+": reveal the top card of your library?", rc.src, false) {
			continue
		}
		who := rc.you
		for _, r := range g.single(rc, g.defined(rc, a.P["Choser"]), "Which player chooses?") {
			if who = r.I; a.P.is("SetChosenPlayer") {
				g.note(rc.src).Player = who + 1
			}
		}
		if v, ok := a.P["ForceReveal"]; ok {
			for _, r := range g.defined(rc, v) {
				g.reveal(p, top, r.I+1)
			}
		} else if a.P.is("Reveal") {
			g.reveal(p, top, 0)
		} else if a.P["ChangeNum"] == "All" && a.P.is("ForceRevealToController") {
			g.reveal(p, top, rc.you+1)
		} else if a.P["ChangeNum"] != "All" && !a.P.is("NoLooking") {
			g.reveal(p, top, who+1)
		}
		if a.P.is("ForgetOtherRemembered") {
			g.memo(rc, func([]Ref) []Ref { return nil })
		}
		if a.P.is("RememberRevealed") {
			g.remember(rc, g.refs(top)...)
		}
		var ok []int
		for _, id := range top {
			if getFilter(a.P.or("ChangeValid", "Card")).card(g, id, rc) {
				ok = append(ok, id)
			}
		}
		hi, all := len(ok), a.P["ChangeNum"] == "All"
		if !all && a.P["ChangeNum"] != "Any" {
			hi = min(hi, g.amount(rc, a.P.or("ChangeNum", "1")))
		}
		lo := hi
		if a.P.has("Optional") || a.P["ChangeNum"] == "Any" || a.P.has("ChangeValid") && !all && !a.P.is("Reveal") {
			lo = 0
		}
		var picked []int
		if a.P.is("ForEachColorPair") {
			for i := range 4 {
				for j := i + 1; j < 5; j++ {
					both := uint8(1<<i | 1<<j)
					of := slices.DeleteFunc(slices.Clone(ok), func(id int) bool { return g.Chars(id).Colors != both })
					picked = append(picked, g.chooseCards(who, of, min(1, len(of)), 1, "search", g.name(rc.src.I)+": choose a card that is "+colorList[i]+" and "+colorList[j], false)...)
				}
			}
		} else if v, has := a.P["WithTotalCMC"]; has {
			picked = g.chooseSome(who, ok, hi, g.name(rc.src.I)+": choose from the top cards", g.within(g.amount(rc, v)))
		} else if hi > 0 || !a.P.is("Reveal") { // who looks at them alone is shown them so
			picked = g.chooseCards(who, ok, lo, hi, "search", g.name(rc.src.I)+": choose from the top cards", false)
		}
		if a.P.has("ChangeValid") && !a.P.is("Reveal") && !a.P.is("NoReveal") && !all {
			g.reveal(p, picked, 0)
		}
		place := func(ids []int, zone, pos string) {
			for _, id := range ids {
				if zoneNames[zone] == Battlefield {
					o := enterOpts{tapped: a.P.is("Tapped"), attacked: a.P.or("Attacking", "False") != "False", at: g.aim(rc, a.P["Attacking"])}
					if k, ok := a.P["WithCounters"]; ok {
						k = ternary(k == "Shield", "SHIELD", k)
						o.counters = map[string]int{k: g.amount(rc, a.P.or("WithCountersAmount", "1"))}
					}
					ctrl := ternary(a.P.is("GainControl"), rc.you, p) // else whose library it is
					if a.P.is("FaceDown") {
						o.down, o.as = ctrl+1, g.downAs(rc, a)
					}
					g.enter(id, ctrl, o)
				} else {
					g.put(id, zoneNames[zone], pos == "-1")
					if k, ok := a.P["ExileWithCounters"]; ok && g.S.Cards[id].Zone == Exile {
						g.addCounters(id, k, 1)
					}
				}
			}
		}
		rest := slices.DeleteFunc(top, func(id int) bool { return slices.Contains(picked, id) })
		if a.P.has("RememberMovedToZone") {
			g.remember(rc, g.refs(rest)...)
		}
		z2, pos2 := a.P.or("DestinationZone2", "Library"), a.P.or("LibraryPosition2", "-1")
		if a.P.is("RestRandomOrder") {
			rest = g.random(rest, len(rest))
		}
		if z2 == "Library" && pos2 == "0" { // back on top, in any order
			z := a.P.or("DestinationZone", "Hand")
			place(picked, z, a.P.or("LibraryPosition", "-1"))
			if !a.P.is("SkipReorder") {
				g.orderTop(who, p, rest, "Put the rest back, top card first")
			}
		} else {
			if a.P.is("DestZone2Optional") && len(rest) > 0 && !g.yes(who, "may", g.name(rc.src.I)+": put "+g.name(rest[0])+" into the "+strings.ToLower(z2)+"?", rc.src, false) {
				rest = nil
			}
			place(rest, z2, pos2)
			place(picked, a.P.or("DestinationZone", "Hand"), a.P.or("LibraryPosition", "-1"))
		}
		if a.P.is("RestRandomOrder") {
			g.forget(rest)
		}
		for _, r := range g.refs(picked) {
			g.arrived(rc, a, r, Library)
		}
	}
}

func (g *Game) digUntil(rc *rctx, a *Ability) {
	want := g.amount(rc, a.P.or("Amount", "1"))
	for _, p := range g.players(rc, a, "You") {
		var found, rest []int
		for _, id := range g.top(p, len(g.S.Players[p].Library)) {
			if v, ok := a.P["MinTotalCMC"]; ok {
				if g.cmcOf(found) >= g.amount(rc, v) {
					break
				}
			} else if len(found) >= want {
				break
			}
			if getFilter(a.P.or("Valid", "Card")).card(g, id, rc) {
				found = append(found, id)
			} else {
				rest = append(rest, id)
			}
		}
		g.reveal(p, slices.Concat(rest, found), 0)
		place := func(ids []int, zone, pos string) {
			for _, id := range ids {
				if zoneNames[zone] == Battlefield {
					g.enter(id, ternary(a.P.is("GainControl"), rc.you, p), enterOpts{tapped: a.P.is("Tapped"), attacked: a.P.is("Attacking")})
				} else if zone != "" {
					g.put(id, zoneNames[zone], pos == "-1")
				}
			}
		}
		if a.P.is("OptionalFoundMove") && len(found) > 0 && !g.yes(rc.you, "may", "Move "+g.name(found[0])+"?", rc.src, false) {
			if z, ok := a.P["OptionalNoDestination"]; ok {
				place(found, z, "")
				found = nil
			}
			rest, found = append(rest, found...), nil
		}
		place(found, a.P["FoundDestination"], a.P["FoundLibraryPosition"])
		all := rest
		if !a.P.has("FoundDestination") { // what was found goes where the others do
			all = slices.Concat(rest, found)
		}
		shown := all
		if a.P.has("MinTotalCMC") { // then no card is what was looked for
			shown = slices.Concat(rest, found)
		}
		if a.P.is("RevealRandomOrder") {
			all = g.random(all, len(all))
		}
		if !a.P.is("NoMoveRevealed") {
			place(all, a.P["RevealedDestination"], a.P["RevealedLibraryPosition"])
			if a.P.is("RevealRandomOrder") {
				g.forget(all)
			}
		}
		if rc.src.K == "c" && zoneNames[a.P["FoundDestination"]] == Exile {
			for _, id := range slices.Concat(rest, found) {
				if g.S.Cards[id].Zone == Exile {
					n := g.note(rc.src)
					n.With = append(slices.Clone(n.With), g.ref(id))
				}
			}
		}
		if a.P.is("Shuffle") {
			g.shuffle(p)
		}
		if a.P.is("ForgetOtherRemembered") && len(found) > 0 {
			g.memo(rc, func([]Ref) []Ref { return nil })
		}
		if a.P.is("RememberFound") {
			g.remember(rc, g.refs(found)...)
		}
		if a.P.is("ImprintFound") {
			g.imprint(rc, g.refs(found)...)
		}
		if a.P.is("RememberRevealed") {
			g.remember(rc, g.refs(shown)...)
		}
		if a.P.is("ImprintRevealed") {
			g.imprint(rc, g.refs(shown)...)
		}
	}
}

// play casts cards while something is resolving.
func (g *Game) play(rc *rctx, a *Ability) {
	who := rc.you
	for _, r := range g.defined(rc, a.P["Controller"]) {
		who = r.I
	}
	var can []int
	if f, ok := a.P["Valid"]; ok {
		for _, z := range strings.Split(a.P.or("ValidZone", "Hand"), ",") {
			can = append(can, g.matching(rc, f, zoneNames[z])...)
		}
	} else if a.P.is("CopyFromChosenName") {
		if n := g.notes(rc.src).Name; g.DB.Has(n) {
			can = []int{g.newToken(n, who, Exile)}
		}
	} else {
		for _, r := range g.subjects(rc, a, "Self") {
			if (g.same(r) || g.moved(r)) && g.S.Cards[r.I].Zone != NoZone {
				can = append(can, r.I)
			}
		}
	}
	sa := a.P["ValidSA"]
	if sa == "Spell" {
		sa = "Card.nonLand"
	}
	how := way{How: ternary(a.P.is("WithoutManaCost"), "free", ""), Exile: a.P.has("ReplaceGraveyard")}
	if h := a.P["CastHow"]; h == "Transformed" {
		how = way{How: "free", Side: 1}
	} else if h != "" {
		how.How = h
	}
	if v, ok := a.P["PlayCost"]; ok {
		if _, isVar := g.rcDef(rc).SVars[v]; isVar || v == "X" {
			v = strconv.Itoa(g.amount(rc, v))
		}
		how.How = "cost:" + v
	}
	if v, ok := a.P["PlayReduceCost"]; ok {
		how.How = "less:" + strconv.Itoa(g.amount(rc, v))
	}
	if a.P.has("ManaConversion") && how.How == "" {
		how.How = "any"
	}
	budget := -1
	if v, ok := a.P["WithTotalCMC"]; ok {
		budget = g.amount(rc, v)
	}
	left := len(can)
	if v := a.P.or("Amount", "1"); v != "All" {
		left = g.amount(rc, v)
	}
	for ; left > 0; left-- {
		var now []int
		for _, id := range can {
			d := g.def(id)
			w := how
			if sa != "" && (!getFilter(sa).card(g, id, rc) || d.Is("Land") && strings.HasPrefix(sa, "Spell")) || budget >= 0 && g.CMC(id) > budget {
				continue
			}
			if d.Is("Land") {
				if g.S.Active == who && g.landsLeft(who) > 0 {
					now = append(now, id)
				}
			} else if g.castableNow(who, id, w) {
				now = append(now, id)
			}
		}
		if len(now) == 0 {
			return
		}
		got := g.chooseCards(who, now, ternary(a.P.has("Optional"), 0, 1), 1, "play", g.name(rc.src.I)+": cast a card", false)
		if len(got) == 0 {
			return
		}
		id := got[0]
		how := how
		if v, ok := a.P["ReplaceGraveyardValid"]; ok {
			how.Exile = getFilter(v).card(g, id, rc)
		}
		if !a.P.is("AllowRepeats") {
			can = slices.DeleteFunc(can, func(x int) bool { return x == id })
		}
		r := g.ref(id)
		if budget >= 0 {
			budget -= g.CMC(id)
		}
		if a.P.is("CopyCard") {
			id = g.newToken(g.defKey(id), who, Exile)
		}
		if g.def(id).Is("Land") {
			g.playLand(who, id, 0, 0)
		} else if !g.attempt(func() { g.cast(who, id, how, false) }) {
			continue
		}
		if a.P.is("RememberPlayed") {
			g.remember(rc, g.ref(id))
		} else if now := g.ref(id); now.I == r.I { // what is said of the card next is about the spell
			g.memo(rc, func(m []Ref) []Ref {
				m = slices.Clone(m)
				for i, x := range m {
					if x == r {
						m[i] = now
					}
				}
				return m
			})
		}
		if a.P.is("ImprintPlayed") {
			g.imprint(rc, g.ref(id))
		}
		if a.P.is("ForgetPlayed") || a.P.is("ForgetRemembered") {
			g.memo(rc, func(m []Ref) []Ref {
				return slices.DeleteFunc(m, func(x Ref) bool { return x.K == "c" && x.I == r.I })
			})
		}
	}
}

// discover is discover and cascade, which differ in what may be cast and where
// a card that is not cast goes.
func (g *Game) discover(rc *rctx, a *Ability) {
	n, cascade := g.amount(rc, a.P["Num"]), a.P.is("Cascade")
	for _, p := range g.players(rc, a, "You") {
		var out []int
		found := -1
		for _, id := range slices.Clone(g.top(p, len(g.S.Players[p].Library))) {
			g.put(id, Exile, false)
			d := g.def(id)
			if v := d.Cost.CMC(); !d.Is("Land") && (v < n || v == n && !cascade) {
				found = id
				break
			}
			out = append(out, id)
		}
		if cascade {
			for range g.replacements(&Event{Mode: "Cascade", Player: p}, map[string]bool{}) { // a land among them
				lands := slices.DeleteFunc(slices.Clone(out), func(id int) bool { return !g.def(id).Is("Land") })
				for _, id := range g.chooseCards(p, lands, 0, 1, "card", "Put a land onto the battlefield tapped?", false) {
					g.enter(id, p, enterOpts{tapped: true})
				}
			}
		}
		if found >= 0 {
			g.reveal(p, []int{found}, 0)
			if a.P.is("RememberDiscovered") {
				g.remember(rc, g.ref(found))
			}
			w := way{How: "free"}
			if g.castableNow(p, found, w) && g.yes(p, "play", "Cast "+g.name(found)+" without paying its mana cost?", g.ref(found), false) &&
				g.attempt(func() { g.cast(p, found, w, false) }) {
				// It is on the stack.
			} else if cascade {
				out = append(out, found)
			} else {
				g.put(found, Hand, false)
			}
		}
		for _, id := range g.random(out, len(out)) {
			if g.S.Cards[id].Zone == Exile {
				g.put(id, Library, true)
			}
		}
		g.forget(out)
		if !cascade {
			g.trigger(Event{Mode: "Discover", Player: p, N: n})
		}
	}
}
