package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Effects about what an ability consists of: parts, repetitions, and effects that last or come later.

func init() {
	api("DelayedTrigger", "Mode:text ThisTurn NextTurn Execute:sub RememberObjects:who RememberNumber", func(g *Game, rc *rctx, a *Ability) {
		l := Lasting{Item: g.laterItem(rc, a), Trigs: []string{a.Key}, Once: true, Turn: g.S.Turn, Until: ternary(a.P.is("ThisTurn"), "eot", "perm")}
		l.Item.Made = g.S.NextItem
		if a.P.is("RememberNumber") {
			l.Item.X = g.notes(rc.src).Vars["RememberedNumber"]
		}
		if a.P.has("DelayedTriggerDefinedPlayer") { // "on that player's next turn", whatever else it says
			l.Turn, l.Until = l.Turn+1, "perm"
		} else if a.P.is("NextTurn") {
			l.Turn++
		}
		if a.P["Mode"] == "ChangesZone" && a.P["RememberObjects"] == "Targeted" && a.P["Destination"] == "Battlefield" {
			// "Return target card to the battlefield. When it enters, …": it just has
			for i := len(g.S.Events) - 1; i >= 0 && len(l.Item.Own) == 1; i-- {
				if e := g.S.Events[i]; e.Mode == "ChangesZone" && e.To == Battlefield && e.Card != nil && *e.Card == l.Item.Own[0] {
					rc := g.lastingCtx(&l)
					g.pull(rc.def.trigger(a.Key), rc, e, &l)
					return
				}
			}
		}
		g.last(l)
	})
	api("ImmediateTrigger", "Execute:sub RememberObjects:who TriggerAmount:num RememberEach RememberDiscarded RememberSVarAmount:num PayMany:cost AnnounceMax:num", func(g *Game, rc *rctx, a *Ability) {
		it := g.laterItem(rc, a)
		if v, ok := a.P["PayMany"]; ok {
			n, most := 0, 60
			if a.P.has("AnnounceMax") {
				most = g.amount(rc, a.P["AnnounceMax"])
			}
			for n < most && g.offerCost(rc.you, rc.src.I, v, g.name(rc.src.I)+": "+payText(v)+ternary(n > 0, fmt.Sprintf(" again? (%d so far)", n), "?")) {
				n++
			}
			if it.X = n; n == 0 {
				return
			}
		}
		it.Exec = "V:" + a.P["Execute"]
		if a.P.is("RememberDiscarded") { // to pay for it
			it.Own = append(it.Own, rc.it.Paid...)
		}
		if v, ok := a.P["RememberSVarAmount"]; ok {
			it.X = g.amount(rc, v)
		}
		if a.P.is("RememberEach") {
			for _, r := range it.Own {
				x := it
				x.Own = []Ref{r}
				g.S.Waiting = append(g.S.Waiting, x)
			}
			return
		}
		for range g.amount(rc, a.P.or("TriggerAmount", "1")) {
			g.S.Waiting = append(g.S.Waiting, it)
		}
	})
	api("Effect", `StaticAbilities:stats ReplacementEffects:repls Triggers:trigs RememberObjects,RememberLKI:who Duration:dur ExileOnLost ExileOnMoved,ForgetOnMoved:text ForgetOnCast:valid
		Name,Image,Stackable,Boon,sVars:text ImprintOnHost EffectOwner:who ImprintCards:who SetChosenNumber:num ForgetCounter:counter Abilities:subs`, (*Game).doEffect)
	api("Cleanup", "ClearCoinFlips ClearRemembered,ClearImprinted,ClearChosenCard,ClearChosenPlayer,ClearChosenColor,ClearChosenType,ClearNamedCard ClearTriggered:text ForgetDefined:who", (*Game).cleanup)
	api("GenericChoice", "Choices:subs Secretly ShowChoice,ChoicePrompt,AILogic:text TempRemember:text FallbackAbility:sub AtRandom SetChosenMode LockInText DamageMap Guess", (*Game).genericChoice)
	api("RepeatEach", `RepeatSubAbility:sub RepeatPlayers:who RepeatSpellAbilities:stackspells RepeatCards:valid DefinedCards:who Zone:zone UseImprinted ChangeZoneTable,DamageMap,LoseLifeMap,StartingWith,ChooseOrder:text
		RepeatOptionalForEachPlayer RepeatOptionalMessage:text ClearRememberedBeforeLoop ClearRemembered RepeatTargeted,RepeatTypesFrom:who AmountFromVotes`, (*Game).repeatEach)
	api("Repeat", "RepeatSubAbility:sub MaxRepeat:num RepeatCheckSVar:num RepeatSVarCompare:cmp RepeatOptional RepeatDefined:who RepeatPresent:valid RepeatCompare:cmp", (*Game).doRepeat)
	api("Branch", "BranchConditionSVar:num BranchConditionSVarCompare:cmp TrueSubAbility,FalseSubAbility:sub", func(g *Game, rc *rctx, a *Ability) {
		k := "FalseSubAbility"
		if compare(g, rc, g.amount(rc, a.P["BranchConditionSVar"]), a.P.or("BranchConditionSVarCompare", "GE1")) {
			k = "TrueSubAbility"
		}
		if n := a.P[k]; n != "" {
			g.runSub(rc, "V:"+n)
		}
	})
	api("ReplaceEffect", replaceParams, func(g *Game, rc *rctx, a *Ability) {
		if e := rc.it.rep; e != nil && a.P["VarName"] == "Affected" {
			e.upd = true
			for _, r := range g.defined(rc, a.P["VarValue"]) { // if that has gone, the damage stays where it was
				if r.K == "p" && !g.S.Players[r.I].Out || r.K == "c" && g.onField(r) {
					e.Target = &r
					break
				}
			}
		} else if e != nil && a.P["VarName"] == "Ignore" { // the lowest of the dice
			e.Item++
		} else if e != nil {
			e.N, e.upd = g.amount(rc, a.P["VarValue"]), true
		}
	})
	api("Charm", "Choices:subs CharmNum,MinCharmNum:num ChoiceRestriction:ThisTurn|ThisGame CanRepeatModes AdditionalDescription:text Random", nil)
	api("TargetOnly", "Origin:zone RememberObjects,ImprintCards:who Choices:text", func(g *Game, rc *rctx, a *Ability) {
		if v, ok := a.P["ImprintCards"]; ok {
			g.imprint(rc, g.defined(rc, v)...)
		}
		if v, ok := a.P["RememberObjects"]; ok {
			g.remember(rc, g.defined(rc, v)...)
		}
	})
	api("Nothing", "", func(*Game, *rctx, *Ability) {})
	api("ChaosEnsues", "", func(*Game, *rctx, *Ability) {}) // which takes planes
	api("VillainousChoice", "Choices:subs", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.trigger(Event{Mode: "FacesDilemma", Player: p})
		}
		effects["GenericChoice"].run(g, rc, a.cloneWith("TempRemember", "Chooser"))
	})
	api("Bookkeeping", "RememberObjects,ForgetObjects,ImprintCards,ForgetImprinted:who RememberAll:valid RememberZone:zone NoteNumber:num NoteCards:Self NoteCardsFor,ClearNotedCardsFor:text", (*Game).bookkeeping)
	api("Learn", "", func(g *Game, rc *rctx, a *Ability) { // without a sideboard to fetch a Lesson from
		for _, p := range g.players(rc, a, "You") {
			if !g.replace(&Event{Mode: "Learn", Player: p}) {
				continue
			}
			for _, id := range g.chooseCards(p, g.S.Players[p].Hand, 0, 1, "discard", "Learn: you may discard a card to draw a card", true) {
				g.discard(id)
				g.draw(p, 1)
			}
		}
	})
	api("StoreSVar", "SVar:text VarIs:num", func(g *Game, rc *rctx, a *Ability) { g.setVar(rc.src, a.P["SVar"], g.amount(rc, a.P["VarIs"])) })
	api("PermanentCreature", "", noEffect) // the line only says what else the spell costs
	api("PermanentNoncreature", "", noEffect)
}

// doEffect is the effect Effect.
func (g *Game) doEffect(rc *rctx, a *Ability) {
	var imp []Ref
	if v, ok := a.P["ImprintCards"]; ok {
		imp = slices.Clone(g.defined(rc, v))
		g.note(rc.src).Imp = imp
	}
	if v, ok := a.P["SetChosenNumber"]; ok {
		g.note(rc.src).N = g.amount(rc, v)
	}
	keys := func(p string) (out []string) {
		for _, n := range names(a.P[p]) {
			out = append(out, "V:"+n)
		}
		return
	}
	it := *rc.it
	it.Kind, it.Src, it.Def, it.Eff, it.Own, it.Imp, it.Parts, it.rep = "effect", rc.src, a.Def.Key, 1, nil, imp, nil, nil
	it.X, it.Hue = g.amount(rc, "Count$xPaid"), g.hue(rc)
	if n := g.picked(rc); len(n.Cards) > 0 || n.Player > 0 || len(n.Vars) > 0 || n.Name != "" {
		it.Kept = &Notes{Cards: slices.Clone(n.Cards), Player: n.Player, Name: n.Name, Vars: n.Vars}
	}
	if d, ok := a.P["RememberLKI"]; ok {
		it.Own = slices.Clone(g.defined(rc, d))
	}
	if d, ok := a.P["RememberObjects"]; ok {
		if it.Own = slices.Clone(g.defined(rc, d)); len(it.Own) == 0 && (a.P.has("ForgetOnMoved") || a.P.has("ExileOnMoved") || a.P.has("ForgetCounter")) {
			return // it would be about nothing
		}
		now := strings.Contains(d, "LKI") || a.P["ForgetOnMoved"] == "Graveyard" // it is about the card where it is
		leaves := func(r Ref) bool {                                             // or where it is about to go
			e := rc.it.rep
			return e != nil && e.Mode == "Moved" && e.upd && e.To != Battlefield && r == *e.Card
		}
		for i, r := range it.Own {
			if x := g.followed(rc, r); x != r {
				it.Own[i] = x
				if k := slices.Index(it.Imp, r); k >= 0 && r == rc.src {
					it.Imp[k] = x
				}
			} else if now && g.moved(r) || leaves(r) {
				it.Own[i] = r.next()
			}
		}
	}
	l := Lasting{Item: it, Stats: keys("StaticAbilities"), Trigs: keys("Triggers"), Repls: keys("ReplacementEffects"), Abils: keys("Abilities"), Name: a.P["Name"], Need: a.P["ForgetCounter"], Follow: strings.Contains(a.P["ExileOnMoved"], "Stack") || !a.P.has("ExileOnMoved") && a.P.or("ForgetOnMoved", "Exile") == "Exile"}
	for _, k := range l.Trigs { // "when you cast it this turn"
		if t := a.Def.trigger(k); t != nil && t.Mode == "SpellCast" && strings.HasPrefix(t.P["ValidCard"], "Card.IsRemembered") {
			l.Follow = true
		}
	}
	if f := a.P["ForgetOnCast"]; f != "False" {
		l.Cast = f // it is about the next spell
	}
	switch d := durations[a.P["Duration"]]; d {
	case "host", "eothost", "hostctl":
		if !g.onField(rc.src) {
			return
		}
		l.While, l.Until = refp(rc.src), ternary(d == "eothost", "eot", "perm")
		if d == "hostctl" {
			l.Hold = rc.you + 1
		}
	case "hosttap":
		if !g.onField(rc.src) || !g.S.Cards[rc.src.I].Tapped {
			return
		}
		l.While, l.Tapped, l.Until = refp(rc.src), true, "perm"
	case "tgttap":
		ts := g.defined(rc, "Targeted")
		if len(ts) != 1 || !g.onField(ts[0]) || !g.S.Cards[ts[0].I].Tapped {
			return
		}
		l.While, l.Tapped, l.Until = &ts[0], true, "perm"
	default:
		l.Until = d
	}
	for _, r := range g.defined(rc, a.P.or("EffectOwner", "You")) {
		if r.K == "p" {
			l.Item.Ctrl = r.I
			g.last(l)
			if a.P.is("ImprintOnHost") { // to be able to end it
				g.imprint(rc, Ref{K: "e", I: g.S.Lasting[len(g.S.Lasting)-1].ID})
			}
		}
	}
}

// cleanup is the effect Cleanup.
func (g *Game) cleanup(rc *rctx, a *Ability) {
	if a.P.is("ClearCoinFlips") {
		for p := range g.S.Players {
			g.setVar(rc.src, "tails:"+strconv.Itoa(p), 0)
		}
	}
	if a.P.is("ClearRemembered") {
		g.memo(rc, func([]Ref) []Ref { return nil })
		if g.notes(rc.src).Vars["RememberedCounters"] != 0 {
			g.setVar(rc.src, "RememberedCounters", 0)
		}
		if g.notes(rc.src).Vars["RememberedNumber"] != 0 {
			g.setVar(rc.src, "RememberedNumber", 0)
		}
	}
	if d, ok := a.P["ForgetDefined"]; ok {
		gone := g.defined(rc, d)
		g.memo(rc, func(m []Ref) []Ref {
			return slices.DeleteFunc(m, func(r Ref) bool { return slices.Contains(gone, r) })
		})
	}
	if rc.src.K != "c" {
		return
	}
	n := g.note(rc.src)
	if a.P.is("ClearImprinted") {
		g.imprints(rc, func([]Ref) []Ref { return nil })
	}
	if a.P.is("ClearChosenCard") {
		n.Cards = nil
	}
	if a.P.is("ClearChosenPlayer") {
		n.Player = 0
	}
	if a.P.is("ClearChosenColor") {
		n.Color = 0
	}
	if a.P.is("ClearChosenType") {
		n.Type = ""
	}
	if a.P.is("ClearNamedCard") {
		n.Name = ""
	}
}

// genericChoice is the effect GenericChoice.
func (g *Game) genericChoice(rc *rctx, a *Ability) {
	for _, p := range g.players(rc, a, "You") {
		var keys, labels []string
		for _, n := range names(a.P["Choices"]) {
			x := a.Def.Ability("V:" + n)
			y := *rc
			y.you = p
			if !a.P.is("Guess") && !g.conditionOK(rc, x.P) || !g.targetable(rc.you, rc.src.I, x, true) {
				continue
			}
			if u, ok := x.P["UnlessCost"]; ok && x.P.is("UnlessSwitched") {
				if c, err := parseCost(u); err == nil && !g.canPay(p, rc.src.I, c, nil) {
					continue
				}
			}
			keys = append(keys, "V:"+n)
			labels = append(labels, g.called(x.says(), rc.src.I))
		}
		if len(keys) == 0 {
			if f := a.P["FallbackAbility"]; f != "" {
				g.runSub(rc, "V:"+f)
			}
			continue
		}
		i := 0
		if a.P.is("AtRandom") {
			i = g.S.rand(len(keys))
		} else {
			i = g.chooseN(p, "mode", g.name(rc.src.I)+": "+g.called(a.P.or("ChoicePrompt", "choose"), rc.src.I), rc.src, labels)
		}
		if a.P.is("SetChosenMode") {
			g.setVar(rc.src, "mode:"+keys[i][2:], 1)
		}
		if a.P.has("TempRemember") {
			g.remember(rc, PlayerRef(p))
		}
		g.runSub(rc, keys[i])
		if a.P.has("TempRemember") {
			g.memo(rc, func(m []Ref) []Ref {
				return slices.DeleteFunc(m, func(r Ref) bool { return r == PlayerRef(p) })
			})
		}
	}
}

// repeatEach is the effect RepeatEach.
func (g *Game) repeatEach(rc *rctx, a *Ability) {
	if v, ok := a.P["RepeatTypesFrom"]; ok { // once for each card type among those
		var in []*Chars
		for _, r := range g.defined(rc, v) {
			if r.K == "c" {
				in = append(in, g.charsLast(r))
			}
		}
		was := g.notes(rc.src).Type
		for _, t := range slices.DeleteFunc(slices.Clone(cardTypes), func(t string) bool {
			return !slices.ContainsFunc(in, func(c *Chars) bool { return c.Is(t) })
		}) {
			g.note(rc.src).Type = t
			g.runSub(rc, "V:"+a.P["RepeatSubAbility"])
		}
		g.note(rc.src).Type = was
		return
	}
	var over []Ref
	if d, ok := a.P["RepeatPlayers"]; ok {
		over = g.defined(rc, d)
	} else if f, ok := a.P["RepeatSpellAbilities"]; ok {
		over = g.defined(rc, "ValidStack "+f)
	} else if d, ok := a.P["RepeatTargeted"]; ok {
		over = g.defined(rc, d)
	} else if d, ok := a.P["DefinedCards"]; ok {
		over = g.defined(rc, d)
	} else {
		for _, z := range strings.Split(a.P.or("Zone", "Battlefield"), ",") {
			over = append(over, g.refs(g.matching(rc, a.P.or("RepeatCards", "Card"), zoneNames[z]))...)
		}
	}
	over = slices.Clone(over)
	g.startWith(rc, a, over)
	if sub := a.Def.Ability("V:" + a.P["RepeatSubAbility"]); a.P.is("ChooseOrder") && len(over) > 1 && sub != nil && (sub.API == "Pump" || sub.API == "Play") { // elsewhere it hardly matters
		var ids []int
		for _, r := range over {
			ids = append(ids, r.I)
		}
		who := rc.you
		for _, r := range g.single(rc, g.defined(rc, sub.P["Controller"]), "") {
			who = r.I
		}
		over = g.refs(g.chooseFrom(Decision{Player: who, Why: "order", Prompt: g.name(rc.src.I) + ": in which order?", Min: len(ids), Max: len(ids), Source: &rc.src}, ids))
	}
	if a.P.is("ClearRememberedBeforeLoop") || a.P.is("ClearRemembered") {
		g.memo(rc, func([]Ref) []Ref { return nil })
	}
	for _, r := range over {
		if r.K == "p" && a.P.is("RepeatOptionalForEachPlayer") && !g.yes(r.I, "may", g.name(rc.src.I)+": "+a.P.or("RepeatOptionalMessage", "do it?"), rc.src, false) {
			continue
		}
		if a.P.is("AmountFromVotes") {
			g.setVar(rc.src, "Votes", g.notes(rc.src).Vars[votesFor(r)])
		}
		if a.P.is("UseImprinted") {
			g.imprints(rc, func([]Ref) []Ref { return []Ref{r} })
		} else {
			g.remember(rc, r)
		}
		g.runSub(rc, "V:"+a.P["RepeatSubAbility"])
		if a.P.is("UseImprinted") {
			g.imprints(rc, func([]Ref) []Ref { return nil })
		} else {
			g.memo(rc, func(m []Ref) []Ref {
				if i := slices.Index(m, r); i >= 0 {
					return slices.Delete(m, i, i+1)
				}
				return m
			})
		}
	}
}

// doRepeat is the effect Repeat.
func (g *Game) doRepeat(rc *rctx, a *Ability) {
	n := 100
	if v, ok := a.P["MaxRepeat"]; ok {
		n = min(n, g.amount(rc, v))
	}
	for i := 0; i < n; i++ {
		g.runSub(rc, "V:"+a.P["RepeatSubAbility"])
		if v, ok := a.P["RepeatCheckSVar"]; ok && !compare(g, rc, g.amount(rc, v), a.P.or("RepeatSVarCompare", "GE1")) {
			return
		}
		if f, ok := a.P["RepeatPresent"]; ok {
			n := 0
			if d, ok := a.P["RepeatDefined"]; ok {
				for _, r := range g.defined(rc, d) {
					if r.K == "c" && g.refMatches(getFilter(f), r, rc) {
						n++
					}
				}
			} else {
				n = g.countValid(rc, f, Battlefield)
			}
			if !compare(g, rc, n, a.P.or("RepeatCompare", "GE1")) {
				return
			}
		}
		if a.P.is("RepeatOptional") && !g.yes(rc.you, "may", "Repeat this process?", rc.src, false) {
			return
		}
	}
}

// bookkeeping is the effect Bookkeeping.
func (g *Game) bookkeeping(rc *rctx, a *Ability) {
	if v, ok := a.P["RememberObjects"]; ok {
		g.remember(rc, g.defined(rc, v)...)
	}
	if v, ok := a.P["RememberAll"]; ok {
		g.remember(rc, g.refs(g.matching(rc, v, zoneNames[a.P.or("RememberZone", "Battlefield")]))...)
	}
	without := func(l, gone []Ref) []Ref {
		return slices.DeleteFunc(slices.Clone(l), func(r Ref) bool { return slices.Contains(gone, r) })
	}
	if v, ok := a.P["ForgetObjects"]; ok {
		gone := g.defined(rc, v)
		g.memo(rc, func(m []Ref) []Ref { return without(m, gone) })
	}
	if v, ok := a.P["ImprintCards"]; ok {
		g.imprint(rc, g.defined(rc, v)...)
	}
	if v, ok := a.P["ForgetImprinted"]; ok {
		gone := g.defined(rc, v)
		g.imprints(rc, func(m []Ref) []Ref { return without(m, gone) })
	}
	if v, ok := a.P["NoteNumber"]; ok {
		g.setVar(rc.src, "NotedNumber", g.amount(rc, v))
	}
	if v, ok := a.P["NoteCardsFor"]; ok { // whoever is meant has chosen this, see Player.NotedFor...
		for _, p := range g.players(rc, a, "You") {
			g.setVar(rc.src, noted(v, p), 1)
		}
	}
	if v, ok := a.P["ClearNotedCardsFor"]; ok {
		for _, w := range strings.Split(v, ",") {
			for _, p := range g.players(rc, a, "You") {
				g.setVar(rc.src, noted(w, p), 0)
			}
		}
	}
}

// exileDying exiles what dies of the damage an effect is about to deal.
func (g *Game) exileDying(rc *rctx, a *Ability) {
	if d, ok := a.P["ReplaceDyingDefined"]; ok {
		if rs := g.defined(rc, d); len(rs) > 0 {
			g.last(Lasting{Item: Item{Def: "rules", Src: rc.src, Ctrl: rc.you, Own: slices.Clone(rs), Eff: 1}, Repls: []string{"V:ExileDying"}, Until: "eot"})
		}
	}
}

const replaceParams = "VarName:Ignore|Affected|DamageAmount|LifeGained|Amount|Num|Number|TokenNum|CounterNum VarValue:newvalue VarType:Amount|Card|Player|GameEntity"

func noEffect(*Game, *rctx, *Ability) {}
