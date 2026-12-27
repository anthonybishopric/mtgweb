package engine

import (
	"fmt"
	"slices"
	"strings"
)

// defined resolves a Forge "Defined$" name to cards and players.
func (g *Game) defined(rc *rctx, name string) []Ref {
	s := g.S
	one := func(r *Ref) []Ref {
		if r == nil {
			return nil
		}
		return []Ref{*r}
	}
	// A card reference made as it left the battlefield follows it to where it went.
	follow := func(r *Ref) []Ref {
		if r == nil {
			return nil
		}
		return []Ref{*r}
	}
	var trig Event
	if rc.it != nil && rc.it.Trig != nil {
		trig = *rc.it.Trig
	}
	players := func(rs []Ref, owner bool) (out []Ref) {
		for _, r := range rs {
			p := r.I
			switch r.K {
			case "c":
				if owner {
					p = s.Cards[r.I].Owner
				} else {
					p = g.ctrlLast(r)
				}
			case "s":
				p = -1
				if rc.it != nil {
					p = 1 - rc.it.Ctrl
				}
				for _, it := range s.Stack {
					if it.ID == r.I {
						p = it.Ctrl
					}
				}
			}
			if x := PlayerRef(p); p >= 0 && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		return
	}
	switch name {
	case "You", "Player.You":
		return []Ref{PlayerRef(rc.you)}
	case "Opponent", "Player.Opponent", "Player.Other", "OpponentYouCtrl":
		return []Ref{PlayerRef(1 - rc.you)}
	case "Player", "Each":
		return []Ref{PlayerRef(s.Active), PlayerRef(1 - s.Active)}
	case "Self", "CardSource":
		return []Ref{rc.src}
	case "Targeted", "ParentTarget", "ThisTargetedCard", "TargetedPlayer", "ThisTargetedPlayer", "TargetedCard":
		if rc.it == nil {
			return nil
		}
		var out []Ref
		for i := rc.part; i >= 0 && i < len(rc.it.Parts); i-- {
			if t := rc.it.Parts[i].Targets; len(t) > 0 {
				for _, r := range t {
					if !strings.HasSuffix(name, "Player") || r.K == "p" {
						out = append(out, r)
					}
				}
				if len(out) > 0 {
					return out
				}
			}
		}
		return nil
	case "TargetedController":
		return players(g.defined(rc, "Targeted"), false)
	case "TargetedOwner":
		return players(g.defined(rc, "Targeted"), true)
	case "TargetedOrController":
		return players(g.defined(rc, "Targeted"), false)
	case "TriggeredCard", "TriggeredCardLKICopy", "TriggeredNewCardLKICopy", "TriggeredNewCard":
		return follow(trig.Card)
	case "TriggeredCardController":
		return players(one(trig.Card), false)
	case "TriggeredCardOwner":
		return players(one(trig.Card), true)
	case "TriggeredAttacker", "TriggeredAttackerLKICopy":
		if trig.Mode == "Blocks" {
			return one(trig.Target)
		}
		return one(trig.Card)
	case "TriggeredBlocker", "TriggeredBlockerLKICopy":
		return one(trig.Card)
	case "TriggeredSource", "TriggeredSourceLKICopy":
		return one(trig.Source)
	case "TriggeredSourceController":
		return players(one(trig.Source), false)
	case "TriggeredTarget", "TriggeredTargetLKICopy":
		return one(trig.Target)
	case "TriggeredPlayer", "TriggeredActivator", "TriggeredAttackingPlayer":
		if rc.it != nil && rc.it.Trig != nil {
			return []Ref{PlayerRef(trig.Player)}
		}
		return nil
	case "TriggeredDefendingPlayer":
		return []Ref{PlayerRef(1 - s.Active)}
	case "TriggeredSpell":
		return []Ref{{K: "s", I: trig.Item}}
	case "Enchanted", "Equipped", "EnchantedController", "EquippedController":
		src := &s.Cards[rc.src.I]
		a := src.Att
		if src.Z != rc.src.Z && src.Last != nil {
			a = src.Last.Att
		}
		if strings.HasSuffix(name, "Controller") {
			return players(one(a), false)
		}
		return one(a)
	case "Remembered", "RememberedLKI", "RememberedCard":
		if rc.it != nil {
			return rc.it.Mem
		}
		return nil
	case "RememberedController":
		if rc.it != nil {
			return players(rc.it.Mem, false)
		}
		return nil
	case "RememberedOwner":
		if rc.it != nil {
			return players(rc.it.Mem, true)
		}
		return nil
	case "Sacrificed", "Discarded":
		if rc.it != nil {
			return rc.it.Paid
		}
		return nil
	case "TopOfLibrary", "TopOfLibraryYou":
		if l := s.Players[rc.you].Library; len(l) > 0 {
			return []Ref{g.ref(l[len(l)-1])}
		}
		return nil
	}
	if f, ok := strings.CutPrefix(name, "Valid "); ok {
		var out []Ref
		for _, id := range s.Field {
			if getFilter(f).card(g, id, rc) {
				out = append(out, g.ref(id))
			}
		}
		return out
	}
	if strings.Contains(name, " & ") {
		var out []Ref
		for _, n := range strings.Split(name, " & ") {
			out = append(out, g.defined(rc, n)...)
		}
		return out
	}
	return nil
}

var definedNames = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Fields(`You Player.You Opponent Player.Opponent Player.Other Player Self CardSource Targeted ParentTarget
		ThisTargetedCard TargetedPlayer ThisTargetedPlayer TargetedCard TargetedController TargetedOwner TargetedOrController TriggeredCard
		TriggeredCardLKICopy TriggeredNewCardLKICopy TriggeredNewCard TriggeredCardController TriggeredCardOwner TriggeredAttacker
		TriggeredAttackerLKICopy TriggeredBlocker TriggeredBlockerLKICopy TriggeredSource TriggeredSourceLKICopy TriggeredSourceController
		TriggeredTarget TriggeredTargetLKICopy TriggeredPlayer TriggeredActivator TriggeredAttackingPlayer TriggeredDefendingPlayer
		TriggeredSpell Enchanted Equipped EnchantedController EquippedController Remembered RememberedLKI RememberedCard RememberedController
		RememberedOwner Sacrificed Discarded TopOfLibrary TopOfLibraryYou`) {
		m[n] = true
	}
	return m
}()

// subjects is what an effect applies to: its targets if it has any of its own,
// otherwise what Defined$ names, otherwise the default.
func (g *Game) subjects(rc *rctx, a *Ability, def string) []Ref {
	if a.P.has("ValidTgts") {
		return rc.it.Parts[rc.part].Targets
	}
	return g.defined(rc, a.P.or("Defined", def))
}

func (g *Game) players(rc *rctx, a *Ability, def string) (out []int) {
	rs := g.subjects(rc, a, def)
	if d, ok := a.P["DefinedPlayer"]; ok {
		rs = g.defined(rc, d)
	}
	for _, r := range rs {
		if r.K == "p" {
			out = append(out, r.I)
		}
	}
	return
}

// permanents keeps the subjects that are still the same objects on the battlefield.
func (g *Game) permanents(rc *rctx, a *Ability, def string) (out []int) {
	for _, r := range g.subjects(rc, a, def) {
		if r.K == "c" && g.onField(r) {
			out = append(out, r.I)
		}
	}
	return
}

func (g *Game) conditionOK(rc *rctx, p Params) bool {
	if f, ok := p["ConditionPresent"]; ok {
		n := 0
		if d, ok := p["ConditionDefined"]; ok {
			for _, r := range g.defined(rc, d) {
				x := *rc
				x.last = r.K == "c" && g.S.Cards[r.I].Z != r.Z
				if r.K == "c" && getFilter(f).card(g, r.I, &x) {
					n++
				}
			}
		} else {
			z := Battlefield
			if s, ok := p["ConditionZone"]; ok {
				z = zoneNames[s]
			}
			n = g.countValid(rc, f, z)
		}
		if !compare(g, rc, n, p.or("ConditionCompare", "GE1")) {
			return false
		}
	}
	if v, ok := p["ConditionCheckSVar"]; ok && !compare(g, rc, g.amount(rc, v), p.or("ConditionSVarCompare", "GE1")) {
		return false
	}
	if c, ok := p["Condition"]; ok && c == "Kicked" && !(rc.it.Kicked || g.S.Cards[rc.src.I].Kicked) {
		return false
	}
	return true
}

func (g *Game) resolveTop() {
	s := g.S
	it := s.Stack[len(s.Stack)-1]
	s.Stack = s.Stack[:len(s.Stack)-1]
	d := g.DB.Get(it.Def)

	// Drop targets that have become illegal; if there were targets and none is
	// left, the whole thing does nothing.
	had, have := false, false
	it.Parts = slices.Clone(it.Parts)
	for i := range it.Parts {
		p := &it.Parts[i]
		if len(p.Targets) == 0 {
			continue
		}
		had = true
		legal := g.legalTargets(&rctx{src: it.Src, you: it.Ctrl, it: &it, part: i}, d.Ability(p.Key))
		p.Targets = slices.DeleteFunc(slices.Clone(p.Targets), func(r Ref) bool { return !slices.Contains(legal, r) })
		have = have || len(p.Targets) > 0
	}
	fizzled := had && !have
	g.event(Event{Mode: ternary(fizzled, "Fizzle", "Resolve"), Card: &it.Src, Player: it.Ctrl, Item: it.ID, Text: it.Text})

	if it.Kind == "spell" {
		id := it.Src.I
		if d.IsPermanent() {
			if fizzled {
				g.put(id, Graveyard, false)
				return
			}
			o := enterOpts{}
			if d.Is("Aura") && len(it.Parts) > 0 && len(it.Parts[0].Targets) > 0 {
				o.att = &it.Parts[0].Targets[0]
			}
			g.enter(id, it.Ctrl, o)
			return
		}
		if !fizzled {
			g.runParts(&it)
		}
		if c := &s.Cards[id]; c.Zone == StackZone {
			g.put(id, ternary(it.Flash, Exile, Graveyard), false)
		}
		return
	}
	if fizzled {
		return
	}
	if it.TKey > 0 {
		t := d.Triggers[it.TKey-1]
		rc := &rctx{src: it.Src, you: it.Ctrl, it: &it}
		// An "if" condition is checked again as the trigger resolves.
		if !t.P.is("NoResolvingCheck") && !g.presentOK(rc, t.P) {
			return
		}
		if w, ok := t.P["OptionalDecider"]; ok {
			for _, r := range g.defined(rc, w) {
				if r.K == "p" && !g.yes(r.I, "may", strings.ReplaceAll(t.P["TriggerDescription"], "CARDNAME", d.Name), it.Src, false) {
					return
				}
			}
		}
		if a := d.Ability(t.Exec); a.Kind == "AB" && a.P.has("Cost") && a.P["Cost"] != "0" {
			if !g.offerCost(it.Ctrl, it.Src.I, a.P["Cost"], d.Name+": pay "+costText(a.P["Cost"])+"?") {
				return
			}
		}
	}
	g.runParts(&it)
}

func (g *Game) runParts(it *Item) {
	for i := range it.Parts {
		a := g.DB.Get(it.Def).Ability(it.Parts[i].Key)
		rc := &rctx{src: it.Src, you: it.Ctrl, it: it, part: i}
		if a.P.has("ValidTgts") && len(it.Parts[i].Targets) == 0 || !g.conditionOK(rc, a.P) {
			continue
		}
		if a.P.has("Optional") || a.P.has("OptionalDecider") {
			if !g.yes(it.Ctrl, "may", g.name(it.Src.I)+": "+strings.ToLower(a.API)+"?", it.Src, false) {
				continue
			}
		}
		if u, ok := a.P["UnlessCost"]; ok {
			paid := false
			for _, r := range g.defined(rc, a.P.or("UnlessPayer", ternary(a.API == "Counter", "TargetedController", "You"))) {
				if r.K != "p" {
					continue
				}
				if u == "X" || u == "Y" {
					u = fmt.Sprint(g.amount(rc, u))
				}
				if g.offerCost(r.I, it.Src.I, u, g.name(it.Src.I)+": pay "+costText(u)+"?") {
					paid = true
				}
			}
			if paid != a.P.is("UnlessSwitched") {
				continue
			}
		}
		if a.P.is("RememberTargets") {
			it.Mem = append(slices.Clone(it.Mem), it.Parts[i].Targets...)
		}
		if f := effects[a.API]; f.run != nil {
			f.run(g, rc, a)
		}
		g.touch()
	}
}

// laterItem makes the stack item for a delayed or reflexive trigger.
func (g *Game) laterItem(rc *rctx, a *Ability) Item {
	it := Item{Kind: "trigger", Def: rc.it.Def, Src: rc.src, Ctrl: rc.you, Exec: "V:" + a.P["Execute"], Text: g.name(rc.src.I) + " trigger",
		Trig: rc.it.Trig, X: rc.it.X, Kicked: rc.it.Kicked, Paid: rc.it.Paid}
	if d, ok := a.P["RememberObjects"]; ok {
		it.Mem = slices.Clone(g.defined(rc, d))
	}
	return it
}

func (g *Game) remember(rc *rctx, r Ref) { rc.it.Mem = append(slices.Clone(rc.it.Mem), r) }

func (g *Game) addEffect(e Effect, rc *rctx, a *Ability) {
	e.By = rc.you
	g.S.Clock++
	e.TS = g.S.Clock
	switch a.P["Duration"] {
	case "Permanent":
		e.Until = "perm"
	case "UntilYourNextTurn":
		e.Until = "next"
	default:
		e.Until = "eot"
	}
	g.S.Effects = append(g.S.Effects, e)
	g.touch()
}

type effect struct {
	params string // the parameters it understands, besides the common ones
	run    func(g *Game, rc *rctx, a *Ability)
}

// effects implements Forge's ability types. A card that uses a type or a
// parameter that is not listed here is rejected by Validate.
var effects map[string]effect

func init() {
	effects = map[string]effect{
		"DealDamage": {"NumDmg DamageSource", func(g *Game, rc *rctx, a *Ability) {
			n := g.amount(rc, a.P["NumDmg"])
			src := rc.src
			if d, ok := a.P["DamageSource"]; ok {
				if rs := g.defined(rc, d); len(rs) > 0 {
					src = rs[0]
				}
			}
			for _, r := range g.subjects(rc, a, "You") {
				g.damage(src, r, n, false)
			}
		}},
		"DamageAll": {"NumDmg ValidCards ValidPlayers", func(g *Game, rc *rctx, a *Ability) {
			n := g.amount(rc, a.P["NumDmg"])
			if f, ok := a.P["ValidCards"]; ok {
				for _, id := range g.matching(rc, f, Battlefield) {
					g.damage(rc.src, g.ref(id), n, false)
				}
			}
			if f, ok := a.P["ValidPlayers"]; ok {
				for p := range g.S.Players {
					if getFilter(f).player(g, p, rc) {
						g.damage(rc.src, PlayerRef(p), n, false)
					}
				}
			}
		}},
		"Draw": {"NumCards", func(g *Game, rc *rctx, a *Ability) {
			for _, p := range g.players(rc, a, "You") {
				g.draw(p, g.amount(rc, a.P.or("NumCards", "1")))
			}
		}},
		"GainLife": {"LifeAmount", func(g *Game, rc *rctx, a *Ability) {
			for _, p := range g.players(rc, a, "You") {
				g.gainLife(p, g.amount(rc, a.P["LifeAmount"]))
			}
		}},
		"LoseLife": {"LifeAmount", func(g *Game, rc *rctx, a *Ability) {
			for _, p := range g.players(rc, a, "You") {
				g.loseLife(p, g.amount(rc, a.P["LifeAmount"]))
			}
		}},
		"Destroy": {"NoRegen", func(g *Game, rc *rctx, a *Ability) {
			g.destroy(g.permanents(rc, a, "Self"), a.P.is("NoRegen"))
		}},
		"DestroyAll": {"ValidCards NoRegen", func(g *Game, rc *rctx, a *Ability) {
			g.destroy(g.matching(rc, a.P["ValidCards"], Battlefield), a.P.is("NoRegen"))
		}},
		"Regenerate": {"", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.permanents(rc, a, "Self") {
				g.addEffect(Effect{Ref: g.ref(id), Regen: true}, rc, a)
			}
		}},
		"DelayedTrigger": {"Mode Phase ValidPlayer NextTurn Execute RememberObjects TriggerDescription", func(g *Game, rc *rctx, a *Ability) {
			it := g.laterItem(rc, a)
			l := Delayed{Phase: a.P["Phase"], Turn: g.S.Turn, Of: -1, Item: it}
			if a.P.is("NextTurn") {
				l.Turn++
			}
			if a.P["ValidPlayer"] == "You" {
				l.Of = rc.you
			}
			g.S.Later = append(g.S.Later, l)
		}},
		"ImmediateTrigger": {"Execute RememberObjects TriggerDescription", func(g *Game, rc *rctx, a *Ability) {
			g.S.Waiting = append(g.S.Waiting, g.laterItem(rc, a))
		}},
		"Tap": {"ETB", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.permanents(rc, a, "Self") {
				g.tap(id)
			}
		}},
		"Untap": {"", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.permanents(rc, a, "Self") {
				g.S.Cards[id].Tapped = false
			}
		}},
		"TapAll": {"ValidCards", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.matching(rc, a.P["ValidCards"], Battlefield) {
				g.tap(id)
			}
		}},
		"UntapAll": {"ValidCards", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.matching(rc, a.P["ValidCards"], Battlefield) {
				g.S.Cards[id].Tapped = false
			}
		}},
		"Pump": {"NumAtt NumDef KW Duration", func(g *Game, rc *rctx, a *Ability) {
			kw, text := splitKeywords(a.P["KW"])
			for _, id := range g.permanents(rc, a, "Self") {
				g.addEffect(Effect{Ref: g.ref(id), P: g.amount(rc, a.P.or("NumAtt", "0")), T: g.amount(rc, a.P.or("NumDef", "0")), KW: kw, Text: text}, rc, a)
			}
		}},
		"PumpAll": {"NumAtt NumDef KW ValidCards Duration", func(g *Game, rc *rctx, a *Ability) {
			kw, text := splitKeywords(a.P["KW"])
			for _, id := range g.matching(rc, a.P["ValidCards"], Battlefield) {
				g.addEffect(Effect{Ref: g.ref(id), P: g.amount(rc, a.P.or("NumAtt", "0")), T: g.amount(rc, a.P.or("NumDef", "0")), KW: kw, Text: text}, rc, a)
			}
		}},
		"Animate": {"Power Toughness Types Colors Keywords Duration OverwriteColors", func(g *Game, rc *rctx, a *Ability) {
			kw, text := splitKeywords(a.P["Keywords"])
			var col uint8
			for _, c := range strings.Split(a.P["Colors"], ",") {
				col |= colorNames[strings.ToLower(c)]
			}
			for _, id := range g.permanents(rc, a, "Self") {
				e := Effect{Ref: g.ref(id), KW: kw, Text: text, Color: col}
				if t := a.P["Types"]; t != "" {
					e.Types = strings.Split(t, ",")
				}
				if a.P.has("Power") {
					e.Set, e.P, e.T = true, g.amount(rc, a.P["Power"]), g.amount(rc, a.P["Toughness"])
				}
				g.addEffect(e, rc, a)
			}
		}},
		"AnimateAll": {"Power Toughness Types Colors Keywords Duration OverwriteColors ValidCards", func(g *Game, rc *rctx, a *Ability) {
			b := *a
			b.P = Params{}
			for k, v := range a.P {
				b.P[k] = v
			}
			delete(b.P, "ValidTgts")
			b.P["Defined"] = "Valid " + a.P["ValidCards"]
			effects["Animate"].run(g, rc, &b)
		}},
		"PutCounter": {"CounterType CounterNum ETB", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.permanents(rc, a, "Self") {
				g.addCounters(id, a.P["CounterType"], g.amount(rc, a.P.or("CounterNum", "1")))
			}
		}},
		"PutCounterAll": {"CounterType CounterNum ValidCards", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.matching(rc, a.P["ValidCards"], Battlefield) {
				g.addCounters(id, a.P["CounterType"], g.amount(rc, a.P.or("CounterNum", "1")))
			}
		}},
		"RemoveCounter": {"CounterType CounterNum", func(g *Game, rc *rctx, a *Ability) {
			for _, id := range g.permanents(rc, a, "Self") {
				n := g.S.Cards[id].Counters[a.P["CounterType"]]
				if a.P["CounterNum"] != "All" {
					n = min(n, g.amount(rc, a.P.or("CounterNum", "1")))
				}
				g.addCounters(id, a.P["CounterType"], -n)
			}
		}},
		"Token": {"TokenScript TokenAmount TokenOwner TokenTapped RememberTokens", func(g *Game, rc *rctx, a *Ability) {
			for _, r := range g.defined(rc, a.P.or("TokenOwner", "You")) {
				if r.K != "p" {
					continue
				}
				n := min(g.amount(rc, a.P.or("TokenAmount", "1")), 60)
				for ; n > 0; n-- {
					for _, t := range strings.Split(a.P["TokenScript"], ",") {
						id := g.makeToken(strings.TrimSpace(t), r.I, enterOpts{tapped: a.P.is("TokenTapped")})
						if a.P.is("RememberTokens") {
							g.remember(rc, g.ref(id))
						}
					}
				}
			}
		}},
		"Investigate": {"Num", func(g *Game, rc *rctx, a *Ability) {
			for n := g.amount(rc, a.P.or("Num", "1")); n > 0; n-- {
				g.makeToken("c_a_clue_draw", rc.you, enterOpts{})
			}
		}},
		"Discard": {"NumCards Mode RememberDiscarded", func(g *Game, rc *rctx, a *Ability) {
			for _, p := range g.players(rc, a, "You") {
				hand := g.S.Players[p].Hand
				n := min(g.amount(rc, a.P.or("NumCards", "1")), len(hand))
				switch a.P["Mode"] {
				case "Hand":
					hand = slices.Clone(hand)
				case "Random":
					h := slices.Clone(hand)
					for i := range n {
						j := i + g.S.rand(len(h)-i)
						h[i], h[j] = h[j], h[i]
					}
					hand = h[:n]
				default:
					hand = g.chooseCards(p, hand, n, n, "discard", g.name(rc.src.I)+": discard", true)
				}
				for _, id := range hand {
					g.discard(id)
					if a.P.is("RememberDiscarded") {
						g.remember(rc, g.ref(id))
					}
				}
			}
		}},
		"Mill": {"NumCards RememberMilled", func(g *Game, rc *rctx, a *Ability) {
			for _, p := range g.players(rc, a, "You") {
				for n := g.amount(rc, a.P.or("NumCards", "1")); n > 0 && len(g.S.Players[p].Library) > 0; n-- {
					l := g.S.Players[p].Library
					id := l[len(l)-1]
					g.put(id, Graveyard, false)
					if a.P.is("RememberMilled") {
						g.remember(rc, g.ref(id))
					}
				}
			}
		}},
		"Scry":    {"ScryNum", func(g *Game, rc *rctx, a *Ability) { g.scry(rc, a, a.P.or("ScryNum", "1"), "scry") }},
		"Surveil": {"Amount", func(g *Game, rc *rctx, a *Ability) { g.scry(rc, a, a.P.or("Amount", "1"), "surveil") }},
		"Sacrifice": {"SacValid Amount SacMessage RememberSacrificed", func(g *Game, rc *rctx, a *Ability) {
			v := a.P.or("SacValid", "Self")
			if v == "Self" || v == "Card.Self" {
				if g.onField(rc.src) && g.S.Cards[rc.src.I].Ctrl == rc.you {
					g.sacrifice(rc.src.I)
				}
				return
			}
			for _, p := range g.players(rc, a, "You") {
				var ids []int
				for _, id := range g.matching(rc, v, Battlefield) {
					if g.S.Cards[id].Ctrl == p {
						ids = append(ids, id)
					}
				}
				n := min(g.amount(rc, a.P.or("Amount", "1")), len(ids))
				for _, id := range g.chooseCards(p, ids, n, n, "sacrifice", g.name(rc.src.I)+": sacrifice", true) {
					if a.P.is("RememberSacrificed") {
						g.remember(rc, g.ref(id))
					}
					g.sacrifice(id)
				}
			}
		}},
		"SacrificeAll": {"ValidCards", func(g *Game, rc *rctx, a *Ability) {
			ids := g.permanents(rc, a, "")
			if f, ok := a.P["ValidCards"]; ok {
				ids = g.matching(rc, f, Battlefield)
			}
			for _, id := range ids {
				g.sacrifice(id)
			}
		}},
		"Counter": {"TargetType Destination", func(g *Game, rc *rctx, a *Ability) {
			for _, r := range g.subjects(rc, a, "Targeted") {
				i := slices.IndexFunc(g.S.Stack, func(it Item) bool { return r.K == "s" && it.ID == r.I })
				if i < 0 || g.S.Stack[i].Kind == "spell" && g.DB.Get(g.S.Stack[i].Def).base.Has(Uncounterable) {
					continue
				}
				it := g.S.Stack[i]
				g.S.Stack = slices.Delete(slices.Clone(g.S.Stack), i, i+1)
				g.event(Event{Mode: "Countered", Card: &it.Src, Player: it.Ctrl, Item: it.ID, Text: it.Text})
				if it.Kind == "spell" {
					to := Graveyard
					if it.Flash || a.P["Destination"] == "Exile" {
						to = Exile
					} else if a.P["Destination"] == "Hand" {
						to = Hand
					}
					g.put(it.Src.I, to, false)
				}
			}
		}},
		"Fight": {"", func(g *Game, rc *rctx, a *Ability) {
			x, y := g.permanents(rc, &Ability{P: Params{"Defined": a.P.or("Defined", "ParentTarget")}}, ""), g.permanents(rc, a, "")
			if !a.P.has("Defined") && rc.part > 0 {
				y = g.permanents(rc, a, "")
				prev := *rc
				prev.part--
				x = g.permanents(&prev, &Ability{P: Params{"Defined": "Targeted"}}, "")
			}
			if len(y) == 2 && !a.P.has("Defined") {
				x = y[:1]
				y = y[1:]
			}
			if len(x) == 0 || len(y) == 0 {
				return
			}
			p, q := g.Chars(x[0]).P, g.Chars(y[0]).P
			rx, ry := g.ref(x[0]), g.ref(y[0])
			g.damage(rx, ry, p, false)
			g.damage(ry, rx, q, false)
		}},
		"Attach": {"Curse Object", func(g *Game, rc *rctx, a *Ability) {
			if !g.onField(rc.src) {
				return
			}
			for _, id := range g.permanents(rc, a, "Self") {
				if id == rc.src.I {
					continue
				}
				r := g.ref(id)
				g.S.Cards[rc.src.I].Att = &r
				g.S.Clock++
				g.S.Cards[rc.src.I].TS = g.S.Clock
				g.event(Event{Mode: "Attached", Card: &rc.src, Target: &r, Player: rc.you})
			}
		}},
		"GainControl": {"LoseControl NewController Untap AddKWs", func(g *Game, rc *rctx, a *Ability) {
			kw, text := splitKeywords(a.P["AddKWs"])
			for _, id := range g.permanents(rc, a, "Self") {
				c := &g.S.Cards[id]
				if a.P.is("Untap") {
					c.Tapped = false
				}
				if c.Ctrl != rc.you {
					e := Effect{Ref: g.ref(id), Steal: a.P["LoseControl"] == "EOT", Prev: c.Ctrl}
					c.Ctrl, c.Sick = rc.you, true
					g.touch()
					if e.Steal {
						g.addEffect(e, rc, a)
					}
				}
				if a.P["AddKWs"] != "" {
					g.addEffect(Effect{Ref: g.ref(id), KW: kw, Text: text}, rc, a)
				}
			}
		}},
		"Mana": {"Produced Amount RestrictValid", func(g *Game, rc *rctx, a *Ability) {
			// Only spells such as Dark Ritual come here; permanents' mana abilities
			// are used by the payer without the stack.
			u, _ := parseProduced(a.P["Produced"])
			for n := g.amount(rc, a.P.or("Amount", "1")); n > 0; n-- {
				for _, m := range u {
					for i := range 6 {
						if m&(1<<i) != 0 {
							g.S.Players[rc.you].Pool[i]++
							break
						}
					}
				}
			}
		}},
		"ChangeZone": {`Origin Destination ChangeType ChangeNum Hidden Mandatory Tapped GainControl Shuffle ShuffleNonMandatory Reveal NoReveal
			RememberChanged LibraryPosition DefinedPlayer ChangeTypeDesc SelectPrompt NoLooking WithCountersType WithCountersAmount TgtZone
			ForgetOtherRemembered ExileFaceDown RememberTargets`, (*Game).changeZone},
		"ChangeZoneAll": {"Origin Destination ChangeType Tapped GainControl Shuffle UseAllOriginZones", func(g *Game, rc *rctx, a *Ability) {
			var ids []int
			for _, z := range strings.Split(a.P["Origin"], ",") {
				ids = append(ids, g.matching(rc, a.P["ChangeType"], zoneNames[z])...)
			}
			if a.P.has("ValidTgts") || a.P.has("Defined") {
				ps := g.players(rc, a, "")
				ids = slices.DeleteFunc(ids, func(id int) bool { return !slices.Contains(ps, g.S.Cards[id].Owner) })
			}
			to := zoneNames[a.P["Destination"]]
			if to == Battlefield {
				for _, id := range ids {
					g.enter(id, ternary(a.P.is("GainControl"), rc.you, g.S.Cards[id].Owner), enterOpts{tapped: a.P.is("Tapped")})
				}
				return
			}
			g.putAll(ids, to)
			if to == Library {
				g.shuffle(0)
				g.shuffle(1)
			}
		}},
		"Dig": {`DigNum ChangeNum ChangeValid DestinationZone DestinationZone2 LibraryPosition LibraryPosition2 RestRandomOrder Reveal NoReveal Tapped
			RememberChanged ForceRevealToController SkipReorder`, (*Game).dig},
		"Cleanup":    {"ClearRemembered ClearImprinted ClearChosenCard ClearTriggered", func(g *Game, rc *rctx, a *Ability) { rc.it.Mem = nil }},
		"TargetOnly": {"", func(*Game, *rctx, *Ability) {}},
		"Charm":      {"Choices CharmNum MinCharmNum", nil},
		"Shuffle":    {"", func(g *Game, rc *rctx, a *Ability) { g.shuffle(rc.you) }},
		"Proliferate": {"", func(g *Game, rc *rctx, a *Ability) {
			var ids []int
			for _, id := range g.S.Field {
				if len(g.S.Cards[id].Counters) > 0 {
					ids = append(ids, id)
				}
			}
			for _, id := range g.chooseCards(rc.you, ids, 0, len(ids), "proliferate", "Proliferate", false) {
				for _, k := range slices.Sorted(mapKeys(g.S.Cards[id].Counters)) {
					g.addCounters(id, k, 1)
				}
			}
			if o := &g.S.Players[1-rc.you]; o.Poison > 0 {
				o.Poison++
			}
		}},
	}
}

func mapKeys(m map[string]int) func(func(string) bool) {
	return func(y func(string) bool) {
		for k := range m {
			if !y(k) {
				return
			}
		}
	}
}

func (g *Game) matching(rc *rctx, f string, z Zone) (out []int) {
	fl := getFilter(f)
	for _, id := range g.zoneCards(z) {
		if fl.card(g, id, rc) {
			out = append(out, id)
		}
	}
	return
}

func (g *Game) scry(rc *rctx, a *Ability, num, why string) {
	for _, p := range g.players(rc, a, "You") {
		l := g.S.Players[p].Library
		n := min(g.amount(rc, num), len(l))
		if n <= 0 {
			continue
		}
		top := slices.Clone(l[len(l)-n:])
		slices.Reverse(top)
		where := ternary(why == "scry", "the bottom of your library", "your graveyard")
		for _, id := range g.chooseFrom(Decision{Player: p, Why: why, Prompt: fmt.Sprintf("%s %d: choose cards to put into %s", ternary(why == "scry", "Scry", "Surveil"), n, where), Max: n}, top) {
			g.put(id, ternary(why == "scry", Library, Graveyard), true)
		}
	}
}

func (g *Game) changeZone(rc *rctx, a *Ability) {
	s := g.S
	to := zoneNames[a.P["Destination"]]
	from := a.P["Origin"]
	o := enterOpts{tapped: a.P.is("Tapped")}
	if k, ok := a.P["WithCountersType"]; ok {
		o.counters = map[string]int{k: g.amount(rc, a.P.or("WithCountersAmount", "1"))}
	}
	move := func(id, chooser int) {
		if to == Battlefield {
			ctrl := s.Cards[id].Owner
			if a.P.has("GainControl") {
				ctrl = rc.you
			}
			g.enter(id, ctrl, o)
		} else {
			g.put(id, to, a.P["LibraryPosition"] == "-1")
		}
		if a.P.is("RememberChanged") {
			g.remember(rc, g.ref(id))
		}
	}

	chosen := a.P.has("ChangeType") && !a.P.has("ValidTgts") || from == "Library" && !a.P.has("Defined") || a.P.is("Hidden") && a.P.has("ChangeType")
	if !chosen {
		var ids []int
		for _, r := range g.subjects(rc, a, "Self") {
			if r.K != "c" {
				continue
			}
			c := &s.Cards[r.I]
			// A dies trigger's card is one zone change on from the event's permanent.
			if c.Zone == NoZone || from != "" && from != "Any" && !slices.Contains(strings.Split(from, ","), zoneName(c.Zone)) || c.Z != r.Z && c.Z != r.Z+1 {
				continue
			}
			ids = append(ids, r.I)
		}
		if to != Battlefield && len(ids) > 1 {
			for _, id := range ids {
				if a.P.is("RememberChanged") {
					g.remember(rc, Ref{K: "c", I: id, Z: s.Cards[id].Z + 1})
				}
			}
			g.putAll(ids, to)
		} else {
			for _, id := range ids {
				move(id, rc.you)
			}
		}
		if to == Library && a.P.is("Shuffle") {
			for _, id := range ids {
				g.shuffle(s.Cards[id].Owner)
			}
		}
		return
	}
	for _, p := range g.players(rc, a, "You") {
		var ids []int
		for _, z := range strings.Split(from, ",") {
			for _, id := range g.matching(rc, a.P.or("ChangeType", "Card"), zoneNames[z]) {
				if s.Cards[id].Owner == p && zoneNames[z] != Battlefield || zoneNames[z] == Battlefield && s.Cards[id].Ctrl == p {
					ids = append(ids, id)
				}
			}
		}
		n := min(g.amount(rc, a.P.or("ChangeNum", "1")), len(ids))
		lo := 0
		if a.P.is("Mandatory") || from != "Library" && !a.P.has("Optional") && a.P["Hidden"] == "" {
			lo = n
		}
		for _, id := range g.chooseCards(p, ids, lo, n, "search", g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), false) {
			move(id, p)
		}
		if from == "Library" && a.P["Shuffle"] != "False" || a.P.is("Shuffle") {
			g.shuffle(p)
			if to == Library && from == "Library" {
				continue
			}
		}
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
	for _, p := range g.players(rc, a, "You") {
		l := g.S.Players[p].Library
		n := min(g.amount(rc, a.P["DigNum"]), len(l))
		if n <= 0 {
			continue
		}
		top := slices.Clone(l[len(l)-n:])
		slices.Reverse(top)
		var ok []int
		for _, id := range top {
			if getFilter(a.P.or("ChangeValid", "Card")).card(g, id, rc) {
				ok = append(ok, id)
			}
		}
		hi := len(ok)
		if a.P["ChangeNum"] != "All" {
			hi = min(hi, g.amount(rc, a.P.or("ChangeNum", "1")))
		}
		lo := hi
		if a.P.has("ChangeValid") {
			lo = 0
		}
		picked := g.chooseCards(rc.you, ok, lo, hi, "search", g.name(rc.src.I)+": choose from the top cards", false)
		place := func(ids []int, zone, pos string) {
			for _, id := range ids {
				if zoneNames[zone] == Battlefield {
					g.enter(id, rc.you, enterOpts{tapped: a.P.is("Tapped")})
				} else {
					g.put(id, zoneNames[zone], pos == "-1")
				}
			}
		}
		rest := slices.DeleteFunc(top, func(id int) bool { return slices.Contains(picked, id) })
		place(rest, a.P.or("DestinationZone2", "Library"), a.P.or("LibraryPosition2", "-1"))
		place(picked, a.P.or("DestinationZone", "Hand"), a.P.or("LibraryPosition", "-1"))
		if a.P.is("RememberChanged") {
			for _, id := range picked {
				g.remember(rc, g.ref(id))
			}
		}
	}
}
