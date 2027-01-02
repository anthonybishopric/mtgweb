package engine

import (
	"fmt"
	"slices"
	"strings"
)

// Effects about counters on permanents and cards.

func init() {
	api("Blight", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Num", "1"))
		for _, p := range g.players(rc, a, "You") {
			ids := slices.DeleteFunc(slices.Clone(g.matching(rc, "Creature", Battlefield)), func(id int) bool { return g.S.Cards[id].Ctrl != p })
			for _, id := range g.chooseCards(p, ids, min(1, len(ids)), 1, "counter", fmt.Sprintf("Blight %d: put that many -1/-1 counters on", n), true) {
				g.addCounters(id, "M1M1", n)
			}
		}
	})
	api("TimeTravel", "Amount:num", func(g *Game, rc *rctx, a *Ability) {
		for range g.amount(rc, a.P.or("Amount", "1")) {
			var ids []int
			for id := range g.S.Cards {
				c := &g.S.Cards[id]
				if c.Counters["TIME"] > 0 && (c.Zone == Battlefield && c.Ctrl == rc.you || c.Zone == Exile && c.Owner == rc.you) {
					ids = append(ids, id)
				}
			}
			for _, id := range g.chooseCards(rc.you, ids, 0, len(ids), "proliferate", "Time travel: choose cards with time counters", false) {
				n := g.chooseN(rc.you, "mode", g.name(id)+": add or remove a time counter?", rc.src, []string{"Remove", "Add"})
				g.addCounters(id, "TIME", 2*n-1)
			}
		}
	})
	api("PutCounter", `PutOnDefined:who PutOnEachOther:valid ChoicesDesc:text OnlyNewKind RememberCostMana ChoiceOptional Mandatory,DividedUpTo:text CounterType:counterhere CounterNum:num ETB:text DividedAsYouChoose:num Choices:valid ChoiceTitle:text ChoiceAmount:num Adapt,Bolster,Monstrosity:num EachFromSource:who EachExistingCounter MinChoiceAmount:num RememberAmount ForColor
		RememberPut RememberCards MarkAs:text Evolve Training Mentor CounterTypes:counter UpTo Placer,Chooser:who CounterNumPerDefined:num SharedKeywords:text SharedKeywordsDefined:who UniqueType RandomType TypeList:counter`, (*Game).putCounter)
	api("PutCounterAll", "CounterType,CounterType2:counter CounterNum,CounterNum2:num ValidCards,ValidCards2:valid ValidZone:zone Placer:Controller|ThisTargetedPlayer RememberPut RememberAmount", (*Game).putCounterAll)
	api("RemoveCounter", "CounterNumShared CounterType:counterany CounterNum:numany RememberRemoved,RememberAmount Choices:valid ChoiceZone:zone ChoiceNum:num ChoiceOptional UpTo", (*Game).removeCounters)
	api("RemoveCounterAll", "AllCounterTypes CounterType:counterany CounterNum:numany ValidCards:valid ValidZone:zone AllCounters RememberAmount", (*Game).removeCounters)
	api("MultiplyCounter", "CounterType:counter Multiplier:num", func(g *Game, rc *rctx, a *Ability) {
		m := g.amount(rc, a.P.or("Multiplier", "2")) - 1
		for _, id := range g.permanents(rc, a, "Self") {
			for _, k := range sortedKeys(g.S.Cards[id].Counters) {
				if t := a.P["CounterType"]; t == "" || t == k {
					g.addCounters(id, k, g.S.Cards[id].Counters[k]*m)
				}
			}
		}
	})
	api("MoveCounter", "CounterType:counterall CounterNum:numany Source:who ValidSource,ValidDefined:valid RememberAmount", (*Game).moveCounter)
	api("ReplaceCounter", "Amount:num ValidCounterType:counter ValidSource,ChooseCounter:text", func(g *Game, rc *rctx, a *Ability) {
		if e := rc.it.rep; e != nil {
			e.upd = true
			if t := a.P["ValidCounterType"]; t == "" || t == e.Text {
				e.N = g.amount(rc, a.P["Amount"])
			}
		}
	})
	api("Proliferate", "Amount:num RememberPut", (*Game).proliferate)
	api("Connive", "ConniveNum:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("ConniveNum", "1"))
		for _, r := range g.subjects(rc, a, "Self") {
			if r.K != "c" {
				continue
			}
			p := g.ctrlLast(r)
			g.draw(p, n)
			hand := g.S.Players[p].Hand
			k := min(n, len(hand))
			for _, id := range g.chooseCards(p, hand, k, k, "discard", "Connive: discard", true) {
				land := g.def(id).Is("Land")
				g.discard(id)
				if !land && g.onField(r) {
					g.addCounters(r.I, "P1P1", 1)
				}
			}
			g.trigger(Event{Mode: "Connives", Card: &r, Player: p})
		}
	})
	api("Earthbend", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Num", "1"))
		for _, id := range g.permanents(rc, a, "Targeted") {
			g.addEffect(Effect{Ref: g.ref(id), KW: Haste, Types: []string{"Creature"}, Set: true}, rc, a.cloneWith("Duration", "Permanent"))
			g.addCounters(id, "P1P1", n)
			g.last(Lasting{Item: Item{Kind: "trigger", Def: "rules", Src: rc.src, Ctrl: rc.you, Own: []Ref{g.ref(id)}, Text: "Earthbend"}, Trigs: []string{"V:EarthDies", "V:EarthExiled"}, Once: true, Until: "perm"})
			g.trigger(Event{Mode: "Earthbend", Player: rc.you, Card: refp(g.ref(id))})
		}
	})
	api("Empower", "Type:Jace Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Num", "1"))
		ids := g.matching(rc, "Jace.YouCtrl+token", Battlefield)
		if len(ids) == 0 {
			g.makeTokens(TokenKey("u_empower_jace"), 1, rc.you, enterOpts{counters: map[string]int{"LOYALTY": n}})
			return
		}
		g.addCounters(g.chooseCards(rc.you, ids, 1, 1, "counter", "Empower", false)[0], "LOYALTY", n)
	})
	api("AddOrRemoveCounter", "CounterType:counter CounterNum:num DefinedPlayer:who EachExistingCounter Optional:optional", (*Game).addOrRemoveCounter)
	api("Intensify", "Amount:num AllDefined:valid Defined:who", func(g *Game, rc *rctx, a *Ability) {
		var ids []int
		if f := a.P["AllDefined"]; f != "" {
			for z := Library; z <= CommandZone; z++ {
				ids = append(ids, g.matching(rc, f, z)...)
			}
		} else {
			for _, r := range g.defined(rc, a.P.or("Defined", "Self")) {
				if r.K == "c" {
					ids = append(ids, r.I)
				}
			}
		}
		n := g.amount(rc, a.P.or("Amount", "1"))
		for _, id := range ids {
			g.S.Cards[id].Grow += n
		}
		g.touch()
	})
}

// putCounter is the effect PutCounter.
func (g *Game) putCounter(rc *rctx, a *Ability) {
	if k := a.P["CounterType"]; onPlayers[k] {
		for _, p := range g.players(rc, a, "You") {
			g.playerCounters(p, k, g.amount(rc, a.P.or("CounterNum", "1")))
		}
		return
	}
	if a.P.is("ForColor") { // for each colour, on one of that colour
		was := g.notes(rc.src).Color
		for i, c := range colorList {
			g.note(rc.src).Color = 1 << i
			effects["PutCounter"].run(g, rc, a.cloneWith("ForColor", "", "ChoiceTitle", c))
		}
		g.note(rc.src).Color = was
		return
	}
	total := 0
	if a.P.is("RememberAmount") {
		defer func() { g.setVar(rc.src, "RememberedNumber", total) }()
	}
	n := g.amount(rc, a.P.or("CounterNum", "1"))
	if (a.P.has("PutOnDefined") || a.P.has("PutOnEachOther")) && a.P["CounterType"] == "ExistingCounter" { // one like a counter on another permanent
		for _, id := range g.chooseCards(rc.you, g.matching(rc, a.P["Choices"], Battlefield), 1, 1, "counter", g.name(rc.src.I)+": choose a permanent with the kind of counter", false) {
			k := g.kindOf(rc.you, g.name(rc.src.I)+": put a counter of which kind?", rc.src, sortedKeys(g.S.Cards[id].Counters))
			on := g.defined(rc, a.P["PutOnDefined"])
			if f, ok := a.P["PutOnEachOther"]; ok {
				on = g.refs(slices.DeleteFunc(slices.Clone(g.matching(rc, f, Battlefield)), func(x int) bool { return x == id }))
			}
			for _, r := range on {
				if g.onField(r) && !(a.P.is("OnlyNewKind") && g.S.Cards[r.I].Counters[k] > 0) {
					g.addCounters(r.I, k, n)
				}
			}
		}
		return
	}
	if a.P["CounterType"] == "ExistingCounter" {
		g.moreCounters(rc, a, n)
		return
	}
	ids := g.permanents(rc, a, "Self")
	for _, r := range g.subjects(rc, a, "Self") { // time counters and the like
		if r.K == "c" && r == g.ref(r.I) && g.S.Cards[r.I].Zone == Exile {
			ids = append(ids, r.I)
		}
	}
	if f, ok := a.P["Choices"]; ok {
		can := g.matching(rc, f, Battlefield)
		k := min(g.amount(rc, a.P.or("ChoiceAmount", "1")), len(can))
		lo := k
		if v, ok := a.P["MinChoiceAmount"]; ok {
			lo = min(k, g.amount(rc, v))
		} else if a.P.is("ChoiceOptional") {
			lo = 0
		}
		who := rc.you
		if rs := g.single(rc, g.defined(rc, a.P.or("Chooser", "You")), "Which player chooses?"); len(rs) > 0 && rs[0].K == "p" {
			who = rs[0].I
		}
		what := ": put a counter on"
		if c := a.P["ChoiceTitle"]; slices.Contains(colorList, c) {
			what += " one that is " + c
		}
		ids = g.chooseCards(who, can, lo, k, "counter", g.name(rc.src.I)+what, harmful(a))
	}
	if a.P.has("Bolster") {
		n = g.amount(rc, a.P["Bolster"])
		ids = nil
		low := 0
		for _, id := range g.matching(rc, "Creature.YouCtrl", Battlefield) {
			if t := g.Chars(id).T; len(ids) == 0 || t < low {
				low, ids = t, []int{id}
			} else if t == low {
				ids = append(ids, id)
			}
		}
		ids = g.chooseCards(rc.you, ids, 1, 1, "counter", "Bolster", false)
	}
	if list, ok := a.P["SharedKeywords"]; ok { // a counter for each keyword that they have
		var in []*Chars
		for _, r := range g.defined(rc, a.P.or("SharedKeywordsDefined", "Remembered")) {
			if r.K == "c" {
				in = append(in, g.charsLast(r))
			}
		}
		if list = g.keywordsAmong(in, list); list == "" {
			return
		}
		a = a.cloneWith("CounterTypes", list)
	}
	// CounterTypes are all put there, but of several a CounterType names one is chosen.
	if ks := names(a.P["CounterType"]); len(ks) > 1 && len(ids) > 0 && !a.P.has("CounterTypes") {
		if a.P.is("UniqueType") { // one that it does not have yet
			ks = slices.DeleteFunc(ks, func(k string) bool { return g.S.Cards[ids[0]].Counters[k] > 0 })
		}
		if len(ks) == 0 {
			return
		}
		k := ks[0]
		if a.P.is("RandomType") {
			k = ks[g.S.rand(len(ks))]
		} else {
			k = g.kindOf(rc.you, g.name(rc.src.I)+": put which counter?", rc.src, ks)
		}
		a = a.cloneWith("CounterType", k)
	}
	if v := a.P["CounterTypes"]; strings.Contains(v, "ChosenFromList") && len(ids) > 0 {
		k := g.kindOf(rc.you, g.name(rc.src.I)+": put which counter?", rc.src, names(a.P["TypeList"]))
		a = a.cloneWith("CounterTypes", strings.ReplaceAll(v, "ChosenFromList", k))
	}
	for i, id := range ids {
		if v, ok := a.P["CounterNumPerDefined"]; ok {
			x := *rc
			x.src, x.def = g.ref(id), g.rcDef(rc)
			n = g.amount(&x, v)
		}
		if v, ok := a.P["Adapt"]; ok {
			if g.S.Cards[id].Counters["P1P1"] > 0 && !g.restricted("CanAdapt", id) {
				continue
			}
			n = g.amount(rc, v)
		}
		if a.P.is("EachExistingCounter") {
			for _, k := range sortedKeys(g.S.Cards[id].Counters) {
				g.addCounters(id, k, n)
			}
			continue
		}
		if v, ok := a.P["EachFromSource"]; ok {
			rs := g.defined(rc, v)
			if strings.HasPrefix(v, "TriggeredCard") {
				rs = g.asTheyWere(rc, rs)
			}
			for _, r := range rs {
				if r.K != "c" {
					continue
				}
				from := g.S.Cards[r.I].Counters
				if l := g.lastOf(r); l != nil {
					from = l.Counters
				}
				for _, k := range sortedKeys(from) {
					g.addCounters(id, k, from[k])
				}
			}
			continue
		}
		if m := a.P["MarkAs"]; m != "" {
			if g.S.Cards[id].marked(m) {
				continue
			}
			g.S.Cards[id].mark(m, true)
			if m == "renowned" {
				defer g.trigger(Event{Mode: "BecomeRenowned", Card: refp(g.ref(id)), Player: rc.you})
			}
		}
		if a.P.has("Monstrosity") {
			if g.S.Cards[id].marked("monstrous") {
				continue
			}
			g.S.Cards[id].mark("monstrous", true)
			n := g.amount(rc, a.P["Monstrosity"])
			g.addCounters(id, "P1P1", n)
			g.trigger(Event{Mode: "BecomeMonstrous", Card: refp(g.ref(id)), Player: rc.you, N: n})
			continue
		}
		if a.P.is("UpTo") {
			n = g.chooseN(rc.you, "number", g.name(rc.src.I)+": how many counters?", rc.src, upTo(n))
		}
		for _, k := range names(a.P.or("CounterTypes", a.P["CounterType"])) {
			was := g.S.Cards[id].Counters[k]
			g.addCounters(id, k, share(rc, a, i, n))
			total += max(0, g.S.Cards[id].Counters[k]-was)
		}
		if a.P.has("Adapt") {
			g.trigger(Event{Mode: "Adapt", Card: refp(g.ref(id)), Player: rc.you})
		}
		if a.P.is("Mentor") {
			g.trigger(Event{Mode: "Mentored", Card: refp(g.ref(id)), Source: refp(rc.src), Player: rc.you})
		}
		for k, m := range map[string]string{"Evolve": "Evolved", "Training": "Trains"} {
			if a.P.is(k) {
				g.trigger(Event{Mode: m, Card: refp(g.ref(id)), Player: rc.you})
			}
		}
		if (a.P.is("RememberPut") || a.P.is("RememberCards")) && !slices.Contains(g.defined(rc, "Remembered"), g.ref(id)) {
			g.remember(rc, g.ref(id))
		}
	}
}

// putCounterAll is the effect PutCounterAll.
func (g *Game) putCounterAll(rc *rctx, a *Ability) {
	defer func(was int) { g.actor = was }(g.actor)
	if k, ok := a.P["CounterType2"]; ok {
		defer func() {
			for _, id := range slices.Clone(g.among(rc, a, a.P.or("ValidCards2", a.P["ValidCards"]), Battlefield)) {
				g.addCounters(id, k, g.amount(rc, a.P.or("CounterNum2", "1")))
			}
		}()
	}
	if a.P["Placer"] == "ThisTargetedPlayer" {
		for _, r := range targets(rc, rc.part, "p") {
			g.actor = r.I
		}
	}
	n, put := g.amount(rc, a.P.or("CounterNum", "1")), 0
	if a.P.is("RememberAmount") {
		defer func() { g.setVar(rc.src, "RememberedNumber", put) }()
	}
	for _, id := range slices.Clone(g.among(rc, a, a.P["ValidCards"], zoneNames[a.P.or("ValidZone", "Battlefield")])) {
		if a.P["Placer"] == "Controller" {
			g.actor = g.S.Cards[id].Ctrl
		}
		had := g.S.Cards[id].Counters[a.P["CounterType"]]
		g.addCounters(id, a.P["CounterType"], n)
		put += g.S.Cards[id].Counters[a.P["CounterType"]] - had
		if a.P.is("RememberPut") && g.S.Cards[id].Counters[a.P["CounterType"]] > had {
			g.remember(rc, g.ref(id))
		}
	}
}

// moveCounter is the effect MoveCounter.
func (g *Game) moveCounter(rc *rctx, a *Ability) {
	if f, ok := a.P["ValidDefined"]; ok { // from one permanent to any number of others
		k := a.P["CounterType"]
		for _, from := range g.defined(rc, a.P.or("Source", "Self")) {
			if !g.onField(from) {
				continue
			}
			left := g.S.Cards[from.I].Counters[k]
			can := slices.DeleteFunc(g.matching(rc, f, Battlefield), func(id int) bool { return id == from.I })
			to := g.chooseCards(rc.you, can, 0, min(left, len(can)), "counter", g.name(rc.src.I)+": move counters to", false)
			for i, id := range to {
				most := left - (len(to) - i - 1) // at least one for each of the others
				n := 1 + g.chooseN(rc.you, "number", fmt.Sprintf("%s: how many counters for %s?", g.name(rc.src.I), g.name(id)), from, upTo(most)[1:])
				left -= n
				g.addCounters(from.I, k, -n)
				g.addCounters(id, k, n)
			}
		}
		return
	}
	if f, ok := a.P["ValidSource"]; ok { // any number of them, from any number of permanents
		for _, to := range g.permanents(rc, a, "Self") {
			for _, id := range slices.Clone(g.matching(rc, f, Battlefield)) {
				for _, k := range sortedKeys(g.S.Cards[id].Counters) {
					n := g.S.Cards[id].Counters[k]
					if id == to || n <= 0 || a.P["CounterType"] != "All" && a.P["CounterType"] != k {
						continue
					}
					if a.P["CounterNum"] != "All" {
						n = g.chooseN(rc.you, "number", fmt.Sprintf("%s: move how many %s counters from %s?", g.name(rc.src.I), counterName(k), g.name(id)), g.ref(id), upTo(n))
					}
					if n > 0 {
						g.addCounters(id, k, -n)
						g.addCounters(to, k, n)
					}
				}
			}
		}
		return
	}
	from, to := g.defined(rc, a.P.or("Source", "Targeted")), g.permanents(rc, a, "Self")
	if !a.P.has("Source") {
		to = nil
		for _, r := range g.defined(rc, a.P.or("Defined", "Self")) {
			if g.onField(r) {
				to = append(to, r.I)
			}
		}
		if !a.P.has("Defined") && a.P["TargetMin"] == "2" { // from the first target onto the second
			if to = nil; len(from) == 2 && g.onField(from[1]) {
				from, to = from[:1], []int{from[1].I}
			}
		}
	}
	if len(from) != 1 || len(to) != 1 || from[0].K != "c" {
		return
	}
	cnt := g.S.Cards[from[0].I].Counters
	if l := g.lastOf(from[0]); l != nil {
		cnt = l.Counters
	}
	kind := a.P["CounterType"]
	if kind == "Any" && a.P["CounterNum"] == "Any" {
		kind = "All" // as many of each as one likes
	} else if kind == "Any" {
		ks := slices.DeleteFunc(sortedKeys(cnt), func(k string) bool { return cnt[k] <= 0 })
		if len(ks) == 0 {
			return
		}
		kind = g.kindOf(rc.you, g.name(from[0].I)+": move which counter?", rc.src, ks)
	}
	total := 0
	if a.P.is("RememberAmount") {
		defer func() { g.setVar(rc.src, "RememberedNumber", total) }()
	}
	for _, k := range sortedKeys(cnt) {
		if t := kind; t != "All" && t != k {
			continue
		}
		n := cnt[k]
		if v := a.P.or("CounterNum", "1"); v == "Any" {
			n = g.chooseN(rc.you, "number", fmt.Sprintf("%s: move how many %s counters?", g.name(rc.src.I), counterName(k)), rc.src, upTo(n))
		} else if v != "All" {
			n = min(n, g.amount(rc, v))
		}
		g.addCounters(to[0], k, n)
		total += n
		if g.onField(from[0]) {
			g.addCounters(from[0].I, k, -n)
		}
	}
}

// proliferate is the effect Proliferate.
func (g *Game) proliferate(rc *rctx, a *Ability) {
	e := Event{Mode: "Proliferate", Player: rc.you, N: g.amount(rc, a.P.or("Amount", "1"))}
	if !g.replace(&e) {
		return
	}
	for range e.N {
		var ids []int
		for _, id := range g.S.Field {
			if len(g.S.Cards[id].Counters) > 0 {
				ids = append(ids, id)
			}
		}
		for _, id := range g.chooseCards(rc.you, ids, 0, len(ids), "proliferate", "Proliferate", false) {
			for _, k := range sortedKeys(g.S.Cards[id].Counters) {
				g.addCounters(id, k, 1)
			}
			if a.P.is("RememberPut") {
				g.remember(rc, g.ref(id))
			}
		}
		for p := range g.S.Players {
			pl := &g.S.Players[p]
			if p != rc.you && pl.Poison > 0 {
				g.playerCounters(p, "POISON", 1)
			}
			for _, k := range sortedKeys(pl.Counters) {
				if (p == rc.you) == (k != "RAD") {
					g.playerCounters(p, k, 1)
				}
			}
		}
		g.trigger(Event{Mode: "Proliferate", Player: rc.you})
	}
}

// addOrRemoveCounter is the effect AddOrRemoveCounter.
func (g *Game) addOrRemoveCounter(rc *rctx, a *Ability) {
	p := rc.you
	for _, r := range g.defined(rc, a.P["DefinedPlayer"]) {
		p = r.I
	}
	n := g.amount(rc, a.P.or("CounterNum", "1"))
	for _, r := range g.subjects(rc, a, "Self") {
		if !g.same(r) || !g.optional(rc, a, p) {
			continue
		}
		kinds := names(a.P["CounterType"])
		if a.P.is("EachExistingCounter") {
			kinds = sortedKeys(g.S.Cards[r.I].Counters)
		} else if len(kinds) == 0 { // one of those that are on it
			if kinds = sortedKeys(g.S.Cards[r.I].Counters); len(kinds) > 1 {
				i := g.chooseN(p, "counter", g.name(rc.src.I)+": choose a counter on "+g.name(r.I), r, kinds)
				kinds = kinds[i : i+1]
			}
		}
		for _, k := range kinds {
			if g.S.Cards[r.I].Counters[k] == 0 || g.chooseN(p, "mode", g.name(r.I)+": "+strings.ToLower(k)+" counters", r, []string{"Add", "Remove"}) == 0 {
				g.addCounters(r.I, k, n)
			} else {
				g.addCounters(r.I, k, -min(n, g.S.Cards[r.I].Counters[k]))
			}
		}
	}
}

// removeCounters is both RemoveCounter and RemoveCounterAll. "Any" for the kind
// or the number leaves it to the player.
func (g *Game) removeCounters(rc *rctx, a *Ability) {
	kind, num := a.P.or("CounterType", "Any"), a.P.or("CounterNum", "1")
	if a.API == "RemoveCounterAll" || kind == "All" {
		num = a.P.or("CounterNum", "All")
	}
	if onPlayers[kind] {
		for _, p := range g.players(rc, a, "You") {
			n := g.playerCounter(p, kind)
			if num != "All" {
				n = min(n, g.amount(rc, num))
			}
			g.playerCounters(p, kind, -n)
		}
		return
	}
	var ids []int
	if f, ok := a.P["ValidCards"]; ok {
		ids = slices.Clone(g.matching(rc, f, zoneNames[a.P.or("ValidZone", "Battlefield")]))
	} else if f, ok := a.P["Choices"]; ok {
		for _, id := range g.matching(rc, f, zoneNames[a.P.or("ChoiceZone", "Battlefield")]) {
			if len(g.S.Cards[id].Counters) > 0 && (kind == "Any" || g.S.Cards[id].Counters[kind] > 0) {
				ids = append(ids, id)
			}
		}
		if num != "Any" {
			most := g.amount(rc, a.P.or("ChoiceNum", "1"))
			if a.P.is("ChoiceOptional") && !a.P.has("ChoiceNum") { // from any number of them
				most = len(ids)
			}
			if len(ids) < most && a.P.has("ChoiceNum") && !a.P.is("ChoiceOptional") {
				ids = nil // it takes that many
			}
			ids = g.chooseCards(rc.you, ids, ternary(a.P.is("ChoiceOptional"), 0, min(most, len(ids))), most, "uncounter", g.name(rc.src.I)+": remove counters from", false)
		}
	} else {
		for _, r := range g.subjects(rc, a, "Self") {
			if g.same(r) {
				ids = append(ids, r.I)
			}
		}
	}
	total := 0
	if kind == "All" { // from a player as well
		for _, r := range g.subjects(rc, a, "Self") {
			for _, k := range sortedKeys(onPlayers) {
				if r.K == "p" {
					n := g.playerCounter(r.I, k)
					g.playerCounters(r.I, k, -n)
					total += n
				}
			}
		}
	}
	for _, id := range ids {
		take := func(k string, n int) {
			n = min(n, g.S.Cards[id].Counters[k])
			total += n
			g.addCounters(id, k, -n)
		}
		kinds := []string{kind}
		if kind == "Any" || kind == "All" || a.P.is("AllCounters") || a.P.is("AllCounterTypes") {
			kinds = sortedKeys(g.S.Cards[id].Counters)
		}
		switch {
		case num == "All" || a.P.is("AllCounters") || a.P.is("AllCounterTypes"):
			for _, k := range kinds {
				take(k, 1<<30)
			}
		case num == "Any" || a.P.is("UpTo"):
			for _, k := range kinds {
				most := g.S.Cards[id].Counters[k]
				if num != "Any" {
					most = min(most, g.amount(rc, num)-total)
				}
				if most > 0 {
					take(k, g.chooseN(rc.you, "number", g.name(id)+": remove how many "+strings.ToLower(k)+" counters?", rc.src, upTo(most)))
				}
			}
		default:
			for n := g.amount(rc, num); n > 0; {
				kinds = slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return g.S.Cards[id].Counters[k] == 0 })
				if len(kinds) == 0 {
					break
				}
				if len(kinds) == 1 {
					take(kinds[0], n)
					break
				}
				take(g.kindOf(rc.you, g.name(id)+": remove which counter?", rc.src, kinds), 1)
				n--
			}
		}
	}
	if a.P.is("RememberRemoved") || a.P.is("RememberAmount") {
		g.setVar(rc.src, "RememberedNumber", total)
	}
	if a.P.is("RememberRemoved") { // each of them is something remembered
		g.setVar(rc.src, "RememberedCounters", g.notes(rc.src).Vars["RememberedCounters"]+total)
	} else if a.P.is("RememberAmount") && total > 0 { // only their number is, as one thing
		g.setVar(rc.src, "RememberedCounters", g.notes(rc.src).Vars["RememberedCounters"]+1)
	}
}

// moreCounters puts more counters of a kind that is already there on permanents and players.
func (g *Game) moreCounters(rc *rctx, a *Ability, n int) {
	for _, r := range g.subjects(rc, a, "Self") {
		var kinds []string
		put := func(k string) { g.addCounters(r.I, k, n) }
		if r.K == "p" {
			pl := &g.S.Players[r.I]
			if kinds = sortedKeys(pl.Counters); pl.Poison > 0 {
				kinds = append(kinds, "POISON")
			}
			put = func(k string) { g.playerCounters(r.I, k, n) }
		} else if g.onField(r) {
			kinds = sortedKeys(g.S.Cards[r.I].Counters)
		}
		if len(kinds) == 0 {
			continue
		}
		if a.P.is("EachExistingCounter") {
			for _, k := range kinds {
				put(k)
			}
			continue
		}
		put(g.kindOf(rc.you, g.name(rc.src.I)+": put another counter of which kind?", rc.src, kinds))
	}
}
