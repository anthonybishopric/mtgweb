package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type effect struct {
	spec spec // the parameters it understands, besides the common ones
	run  func(g *Game, rc *rctx, a *Ability)
}

// effects implements Forge's ability types. A card that uses a type or a
// parameter that is not declared here is rejected by Validate.
var effects = map[string]effect{}

func api(name, params string, run func(g *Game, rc *rctx, a *Ability)) {
	effects[name] = effect{parseSpec(params), run}
}

// cloneWith copies an ability with some parameters changed, for effects that are
// defined in terms of another.
func (a *Ability) cloneWith(kv ...string) *Ability {
	b := *a
	b.P = Params{}
	for k, v := range a.P {
		b.P[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		if kv[i+1] == "" {
			delete(b.P, kv[i])
		} else {
			b.P[kv[i]] = kv[i+1]
		}
	}
	return &b
}

// share is how much of a divided amount the i-th target gets.
func share(rc *rctx, a *Ability, i, n int) int {
	if d := rc.it.Parts[rc.part].Div; a.P.has("DividedAsYouChoose") && i < len(d) {
		return d[i]
	}
	return n
}

// optional asks a player whether to do something, if it is optional.
func (g *Game) optional(rc *rctx, a *Ability, p int) bool {
	return !a.P.has("Optional") || g.yes(p, "may", g.name(rc.src.I)+": "+optionText(g, rc, a)+"?", rc.src, false)
}

const copyParams = ` NewName:text AddTypes:types AddKeywords,PumpKeywords:kw SetPower,SetToughness:num NonLegendary SetColor,AddColors:colors SetCreatureTypes:types
	AddTriggers:trigs AddAbilities:subs AddStaticAbilities:stats AddReplacementEffects:repls AddSVars:text ChoiceTitle:text `

// copyChanges is the "except it's a Zombie in addition to its other types" part of a copy.
func (g *Game) copyChanges(rc *rctx, a *Ability) (e Effect) {
	p := a.P
	kw := p["AddKeywords"]
	if k := p["PumpKeywords"]; k != "" {
		kw = strings.Trim(kw+" & "+k, " &")
	}
	k, text, extra := splitKeywords(kw)
	e = Effect{Copy: true, Until: "perm", By: rc.you, KW: k, Text: text, Types: names(p["AddTypes"]), NonLeg: p.is("NonLegendary")}
	e.Name = p["NewName"]
	e.Grants = append(extra, grants(a.Def, p, "AddAbilities", "AddTriggers", "AddStaticAbilities", "AddReplacementEffects")...)
	if t := p["SetCreatureTypes"]; t != "" {
		e.Drop, e.Types = true, append(e.Types, names(t)...)
	}
	if c := p["SetColor"]; c != "" {
		e.Paint, e.Color = true, parseColors(c)
	} else if c := p["AddColors"]; c != "" {
		e.Color = parseColors(c)
	}
	e.NoCard, e.Drop = p.is("RemoveCardTypes"), e.Drop || p.is("RemoveSubTypes")
	if p.is("DoesntHaveThisAbility") {
		e.NoTrig = rc.it.Def + "|" + rc.it.TKey
	}
	if p.has("SetPower") || p.has("SetToughness") {
		e.Set, e.P, e.T = true, g.amount(rc, p.or("SetPower", "0")), g.amount(rc, p.or("SetToughness", "0"))
	}
	return
}

// changes reports whether a copy effect makes the copy any different.
func (e *Effect) changes() bool {
	return e.KW != 0 || len(e.Text)+len(e.Types)+len(e.Grants) > 0 || e.NonLeg || e.Name != "" || e.Drop || e.Paint || e.Color != 0 || e.Set || e.NoCard || e.NoTrig != ""
}

// copiedOver reports whether what a copy effect changed no longer counts, because
// its permanent has since become a copy of something else.
func (g *Game) copiedOver(e *Effect) bool {
	return slices.ContainsFunc(g.S.Effects, func(x Effect) bool { return x.Over >= e.TS && x.Ref == e.Ref })
}

// copiedFrom is what a copy of r is: its definition, and the changes that r's own copy effect made.
func (g *Game) copiedFrom(r Ref) (def string, fx []Effect) {
	def = g.charsLast(r).Def
	if was := g.mixed[r.I]; was != "" && g.S.Cards[r.I].Zone == Library {
		def = was // it was shuffled away by what makes the copy
	}
	for _, e := range g.S.Effects {
		if e.Copy && e.Ref == r && !g.copiedOver(&e) {
			e.Until, e.Was, e.Over = "perm", nil, 0
			fx = append(fx, e)
		}
	}
	return
}

func (g *Game) valids(rc *rctx, a *Ability, f string) []int {
	z := strings.Split(a.P.or("ZoneOf", "Battlefield"), ",")
	var ids []int
	for _, x := range z {
		ids = append(ids, g.matching(rc, f, zoneNames[x])...)
	}
	return ids
}

func init() {
	api("DealDamage", "Radiance NumDmg:num DamageSource:who DividedAsYouChoose:num DamageMap RememberDamaged,RememberAmount ReplaceDyingDefined:who NoPrevention:text ExcessDamage:who ExcessDamageCondition:valid ExcessSVar:text ExcessSVarCondition:valid DivideEvenly:RoundedDown DividerOnResolution:who", func(g *Game, rc *rctx, a *Ability) {
		over := 0
		if v, ok := a.P["ExcessSVar"]; ok {
			defer func() { g.setVar(rc.src, v, over) }()
		}
		if a.P.is("NoPrevention") {
			g.sure = true
			defer func() { g.sure = false }()
		}
		n := g.amount(rc, a.P["NumDmg"])
		src := rc.src
		if d, ok := a.P["DamageSource"]; ok {
			if rs := g.defined(rc, d); len(rs) > 0 {
				src = rs[0]
			}
		}
		total := 0
		if a.P.is("RememberAmount") {
			defer func() { g.setVar(rc.src, "RememberedNumber", total) }()
		}
		to := g.radiant(rc, a, g.subjects(rc, a, "Self"))
		if a.P.has("DivideEvenly") && len(to) > 0 { // among the targets that are still legal
			n /= len(to)
		}
		var parts []int
		if v, ok := a.P["DividerOnResolution"]; ok { // among any number of them
			by := rc.you
			for _, r := range g.defined(rc, v) {
				by = r.I
			}
			var can []int
			for _, r := range to {
				if g.onField(r) {
					can = append(can, r.I)
				}
			}
			most := max(0, min(n, len(can)))
			to = g.refs(g.chooseCards(by, can, min(1, most), most, "divide", g.name(rc.src.I)+": what is dealt the damage?", true))
			x := *rc.it
			x.Ctrl = by
			parts = g.divide(&x, to, n, false)
		}
		for i, r := range to {
			k, rest := share(rc, a, i, n), 0
			if parts != nil {
				k = parts[i]
			}
			if a.P.has("ExcessDamage") && r.K == "c" && g.onField(r) && (!a.P.has("ExcessDamageCondition") || g.refMatches(getFilter(a.P["ExcessDamageCondition"]), src, rc)) {
				if room := g.room(src, r.I); k > room { // the rest goes to somebody else
					k, rest = room, k-room
				}
			}
			extra := g.damage(src, r, k, false)
			dealt := g.dealt > 0
			total += g.dealt
			if rest > 0 {
				for _, x := range g.defined(rc, a.P["ExcessDamage"]) {
					g.damage(src, x, rest, false)
					total += g.dealt
				}
			}
			if f, ok := a.P["ExcessSVarCondition"]; !ok || r.K == "c" && getFilter(f).card(g, r.I, rc) {
				over += extra
			}
			if dealt && a.P.is("RememberDamaged") {
				g.remember(rc, r)
			}
		}
		g.exileDying(rc, a) // those that it remembers, perhaps
	})
	api("DamageAll", "ReplaceDyingDefined:who NumDmg:num ValidCards,ValidPlayers:valid DamageSource:who DamageMap RememberDamaged", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["NumDmg"])
		src := rc.src
		if rs := g.defined(rc, a.P["DamageSource"]); len(rs) > 0 {
			src = rs[0]
		}
		if f, ok := a.P["ValidCards"]; ok {
			for _, r := range g.refs(g.among(rc, a, f, Battlefield)) {
				g.damage(src, r, n, false)
				if g.dealt > 0 && a.P.is("RememberDamaged") {
					g.remember(rc, r)
				}
			}
		}
		if f, ok := a.P["ValidPlayers"]; ok {
			for p := range g.S.Players {
				if getFilter(f).player(g, p, rc) {
					g.damage(src, PlayerRef(p), n, false)
				}
			}
		}
		g.exileDying(rc, a) // those that it remembers, perhaps
	})
	api("EachDamage", "EachToItself NumDmg:num DefinedDamagers:who ValidCards:valid DamageMap DamageDesc:text", func(g *Game, rc *rctx, a *Ability) {
		from := g.defined(rc, a.P["DefinedDamagers"])
		if strings.HasPrefix(a.P["DefinedDamagers"], "Targeted.") { // chosen for the parts before this one
			for i := range rc.part {
				x := *rc
				x.part = i
				for _, r := range g.defined(&x, a.P["DefinedDamagers"]) {
					if len(rc.it.Parts[i].Targets) > 0 && !slices.Contains(from, r) {
						from = append(from, r)
					}
				}
			}
		}
		if f, ok := a.P["ValidCards"]; ok {
			from = g.refs(g.matching(rc, f, Battlefield))
		}
		for _, s := range from {
			x := *rc
			x.src = s
			n := g.amount(&x, a.P["NumDmg"])
			if s.K == "c" {
				if a.P.is("EachToItself") {
					g.damage(s, s, n, false)
					continue
				}
				for _, r := range g.subjects(rc, a, "Targeted") {
					g.damage(s, r, n, false)
				}
			}
		}
	})
	api("DamageResolve", "", func(*Game, *rctx, *Ability) {}) // damage is dealt as each effect says so
	api("PreventDamage", "Amount:num DividedAsYouChoose:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["Amount"])
		for i, r := range g.subjects(rc, a, "Self") {
			g.addEffect(Effect{Ref: r, Shield: share(rc, a, i, n)}, rc, a)
		}
	})
	api("Fog", "", func(g *Game, rc *rctx, a *Ability) {
		g.last(Lasting{Item: Item{Def: "rules", Src: rc.src, Ctrl: rc.you, Eff: 1}, Repls: []string{"V:Fog"}, Until: "eot"})
	})
	api("Draw", "GiftDescription,NumCardsDesc:text Reveal:True|All Upto NumCards:num RememberDrawn:True|AllReplaced|AllDrawn Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("NumCards", "1"))
		for _, p := range g.players(rc, a, "You") {
			if !g.optional(rc, a, p) {
				continue
			}
			n := n
			if a.P.is("Upto") && n > 0 {
				n = g.chooseN(p, "number", g.name(rc.src.I)+": draw how many cards?", rc.src, upTo(n))
			}
			before := slices.Clone(g.S.Players[p].Hand)
			g.draw(p, n)
			got := slices.DeleteFunc(slices.Clone(g.S.Players[p].Hand), func(id int) bool { return slices.Contains(before, id) })
			if a.P.has("Reveal") {
				g.reveal(p, got, 0)
			}
			if a.P.has("RememberDrawn") {
				g.remember(rc, g.refs(got)...)
			}
		}
	})
	api("GainLife", "LifeAmount:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["LifeAmount"])
		for _, p := range g.players(rc, a, "You") {
			g.gainLife(p, n)
		}
	})
	api("LoseLife", "LifeAmount:num", func(g *Game, rc *rctx, a *Ability) {
		n, sum := g.amount(rc, a.P["LifeAmount"]), 0
		for _, p := range g.players(rc, a, "You") {
			was := g.S.Players[p].Lost
			g.loseLife(p, n)
			sum += g.S.Players[p].Lost - was
		}
		if _, ok := g.rcDef(rc).SVars["AFLifeLost"]; ok { // "you gain life equal to the life lost this way"
			g.setVar(rc.src, "AFLifeLost", sum)
		}
	})
	api("SetLife", "LifeAmount:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["LifeAmount"])
		for _, p := range g.players(rc, a, "You") {
			g.setLife(p, n)
		}
	})
	api("ExchangeLife", "RememberDifference,RememberOwnLoss", func(g *Game, rc *rctx, a *Ability) {
		ps := g.players(rc, a, "Opponent")
		if len(ps) == 1 {
			ps = append(ps, rc.you)
		}
		if len(ps) == 2 {
			x, y := g.S.Players[ps[0]].Life, g.S.Players[ps[1]].Life
			mine := g.S.Players[rc.you].Life
			g.setLife(ps[0], y)
			g.setLife(ps[1], x)
			if a.P.is("RememberDifference") {
				g.setVar(rc.src, "RememberedNumber", max(x-y, y-x))
			} else if a.P.is("RememberOwnLoss") {
				g.setVar(rc.src, "RememberedNumber", max(0, mine-g.S.Players[rc.you].Life))
			}
		}
	})
	api("Poison", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.playerCounters(p, "POISON", g.amount(rc, a.P["Num"]))
		}
	})
	api("WinsGame", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			if g.replace(&Event{Mode: "GameWin", Player: p}) {
				g.finish(p, g.S.Players[p].Name+" won with "+g.name(rc.src.I))
			}
		}
	})
	api("LosesGame", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			if g.loses(p, "SpellEffect") {
				g.lose(map[int]string{p: g.S.Players[p].Name + " lost to " + g.name(rc.src.I)})
			}
		}
	})
	api("GameDrawn", "", func(g *Game, rc *rctx, a *Ability) { g.finish(-1, "The game is a draw") })
	api("AddTurn", "GiftDescription:text NumTurns:num SkipUntap ExtraTurnDelayedTrigger:trigs ExtraTurnDelayedTriggerExecute:sub", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			n := g.amount(rc, a.P["NumTurns"])
			g.S.Players[p].Extra += n
			for i := range g.S.Lasting { // the turn added last comes first
				if l := &g.S.Lasting[i]; l.Late && l.Turn > g.S.Turn {
					l.Turn += n
				}
			}
			if t, ok := a.P["ExtraTurnDelayedTrigger"]; ok {
				for i := range n {
					g.last(Lasting{Item: g.laterItem(rc, a), Trigs: []string{"V:" + t}, Once: true, Turn: g.S.Turn + 1 + i, Until: "perm", Late: true})
				}
			}
			if a.P.is("SkipUntap") {
				g.S.Players[p].Drowsy += g.amount(rc, a.P["NumTurns"])
			}
		}
	})
	api("Destroy", "NoRegen RememberDestroyed RememberLKI:text", func(g *Game, rc *rctx, a *Ability) {
		g.destroyed(rc, a, g.permanents(rc, a, "Self"))
	})
	api("DestroyAll", "ValidCards:valid NoRegen RememberDestroyed Hidden Zone:Battlefield", func(g *Game, rc *rctx, a *Ability) {
		g.destroyed(rc, a, g.among(rc, a, a.P["ValidCards"], Battlefield))
	})
	api("Regenerate", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			g.addEffect(Effect{Ref: g.ref(id), Regen: true}, rc, a)
		}
	})
	api("Regeneration", "", func(g *Game, rc *rctx, a *Ability) { // now, in place of being destroyed
		for _, r := range g.subjects(rc, a, "ReplacedCard") {
			if g.onField(r) {
				g.mend(r.I)
			}
		}
	})
	api("RegenerateAll", "ValidCards:valid", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.matching(rc, a.P["ValidCards"], Battlefield) {
			g.addEffect(Effect{Ref: g.ref(id), Regen: true}, rc, a)
		}
	})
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
	api("ImmediateTrigger", "Execute:sub RememberObjects:who TriggerAmount:num RememberEach RememberDiscarded RememberSVarAmount:num", func(g *Game, rc *rctx, a *Ability) {
		it := g.laterItem(rc, a)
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
		Name,Image,Stackable,Boon,sVars:text ImprintOnHost EffectOwner:who ImprintCards:who SetChosenNumber:num ForgetCounter:counter Abilities:subs`, func(g *Game, rc *rctx, a *Ability) {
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
			for i, r := range it.Own { // it was exiled just before, or to pay for this
				if r.K == "c" && g.carried(rc, r) {
					it.Own[i].Z++
					continue
				}
				if r == rc.src && slices.Contains(rc.it.Paid, r) && g.S.Cards[r.I].Z == r.Z+1 {
					it.Own[i].Z++
					if k := slices.Index(it.Imp, r); k >= 0 {
						it.Imp[k].Z++
					}
				}
			}
			if strings.Contains(d, "LKI") || a.P["ForgetOnMoved"] == "Graveyard" { // it is about the card where it is now
				for i, r := range it.Own {
					if r.K == "c" && g.S.Cards[r.I].Z == r.Z+1 {
						it.Own[i].Z++
					}
				}
			}
			if e := rc.it.rep; e != nil && e.Mode == "Moved" && e.upd && e.To != Battlefield {
				for i, r := range it.Own { // it is about to go there
					if r == *e.Card {
						it.Own[i].Z++
					}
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
	})
	api("Tap", "ETB RememberTapped CardChoices:valid AnyNumber ChoiceAmount:num ChoicePrompt:text", func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Self")
		if f, ok := a.P["CardChoices"]; ok {
			can := g.matching(rc, f, Battlefield)
			n := min(len(can), g.amount(rc, a.P.or("ChoiceAmount", "1")))
			ids = g.chooseCards(rc.you, can, ternary(a.P.is("AnyNumber"), 0, n), n, "tap", g.name(rc.src.I)+": "+g.called(a.P.or("ChoicePrompt", "tap a permanent"), rc.src.I), true)
		}
		for _, id := range ids {
			if a.P.is("ETB") { // it enters tapped, which is not becoming tapped
				g.S.Cards[id].Tapped = true
				g.touch()
				continue
			}
			g.tap(id)
			if a.P.is("RememberTapped") {
				g.remember(rc, g.ref(id))
			}
		}
	})
	api("Untap", "UntapUpTo,UntapExactly UntapType:valid Amount:num ETB:text", func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Self")
		if f, ok := a.P["UntapType"]; ok {
			var can []int
			for _, id := range g.matching(rc, f, Battlefield) {
				if g.S.Cards[id].Tapped {
					can = append(can, id)
				}
			}
			n := g.amount(rc, a.P.or("Amount", "1"))
			ids = g.chooseCards(rc.you, can, ternary(a.P.is("UntapUpTo"), 0, min(n, len(can))), n, "untap", g.name(rc.src.I)+": untap", false)
		}
		for _, id := range ids {
			g.untap(id)
		}
	})
	api("TapOrUntap", "Tapper:who", func(g *Game, rc *rctx, a *Ability) {
		who := rc.you
		for _, r := range g.defined(rc, a.P["Tapper"]) {
			who = r.I
		}
		for _, id := range g.permanents(rc, a, "Self") {
			if g.S.Cards[id].Tapped {
				if g.yes(who, "may", "Untap "+g.name(id)+"?", rc.src, false) {
					g.untap(id)
				}
			} else if g.yes(who, "may", "Tap "+g.name(id)+"?", rc.src, false) {
				g.tap(id)
			}
		}
	})
	api("TapAll", "ValidCards:valid RememberTapped", func(g *Game, rc *rctx, a *Ability) {
		ps := g.players(rc, a.cloneWith("ValidCards", ""), "Player")
		for _, id := range g.matching(rc, a.P["ValidCards"], Battlefield) {
			if slices.Contains(ps, g.S.Cards[id].Ctrl) {
				g.tap(id)
				if a.P.is("RememberTapped") {
					g.remember(rc, g.ref(id))
				}
			}
		}
	})
	api("UntapAll", "ValidCards:valid", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.among(rc, a, a.P["ValidCards"], Battlefield) {
			g.untap(id)
		}
	})
	api("Pump", "NumAtt,NumDef:numtimes KW:kw Duration:dur AtEOT:Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|Destroy|Hand|SacrificeCombat|ExileCombat RememberPumped KWChoice:kwlist ImprintCards:who CanBlockAmount:num CanBlockAny ReplaceDyingDefined:who DefinedKW:text PumpZone,SharedKeywordsZone:zone SharedRestrictions:valid LeaveBattlefield:Exile CounterNum:text", func(g *Game, rc *rctx, a *Ability) {
		if k := a.P["KW"]; a.P.has("DefinedKW") && strings.Contains(k, "ChosenPlayerUID") { // one for each of those players
			var ks []string
			for _, r := range g.defined(rc, a.P["DefinedKW"]) {
				if r.K == "p" {
					ks = append(ks, aboutPlayer(k, r.I, g.S.Players[r.I].Name))
				}
			}
			a = a.cloneWith("KW", strings.Join(ks, " & "))
		}
		g.exileDying(rc, a)
		ids := g.permanents(rc, a, "Self")
		if z, ok := a.P["PumpZone"]; ok {
			ids = nil
			for _, r := range g.subjects(rc, a, "Self") {
				if r.K == "c" && r == g.ref(r.I) && (zoneIn(z, g.S.Cards[r.I].Zone) || a.P["Defined"] == "ReplacedCard") { // that is on its way
					ids = append(ids, r.I)
				}
			}
		}
		if z, ok := a.P["SharedKeywordsZone"]; ok {
			a = a.cloneWith("KW", g.sharedKeywords(rc, a.P["KW"], z, a.P.or("SharedRestrictions", "Card")))
		}
		if v, ok := a.P["ImprintCards"]; ok {
			g.imprint(rc, g.defined(rc, v)...)
		}
		if v, ok := a.P["KWChoice"]; ok {
			ks := names(v)
			k := ks[g.chooseN(rc.you, "mode", g.name(rc.src.I)+": choose a keyword", rc.src, ks)]
			a = a.cloneWith("KW", strings.Trim(a.P["KW"]+" & "+k, " &"))
		}
		g.pump(rc, a, ids)
		if a.P.has("LeaveBattlefield") {
			for _, id := range ids {
				g.addEffect(Effect{Ref: g.ref(id), Grants: []Grant{{K: "R", Def: "rules", Key: "V:ExileLeaving"}}}, rc, a)
			}
		}
		if kw, text, _ := splitKeywords(g.fillKeyword(rc, a.P["KW"])); kw != 0 || text != nil {
			for _, r := range g.subjects(rc, a, "Self") {
				if r.K == "p" { // see playerKeywords
					g.addEffect(Effect{Ref: r, KW: kw, Text: text}, rc, a)
				}
			}
		}
		g.atEnd(rc, a.P["AtEOT"], g.refs(ids))
		if a.P.is("RememberPumped") {
			g.remember(rc, g.refs(ids)...)
		}
	})
	api("PumpAll", "NumAtt,NumDef:numtimes KW:kw ValidCards:valid PumpZone,SharedKeywordsZone:zone SharedRestrictions:valid Duration:dur RememberPumped", func(g *Game, rc *rctx, a *Ability) {
		if z, ok := a.P["SharedKeywordsZone"]; ok {
			a = a.cloneWith("KW", g.sharedKeywords(rc, a.P["KW"], z, a.P.or("SharedRestrictions", "Card")))
		}
		var ids []int
		for _, z := range strings.Split(a.P.or("PumpZone", "Battlefield"), ",") {
			ids = append(ids, g.among(rc, a, a.P["ValidCards"], zoneNames[z])...)
		}
		g.pump(rc, a, ids)
		if a.P.is("RememberPumped") {
			g.remember(rc, g.refs(ids)...)
		}
	})
	api("Debuff", "Keywords:kwbits Duration:dur", func(g *Game, rc *rctx, a *Ability) {
		k, _, _ := splitKeywords(a.P["Keywords"])
		for _, id := range g.permanents(rc, a, "Self") {
			g.addEffect(Effect{Ref: g.ref(id), LoseKW: k}, rc, a)
		}
	})
	api("Protection", "Radiance Gains:gains Choices:gains Duration:dur", func(g *Game, rc *rctx, a *Ability) {
		text := g.protections(rc, a)
		for _, r := range g.radiant(rc, a, g.refs(g.permanents(rc, a, "Self"))) {
			g.addEffect(Effect{Ref: r, Text: text}, rc, a)
		}
	})
	api("Blight", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Num", "1"))
		for _, p := range g.players(rc, a, "You") {
			ids := slices.DeleteFunc(slices.Clone(g.matching(rc, "Creature", Battlefield)), func(id int) bool { return g.S.Cards[id].Ctrl != p })
			for _, id := range g.chooseCards(p, ids, min(1, len(ids)), 1, "counter", fmt.Sprintf("Blight %d: put that many -1/-1 counters on", n), true) {
				g.addCounters(id, "M1M1", n)
			}
		}
	})
	api("ChooseEvenOdd", "", func(g *Game, rc *rctx, a *Ability) {
		g.note(rc.src).Name = []string{"Even", "Odd"}[g.chooseN(rc.you, "mode", g.name(rc.src.I)+": choose odd or even", rc.src, []string{"Even", "Odd"})]
	})
	api("HealDamage", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			g.S.Cards[id].Dmg, g.S.Cards[id].DT = 0, false
		}
	})
	api("EndOfTurn", "AtEOT:Sacrifice|Exile|Destroy|Hand ConditionActivationLimit:cmp", func(g *Game, rc *rctx, a *Ability) {
		if v, ok := a.P["ConditionActivationLimit"]; ok { // how often this ability was activated this turn
			key := g.abilityKey(rc.src.I, g.DB.Get(rc.it.Def).Ability(rc.it.Parts[0].Key))
			if !compare(g, rc, g.S.Cards[rc.src.I].Used[key], v) {
				return
			}
		}
		g.atEnd(rc, a.P["AtEOT"], g.refs(g.permanents(rc, a, "Self")))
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
	const animate = `Name:text RemoveTypes:types Power,Toughness:num Types:types Colors:colors Keywords:kw Duration:dur OverwriteColors RemoveCreatureTypes RemoveCardTypes RemoveAllAbilities RemoveLandTypes AddAllCreatureTypes HiddenKeywords:kw
		RememberAnimated LeaveBattlefield:Exile RemoveKeywords,CantHaveKeyword:kwbits Abilities:subs Triggers:trigs staticAbilities,StaticAbilities:stats Replacements:repls sVars:text AtEOT:Sacrifice|SacrificeCtrl|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|Destroy|Hand|SacrificeCombat|ExileCombat `
	api("Animate", animate, func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Self")
		for _, r := range g.subjects(rc, a, "Self") { // a spell keeps what it is given when it becomes a permanent
			if r.K != "c" || g.S.Cards[r.I].Z != r.Z && (a.P["Duration"] != "Perpetual" || g.onField(g.ref(r.I)) || !g.carried(rc, r)) {
				continue
			}
			if z := g.S.Cards[r.I].Zone; z != Battlefield && a.P["Duration"] == "Perpetual" || z == StackZone || z == Exile && slices.ContainsFunc(names(a.P["Triggers"]), func(k string) bool {
				t := a.Def.trigger("V:" + k)
				return t != nil && zoneIn(t.P["TriggerZones"], Exile)
			}) || slices.ContainsFunc(names(a.P.or("staticAbilities", a.P["StaticAbilities"])), func(k string) bool {
				x := a.Def.static("V:" + k)
				return x != nil && offField(x, z)
			}) {
				ids = append(ids, r.I)
			}
		}
		g.animate(rc, a, ids)
	})
	api("AnimateAll", animate+"ValidCards:valid", func(g *Game, rc *rctx, a *Ability) {
		g.animate(rc, a, g.among(rc, a, a.P["ValidCards"], Battlefield))
	})
	api("PutCounter", `ChoiceOptional Mandatory,DividedUpTo:text CounterType:counterhere CounterNum:num ETB:text DividedAsYouChoose:num Choices:valid ChoiceTitle:text ChoiceAmount:num Adapt,Bolster,Monstrosity:num EachFromSource:who EachExistingCounter MinChoiceAmount:num RememberAmount ForColor
		RememberPut RememberCards MarkAs:text Evolve Training Mentor CounterTypes:counter UpTo Placer,Chooser:who CounterNumPerDefined:num SharedKeywords:text SharedKeywordsDefined:who UniqueType RandomType TypeList:counter`, func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("PutCounterAll", "CounterType,CounterType2:counter CounterNum,CounterNum2:num ValidCards,ValidCards2:valid ValidZone:zone Placer:Controller|ThisTargetedPlayer RememberPut RememberAmount", func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("RemoveCounter", "CounterType:counterany CounterNum:numany RememberRemoved,RememberAmount Choices:valid ChoiceZone:zone ChoiceNum:num ChoiceOptional UpTo", (*Game).removeCounters)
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
	api("MoveCounter", "CounterType:counterall CounterNum:numany Source:who ValidSource,ValidDefined:valid", func(g *Game, rc *rctx, a *Ability) {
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
			if g.onField(from[0]) {
				g.addCounters(from[0].I, k, -n)
			}
		}
	})
	api("Token", `RememberOriginalTokens TokenScript:token TokenAmount:num TokenOwner:who TokenTapped RememberTokens TokenPower,TokenToughness:num TokenAttacking:whoflag AtEOT:Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|SacrificeCombat|ExileCombat
		PumpKeywords:kw PumpDuration:dur AttachedTo,TokenBlocking,TokenRemembered:who ImprintTokens GiftDescription,LockTokenScript:text WithCountersType:counter WithCountersAmount:num`, func(g *Game, rc *rctx, a *Ability) {
		fights := a.P.or("TokenAttacking", "False") != "False"
		o := enterOpts{tapped: a.P.is("TokenTapped") || fights, attacked: fights, at: g.aim(rc, a.P["TokenAttacking"])}
		if a.P.has("TokenPower") || a.P.has("TokenToughness") {
			var is Chars // the size on the token itself, for one of the two that is not said
			if l := names(a.P["TokenScript"]); len(l) > 0 && g.DB.Get(TokenKey(l[0])) != nil {
				is = g.DB.Get(TokenKey(l[0])).base
			}
			x, y := a.P.or("TokenPower", strconv.Itoa(is.P)), a.P.or("TokenToughness", strconv.Itoa(is.T))
			p := g.amount(rc, x)
			o.fx = append(o.fx, Effect{Copy: true, Set: true, Until: "perm", P: p, T: ternary(x == y, p, g.amount(rc, y))}) // X may be random
		}
		o.counters = g.withCounters(rc, a)
		if v, ok := a.P["AttachedTo"]; ok {
			if rs := g.defined(rc, v); len(rs) > 0 && (rs[0].K == "p" || g.onField(rs[0])) {
				o.att = &rs[0]
			}
		}
		if rs := g.defined(rc, a.P["TokenBlocking"]); len(rs) > 0 {
			o.blocks = &rs[0]
		}
		n := g.amount(rc, a.P.or("TokenAmount", "1"))
		var made []int
		for _, r := range g.defined(rc, a.P.or("TokenOwner", "You")) {
			if r.K == "p" {
				for _, t := range names(a.P["TokenScript"]) {
					made = append(made, g.makeTokens(TokenKey(t), n, r.I, o)...)
				}
			}
		}
		g.madeTokens(rc, a, made)
	})
	api("CopyPermanent", copyParams+`TokenBlocking:who WithCountersType:counter WithCountersAmount:num NumCopies:num AttachedTo:who TokenTapped TokenAttacking:whoflag RememberTokens ImprintTokens DefinedName:text AtEOTTrig:Sacrifice|Exile|You_Sacrifice|You_Exile AtEOT:SacrificeUpkeep|Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|SacrificeCombat|ExileCombat Controller:who
		Populate Choices:valid Chooser:who PumpDuration:dur DoesntHaveThisAbility RemoveCardTypes RemoveSubTypes TokenRemembered:who SetLoyalty:num`, func(g *Game, rc *rctx, a *Ability) {
		var from []Ref
		choose := func(f string) {
			if ids := g.matching(rc, f, Battlefield); len(ids) > 0 {
				from = g.refs(g.chooseCards(rc.you, ids, 1, 1, "copy", g.name(rc.src.I)+": copy", false))
			}
		}
		if a.P.is("Populate") {
			choose("Creature.token+YouCtrl")
		} else if f, ok := a.P["Choices"]; ok && a.P.has("Defined") { // one of those
			var can []int
			for _, r := range g.subjects(rc, a, "Self") {
				if r.K == "c" && r == g.ref(r.I) && getFilter(f).card(g, r.I, rc) {
					can = append(can, r.I)
				}
			}
			from = g.refs(g.chooseCards(rc.you, can, min(1, len(can)), 1, "copy", g.name(rc.src.I)+": copy", false))
		} else if f, ok := a.P["Choices"]; ok {
			choose(f)
		} else {
			from = g.subjects(rc, a, "Self")
		}
		if v, ok := a.P["DefinedName"]; ok { // a card that need not be in the game
			id := g.newToken(v, rc.you, NoZone)
			from = []Ref{g.ref(id)}
		}
		if v, ok := a.P["AtEOTTrig"]; ok {
			a = a.cloneWith("AtEOT", strings.Replace(v, "You_", "Your", 1))
		}
		n := g.amount(rc, a.P.or("NumCopies", "1"))
		var made []int
		for _, r := range from {
			if r.K != "c" {
				continue
			}
			def, fx := g.copiedFrom(r)
			if !g.DB.Get(def).IsPermanent() {
				continue
			}
			fights := a.P.or("TokenAttacking", "False") != "False"
			o := enterOpts{tapped: a.P.is("TokenTapped") || fights, attacked: fights, at: g.aim(rc, a.P["TokenAttacking"]), fx: fx}
			if rs := g.defined(rc, a.P["TokenBlocking"]); len(rs) > 0 {
				o.blocks = &rs[0]
			}
			o.counters = g.withCounters(rc, a)
			if v, ok := a.P["SetLoyalty"]; ok {
				n := g.amount(rc, v)
				o.loyal = &n
			}
			if rs := g.defined(rc, a.P["AttachedTo"]); a.P.has("AttachedTo") {
				if len(rs) == 0 || rs[0].K == "c" && !g.onField(rs[0]) {
					continue
				}
				o.att = &rs[0]
			}
			if e := g.copyChanges(rc, a.cloneWith("PumpKeywords", "")); e.changes() {
				o.fx = append(o.fx, e) // copies of copies would pile up empty ones
			}
			for _, p := range g.defined(rc, a.P.or("Controller", "You")) {
				if p.K == "p" {
					made = append(made, g.makeTokens(def, n, p.I, o)...)
				}
			}
		}
		g.madeTokens(rc, a, made)
	})
	api("Clone", copyParams+"Choices:valid ChoiceZone:zone CloneTarget:who Duration:dur Optional:optional GainThisAbility IntoPlayTapped RememberCloneOrigin ChoiceOptional ExcludeChosen RemoveCardTypes RemoveSubTypes", func(g *Game, rc *rctx, a *Ability) {
		var from Ref
		if f, ok := a.P["Choices"]; ok {
			var can []int
			for _, id := range g.matching(rc, f, zoneNames[a.P.or("ChoiceZone", "Battlefield")]) {
				if id != rc.src.I || rc.it.rep == nil {
					can = append(can, id)
				}
			}
			got := g.chooseCards(rc.you, can, ternary(a.P.is("ChoiceOptional"), 0, min(1, len(can))), 1, "copy", g.name(rc.src.I)+": copy", false)
			if len(got) == 0 {
				return
			}
			from = g.ref(got[0])
		} else {
			rs := g.subjects(rc, a, "Self")
			if d, ok := a.P["Defined"]; ok { // the targets may be what is to change
				rs = g.defined(rc, d)
			}
			if len(rs) == 0 || rs[0].K != "c" {
				return
			}
			from = rs[0]
		}
		if !g.optional(rc, a, rc.you) {
			return
		}
		if a.P.is("RememberCloneOrigin") {
			g.remember(rc, from)
		}
		for _, r := range g.defined(rc, a.P.or("CloneTarget", ternary(a.P.has("Choices") && a.P.has("ValidTgts"), "Targeted", "Self"))) {
			if r.K == "c" && r.I == rc.src.I && rc.it.rep != nil {
				r = g.ref(r.I)
			}
			if !g.onField(r) || a.P.is("ExcludeChosen") && r == from {
				continue
			}
			def, fx := g.copiedFrom(from)
			c := &g.S.Cards[r.I]
			if k, ok := strings.CutPrefix(a.P["AddKeywords"], "IfNew "); ok { // unless what it copies has it
				n, _, _ := strings.Cut(k, ":")
				a = a.cloneWith("AddKeywords", ternary(g.hasKeyword(g.Chars(from.I), n), "", k))
			}
			e := g.copyChanges(rc, a)
			e.Ref, e.Copy = r, true
			if a.P.is("GainThisAbility") && len(rc.it.Parts) > 0 {
				if rc.it.TKey != "" {
					e.Grants = append(e.Grants, Grant{K: "T", Def: rc.it.Def, Key: rc.it.TKey})
				} else {
					e.Grants = append(e.Grants, Grant{K: "A", Def: rc.it.Def, Key: rc.it.Parts[0].Key})
				}
			}
			if a.P.has("Duration") {
				e.Was = new(string)
				*e.Was = c.As
			}
			if from != r {
				if c.As, e.Over = def, g.S.Clock; rc.it.rep != nil {
					c.X = 0 // what was paid for X was not for this one
				}
			}
			dur := a.cloneWith("Duration", a.P.or("Duration", "Permanent"))
			for _, x := range fx {
				if from != r {
					x.Ref = r
					g.addEffect(x, rc, dur)
				}
			}
			g.addEffect(e, rc, dur)
			if a.P.is("IntoPlayTapped") {
				c.Tapped = true
			}
			if from != r {
				g.event(Event{Mode: "Copied", Card: &r, Target: &from, Player: rc.you})
			}
		}
	})
	api("CopySpellAbility", "CantCopy CopyForEachCanTarget:valid RememberCopies NonLegendary SetLoyalty:Casualty RememberNewCard TargetType:sa MayChooseTarget Amount:num Controller:who Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Amount", "1"))
		for _, r := range g.subjects(rc, a, "TriggeredSpellAbility") {
			it := g.item(r)
			if it == nil { // countered by now, but what it was is known
				it = g.left(r)
			}
			if it == nil && r.K == "c" { // "the spell countered this way"
				if i := slices.IndexFunc(g.S.Gone, func(x Item) bool { return x.Src.K == "c" && x.Src.I == r.I }); i >= 0 {
					it = &g.S.Gone[i]
				}
			}
			if a.P["Defined"] == "Parent" { // the spell copies itself as it resolves
				x := *rc.it
				it = &x
			}
			if it == nil || !g.optional(rc, a, rc.you) {
				continue
			}
			for _, p := range g.defined(rc, a.P.or("Controller", "You")) {
				if f, ok := a.P["CopyForEachCanTarget"]; ok {
					had := len(g.S.Stack)
					g.copyAround(rc, *it, p.I, f)
					if k := len(g.S.Stack) - had; k > 0 {
						for range g.copies(it, p.I, k) - k {
							g.copyItem(*it, p.I, true)
						}
					}
					continue
				}
				for i := range min(g.copies(it, p.I, n), 40) {
					had := len(g.S.Stack)
					g.copyItem(*it, p.I, a.P.is("MayChooseTarget") || i >= n)
					if a.P.has("SetLoyalty") && len(g.S.Stack) > had { // the power of what was sacrificed for it
						for _, r := range it.Paid {
							if l := g.lastOf(r); l != nil && l.Chars.Is("Creature") {
								x := *it.Cast
								x.Loyal = new(int)
								*x.Loyal = max(0, l.Chars.P)
								top := &g.S.Stack[len(g.S.Stack)-1]
								top.Cast, g.S.Cards[top.Src.I].Cast = &x, &x
							}
						}
					}
					if a.P.is("NonLegendary") && len(g.S.Stack) > had {
						r := g.S.Stack[len(g.S.Stack)-1].Src
						g.addEffect(Effect{Ref: r, NonLeg: true, Copy: true, Until: "perm"}, rc, a.cloneWith("Duration", "Permanent"))
						r.Z++ // and as the token that it becomes
						g.addEffect(Effect{Ref: r, NonLeg: true, Copy: true, Until: "perm"}, rc, a.cloneWith("Duration", "Permanent"))
					}
					if a.P.is("RememberCopies") && len(g.S.Stack) > had {
						g.remember(rc, Ref{K: "s", I: g.S.Stack[len(g.S.Stack)-1].ID})
					}
					if a.P.is("RememberNewCard") && len(g.S.Stack) > 0 {
						g.remember(rc, g.S.Stack[len(g.S.Stack)-1].Src)
					}
				}
			}
		}
	})
	api("ControlSpell", "Mode:Gain NewController:who", func(g *Game, rc *rctx, a *Ability) {
		p := rc.you
		for _, r := range g.defined(rc, a.P["NewController"]) {
			p = r.I
		}
		for _, r := range g.subjects(rc, a, "Targeted") {
			if it := g.item(r); it != nil {
				if it.Ctrl = p; it.Kind == "spell" {
					g.S.Cards[it.Src.I].Ctrl = p
				}
				g.touch()
			}
		}
	})
	api("ChangeTargets", "Different TargetType:sa Optional:optional DefinedMagnet:who ChangeSingleTarget", func(g *Game, rc *rctx, a *Ability) {
		if v, ok := a.P["DefinedMagnet"]; ok {
			if to := g.defined(rc, v); len(to) > 0 && (to[0].K != "c" || g.onField(to[0])) && g.optional(rc, a, rc.you) {
				for _, r := range g.subjects(rc, a, "Targeted") {
					g.redirect(rc, r, to[0], a.P.is("ChangeSingleTarget"))
				}
			}
			return
		}
		for _, r := range g.subjects(rc, a, "Targeted") {
			for i := range g.S.Stack {
				if g.S.Stack[i].ID == r.I {
					it := g.S.Stack[i]
					g.retarget(&it, rc.you)
					g.S.Stack[i] = it
				}
			}
		}
	})
	api("Investigate", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			for range g.amount(rc, a.P.or("Num", "1")) {
				g.makeTokens(TokenKey("c_a_clue_draw"), 1, p, enterOpts{})
				g.fire(Event{Mode: "Investigated", Player: p})
			}
		}
	})
	api("Discard", "NumCards:num Mode:TgtChoose|Random|Hand|RevealYouChoose|LookYouChoose|Defined|RevealDiscardAll DiscardValid:valid RememberDiscarded Optional:optional AnyNumber DefinedCards:who DiscardValidDesc:text UnlessType:valid RevealNumber:num RememberDiscardingPlayers", (*Game).discardEffect)
	api("Mill", "NumCards:num RememberMilled Destination:zone Imprint", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("NumCards", "1"))
		for _, p := range g.players(rc, a, "You") {
			e := Event{Mode: "Mill", Player: p, N: n}
			if !g.replace(&e) {
				continue
			}
			for k := e.N; k > 0 && len(g.S.Players[p].Library) > 0; k-- {
				l := g.S.Players[p].Library
				id := l[len(l)-1]
				g.putFor(id, zoneNames[a.P.or("Destination", "Graveyard")], false, "mill")
				if a.P.is("RememberMilled") {
					g.remember(rc, g.ref(id))
				}
				if a.P.is("Imprint") {
					g.imprint(rc, g.ref(id))
				}
			}
		}
	})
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
	api("PeekAndReveal", "PeekAmount:num NoPeek NoReveal RevealValid:valid RevealOptional RememberRevealed RememberPeeked ImprintRevealed", func(g *Game, rc *rctx, a *Ability) {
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
	})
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
	api("Reveal", "RememberRevealed RevealValid:valid RevealDefined:who Random AnyNumber NumCards:num Optional:optional RevealAllValid:valid", func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("TwoPiles", "DefinedCards:who Zone:zone ValidCards:valid Separator,Chooser:who ChosenPile,UnchosenPile:sub RememberChosen FaceDown:One", func(g *Game, rc *rctx, a *Ability) {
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
			one := g.chooseRef(Decision{Player: who("Separator", rc.you), Why: "pile", Prompt: "Choose the cards for the " + ternary(a.P.has("FaceDown"), "face-down", "first") + " pile", Max: len(all), Source: &rc.src}, all)
			two := slices.DeleteFunc(slices.Clone(all), func(r Ref) bool { return slices.Contains(one, r) })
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
	})
	api("Sacrifice", "ChangeNum:text SacValid:sacvalid ValidCard:Card.Self Devour StrictAmount Amount:num RememberSacrificed Optional:optional Exploit AIPermanentSacPreference:text", func(g *Game, rc *rctx, a *Ability) {
		give := func(id int) {
			if a.P.is("Exploit") {
				r := g.ref(id)
				defer g.trigger(Event{Mode: "Exploited", Card: &r, Source: refp(rc.src), Player: rc.you, From: Battlefield})
			}
			if a.P.is("RememberSacrificed") {
				g.remember(rc, g.ref(id))
			}
			if a.P.is("Devour") {
				for _, t := range append([]string{""}, g.Chars(id).Types...) {
					k := "devoured" + ternary(t == "", "", ":"+t)
					g.setVar(rc.src, k, g.notes(rc.src).Vars[k]+1)
				}
			}
			g.sacrifice(id)
		}
		v := a.P.or("SacValid", "Self")
		if v == "Self" || v == "Card.Self" {
			if g.onField(rc.src) && g.S.Cards[rc.src.I].Ctrl == rc.you && g.optional(rc, a, rc.you) {
				give(rc.src.I)
			}
			return
		}
		want := g.amount(rc, a.P.or("Amount", "1"))
		for _, p := range g.players(rc, a, "You") {
			ids := g.sacrificeable(g.matching(rc, v, Battlefield), p)
			n := min(want, len(ids))
			lo := ternary(a.P.has("Optional"), 0, n)
			if a.P.is("StrictAmount") { // all of them or none
				if n < want || lo < n && !g.optional(rc, a, p) {
					continue
				}
				lo = n
			}
			for _, id := range g.chooseCards(p, ids, lo, n, "sacrifice", g.name(rc.src.I)+": sacrifice", true) {
				give(id)
			}
		}
	})
	api("SacrificeAll", "ValidCards:valid RememberSacrificed Controller:who", func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "")
		if f, ok := a.P["ValidCards"]; ok {
			ids = g.matching(rc, f, Battlefield)
		}
		if w, ok := a.P["Controller"]; ok {
			who := g.defined(rc, w)
			ids = slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return !slices.Contains(who, PlayerRef(g.S.Cards[id].Ctrl)) })
		}
		for _, id := range slices.Clone(ids) {
			if len(g.sacrificeable([]int{id}, g.S.Cards[id].Ctrl)) > 0 {
				if a.P.is("RememberSacrificed") {
					g.remember(rc, g.ref(id))
				}
				g.sacrifice(id)
			}
		}
	})
	api("Counter", "TargetType:sa DestroyPermanent Destination:Graveyard|Exile|Hand|TopOfLibrary|BottomOfLibrary|Battlefield RememberCountered RememberCounteredCMC RememberForCounter RememberCounteredSA", func(g *Game, rc *rctx, a *Ability) {
		for _, r := range g.subjects(rc, a, "Targeted") {
			i := slices.IndexFunc(g.S.Stack, func(it Item) bool { return r.K == "s" && it.ID == r.I })
			if i < 0 {
				continue
			}
			it := g.S.Stack[i]
			if a.P.is("RememberCounteredCMC") { // whether or not it can be countered
				g.setVar(rc.src, "RememberedNumber", g.CMC(it.Src.I))
			}
			if it.Kind == "spell" && (it.Sure || g.DB.Get(it.Def).base.Has(Uncounterable)) || !g.replace(&Event{Mode: "Counter", Card: &it.Src, Player: it.Ctrl, Item: it.ID}) {
				if a.P.is("RememberForCounter") {
					g.remember(rc, it.Src)
				}
				continue
			}
			g.gone(it)
			g.S.Stack = slices.Delete(slices.Clone(g.S.Stack), i, i+1)
			if a.P.is("RememberCounteredSA") {
				g.remember(rc, r)
			}
			g.fire(Event{Mode: "Countered", Card: &it.Src, Player: it.Ctrl, Item: it.ID, Text: it.Text, Combat: it.Kind == "spell"})
			if a.P.is("DestroyPermanent") && it.Kind != "spell" && g.onField(it.Src) {
				g.destroy([]int{it.Src.I}, false)
			}
			if it.Kind == "spell" {
				to, d := Graveyard, a.P["Destination"]
				switch {
				case it.Exile || d == "Exile":
					to = Exile
				case d == "Hand":
					to = Hand
				case strings.HasSuffix(d, "Library"):
					to = Library
				}
				if d == "Battlefield" {
					g.enter(it.Src.I, rc.you, enterOpts{})
				} else {
					g.put(it.Src.I, to, d == "BottomOfLibrary")
				}
				if a.P.is("RememberCountered") || a.P.is("RememberForCounter") {
					g.remember(rc, g.ref(it.Src.I))
				}
			} else if a.P.is("RememberCountered") { // what the ability is of
				g.remember(rc, it.Src)
			}
		}
	})
	api("Fight", "ReplaceDyingDefined:who ExcessSVar:text ExcessSVarCondition:valid", func(g *Game, rc *rctx, a *Ability) {
		g.exileDying(rc, a)
		// The fighters are Defined$ and the target, or two targets, or the
		// previous effect's target and this one's.
		var in []Ref
		if d, ok := a.P["Defined"]; ok {
			in = append(in, g.defined(rc, d)...)
		}
		if a.P.has("ValidTgts") {
			in = append(in, rc.it.Parts[rc.part].Targets...)
		}
		if len(in) == 1 {
			in = append(slices.Clone(targets(rc, rc.part-1, "c")), in...)
		}
		if len(in) < 2 || !g.onField(in[0]) || !g.onField(in[1]) || !g.Chars(in[0].I).Is("Creature") || !g.Chars(in[1].I).Is("Creature") {
			return
		}
		p, q := g.Chars(in[0].I).P, g.Chars(in[1].I).P
		over := g.damage(in[0], in[1], p, false)
		if v, ok := a.P["ExcessSVar"]; ok {
			g.setVar(rc.src, v, over)
		}
		g.damage(in[1], in[0], q, false)
		for i := range 2 {
			g.trigger(Event{Mode: "Fight", Card: &in[i], Target: &in[1-i], Player: g.ctrlLast(in[i])})
		}
		g.trigger(Event{Mode: "FightOnce", Cards: slices.Clone(in[:2]), Player: rc.you})
	})
	api("Attach", "Curse Object:who Move Optional:optional Choices:valid ChoiceTitle:text RememberAttached:text", func(g *Game, rc *rctx, a *Ability) {
		objs := g.defined(rc, a.P.or("Object", "Self"))
		var to []Ref
		asked := false
		if f, ok := a.P["Choices"]; ok && !a.P.has("Object") { // these are what is attached
			if to = g.subjects(rc, a, "Self"); len(to) == 0 {
				return
			}
			ids := slices.DeleteFunc(slices.Clone(g.matching(rc, f, Battlefield)), func(id int) bool { return g.cantAttach(g.ref(id), to[0]) })
			asked = a.P.is("Optional")
			if len(ids) > 0 {
				ids = g.chooseCards(rc.you, ids, ternary(asked, 0, 1), 1, "target", g.name(rc.src.I)+": attach what to "+g.name(to[0].I)+"?", false)
			}
			objs = g.refs(ids)
		} else if ok {
			ids := slices.Clone(g.matching(rc, f, Battlefield))
			if a.P.is("Move") { // to another one that it can be on
				ids = slices.DeleteFunc(ids, func(id int) bool {
					return !slices.ContainsFunc(objs, func(o Ref) bool {
						at := g.attachedTo(o)
						return g.onField(o) && (at == nil || *at != g.ref(id)) && !g.cantAttach(o, g.ref(id))
					})
				})
			}
			if len(ids) > 0 {
				to = g.refs(g.chooseCards(rc.you, ids, 1, 1, "target", g.name(rc.src.I)+": attach to", a.P.has("Curse")))
			}
		} else {
			to = g.subjects(rc, a, "Self")
		}
		if len(to) == 0 || to[0].K == "c" && !g.onField(to[0]) || a.Def != nil && !a.P.is("AsCast") && len(objs) == 1 && g.cantAttach(objs[0], to[0]) || !asked && !g.optional(rc, a, rc.you) {
			return
		}
		for _, o := range objs {
			if o.K == "c" && !g.onField(o) && g.returned(rc, o) { // it has just come back
				o = g.ref(o.I)
			}
			if !g.onField(o) || o == to[0] || a.P.is("Move") && g.cantAttach(o, to[0]) {
				continue
			}
			if !g.attach(rc.you, o, to[0]) {
				continue
			}
			if a.P.is("RememberAttached") {
				g.remember(rc, o)
			}
		}
	})
	api("Unattach", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			g.detach(id)
		}
	})
	api("GainControlVariant", "AllValid:valid ChangeController:CardOwner|NextPlayerInChosenDirection", func(g *Game, rc *rctx, a *Ability) {
		if a.P["ChangeController"] != "CardOwner" {
			to := map[int]int{} // who gets what each player has
			for _, p := range g.S.Around(rc.you) {
				to[g.nextTo(p, g.notes(rc.src).Vars["direction"])] = p
			}
			for _, id := range slices.Clone(g.matching(rc, a.P["AllValid"], Battlefield)) {
				if c := &g.S.Cards[id]; to[c.Ctrl] != c.Ctrl {
					g.addEffect(Effect{Ref: g.ref(id), Ctl: to[c.Ctrl] + 1}, rc, a.cloneWith("Duration", "Permanent"))
				}
			}
			return
		}
		for _, id := range slices.Clone(g.matching(rc, a.P["AllValid"], Battlefield)) {
			if c := &g.S.Cards[id]; c.Ctrl != c.Owner {
				g.addEffect(Effect{Ref: g.ref(id), Ctl: c.Owner + 1}, rc, a.cloneWith("Duration", "Permanent"))
			}
		}
	})
	// The planar die is for games with planes, which these are not.
	api("RollPlanarDice", "", func(*Game, *rctx, *Ability) {})
	api("GainControl", "Choices:valid ChoiceTitle:text LoseControl:lose NewController:who Untap AddKWs:kw AllValid:valid RememberControlled", func(g *Game, rc *rctx, a *Ability) {
		kw, text, extra := splitKeywords(a.P["AddKWs"])
		to := rc.you
		who := g.defined(rc, a.P.or("NewController", "You"))
		if a.P.has("ValidTgts") && !a.P.has("NewController") {
			for _, r := range rc.it.Parts[rc.part].Targets {
				if r.K == "p" { // "target opponent gains control of"
					who = []Ref{r}
				}
			}
		}
		for _, r := range who {
			to = r.I
			if r.K == "c" {
				to = g.ctrlLast(r)
			}
		}
		ids := g.permanents(rc, a, "Self")
		if f, ok := a.P["AllValid"]; ok {
			ids = g.matching(rc, f, Battlefield)
		}
		if f, ok := a.P["Choices"]; ok {
			ids = g.chooseCards(to, g.matching(rc, f, Battlefield), 1, 1, "card", g.name(rc.src.I)+": gain control of", false)
		}
		dur := a.cloneWith("Duration", "Permanent")
		var e Effect
		for _, w := range strings.Split(a.P["LoseControl"], ",") {
			switch w {
			case "EOT":
				dur = a.cloneWith("Duration", "EOT")
			case "UntilTheEndOfYourNextTurn":
				dur = a.cloneWith("Duration", w)
			case "EndOfCombat":
				dur = a.cloneWith("Duration", "UntilEndOfCombat")
			case "LeavesPlay", "Untap", "LoseControl":
				if !g.onField(rc.src) {
					return
				}
				e.While, e.Held = refp(rc.src), a.P["LoseControl"]
			}
		}
		for _, id := range ids {
			x := e
			x.Ref, x.Ctl = g.ref(id), to+1
			g.addEffect(x, rc, dur)
			if kw != 0 || len(text) > 0 || len(extra) > 0 {
				g.addEffect(Effect{Ref: g.ref(id), KW: kw, Text: text, Grants: extra}, rc, dur)
			}
			if a.P.is("Untap") {
				g.untap(id)
			}
			if a.P.is("RememberControlled") {
				g.remember(rc, g.ref(id))
			}
		}
		g.control()
	})
	api("ExchangeControl", "Optional:optional RememberExchanged CantFizzle", func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Self")
		if d, ok := a.P["Defined"]; ok && a.P.has("ValidTgts") {
			for _, r := range g.defined(rc, d) {
				if g.onField(r) && !slices.Contains(ids, r.I) {
					ids = append(ids, r.I)
				}
			}
		}
		if len(ids) != 2 || g.S.Cards[ids[0]].Ctrl == g.S.Cards[ids[1]].Ctrl || !g.optional(rc, a, rc.you) {
			return
		}
		x, y := g.S.Cards[ids[0]].Ctrl, g.S.Cards[ids[1]].Ctrl
		if a.P.is("RememberExchanged") {
			g.remember(rc, g.ref(ids[0]), g.ref(ids[1]))
		}
		perm := a.cloneWith("Duration", "Permanent")
		g.addEffect(Effect{Ref: g.ref(ids[0]), Ctl: y + 1}, rc, perm)
		g.addEffect(Effect{Ref: g.ref(ids[1]), Ctl: x + 1}, rc, perm)
		g.control()
	})
	api("RemoveFromCombat", "RememberRemovedFromCombat", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			if a.P.is("RememberRemovedFromCombat") {
				g.remember(rc, g.ref(id))
			}
			g.leaveCombat(id)
		}
	})
	api("Mana", "Produced:produced Amount:num RestrictValid:restrict AddsNoCounter:text CombatMana PersistentMana TriggersWhenSpent:trigs AddsCounters:plus AddsKeywords:kw AddsKeywordsValid:restrict AddsKeywordsUntil:UntilEOT", func(g *Game, rc *rctx, a *Ability) {
		// Only spells such as Dark Ritual and triggers come here; permanents' mana
		// abilities are used by the payer without the stack.
		n := g.amount(rc, a.P.or("Amount", "1"))
		for _, p := range g.players(rc, a, "You") {
			had := g.S.Players[p].Pool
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
	api("ChangeZone", `Origin,Destination:zone ChangeType:each ChangeNum:num GainControl:whoflag Hidden,Mandatory,Tapped,Shuffle,ShuffleNonMandatory,Reveal,NoReveal
		RememberChanged LibraryPosition:libpos DefinedPlayer,Chooser:who ChangeTypeDesc:text NoLooking WithCountersType:counter WithCountersAmount:num TgtZone:zone
		ForgetOtherRemembered ExileFaceDown,WithMayLook Optional:optional StaticEffect:stats StaticEffectCheckSVar:num StaticEffectSVarCompare:cmp Duration:dur Imprint Transformed AtRandom Attacking:whoflag FaceDown FaceDownSetType:text FaceDownPower,FaceDownToughness:num LeaveBattlefield:Exile AttachedTo:host AttachAfter:valid ChoiceZone:zone NumCards:text
		AtEOT:Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|Destroy|Hand RememberLKI:text OriginAlternative:zone MarkAs:foretold|plotted|warped DestinationAlternative:zone LibraryPositionAlternative:libpos AlternativeDecider:who DestAltSVar:text AlternativeDestinationMessage:text ChooseFromDefined:who LockInText:text Exactly ForgetChanged,NoShuffle,DifferentNames,Reorder,Champion RememberSearcher AlreadyRevealed,SelectPrompt:text AttachedToPlayer:who AnyNumber ShareLandType Unimprint,ImprintLast WithTotalCMC:num ReturnAbility:sub ReturnValid:valid ExiledWithEffectSource Amount:1`, (*Game).changeZone)
	api("ChangeZoneAll", `ChangeNum:All FaceDown FaceDownSetType:text FaceDownPower,FaceDownToughness:num Origin,Destination:zone ChangeType:valid Tapped,GainControl,Shuffle,RememberChanged,ExileFaceDown,RandomOrder,ForgetOtherRemembered,ForgetChanged Imprint
		UseAllOriginZones RememberLKI LibraryPosition:libpos Duration:dur DefinedPlayer:who WithCountersType:counter WithCountersAmount:num StaticEffect:stats`, (*Game).changeZoneAll)
	api("Dig", `GainControl,FaceDown FaceDownSetType:text FaceDownPower,FaceDownToughness:num ExileWithCounters:counter RevealOptional ChangeType:text DigNum:num ChangeNum:numany ChangeValid:valid ChangeValidDesc:text DestinationZone,DestinationZone2:zone LibraryPosition,LibraryPosition2:libpos RestRandomOrder Reveal NoReveal Tapped
		RememberChanged ForceRevealToController SkipReorder Optional:optional ExileFaceDown Imprint RememberRevealed Choser:who WithMayLook PromptToSkipOptionalAbility:text
		OptionalAbilityPrompt:text NoLooking ForgetOtherRemembered Attacking:whoflag WithCounters:counter WithCountersAmount:num DestZone2Optional:text ForceReveal,DefinedExiler:who WithTotalCMC:num`, (*Game).dig)
	api("DigUntil", `Attacking OptionalNoDestination:zone Valid:valid ValidDescription:text Amount:num FoundDestination,RevealedDestination:zone FoundLibraryPosition,RevealedLibraryPosition:libpos RememberFound
		RememberRevealed RevealRandomOrder Shuffle Tapped GainControl ImprintFound NoMoveRevealed OptionalFoundMove NoPutDesc:text MinTotalCMC:num ImprintRevealed ForgetOtherRemembered`, (*Game).digUntil)
	api("Play", `CopyFromChosenName Valid:valid ValidZone:zone ValidSA:valid WithoutManaCost Optional:optional Amount:numall CopyCard RememberPlayed ForgetPlayed RememberObjects:Remembered ForgetRemembered ReplaceGraveyard:Exile
		Controller:who DefinedDesc:text CastHow:Suspend|Madness|Miracle|Transformed PlayCost:cost AllowRepeats ImprintPlayed WithTotalCMC:num PlayReduceCost:num ManaConversion:AnyType->AnyType|AnyType->AnyColor ShowCardToActivator,ShowCards:text`, (*Game).play)
	api("Cleanup", "ClearRemembered,ClearImprinted,ClearChosenCard,ClearChosenPlayer,ClearChosenColor,ClearChosenType,ClearNamedCard ClearTriggered:text ForgetDefined:who", func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("ChooseCard", "Choices:valid ChoiceZone:zone Amount,MinAmount:num Mandatory ChoiceTitle,ChoiceDesc:text RememberChosen ImprintChosen AtRandom DefinedCards:who Optional:optional Reveal ControlledByPlayer:Chooser|Left|Remembered StartingWith:You|Opponent ChoiceTitleAppend:text WithTotalPower:num EachDifferentPower ChooseEach:text Secretly ForgetChosen ForgetOtherRemembered WithDifferentPowers", func(g *Game, rc *rctx, a *Ability) {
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
			if a.P.is("AtRandom") {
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
	})
	api("ChoosePlayer", "Choices:valid ChoiceTitle:text Random RememberChosen", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			var can []Ref
			for _, x := range append(g.S.Foes(p), p) {
				if getFilter(a.P.or("Choices", "Player")).player(g, x, rc) {
					can = append(can, PlayerRef(x))
				}
			}
			if len(can) == 0 {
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
		}
	})
	api("ChooseColor", "Exclude:colors OrColors Random", func(g *Game, rc *rctx, a *Ability) {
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
			for a.P.is("OrColors") && c != AnyColor && g.yes(p, "may", g.name(rc.src.I)+": choose another color?", rc.src, false) {
				c |= g.chooseColor(p, rc.src, AnyColor&^c)
			}
			g.note(rc.src).Color = c
		}
	})
	api("ChooseType", "Type:Creature|Land|Card|Basic_Land|Nonbasic_Land ValidTypes,InvalidTypes:text AtRandom TypesFromDefined:who Note ChooseType2", func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("ChooseNumber", `ChooseAnyNumber Min,Max:num ListTitle:text Random Secretly,KeepSecret,RememberChosen,RememberHighest RemoveChoices:Remembered
		Guesser:who GuessWrong,GuessCorrect,ChooseNumberSubAbility,Lowest,NotLowest,Highest,MatchedAbility,UnmatchedAbility:sub`, func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("GenericChoice", "Choices:subs Secretly ShowChoice,ChoicePrompt,AILogic:text TempRemember:text FallbackAbility:sub AtRandom SetChosenMode LockInText DamageMap", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			var keys, labels []string
			for _, n := range names(a.P["Choices"]) {
				x := a.Def.Ability("V:" + n)
				y := *rc
				y.you = p
				if !g.conditionOK(rc, x.P) || !g.targetable(rc.you, rc.src.I, x, true) {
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
	})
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
	api("RepeatEach", `RepeatSubAbility:sub RepeatPlayers:who RepeatSpellAbilities:stackspells RepeatCards:valid DefinedCards:who Zone:zone UseImprinted ChangeZoneTable,DamageMap,LoseLifeMap,StartingWith,ChooseOrder:text
		RepeatOptionalForEachPlayer RepeatOptionalMessage:text ClearRememberedBeforeLoop ClearRemembered RepeatTargeted,RepeatTypesFrom:who AmountFromVotes`, func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("Repeat", "RepeatSubAbility:sub MaxRepeat:num RepeatCheckSVar:num RepeatSVarCompare:cmp RepeatOptional RepeatDefined:who RepeatPresent:valid RepeatCompare:cmp", func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("Branch", "BranchConditionSVar:num BranchConditionSVarCompare:cmp TrueSubAbility,FalseSubAbility:sub", func(g *Game, rc *rctx, a *Ability) {
		k := "FalseSubAbility"
		if compare(g, rc, g.amount(rc, a.P["BranchConditionSVar"]), a.P.or("BranchConditionSVarCompare", "GE1")) {
			k = "TrueSubAbility"
		}
		if n := a.P[k]; n != "" {
			g.runSub(rc, "V:"+n)
		}
	})
	api("SetState", "Mode:Transform|Flip|TurnFaceUp|TurnFaceDown RememberChanged Mandatory Optional:optional Choices:valid ChoiceTitle:text FaceDownSetType:text FaceDownPower,FaceDownToughness:num", (*Game).setState)
	api("Assimilate", "", (*Game).assimilate)
	const newValue = "VarName:Ignore|Affected|DamageAmount|LifeGained|Amount|Num|Number|TokenNum|CounterNum VarValue:newvalue VarType:Amount|Card|Player|GameEntity"
	api("ReplaceEffect", newValue, func(g *Game, rc *rctx, a *Ability) {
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
	api("ReplaceDamage", "Amount:num", func(g *Game, rc *rctx, a *Ability) {
		if e := rc.it.rep; e != nil {
			n := g.amount(rc, a.P["Amount"])
			// A plain number that has a name is how much there is in all, as in "the next 3 damage".
			if v := g.rcDef(rc).SVars[a.P["Amount"]]; strings.HasPrefix(v, "Number$") {
				k := min(e.N, g.nextDamage(rc, n))
				g.useUp(rc, n, k)
				n = k
			}
			e.N, e.upd = max(0, e.N-n), true
		}
	})
	api("ReplaceCounter", "Amount:num ValidCounterType:counter ValidSource,ChooseCounter:text", func(g *Game, rc *rctx, a *Ability) {
		if e := rc.it.rep; e != nil {
			e.upd = true
			if t := a.P["ValidCounterType"]; t == "" || t == e.Text {
				e.N = g.amount(rc, a.P["Amount"])
			}
		}
	})
	api("ReplaceToken", "Type:Amount|AddToken|ReplaceToken Amount:Twice|HalfDown|HalfUp|Thrice|1|2 TokenScript:tokenchosen ValidChoices:valid", (*Game).replaceToken)
	api("Charm", "Choices:subs CharmNum,MinCharmNum:num ChoiceRestriction:ThisTurn|ThisGame CanRepeatModes AdditionalDescription:text Random", nil)
	api("TargetOnly", "RememberObjects,ImprintCards:who Choices:text", func(g *Game, rc *rctx, a *Ability) {
		if v, ok := a.P["ImprintCards"]; ok {
			g.imprint(rc, g.defined(rc, v)...)
		}
		if v, ok := a.P["RememberObjects"]; ok {
			g.remember(rc, g.defined(rc, v)...)
		}
	})
	api("Nothing", "", func(*Game, *rctx, *Ability) {})
	api("Shuffle", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.shuffle(p)
		}
	})
	api("Proliferate", "Amount:num RememberPut", func(g *Game, rc *rctx, a *Ability) {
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
	})
	api("Explore", "Num:num", func(g *Game, rc *rctx, a *Ability) {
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
	})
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
	api("Amass", "Type:text Num:num RememberAmass", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["Num"])
		t := strings.TrimSuffix(a.P["Type"], "s")
		t = ternary(t == "", "Zombie", t)
		for _, p := range g.players(rc, a, "You") {
			ids := g.matching(&rctx{src: rc.src, you: p}, "Army.YouCtrl", Battlefield)
			if len(ids) == 0 {
				ids = g.makeTokens(TokenKey("b_0_0_"+strings.ToLower(t)+"_army"), 1, p, enterOpts{})
			} else {
				ids = g.chooseCards(p, ids, 1, 1, "counter", "Amass", false)
			}
			for _, id := range ids {
				if !g.Chars(id).Is(t) {
					g.addEffect(Effect{Ref: g.ref(id), Types: []string{t}}, rc, a.cloneWith("Duration", "Permanent"))
				}
				g.addCounters(id, "P1P1", n)
				if a.P.is("RememberAmass") {
					g.remember(rc, g.ref(id))
				}
			}
		}
	})
	effects["Amass"].spec["Type"] = "Goblin|Sliver|Zombies|Orcs|Zombie|Orc|Slivers|Goblins"
	api("FlipACoin", "WinSubAbility,LoseSubAbility:sub HeadsSubAbility,TailsSubAbility:sub NoCall Amount:num RememberNumber:Wins", (*Game).flipCoin)
	api("FlipCoin", "FlipUntilYouLose WinSubAbility,LoseSubAbility:sub HeadsSubAbility,TailsSubAbility:sub NoCall Amount:num RememberNumber:Wins", (*Game).flipCoin)
}

func (g *Game) flipCoin(rc *rctx, a *Ability) {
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
func (g *Game) flip(rc *rctx) bool {
	win := g.S.rand(2) == 0
	g.eachStatic("FlipCoinDoubler", func(l *live) { // the better one of two counts
		if g.about(l, "ValidPlayer", PlayerRef(rc.you)) {
			win = g.S.rand(2) == 0 || win
		}
	})
	g.event(Event{Mode: "Coin", Player: rc.you, N: ternary(win, 1, 0), Text: ternary(win, "won", "lost")})
	g.trigger(Event{Mode: "FlippedCoin", Player: rc.you, Text: ternary(win, "Win", "Lose")})
	return win
}

func (g *Game) destroyed(rc *rctx, a *Ability, ids []int) {
	rs := g.refs(ids)
	g.destroy(ids, a.P.is("NoRegen"))
	if a.P.is("RememberDestroyed") || a.P.is("RememberLKI") {
		for _, r := range rs {
			if !g.onField(r) {
				g.remember(rc, r)
			}
		}
	}
}

func (g *Game) pump(rc *rctx, a *Ability, ids []int) {
	kw, text, extra := splitKeywords(g.fillKeyword(rc, a.P["KW"]))
	// How much it is, is settled before the first of them has got it.
	fixed := map[string]int{}
	for _, k := range []string{"NumAtt", "NumDef"} {
		if v := strings.TrimPrefix(a.P.or(k, "0"), "+"); v != "Double" && v != "Triple" {
			fixed[k] = g.amount(rc, a.P.or(k, "0"))
		}
	}
	size := func(k string, now int) int {
		switch v := a.P.or(k, "0"); strings.TrimPrefix(v, "+") {
		case "Double":
			return now
		case "Triple":
			return 2 * now
		default:
			return fixed[k]
		}
	}
	blocks := g.amount(rc, a.P.or("CanBlockAmount", "0"))
	if a.P.is("CanBlockAny") {
		blocks = 1000
	}
	for _, id := range ids {
		if strings.Contains(a.P["KW"], "CardManaCost") {
			if g.def(id).Cost.None {
				continue // it has no mana cost to pay
			}
			kw, text, extra = splitKeywords(strings.ReplaceAll(a.P["KW"], "CardManaCost", g.def(id).CostStr))
		}
		c := g.Chars(id)
		g.addEffect(Effect{Ref: g.ref(id), P: size("NumAtt", c.P), T: size("NumDef", c.T), KW: kw, Text: text, Grants: extra, Blocks: blocks}, rc, a)
	}
}

func (g *Game) animate(rc *rctx, a *Ability, ids []int) {
	p := a.P
	kw, text, extra := splitKeywords(g.fillKeyword(rc, p["Keywords"]+" & "+p["HiddenKeywords"]))
	if p.is("AddAllCreatureTypes") {
		kw |= Changeling
	}
	lose, _, _ := splitKeywords(p["RemoveKeywords"])
	never, _, _ := splitKeywords(p["CantHaveKeyword"])
	e := Effect{Name: p["Name"], KW: kw, Text: text, LoseKW: lose, NeverKW: never, Types: names(p["Types"]), Color: parseColors(p["Colors"]), Paint: p.is("OverwriteColors"),
		Drop: p.is("RemoveCreatureTypes"), NoCard: p.is("RemoveCardTypes"), NoLand: p.is("RemoveLandTypes"), Lose: p.is("RemoveAllAbilities"), Gone: names(p["RemoveTypes"])}
	if p["Colors"] == "ChosenColor" {
		e.Color = g.hue(rc)
	}
	if p["Types"] == "ChosenType" || strings.HasPrefix(p["Types"], "All") {
		e.Types = g.typeNames(rc, p["Types"])
	}
	e.Grants = append(extra, grants(a.Def, p, "Abilities", "Triggers", "staticAbilities", "Replacements")...)
	e.Grants = append(e.Grants, grants(a.Def, p, "-", "-", "StaticAbilities")...)
	if p.has("LeaveBattlefield") {
		e.Grants = append(e.Grants, Grant{K: "R", Def: "rules", Key: "V:ExileLeaving"})
	}
	for _, id := range ids {
		e.Ref = g.ref(id)
		if p.has("Power") || p.has("Toughness") {
			e.Set, e.Half = true, ""
			if v, ok := p["Power"]; ok {
				e.P = g.amount(rc, v)
			} else {
				e.Half = "T"
			}
			if v, ok := p["Toughness"]; ok {
				e.T = g.amount(rc, v)
			} else {
				e.Half = "P"
			}
		}
		g.addEffect(e, rc, a)
	}
	g.atEnd(rc, strings.TrimSuffix(p["AtEOT"], "Ctrl"), g.refs(ids))
	if p.is("RememberAnimated") {
		g.remember(rc, g.refs(ids)...)
	}
}

// madeTokens does what token effects have in common once the tokens exist.
func (g *Game) madeTokens(rc *rctx, a *Ability, ids []int) {
	rs := slices.DeleteFunc(g.refs(ids), func(r Ref) bool { return !g.onField(r) })
	if a.P.is("RememberTokens") || a.P.is("RememberOriginalTokens") {
		g.remember(rc, rs...)
	}
	if a.P.is("ImprintTokens") {
		g.imprint(rc, rs...)
	}
	if v, ok := a.P["TokenRemembered"]; ok { // what their own abilities are about
		mem := slices.Clone(g.defined(rc, v))
		for _, r := range rs {
			g.note(r).Mem = mem
		}
	}
	if k := a.P["PumpKeywords"]; k != "" {
		kw, text, extra := splitKeywords(k)
		dur := a.cloneWith("Duration", a.P.or("PumpDuration", "Permanent"))
		for _, r := range rs {
			g.addEffect(Effect{Ref: r, KW: kw, Text: text, Grants: extra}, rc, dur)
		}
	}
	g.atEnd(rc, a.P["AtEOT"], rs)
}

// hue is the color that has been chosen, which a lasting effect keeps to when
// its source forgets it or another is chosen.
func (g *Game) hue(rc *rctx) uint8 {
	if rc.it != nil && rc.it.Eff != 0 && rc.it.Hue != 0 {
		return rc.it.Hue
	}
	return g.notes(rc.src).Color
}

func (g *Game) imprint(rc *rctx, rs ...Ref) {
	g.imprints(rc, func(m []Ref) []Ref { return append(slices.Clone(m), rs...) })
}

// imprints changes what the running ability has imprinted: for a lasting effect
// what it was set up with, as long as there is any of that.
func (g *Game) imprints(rc *rctx, f func([]Ref) []Ref) {
	if rc.it == nil || rc.it.Eff == 0 || len(rc.it.Imp) == 0 {
		n := g.note(rc.src)
		n.Imp = f(n.Imp)
		return
	}
	rc.it.Imp = f(rc.it.Imp)
	for i := range g.S.Lasting {
		if g.S.Lasting[i].ID == rc.it.Eff {
			g.S.Lasting[i].Item.Imp = rc.it.Imp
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

var colorList = []string{"white", "blue", "black", "red", "green"}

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

// commonTypes can be named even if none of the player's cards has them.
var commonTypes = strings.Fields(`Angel Beast Bird Cat Cleric Demon Dinosaur Dragon Druid Elemental Elf Faerie Giant Goblin Human Insect Knight Merfolk Ninja Pirate
	Rogue Samurai Shaman Skeleton Soldier Spider Spirit Vampire Warrior Werewolf Wizard Wolf Zombie`)

// attach puts a permanent on something else, and reports whether that came about.
func (g *Game) attach(by int, o, r Ref) bool {
	g.replace(&Event{Mode: "Attached", Card: &o, Target: &r, Player: by})
	if was := g.S.Cards[o.I].Att; was != nil && *was != r {
		g.detach(o.I)
	}
	if !g.onField(o) || r.K == "c" && !g.onField(r) {
		return false
	}
	g.S.Clock++
	g.S.Cards[o.I].Att, g.S.Cards[o.I].TS = &r, g.S.Clock
	g.touch()
	g.fire(Event{Mode: "Attached", Card: refp(o), Source: refp(o), Target: &r, Player: by})
	return true
}

// sacrificeable keeps what an effect can have a player sacrifice.
func (g *Game) sacrificeable(ids []int, p int) []int { return g.givable(ids, p, false) }

// givable is that, or for a cost.
func (g *Game) givable(ids []int, p int, cost bool) (out []int) {
	for _, id := range ids {
		if g.S.Cards[id].Ctrl == p && !g.unsac(id, cost) {
			out = append(out, id)
		}
	}
	return
}

func (g *Game) addMana(p int, src Ref, a *Ability, n int) {
	u, _ := parseProduced(a.P["Produced"])
	if v := a.P["Produced"]; strings.Contains(v, "Chosen") || v == colorIdentity || strings.HasPrefix(v, eachColor) {
		u = g.makes(&rctx{src: src, you: p, def: a.Def}, a.cloneWith("Amount", ""))
	}
	if a.P["Produced"] == anyDifferent {
		for left := AnyColor; n > 0 && left != 0; n-- {
			c := g.chooseColor(p, src, left)
			left &^= c
			had := g.S.Players[p].Pool
			g.addUnits(p, src, []uint8{c})
			g.setAside(p, had, src, a)
		}
		return
	}
	if u = slices.Repeat(u, max(0, n)); a.P["Produced"] == "Any" && oneColor(a, nil, u) {
		u = g.sameColor(p, src, u)
	}
	had := g.S.Players[p].Pool
	g.addUnits(p, src, u)
	g.setAside(p, had, src, a)
}

// transform turns a double-faced or flip permanent over.
func (g *Game) transform(id int) bool {
	if g.restricted("CantTransform", id) {
		return false
	}
	return g.turnOver(id)
}

// turns tells whether a card has two faces it can turn between.
func (d *CardDef) turns() bool { return d.AltMode == "DoubleFaced" || d.AltMode == "Modal" }

func (g *Game) turnOver(id int) bool {
	c := &g.S.Cards[id]
	d := g.def(id)
	if c.Zone != Battlefield || d.Alt == nil || !d.turns() && d.AltMode != "Flip" || d.AltMode == "Flip" && d.Back || !d.Alt.IsPermanent() {
		return false
	}
	if c.As != "" {
		if s, ok := strings.CutSuffix(c.As, "//2"); ok {
			c.As = s
		} else {
			c.As += "//2"
		}
	} else {
		c.Side = 1 - c.Side
	}
	g.S.NextItem++
	c.Turned = g.S.NextItem
	g.touch()
	if d.turns() { // "as this transforms into" is on the face that it has now
		g.replace(&Event{Mode: "Transform", Card: refp(g.ref(id)), Player: c.Ctrl})
		c = &g.S.Cards[id]
	}
	if l := g.def(id).Loyalty; l != "" && c.Counters["LOYALTY"] == 0 {
		g.addCounters(id, "LOYALTY", g.amount(&rctx{src: g.ref(id), you: c.Ctrl}, l))
	}
	g.fire(Event{Mode: "Transformed", Card: refp(g.ref(id)), Player: c.Ctrl})
	return true
}

func (g *Game) discardEffect(rc *rctx, a *Ability) {
	mode := a.P.or("Mode", "TgtChoose")
	want := g.amount(rc, a.P.or("NumCards", "1"))
	fl := getFilter(a.P.or("DiscardValid", "Card"))
	drop := func(ids []int) {
		if len(ids) > 0 && a.P.is("RememberDiscardingPlayers") {
			g.remember(rc, PlayerRef(g.S.Cards[ids[0]].Owner))
		}
		for _, id := range ids {
			g.discard(id)
			if a.P.is("RememberDiscarded") {
				g.remember(rc, g.ref(id))
			}
		}
	}
	if mode == "Defined" {
		var ids []int
		for _, r := range g.defined(rc, a.P["DefinedCards"]) {
			if r.K == "c" && g.S.Cards[r.I].Zone == Hand {
				ids = append(ids, r.I)
			}
		}
		drop(ids)
		return
	}
	for _, p := range g.players(rc, a, "You") {
		if !g.optional(rc, a, p) {
			continue
		}
		var hand []int
		for _, id := range g.S.Players[p].Hand {
			if fl.card(g, id, rc) {
				hand = append(hand, id)
			}
		}
		n := min(want, len(hand))
		lo := n
		if a.P.is("AnyNumber") {
			lo, n = 0, len(hand)
		}
		prompt := g.name(rc.src.I) + ": discard"
		switch mode {
		case "Hand":
		case "RevealDiscardAll":
			g.reveal(p, g.S.Players[p].Hand, 0)
		case "Random":
			hand = g.random(hand, n)
		case "RevealYouChoose", "LookYouChoose":
			show := g.S.Players[p].Hand
			if v, ok := a.P["RevealNumber"]; ok {
				k := min(len(show), g.amount(rc, v))
				show = g.chooseCards(p, show, k, k, "reveal", g.name(rc.src.I)+": reveal cards", true)
				hand = slices.DeleteFunc(hand, func(id int) bool { return !slices.Contains(show, id) })
				n = min(n, len(hand))
				lo = min(lo, n)
			}
			g.reveal(p, show, ternary(mode == "LookYouChoose", rc.you+1, 0))
			hand = g.chooseCards(rc.you, hand, lo, n, "take", prompt, true)
		default:
			if v, ok := a.P["UnlessType"]; ok && n > 1 { // one card of a kind will do instead
				var one []int
				for _, id := range hand {
					if getFilter(v).card(g, id, rc) {
						one = append(one, id)
					}
				}
				if got := g.chooseCards(p, one, 0, 1, "discard", prompt+" one of these instead of "+strconv.Itoa(n)+" cards", true); len(got) > 0 {
					hand = got
					break
				}
			}
			hand = g.chooseCards(p, hand, lo, n, "discard", prompt, true)
		}
		if len(hand) == 0 && mode == "Hand" && a.P.is("RememberDiscardingPlayers") { // an empty hand can be discarded as well
			g.remember(rc, PlayerRef(p))
		}
		drop(hand)
	}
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
		g.fire(Event{Mode: ternary(why == "scry", "Scry", "Surveil"), Player: p, N: n})
	}
}

// fromHandIfYouLike finds in a card's text that picking cards from a hand is up to the player.
var fromHandIfYouLike = regexp.MustCompile(`(?i)you may (exile|choose) an? [^.]*card|any number of cards from your hand|choose up to`)

// saysMay reports whether a text lets a player take fewer cards from a hand than there
// are, which a script leaves out. A trigger that asks whether to use it has asked already.
func (g *Game) saysMay(rc *rctx, a *Ability) bool {
	text := a.P["SpellDescription"]
	if it := rc.it; it != nil && it.TKey != "" {
		if t := g.DB.Get(it.Def).trigger(it.TKey); t != nil && !t.P.has("OptionalDecider") {
			text += t.P["TriggerDescription"]
		}
	} else if it != nil && len(it.Parts) > 0 {
		if r := g.DB.Get(it.Def).Ability(it.Parts[0].Key); r != nil {
			text += r.P["SpellDescription"]
		}
	}
	return fromHandIfYouLike.MatchString(text)
}

// eachTypes splits "EACH Island & Swamp", which asks for one card of each kind.
func eachTypes(s string) []string {
	if r, ok := strings.CutPrefix(s, "EACH "); ok {
		return splitKW(r)
	}
	return []string{s}
}

func zoneName(z Zone) string {
	for n, x := range zoneNames {
		if x == z {
			return n
		}
	}
	return ""
}

// gotTo tells whether something was just put where it should go. A token was
// there for a moment.
func (g *Game) gotTo(id int, to Zone) bool {
	c := &g.S.Cards[id]
	if c.Token && c.Zone == NoZone {
		for i := len(g.S.Events) - 1; i >= 0; i-- {
			if e := &g.S.Events[i]; e.Mode == "ChangesZone" && e.Card != nil && e.Card.I == id {
				return e.To == to
			}
		}
	}
	return c.Zone == to
}

// moved does what follows any effect that moves cards.
func (g *Game) moved(rc *rctx, a *Ability, r Ref, from Zone) {
	c := &g.S.Cards[r.I]
	if a.P.is("ForgetChanged") {
		g.memo(rc, func(m []Ref) []Ref {
			return slices.DeleteFunc(m, func(x Ref) bool { return x.K == "c" && x.I == r.I })
		})
	}
	if m := a.P["MarkAs"]; m != "" {
		c.mark(m, true)
		switch m {
		case "plotted":
			g.trigger(Event{Mode: "BecomesPlotted", Card: &r, Player: rc.you})
		case "foretold":
			g.trigger(Event{Mode: "Foretell", Player: rc.you, Card: &r})
		}
	}
	if a.P.is("Champion") {
		g.trigger(Event{Mode: "Championed", Card: &r, Source: refp(rc.src), Player: rc.you})
	}
	if a.P.is("RememberChanged") {
		g.remember(rc, r)
	} else if a.P.is("RememberLKI") {
		if from == Battlefield { // as it was there
			g.remember(rc, Ref{K: "c", I: r.I, Z: r.Z - 1})
		} else {
			g.remember(rc, r)
		}
	}
	if c.Zone == NoZone { // a token is no card that could be used later
		return
	}
	if a.P.is("Imprint") {
		g.imprint(rc, r)
	}
	if c.Zone == Exile && rc.src.K == "c" {
		n := g.note(rc.src)
		n.With = append(slices.Clone(n.With), r)
		if a.P.is("ExileFaceDown") {
			if from == Hand {
				g.slips(c.Owner, r.I)
			}
			c.Down = rc.you + 1
			for _, x := range g.defined(rc, a.P["DefinedExiler"]) {
				c.Down = x.I + 1
			}
		}
	}
	if d := durations[a.P["Duration"]]; a.P.has("Duration") && d != "perm" {
		e := Effect{Ref: r, Back: from}
		if n := a.P["ReturnAbility"]; n != "" {
			it := g.laterItem(rc, a)
			it.Exec = "V:" + n
			e.Then, e.Fits = &it, a.P.or("ReturnValid", "Card")
		}
		g.addEffect(e, rc, a)
	}
	if n := a.P["StaticEffect"]; n != "" && (!a.P.has("StaticEffectCheckSVar") || compare(g, rc, g.amount(rc, a.P["StaticEffectCheckSVar"]), a.P.or("StaticEffectSVarCompare", "GE1"))) && c.Zone == Battlefield {
		g.last(Lasting{Item: Item{Kind: "effect", Def: a.Def.Key, Src: rc.src, Ctrl: rc.you, Own: []Ref{r}, Eff: 1}, Stats: []string{"V:" + n}, Until: "perm", While: refp(r)})
		if g.Chars(r.I).Is("Aura") && c.Att == nil { // that is what it returned as
			g.chooseHost(r.I)
			g.touch()
		}
	}
}

func (g *Game) changeZone(rc *rctx, a *Ability) {
	s := g.S
	to := zoneNames[a.P["Destination"]]
	from := a.P["Origin"]
	if v, ok := a.P["OriginAlternative"]; ok {
		from += "," + v
	}
	if a.P.is("NoShuffle") {
		a = a.cloneWith("Shuffle", "False")
	}
	if v, ok := a.P["DestinationAlternative"]; ok {
		alt := false
		if x := a.P["DestAltSVar"]; x != "" { // a number says whether, and MANDATORY that there is no choice
			n, must := strings.CutPrefix(x, "MANDATORY ")
			alt = g.amount(rc, n) > 0 && (must || g.yes(rc.you, "may", g.name(rc.src.I)+": put it onto the "+strings.ToLower(v)+" instead?", rc.src, false))
		} else {
			p := rc.you
			for _, r := range g.defined(rc, a.P["AlternativeDecider"]) {
				if r.K == "p" {
					p = r.I
				}
			}
			label := func(z, pos string) string {
				if z == "Library" {
					return ternary(pos == "-1", "Bottom", "Top") + " of the library"
				}
				return z
			}
			alt = g.chooseN(p, "mode", g.name(rc.src.I)+": put it where?", rc.src, []string{label(a.P["Destination"], a.P["LibraryPosition"]), label(v, a.P["LibraryPositionAlternative"])}) == 1
		}
		if alt {
			a = a.cloneWith("Destination", v, "LibraryPosition", a.P.or("LibraryPositionAlternative", "0"))
			to = zoneNames[v]
		}
	}
	if rc.it.Eff != 0 && from == "Command" { // the effect ends itself
		s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.ID == rc.it.Eff })
		return
	}
	// Exiling the source as it was already gone would never end.
	if d := durations[a.P["Duration"]]; (d == "host" || d == "eothost" || d == "hostctl") && !g.onField(rc.src) {
		return
	}
	what := g.subjects(rc, a, "Self")
	if a.P.is("Hidden") && a.P.has("Defined") { // the target only has a say in it
		what = g.defined(rc, a.P["Defined"])
	}
	what = slices.Clone(what) // they may be what it is about to forget
	if a.P.is("Unimprint") {
		g.imprints(rc, func([]Ref) []Ref { return nil })
	}
	if !a.P.has("ValidTgts") {
		what = g.along(what)
	}
	forget := func() {
		if a.P.is("ForgetOtherRemembered") {
			g.memo(rc, func([]Ref) []Ref { return nil })
		}
	}
	if !a.P.has("ChangeType") { // else the choice may be among them
		forget()
	}
	o := enterOpts{tapped: a.P.is("Tapped"), attacked: a.P.or("Attacking", "False") != "False", at: g.aim(rc, a.P["Attacking"]), side: ternary(a.P.is("Transformed"), 1, 0)}
	if a.P.has("LeaveBattlefield") {
		o.fx = append(o.fx, Effect{Until: "perm", By: rc.you, Grants: []Grant{{K: "R", Def: "rules", Key: "V:ExileLeaving"}}})
	}
	o.counters = g.withCounters(rc, a)
	only := "" // each goes on something of this kind
	if v := a.P["AttachedTo"]; v != "" {
		if _, err := definedFunc(v); err != nil {
			only = v
		}
	}
	hostless := false // what it should go on is gone, so an Aura stays where it is
	if v := a.P.or("AttachedTo", a.P["AttachedToPlayer"]); v != "" && only == "" {
		if rs := slices.Clone(g.defined(rc, v)); len(rs) > 0 {
			if r := rs[0]; r.K == "c" && s.Cards[r.I].Zone == Battlefield && s.Cards[r.I].Z == r.Z+1 { // it has just been put there
				rs[0].Z++
			}
			if rs[0].K == "p" || g.onField(rs[0]) {
				o.att = &rs[0]
			}
		}
		hostless = o.att == nil
	}
	var got []Ref
	move := func(ids []int) {
		var was []Zone
		for _, id := range ids {
			was = append(was, s.Cards[id].Zone)
		}
		if n, err := strconv.Atoi(a.P["LibraryPosition"]); to == Library && err == nil && n > 0 {
			for _, id := range ids {
				g.put(id, Library, false)
				l := &s.Players[s.Cards[id].Owner].Library
				if s.Cards[id].Zone == Library {
					*l = slices.Insert(remove(*l, id), max(0, len(*l)-1-n), id)
				}
			}
		} else if to != Battlefield && len(ids) > 1 {
			g.putAll(ids, to, a.P["LibraryPosition"] == "-1")
		} else {
			for _, id := range ids {
				if to != Battlefield {
					g.put(id, to, a.P["LibraryPosition"] == "-1")
					continue
				}
				if o.side == 1 && (g.def(id).Alt == nil || !g.def(id).turns()) {
					continue
				}
				if d := g.def(id); hostless && (o.side == 0 && d.Is("Aura") || o.side == 1 && d.Alt.Is("Aura")) {
					continue
				}
				ctrl := s.Cards[id].Owner
				if v := a.P["GainControl"]; v == "True" {
					ctrl = rc.you
				} else if v != "" {
					for _, r := range g.defined(rc, v) {
						if r.K == "p" {
							ctrl = r.I
						}
					}
				}
				if a.P.is("FaceDown") {
					o.down, o.as = ctrl+1, g.downAs(rc, a)
				}
				if o.side == 1 {
					o.with = g.notes(g.ref(id)).With
				}
				if only != "" {
					c := &s.Cards[id]
					by := c.Ctrl
					c.Ctrl, c.Att = ctrl, nil
					g.chooseHostOf(id, only, rc)
					o.att, c.Att, c.Ctrl = c.Att, nil, by
					if o.att == nil {
						continue
					}
				}
				g.enter(id, ctrl, o)
			}
		}
		for i, id := range ids {
			if g.gotTo(id, to) {
				if to != Battlefield && s.Cards[id].Zone == to {
					for _, k := range sortedKeys(o.counters) {
						g.addCounters(id, k, o.counters[k])
					}
				}
				got = append(got, g.ref(id))
				g.moved(rc, a, g.ref(id), was[i])
				if to == Battlefield && (a.P["Defined"] == "Remembered" && !a.P.is("RememberChanged") || a.P.is("RememberTargets")) { // what follows is about the card as it is now
					now := func(m []Ref) []Ref {
						m = slices.Clone(m)
						for k := range m {
							if m[k].K == "c" && m[k].I == id {
								m[k] = g.ref(id)
							}
						}
						return m
					}
					if rc.it.Eff != 0 { // the effect itself was about the card as it was
						rc.it.Own = now(rc.it.Own)
					} else {
						g.memo(rc, now)
					}
				}
			}
		}
	}
	defer func() {
		if to == Battlefield {
			g.atEnd(rc, a.P["AtEOT"], got)
		}
		if f, ok := a.P["AttachAfter"]; ok {
			for _, r := range got {
				on := slices.DeleteFunc(slices.Clone(g.matching(rc, f, Battlefield)), func(id int) bool { return id == r.I || g.cantAttach(r, g.ref(id)) })
				for _, id := range g.chooseCards(rc.you, on, min(1, len(on)), 1, "target", g.name(r.I)+": attach to", false) {
					g.attach(rc.you, r, g.ref(id))
				}
			}
		}
	}()

	// Where everyone sees the cards, it is this card unless something else is said.
	hidden := a.P.is("Hidden") || (zoneIn(from, Library) || zoneIn(from, Hand)) && !a.P.has("Defined")
	// With a ChangeType, cards are looked for, and a target is the player to whom they belong.
	if !a.P.has("ChangeType") && (a.P.has("ValidTgts") || a.P.has("Defined") || !hidden) {
		if !g.optional(rc, a, rc.you) {
			return
		}
		var ids []int
		for _, r := range what {
			if r.K == "e" { // a lasting effect is over
				s.Lasting = slices.DeleteFunc(slices.Clone(s.Lasting), func(l Lasting) bool { return l.ID == r.I })
				g.touch()
			}
			if r.K == "s" { // a spell put somewhere without countering it
				if i := slices.IndexFunc(s.Stack, func(it Item) bool { return it.ID == r.I && it.Kind == "spell" }); i >= 0 {
					r = s.Stack[i].Src
				}
			}
			if r.K != "c" || slices.Contains(ids, r.I) {
				continue
			}
			c := &s.Cards[r.I]
			if e := rc.it.rep; e != nil && e.Mode == "Moved" && e.Card.I == r.I && to != Battlefield {
				e.To, e.upd, e.with = to, true, o.counters // it goes there instead
				if to == Exile && rc.src.K == "c" {
					n := g.note(rc.src)
					n.With = append(slices.Clone(n.With), Ref{K: "c", I: r.I, Z: c.Z + 1})
				}
				continue
			}
			// A dies trigger's card is one zone change on from the event's permanent.
			if to == Exile && c.Zone == Battlefield && g.kept("CantExile", r.I, false) {
				continue
			}
			if c.Zone == NoZone || from != "" && !zoneIn(from, c.Zone) || c.Z != r.Z && c.Z != r.Z+1 {
				continue
			}
			ids = append(ids, r.I)
		}
		move(ids)
		if to == Library && a.P.is("Shuffle") {
			for p := range s.Players {
				if slices.ContainsFunc(ids, func(id int) bool { return s.Cards[id].Owner == p }) || a.P.has("Defined") && p == rc.you {
					g.shuffle(p)
				}
			}
		}
		return
	}
	for i, p := range g.players(rc, a, "You") {
		aimed := a.P.has("ValidTgts")
		who := p
		if aimed && !a.P.has("DefinedPlayer") {
			who = rc.you
		}
		for _, r := range g.single(rc, g.defined(rc, a.P["Chooser"]), "Which player chooses?") {
			if r.K == "p" {
				who = r.I
			}
		}
		if a.P.is("RememberSearcher") {
			if a.P.has("Optional") && !g.yes(who, "may", g.name(rc.src.I)+": search your library?", rc.src, false) {
				continue
			}
			g.remember(rc, PlayerRef(p))
		}
		known := a.P.has("ChooseFromDefined") // these are at hand, so nobody searches for them or shuffles
		searches, boss := who == p && zoneIn(from, Library) && !known, false
		if searches {
			who, boss = g.seeker(p)
		}
		if aimed && who != p && zoneIn(from, Hand) {
			g.reveal(p, s.Players[p].Hand, 0)
		}
		var picked []int
		// Out in the open the cards are anyone's, unless their kind says whose.
		anyones := !aimed && !a.P.has("DefinedPlayer") && !zoneIn(from, Library) && !zoneIn(from, Hand)
		n := g.amount(rc, a.P.or("ChangeNum", "1"))
		kinds := eachTypes(a.P.or("ChangeType", "Card"))
		for _, kind := range kinds {
			var ids []int
			for _, z := range strings.Split(from, ",") {
				for _, id := range g.matching(rc, kind, zoneNames[z]) {
					if c := &s.Cards[id]; (anyones || ternary(c.Zone == Battlefield, c.Ctrl, c.Owner) == p) && !slices.Contains(picked, id) && (c.Zone != Library || known || !g.searchless(who) && !(who == rc.you && g.selfSearchless(who)) && g.inReach(who, id)) {
						ids = append(ids, id)
					}
				}
			}
			if v, ok := a.P["ChooseFromDefined"]; ok {
				from := g.defined(rc, v)
				ids = slices.DeleteFunc(ids, func(id int) bool { return !slices.Contains(from, g.ref(id)) })
			}
			n := min(n, len(ids))
			lo := n
			must := a.P.is("Mandatory") // nobody has to put something from their hand onto the battlefield
			if (zoneIn(from, Library) || aimed || a.P.is("Hidden") || from == "Hand" && to == Battlefield) && !must || a.P.has("Optional") || a.P.is("AnyNumber") || !must && from == "Hand" && g.saysMay(rc, a) {
				lo = 0
			}
			if n <= 0 {
				ids = nil
			} else if a.P.is("AtRandom") {
				ids = g.random(ids, n)
			} else if a.P.is("DifferentNames") {
				ids = g.chooseSome(who, ids, n, g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), func(got []int, id int) bool {
					return !slices.ContainsFunc(got, func(x int) bool { return g.name(x) == g.name(id) })
				})
			} else if a.P.is("ShareLandType") {
				ids = g.chooseSome(who, ids, n, g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a land"), func(got []int, id int) bool {
					return len(got) == 0 || slices.ContainsFunc(g.Chars(id).Types, func(t string) bool {
						return landType(t) && !slices.ContainsFunc(got, func(x int) bool { return !g.Chars(x).Is(t) })
					})
				})
			} else if v, ok := a.P["WithTotalCMC"]; ok {
				ids = g.chooseSome(who, ids, n, g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), g.within(g.amount(rc, v)))
			} else {
				ids = g.chooseCards(who, ids, lo, n, "search", g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), false)
			}
			picked = append(picked, ids...)
		}
		if i == 0 {
			forget()
		}
		if zoneIn(from, Library) && (to != Battlefield && !a.P.is("NoReveal") && a.P.has("ChangeType") && a.P["ChangeType"] != "Card" || a.P.is("Reveal")) {
			g.reveal(p, picked, 0)
		}
		g.found = searches
		if boss { // what is found is exiled before the effect can do anything with it
			for _, id := range picked {
				g.put(id, Exile, false)
			}
			picked = nil
		}
		if to == Library && zoneIn(from, Library) && a.P["Shuffle"] != "False" && !known { // shuffle, then put it on top
			for _, r := range g.refs(picked) {
				s.Players[p].Library = remove(s.Players[p].Library, r.I)
			}
			g.shuffle(p)
			s.Players[p].Library = append(s.Players[p].Library, picked...)
			move(picked)
			g.found = false
			g.trigger(Event{Mode: "SearchedLibrary", Player: ternary(searches, p, who), Combat: searches})
			continue
		}
		move(picked)
		g.found = false
		if known && !a.P.is("Shuffle") {
			continue
		}
		if zoneIn(from, Library) {
			g.trigger(Event{Mode: "SearchedLibrary", Player: ternary(searches, p, who), Combat: searches})
		}
		if from == "Library" && a.P["Shuffle"] != "False" || zoneIn(from, Library) && !a.P.has("Shuffle") || a.P.is("Shuffle") {
			g.shuffle(p)
		}
	}
}

func (g *Game) changeZoneAll(rc *rctx, a *Ability) {
	var ids []int
	for _, z := range strings.Split(a.P["Origin"], ",") {
		ids = append(ids, g.matching(rc, a.P.or("ChangeType", "Card"), zoneNames[z])...)
	}
	if !a.P.is("UseAllOriginZones") && (a.P.has("ValidTgts") || a.P.has("Defined") || a.P.has("DefinedPlayer")) {
		ps := g.players(rc, a, "")
		ids = slices.DeleteFunc(ids, func(id int) bool {
			c := &g.S.Cards[id]
			return !slices.Contains(ps, ternary(c.Zone == Battlefield, c.Ctrl, c.Owner))
		})
	}
	if a.P.is("ForgetOtherRemembered") {
		g.memo(rc, func([]Ref) []Ref { return nil })
	}
	if a.P.is("RandomOrder") {
		ids = g.random(ids, len(ids))
	}
	to := zoneNames[a.P["Destination"]]
	var was []Zone
	var owners [MaxPlayers]bool
	for _, id := range ids {
		was = append(was, g.S.Cards[id].Zone)
		owners[g.S.Cards[id].Owner] = true
	}
	if to == Battlefield {
		o := enterOpts{tapped: a.P.is("Tapped")}
		o.counters = g.withCounters(rc, a)
		for _, id := range ids {
			ctrl := ternary(a.P.is("GainControl"), rc.you, g.S.Cards[id].Owner)
			if a.P.is("FaceDown") {
				o.down, o.as = ctrl+1, g.downAs(rc, a)
			}
			g.enter(id, ctrl, o)
		}
	} else {
		g.putAll(ids, to, a.P["LibraryPosition"] == "-1")
		if a.P.is("RandomOrder") {
			g.forget(ids)
		}
	}
	for i, id := range ids {
		if g.gotTo(id, to) {
			g.moved(rc, a, g.ref(id), was[i])
		}
	}
	if to == Library && !a.P.has("LibraryPosition") || a.P.is("Shuffle") {
		for p := range owners {
			if owners[p] {
				g.shuffle(p)
			}
		}
	}
}

// startWith puts players in turn order, starting with StartingWith$: whoever it is
// up to, or the next opponent.
func (g *Game) startWith(rc *rctx, a *Ability, rs []Ref) {
	v, ok := a.P["StartingWith"]
	if !ok {
		return
	}
	n := len(g.S.Players)
	first := rc.you + ternary(v == "You", 0, 1)
	slices.SortStableFunc(rs, func(a, b Ref) int { return (a.I-first+n)%n - (b.I-first+n)%n })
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
			who = r.I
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
		if v, has := a.P["WithTotalCMC"]; has {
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
			g.moved(rc, a, r, Library)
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
			if r.K == "c" && g.S.Cards[r.I].Zone != NoZone && (g.S.Cards[r.I].Z == r.Z || g.S.Cards[r.I].Z == r.Z+1) {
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

// item finds something on the stack. The pointer is good until the stack changes.
func (g *Game) item(r Ref) *Item {
	for i := range g.S.Stack {
		if r.K == "s" && g.S.Stack[i].ID == r.I || r.K == "c" && g.S.Stack[i].Kind == "spell" && g.S.Stack[i].Src.I == r.I {
			return &g.S.Stack[i]
		}
	}
	return nil
}

// left is a spell or ability that has been countered, if it is still known.
func (g *Game) left(r Ref) *Item {
	if i := slices.IndexFunc(g.S.Gone, func(x Item) bool { return r.K == "s" && x.ID == r.I }); i >= 0 {
		return &g.S.Gone[i]
	}
	return nil
}

// gone keeps what leaves the stack without resolving, for whatever it set off
// and is still to come, such as an ability that copies it, or for what does
// more than countering it.
func (g *Game) gone(it Item) {
	s := g.S
	about := func(x Item) bool { return x.Trig != nil && x.Trig.Item == it.ID }
	aimed := func(x Item) bool { // what countered it has more to say about it
		return slices.ContainsFunc(x.Parts, func(p Part) bool { return slices.Contains(p.Targets, Ref{K: "s", I: it.ID}) })
	}
	if slices.ContainsFunc(s.Stack, about) || slices.ContainsFunc(s.Waiting, about) || g.now != nil && (about(*g.now) || aimed(*g.now)) {
		if it.Kind == "spell" {
			it.MV = g.CMC(it.Src.I)
			c := &s.Cards[it.Src.I]
			it.X, it.Cast = c.X, c.Cast
		}
		s.Gone = append(s.Gone, it)
	}
}

// copies is how many copies somebody makes who is told to make n: "instead copy
// it that many times plus an additional time".
func (g *Game) copies(it *Item, p, n int) int {
	if len(it.Parts) > 0 && g.DB.Get(it.Def).Ability(it.Parts[0].Key).P.is("CantCopy") { // it says so itself
		return 0
	}
	if n < 1 || it.Kind != "spell" {
		return n
	}
	e := Event{Mode: "CopySpell", Card: &it.Src, Player: p, N: n, Item: it.ID}
	if !g.replace(&e) {
		return 0
	}
	return e.N
}

// copyItem puts a copy of a spell or ability on the stack.
func (g *Game) copyItem(it Item, ctrl int, retarget bool) {
	if g.restricted("CantBeCopied", it.Src.I) {
		return
	}
	it.Ctrl = ctrl
	if it.Kind == "spell" {
		old := g.S.Cards[it.Src.I]
		id := g.newToken(it.Def, ctrl, StackZone)
		c := &g.S.Cards[id]
		if c.X, c.Cast = old.X, nil; old.Zone != StackZone && it.Cast != nil {
			c.X, old.Cast = it.X, it.Cast
		}
		if old.Cast != nil {
			n := *old.Cast
			n.By, n.From = ctrl, NoZone // a copy was not cast
			c.Cast = &n
		}
		it.Src, it.Exile, it.Sure, it.Cast = g.ref(id), false, false, c.Cast
	}
	if retarget {
		g.retarget(&it, ctrl)
	}
	g.push(it)
	g.event(Event{Mode: "CopySpell", Card: &it.Src, Player: ctrl, Item: g.S.Stack[len(g.S.Stack)-1].ID, Text: it.Text})
	if it.Kind == "spell" {
		g.trigger(Event{Mode: "SpellCopy", Card: &it.Src, Player: ctrl, Item: g.S.Stack[len(g.S.Stack)-1].ID})
	}
	g.trigger(Event{Mode: "SpellCastOrCopy", Card: &it.Src, Player: ctrl, Item: g.S.Stack[len(g.S.Stack)-1].ID})
}

// retarget lets a player choose new targets for something on the stack.
// copyAround copies a spell or ability with one target for everything else of a
// kind that it could have targeted.
func (g *Game) copyAround(rc *rctx, it Item, p int, f string) {
	at := slices.IndexFunc(it.Parts, func(x Part) bool { return len(x.Targets) > 0 })
	if at < 0 {
		return
	}
	x := it
	x.Ctrl = p
	fl, was := getFilter(f), it.Parts[at].Targets[0]
	for _, r := range g.legalTargets(&rctx{src: it.Src, you: p, it: &x, part: at}, g.DB.Get(it.Def).Ability(it.Parts[at].Key)) {
		if r == was || r.K == "p" && !fl.player(g, r.I, rc) || r.K == "c" && !fl.card(g, r.I, rc) || r.K == "s" {
			continue
		}
		c := it
		c.Parts = slices.Clone(it.Parts)
		for i := range c.Parts { // later parts may be about the same target
			if len(c.Parts[i].Targets) > 0 {
				c.Parts[i].Targets = []Ref{r}
			}
		}
		g.copyItem(c, p, false)
	}
}

// radiant adds every other creature that shares a color with the target.
func (g *Game) radiant(rc *rctx, a *Ability, rs []Ref) []Ref {
	if !a.P.is("Radiance") || len(rs) == 0 || rs[0].K != "c" {
		return rs
	}
	out := slices.Clone(rs)
	for _, id := range g.matching(rc, "Creature", Battlefield) {
		if g.Chars(id).Colors&g.charsLast(rs[0]).Colors != 0 && !slices.Contains(out, g.ref(id)) {
			out = append(out, g.ref(id))
		}
	}
	return out
}

func (g *Game) retarget(it *Item, p int) {
	if !slices.ContainsFunc(it.Parts, func(x Part) bool { return len(x.Targets) > 0 }) || !g.yes(p, "retarget", "Choose new targets for "+it.Text+"?", it.Src, false) {
		return
	}
	it.Parts = slices.Clone(it.Parts)
	for i := range it.Parts {
		n := len(it.Parts[i].Targets)
		if n == 0 {
			continue
		}
		a := g.DB.Get(it.Def).Ability(it.Parts[i].Key)
		rs := g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: it, part: i}, a)
		if len(rs) >= n {
			it.Parts[i].Targets = g.chooseRef(Decision{Player: p, Why: "target", Prompt: it.Text + ": choose a new target", Min: n, Max: n, Harm: harmful(a), Source: &it.Src}, rs)
		}
	}
}

// redirect makes something a target of a spell or ability in place of one of its
// targets, or of all that one instruction has, as far as it could be chosen for that.
func (g *Game) redirect(rc *rctx, item, to Ref, one bool) {
	i := slices.IndexFunc(g.S.Stack, func(it Item) bool { return item.K == "s" && it.ID == item.I })
	if i < 0 {
		return
	}
	it := g.S.Stack[i]
	it.Parts = slices.Clone(it.Parts)
	var at [][2]int
	var was []string
	for k, x := range it.Parts {
		if len(x.Targets) == 0 || slices.Contains(x.Targets, to) ||
			!slices.Contains(g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: &it, part: k}, g.DB.Get(it.Def).Ability(x.Key)), to) {
			continue
		}
		if !one {
			sum := 0
			for _, n := range x.Div {
				sum += n
			}
			it.Parts[k].Targets = []Ref{to}
			if x.Div != nil {
				it.Parts[k].Div = []int{sum}
			}
		}
		for n, r := range x.Targets {
			at, was = append(at, [2]int{k, n}), append(was, g.refName(r))
		}
	}
	if len(at) == 0 {
		return
	}
	if one {
		c := at[0]
		if len(at) > 1 {
			c = at[g.chooseN(rc.you, "retarget", g.name(rc.src.I)+": change which target of "+it.Text+"?", rc.src, was)]
		}
		ts := slices.Clone(it.Parts[c[0]].Targets)
		ts[c[1]] = to
		it.Parts[c[0]].Targets = ts
	}
	g.S.Stack[i] = it
	g.event(Event{Mode: "Retargeted", Card: &it.Src, Target: &to, Player: rc.you, Item: it.ID, Text: it.Text})
	g.trigger(Event{Mode: "BecomesTarget", Target: &to, Source: &it.Src, Player: it.Ctrl, Item: it.ID, Seq: g.S.Seq})
}

// attempt does something that may turn out to be impossible half way, such as
// casting a spell whose chosen target makes it cost more. Then nothing happens.
func (g *Game) attempt(f func()) (ok bool) {
	was := g.S.Clone()
	defer func() {
		if r := recover(); r != nil {
			if _, isUndo := r.(undo); !isUndo {
				panic(r)
			}
			g.S = was
			g.touch()
			ok = false
		}
	}()
	f()
	return true
}

// withCounters are the counters that an effect has cards enter with.
func (g *Game) withCounters(rc *rctx, a *Ability) map[string]int {
	if !a.P.has("WithCountersType") {
		return nil
	}
	out, n := map[string]int{}, g.amount(rc, a.P.or("WithCountersAmount", "1"))
	for _, k := range strings.Split(a.P["WithCountersType"], ",") {
		out[k] += n
	}
	return out
}
