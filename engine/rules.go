package engine

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ---- what happens, and what sees it

// event records something for the page to animate and the log to show.
func (g *Game) event(e Event) Event {
	s := g.S
	s.Seq++
	e.Seq = s.Seq
	if len(s.Events) > 80 {
		s.Events = slices.Clone(s.Events[len(s.Events)-60:])
	}
	s.Events = append(s.Events, e)
	return e
}

// eventKinds are the kinds of parameter that test a trigger or replacement
// effect against an event, and the kind of value each holds. eventOK runs them.
var eventKinds = map[string]string{
	"card": "valid", "lki": "valid", "user": "valid", "target": "valid", "source": "valid", "cards": "valid", "hits": "valid", "player": "valid",
	"from": "zone", "to": "zone", "combat": "flag", "alone": "flag", "nth": "num", "madecolor": "made", "oncard": "numcmp", "aimer": "aimer", "unblocked": "valid", "last": "flag", "amt": "cmp", "total": "cmp", "spells": "cmp", "leaves": "cmp", "ctype": "counter", "reach": "num", "leftover": "num",
	"act": "sa", "many": "cmp", "attacked": "valid", "expend": "num", "onebig": "who", "rolls": "num", "blame": "text", "effect": "text", "stays": "text", "wasspell": "text", "discard": "text", "cycling": "flag", "notto": "zone", "actor": "valid", "adamant": "colors", "object": "valid", "first": "flag", "phasecount": "2", "firstcombat": "flag", "spent": "pips", "unspent": "pips", "by": "sa", "notfirst": "flag", "firstdraw": "flag", "word": "text", "die": "text", "mydoor": "flag", "cause": "sa", "notfrom": "zone", "aimed": "valid", "single": "flag", "sides": "num", "nowphase": "phase",
	"getter": "valid", "found": "flag", "notself": "flag", "ownstep": "step", "regen": "flag", "via": "sa", "dealing": "sa", "astough": "flag", "poisoned": "flag", "theirown": "text", "bottom": "flag", "itsaim": "text", "thatsa": "sa", "hasx": "flag", "firstcrew": "flag", "size": "text", "firstup": "flag", "tmode": "text", "tdest": "zone", "ownab": "flag", "invert": "flag", "monarch": "flag", "nospells": "flag", "twospells": "flag", "doer": "valid", "resolved": "sa", "everyeach": "cmp", "castphase": "phases", "spellseach": "cmp", "losers": "valid",
}

type eventSpec struct{ spec spec }

// triggerModes are the events abilities can trigger on.
var triggerModes = map[string]eventSpec{}

// replaceEvents are the events replacement and prevention effects can change.
var replaceEvents = map[string]eventSpec{}

func init() {
	const counters = "ValidCard:card CounterType:ctype ValidSource,ValidPlayer:source "
	const common = " ResolvingCheck:IsPresent|IsPresent2 ThisTurn LifeTotal:who LifeAmount:cmp Execute:sub TriggerZones:zone NoResolvingCheck Static OneOff FirstTime,Valiant TriggerController:who "
	for m, p := range map[string]string{
		"ChangesZone":                "Origin:from Destination:to ValidCard:lki ExcludedOrigins:notfrom ExcludedDestinations:notto ManaSpent:spent ManaNotSpent:unspent Phase:nowphase NotThisAbility:notself CheckOnTriggeredCard:oncard Why:word",
		"ChangesZoneAll":             "Origin:from Destination:to ValidCards:cards ValidCause:by InvertValidCause:invert",
		"AbilityTriggered":           "ValidMode:tmode ValidDestination:tdest ValidSource:user TriggeredOwnAbility:ownab ValidSpellAbility:thatsa",
		"Phase":                      "Phase:phase ValidPlayer:player PhaseCount:phasecount FirstCombat:firstcombat FirstUpkeep:firstup DelayedTriggerDefinedPlayer:onebig Revolt:None WerewolfTransformCondition:nospells WerewolfUntransformCondition:twospells",
		"Attacks":                    "ValidCard:card Alone:alone Attacked:target DefendingPlayerPoisoned:poisoned FirstAttack:first FirstCombat:firstcombat ValidSource:text",
		"AttackersDeclared":          "AttackingPlayer:player ValidAttackers:cards ValidAttackersAmount:many AttackedTarget:attacked FirstCombat:firstcombat",
		"AttackersDeclaredOneTarget": "AttackingPlayer:player ValidAttackers:cards ValidAttackersAmount:many AttackedTarget:target",
		"Blocks":                     "ValidCard:card ValidBlocked:target",
		"AttackerBlocked":            "ValidCard:card ValidBlocker:cards",
		"AttackerBlockedByCreature":  "ValidCard:card ValidBlocker,ValidBlocked:target",
		"AttackerUnblocked":          "ValidCard:card ValidDefender:target",
		"AttackerUnblockedOnce":      "ValidAttackingPlayer:player ValidDefenders:unblocked",
		"DamageDone":                 "ValidSource:source ValidTarget:target CombatDamage:combat DamageAmount:amt AsToughness:astough ValidCause:dealing TargetRelativeToCause:itsaim",
		"DamageDoneOnce":             "ValidSource:cards ValidTarget:target CombatDamage:combat DamageAmount:amt ActiveZones:text",
		"DamageDealtOnce":            "ValidSource:source ValidTarget:cards CombatDamage:combat DamageAmount:amt",
		"SpellCast":                  "ValidCard:card ValidActivatingPlayer:player TargetsValid:hits ActivatorThisTurnCast:spells ValidSA,ValidSAonCard:act IsSingleTarget:single HasXManaCost:hasx OrderDuplicates:text Phase:castphase ActivatorThisTurnCastEach:spellseach",
		"SpellCastOrCopy":            "ValidCard:card ValidActivatingPlayer:player TargetsValid:hits ValidSA,ValidSAonCard:act IsSingleTarget:single",
		"SpellAbilityCast":           "ValidCard:user ValidActivatingPlayer:player TargetsValid:hits ValidSA:act IsSingleTarget:single HasXManaCost:hasx",
		"SpellCopy":                  "ValidCard:card ValidActivatingPlayer:player ValidSA:act",
		"BecomesTarget":              "ValidTarget:target ValidSource:aimer",
		"BecomesTargetOnce":          "ValidTarget:cards ValidSource,ValidCause:aimer",
		"TapAll":                     "ValidCards:cards",
		"UntapAll":                   "ValidCards:cards ValidPlayer:doer Phase:nowphase",
		"PayLife":                    "ValidPlayer:player",
		"AbilityResolves":            "ValidSource:lki ValidSpellAbility:resolved",
		"LifeGained":                 "ValidPlayer:player",
		"LifeLost":                   "ValidPlayer:player",
		"Drawn":                      "ValidCard:card ValidPlayer:player Number:nth FirstCardInDrawStep:firstdraw ForReveal:text",
		"Sacrificed":                 "ValidCard:lki ValidPlayer:player Origin,Destination:text",
		"SacrificedOnce":             "ValidCard:cards ValidPlayer:player",
		"CounterAddedAll":            "Valid:cards ValidSource:source CounterType:ctype",
		"CounterTypeAddedAll":        "ValidObject:object ValidSource:source CounterType:ctype",
		"Discarded":                  "ValidCard:card ValidPlayer:player ValidCause:by",
		"Cycled":                     "ValidCard:card ValidPlayer:player",
		"LandPlayed":                 "ValidCard:card Origin:from ValidActivatingPlayer:player ValidSA:via",
		"Taps":                       "ValidCard:card Attacker:combat ValidPlayer:doer ValidActivatingPlayer:text",
		"Untaps":                     "ValidCard:card Phase:castphase",
		"CounterAdded":               counters + "ValidCard:card CounterType:ctype CounterAmount:total Reaches:reach Chapter:text",
		"CounterAddedOnce":           counters + "ValidCard:card CounterType:ctype",
		"Transformed":                "ValidCard:card",
		"Scry":                       "ValidPlayer:player ToBottom:bottom",
		"Surveil":                    "ValidPlayer:player",
		"Always":                     "",
		"BecomeMonstrous":            "ValidCard:card",
		"Explores":                   "ValidCard:card ValidExplored:cards",
		"TapsForMana":                "ValidCard:card Activator:player Produced:madecolor",
		"Exerted":                    "ValidCard:card",
		"PlayerCounter":              "ValidPlayer:player CounterType:ctype",
		"Mutates":                    "ValidCard:card",
		"TurnFaceUp":                 "ValidCard:card ValidPlayer:player ValidCause:blame",
		"Crewed":                     "ValidVehicle:card ValidCrew:cards",
		"Saddled":                    "ValidSaddled:card ValidCrew:cards",
		"CounterRemoved":             "ValidCard:card CounterType:ctype LastOne:last NewCounterAmount:leftover ValidPlayer:object",
		"AbilityCast":                "ValidSAonCard:theirown ValidCard:user ValidActivatingPlayer:player ValidSA:act TargetsValid:hits",
		"RolledDie":                  "ValidPlayer:player ValidResult:die Natural Number:rolls ValidSides:sides",
		"RolledDieOnce":              "ValidPlayer:player ValidResult:die",
		"FlippedCoin":                "ValidPlayer:player ValidResult:word",
		"Exploited":                  "ValidCard:lki ValidSource:source",
		"DiscardedAll":               "ValidPlayer:player ValidCards,ValidCard:cards",
		"MilledAll":                  "ValidPlayer:player ValidCards,ValidCard:cards",
		"MilledOnce":                 "ValidPlayer:player ValidCards,ValidCard:cards",
		"Milled":                     "ValidPlayer:player ValidCard:card",
		"LifeLostAll":                "ValidPlayer:losers ValidAmountEach:everyeach",
		"DamagePreventedOnce":        "ValidTarget:target",
		"CommitCrime":                "ValidPlayer:player",
		"ManaExpend":                 "Player:player Amount:expend",
		"Attached":                   "ValidSource:source ValidTarget:target",
		"Unattached":                 "ValidSource,ValidAttachment:lki ValidTarget,ValidObject:target",
		"DamageAll":                  "ValidSource:source ValidTarget:target CombatDamage:combat",
		"RingTemptsYou":              "ValidPlayer:player ValidCard:card",
		"FacesDilemma":               "ValidPlayer:player",
		"LosesGame":                  "ValidPlayer:player",
		"Proliferate":                "ValidPlayer:player",
		"ChangesController":          "ValidCard:card ValidOriginalController:player",
		"TurnBegin":                  "ValidPlayer:player",
		"BecomesCrewed":              "ValidVehicle,ValidCard:card ValidCrew:cards FirstTimeCrewed:firstcrew ValidCrewAmount:size",
		"Clashed":                    "ValidPlayer:player Won:combat",
		"Shuffled":                   "ValidPlayer:player",
		"BecomeMonarch":              "ValidPlayer:player",
		"TakesInitiative":            "ValidPlayer:player",
		"Destroyed":                  "ValidCard:lki ValidCause:by ValidCauser:doer",
		"CounterRemovedOnce":         "ValidCard:card CounterType:ctype",
		"TokenCreated":               "ValidPlayer:player ValidToken:card",
		"TokenCreatedOnce":           "ValidPlayer:player ValidToken:cards",
		"Investigated":               "ValidPlayer:player Number:nth",
		"DayTimeChanges":             "",
		"UnlockDoor":                 "ValidCard:card ValidPlayer:player ThisDoor:mydoor",
		"FullyUnlock":                "ValidCard:card ValidPlayer:player",
		"ClassLevelGained":           "ValidCard:card ClassLevel:nth",
		"SearchedLibrary":            "ValidPlayer:player SearchOwnLibrary:combat",
		"Exiled":                     "ValidCard:lki Origin:from",
		"Countered":                  "ValidCard:card ValidPlayer:player ValidSA:wasspell ValidCause:by",
		"Connives":                   "ValidCard:lki ValidPlayer:player",
		"Vote":                       "List:text",
		"Discover":                   "ValidPlayer:player",
		"ManifestDread":              "ValidPlayer:player",
		"DungeonCompleted":           "ValidPlayer:player",
		"RoomEntered":                "ValidPlayer:player ValidRoom:text",
		"PhaseIn":                    "ValidCard:card",
		"PhaseOut":                   "ValidCard:card",
		"CounterPlayerAddedAll":      "ValidObject:object ValidSource:source CounterType:ctype",
		"BecomesPlotted":             "ValidCard:card ValidPlayer:player",
		"Foretell":                   "ValidPlayer:player",
		"CaseSolved":                 "ValidCard:card ValidPlayer:player",
		"Evolved":                    "ValidCard:card",
		"Trains":                     "ValidCard:card",
		"Mentored":                   "ValidSource:source ValidCard:card",
		"BecomeRenowned":             "ValidCard:card",
		"Adapt":                      "ValidCard:card",
		"CollectEvidence":            "ValidPlayer:player",
		"Forage":                     "ValidPlayer:player",
		"GiveGift":                   "ValidPlayer:player",
		"SpeedUp":                    "ValidPlayer:player",
		"Championed":                 "ValidSource:source ValidCard:card",
		"BecomesSaddled":             "ValidSaddled:card ValidCrew:cards",
		"Stationed":                  "ValidCard:card ValidCrew:cards",
		"ExcessDamage":               "ValidSource:source ValidTarget:target CombatDamage:combat",
		"Fight":                      "ValidCard:card",
		"FightOnce":                  "ValidCard:cards",
		"AttackerBlockedOnce":        "ValidCard:cards",
		"ExcessDamageAll":            "ValidTarget:cards CombatDamage:combat",
	} {
		triggerModes[m] = eventSpec{parseSpec(p + common)}
	}
	const how = " ReplaceWith:sub ReplacementResult:Updated|Replaced Layer:CantHappen|Copy|Control|Other ActiveZones:zone Prevent PreventionEffect AlwaysReplace EffectOnly:effect Skip ExecuteMode:text "
	for m, p := range map[string]string{
		"Moved":          "ValidCard:card ValidLKI:card Origin:from Destination:to Cause,Discard:discard Cycling:cycling ExcludeDestination:notto ValidCause:blame Fizzle:stays Adamant:adamant FoundSearchingLibrary:found EffectZone:zone",
		"DamageDone":     "ValidSource:source ValidTarget:target IsCombat:combat DamageAmount:amt DamageTarget:text",
		"LifeReduced":    "ValidPlayer:player Result:leaves IsDamage:combat Monarch:monarch",
		"GainLife":       "ValidPlayer:player",
		"Draw":           "ValidPlayer:player NotFirstCardInDrawStep:notfirst",
		"AddCounter":     "ValidCard:card ValidCounterType:ctype ValidSource:actor ValidObject:object ValidCause:blame ValidPlayer:getter",
		"CreateToken":    "ValidPlayer:player ValidToken:card",
		"ProduceMana":    "ValidCard:card ValidActivator,ValidPlayer:player ValidAbility:act ManaAmount:amt",
		"BeginTurn":      "ValidPlayer:player ExtraTurn:alone",
		"TurnFaceUp":     "ValidCard:card",
		"Destroy":        "ValidCard:card Regeneration:regen",
		"Transform":      "ValidCard:card",
		"Scry":           "ValidPlayer:player",
		"Mill":           "ValidPlayer:player",
		"Proliferate":    "ValidPlayer:player",
		"Cascade":        "ValidPlayer:player",
		"Explore":        "ValidExplorer,ValidCard:card",
		"RemoveCounter":  "ValidCard:card ValidCounterType:ctype",
		"Learn":          "ValidPlayer:player",
		"CopySpell":      "ValidPlayer:player ValidSpell:act",
		"DrawCards":      "ValidPlayer:player Number:amt",
		"Attached":       "ValidCard:card ValidTarget:target",
		"RollDice":       "ValidPlayer:player",
		"RollPlanarDice": "ValidPlayer:player",
		"Untap":          "ValidCard:card ValidStepTurnToController:ownstep",
		"Counter":        "ValidCard:card ValidSA:act ValidCause:by",
		"GameLoss":       "ValidPlayer:player ValidLoseReason:word",
		"GameWin":        "ValidPlayer:player",
		"LoseMana":       "ValidPlayer:player",
		"BeginPhase":     "ValidPlayer:player Phase:phase",
	} {
		replaceEvents[m] = eventSpec{parseSpec(p + how)}
	}
}

// eventOK tests every parameter that is a condition on the event.
func (g *Game) eventOK(sp spec, p Params, rc *rctx, e *Event) bool {
	ref := func(f string, r *Ref, last bool) bool {
		if r == nil {
			return false
		}
		fl := getFilter(f)
		switch r.K {
		case "p":
			return fl.player(g, r.I, rc)
		case "s":
			it := g.item(*r)
			return it != nil && fl.card(g, it.Src.I, rc)
		case "c":
			x := *rc
			x.last = last
			return fl.card(g, r.I, &x)
		}
		return false
	}
	left := e.From == Battlefield
	for k, v := range p {
		ok := true
		switch sp[k] {
		case "card":
			if v == "LessPowerThanBlocker" {
				ok = g.Chars(e.Card.I).P < g.Chars(e.Target.I).P
				break
			}
			ok = ref(v, e.Card, false)
		case "lki":
			ok = ref(v, e.Card, left)
		case "user": // it may have been given up to pay for its ability
			ok = ref(v, e.Card, e.Card != nil && g.lastOf(*e.Card) != nil)
		case "target":
			if v == "LessPowerThanAttacker" {
				ok = g.Chars(e.Target.I).P < g.Chars(e.Card.I).P
				break
			}
			ok = ref(v, e.Target, false)
		case "source":
			ok = e.Source != nil && ref(v, e.Source, g.lastOf(*e.Source) != nil)
		case "cards":
			ok = slices.ContainsFunc(e.Cards, func(r Ref) bool { return ref(v, &r, left) })
		case "hits":
			ok = g.itemTargets(e.Item, v, rc)
		case "player":
			ok = getFilter(v).player(g, e.Player, rc)
		case "getter": // a player gets counters, not one of their permanents
			ok = e.Card == nil && getFilter(v).player(g, e.Player, rc)
		case "ownstep": // the untap step of its controller
			ok = e.Player == ternary(v == "You", g.S.Cards[e.Card.I].Ctrl, rc.you)
		case "found":
			ok = g.found == (v == "True")
		case "notself": // something else than this very ability did it
			by := e.cause
			ok = by == nil || by.Src != rc.src || by.Def != g.rcDef(rc).Key || !slices.ContainsFunc(by.Parts, func(x Part) bool { return x.Key == "V:"+p["Execute"] })
		case "firstcombat":
			ok = g.S.Combats <= 1
		case "spent", "unspent":
			ok = g.conditionOK(rc, Params{ternary(sp[k] == "spent", "ConditionManaSpent", "ConditionManaNotSpent"): v})
		case "by":
			by := g.now
			if e.cause != nil {
				by = e.cause
			}
			if ok = by != nil && g.actOK(v, g.asAct(by), rc); v == "LandAbility" { // a land that was played
				ok = by == nil
			}
			ok = ok != p.is("InvertValidCause")
		case "invert":
		case "via": // by the leave of this very permanent
			ok = e.Item == rc.src.I+1
		case "hasx":
			it := g.item(Ref{K: "s", I: e.Item})
			ok = it != nil && g.actOK("SpellAbility.hasXCost", g.asAct(it), rc)
		case "nospells": // in the turn before this one
			ok = !slices.ContainsFunc(g.S.Players, func(p Player) bool { return p.SpellsWas > 0 })
		case "twospells":
			ok = slices.ContainsFunc(g.S.Players, func(p Player) bool { return p.SpellsWas > 1 })
		case "monarch":
			ok = g.S.Monarch == rc.you+1
		case "doer": // the player who did it, or whose spell or ability did
			ok = e.Source != nil && e.Source.K == "p" && getFilter(v).player(g, e.Source.I, rc)
		case "resolved":
			ok = e.cause != nil && g.actOK(v, g.asAct(e.cause), rc)
		case "losers":
			ok = slices.ContainsFunc(e.Cards, func(r Ref) bool { return ref(v, &r, false) })
		case "everyeach": // each of the players that it is about lost so much
			for i, r := range e.Cards {
				ok = ok && (!ref(p.or("ValidPlayer", "Player"), &r, false) || compare(g, rc, e.each[i], v))
			}
		case "castphase":
			ok = g.inPhases(v)
		case "spellseach": // one of the kinds that it is of has been cast so often
			ok = slices.ContainsFunc(strings.Split(p["ValidCard"], ","), func(f string) bool {
				return ref(f, e.Card, false) && compare(g, rc, g.castBy(e.Player, getFilter(f), rc), v)
			})
		case "firstup":
			ok = e.Phase == Upkeep && g.past("Began", func(x *Event) bool { return x.Phase == Upkeep }) <= 1
		case "bottom":
			ok = (e.Item > 0) == (v == "True")
		case "astough": // as much as its toughness
			ok = e.Target.K == "c" && e.N == g.charsLast(*e.Target).T
		case "dealing": // what resolves as it is dealt
			ok = g.now != nil && g.actOK(v, g.asAct(g.now), rc)
		case "itsaim":
			ok = g.now != nil && e.Target != nil && slices.ContainsFunc(g.now.Parts, func(x Part) bool { return slices.Contains(x.Targets, *e.Target) })
		case "thatsa":
			it := g.item(Ref{K: "s", I: e.Item})
			ok = it != nil && g.actOK(v, g.asAct(it), rc)
		case "tmode", "tdest", "ownab": // what set off the trigger that this one is about
			it := g.item(Ref{K: "s", I: e.Item})
			if ok = it != nil && it.Trig != nil; !ok {
				break
			}
			switch t := it.Trig; sp[k] {
			case "tmode":
				ok = slices.Contains(strings.Split(v, ","), g.DB.Get(it.Def).trigger(it.TKey).Mode)
			case "tdest":
				ok = zoneIn(v, t.To)
			case "ownab":
				ok = t.Card != nil && *t.Card == it.Src || slices.Contains(t.Cards, it.Src)
			}
		case "notfirst", "firstdraw": // the turn's ordinary draw
			pl := &g.S.Players[e.Player]
			first := g.S.Phase == Draw && g.S.Active == e.Player && pl.Drawn-pl.DrawnWas == ternary(e.Mode == "Drawn", 1, 0)
			ok = first == ((sp[k] == "firstdraw") == (v == "True"))
		case "adamant":
			ok = false
			for i := range 5 {
				if parseColors(v)&(1<<i) != 0 {
					ok = g.castOf(rc) != nil && g.castOf(rc).Each[i] >= 3
				}
			}
		case "actor":
			ok = getFilter(v).player(g, g.actor, rc)
		case "object":
			ok = ref(v, ternary(e.Card != nil, e.Card, refp(PlayerRef(e.Player))), false)
		case "first": // it has not attacked before this turn
			ok = v != "True" || g.past("Attacks", func(x *Event) bool { return *x.Card == *e.Card && x.Seq < e.Seq }) == 0
		case "firstcrew":
			ok = g.past("Crewed", func(x *Event) bool { return *x.Card == *e.Card }) <= 1
		case "size":
			ok = compare(g, rc, len(e.Cards), ternary(strings.Trim(v, "0123456789") == "", "EQ"+v, v))
		case "from":
			ok = zoneIn(v, e.From)
		case "to":
			ok = zoneIn(v, e.To)
		case "combat":
			ok = (v == "True") == e.Combat
		case "theirown":
			ok = e.Card == nil || g.ctrlLast(*e.Card) == e.Player
		case "poisoned":
			ok = false
			if e.Target != nil {
				ok = g.S.Players[g.Defends(*e.Target)].Poison > 0
			}
		case "alone":
			ok = e.Alone || v != "True"
		case "nth":
			ok = g.amount(rc, v) == e.N
		case "amt":
			ok = compare(g, rc, e.N, v)
		case "spells":
			ok = compare(g, rc, g.castBy(e.Player, getFilter(p.or("ValidCard", "Card")), rc), v)
		case "leaves":
			ok = compare(g, rc, g.S.Players[e.Player].Life-e.N, v)
		case "ctype":
			ok = v == e.Text
		case "rolls":
			ok = g.amount(rc, v) == g.past("RolledDie", func(x *Event) bool { return x.Player == e.Player && x.Seq <= e.Seq })
		case "blame": // whose doing it is, or for modular what does it
			by := ternary(e.cause != nil, e.cause, g.now)
			switch {
			case v == "Triggered.Modular":
				ok = by != nil && by.Kind == "trigger" && by.TKey != "" && g.DB.Get(by.Def).trigger(by.TKey).P["TriggerDescription"] == "Modular"
			case strings.HasPrefix(v, "SpellAbility.") && (e.Mode == "TurnFaceUp" || e.Text == "discard"):
				ok = by != nil && g.actOK(v, g.asAct(by), rc) || by == nil && e.Mode == "TurnFaceUp" && e.Player == rc.you
			case strings.Contains(v, "Spell.wasCast"): // an opponent plays it
				c := &g.S.Cards[e.Card.I]
				ok = (e.From == StackZone && c.Cast != nil && c.Cast.By != rc.you) || e.From == Hand && by == nil && e.Player != rc.you
			}
		case "effect": // and not a cost or the rules
			if g.now != nil && len(g.now.Parts) == 1 && g.now.Parts[0].Key == "V:KwLore" {
				return false // a Saga's counter for the turn
			}
			ok = !g.paying && (e.Mode != "Moved" || g.now != nil)
		case "stays": // a spell that is done, not one that was countered or whose targets are gone
			ok = e.Text == "resolve"
		case "wasspell":
			ok = e.Combat
		case "act":
			it := g.item(Ref{K: "s", I: e.Item})
			if k == "ValidSAonCard" { // "your" is then about whoever cast it
				x := *rc
				x.you = e.Player
				ok = it != nil && g.actOK(v, g.asAct(it), &x)
				break
			}
			ok = it != nil && g.actOK(v, g.asAct(it), rc)
		case "single":
			ok = false
			if it := g.item(Ref{K: "s", I: e.Item}); it != nil {
				ok = g.actOK("SpellAbility.singleTarget", g.asAct(it), rc)
			}
		case "many":
			n := 0
			for _, r := range e.Cards {
				if ref(p.or("ValidAttackers", "Card"), &r, left) {
					n++
				}
			}
			ok = compare(g, rc, n, v)
		case "attacked":
			ok = slices.ContainsFunc(g.S.Attacks, func(a Attack) bool { return ref(v, &a.Target, false) })
		case "expend":
			n := g.amount(rc, v)
			ok = e.N >= n && e.N-e.Item < n
		case "onebig":
			who := g.defined(rc, v)
			if len(who) == 0 { // a player the delayed trigger was told to remember
				who = rc.own
			}
			ok = slices.Contains(who, PlayerRef(e.Player))
		case "nowphase":
			ok = slices.ContainsFunc(strings.Split(v, ","), func(n string) bool { return phaseIs(n, g.S.Phase) })
		case "None": // no permanent has left the battlefield this turn
			ok = g.past("ChangesZone", func(x *Event) bool { return x.From == Battlefield }) == 0
		case "phasecount":
			ok = e.Phase == Main2
		case "word":
			ok = v == e.Text || v == "True"
		case "sides":
			ok = g.amount(rc, v) == e.Item
		case "die":
			if p.is("Natural") { // as it fell, without what is added
				x := *e
				x.N, _ = strconv.Atoi(e.Text)
				e = &x
			}
			ok = slices.ContainsFunc(strings.Split(v, ","), func(w string) bool {
				if n, err := strconv.Atoi(w); err == nil {
					return n == e.N
				}
				return w == "Highest" && e.N == e.Item || len(w) > 2 && compare(g, rc, e.N, w)
			})
		case "mydoor":
			ok = rc.def == nil || rc.def.Key == e.Text
		case "notfrom":
			ok = !zoneIn(v, e.From)
		case "notto":
			ok = !zoneIn(v, e.To)
		case "discard":
			ok = e.Text == "discard"
		case "cycling": // discarded to pay for that
			ok = g.cycling == (v == "True")
		case "reach": // it is counter number v
			c := &g.S.Cards[e.Card.I]
			ok = e.Item == g.amount(rc, v) && // with read ahead, what it skips as it enters doesn't trigger
				(c.Since != g.S.Turn || c.Counters[e.Text] == e.Item || !g.hasKeyword(g.Chars(e.Card.I), "Read ahead"))
		case "total":
			ok = compare(g, rc, e.Item, v)
		case "madecolor":
			c := parseColors(v)
			if v == "C" {
				c = Colorless
			} else if v == "ChosenColor" {
				c = g.hue(rc)
			}
			ok = c&uint8(e.N) != 0
		case "unblocked":
			ok = slices.ContainsFunc(g.S.Attacks, func(a Attack) bool { return !a.Blocked && ref(v, &a.Target, false) })
		case "regen": // it is regenerated instead, unless it can't be
			ok = e.Text != "bury" && g.regenerable(e.Card.I)
		case "aimer": // the spell or ability that has the target
			if it := g.item(Ref{K: "s", I: e.Item}); it != nil && (strings.HasPrefix(v, "Spell") || (strings.HasPrefix(v, "Ability.num") || strings.HasPrefix(v, "Activated") || v == "Ability.YouCtrl") && it.Kind != "spell") {
				ok = g.actOK(v, g.asAct(it), rc)
			} else if who, gone := strings.CutPrefix(v, "SpellAbility"); gone && it == nil { // it has left the stack since
				ok = getFilter("Player"+map[string]string{".YouCtrl": ".You", ".OppCtrl": ".Opponent"}[who]).player(g, e.Player, rc)
			} else {
				ok = e.Source != nil && ref(v, e.Source, g.lastOf(*e.Source) != nil)
			}
		case "oncard": // a number about the card itself
			what, op, _ := strings.Cut(v, " ")
			x := *rc
			x.def, x.src, x.last = g.rcDef(rc), *e.Card, left
			ok = compare(g, rc, g.amount(&x, what), op)
		case "leftover":
			ok = e.Item == g.amount(rc, v)
		case "last":
			ok = e.Item == 0
		case "phase":
			ok = slices.ContainsFunc(strings.Split(v, ","), func(n string) bool { return phaseIs(n, e.Phase) })
		}
		if !ok {
			return false
		}
	}
	return true
}

func zoneIn(list string, z Zone) bool {
	return list == "Any" || list == "All" || slices.ContainsFunc(strings.Split(list, ","), func(n string) bool { return n != "Ante" && zoneNames[n] == z })
}

// fire records an event that has happened and sets off what triggers on it.
func (g *Game) fire(e Event) {
	e.cause = g.now
	e = g.event(e)
	if e.Mode == "ChangesZone" || e.Mode == "DamageDone" || e.Mode == "Discarded" || e.Mode == "Sacrificed" || e.Mode == "Taps" || e.Mode == "Untaps" || e.Mode == "LifeLost" {
		g.batch = append(g.batch, e)
	}
	g.trigger(e)
}

// flush sets off the triggers that look at everything that happened at once,
// such as "whenever one or more creatures die".
func (g *Game) flush() {
	b := g.batch
	g.batch = nil
	done := make([]bool, len(b))
	for i, e := range b {
		if e.Mode == "ChangesZone" && e.From == Library && e.To == Graveyard {
			mill := e
			mill.Mode, mill.Cards = "MilledAll", nil
			for _, x := range b[i:] {
				if x.Mode == e.Mode && x.From == e.From && x.To == e.To && x.Player == e.Player {
					mill.Cards = append(mill.Cards, *x.Card)
				}
			}
			if !slices.ContainsFunc(b[:i], func(x Event) bool {
				return x.Mode == e.Mode && x.From == e.From && x.To == e.To && x.Player == e.Player
			}) {
				g.trigger(mill)
				if mill.Text == "mill" {
					mill.Mode = "MilledOnce"
					g.trigger(mill)
					for _, r := range mill.Cards {
						x := mill
						x.Mode, x.Card, x.Cards = "Milled", &r, nil
						g.trigger(x)
					}
				}
			}
		}
		if done[i] {
			continue
		}
		group := func(mode string, same func(x Event) bool, card func(x Event) *Ref) {
			n := e
			n.Mode, n.N, n.Cards = mode, 0, nil
			n.Seq = ternary(mode == "SacrificedOnce" || mode == "CounterAddedAll", g.S.Seq, n.Seq)
			for j, x := range b[i:] {
				if x.Mode == e.Mode && same(x) {
					n.N += x.N
					if r := card(x); r != nil {
						n.Cards, n.each = append(n.Cards, *r), append(n.each, x.N)
					}
					if mode != "DamageDealtOnce" {
						done[i+j] = true
					}
				}
			}
			g.trigger(n)
		}
		if e.Mode == "Sacrificed" {
			group("SacrificedOnce", func(x Event) bool { return x.Player == e.Player }, func(x Event) *Ref { return x.Card })
			continue
		}
		if e.Mode == "Taps" {
			group("TapAll", func(Event) bool { return true }, func(x Event) *Ref { return x.Card })
			continue
		}
		if e.Mode == "Untaps" {
			group("UntapAll", func(x Event) bool { return *x.Source == *e.Source }, func(x Event) *Ref { return x.Card })
			continue
		}
		if e.Mode == "LifeLost" {
			group("LifeLostAll", func(Event) bool { return true }, func(x Event) *Ref { return refp(PlayerRef(x.Player)) })
			continue
		}
		if e.Mode == "CounterAddedOnce" {
			group("CounterAddedAll", func(x Event) bool { return x.Text == e.Text && *x.Source == *e.Source }, func(x Event) *Ref { return x.Card })
			continue
		}
		if e.Mode == "Discarded" {
			group("DiscardedAll", func(x Event) bool { return x.Player == e.Player }, func(x Event) *Ref { return x.Card })
			continue
		}
		if e.Mode == "ChangesZone" {
			group("ChangesZoneAll", func(x Event) bool { return x.From == e.From && x.To == e.To }, func(x Event) *Ref { return x.Card })
			continue
		}
		group("DamageDoneOnce", func(x Event) bool { return *x.Target == *e.Target && x.Combat == e.Combat }, func(x Event) *Ref { return x.Source })
	}
	seen := map[Ref]bool{}
	g.once = map[string]bool{}
	for _, e := range b { // each of these triggers once however many of the events match
		if e.Mode == "DamageDone" {
			e.Mode, e.Cards = "DamageAll", nil
			for _, x := range b {
				if x.Mode == "DamageDone" {
					e.Cards = append(e.Cards, *x.Target)
				}
			}
			g.trigger(e)
		}
	}
	g.once = nil
	for _, e := range b {
		if e.Mode == "DamageDone" && !seen[*e.Source] {
			seen[*e.Source] = true
			n := e
			n.Mode, n.N = "DamageDealtOnce", 0
			for _, x := range b {
				if x.Mode == "DamageDone" && *x.Source == *e.Source {
					n.N += x.N
					n.Cards, n.each = append(n.Cards, *x.Target), append(n.each, x.N)
				}
			}
			g.trigger(n)
		}
	}
}

// anywhere reports whether a trigger is about cards that are put into a zone
// "from anywhere", which never looks back at the battlefield (603.6c).
func anywhere(t *Trigger) bool {
	to := t.P.or("Destination", "Any")
	return strings.HasPrefix(t.Mode, "ChangesZone") && t.P.or("Origin", "Any") == "Any" && to != "Any" && to != "Battlefield"
}

// trigger finds the abilities that trigger on an event.
func (g *Game) trigger(e Event) {
	s := g.S
	if kept[e.Mode] && !e.noted && len(s.Past) < 600 {
		s.Past = append(s.Past, e)
	}
	seen, left := map[int]bool{}, map[int]bool{}
	check := func(r Ref, last bool, zone string) {
		again := e.From == Battlefield && !last && left[r.I] // it has been asked as it was
		if seen[r.I] && !again {
			return
		}
		if seen[r.I] = true; last {
			left[r.I] = true
		} else {
			delete(left, r.I)
		}
		c := &s.Cards[r.I]
		ch, ctrl := g.Chars(r.I), c.Ctrl
		if last {
			ch, ctrl = &c.Last.Chars, c.Last.Ctrl
		}
		ts := g.triggers(ch)
		if x, ok := g.had[r.I]; ok && !last && e.Mode == "ChangesZone" && e.From == Battlefield && e.Card != nil && e.Card.I == g.hadFor.I && c.Zone == Battlefield {
			for _, t := range g.triggers(&x) { // it may have had them only thanks to what left
				if !slices.Contains(ts, t) {
					ts = append(slices.Clip(ts), t)
				}
			}
		}
		for _, t := range ts {
			if t.Mode != e.Mode || (last || again) && anywhere(t) == last { // what left with it is not seen arriving in the graveyard
				continue
			}
			if zs, ok := t.P["TriggerZones"]; ok {
				if !zoneIn(zs, ternary(last, Battlefield, c.Zone)) {
					continue
				}
			} else if (zone != "" || c.Zone != Battlefield && !last && !strings.Contains(t.P["ValidCard"], "Self")) && !(zone == "Hand" && t.Def.watches && t.P.is("Static")) {
				continue
			}
			if e.From == Graveyard && !last && c.Zone == Battlefield && strings.HasPrefix(t.Mode, "ChangesZone") && t.P["Destination"] != "Battlefield" &&
				!strings.Contains(t.P["ValidCard"], "Self") && (e.Card != nil && *e.Card == r || slices.Contains(e.Cards, r)) {
				continue // it was not there yet to see cards leave the graveyard
			}
			g.pull(t, rctx{src: r, you: ctrl, def: t.Def}, e, nil)
		}
	}
	if e.From == Battlefield {
		for _, r := range g.leaving {
			if g.lastOf(r) != nil {
				check(r, true, "")
			}
		}
		if e.Card != nil {
			if c := &s.Cards[e.Card.I]; c.Last != nil && c.Z != c.Last.Z {
				check(Ref{K: "c", I: e.Card.I, Z: c.Last.Z}, true, "")
			}
		}
	}
	for _, id := range slices.Clone(s.Field) {
		check(g.ref(id), false, "")
	}
	if e.Card != nil {
		check(g.ref(e.Card.I), false, "")
	}
	for p := range s.Players {
		for _, id := range s.Players[p].Grave {
			if len(g.def(id).Triggers) > 0 {
				check(g.ref(id), false, "Graveyard")
			}
		}
		for _, id := range s.Players[p].Hand {
			if g.def(id).from[Hand] {
				check(g.ref(id), false, "Hand")
			}
		}
		for _, id := range s.Players[p].Exile {
			if g.def(id).from[Exile] {
				check(g.ref(id), false, "Exile")
			}
		}
		for _, id := range s.Players[p].Command {
			if g.def(id).from[CommandZone] {
				check(g.ref(id), false, "Command")
			}
		}
	}
	for i := range s.Effects { // an ability that a card elsewhere was given
		x := &s.Effects[i]
		if !g.same(x.Ref) || len(x.Grants) == 0 {
			continue
		}
		switch s.Cards[x.Ref.I].Zone {
		case Exile, Hand, Graveyard:
			check(x.Ref, false, "elsewhere")
		}
	}
	for _, l := range slices.Clone(s.Lasting) {
		if s.Turn < l.Turn || l.Extra && s.Added != l.ID {
			continue
		}
		for _, k := range l.Trigs {
			rc := g.lastingCtx(&l)
			if t := rc.def.trigger(k); t.Mode == e.Mode && g.pull(t, rc, e, &l) && (l.Once || t.P.is("OneOff")) {
				s.Lasting = slices.DeleteFunc(s.Lasting, func(x Lasting) bool { return x.ID == l.ID })
			}
		}
	}
}

// catchUp has a card that watches from the hand see what happened this turn before it came.
func (g *Game) catchUp(id int) {
	d := g.def(id)
	for _, e := range slices.Clone(g.S.Past) {
		for _, t := range d.Triggers {
			if t.Mode == e.Mode && t.P.is("Static") && !t.P.has("TriggerZones") {
				g.pull(t, rctx{src: g.ref(id), you: g.S.Cards[id].Ctrl, def: d}, e, nil)
			}
		}
	}
}

// narrow leaves of everything that happened at once only what a trigger is about.
func (g *Game) narrow(t *Trigger, rc *rctx, e Event) Event {
	if t.Mode == "DamageAll" {
		var hit []Ref
		for _, r := range e.Cards {
			one := e
			one.Target = &r
			if !slices.Contains(hit, r) && g.eventOK(spec{"ValidTarget": "target"}, t.P, rc, &one) {
				hit = append(hit, r)
			}
		}
		e.Cards = hit
		return e
	}
	f := ""
	switch t.Mode {
	case "AttackersDeclared", "AttackersDeclaredOneTarget":
		f = t.P["ValidAttackers"]
	case "DiscardedAll", "MilledAll", "MilledOnce", "TapAll", "UntapAll":
		f = t.P.or("ValidCards", t.P["ValidCard"])
	}
	if f != "" && len(e.Cards) > 1 {
		var cards []Ref
		for _, r := range e.Cards {
			one := Event{Mode: t.Mode, Cards: []Ref{r}, From: e.From}
			if g.eventOK(spec{"by": "cards"}, Params{"by": f}, rc, &one) {
				cards = append(cards, r)
			}
		}
		e.Cards, e.N = cards, len(cards)
		return e
	}
	f = t.P[map[string]string{"DamageDoneOnce": "ValidSource", "DamageDealtOnce": "ValidTarget"}[t.Mode]]
	if f == "" || len(e.each) < 2 {
		return e
	}
	cards, n := []Ref(nil), 0
	for i, r := range e.Cards {
		one := Event{Mode: t.Mode, Cards: []Ref{r}, From: e.From}
		if g.eventOK(spec{"by": "cards"}, Params{"by": f}, rc, &one) {
			cards, n = append(cards, r), n+e.each[i]
		}
	}
	e.Cards, e.N = cards, n
	return e
}

// castBy counts the spells a player has cast this turn that fit a filter. They
// are looked at as they were cast, wherever they are now.
func (g *Game) castBy(p int, fl *Filter, rc *rctx) (k int) {
	g.eachCast(p, fl, rc, func(int) { k++ })
	return
}

func (g *Game) eachCast(p int, fl *Filter, rc *rctx, f func(id int)) {
	pl := &g.S.Players[p]
	for i, r := range pl.Cast {
		c := &g.S.Cards[r.I]
		was, side, zone, cast := c.Ctrl, c.Side, c.Zone, c.Cast
		c.Ctrl = p
		if i < len(pl.Froms) && !g.same(r) && g.became(r, Battlefield) == r { // all that is still known of it
			c.Cast = &Cast{By: p, From: pl.Froms[i]}
		}
		if i < len(pl.Sides) {
			c.Side = pl.Sides[i]
			c.Zone = StackZone
		}
		if fl.card(g, r.I, rc) {
			f(r.I)
		}
		c.Ctrl, c.Side, c.Zone, c.Cast = was, side, zone, cast
	}
}

// pull tests one trigger against an event and, if it matches, sets it off.
func (g *Game) pull(t *Trigger, rc rctx, e Event, l *Lasting) bool {
	if addsMana(t) { // see bonus, which has counted it
		return false
	}
	e = g.narrow(t, &rc, e)
	if !g.eventOK(triggerModes[t.Mode].spec, t.P, &rc, &e) {
		return false
	}
	with := rc // a condition may be about what set it off
	about := Item{Kind: "trigger", Def: t.Def.Key, Src: rc.src, Ctrl: rc.you}
	if rc.it != nil {
		about = *rc.it
	}
	about.Trig = &e
	with.it = &about
	if !g.presentOK(&with, t.P) {
		return false
	}
	if t.P.is("FirstTime") || t.P.is("Valiant") { // nothing like it has happened yet this turn
		for i := range g.S.Past {
			if x := &g.S.Past[i]; x.Mode == e.Mode && x.Seq != e.Seq && g.eventOK(triggerModes[t.Mode].spec, t.P, &rc, x) {
				return false
			}
		}
	}
	if g.usedUp(t, "did:"+t.Def.Key+t.Key, &rc) {
		return false
	}
	if g.once != nil {
		k := t.Def.Key + t.Key + strconv.Itoa(rc.src.I)
		if g.once[k] {
			return false
		}
		g.once[k] = true
	}
	if l == nil && g.muted(t, &rc, &e) {
		return false
	}
	if n, ok := t.P["ActivationLimit"]; ok && l == nil {
		c := &g.S.Cards[rc.src.I]
		if c.Used["T"+t.Exec] >= g.amount(&rc, n) {
			return false
		}
		c.Used = bump(c.Used, "T"+t.Exec)
	}
	if n, ok := t.P["GameActivationLimit"]; ok && l == nil {
		c := &g.S.Cards[rc.src.I]
		if c.Used["once:T"+t.Exec] >= g.amount(&rc, n) {
			return false
		}
		c.Used = bump(c.Used, "once:T"+t.Exec)
	}
	it := Item{Kind: "trigger", Src: rc.src}
	if l != nil {
		it = l.Item
	}
	it.Kind, it.Def, it.Ctrl, it.TKey = "trigger", t.Def.Key, rc.you, t.Key
	it.Text = g.name(rc.src.I) + " trigger"
	if l == nil || e.Mode != "Phase" || it.Trig == nil || it.Trig.Mode == "Phase" { // at a later time, it is about what set it up, unless that was only a time too
		it.Trig = &e
	}
	if w, ok := t.P["TriggerController"]; ok {
		x := rc
		x.it = &it
		for _, r := range g.defined(&x, w) {
			it.Ctrl = r.I
		}
	}
	if t.P.is("Static") { // it does not use the stack
		it.Parts = flatten(t.Def.Ability(t.Exec))
		g.runParts(&it, 0)
		return true
	}
	for range 1 + g.echoes(t, &rc, &e) {
		g.S.Waiting = append(g.S.Waiting, it)
	}
	return true
}

// causeFits tests a trigger and its event against a static ability about triggers.
func (g *Game) causeFits(l *live, t *Trigger, rc *rctx, e *Event) bool {
	if m, ok := l.P["ValidMode"]; ok && !slices.Contains(strings.Split(m, ","), t.Mode) {
		return false
	}
	if !g.about(l, "ValidCard", rc.src) || l.P.has("Origin") && !zoneIn(l.P["Origin"], e.From) || l.P.has("Destination") && !zoneIn(l.P["Destination"], e.To) {
		return false
	}
	any := func(f string, rs ...*Ref) bool {
		if f == "" {
			return true
		}
		x := l.rc
		for i := range e.Cards {
			rs = append(rs, &e.Cards[i])
		}
		return slices.ContainsFunc(rs, func(r *Ref) bool { return r != nil && g.refFits(f, r, &x) })
	}
	if l.P.has("ValidTrigger") && !strings.HasPrefix(t.P["TriggerDescription"], "Ward") {
		return false
	}
	if v, ok := l.P["CombatDamage"]; ok && (v == "True") != e.Combat {
		return false
	}
	return any(l.P["ValidCause"], e.Card) && any(l.P["ValidTarget"], e.Target) && any(l.P["ValidSource"], e.Source, e.Card) && g.about(l, "ValidPlayer", PlayerRef(e.Player)) && g.about(l, "ValidActivator", PlayerRef(e.Player))
}

// echoes is how many extra times a trigger goes off.
func (g *Game) echoes(t *Trigger, rc *rctx, e *Event) (n int) {
	test := func(l *live) {
		if (l.P.has("ValidCard") || rc.you == l.rc.you) && g.causeFits(l, t, rc, e) {
			n++
		}
	}
	g.eachStatic("Panharmonicon", test)
	if e.From == Battlefield { // what left at the same moment still counts
		for _, r := range g.leaving {
			if x := g.lastOf(r); x != nil {
				for _, st := range g.statics(&x.Chars) {
					if st.Mode == "Panharmonicon" {
						test(&live{st, rctx{src: r, you: x.Ctrl, def: st.Def}, 0, r.I})
					}
				}
			}
		}
	}
	return min(n, 8)
}

// muted reports whether something stops an event from setting off a trigger.
func (g *Game) muted(t *Trigger, rc *rctx, e *Event) bool {
	return g.anyStatic("DisableTriggers", func(l *live) bool { return g.causeFits(l, t, rc, e) })
}

// stateTriggers sets off "when you control no Islands" abilities, once each
// until they have left the stack.
func (g *Game) stateTriggers() {
	for _, id := range slices.Clone(g.S.Field) {
		if !g.def(id).always {
			continue
		}
		for _, t := range g.triggers(g.Chars(id)) {
			same := func(it Item) bool { return it.Src == g.ref(id) && it.TKey == t.Key && it.Def == t.Def.Key }
			if t.Mode == "Always" && !slices.ContainsFunc(g.S.Stack, same) && !slices.ContainsFunc(g.S.Waiting, same) {
				g.pull(t, rctx{src: g.ref(id), you: g.S.Cards[id].Ctrl, def: t.Def}, Event{Mode: "Always", Card: refp(g.ref(id)), Player: g.S.Cards[id].Ctrl}, nil)
			}
		}
	}
}

func (g *Game) itemTargets(item int, f string, rc *rctx) bool {
	for _, it := range g.S.Stack {
		if it.ID != item {
			continue
		}
		for _, p := range it.Parts {
			for _, t := range p.Targets {
				if t.K == "c" && getFilter(f).card(g, t.I, rc) || t.K == "p" && getFilter(f).player(g, t.I, rc) {
					return true
				}
			}
		}
	}
	return false
}

// phaseNamed is Forge's names for the phases. Main and Combat are more than one.
var phaseNamed = map[string]Phase{"Untap": Untap, "Upkeep": Upkeep, "Draw": Draw, "Main1": Main1, "Main2": Main2, "BeginCombat": BeginCombat, "Declare Attackers": Attackers,
	"Declare Blockers": Blockers, "Combat Damage": Damage, "EndCombat": EndCombat, "End of Turn": End, "End Of Turn": End, "Cleanup": Cleanup}

func phaseIs(name string, ph Phase) bool {
	if n, ok := strings.CutSuffix(name, "->"); ok { // from then on
		p, ok := phaseNamed[n]
		return ok && ph >= p
	}
	switch name {
	case "Main":
		return ph == Main1 || ph == Main2
	case "Combat", "BeginCombat->EndCombat":
		return ph >= BeginCombat && ph <= EndCombat
	}
	p, ok := phaseNamed[name]
	return ok && p == ph
}

// ---- what is about to happen

type foundRepl struct {
	*Repl
	rc  rctx
	l   *Lasting
	key string // which one it is
}

// replacements finds the effects that would change an event, copy effects first.
func (g *Game) replacements(e *Event, used map[string]bool) (out []foundRepl) {
	s := g.S
	seen := map[string]int{}
	try := func(r *Repl, rc rctx, l *Lasting) {
		if r.Event != e.Mode {
			return
		}
		key := replKey(r, rc)
		if l != nil && r.Def.SVars["NonStackingEffect"] != "True" { // two shields of the same card are two
			key += "#" + strconv.Itoa(l.ID)
		}
		if l == nil { // a permanent can have the same keyword twice
			if seen[key]++; seen[key] > 1 {
				key += "+" + strconv.Itoa(seen[key])
			}
		}
		if used[key] {
			return
		}
		if prevents(r) && !r.P.is("AlwaysReplace") && g.unpreventable(e) {
			return
		}
		if g.eventOK(replaceEvents[r.Event].spec, r.P, &rc, e) && g.presentOK(&rc, r.P) {
			out = append(out, foundRepl{r, rc, l, key})
		}
	}
	from := func(id int) {
		ch, own := g.Chars(id), g.incoming == id+1 && e.Card != nil && e.Card.I == id
		if len(ch.Extra) == 0 && len(g.DB.Get(ch.Def).Replace) == 0 {
			return
		}
		for _, r := range g.repls(ch) {
			if own && !strings.Contains(r.P["ValidCard"], "Self") {
				continue
			}
			if z, ok := r.P["ActiveZones"]; zoneIn(z, s.Cards[id].Zone) || !ok && (s.Cards[id].Zone == Battlefield || e.Card != nil && e.Card.I == id) {
				try(r, rctx{src: g.ref(id), you: s.Cards[id].Ctrl, def: r.Def}, nil)
			}
		}
	}
	for _, id := range s.Field {
		from(id)
	}
	if e.Card != nil && s.Cards[e.Card.I].Zone != Battlefield {
		from(e.Card.I)
	}
	if e.Mode == "Draw" || e.Mode == "Learn" || e.Mode == "Moved" && e.To == Battlefield {
		for _, id := range s.Players[e.Player].Grave {
			if e.Card == nil || id != e.Card.I {
				from(id)
			}
		}
	}
	for i := range s.Lasting {
		l := &s.Lasting[i]
		for _, k := range l.Repls {
			rc := g.lastingCtx(l)
			try(rc.def.repl(k), rc, l)
		}
	}
	slices.SortStableFunc(out, func(a, b foundRepl) int {
		return ternary(b.P["Layer"] == "Copy", 1, 0) - ternary(a.P["Layer"] == "Copy", 1, 0)
	})
	return g.inBestOrder(e, out)
}

// inBestOrder puts effects that change the same number into the order that the
// player who may choose it would like: those who get counters, tokens or life
// have one added before they are doubled, and those who are dealt damage after.
func (g *Game) inBestOrder(e *Event, rs []foundRepl) []foundRepl {
	order := "+*/-"
	switch e.Mode {
	case "Moved": // entering untapped after having been tapped, for whoever wants that
		last := func(r foundRepl) int { return ternary(r.Body != nil && r.Body.API == "Untap", 1, 0) }
		slices.SortStableFunc(rs, func(a, b foundRepl) int { return last(a) - last(b) })
		return rs
	case "AddCounter":
		if e.Text == "M1M1" || e.Text == "POISON" || e.Text == "RAD" || e.Text == "STUN" {
			order = "-*+/"
		} else if e.N > 1 {
			order = "/+*-"
		}
	case "CreateToken", "GainLife":
	case "DamageDone", "LifeReduced":
		order = "-*+/"
	default:
		return rs
	}
	var at []int
	var some []foundRepl
	rank := func(r foundRepl) int {
		if r.Body == nil || r.P["Layer"] == "Copy" {
			return -1
		}
		_, how, _ := strings.Cut(r.Def.SVars[r.Body.P.or("Amount", r.Body.P["VarValue"])], "/")
		switch {
		case strings.HasPrefix(how, "Plus") || r.Body.P["Type"] == "AddToken":
			return strings.Index(order, "+")
		case strings.HasPrefix(how, "Minus"):
			return strings.Index(order, "-")
		case strings.HasPrefix(how, "Half"):
			return strings.Index(order, "/")
		case how == "Twice" || how == "Thrice" || r.Body.API == "ReplaceToken":
			return strings.Index(order, "*")
		}
		return -1
	}
	for i, r := range rs {
		if rank(r) >= 0 {
			at, some = append(at, i), append(some, r)
		}
	}
	slices.SortStableFunc(some, func(a, b foundRepl) int { return rank(a) - rank(b) })
	for i, k := range at {
		rs[k] = some[i]
	}
	return rs
}

func replKey(r *Repl, rc rctx) string { return r.Def.Key + "/" + r.Key + "/" + strconv.Itoa(rc.src.I) }

// replace lets replacement and prevention effects act on an event before it
// happens. They may change it. It reports whether the event still happens.
// When several apply, inBestOrder orders them; players are not asked.
func (g *Game) replace(e *Event) bool {
	used := maps.Clone(g.busy) // what a replacement effect makes happen is still the same event to it
	if used == nil {
		used = map[string]bool{}
	}
	for {
		rs := g.replacements(e, used)
		if len(rs) == 0 {
			return true
		}
		r := g.towards(e, rs, used)
		used[r.key] = true
		if r.l != nil && r.l.Once {
			id := r.l.ID
			g.S.Lasting = slices.DeleteFunc(g.S.Lasting, func(x Lasting) bool { return x.ID == id })
		}
		if r.P["Layer"] == "CantHappen" || r.P.is("Skip") {
			return false
		}
		if b := r.Body; b != nil && b.API == "Clone" && r.P.has("Optional") && b.P.has("Choices") && !g.canCopy(&r.rc, b) {
			continue // what comes with being a copy does not happen either
		}
		if v := r.P["Optional"]; v != "" && !g.yes(r.rc.you, "may", g.name(r.rc.src.I)+": "+strings.TrimSuffix(g.called(describe(r.P, r.Body), r.rc.src.I), ".")+"?", r.rc.src, false) {
			continue
		}
		if r.P.is("Prevent") && r.Body == nil { // otherwise that takes its place
			if e.N == 0 { // not an amount but, for example, a draw: it just does not happen
				return false
			}
			e.Item, e.N = e.N, 0
			e.upd = true
		}
		if r.Body != nil {
			real, sure := e, prevents(r.Repl) && g.unpreventable(e)
			if sure { // the damage is dealt, but what else the effect does happens as well (rule 615.12)
				x := *e
				e = &x
			}
			c := &g.S.Cards[r.rc.src.I]
			it := Item{Kind: "replace", X: c.X, Cast: c.Cast}
			if r.l != nil {
				it = r.l.Item
			}
			it.Def, it.Src, it.Ctrl, it.Parts, it.rep = r.Def.Key, r.rc.src, r.rc.you, flatten(r.Body), e
			e.upd, e.full = false, e.N
			was := g.busy
			g.busy = maps.Clone(was)
			if g.busy == nil {
				g.busy = map[string]bool{}
			}
			g.busy[r.key] = true
			if b := r.Body; b.Cost.Must && b.Cost.hasX(b.Def) { // any amount of life
				sp := &spend{id: r.rc.src.I, d: g.def(r.rc.src.I), a: b}
				it.X = g.chooseX(it.Ctrl, it.Src, b.Cost, sp, false, func(c Cost, _ int) Cost { return c })
				g.pay(it.Ctrl, it.Src.I, b.Cost.withX(it.X), false, sp)
			}
			g.runParts(&it, 0)
			g.busy = was
			if sure {
				e = real
				continue
			}
			if !e.upd && r.P["ReplacementResult"] != "Updated" {
				return false
			}
		}
		if e.N <= 0 && (e.Mode == "DamageDone" || e.Mode == "GainLife" || e.Mode == "LifeReduced" || e.Mode == "AddCounter" || e.Mode == "CreateToken") {
			return false
		}
	}
}

// prevents reports whether a replacement effect is one that prevents damage.
func prevents(r *Repl) bool { return r.P.is("Prevent") || r.P.is("PreventionEffect") }

// towards is the next of the effects to apply. Of several that have damage dealt to
// something else, whoever would be dealt it chooses the one that decides.
func (g *Game) towards(e *Event, rs []foundRepl, used map[string]bool) foundRepl {
	away := func(r foundRepl) bool {
		return r.Body != nil && r.Body.API == "ReplaceEffect" && r.Body.P["VarName"] == "Affected"
	}
	if e.Mode != "DamageDone" || len(rs) < 2 || !away(rs[0]) {
		return rs[0]
	}
	var l []foundRepl
	var opts []string
	for _, r := range rs {
		if away(r) {
			l, opts = append(l, r), append(opts, g.name(r.rc.src.I))
		}
	}
	if len(l) < 2 {
		return rs[0]
	}
	who := e.Target.I
	if e.Target.K == "c" {
		who = g.S.Cards[who].Ctrl
	}
	i := g.chooseN(who, "mode", fmt.Sprintf("%d damage from %s: who changes where it goes?", e.N, g.name(e.Source.I)), l[0].rc.src, opts)
	for k, r := range l {
		used[r.key] = used[r.key] || k != i
	}
	return l[i]
}

// canCopy reports whether there is anything for something that enters as a copy to be one of.
func (g *Game) canCopy(rc *rctx, a *Ability) bool {
	return slices.ContainsFunc(g.matching(rc, a.P["Choices"], zoneNames[a.P.or("ChoiceZone", "Battlefield")]), func(id int) bool { return id != rc.src.I })
}

func describe(p Params, a *Ability) string {
	if a != nil && a.P["SpellDescription"] != "" {
		return a.P["SpellDescription"]
	}
	if s := p.or("Description", "use it"); s != "" {
		return s
	}
	return "use it"
}

// ---- zones

func (g *Game) shuffle(p int) {
	// Card contents move between the library's slots, so an id seen before the
	// shuffle says nothing about where that card is now.
	l := g.S.Players[p].Library
	if g.mixed == nil {
		g.mixed = map[int]string{}
	}
	for _, id := range l {
		g.S.Cards[id].Seen = 0
		if _, ok := g.mixed[id]; !ok && g.now != nil {
			g.mixed[id] = g.S.Cards[id].Def
		}
	}
	held := slices.Clone(l) // which slot's contents each now has
	for i := len(l) - 1; i > 0; i-- {
		j := g.S.rand(i + 1)
		held[i], held[j] = held[j], held[i]
		a, b := &g.S.Cards[l[i]], &g.S.Cards[l[j]]
		a.Def, b.Def, a.Art, b.Art = b.Def, a.Def, b.Art, a.Art
		a.Grow, b.Grow = b.Grow, a.Grow
		for k := range g.S.Effects {
			if e := &g.S.Effects[k]; e.Until == "ever" && e.Ref == g.ref(l[i]) {
				e.Ref = g.ref(l[j])
			} else if e.Until == "ever" && e.Ref == g.ref(l[j]) {
				e.Ref = g.ref(l[i])
			}
		}
	}
	if g.S.Setup == 0 {
		g.followNotes(l, held)
		g.fire(Event{Mode: "Shuffled", Player: p})
	}
}

// followNotes keeps what an ability remembers about cards in a library right as
// they are shuffled: the card that was in held[i] is in l[i] now.
func (g *Game) followNotes(l, held []int) {
	var to map[int]int
	follow := func(rs []Ref) []Ref {
		if !slices.ContainsFunc(rs, func(r Ref) bool { return r.K == "c" && g.ref(r.I) == r && slices.Contains(l, r.I) }) {
			return rs
		}
		if to == nil {
			to = map[int]int{}
			for i, id := range held {
				to[id] = l[i]
			}
		}
		rs = slices.Clone(rs)
		for i, r := range rs {
			if at, ok := to[r.I]; ok && r.K == "c" && g.ref(r.I) == r {
				rs[i] = g.ref(at)
			}
		}
		return rs
	}
	for i := range g.S.Cards {
		c := &g.S.Cards[i]
		if c.Notes != nil {
			n := *c.Notes
			n.Mem, n.Imp, n.Cards = follow(n.Mem), follow(n.Imp), follow(n.Cards)
			c.Notes = &n
		}
		if c.Last != nil && c.Last.Notes != nil {
			x, n := *c.Last, *c.Last.Notes
			n.Mem, n.Imp, n.Cards = follow(n.Mem), follow(n.Imp), follow(n.Cards)
			x.Notes = &n
			c.Last = &x
		}
	}
}

func remove(l []int, id int) []int {
	if i := slices.Index(l, id); i >= 0 {
		return slices.Delete(l, i, i+1)
	}
	return l
}

// leaveCombat removes a creature or planeswalker from combat.
func (g *Game) leaveCombat(id int) {
	s := g.S
	for _, a := range s.Attacks {
		if a.Card.I == id {
			a.Blockers = slices.Clone(a.Blockers)
			s.Fell = append(s.Fell, a)
		} else if i := slices.IndexFunc(a.Blockers, func(r Ref) bool { return r.I == id }); i >= 0 {
			a.Blockers = []Ref{a.Blockers[i]}
			s.Fell = append(s.Fell, a)
		}
	}
	for i := range s.Attacks {
		s.Attacks[i].Blockers = slices.DeleteFunc(s.Attacks[i].Blockers, func(r Ref) bool { return r.I == id })
	}
	s.Attacks = slices.DeleteFunc(s.Attacks, func(a Attack) bool { return a.Card.I == id })
}

// lift takes a card out of its zone, remembering it if it was a permanent.
func (g *Game) lift(id int) (from Zone) {
	s := g.S
	c := &s.Cards[id]
	from = c.Zone
	o := &s.Players[c.Owner]
	var notes *Notes
	if (from == StackZone || c.Token) && !g.def(id).IsPermanent() { // what it leaves behind may still ask, also when a copy of a spell ceases to exist
		notes = c.Notes
	}
	if g.def(id).watches && (from == Hand || from == StackZone) { // what it has seen in hand counts as it is cast
		notes = c.Notes
	}
	switch from {
	case Library:
		o.Library = remove(o.Library, id)
	case Hand:
		o.Hand = remove(o.Hand, id)
	case Graveyard:
		o.Grave = remove(o.Grave, id)
	case Exile:
		o.Exile = remove(o.Exile, id)
	case Sideboard:
		o.Side = remove(o.Side, id)
	case CommandZone:
		o.Command = remove(o.Command, id)
	case Battlefield:
		g.had, g.hadFor = nil, g.ref(id)
		for _, x := range s.Field {
			if ch := g.Chars(x); x != id && slices.ContainsFunc(ch.Extra, func(e Grant) bool { return e.K == "T" || e.K == "K" }) {
				if g.had == nil {
					g.had = map[int]Chars{}
				}
				g.had[x] = *ch
			}
		}
		if c.Last = g.before[id]; c.Last == nil || c.Last.Z != c.Z {
			c.Last = g.asItIs(id)
		}
		s.Field = remove(s.Field, id)
		if p := c.Pair; p != nil && g.onField(*p) { // it can pair with something else at once
			s.Cards[p.I].Pair = nil
		}
		g.leaveCombat(id)
		if g.entering == id+1 { // it was never really there
			c.Last, from = nil, g.origin
		}
	}
	if from == StackZone { // a spell taken off the stack in any way is gone from it
		if it := g.item(g.ref(id)); it != nil {
			g.gone(*it)
		}
		s.Stack = slices.DeleteFunc(slices.Clone(s.Stack), func(it Item) bool { return it.Kind == "spell" && it.Src.I == id })
	}
	c.Z++
	for i := range s.Effects { // what is perpetual goes along
		if e := &s.Effects[i]; e.Until == "ever" && e.Ref.K == "c" && e.Ref.I == id {
			e.Ref.Z = c.Z
		}
	}
	var stay map[string]int
	if from != Hand && from != Library && slices.ContainsFunc(g.def(id).Statics, func(x *Static) bool { return x.Mode == "CountersRemain" }) && !g.Chars(id).NoAbil {
		stay = maps.Clone(c.Counters)
	}
	c.Tapped, c.Sick, c.Dmg, c.DT, c.Counters, c.Att, c.Used, c.Notes, c.Did = false, false, 0, false, stay, nil, nil, notes, 0
	if from != StackZone {
		c.Was = nil
	} else {
		c.Was = c.Cast
	}
	c.As, c.Side, c.Mark, c.Down, c.From, c.Since, c.Pair, c.Hit, c.Back, c.Struck = "", 0, "", 0, from, s.Turn, nil, 0, 0, false
	c.Parts, c.Along, c.Mutated = nil, nil, 0
	if from != StackZone {
		c.X, c.Cast = 0, nil
	}
	g.recolor(id)
	g.touch()
	return
}

// put moves a card to any zone but the battlefield.
func (g *Game) put(id int, to Zone, bottom bool) { g.putFor(id, to, bottom, "") }

// putFor moves a card for a reason that matters: discard or mill.
func (g *Game) putFor(id int, to Zone, bottom bool, why string) {
	s := g.S
	c := &s.Cards[id]
	if to == Graveyard && c.Zone == Battlefield && c.Counters["FINALITY"] > 0 {
		to = Exile
	}
	if c.Zone == StackZone && (to == Hand || to == Graveyard || to == Library) {
		if it := g.item(g.ref(id)); it != nil && it.Exile { // flashback and the like: wherever it would go
			to = Exile
		}
	}
	var with map[string]int
	if to != StackZone {
		e := Event{Mode: "Moved", Card: refp(g.ref(id)), Player: c.Owner, From: c.Zone, To: to, Text: why}
		if !g.replace(&e) {
			return
		}
		if to = e.To; to == Battlefield {
			g.enter(id, s.Cards[id].Owner, enterOpts{})
			return
		}
		with = e.with
		c = &s.Cards[id] // a replacement may have made tokens
		if (to == Hand || to == Library) && g.commander(id) != nil && c.Zone != CommandZone && c.Zone != to {
			if g.toCommand(id, ternary(to == Hand, "commander to hand", "commander"), "instead of your "+ternary(to == Hand, "hand", "library")) {
				to = CommandZone
			}
		}
	}
	down, parts := c.Down, c.Parts
	from := g.lift(id)
	if to == Hand || to == Library {
		c.Counters = nil
	}
	c.Ctrl = c.Owner
	c.Zone = to
	if to == StackZone {
		for i := range s.Lasting {
			if l := &s.Lasting[i]; l.Follow {
				for _, of := range []*[]Ref{&l.Item.Own, &l.Item.Imp} {
					if k := slices.Index(*of, g.ref(id).before()); k >= 0 {
						*of = slices.Clone(*of)
						(*of)[k] = g.ref(id)
					}
				}
			}
		}
	}
	o := &s.Players[c.Owner]
	switch to {
	case Library:
		if bottom {
			o.Library = append([]int{id}, o.Library...)
		} else {
			o.Library = append(o.Library, id)
		}
	case Hand:
		o.Hand = append(o.Hand, id)
		if g.def(id).watches {
			g.catchUp(id)
		}
	case Graveyard:
		o.Grave = append(o.Grave, id)
	case Exile:
		o.Exile = append(o.Exile, id)
	case CommandZone:
		o.Command = append(o.Command, id)
	}
	if to == Hand || to == Library {
		g.follows(id, from, down)
	}
	if to != StackZone {
		c.X, c.Cast = 0, nil
	}
	for _, k := range sortedKeys(with) {
		g.addCounters(id, k, with[k])
		c = &s.Cards[id]
	}
	e := Event{Mode: "ChangesZone", Card: refp(g.ref(id)), Player: c.Owner, From: from, To: to, Alone: c.Token, Text: why}
	if from == Battlefield {
		e.Item = c.Last.Ctrl
	}
	if from != to {
		g.fire(e)
	}
	c = &s.Cards[id]
	if from == Battlefield && from != to && c.Last != nil && c.Last.Att != nil {
		was := Ref{K: "c", I: id, Z: c.Last.Z}
		g.trigger(Event{Mode: "Unattached", Card: &was, Source: &was, Target: c.Last.Att, Player: c.Last.Ctrl, From: from})
	}
	if to == Exile {
		e.Mode = "Exiled"
		g.trigger(e)
	}
	if from == Battlefield && to == Graveyard && !c.Token {
		l := c.Last
		for _, k := range []struct {
			kw  KW
			cnt string
		}{{Persist, "M1M1"}, {Undying, "P1P1"}} {
			if l.Chars.Has(k.kw) && l.Counters[k.cnt] == 0 {
				s.Waiting = append(s.Waiting, Item{Kind: "trigger", Def: "rules", Src: g.ref(id), Ctrl: c.Owner, Parts: []Part{{Key: "V:Return" + k.cnt}},
					Text: g.name(id) + " returns", Trig: &e})
			}
		}
	}
	if c.Token && to != StackZone {
		g.lift(id)
		c.From = from
		c.Zone = NoZone
	}
	if parts != nil {
		g.part(id, parts, to, bottom, why)
	}
}

// asItIs is what will be known about a permanent after it has left.
func (g *Game) asItIs(id int) *Last {
	c := &g.S.Cards[id]
	var worn []Ref
	for _, x := range g.S.Field {
		if a := g.S.Cards[x].Att; a != nil && a.K == "c" && a.I == id {
			worn = append(worn, g.ref(x))
		}
	}
	return &Last{Worn: worn, Ctrl: c.Ctrl, Chars: *g.Chars(id), Counters: c.Counters, Tapped: c.Tapped, Att: c.Att, Z: c.Z, Notes: c.Notes, Cast: c.Cast, X: c.X, Mark: c.Mark, Down: c.Down, Did: c.Did, Mutated: c.Mutated}
}

// putAll moves permanents at the same moment, so they see each other leave.
func (g *Game) putAll(ids []int, to Zone, bottom bool) {
	g.leaving = nil
	for _, id := range ids {
		if g.S.Cards[id].Zone == Battlefield {
			g.leaving = append(g.leaving, g.ref(id))
		}
	}
	// What happens to the others instead still happens if its source goes with
	// them, so that goes last.
	last := func(id int) int {
		if g.S.Cards[id].Zone == Battlefield {
			for _, r := range g.def(id).repls {
				if v := r.P.or("ValidCard", "Card"); r.Event == "Moved" && zoneNames[r.P["Destination"]] == to && !strings.HasPrefix(v, "Card.Self") {
					return 1
				}
			}
		}
		return 0
	}
	if len(ids) > 1 {
		ids = slices.Clone(ids)
		slices.SortStableFunc(ids, func(a, b int) int { return last(a) - last(b) })
	}
	if len(g.leaving) > 1 { // each is remembered as it was with the others there
		g.before = map[int]*Last{}
		for _, r := range g.leaving {
			g.before[r.I] = g.asItIs(r.I)
		}
	}
	for _, id := range ids {
		g.put(id, to, bottom)
	}
	g.leaving, g.before = nil, nil
}

type enterOpts struct {
	tapped   bool
	attacked bool // it enters attacking
	at       *Ref // this, if a card says what
	blocks   *Ref // or blocking this
	att      *Ref
	counters map[string]int
	side     int
	loyal    *int   // with this as its starting loyalty
	down     int    // face down, as the player after this one sees
	as       string // it enters as a copy of this definition
	fx       []Effect
	mark     string // a designation it enters with
	with     []Ref  // what was exiled to craft it
	parts    []int  // the cards it has melded with
}

// atOnce runs something that may put several permanents onto the battlefield at
// the same time: only when all are there does anything see them come, so that
// they see each other.
func (g *Game) atOnce(f func()) {
	if g.arrivals != nil {
		f()
		return
	}
	var es []Event
	g.arrivals = &es
	f()
	g.arrivals = nil
	for _, e := range es {
		g.fire(e)
	}
}

// enter puts a card onto the battlefield under a player's control.
func (g *Game) enter(id, ctrl int, o enterOpts) {
	s := g.S
	c := &s.Cards[id]
	if d := g.def(id); !d.IsPermanent() && o.side == 0 && o.as == "" {
		return // an instant or sorcery card stays where it is
	}
	defer func(was int) { g.actor = was }(g.actor)
	g.actor = ctrl // who puts the counters on it that it enters with
	var kept Notes
	if c.Zone == StackZone { // what was remembered or chosen as it was cast
		n := g.notes(g.ref(id))
		kept = Notes{Mem: n.Mem, Type: n.Type}
	}
	from := g.lift(id)
	c.Side, c.As, c.Down, c.Mark = o.side, o.as, o.down, o.mark
	c.Parts = o.parts
	if len(kept.Mem) > 0 || kept.Type != "" {
		c.Notes = &kept
	}
	if len(o.with) > 0 {
		c.Notes = &Notes{With: o.with}
	}
	if s.Day == "night" && o.side == 0 && o.as == "" && o.down == 0 {
		if _, ok := g.def(id).kwArg("Daybound"); ok && g.def(id).Alt != nil {
			c.Side = 1
		}
	}
	c.Ctrl, c.Base, c.Zone, c.Sick, c.Att = ctrl, ctrl, Battlefield, true, o.att
	s.Clock++
	c.TS = s.Clock
	s.Field = append(s.Field, id)
	for _, e := range o.fx {
		e.Ref, e.TS = g.ref(id), c.TS
		s.Effects = append(s.Effects, e)
	}
	g.touch()
	c.Tapped = o.tapped || g.Chars(id).Has(EntersTapped)
	// "Enters with", "enters tapped" and "as this enters" replace the event, so
	// they happen before any trigger looks.
	here := g.incoming
	g.incoming = id + 1
	defer func() { g.incoming = here }()
	for _, k := range sortedKeys(o.counters) {
		g.addCounters(id, k, o.counters[k])
	}
	e := Event{Mode: "Moved", Card: refp(g.ref(id)), Player: ctrl, From: from, To: Battlefield}
	came, was, origin := g.entering, g.exhumed, g.origin
	g.entering, g.exhumed, g.origin = id+1, from == Graveyard, from
	// also when a question breaks this off, to be played again with its answer
	defer func() { g.entering, g.exhumed, g.origin = came, was, origin }()
	ok := g.replace(&e)
	g.entering, g.exhumed = came, was
	c = &s.Cards[id] // a replacement may have made tokens, which moves the cards
	if !g.onField(*e.Card) {
		return
	}
	if !ok || e.To != Battlefield {
		if ok {
			from = e.To
		} else if from == StackZone || from == NoZone {
			from = Graveyard
		}
		g.entering = id + 1
		g.put(id, from, false)
		g.entering = came
		return
	}
	c.Tapped = c.Tapped || g.Chars(id).Has(EntersTapped)
	if l := g.def(id).Loyalty; l != "" {
		n := g.amount(&rctx{src: g.ref(id), you: ctrl}, l)
		if _, ok := g.def(id).kwArg("Compleated"); ok && c.Cast != nil {
			n -= 2 * c.Cast.Life
		}
		if c.Cast != nil && c.Cast.Loyal != nil {
			n = *c.Cast.Loyal
		}
		if o.loyal != nil {
			n = *o.loyal
		}
		g.addCounters(id, "LOYALTY", max(0, n))
	}
	if d := g.def(id).Defense; d != "" {
		n, _ := strconv.Atoi(d)
		g.addCounters(id, "DEFENSE", n)
	}
	if s.Day == "" {
		for _, k := range []string{"Daybound", "Nightbound"} {
			if _, ok := g.def(id).kwArg(k); ok {
				g.setDay("day")
				c = &s.Cards[id]
			}
		}
	}
	if g.Chars(id).Is("Aura") && c.Att == nil {
		g.chooseHost(id)
	}
	if len(s.Players) > 2 && g.Chars(id).Is("Battle") {
		who := g.pickFoe(ctrl, g.name(id)+": who protects it?", g.ref(id)) + 1
		s.Cards[id].Guard = who
	}
	if o.attacked && s.Active == ctrl && s.Phase >= Attackers && s.Phase <= EndCombat {
		if at := g.aims(id, ctrl, o.at); at != nil {
			s.Attacks = append(s.Attacks, Attack{Card: g.ref(id), Target: *at})
		}
	}
	if o.blocks != nil && s.Phase >= Blockers && s.Phase <= EndCombat {
		for i := range s.Attacks {
			if a := &s.Attacks[i]; a.Card == *o.blocks {
				a.Blockers, a.Blocked = append(slices.Clone(a.Blockers), g.ref(id)), true
			}
		}
	}
	g.touch()
	events := []Event{{Mode: "ChangesZone", Card: refp(g.ref(id)), Player: ctrl, From: from, To: Battlefield}}
	if to := s.Cards[id].Att; to != nil {
		r := *to
		events = append([]Event{{Mode: "Attached", Card: refp(g.ref(id)), Source: refp(g.ref(id)), Target: &r, Player: ctrl}}, events...)
	}
	for _, e := range events {
		if g.arrivals != nil {
			*g.arrivals = append(*g.arrivals, e)
		} else {
			g.fire(e)
		}
	}
	if c := &s.Cards[id]; g.def(id).Is("Room") && from == StackZone && c.Zone == Battlefield {
		c.mark(ternary(c.Side == 1, "door2", "door1"), true)
		g.touch()
		g.unlocked(id, g.def(id).Key)
	}
}

// chooseHost attaches an Aura that was not cast.
func (g *Game) chooseHost(id int) { g.chooseHostOf(id, "", nil) }

// chooseHostOf is that among the permanents of a kind only, which an effect names.
func (g *Game) chooseHostOf(id int, only string, by *rctx) {
	c := &g.S.Cards[id]
	kind := g.enchanting(id)
	if kind == "" && only != "" { // it is Equipment
		kind = "Permanent"
	}
	fl := getFilter(kind)
	rc := &rctx{src: g.ref(id), you: c.Ctrl}
	var rs []Ref
	for _, x := range g.zoneCards(ternary(strings.Contains(kind, inGraveyard), Graveyard, Battlefield)) {
		if x != id && fl.card(g, x, rc) && (only == "" || getFilter(only).card(g, x, by)) && (g.S.Cards[x].Zone != Battlefield || !g.protected(x, g.ref(id), false) && !g.cantAttach(g.ref(id), g.ref(x))) {
			rs = append(rs, g.ref(x))
		}
	}
	for p := range g.S.Players {
		if only == "" && fl.player(g, p, rc) {
			rs = append(rs, PlayerRef(p))
		}
	}
	if len(rs) == 0 {
		return
	}
	i := g.chooseRef(Decision{Player: c.Ctrl, Why: "target", Prompt: g.name(id) + ": attach to", Min: 1, Max: 1, Harm: g.def(id).Spell != nil && harmful(g.def(id).Spell)}, rs)[0]
	c.Att = &i
}

// inGraveyard is in the enchant ability of an Aura that is put on a card in a graveyard.
const inGraveyard = "inZoneGraveyard"

// enchanting is the filter for what an Aura can be on now: what its enchant
// ability was changed to, or else what is printed.
func (g *Game) enchanting(id int) string {
	x := g.Chars(id).Extra
	for i := len(x) - 1; i >= 0; i-- {
		if f, ok := strings.CutPrefix(x[i].Def, "kw:Enchant:"); ok {
			f, _, _ = strings.Cut(f, ":")
			return f
		}
	}
	return g.def(id).enchants()
}

// hosted reports whether what a permanent is attached to is still there.
func (g *Game) hosted(id int) bool {
	a := g.S.Cards[id].Att
	if a == nil || a.K == "p" || g.onField(*a) {
		return a != nil
	}
	x := &g.S.Cards[a.I]
	return x.Zone == Graveyard && x.Z == a.Z && strings.Contains(g.enchanting(id), inGraveyard)
}

func sortedKeys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	slices.Sort(k)
	return k
}

// costVerbs say what the parts of a cost are: $n is how many and $x is of what.
var costVerbs = map[string]string{
	"Sac": "sacrifice $n $x", "SubCounter": "remove $n $x counter", "Discard": "discard $n $x", "AddCounter": "put $n $x counter on it",
	"PayLife": "pay $n life", "tapXType": "tap $n $x", "ExileFromGrave": "exile $n $x from your graveyard", "ExileFromStack": "exile $n $x", "PayEnergy": "pay $n energy", "PayShards": "pay $n mana shard",
	"Return": "return $n $x to hand", "Exile": "exile $n $x", "Reveal": "reveal $n $x", "Draw": "draw $n card", "RemoveAnyCounter": "remove $n counter",
	"ExileFromHand": "exile $n $x from your hand", "Exert": "exert it", "Waterbend": "waterbend $n", "Blight": "blight $n", "DamageYou": "take $n damage",
	"ExileAnyGrave": "exile $n $x from a graveyard", "CollectEvidence": "collect evidence $n", "Unattach": "unattach it", "Mill": "mill $n card", "FlipCoin": "flip $n coin", "AddCounterYou": "get $n $x counters", "RevealChosen": "reveal what was chosen",
	"ExileFromTop": "exile the top $n card of your library", "untapYType": "untap $n $x", "Behold": "behold $n $x", "BeholdExile": "behold $n $x and exile it",
	"RevealOrChoose": "reveal $n $x from your hand or choose one you control",
	"GainLife":       "an opponent gains $n life", "Forage": "forage", "ExiledMoveToGrave": "put $n $x from exile into its owner's graveyard",
	"PutCardToLibFromBattlefield": "put $n $x into its owner's library", "PutCardToLibFromGrave": "put $n $x from your graveyard on the bottom of your library", "PutCardToLibFromHand": "put $n $x from your hand on top of your library",
	"ExileCtrlOrGrave": "exile $n $x you control or from your graveyard",
}

var cardTypeWord = regexp.MustCompile(`\b(Artifact|Battle|Card|Creature|Enchantment|Instant|Land|Permanent|Planeswalker|Sorcery)\b`)

// costAdjectives words the properties that a cost has a card have, as far as an
// adjective does: "other blue " for Other+Blue. The rest goes without saying.
func costAdjectives(props string) (out string) {
	if strings.ContainsAny(props, ";,") { // of several alternatives
		return ""
	}
	for p := range strings.SplitSeq(props, "+") {
		q := strings.ToLower(p)
		switch strings.TrimPrefix(q, "non") {
		case "other":
			out = "other " + out
		case "white", "blue", "black", "red", "green", "colorless", "creature", "land", "artifact", "basic", "legendary", "snow":
			out += q + " "
		}
	}
	return
}

// plural is for the short phrases in costs: a word or two, or already a plural.
func plural(s string) string {
	for _, w := range []string{" and", " or ", " with", " you", " that", " of ", " named "} {
		if strings.Contains(s, w) {
			return s
		}
	}
	switch {
	case s == "" || strings.HasSuffix(s, "s") || strings.HasSuffix(s, "folk"):
		return s
	case strings.HasSuffix(s, "lf") || strings.HasSuffix(s, "arf"):
		return s[:len(s)-1] + "ves"
	case strings.HasSuffix(s, "ry"):
		return s[:len(s)-1] + "ies"
	}
	return s + "s"
}

// payText is a cost as something to do: "pay {2}", "sacrifice a creature".
func payText(s string) string {
	if t := costText(s); !strings.HasPrefix(t, "{") {
		return t
	} else {
		return "pay " + t
	}
}

// costText puts a cost into words, with mana symbols in braces.
func costText(s string) string {
	var out []string
	mana := ""
	for _, p := range costParts(s) {
		name, rest, called := strings.Cut(strings.TrimSuffix(p, ">"), "<")
		f := strings.SplitN(rest, "/", 3)
		verb := costVerbs[name]
		switch {
		case p == "T" || p == "Q":
			mana += ternary(mana == "", "{", ", {") + p + "}"
		case name == "AddMana" && len(f) > 1:
			k, _ := strconv.Atoi(f[0])
			out = append(out, "add "+strings.Repeat("{"+f[1]+"}", max(1, k)))
		case p == "Mandatory", strings.HasPrefix(p, "XMin"):
		case p == "Untap":
			mana += ternary(mana == "", "{Q}", ", {Q}")
		case verb == "" && !called:
			mana += "{" + p + "}"
		case verb == "":
			out = append(out, strings.ToLower(name)+" "+rest)
		default:
			n, x := f[0], ""
			if strings.HasPrefix(name, "PutCardToLib") && len(f) > 1 { // the second number is the place in the library
				f = append(f[:1:1], strings.SplitN(strings.Join(f[1:], "/"), "/", 3)[1:]...)
			}
			if name == "Discard" && len(f) > 1 && f[1] == "Hand" {
				verb = "discard your hand"
			} else if len(f) > 1 && f[1] == "All" && strings.HasPrefix(name, "Exile") {
				verb = "exile your " + ternary(name == "ExileFromHand", "hand", "graveyard")
			} else if name == "Discard" && len(f) > 1 && f[1] == "LastDrawn" {
				verb = "discard the last card you drew this turn"
			} else if name == "Discard" && len(f) > 1 && f[1] == "Random" {
				f[1], verb = "card", verb+" at random"
			}
			if name == "Draw" && len(f) > 1 {
				switch f[1] { // who pays isn't who draws
				case "Player.Activator":
					verb = "let its controller draw $n card"
				case "Player.targetedBy":
					verb = "let the target opponent draw $n card"
				}
			}
			if name == "SubCounter" && len(f) > 2 && strings.Contains(f[2], "/") {
				_, who, _ := strings.Cut(f[2], "/")
				verb += " from " + ternary(strings.HasPrefix(who, "a "), who, "a "+who)
			}
			if len(f) > 1 {
				var props string
				x, props, _ = strings.Cut(f[1], ".")
				if x = costAdjectives(props) + x; strings.HasSuffix(name, "FromHand") || name == "Discard" {
					x = strings.TrimPrefix(x, "other ") // than the spell, which has left the hand
				}
				x = strings.ReplaceAll(strings.ReplaceAll(x, ";", " or "), "P1P1", "+1/+1")
				if x = strings.ReplaceAll(x, "M1M1", "-1/-1"); name == "SubCounter" || name == "AddCounter" {
					x = strings.ToLower(x)
				} else {
					x = cardTypeWord.ReplaceAllStringFunc(x, strings.ToLower)
				}
				if x == "cardname" || x == "CARDNAME" || x == "nickname" || x == "NICKNAME" {
					n, x = "", "this"
				} else if len(f) > 2 && name != "SubCounter" && name != "AddCounter" {
					x = f[2]
				}
			}
			if strings.HasPrefix(n, "Any") {
				n = "any number of"
			}
			x = strings.TrimPrefix(x, "an ")
			if k, err := strconv.Atoi(n); (err == nil && k > 1 || n == "X") && name != "SubCounter" && name != "AddCounter" {
				x = plural(x)
			}
			if k, err := strconv.Atoi(n); err == nil && name == "PayEnergy" {
				verb = "pay " + strings.Repeat("{E}", k)
			}
			t := strings.ReplaceAll(strings.ReplaceAll(verb, "$n", n), "$x", x)
			if _, err := strconv.Atoi(n); err == nil && n != "1" || strings.HasPrefix(n, "any") {
				t = strings.ReplaceAll(strings.ReplaceAll(t, " counter", " counters"), " card", " cards")
				t = strings.ReplaceAll(strings.ReplaceAll(t, "counterss", "counters"), "cardss", "cards")
			} else if n == "1" && !strings.Contains(verb, "life") && !strings.Contains(verb, "damage") {
				t = strings.Replace(t, " top 1 ", " top ", 1)
				t = strings.Replace(t, " 1 ", ternary(x != "" && strings.ContainsRune("aeiouAEIOU", rune(x[0])), " an ", " a "), 1)
			}
			if name == "AddCounter" && len(f) > 2 {
				if _, who, ok := strings.Cut(f[2], "/"); ok {
					if !strings.HasPrefix(who, "a") {
						who = "a " + who
					}
					t = strings.TrimSuffix(t, "it") + who
				}
			}
			out = append(out, strings.Replace(strings.Replace(strings.Join(strings.Fields(t), " "), " an another ", " another ", 1), " an other ", " another ", 1))
		}
	}
	if mana != "" {
		out = append([]string{mana}, out...)
	}
	return strings.Join(out, ", ")
}

func capital(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// costParts splits a cost at the spaces outside of <>.
func costParts(s string) (out []string) {
	depth, from := 0, 0
	for i, r := range s + " " {
		switch {
		case r == '<':
			depth++
		case r == '>':
			depth--
		case r == ' ' && depth == 0:
			if i > from {
				out = append(out, s[from:i])
			}
			from = i + 1
		}
	}
	return
}

// abilityText is how an ability is offered: its cost, then what it does.
func (g *Game) abilityText(id int, a *Ability) string {
	l := a.P["SpellDescription"]
	for x := a.Sub; l == "" && x != nil; x = x.Sub {
		l = x.P["SpellDescription"]
	}
	if l == "" {
		l = a.API
	}
	cost := ""
	if a.P.is("Planeswalker") {
		for _, p := range costParts(a.P["Cost"]) {
			if n, ok := strings.CutPrefix(p, "AddCounter<"); ok {
				n, _, _ = strings.Cut(n, "/")
				cost = "[" + ternary(n == "0", "", "+") + n + "] "
			} else if n, ok := strings.CutPrefix(p, "SubCounter<"); ok {
				n, _, _ = strings.Cut(n, "/")
				cost = "[" + ternary(n == "0", "", "−") + n + "] "
			}
		}
	} else if cost = costText(a.P["Cost"]); strings.Count(l, " ") < 2 && !strings.HasSuffix(l, ".") { // a keyword, such as Equip
		if cost, _, _ = strings.Cut(cost, ", "); strings.HasPrefix(cost, "{") && !strings.ContainsAny(l, "0123456789") {
			return l + " " + cost
		}
		return l
	} else if cost != "" {
		cost = capital(cost) + ": "
	}
	return cost + g.called(l, id)
}

// timesCost is a cost to be paid n times.
func timesCost(s string, n int) string {
	var out []string
	for _, p := range costParts(s) {
		kind, rest, called := strings.Cut(p, "<")
		num, of, _ := strings.Cut(rest, "/")
		if k, err := strconv.Atoi(p); err == nil {
			out = append(out, strconv.Itoa(k*n))
		} else if k, err := strconv.Atoi(strings.TrimSuffix(num, ">")); called && err == nil && !(kind == "AddCounter" && strings.Count(of, "/") > 0) {
			out = append(out, kind+"<"+strconv.Itoa(k*n)+strings.TrimPrefix(rest, strings.TrimSuffix(num, ">")))
		} else { // each counter can go on another permanent
			for range n {
				out = append(out, p)
			}
		}
	}
	return strings.Join(out, " ")
}

// offerCost asks a player to pay an optional cost and pays it.
func (g *Game) offerCost(p, src int, cost, prompt string) bool {
	ok, _ := g.offer(p, src, cost, prompt)
	return ok
}

// offer is offerCost, also returning the cards that were given up.
func (g *Game) offer(p, src int, cost, prompt string) (bool, []Ref) {
	c, err := g.def(src).costOf(cost)
	if err != nil {
		return false, nil
	}
	x, rc := g.S.Cards[src].X, g.payer(p, src)
	if d := g.rcDef(rc); c.Mana.X > 0 && d.setX() || !d.payX() && slices.ContainsFunc(c.Parts, func(p CostPart) bool { return p.N == "X" }) {
		x = g.amount(rc, "X") // what the card says X is
		parts := costParts(cost)
		for i, p := range parts {
			if parts[i] = strings.Replace(p, "<X/", "<"+strconv.Itoa(x)+"/", 1); p == "X" {
				parts[i] = strconv.Itoa(x)
			}
		}
		prompt = strings.Replace(prompt, costText(cost), costText(strings.Join(parts, " ")), 1)
	}
	c = c.withX(x)
	sp := &spend{id: src, d: g.def(src), a: &Ability{P: Params{}}}
	if !g.canPay(p, src, c, sp) || !c.Must && !g.yes(p, "pay", prompt, g.ref(src), false) {
		return false, nil
	}
	return true, g.pay(p, src, c, false, sp)
}

// newToken makes a card that exists only while it is on the battlefield or stack.
func (g *Game) newToken(def string, ctrl int, z Zone) int {
	s := g.S
	id := len(s.Cards)
	art := s.Players[ctrl].Tokens[def]
	for p := 0; art == "" && p < len(s.Players); p++ { // somebody else's card makes it
		art = s.Players[p].Tokens[def]
	}
	s.Cards = append(s.Cards, Card{ID: id, Def: def, Art: art, Owner: ctrl, Ctrl: ctrl, Base: ctrl, Zone: z, Token: true})
	g.touch()
	return id
}

// makeTokens creates n tokens at once, and returns them.
// maxTokens is how many tokens a player can have. The rules know no limit, but
// tokens that copy themselves every turn would soon stop any computer.
const maxTokens = 250

func (g *Game) makeTokens(def string, n, ctrl int, o enterOpts) (ids []int) {
	if n <= 0 {
		return nil
	}
	// The first of them exists already, for replacement effects to look at.
	id := g.newToken(def, ctrl, NoZone)
	e := Event{Mode: "CreateToken", Player: ctrl, N: min(n, 60), Card: refp(g.ref(id)), Text: def}
	if !g.replace(&e) {
		return nil
	}
	have := 0
	for _, x := range g.S.Field {
		if c := &g.S.Cards[x]; c.Token && c.Ctrl == ctrl {
			have++
		}
	}
	make := func(def string, n int, o enterOpts) {
		for range min(n, maxTokens-have-len(ids)) {
			if id < 0 || g.S.Cards[id].Def != def {
				id = g.newToken(def, ctrl, NoZone)
			}
			g.enter(id, ctrl, o)
			ids = append(ids, id)
			g.trigger(Event{Mode: "TokenCreated", Player: ctrl, Card: refp(g.ref(id))})
			id = -1
		}
	}
	if e.Text != def {
		o.fx = nil
	}
	g.atOnce(func() {
		make(e.Text, min(e.N, 120), o)
		for _, t := range e.tokens {
			make(t, 1, enterOpts{})
		}
	})
	g.trigger(Event{Mode: "TokenCreatedOnce", Player: ctrl, N: len(ids), Cards: g.refs(ids)})
	return
}

// lethal is how much more damage would destroy a creature.
func (g *Game) lethal(id int) int {
	ch, n := g.Chars(id), 0
	if n = ch.T; g.anyStatic("Continuous", func(l *live) bool {
		return l.P.is("LethalDamageByPower") && g.about(l, "Affected", g.ref(id))
	}) {
		n = max(1, ch.P)
	}
	return n - g.S.Cards[id].Dmg
}

func (g *Game) draw(p, n int) {
	if n > 0 && !g.replace(&Event{Mode: "DrawCards", Player: p, N: n}) {
		return
	}
	pl := &g.S.Players[p]
	for ; n > 0; n-- {
		if g.anyStatic("CantDraw", func(l *live) bool {
			return g.about(l, "ValidPlayer", PlayerRef(p)) && pl.Drawn >= g.amount(&l.rc, l.P.or("DrawLimit", "0"))
		}) {
			return
		}
		if !g.replace(&Event{Mode: "Draw", Player: p}) {
			continue
		}
		if len(pl.Library) == 0 {
			pl.DrewEmpty = true
			return
		}
		id := pl.Library[len(pl.Library)-1]
		g.sees(uint8(g.topShown(p)), []int{id})
		g.put(id, Hand, false)
		pl.Drawn++
		g.S.Cards[id].Did |= WasDrawn
		g.fire(Event{Mode: "Drawn", Card: refp(g.ref(id)), Player: p, N: pl.Drawn})
	}
}

func (g *Game) discard(id int) {
	p := g.S.Cards[id].Owner
	g.putFor(id, Graveyard, false, "discard")
	g.S.Cards[id].Did |= WasDiscarded
	g.fire(Event{Mode: "Discarded", Card: refp(g.ref(id)), Player: p})
}

func (g *Game) sacrifice(id int) {
	p := g.S.Cards[id].Ctrl
	g.leaving = append(g.leaving, g.ref(id))
	g.put(id, Graveyard, false)
	g.fire(Event{Mode: "Sacrificed", Card: refp(g.ref(id)), Player: p, From: Battlefield, To: Graveyard})
	g.leaving = nil
}

func (g *Game) tap(id int) { g.tapFor(id, false) }

// tapFor taps a permanent, which may be for attacking.
func (g *Game) tapFor(id int, attack bool) {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield || c.Tapped {
		return
	}
	c.Tapped = true
	g.touch()
	g.fire(Event{Mode: "Taps", Card: refp(g.ref(id)), Player: c.Ctrl, Combat: attack, Source: refp(PlayerRef(ternary(attack, c.Ctrl, g.doer(c.Ctrl))))})
}

func (g *Game) untap(id int) {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield || !c.Tapped || !g.replace(&Event{Mode: "Untap", Card: refp(g.ref(id)), Player: -1}) {
		return
	}
	if c.Counters["STUN"] > 0 {
		g.addCounters(id, "STUN", -1)
		return
	}
	c.Tapped = false
	g.touch()
	g.fire(Event{Mode: "Untaps", Card: refp(g.ref(id)), Player: c.Ctrl, Source: refp(PlayerRef(g.doer(g.S.Active)))})
}

// doer is the player who does what is happening: who pays for something, or
// controls the spell or ability that is resolving. Without either it is other.
func (g *Game) doer(other int) int {
	if g.paying {
		return g.actor
	} else if g.now != nil {
		return g.now.Ctrl
	}
	return other
}

func (g *Game) addCounters(id int, kind string, n int) {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield && c.Zone != Exile || n == 0 || n < 0 && c.Counters[kind] == 0 {
		return
	}
	if n < 0 && !g.replace(&Event{Mode: "RemoveCounter", Card: refp(g.ref(id)), Player: c.Ctrl, N: -n, Text: kind}) {
		return
	}
	if n > 0 {
		e := Event{Mode: "AddCounter", Card: refp(g.ref(id)), Player: c.Ctrl, N: n, Text: kind}
		if !g.replace(&e) {
			return
		}
		n = e.N
		if g.anyStatic("CantPutCounter", func(l *live) bool {
			return g.about(l, "ValidCard", g.ref(id)) && !l.P.has("ValidPlayer") && l.P.or("CounterType", kind) == kind
		}) {
			return
		}
	}
	// The old map may belong to what the card was last seen as.
	m := map[string]int{}
	for k, v := range c.Counters {
		m[k] = v
	}
	had := m[kind]
	if m[kind] = max(0, had+n); m[kind] == 0 {
		delete(m, kind)
	}
	c.Counters = m
	g.touch()
	g.event(Event{Mode: "Counter", Card: refp(g.ref(id)), N: n, Text: kind, Player: c.Ctrl})
	if n < 0 {
		e := Event{Mode: "CounterRemoved", Card: refp(g.ref(id)), N: 1, Text: kind, Player: c.Ctrl, Seq: g.S.Seq, Source: refp(PlayerRef(g.actor))}
		for i := range min(had-m[kind], 100) { // each by itself, with how many are left, then all together
			e.Item = max(had-i-1, m[kind])
			g.trigger(e)
		}
		e.Mode, e.N, e.Item = "CounterRemovedOnce", had-m[kind], m[kind]
		g.trigger(e)
	}
	if n > 0 {
		// Each counter by itself, with which one it is, then all together. Nothing
		// asks for a high number, and a combo may well add millions.
		for i := range min(n, 100) {
			g.trigger(Event{Mode: "CounterAdded", Card: refp(g.ref(id)), N: 1, Item: m[kind] - n + i + 1, Text: kind, Player: c.Ctrl, Seq: g.S.Seq, Source: refp(PlayerRef(g.actor))})
		}
		e := Event{Card: refp(g.ref(id)), N: n, Text: kind, Player: c.Ctrl, Seq: g.S.Seq, Source: refp(PlayerRef(g.actor))}
		for _, m := range []string{"CounterAddedOnce", "CounterPlayerAddedAll", "CounterTypeAddedAll"} {
			e.Mode = m
			g.trigger(e)
		}
		e.Mode = "CounterAddedOnce"
		g.batch = append(g.batch, e)
	}
}

func (g *Game) lifeLocked(p int) bool {
	return g.anyStatic("CantChangeLife", func(l *live) bool { return g.about(l, "ValidPlayer", PlayerRef(p)) })
}

func (g *Game) gainLife(p, n int) {
	if n <= 0 || g.lifeLocked(p) || g.anyStatic("CantGainLife", func(l *live) bool { return getFilter(l.P.or("ValidPlayer", "Player")).player(g, p, &l.rc) }) {
		return
	}
	e := Event{Mode: "GainLife", Player: p, N: n}
	if !g.replace(&e) {
		return
	}
	g.S.Players[p].Life += e.N
	g.S.Players[p].Gained += e.N
	g.touch()
	g.fire(Event{Mode: "LifeGained", Player: p, N: e.N})
}

func (g *Game) loseLife(p, n int) { g.reduceLife(p, n, false) }

func (g *Game) reduceLife(p, n int, damage bool) {
	if n <= 0 || g.lifeLocked(p) || g.anyStatic("CantLoseLife", func(l *live) bool { return g.about(l, "ValidPlayer", PlayerRef(p)) }) {
		return
	}
	e := Event{Mode: "LifeReduced", Player: p, N: n, Combat: damage} // Combat here means "by damage"
	if !g.replace(&e) {
		return
	}
	g.S.Players[p].Life -= e.N
	g.S.Players[p].Lost += e.N
	a := g.S.Active
	if s := g.S.Players[a].Marks["speed"]; s > 0 && s < 4 && a != p && g.S.Players[a].Marks["sped"] != g.S.Turn {
		g.markPlayer(a, "sped", g.S.Turn)
		g.markPlayer(a, "speed", s+1)
		g.trigger(Event{Mode: "SpeedUp", Player: a, N: s + 1})
	}
	g.touch()
	g.fire(Event{Mode: "LifeLost", Player: p, N: e.N})
}

// setLife makes a life total a certain number, by gaining or losing the difference.
func (g *Game) setLife(p, n int) {
	if d := n - g.S.Players[p].Life; d > 0 {
		g.gainLife(p, d)
	} else {
		g.loseLife(p, -d)
	}
}

// damage deals damage from a source to a permanent or player.
func (g *Game) damage(src, to Ref, n int, combat bool) (excess int) {
	g.dealt = 0
	if n <= 0 || to.K == "c" && !g.onField(to) {
		return 0
	}
	sc := *g.charsLast(src)
	sure := g.unpreventable(&Event{Source: &src, Combat: combat})
	if sure { // protection would have prevented it
	} else if to.K == "c" && g.protected(to.I, src, false) {
		return 0
	} else if to.K == "p" {
		if _, text := g.playerKeywords(to.I); g.playerProtected(to.I, src, text, false) {
			return 0
		}
	}
	e := Event{Mode: "DamageDone", Card: &src, Source: &src, Target: &to, N: n, Combat: combat, Player: g.ctrlLast(src)}
	prevented := func(k int) {
		if k > 0 {
			g.trigger(Event{Mode: "DamagePreventedOnce", Card: &src, Source: &src, Target: &to, N: k, Combat: combat, Player: e.Player})
		}
	}
	if !g.replace(&e) {
		prevented(e.Item)
		return 0
	}
	n = e.N
	if *e.Target != to { // it is dealt to something else, which may be protected itself
		if to = *e.Target; to.K == "c" && (!g.onField(to) || !sure && g.protected(to.I, src, false)) {
			return 0
		} else if _, text := g.playerKeywords(to.I); to.K == "p" && !sure && g.playerProtected(to.I, src, text, false) {
			return 0
		}
	}
	if !sure {
		n = g.shield(to, n)
		prevented(e.N - n)
		if n > 0 && to.K == "c" && g.S.Cards[to.I].Counters["SHIELD"] > 0 {
			g.addCounters(to.I, "SHIELD", -1)
			return 0
		}
	}
	if n <= 0 {
		return 0
	}
	if combat && g.same(src) && !g.S.Cards[src.I].Struck {
		g.S.Cards[src.I].Struck = true
		g.touch()
	}
	if to.K == "p" {
		if sc.Has(Infect) || g.anyStatic("InfectDamage", func(l *live) bool { return g.about(l, "ValidTarget", to) }) {
			g.playerCounters(to.I, "POISON", n)
		} else {
			g.reduceLife(to.I, n, true)
		}
		if t := g.toxic(&sc); combat && t > 0 && sc.Is("Creature") {
			g.playerCounters(to.I, "POISON", t)
		}
		if m := g.commander(src.I); combat && src.K == "c" && m != nil {
			m.Dmg[to.I] += n
		}
		if combat && sc.Is("Creature") && src.K == "c" {
			g.S.Cards[src.I].Did |= DidHit
			for _, x := range []struct {
				who  *int
				what string
			}{{&g.S.Monarch, "monarch"}, {&g.S.Holder, "initiative"}} {
				if *x.who == to.I+1 {
					g.takeTitle(g.ctrlLast(src), src, x.what)
				}
			}
		}
	} else {
		c := &g.S.Cards[to.I]
		c.Did |= WasDamaged | ternary(combat, 0, WasHit)
		ch := g.Chars(to.I)
		walker, creature := ch.Is("Planeswalker"), ch.Is("Creature")
		if creature {
			excess = max(0, n-max(0, ternary(sc.Has(Deathtouch), 1, g.lethal(to.I))))
		}
		if walker { // of a permanent that is several of these, the least that would do counts
			excess = max(excess, n-c.Counters["LOYALTY"])
			g.addCounters(to.I, "LOYALTY", -n)
		}
		if ch.Is("Battle") {
			excess = max(excess, n-c.Counters["DEFENSE"])
			g.addCounters(to.I, "DEFENSE", -n)
		}
		if creature && (sc.Has(Infect|Wither) || g.anyStatic("WitherDamage", func(*live) bool { return true })) {
			g.actor = g.ctrlLast(src)
			g.addCounters(to.I, "M1M1", n)
		} else if creature {
			c.Dmg += n
			c.DT = c.DT || sc.Has(Deathtouch)
		}
		g.touch()
	}
	if sc.Has(Lifelink) {
		g.link(src, n)
	}
	e.N = n
	// What triggers on either may ask about the other, so both are known first.
	over := Event{Mode: "ExcessDamage", Card: &src, Source: &src, Target: &to, N: excess, Combat: combat, Player: e.Player, noted: true}
	if excess > 0 {
		g.S.Past = append(g.S.Past, over)
	}
	g.fire(e)
	if excess > 0 {
		g.trigger(over)
	}
	if src.K == "c" && src.I < len(g.S.Cards) {
		g.S.Cards[src.I].Did |= DidDamage
	}
	g.dealt = n
	if v, ok := g.excess[to]; ok || g.excess != nil {
		g.excess[to] = v + excess
	}
	return
}

// linked is life that somebody gains for what a source with lifelink has dealt.
type linked struct {
	src   Ref
	by, n int
}

// link has the controller of a source with lifelink gain life: once for all it
// deals at the same time.
func (g *Game) link(src Ref, n int) {
	by := g.ctrlLast(src)
	if g.linked == nil {
		g.gainLife(by, n)
		return
	}
	for i := range g.linked {
		if l := &g.linked[i]; l.src == src && l.by == by {
			l.n += n
			return
		}
	}
	g.linked = append(g.linked, linked{src, by, n})
}

// linkUp ends what deals damage at once.
func (g *Game) linkUp() {
	l := g.linked
	g.linked = nil
	for _, x := range l {
		g.gainLife(x.by, x.n)
	}
}

// room is how much damage a source can deal to a permanent before it is more than lethal.
func (g *Game) room(src Ref, id int) int {
	n := 1 << 30
	if c := g.Chars(id); c.Is("Creature") {
		n = max(0, ternary(g.charsLast(src).Has(Deathtouch), 1, g.lethal(id)))
	}
	if g.Chars(id).Is("Planeswalker") {
		n = min(n, g.S.Cards[id].Counters["LOYALTY"])
	}
	return n
}

func (g *Game) unpreventable(e *Event) bool {
	return g.sure || g.anyStatic("CantPreventDamage", func(l *live) bool {
		return (e.Source == nil || g.about(l, "ValidSource", *e.Source)) && (!l.P.is("IsCombat") || e.Combat)
	})
}

// shield uses up "prevent the next N damage" effects.
func (g *Game) shield(to Ref, n int) int {
	s := g.S
	for i := range s.Effects {
		e := &s.Effects[i]
		if e.Shield > 0 && e.Ref == to && n > 0 {
			k := min(e.Shield, n)
			e.Shield -= k
			n -= k
		}
	}
	return n
}

func (g *Game) destroy(ids []int, noRegen bool) {
	var gone []int
	for _, id := range ids {
		if c := &g.S.Cards[id]; c.Zone != Battlefield || g.Chars(id).Has(Indestructible) || !noRegen && g.regenerate(id) || !g.replace(&Event{Mode: "Destroy", Card: refp(g.ref(id)), Player: c.Ctrl, Text: ternary(noRegen, "bury", "")}) || g.S.Cards[id].Zone != Battlefield {
			continue
		} else if c.Counters["SHIELD"] > 0 {
			g.addCounters(id, "SHIELD", -1)
			continue
		} else if g.umbra(id) {
			continue
		}
		gone = append(gone, id)
	}
	rs := g.refs(gone)
	g.putAll(gone, Graveyard, false)
	var by *Ref
	if g.now != nil {
		by = refp(PlayerRef(g.now.Ctrl))
	}
	for _, r := range rs {
		if !g.same(r) {
			g.trigger(Event{Mode: "Destroyed", Card: refp(r), From: Battlefield, Player: g.ctrlLast(r), Source: by})
		}
	}
}

// umbra saves a permanent by destroying an Aura with umbra armor instead.
func (g *Game) umbra(id int) bool {
	for _, x := range g.S.Field {
		if a := g.S.Cards[x].Att; a != nil && *a == g.ref(id) && g.hasKeyword(g.Chars(x), "Umbra armor") {
			g.S.Cards[id].Dmg, g.S.Cards[id].DT = 0, false
			g.touch()
			g.destroy([]int{x}, false)
			return true
		}
	}
	return false
}

// toxic is how many poison counters a creature's combat damage gives.
func (g *Game) toxic(c *Chars) (n int) {
	add := func(k string) {
		if a, ok := strings.CutPrefix(k, "Toxic:"); ok {
			x, _ := strconv.Atoi(a)
			n += x
		}
	}
	for _, e := range c.Extra {
		if e.K == "K" {
			add(strings.TrimPrefix(e.Def, "kw:"))
		}
	}
	if !c.NoAbil {
		for _, k := range g.DB.Get(c.Def).Keywords {
			add(k)
		}
	}
	return
}

// regenerate uses up a regeneration shield if the permanent has one.
func (g *Game) regenerate(id int) bool {
	s := g.S
	r := g.ref(id)
	i := slices.IndexFunc(s.Effects, func(e Effect) bool { return e.Regen && e.Ref == r })
	if i < 0 || s.Cards[id].Zone != Battlefield {
		return false
	}
	if !g.regenerable(id) {
		return false
	}
	s.Effects = slices.Delete(s.Effects, i, i+1)
	g.mend(id)
	return true
}

func (g *Game) regenerable(id int) bool {
	return !g.anyStatic("CantRegenerate", func(l *live) bool { return getFilter(l.P.or("ValidCard", "Card")).card(g, id, &l.rc) })
}

// mend is what happens to a permanent instead of being destroyed as it regenerates.
func (g *Game) mend(id int) {
	r, c := g.ref(id), &g.S.Cards[id]
	c.Tapped, c.Dmg, c.DT = true, 0, false
	g.leaveCombat(id)
	g.touch()
	g.event(Event{Mode: "Regenerated", Card: &r, Player: c.Ctrl})
}

// endEffects removes the effects that are over, and undoes the two kinds that
// change something besides computed characteristics.
func (g *Game) endEffects(over func(e *Effect) bool) (any bool) {
	s := g.S
	var keep, gone []Effect
	for i := range s.Effects {
		if over(&s.Effects[i]) {
			gone = append(gone, s.Effects[i])
		} else {
			keep = append(keep, s.Effects[i])
		}
	}
	if len(gone) == 0 {
		return false
	}
	s.Effects = keep
	g.touch()
	for _, e := range gone {
		if !g.same(e.Ref) {
			continue
		}
		if e.Was != nil {
			// If it has become a copy of something else since, that is what it stays, and
			// what this one hid is what it goes back to after that.
			i := slices.IndexFunc(s.Effects, func(x Effect) bool { return x.Over >= e.TS && x.Ref == e.Ref })
			if i < 0 {
				s.Cards[e.Ref.I].As = *e.Was
			} else if s.Effects[i].Was != nil {
				s.Effects[i].Was = e.Was
			}
		}
		if e.Back == Battlefield {
			g.enter(e.Ref.I, s.Cards[e.Ref.I].Owner, enterOpts{})
		} else if e.Back != NoZone {
			g.put(e.Ref.I, e.Back, false)
		}
		if r := g.ref(e.Ref.I); e.Then != nil && s.Cards[r.I].Zone == e.Back {
			it := *e.Then
			it.Own, it.Trig = []Ref{r}, &Event{Mode: "ChangesZone", Card: &r, Player: s.Cards[r.I].Ctrl, From: Exile, To: e.Back}
			if getFilter(e.Fits).card(g, r.I, &rctx{src: it.Src, you: it.Ctrl, it: &it}) {
				s.Waiting = append(s.Waiting, it)
			}
		}
	}
	return true
}

// loses reports whether a player who should lose the game does.
func (g *Game) loses(p int, why string) bool {
	return g.replace(&Event{Mode: "GameLoss", Player: p, Text: why})
}

// stateBased applies state-based actions once and reports whether any did anything.
func (g *Game) stateBased() bool {
	roles := map[string]int{}
	s := g.S
	g.control()
	lose := map[int]string{}
	for p := range s.Players {
		pl := &s.Players[p]
		if pl.Out {
			continue
		}
		switch {
		case pl.Life <= 0:
			lose[p] = pl.Name + " has no life left"
		case pl.Poison >= 10:
			lose[p] = pl.Name + " was poisoned"
		case pl.DrewEmpty:
			lose[p] = pl.Name + " has no cards left to draw"
		default:
			if n := g.felled(p); n != "" {
				lose[p] = pl.Name + " was dealt 21 combat damage by " + n
			}
		}
		if lose[p] != "" && g.anyStatic("CantLose", func(l *live) bool { return g.about(l, "ValidPlayer", PlayerRef(p)) }) {
			delete(lose, p)
		}
		if lose[p] != "" && !g.loses(p, ternary(s.Players[p].Life <= 0, "LifeReachedZero", "")) {
			delete(lose, p)
		}
		pl.DrewEmpty = false
	}
	if len(lose) > 0 {
		g.lose(lose)
		return true
	}
	if g.endEffects(func(e *Effect) bool {
		if e.While == nil {
			return false
		}
		return !g.onField(*e.While) || strings.Contains(e.Held, "Untap") && !s.Cards[e.While.I].Tapped ||
			strings.Contains(e.Held, "LoseControl") && s.Cards[e.While.I].Ctrl != e.By ||
			e.Held == "Unattached" && (s.Cards[e.While.I].Att == nil || *s.Cards[e.While.I].Att != e.Ref)
	}) {
		return true
	}
	s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool {
		return l.While != nil && (!g.onField(*l.While) || l.Tapped && !s.Cards[l.While.I].Tapped || l.Hold > 0 && s.Cards[l.While.I].Ctrl != l.Hold-1) || l.Need != "" && !slices.ContainsFunc(l.Item.Own, func(r Ref) bool { return g.counter(r, l.Need) > 0 })
	})
	g.distinctions()
	var die, gone []int
	did := g.recall()
	legends, names := map[string][]int{}, []string{}
	var worlds []int
	for _, id := range slices.Clone(s.Field) {
		c := &s.Cards[id]
		ch := g.Chars(id)
		if a, b := c.Counters["P1P1"], c.Counters["M1M1"]; a > 0 && b > 0 {
			n := min(a, b)
			g.addCounters(id, "P1P1", -n)
			g.addCounters(id, "M1M1", -n)
			did = true
			ch = g.Chars(id)
		}
		if ch.Is("Planeswalker") && c.Counters["LOYALTY"] <= 0 && !g.restricted("IgnorePlaneswalkerZeroLoyaltyRule", id) {
			gone = append(gone, id)
			continue
		}
		if ch.Is("Battle") && c.Counters["DEFENSE"] <= 0 && !slices.ContainsFunc(s.Stack, func(it Item) bool { return it.Src.I == id }) && !slices.ContainsFunc(s.Waiting, func(it Item) bool { return it.Src.I == id }) {
			g.defeat(id)
			return true
		}
		if c.Pair != nil && (!g.onField(*c.Pair) || !ch.Is("Creature") || !g.Chars(c.Pair.I).Is("Creature") || s.Cards[c.Pair.I].Ctrl != c.Ctrl) {
			if g.onField(*c.Pair) {
				s.Cards[c.Pair.I].Pair = nil
			}
			c.Pair, did = nil, true
			g.touch()
		}
		if ch.Is("Saga") && c.Counters["LORE"] >= g.def(id).chapters() && g.def(id).chapters() > 0 {
			busy := func(it Item) bool { return it.Src == g.ref(id) && it.Kind == "trigger" }
			if !slices.ContainsFunc(s.Stack, busy) && !slices.ContainsFunc(s.Waiting, busy) {
				g.sacrifice(id)
				return true
			}
		}
		if ch.Is("Creature") {
			if ch.T <= 0 {
				gone = append(gone, id)
				continue
			}
			if c.Dmg > 0 && (g.lethal(id) <= 0 || c.DT) {
				if !ch.Has(Indestructible) {
					die = append(die, id)
					continue
				}
			}
		}
		aura := ch.Is("Aura")
		if _, ok := g.kwArg(id, g.def(id), "Bestow"); ok { // it stays, as a creature (rule 702.103f)
			aura = false
		}
		if aura || c.Att != nil {
			ok := g.hosted(id)
			if ok && c.Att.K == "c" {
				host := g.Chars(c.Att.I)
				ok = (!g.onField(*c.Att) || !g.sheds(c.Att.I, id) && !g.cantAttach(g.ref(id), *c.Att)) && (aura || host.Is("Creature"))
				if aura && ok {
					ok = getFilter(g.enchanting(id)).card(g, c.Att.I, &rctx{src: g.ref(id), you: c.Ctrl})
				}
			}
			if !ok && aura {
				gone = append(gone, id)
			} else if !ok {
				g.detach(id)
				did = true
			}
		}
		if ch.Is("World") {
			worlds = append(worlds, id)
		}
		if ch.Is("Role") && c.Att != nil { // a player has one Role on each thing, the newest
			k := fmt.Sprint(*c.Att, c.Ctrl)
			if was, ok := roles[k]; !ok {
				roles[k] = id
			} else if s.Cards[was].TS < c.TS {
				gone, roles[k] = append(gone, was), id
			} else {
				gone = append(gone, id)
			}
		}
		if ch.Is("Legendary") && !g.restricted("IgnoreLegendRule", id) {
			k := fmt.Sprint(g.name(id), c.Ctrl)
			if legends[k] == nil {
				names = append(names, k)
			}
			legends[k] = append(legends[k], id)
		}
	}
	if len(worlds) > 1 { // the newest stays, if there is one that is newest
		newest := slices.MaxFunc(worlds, func(a, b int) int { return s.Cards[a].TS - s.Cards[b].TS })
		for _, id := range worlds {
			if id != newest && !slices.Contains(gone, id) {
				gone = append(gone, id)
			}
		}
	}
	// Whoever has several of the same name keeps one, the active player choosing first.
	slices.SortStableFunc(names, func(a, b string) int {
		return g.after(s.Cards[legends[a][0]].Ctrl) - g.after(s.Cards[legends[b][0]].Ctrl)
	})
	for _, k := range names {
		if l := legends[k]; len(l) > 1 {
			d := Decision{Player: s.Cards[l[0]].Ctrl, Kind: "choose", Why: "legend", Prompt: "Legend rule: choose which " + g.name(l[0]) + " to keep", Min: 1, Max: 1}
			for _, id := range l {
				d.Options = append(d.Options, Option{Label: g.name(id) + g.apart(id), Ref: refp(g.ref(id))})
			}
			keep := l[g.ask(d).Picks[0]]
			for _, id := range l {
				if id != keep {
					gone = append(gone, id)
				}
			}
		}
	}
	if len(gone) > 0 || len(die) > 0 {
		var rs []Ref
		if len(gone) == 0 {
			g.destroy(die, false)
			return true
		}
		// What dies of damage and what goes for another reason leave together.
		for _, id := range die {
			if !g.regenerate(id) && !g.umbra(id) && g.S.Cards[id].Counters["SHIELD"] == 0 &&
				g.replace(&Event{Mode: "Destroy", Card: refp(g.ref(id)), Player: g.S.Cards[id].Ctrl}) && g.S.Cards[id].Zone == Battlefield {
				gone, rs = append(gone, id), append(rs, g.ref(id))
			}
		}
		g.putAll(gone, Graveyard, false)
		for _, r := range rs {
			g.trigger(Event{Mode: "Destroyed", Card: refp(r), From: Battlefield, Player: g.ctrlLast(r)})
		}
		return true
	}
	return did
}

// after is how many turns after that of the active player p's comes.
func (g *Game) after(p int) int {
	return (p - g.S.Active + len(g.S.Players)) % len(g.S.Players)
}

// apart tells a permanent from another of the same name, for the label of a choice.
func (g *Game) apart(id int) string {
	c := &g.S.Cards[id]
	var l []string
	switch {
	case c.Token:
		l = append(l, "token")
	case g.commander(id) != nil:
		l = append(l, "commander")
	}
	for _, k := range slices.Sorted(maps.Keys(c.Counters)) {
		if n := c.Counters[k]; n > 0 {
			w, short := map[string]string{"P1P1": "+1/+1", "M1M1": "-1/-1"}[k]
			if !short {
				w = strings.ToLower(k)
			}
			l = append(l, fmt.Sprintf("%d %s counter%s", n, w, ternary(n > 1, "s", "")))
		}
	}
	for _, x := range g.S.Field {
		if a := g.S.Cards[x].Att; a != nil && *a == g.ref(id) {
			l = append(l, "with "+g.name(x))
		}
	}
	if c.Tapped {
		l = append(l, "tapped")
	}
	if c.Dmg > 0 {
		l = append(l, fmt.Sprintf("%d damage", c.Dmg))
	}
	if c.Since == g.S.Turn {
		l = append(l, "new")
	}
	if l == nil {
		return ""
	}
	return " (" + strings.Join(l, ", ") + ")"
}

// chapters is how many chapters a Saga has.
func (d *CardDef) chapters() int {
	a, _ := d.kwArg("Chapter")
	n, _ := strconv.Atoi(strings.SplitN(a, ":", 2)[0])
	return n
}

// enchants is the filter for what an Aura can be attached to.
func (d *CardDef) enchants() string {
	a, _ := d.kwArg("Enchant")
	a, _, _ = strings.Cut(a, ":")
	return a
}
