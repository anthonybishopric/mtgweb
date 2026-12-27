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
		"Continuous": `Affected:valid AffectedDefined:who AddPower,AddToughness,SetPower,SetToughness:num AddKeyword:kw RemoveKeyword:kwbits
			AddType:types AddColor,SetColor:colors RemoveCreatureTypes,RemoveCardTypes,RemoveLandTypes,RemoveAllAbilities,CharacteristicDefining
			AddAbility:subs AddTrigger:trigs AddStaticAbility:stats AddReplacementEffect:repls GainControl:You
			SetMaxHandSize:unlimited RaiseMaxHandSize:num AdjustLandPlays:unlimited MayPlay MayPlayWithoutManaCost MayLookAt:Player|You|True
			DeclaresBlockers:You TopCardOfLibraryIs:valid AddSVar:text`,
		"CantAttack":                           "ValidCard:valid Target:valid",
		"CantBlock":                            "ValidCard:valid",
		"CantAttack,CantBlock":                 "ValidCard:valid",
		"CantAttack,CantBlock,CantBeActivated": "ValidCard:valid ValidSA:Activated|Activated.!ManaAbility",
		"MustAttack":                           "ValidCreature:valid",
		"MustBlock":                            "ValidCreature:valid",
		"CantBlockBy":                          "ValidAttacker,ValidBlocker:valid",
		"MinMaxBlocker":                        "ValidCard:valid Min,Max:num",
		"CanAttackDefender":                    "ValidCard:valid",
		"CombatDamageToughness":                "ValidCard:valid",
		"CantBeActivated":                      "ValidCard,Activator:valid ValidSA:Activated|Activated.!ManaAbility",
		"CantTarget":                           "ValidTarget,ValidSource,Activator:valid",
		"CantBeCast":                           "ValidCard,Caster:valid Origin:zone NumLimitEachTurn:num OnlySorcerySpeed",
		"CastWithFlash":                        "ValidCard,Caster:valid ValidSA:Spell|Spell.Self",
		"CantPlayLand":                         "ValidCard,Player:valid",
		"ReduceCost":                           "ValidCard:valid Type:Spell Activator:valid Amount:num",
		"RaiseCost":                            "ValidCard:valid Type:Spell Activator:valid Amount:num",
		"CantGainLife":                         "ValidPlayer:valid",
		"CantRegenerate":                       "ValidCard:valid",
		"CantPreventDamage":                    "ValidSource:valid IsCombat",
		"IgnoreLegendRule":                     "ValidCard:valid",
		"CantPutCounter":                       "ValidCard,ValidPlayer:valid CounterType:counter",
		"CantSacrifice":                        "ValidCard:valid",
	} {
		staticModes[m] = parseSpec(p + common)
	}
}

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
	for i := range g.live {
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
		return (l.P.has("ValidCard") || l.P.has("ValidCreature") || l.src == id) &&
			g.about(l, "ValidCard", g.ref(id)) && g.about(l, "ValidCreature", g.ref(id)) && !l.P.has("Target")
	})
}

// playPermission reports whether a static ability lets p play a card from
// where it is, and whether for free.
func (g *Game) playPermission(p, id int) (may, free bool) {
	g.anyStatic("Continuous", func(l *live) bool {
		if !l.P.is("MayPlay") || l.rc.you != p || !zoneIn(l.P.or("AffectedZone", "Battlefield"), g.S.Cards[id].Zone) ||
			!g.about(l, "Affected", g.ref(id)) || !g.staticOn(&l.rc, l.P) {
			return false
		}
		if l.P.is("MayPlayWithoutManaCost") {
			free = true
		} else {
			may = true
		}
		return false
	})
	return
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
			who |= 3
		} else {
			who |= 1 << x.rc.you
		}
		return false
	})
	return
}
