package engine

import (
	"slices"
	"strings"
)

// staticModes declares the parameters of each kind of static ability. The
// functions below, and recompute in chars.go, are what read them.
var staticModes = map[string]spec{}

func init() {
	const common = " EffectZone:ezone AffectedZone:zone "
	for m, p := range map[string]string{
		"Continuous": `SetName:text Affected:valid AffectedDefined:who AddPower,AddToughness,SetPower,SetToughness:num AddKeyword:kw RemoveKeyword:kwbits
			AddType:types AddColor,SetColor:colors RemoveCreatureTypes,RemoveCardTypes,RemoveLandTypes,RemoveArtifactTypes,RemoveAllAbilities,CharacteristicDefining
			AddAbility:subs AddTrigger:trigs AddStaticAbility:stats AddReplacementEffect:repls GainControl:who AddHiddenKeyword:kw CantHaveKeyword:kwbits RemoveType:types
			Station:num Goad,AddAllCreatureTypes CanBlockAmount:num CanBlockAny MayPlayLimit:num MayPlayIgnoreType,MayPlayIgnoreColor MayPlayAltManaCost:cost MayPlayPlayer:CardOwner|Player|ActivePlayer GainsAbilitiesOfDefined:who GainsAbilitiesLimitPerTurn:num AdditionalVote:num GainsAbilitiesOf,GainsTriggerAbsOf:valid GainsAbilitiesOfZones:zone GainsValidAbilities:sa ManaConversion:AnyType->AnyColor|Blue->AnyColor ExcludeZone:zone ReplaceGraveyard:Exile ControlOpponentsSearchingLibrary:You RaiseCost:cost ValidAfterStack:sa MayPlayDontGrantZonePermissions
			SetMaxHandSize:unlimited RaiseMaxHandSize:num AdjustLandPlays:unlimited MayPlay MayPlayWithoutManaCost MayLookAt:Player|You|True
			DeclaresBlockers:You TopCardOfLibraryIs:valid AddSVar:text Phases:phases
			SharedKeywordsZone:zone SharedRestrictions:valid ValidSA:sa AdditionalOptionalVote:num MayPlayWithFlash LethalDamageByPower LockInText MayPlayText,Duration:text`,
		"Activations":                          "ValidCard,ValidPlayer:valid ValidSA:Activated.Boast MinLimit:num PlayerTurn:You",
		"CantChangeLife":                       "ValidPlayer:valid",
		"CantAttack":                           "ValidCard:valid Target:valid UnlessDefender:playerprop DefenderNotNearestToYouInChosenDirection",
		"AttackRequirement":                    "ValidCard,ValidAttacker:valid",
		"SetCost":                              "ValidCard:valid Type:Spell Amount:num RaiseTo",
		"CantBlock":                            "ValidCard:valid",
		"CantAttack,CantBlock":                 "ValidCard:valid",
		"CantAttack,CantBlock,CantBeActivated": "ValidCard:valid ValidSA:sa",
		"CantAttack,CantBlock,CantTransform":   "ValidCard:valid",
		"CantBlock,CantCrew":                   "ValidCard:valid",
		"CantAttack,CantBlock,CantCrew":        "ValidCard:valid",
		"CantCrew":                             "ValidCard:valid",
		"CantTransform":                        "ValidCard:valid ExceptCause:text",
		"CantBeBeamedUp":                       "ValidCard:valid ValidSA:Spell.KeywordSource",
		"CantPhaseIn":                          "ValidCard:valid",
		"MustAttack":                           "ValidCreature:valid MustAttack:who",
		"AlternativeCost":                      "ValidCard:valid ValidPlayer,Activator:valid ValidSA:sa Cost:cost",
		"OptionalCost":                         "ValidCard:valid ValidPlayer,Activator:valid ValidSA:spellsa Cost:cost ReduceColor:colors",
		"FlipCoinMod":                          "ValidPlayer:valid Result",
		"Panharmonicon":                        "ValidMode:text ValidTurned:valid ValidCard,ValidCause,ValidTarget,ValidSource,ValidPlayer,ValidActivator:valid Origin,Destination,ValidZone:zone CombatDamage",
		"DisableTriggers":                      "ValidMode:text ValidCard,ValidCause,ValidTarget,ValidSource:valid Origin,Destination:zone ValidTrigger:Triggered.Ward",
		"OptionalAttackCost":                   "ValidCard:valid Cost:cost Trigger:sub",
		"CantAttackUnless":                     "ValidCard:valid Target:valid Cost:cost RememberingAttacker",
		"CantBlockUnless":                      "ValidCard,Attacker:valid Cost:cost",
		"AssignNoCombatDamage":                 "ValidCard:valid",
		"AssignCombatDamageAsUnblocked":        "ValidCard:valid Optional",
		"UntapOtherPlayer":                     "ValidCard,ValidPlayer:valid",
		"ManaConvert":                          "ValidPlayer,ValidCard:valid ValidSA:sa ManaConversion:AnyType->AnyColor|AnyType->AnyType|AnyColor->AnyColor|C->AnyColor|Blue->AnyColor",
		"TapPowerValue":                        "ValidCard:valid ValidSA:sa Value:numorT",
		"IgnoreLandWalk":                       "ValidAttacker,ValidBlocker:valid ValidKeyword:text",
		"CantDraw":                             "ValidPlayer:valid DrawLimit:num",
		"CantAttach":                           "ValidCard,Target:valid",
		"ManaBurn":                             "",
		"UnspentMana":                          "ValidPlayer:valid ManaType:colors",
		"AttackRestrict":                       "MaxAttackers:num ValidDefender:valid",
		"BlockRestrict":                        "MaxBlockers:num ValidDefender:valid",
		"CountersRemain":                       "ValidCard:Card.Self",
		"Devotion":                             "ValidPlayer:valid",
		"FlipCoinDoubler":                      "ValidPlayer:valid",
		"SurveilNum":                           "ValidPlayer:valid Num:num Optional",
		"WitherDamage":                         "",
		"NumLoyaltyAct":                        "ValidCard:valid Twice Additional:num",
		"CantBeCopied":                         "ValidCard:valid",
		"CantPayLife":                          "ValidPlayer:valid ValidCause:sa ForCost",
		"InfectDamage":                         "ValidTarget:valid",
		"CantLoseLife":                         "ValidPlayer:valid",
		"CantLose":                             "ValidPlayer:valid",
		"ActivateAbilityAsIfHaste":             "ValidCard:valid",
		"IgnoreHexproof":                       "Activator,ValidEntity:valid",
		"NoCleanupDamage":                      "ValidCard:valid",
		"BlockTapped":                          "ValidCard:valid",
		"CantExile":                            "ValidCard:valid ValidCause:sa ForCost",
		"CanAdapt":                             "ValidCard:valid",
		"MustBlock":                            "ValidCreature:valid",
		"CantBlockBy":                          "ValidAttacker,ValidBlocker,ValidDefender:valid",
		"MinMaxBlocker":                        "ValidCard:valid Min:numall Max:num",
		"CanAttackIfHaste":                     "ValidCard,ValidTarget:valid",
		"GainLifeRadiation":                    "ValidPlayer:valid",
		"CanAttackDefender":                    "ValidCard,ValidAttacked:valid",
		"CombatDamageToughness":                "ValidCard:valid",
		"CantBeActivated":                      "ValidCard,Activator:valid ValidSA:sa Phases:phases",
		"CantTarget":                           "ValidTarget,ValidSource,Activator:valid ValidSA:sa",
		"CantBeCast":                           "ValidCard,Caster:valid Origin:zone NumLimitEachTurn:num OnlySorcerySpeed Phases:phases cmcGT:numland",
		"CastWithFlash":                        "ValidCard,Caster:valid ValidSA:sa Phases:phases FoesTurn",
		"CantPlayLand":                         "ValidCard,Player:valid",
		"ReduceCost":                           costShift,
		"RaiseCost":                            costShift + " Cost:cost",
		"CantGainLife":                         "ValidPlayer:valid",
		"CantRegenerate":                       "ValidCard:valid",
		"CantPreventDamage":                    "ValidSource:valid IsCombat",
		"IgnoreLegendRule":                     "ValidCard:valid",
		"IgnorePlaneswalkerZeroLoyaltyRule":    "ValidCard:valid",
		"CombatDamageNegatePower":              "ValidCard:valid",
		"CantPutCounter":                       "ValidCard,ValidPlayer:valid CounterType:counter",
		"CantDiscard":                          "ValidPlayer:valid ValidCause:sa ForCost",
		"CantSacrifice":                        "ActiveZones:zone ValidCard:valid ValidCause:sa ForCost",
	} {
		staticModes[m] = parseSpec(p + common)
	}
}

const costShift = "ValidCard:valid Type:Spell|Ability Activator:valid Amount:num ValidSpell:sa ValidTarget:valid Relative,OnlyFirstSpell,IgnoreGeneric MinMana:num Color:pips Phases:phases"

// about reports whether the card or player named by a static's parameter is
// what it applies to. A parameter that is missing applies to everything.
func (g *Game) about(l *live, param string, r Ref) bool {
	f, ok := l.P[param]
	if !ok {
		return true
	}
	if r.K == "p" {
		return getFilter(f).player(g, r.I, &l.rc)
	}
	return getFilter(f).card(g, r.I, &l.rc)
}

// anyStatic reports whether a working static ability of the given mode passes the test.
func (g *Game) anyStatic(mode string, test func(l *live) bool) bool {
	if !g.fresh {
		g.recompute()
	}
	for i := 0; i < len(g.live); i++ { // the list may be rebuilt while test runs
		l := &g.live[i]
		if (l.Mode == mode || strings.Contains(l.Mode, ",") && slices.Contains(strings.Split(l.Mode, ","), mode)) && test(l) && g.staticOn(&l.rc, l.P) {
			return true
		}
	}
	return false
}

// anyStaticOn is anyStatic for something being done with a card that is not on
// the battlefield, whose own abilities count when they work everywhere.
func (g *Game) anyStaticOn(mode string, p, id int, d *CardDef, test func(l *live) bool) bool {
	if g.anyStatic(mode, test) {
		return true
	}
	for _, x := range d.Statics {
		if x.Mode == mode && zoneIn(x.P["EffectZone"], StackZone) {
			l := &live{x, rctx{src: g.ref(id), you: p, def: d}, 0, id}
			if test(l) && g.staticOn(&l.rc, x.P) {
				return true
			}
		}
	}
	return false
}

func (g *Game) restricted(mode string, id int) bool {
	return g.anyStatic(mode, func(l *live) bool {
		return (l.P.has("ValidCard") || l.P.has("ValidCreature") || l.src == id || mode == "IgnoreLegendRule") && // which Mirror Gallery lifts for all
			g.about(l, "ValidCard", g.ref(id)) && g.about(l, "ValidCreature", g.ref(id)) && (!l.P.has("ValidAttacked") || g.anyFoe(g.S.Active, func(q int) bool { return g.about(l, "ValidAttacked", PlayerRef(q)) })) && !l.P.has("Target") && !l.P.has("UnlessDefender") && !l.P.has("ForCost")
	})
}

// unsac reports whether a permanent can't be sacrificed, to pay a cost or by what
// resolves now.
func (g *Game) unsac(id int, cost bool) bool {
	return g.restricted("CantSacrifice", id) || g.kept("CantSacrifice", id, cost)
}

// kept reads what keeps a permanent from being sacrificed or exiled only by
// certain spells and abilities, or only for costs or only by effects.
func (g *Game) kept(mode string, id int, cost bool) bool {
	return g.anyStatic(mode, func(l *live) bool {
		if !l.P.has("ForCost") || l.P.is("ForCost") != cost || !g.about(l, "ValidCard", g.ref(id)) {
			return false
		}
		if cost { // of a spell or an activated ability, not one that something asks for as it resolves
			return g.owed == nil
		}
		return g.now != nil && g.actOK(l.P.or("ValidCause", "SpellAbility"), g.asAct(g.now), &l.rc)
	})
}

// eachStatic visits every working static ability of a mode.
func (g *Game) eachStatic(mode string, f func(l *live)) {
	g.anyStatic(mode, func(l *live) bool {
		if g.staticOn(&l.rc, l.P) {
			x := *l // the list may be rebuilt while f runs
			f(&x)
		}
		return false
	})
}

func (g *Game) eachStaticOn(mode string, p, id int, d *CardDef, f func(l *live)) {
	g.anyStaticOn(mode, p, id, d, func(l *live) bool {
		if g.staticOn(&l.rc, l.P) {
			x := *l
			f(&x)
		}
		return false
	})
}

func (g *Game) handLimit(p int) int {
	n, more := 7, 0
	g.anyStatic("Continuous", func(l *live) bool {
		if v, ok := l.P["SetMaxHandSize"]; ok && g.about(l, "Affected", PlayerRef(p)) && g.staticOn(&l.rc, l.P) {
			n = 1000
			if v != "Unlimited" {
				n = g.amount(&l.rc, v)
			}
		}
		if v, ok := l.P["RaiseMaxHandSize"]; ok && g.about(l, "Affected", PlayerRef(p)) && g.staticOn(&l.rc, l.P) {
			more += g.amount(&l.rc, v)
		}
		return false
	})
	return max(0, n+more)
}

// landsLeft is how many more lands a player may play this turn.
func (g *Game) landsLeft(p int) int {
	n := g.S.Players[p].LandsLeft
	g.anyStatic("Continuous", func(l *live) bool {
		if v, ok := l.P["AdjustLandPlays"]; ok && g.about(l, "Affected", PlayerRef(p)) && g.staticOn(&l.rc, l.P) {
			if v == "Unlimited" {
				n += 1000
			} else {
				n += g.amount(&l.rc, v)
			}
		}
		return false
	})
	return n
}

// topShown reports who may look at the top card of a library: a bit for each player.
func (g *Game) topShown(owner int) (who int) {
	l := g.S.Players[owner].Library
	if len(l) == 0 {
		return 0
	}
	g.anyStatic("Continuous", func(x *live) bool {
		v, ok := x.P["MayLookAt"]
		if !ok && !x.P.is("MayPlay") || !zoneIn(x.P["AffectedZone"], Library) || !g.about(x, "Affected", g.ref(l[len(l)-1])) || !g.staticOn(&x.rc, x.P) {
			return false
		}
		if v == "Player" {
			who |= 1<<len(g.S.Players) - 1
		} else {
			who |= 1 << x.rc.you
		}
		return false
	})
	return
}

// handShown reports which cards in the hands of others player p may look at, as
// when somebody plays with their hand revealed or p may play cards from it.
func (g *Game) handShown(p int) (out []int) {
	g.anyStatic("Continuous", func(x *live) bool {
		v, ok := x.P["MayLookAt"]
		if !ok && !x.P.is("MayPlay") || x.P.is("MayPlayDontGrantZonePermissions") || !zoneIn(x.P["AffectedZone"], Hand) || v != "Player" && x.rc.you != p || !g.staticOn(&x.rc, x.P) {
			return false
		}
		for q := range g.S.Players {
			for _, id := range g.S.Players[q].Hand {
				if q != p && g.about(x, "Affected", g.ref(id)) {
					out = append(out, id)
				}
			}
		}
		return false
	})
	return
}

// seeker is who makes the choices while a player searches their own library: the
// player, unless an effect hands that to somebody else, who is then boss.
func (g *Game) seeker(p int) (who int, boss bool) {
	who = p
	g.eachStatic("Continuous", func(l *live) {
		if l.P.has("ControlOpponentsSearchingLibrary") && g.about(l, "Affected", PlayerRef(p)) {
			who, boss = l.rc.you, true
		}
	})
	return
}

const cantSearch = "CantSearchLibrary"

// ownSearch is that for what one's own spells and abilities would do.
const ownSearch = "Spells and abilities you control can't cause you to search your library."

// fewSearch has a player search only the top four cards.
const fewSearch = "LimitSearchLibrary"

// inReach reports whether a player who searches a library gets to see a card in it.
func (g *Game) inReach(p, id int) bool {
	l := g.S.Players[g.S.Cards[id].Owner].Library
	return slices.Index(l, id) >= len(l)-4 || !g.anyStatic("Continuous", func(l *live) bool {
		return l.P["AddKeyword"] == fewSearch && g.about(l, "Affected", PlayerRef(p))
	})
}

// searchless reports whether something keeps a player from searching libraries.
func (g *Game) searchless(p int) bool { return g.searchBan(p, cantSearch) }

// selfSearchless is for what the player's own spells and abilities would have them search.
func (g *Game) selfSearchless(p int) bool { return g.searchBan(p, ownSearch) }

func (g *Game) searchBan(p int, k string) bool {
	return g.anyStatic("Continuous", func(l *live) bool {
		return l.P["AddKeyword"] == k && g.about(l, "Affected", PlayerRef(p))
	})
}
