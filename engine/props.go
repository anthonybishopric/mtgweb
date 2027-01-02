package engine

import (
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

// This file holds the rarer properties that filters ask about, and the tests
// for spells and abilities, which Forge writes as "Activated.Equip+YouCtrl".

type cardTest = func(g *Game, id int, rc *rctx) bool

// marks are the properties that are a designation on the card.
var marks = map[string]string{"IsRenowned": "renowned", "IsMonstrous": "monstrous", "IsSolved": "solved", "IsSuspected": "suspected", "IsPrepared": "prepared",
	"IsPlotted": "plotted", "IsForetold": "foretold", "IsHarnessed": "harnessed", "IsRingBearer": "ringbearer", "IsRingbearer": "ringbearer", "tributed": "tributed", "harnessed": "harnessed",
	"prepared": "readied"} // a spell cast from a prepared creature

func (f *Filter) moreProp(p string, card func(func(g *Game, c *Card, rc *rctx) bool) (func(*Game, int, *rctx) bool, error),
	castProp func(func(c *Cast) bool) (func(*Game, int, *rctx) bool, error), in func(string) (func(*Game, int, *rctx) bool, error)) cardTest {
	cd := func(x func(g *Game, c *Card, rc *rctx) bool) cardTest { t, _ := card(x); return t }
	cs := func(x func(c *Cast) bool) cardTest { t, _ := castProp(x); return t }
	if m := marks[p]; m != "" {
		return cd(func(_ *Game, c *Card, rc *rctx) bool {
			if rc.last && c.Last != nil {
				return slices.Contains(strings.Fields(c.Last.Mark), m)
			}
			return c.marked(m)
		})
	}
	if z, ok := strings.CutPrefix(p, "inRealZone"); ok && zoneNames[strings.TrimSpace(z)] != NoZone {
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Zone == zoneNames[strings.TrimSpace(z)] })
	}
	if who, ok := strings.CutPrefix(p, "NotDefined"); ok {
		if _, err := definedFunc(who); err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return !slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool { return r.K == "c" && r.I == id })
		}
	}
	if who, ok := strings.CutPrefix(p, "attacking "); ok {
		if _, err := definedFunc(who); err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			i := g.attackIndex(id)
			return i >= 0 && slices.Contains(g.defined(rc, who), g.S.Attacks[i].Target)
		}
	}
	if m, ok := strings.CutPrefix(p, "ChosenMode"); ok {
		return func(g *Game, _ int, rc *rctx) bool { return g.notes(rc.src).Vars["mode:"+m] > 0 }
	}
	switch p {
	case "AllColors":
		return func(g *Game, id int, rc *rctx) bool { return colorCount(g.look(id, rc).Colors) == 5 }
	case "numTypesGE2":
		return func(g *Game, id int, rc *rctx) bool {
			n := 0
			for _, t := range cardTypes {
				n += ternary(g.look(id, rc).Is(t), 1, 0)
			}
			return n >= 2
		}
	case "powerNOTbasePower":
		return func(g *Game, id int, rc *rctx) bool { c := g.look(id, rc); return c.P != c.BP }
	case "turnedFaceUpThisTurn":
		return func(g *Game, id int, _ *rctx) bool {
			return g.past("TurnFaceUp", func(e *Event) bool { return *e.Card == g.ref(id) }) > 0
		}
	case "yardGreatestPower": // among the creature cards in that graveyard
		return cd(func(g *Game, c *Card, _ *rctx) bool {
			return c.Zone == Graveyard && !slices.ContainsFunc(g.S.Players[c.Owner].Grave, func(x int) bool {
				return g.Chars(x).Is("Creature") && g.Chars(x).P > g.Chars(c.ID).P
			})
		})
	case "greatestRememberedCMC":
		return func(g *Game, id int, rc *rctx) bool {
			return g.isIn(rc, id, "Remembered") && !slices.ContainsFunc(g.defined(rc, "Remembered"), func(r Ref) bool { return r.K == "c" && g.CMC(r.I) > g.CMC(id) })
		}
	case "EnchantedPlayerOwn":
		return cd(func(g *Game, c *Card, rc *rctx) bool {
			return slices.Contains(g.defined(rc, "Enchanted"), PlayerRef(c.Owner))
		})
	case "EnteredUnder You":
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("ChangesZone", func(e *Event) bool { return e.To == Battlefield && *e.Card == g.ref(id) && e.Player == rc.you }) > 0
		}
	case "DefendingPlayerCtrl":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) != g.S.Active }
	case "OppProtect": // a battle that you attack
		return func(g *Game, id int, rc *rctx) bool {
			return g.look(id, rc).Is("Battle") && g.lookCtrl(id, rc) == rc.you
		}
	case "activated": // a planeswalker, this turn
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Used["loyalty"] > 0 })
	case "blockingAlone":
		return func(g *Game, id int, rc *rctx) bool {
			all := map[Ref]bool{}
			for _, l := range [][]Attack{g.S.Attacks, g.S.Fell} {
				for _, a := range l {
					for _, b := range a.Blockers {
						all[b] = true
					}
				}
			}
			return len(all) == 1 && all[g.was(id)]
		}
	case "blockingEquipped":
		return func(g *Game, id int, rc *rctx) bool {
			a := g.attachedTo(rc.src)
			return a != nil && slices.Contains(g.facing(id), *a)
		}
	case "madness":
		return cs(func(c *Cast) bool { return c.How == "Madness" })
	case "Time Lord":
		return typeTest("Lord")
	case "powerGTbasePower":
		return func(g *Game, id int, rc *rctx) bool { c := g.look(id, rc); return c.P > c.BP }
	case "cmcEven", "cmcOdd":
		return func(g *Game, id int, _ *rctx) bool { return (g.CMC(id)%2 == 0) == (p == "cmcEven") }
	case "powerEven", "powerOdd":
		return func(g *Game, id int, rc *rctx) bool { return (g.look(id, rc).P%2 == 0) == (p == "powerEven") }
	case "ProtectedBy You": // a battle that you have an opponent attack
		return func(g *Game, id int, rc *rctx) bool {
			return g.look(id, rc).Is("Battle") && g.lookCtrl(id, rc) != rc.you
		}
	case "milledThisTurn":
		return func(g *Game, id int, _ *rctx) bool {
			return g.past("MilledOnce", func(e *Event) bool { return slices.Contains(e.Cards, g.ref(id)) }) > 0
		}
	case "greatestPowerControlledByCardController":
		return func(g *Game, id int, rc *rctx) bool {
			n, who := g.look(id, rc).P, g.lookCtrl(id, rc)
			return !slices.ContainsFunc(g.S.Field, func(x int) bool {
				return x != id && g.S.Cards[x].Ctrl == who && g.Chars(x).Is("Creature") && g.Chars(x).P > n
			})
		}
	case "cmcM20", "cmcM21": // even or odd
		return func(g *Game, id int, _ *rctx) bool { return g.CMC(id)%2 == int(p[5]-'0') }
	case "Worthy":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.look(id, rc)
			return c.Is("Legendary") && !c.Is("Villain") && c.Colors&(White|Red) != 0
		}
	case "CanBeSacrificedBy":
		return func(g *Game, id int, _ *rctx) bool { return !g.unsac(id, false) }
	case "IsCommander":
		return func(g *Game, id int, _ *rctx) bool { return g.commander(id) != nil }
	case "CanBeCommander":
		return func(g *Game, id int, _ *rctx) bool { return g.def(id).CanLead() == 1 }
	case "stickered", "BorderColorSilver":
		return func(*Game, int, *rctx) bool { return false }
	case "notTributed":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return !c.marked("tributed") })
	case "IsSaddled":
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Has(Saddled) }
	case "IsGoaded":
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Has(Goaded) }
	case "modified":
		return func(g *Game, id int, rc *rctx) bool {
			c := &g.S.Cards[id]
			has := c.Counters
			if rc.last && c.Last != nil {
				has = c.Last.Counters
			}
			return len(has) > 0 || slices.ContainsFunc(g.worn(id, rc), func(x int) bool {
				return g.look(x, rc).Is("Equipment") || g.look(x, rc).Is("Aura") && g.lookCtrl(x, rc) == g.lookCtrl(id, rc)
			})
		}
	case "PromisedGift":
		return cs(func(c *Cast) bool { return c.times("Gift") > 0 })
	case "FullyUnlocked":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.marked("door1") && c.marked("door2") })
	case "powerLTtoughness", "powerGTtoughness", "toughnessGTpower":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.look(id, rc)
			return ternary(p == "powerGTtoughness", c.P > c.T, c.P < c.T)
		}
	case "ManaCost0", "ManaCost1": // that very cost: neither {X} nor {W}, nor none at all
		n := int(p[len(p)-1] - '0')
		return func(g *Game, id int, _ *rctx) bool {
			c := g.def(id).Cost
			return !c.None && c.Generic == n && c.X == 0 && len(c.Pips)+len(c.Two) == 0
		}
	case "cmcChosenEvenOdd":
		return func(g *Game, id int, rc *rctx) bool {
			return g.CMC(id)%2 == ternary(g.notes(rc.src).Name == "Odd", 1, 0)
		}
	case "NoAbilities":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.look(id, rc)
			return c.NoAbil || c.KW == 0 && len(c.Extra) == 0 && len(g.Abils(c)) == 0 && len(g.triggers(c)) == 0
		}
	case "blockedByRemembered", "isBlockedByRemembered":
		return func(g *Game, id int, rc *rctx) bool {
			i := g.attackIndex(id)
			return slices.ContainsFunc(g.defined(rc, "Remembered"), func(r Ref) bool {
				if r.K != "c" {
					return false
				}
				if b := g.blocking(r.I); i >= 0 && b >= 0 {
					return b == i
				}
				// one of them has left combat since
				return g.past("Blocks", func(e *Event) bool { return e.Card.I == r.I && e.Target.I == id }) > 0
			})
		}
	case "blockedRemembered":
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.defined(rc, "Remembered"), func(r Ref) bool {
				if r.K != "c" {
					return false
				}
				return g.past("Blocks", func(e *Event) bool { return e.Card.I == id && e.Target.I == r.I }) > 0
			})
		}
	case "DrawnThisTurn":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Did&WasDrawn != 0 })
	case "LastDrawn": // the last card its owner drew this turn, still where it went
		return func(g *Game, id int, _ *rctx) bool {
			last := Ref{}
			g.past("Drawn", func(e *Event) bool {
				if e.Player == g.S.Cards[id].Owner {
					last = *e.Card
				}
				return false
			})
			return last == g.ref(id)
		}
	case "notExertedThisTurn":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Did&DidExert == 0 })
	case "OwnerDoesntControl":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Owner != c.Ctrl })
	case "canBeTurnedFaceUp": // but for an instant that was manifested
		return cd(func(g *Game, c *Card, _ *rctx) bool {
			d := g.DB.Get(c.Def)
			return !d.Is("Instant") && !d.Is("Sorcery")
		})
	case "canReceiveCounters P1P1":
		return cd(func(g *Game, c *Card, _ *rctx) bool {
			return !g.anyStatic("CantPutCounter", func(l *live) bool {
				return l.P.has("ValidCard") && g.about(l, "ValidCard", g.ref(c.ID)) && l.P.or("CounterType", "P1P1") == "P1P1"
			})
		})
	case "ManaCostPartialBlue":
		return cd(func(g *Game, c *Card, _ *rctx) bool {
			return slices.ContainsFunc(g.def(c.ID).Cost.Pips, func(x uint8) bool { return x&2 != 0 })
		})
	case "FoughtThisTurn":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Did&Fought != 0 })
	case "NameNotEnchantingEnchantedPlayer":
		return func(g *Game, id int, rc *rctx) bool {
			for _, p := range g.defined(rc, "Enchanted") {
				for _, x := range g.S.Field {
					if a := g.S.Cards[x].Att; a != nil && *a == p && g.Chars(x).Is("Curse") && g.name(x) == g.name(id) {
						return false
					}
				}
			}
			return true
		}
	case "ControllerControlsMoreLand": // than you
		return func(g *Game, id int, rc *rctx) bool {
			lands := func(p int) int { return g.countValid(&rctx{you: p}, "Land.YouCtrl", Battlefield) }
			return lands(g.lookCtrl(id, rc)) > lands(rc.you)
		}
	case "attackingYouOrYourPW", "attackingYouOrYourPWLKI":
		return func(g *Game, id int, rc *rctx) bool {
			mine := func(r Ref) bool {
				return r == PlayerRef(rc.you) || r.K == "c" && g.ctrlLast(r) == rc.you && g.charsLast(r).Is("Planeswalker")
			}
			if i := g.attackIndex(id); i >= 0 {
				return mine(g.S.Attacks[i].Target)
			}
			if rc.it == nil || rc.it.Trig == nil || !strings.HasSuffix(p, "LKI") || !slices.ContainsFunc(rc.it.Trig.Cards, func(r Ref) bool { return r.I == id }) {
				return false
			}
			at := false // what it attacked before it left combat
			g.past("Attacks", func(e *Event) bool {
				if e.Card.I == id && e.Seq < rc.it.Trig.Seq {
					at = mine(*e.Target)
				}
				return false
			})
			return at
		}
	case "blockedBySourceLKI":
		now, _ := f.compileProp("blockedBySource")
		return func(g *Game, id int, rc *rctx) bool {
			return now(g, id, rc) || g.lastOf(rc.src) != nil && g.attackIndex(id) >= 0 && g.past("Blocks", func(e *Event) bool { return e.Card.I == rc.src.I && *e.Target == g.ref(id) }) > 0
		}
	case "greatestCMC_Artifact", "greatestCMC_Creature":
		return extreme("greatestCMC", p[len("greatestCMC_"):], nil)
	case "wasCast":
		return cs(func(c *Cast) bool { return c.From != NoZone })
	case "ThisTurnCast":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.lookCast(id, rc)
			return c != nil && c.From != NoZone && g.past("SpellCast", func(e *Event) bool { return e.Card.I == id }) > 0
		}
	case "wasCastByYou":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.lookCast(id, rc)
			return c != nil && c.From != NoZone && c.By == rc.you
		}
	case "newThisUpkeep":
		return cd(func(g *Game, c *Card, _ *rctx) bool { return c.Since >= g.S.Players[c.Ctrl].Prev })
	case "WithDifferentNames": // see CostPart.apart
		return func(*Game, int, *rctx) bool { return true }
	case "suspended":
		return cd(func(g *Game, c *Card, _ *rctx) bool {
			_, ok := g.kwArg(c.ID, g.def(c.ID), "Suspend")
			return ok && c.Zone == Exile && c.Counters["TIME"] > 0
		})
	case "Paired":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Pair != nil })
	case "PairedWith":
		return cd(func(g *Game, c *Card, rc *rctx) bool { return c.Pair != nil && c.Pair.I == rc.src.I })
	case "sick":
		return func(g *Game, id int, rc *rctx) bool { return g.S.Cards[id].Sick && !g.Chars(id).Has(Haste) }
	case "firstTurnControlled":
		return cd(func(g *Game, c *Card, _ *rctx) bool { return c.Since == g.S.Turn })
	case "IsTriggerRemembered":
		t, _ := in("DelayTriggerRemembered")
		return t
	case "ChosenCtrl", "EnchantedPlayerCtrl", "EnchantedPlayerCtr", "EnchantedControllerCtrl", "ActivePlayerCtrl", "TargetedControllerCtrl":
		who := map[string]string{"ChosenCtrl": "ChosenPlayer", "EnchantedPlayerCtrl": "Enchanted", "EnchantedPlayerCtr": "Enchanted", "EnchantedControllerCtrl": "EnchantedController", "TargetedControllerCtrl": "TargetedController"}[p]
		return func(g *Game, id int, rc *rctx) bool {
			x := PlayerRef(g.lookCtrl(id, rc))
			return who == "" && x.I == g.S.Active || who != "" && slices.Contains(g.defined(rc, who), x)
		}
	case "blockingTriggeredAttacker":
		return func(g *Game, id int, rc *rctx) bool {
			by := g.defined(rc, "TriggeredAttacker")
			return slices.ContainsFunc(g.facing(id), func(r Ref) bool { return slices.Contains(by, r) })
		}
	case "blockedThisCombat":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Did&DidBlock != 0 })
	case "hasXCost":
		return func(g *Game, id int, _ *rctx) bool { return g.def(id).Cost.X > 0 }
	case "escaped", "prowled", "sneaked", "foretold", "disturbed", "flashbacked", "evoked", "dashed", "webSlinged":
		how := map[string]string{"escaped": "Escape", "prowled": "Prowl", "sneaked": "Sneak", "foretold": "Foretell", "disturbed": "Disturb", "flashbacked": "Flashback", "evoked": "Evoke", "dashed": "Dash", "webSlinged": "Web-slinging"}[p]
		return cs(func(c *Cast) bool { return c.How == how })
	case "bargained", "Teamwork":
		return cs(func(c *Cast) bool { return c.times(ternary(p == "Teamwork", "Teamwork", "Bargain")) > 0 })
	case "greatestPower", "leastPower", "greatestToughness", "leastToughness", "greatestCMC":
		return extreme(p, "Creature", nil)
	case "faceDown", "faceUp":
		return func(g *Game, id int, rc *rctx) bool {
			down := g.S.Cards[id].Down
			if l := g.S.Cards[id].Last; rc != nil && rc.last && l != nil {
				down = l.Down
			}
			return (down != 0) == (p == "faceDown")
		}
	case "phasedOutPermanent":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Zone == Phased })
	case "CanTransform":
		return func(g *Game, id int, _ *rctx) bool {
			c := &g.S.Cards[id]
			d := g.DB.Get(c.Def)
			return c.Down == 0 && d.Alt != nil && d.turns()
		}
	case "canBeBeamedUp": // to cast the source
		return func(g *Game, id int, rc *rctx) bool {
			return !g.anyStatic("CantBeBeamedUp", func(l *live) bool {
				if l.P.has("ValidSA") { // only by what gives the spell this ability
					if _, printed := g.def(rc.src.I).kwArg("Beam me up"); printed {
						return false
					}
				}
				return g.about(l, "ValidCard", g.ref(id))
			})
		}
	case "inRealZoneBattlefield":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Zone == Battlefield })
	case "hasABasicLandType":
		return func(g *Game, id int, rc *rctx) bool { return slices.ContainsFunc(basicTypes, g.look(id, rc).Is) }
	case "Party":
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc([]string{"Cleric", "Rogue", "Warrior", "Wizard"}, g.look(id, rc).Is)
		}
	case "spectacle":
		return cs(func(c *Cast) bool { return c.How == "Spectacle" })
	case "Outlaw":
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc([]string{"Assassin", "Mercenary", "Pirate", "Rogue", "Warlock"}, g.look(id, rc).Is)
		}
	case "hasNonManaActivatedAbility":
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.Abils(g.look(id, rc)), func(a *Ability) bool { return !isMana(a) })
		}
	case "equipping":
		return func(g *Game, id int, rc *rctx) bool {
			a := g.S.Cards[id].Att
			return a != nil && a.K == "c" && g.look(id, rc).Is("Equipment")
		}
	case "canProduceMana", "hasManaAbility":
		return func(g *Game, id int, rc *rctx) bool { return slices.ContainsFunc(g.Abils(g.look(id, rc)), isMana) }
	case "dealtDamageThisTurn", "dealtDamagetoAny", "dealtDamageToAny":
		return func(g *Game, id int, _ *rctx) bool {
			return g.past("DamageDone", func(e *Event) bool { return e.Source.I == id }) > 0
		}
	case "dealtDamageToYouThisTurn", "dealtDamageToOppThisTurn", "dealtCombatDamageToYouThisTurn", "dealtDamagetoYouThisTurn", "dealtCombatDamageToOppThisTurn":
		return func(g *Game, id int, rc *rctx) bool {
			opp := strings.Contains(p, "Opp")
			return g.past("DamageDone", func(e *Event) bool {
				return e.Source.I == id && e.Target.K == "p" && (e.Target.I != rc.you) == opp && (e.Combat || !strings.Contains(p, "Combat"))
			}) > 0
		}
	case "dealtCombatDamagetoAny": // ever since it came
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Struck })
	case "attackedLastTurn":
		return cd(func(g *Game, c *Card, _ *rctx) bool { return c.Hit != 0 && c.Hit == g.S.Players[c.Ctrl].Prev })
	case "attackingAlone":
		return func(g *Game, id int, _ *rctx) bool {
			all := map[Ref]bool{}
			for _, a := range g.S.Attacks {
				all[a.Card] = true
			}
			for _, a := range g.S.Fell {
				all[a.Card] = true
			}
			return len(all) == 1 && all[g.was(id)]
		}
	case "notAttackingAlone":
		return func(g *Game, id int, _ *rctx) bool { return len(g.S.Attacks) > 1 && g.attackIndex(id) >= 0 }
	case "NotDefinedTargeted":
		return func(g *Game, id int, rc *rctx) bool { return !g.isIn(rc, id, "Targeted") }
	case "TopGraveyard", "TopGraveyardCreature":
		return cd(func(g *Game, c *Card, rc *rctx) bool {
			l := g.S.Players[c.Owner].Grave
			for i := len(l) - 1; i >= 0; i-- {
				if p == "TopGraveyard" || g.def(l[i]).Is("Creature") {
					return l[i] == c.ID
				}
			}
			return false
		})
	case "BottomLibrary":
		return cd(func(g *Game, c *Card, _ *rctx) bool {
			l := g.S.Players[c.Owner].Library
			return len(l) > 0 && l[0] == c.ID
		})
	case "CanEnchantSource":
		return func(g *Game, id int, rc *rctx) bool {
			f := g.def(id).enchants()
			on := g.became(rc.src, Battlefield) // its own ability may just have put it there
			return f != "" && on.K == "c" && g.onField(on) && getFilter(f).card(g, on.I, &rctx{src: g.ref(id), you: g.S.Cards[id].Owner}) && !g.protected(on.I, g.ref(id), false)
		}
	case "equalPT":
		return func(g *Game, id int, rc *rctx) bool { c := g.look(id, rc); return c.P == c.T }
	case "countersReceivedThisTurn_GE1_P1P1_You":
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("CounterAddedOnce", func(e *Event) bool {
				return e.Text == "P1P1" && *e.Card == g.ref(id) && *e.Source == PlayerRef(rc.you)
			}) > 0
		}
	case "CanEnchantEquippedBy": // what the source is attached to; for equipment, whether it could be on it
		return func(g *Game, id int, rc *rctx) bool {
			a := g.attachedTo(rc.src)
			if a == nil || a.K != "c" || !g.onField(*a) || g.protected(a.I, g.ref(id), false) {
				return false
			}
			f := g.def(id).enchants()
			if g.def(id).Is("Equipment") {
				f = "Creature"
			}
			return f != "" && getFilter(f).card(g, a.I, &rctx{src: g.ref(id), you: g.S.Cards[id].Owner})
		}
	case "CanEnchantRemembered":
		return func(g *Game, id int, rc *rctx) bool {
			f := g.def(id).enchants()
			return f != "" && slices.ContainsFunc(g.defined(rc, "Remembered"), func(r Ref) bool {
				return r.K == "c" && g.onField(r) && getFilter(f).card(g, r.I, &rctx{src: g.ref(id), you: g.S.Cards[id].Owner}) && !g.protected(r.I, g.ref(id), false)
			})
		}
	case "CanEnchantTargeted":
		return nil
	case "CrewedThisTurn":
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("Crewed", func(e *Event) bool {
				return e.Card.I == rc.src.I && slices.ContainsFunc(e.Cards, func(r Ref) bool { return r.I == id })
			}) > 0
		}
	case "SaddledThisTurn":
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("Saddled", func(e *Event) bool {
				return e.Card.I == rc.src.I && slices.ContainsFunc(e.Cards, func(r Ref) bool { return r.I == id })
			}) > 0
		}
	case "DiscardedThisTurn":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Did&WasDiscarded != 0 })
	case "DoubleFaced", "AdventureCard", "SplitCard", "FlipCard":
		return func(g *Game, id int, _ *rctx) bool {
			m := g.DB.Get(g.S.Cards[id].Def).AltMode
			switch p {
			case "DoubleFaced":
				return m == "DoubleFaced" || m == "Modal"
			case "AdventureCard":
				return m == "Adventure"
			}
			return m == strings.TrimSuffix(p, "Card")
		}
	case "Transformed":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Side == 1 })
	case "IsNotChosenType":
		return func(g *Game, id int, rc *rctx) bool { return !g.look(id, rc).Is(g.notes(rc.src).Type) }
	case "ExiledWithSourceLKI":
		return cd(func(g *Game, c *Card, rc *rctx) bool {
			n := g.notes(rc.src)
			return slices.ContainsFunc(n.With, func(r Ref) bool { return r.I == c.ID })
		})
	case "tokenCreated":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Token })
	case "Damaged":
		return cd(func(_ *Game, c *Card, _ *rctx) bool { return c.Dmg > 0 })
	case "ColorsYouCtrl": // it is of a color that a permanent of this player's has
		t, _ := f.compileProp("SharesColorWith Valid Permanent.YouCtrl")
		return t
	case "HasDevoured":
		return func(g *Game, id int, rc *rctx) bool { return g.notes(g.ref(id)).Vars["devoured"] > 0 }
	case "attackingBattle":
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.S.Attacks, func(a Attack) bool { return a.Card.I == id && a.Target.K == "c" && g.Chars(a.Target.I).Is("Battle") })
		}
	case "wasDealtExcessDamageThisTurn":
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("ExcessDamage", func(e *Event) bool { return e.Target.I == id }) > 0
		}
	case "CastSaSource":
		return cd(func(_ *Game, c *Card, rc *rctx) bool { return c.ID == rc.src.I })
	case "NotDefinedOriginalHost":
		return cd(func(_ *Game, c *Card, rc *rctx) bool { return c.ID != rc.src.I })
	case "TargetedBy":
		return nil
	case "activeController":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) == g.S.Active }
	}
	if k, ok := strings.CutPrefix(p, "CastSa "); ok {
		if !getAct(k).ok {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			c := g.lookCast(id, rc)
			return c != nil && g.actOK(k, act{id: id, d: g.def(id), kind: "Spell", by: c.By, it: &Item{Kind: "spell", Src: g.ref(id), Cast: c, Def: g.defKey(id)}}, rc)
		}
	}
	if c, ok := strings.CutSuffix(p, "Source"); ok && colorNames[strings.ToLower(c)] != 0 {
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Colors&colorNames[strings.ToLower(c)] != 0 }
	}
	if r, ok := strings.CutPrefix(p, "wasCastFrom"); ok {
		r, you := strings.CutSuffix(r, "ByYou")
		r = strings.TrimPrefix(strings.TrimPrefix(r, "Their"), "Your")
		own := strings.HasPrefix(p, "wasCastFromYour")
		z := zoneNames[r]
		if z == NoZone {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			c := g.lookCast(id, rc)
			return c != nil && c.From == z && (!you && !own || c.By == rc.you) && (!own || g.S.Cards[id].Owner == rc.you)
		}
	}
	if what, ok := strings.CutPrefix(p, "blockingValid "); ok { // it blocks something like that
		fl := getFilter(what)
		if fl.err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.facing(id), func(r Ref) bool { return g.refMatches(fl, r, rc) })
		}
	}
	if what, ok := strings.CutPrefix(p, "AttachedByValid "); ok { // something like that is attached to it
		fl := getFilter(what)
		if fl.err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.S.Field, func(x int) bool {
				a := g.S.Cards[x].Att
				return a != nil && a.K == "c" && a.I == id && fl.card(g, x, rc)
			})
		}
	}
	if w, ok := strings.CutPrefix(p, "dealtCombatDamageThisTurn "); ok { // to such a creature or player
		if getFilter(w).err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("DamageDone", func(e *Event) bool { return e.Source.I == id && e.Combat && g.refFits(w, e.Target, rc) }) > 0
		}
	}
	if w, ok := strings.CutPrefix(p, "hasAbility "); ok {
		if !getAct(w).ok {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.Abils(g.look(id, rc)), func(a *Ability) bool {
				return g.actOK(w, act{id: id, d: a.Def, a: a, kind: "Activated", by: g.lookCtrl(id, rc)}, rc)
			})
		}
	}
	if w, ok := strings.CutPrefix(p, "SharesColorWithOther "); ok { // another one than itself
		if _, err := definedFunc(w); err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.defined(rc, w), func(r Ref) bool {
				return r.K == "c" && r.I != id && g.charsLast(r).Colors&g.look(id, rc).Colors != 0
			})
		}
	}
	if who, ok := strings.CutPrefix(p, "doesNotShareNameWith "); ok {
		t, err := f.compileProp("sharesNameWith " + who)
		if err != nil && getFilter(who).err == nil { // or cards of a kind
			t, err = f.compileProp("sharesNameWith Valid " + who)
		}
		if err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool { return !t(g, id, rc) }
	}
	if n, ok := strings.CutPrefix(p, "numColorsEQ"); ok {
		if k, err := strconv.Atoi(n); err == nil {
			return func(g *Game, id int, rc *rctx) bool { return bits.OnesCount8(g.look(id, rc).Colors&31) == k }
		}
	}
	// "blocked" is that it blocked such a creature, and "blockedBy" that one blocked it.
	for w, by := range map[string]bool{"blockedValidThisTurn ": false, "blockedByValidThisTurn ": true} {
		if what, ok := strings.CutPrefix(p, w); ok {
			fl := getFilter(what)
			if fl.err != nil {
				return nil
			}
			f.uses = append(f.uses, fl.uses...)
			return func(g *Game, id int, rc *rctx) bool {
				return g.past("Blocks", func(e *Event) bool {
					me, it := *e.Card, *e.Target
					if by {
						me, it = it, me
					}
					if me.I != id {
						return false
					}
					x := *rc
					x.last = !g.onField(it)
					return fl.card(g, it.I, &x)
				}) > 0
			}
		}
	}
	if what, ok := strings.CutPrefix(p, "DamagedBy"); ok && what != "" && what[0] != ' ' { // any of several kinds of sources
		fl := getFilter(strings.NewReplacer("Spell.YouCtrl", "Instant.YouCtrl,Sorcery.YouCtrl", ";", ",").Replace(what))
		if fl.err != nil {
			return nil
		}
		f.uses = append(f.uses, fl.uses...)
		return func(g *Game, id int, rc *rctx) bool {
			return g.past("DamageDone", func(e *Event) bool {
				if e.Target.K != "c" || e.Target.I != id || e.Source == nil || e.Source.K != "c" {
					return false
				}
				x := *rc
				x.last = g.lastOf(*e.Source) != nil
				return fl.card(g, e.Source.I, &x)
			}) > 0
		}
	}
	if w, ok := strings.CutPrefix(p, "EquippedByValid "); ok {
		fl := getFilter(w)
		if fl.err != nil {
			return nil
		}
		f.uses = append(f.uses, fl.uses...)
		return func(g *Game, id int, rc *rctx) bool {
			at := g.ref(id)
			if rc.last && g.S.Cards[id].Last != nil {
				at = at.before()
			}
			return slices.ContainsFunc(g.S.Field, func(x int) bool {
				c := &g.S.Cards[x]
				return c.Att != nil && *c.Att == at && g.Chars(x).Is("Equipment") && fl.card(g, x, rc)
			})
		}
	}
	if w, ok := strings.CutPrefix(strings.Replace(p, "IsTargeting Player", "IsTargeting Valid Player", 1), "IsTargeting Valid "); ok { // of a spell
		w = strings.ReplaceAll(w, "~", "+")
		if getFilter(w).err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.S.Stack, func(it Item) bool {
				return it.Src == g.ref(id) && slices.ContainsFunc(it.Parts, func(x Part) bool {
					return slices.ContainsFunc(x.Targets, func(r Ref) bool { return r.K != "s" && g.refFits(w, &r, rc) })
				})
			})
		}
	}
	if who, ok := strings.CutPrefix(p, "sharesAllCardTypesWithOther "); ok { // the same ones exactly
		if _, err := definedFunc(who); err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			a := g.look(id, rc)
			return slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool {
				return r.K == "c" && r.I != id && !slices.ContainsFunc(cardTypes, func(t string) bool { return a.Is(t) != g.charsLast(r).Is(t) })
			})
		}
	}
	if who, ok := strings.CutPrefix(p, "sharesCreatureTypeWithAll "); ok {
		t, err := f.compileProp("sharesCreatureTypeWith Remembered")
		if _, bad := definedFunc(who); bad != nil || err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			for _, r := range g.defined(rc, who) {
				x := *rc
				x.it = &Item{Own: []Ref{r}}
				if !t(g, id, &x) {
					return false
				}
			}
			return true
		}
	}
	for _, w := range []string{"DamagedBy", "sharesCreatureTypeWith", "sharesNameWith", "sharesColorWith", "SharesColorWith", "sharesCardTypeWith", "sharesCMCWith", "SharesCMCWith", "sharesPermanentTypeWith", "AttachedTo", "EnchantedBy", "EquippedBy", "sharesOwnerWith", "sharesControllerWith"} {
		who, ok := strings.CutPrefix(p, w)
		if !ok || who != "" && who[0] != ' ' {
			continue
		}
		if who = strings.TrimSpace(who); who == "" {
			who = "Self"
		}
		switch who {
		case "YourGraveyard":
			who = "ValidGraveyard Card.YouOwn"
		case "OtherYourBattlefield": // other than the card in question
			if t, err := f.compileProp(w + " Valid Permanent.YouCtrl"); err == nil && w == "sharesNameWith" {
				return func(g *Game, id int, rc *rctx) bool {
					return t(g, id, rc) && slices.ContainsFunc(g.S.Field, func(x int) bool { return x != id && g.S.Cards[x].Ctrl == rc.you && g.name(x) == g.name(id) })
				}
			}
			return nil
		case "AnotherThatYouControl":
			who = "Valid Permanent.YouCtrl"
		}
		if w == "AttachedTo" || w == "EnchantedBy" || w == "EquippedBy" {
			fl := getFilter(who)
			if _, err := definedFunc(who); err == nil && fl.err != nil || who == "Targeted" || who == "Remembered" || strings.HasPrefix(who, "Triggered") {
				if w != "AttachedTo" {
					return nil
				}
				return func(g *Game, id int, rc *rctx) bool {
					a := g.attachedTo(ternary(rc.last && g.S.Cards[id].Last != nil, g.ref(id).before(), g.ref(id)))
					return a != nil && slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool { return r.K == a.K && r.I == a.I })
				}
			}
			if fl.err != nil {
				return nil
			}
			f.uses = append(f.uses, fl.uses...)
			if w == "AttachedTo" {
				return func(g *Game, id int, rc *rctx) bool {
					a := g.S.Cards[id].Att
					if l := g.S.Cards[id].Last; rc.last && l != nil {
						a = l.Att
					}
					return a != nil && (a.K == "c" && fl.card(g, a.I, rc) || a.K == "p" && fl.player(g, a.I, rc))
				}
			}
			return func(g *Game, id int, rc *rctx) bool {
				return slices.ContainsFunc(g.S.Field, func(x int) bool {
					a := g.S.Cards[x].Att
					return a != nil && a.K == "c" && a.I == id && fl.card(g, x, rc)
				})
			}
		}
		if _, err := definedFunc(who); err != nil {
			return nil
		}
		return func(g *Game, id int, rc *rctx) bool {
			for _, r := range g.defined(rc, who) {
				if r = g.asCard(r); r.K != "c" {
					continue
				}
				a, b := g.look(id, rc), g.charsLast(r)
				share := func(ok func(t string) bool) bool {
					return slices.ContainsFunc(a.Types, func(t string) bool { return ok(t) && b.Is(t) })
				}
				switch w {
				case "DamagedBy":
					if g.past("DamageDone", func(e *Event) bool { return e.Source.I == r.I && e.Target.K == "c" && e.Target.I == id }) > 0 {
						return true
					}
				case "sharesCreatureTypeWith":
					if share(creatureType) || a.Has(Changeling) && slices.ContainsFunc(b.Types, creatureType) || a.Has(Changeling) && b.Has(Changeling) || b.Has(Changeling) && slices.ContainsFunc(a.Types, creatureType) {
						return true
					}
				case "sharesNameWith":
					if g.name(id) == g.name(r.I) {
						return true
					}
				case "sharesColorWith", "SharesColorWith":
					if a.Colors&b.Colors != 0 {
						return true
					}
				case "sharesCardTypeWith", "sharesPermanentTypeWith":
					if share(func(t string) bool { return slices.Contains(cardTypes, t) }) {
						return true
					}
				case "sharesCMCWith", "SharesCMCWith":
					if g.CMC(id) == g.CMC(r.I) {
						return true
					}
				case "sharesOwnerWith":
					if g.S.Cards[id].Owner == g.S.Cards[r.I].Owner {
						return true
					}
				case "sharesControllerWith":
					if g.lookCtrl(id, rc) == g.ctrlLast(r) {
						return true
					}
				}
			}
			return false
		}
	}
	if r, ok := strings.CutPrefix(p, "totalPT_"); ok && len(r) > 2 {
		f.use(r[2:])
		return func(g *Game, id int, rc *rctx) bool { c := g.look(id, rc); return compare(g, rc, c.P+c.T, r) }
	}
	if k, who, ok := strings.Cut(p, "ControlledBy"); ok && (strings.HasPrefix(k, "greatest") || strings.HasPrefix(k, "least")) {
		who = map[string]string{"You": "You", "Opponent": "Opponent", "Remembered": "Remembered", "Targeted": "Targeted", "TriggeredDefendingPlayer": "TriggeredDefendingPlayer"}[who]
		if who == "" {
			return nil
		}
		return extreme(k, "Creature", func(g *Game, rc *rctx, id int) bool {
			return slices.ContainsFunc(g.playersOf(rc, g.defined(rc, who), false), func(r Ref) bool { return r.I == g.S.Cards[id].Ctrl })
		})
	}
	if strings.HasPrefix(p, "Triggered") || p == "ReplacedCard" {
		if t, err := in(p); err == nil {
			if _, err := definedFunc(p); err == nil {
				return t
			}
		}
	}
	return nil
}

var cardTypes = []string{"Artifact", "Battle", "Creature", "Enchantment", "Instant", "Land", "Planeswalker", "Sorcery", "Kindred"}

// extreme tests for the greatest or least of something among creatures.
func extreme(p, f string, among func(g *Game, rc *rctx, id int) bool) cardTest {
	val := func(g *Game, id int) int {
		switch {
		case strings.HasSuffix(p, "Power"):
			return g.Chars(id).P
		case strings.HasSuffix(p, "Toughness"):
			return g.Chars(id).T
		}
		return g.CMC(id)
	}
	sign := ternary(strings.HasPrefix(p, "least"), -1, 1)
	return func(g *Game, id int, rc *rctx) bool {
		if g.S.Cards[id].Zone != Battlefield || among != nil && !among(g, rc, id) {
			return false
		}
		v := sign * val(g, id)
		for _, x := range g.matching(rc, f, Battlefield) {
			if (among == nil || among(g, rc, x)) && sign*val(g, x) > v {
				return false
			}
		}
		return true
	}
}

// lookCast is how a card was cast, as the thing being resolved should see it.
func (g *Game) lookCast(id int, rc *rctx) *Cast {
	if g.priced == id+1 {
		return &g.asCast
	}
	if l := g.S.Cards[id].Last; rc.last && l != nil {
		return l.Cast
	}
	return g.S.Cards[id].Cast
}

func (f *Filter) morePlayerProp(p string) playerAlt {
	if r, ok := strings.CutPrefix(p, "!"); ok {
		if t := f.playerProp(r); t != nil {
			return func(g *Game, p int, rc *rctx) bool { return !t(g, p, rc) }
		}
		return nil
	}
	if who, ok := strings.CutPrefix(p, "OpponentOf "); ok {
		if _, err := definedFunc(who); err != nil {
			return nil
		}
		return func(g *Game, p int, rc *rctx) bool {
			return slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool { return r.K == "p" && r.I != p })
		}
	}
	happened := func(mode string, test func(e *Event, p int) bool) playerAlt {
		return func(g *Game, p int, _ *rctx) bool { return g.past(mode, func(e *Event) bool { return test(e, p) }) > 0 }
	}
	if k, ok := strings.CutPrefix(p, "Condition Counters."); ok { // has any
		return func(g *Game, p int, _ *rctx) bool { return g.playerCounter(p, k) > 0 }
	}
	if f, ok := strings.CutPrefix(p, "wasAttackedThisTurnBy "); ok {
		if getFilter(f).err != nil {
			return nil
		}
		return func(g *Game, p int, rc *rctx) bool {
			return g.past("Attacks", func(e *Event) bool { return *e.Target == PlayerRef(p) && g.refFits(f, e.Card, rc) }) > 0
		}
	}
	if t, ok := strings.CutPrefix(p, "withMostType"); ok { // nobody controls more of them
		if !creatureType(t) && !slices.Contains(cardTypes, t) {
			return nil
		}
		return func(g *Game, p int, _ *rctx) bool {
			n := func(p int) int { return g.countValid(&rctx{you: p}, t+".YouCtrl", Battlefield) }
			return !g.anyFoe(p, func(q int) bool { return n(q) > n(p) })
		}
	}
	if w, ok := strings.CutPrefix(p, "NotedFor"); ok {
		return func(g *Game, p int, rc *rctx) bool { return g.notes(rc.src).Vars[noted(w, p)] != 0 }
	}
	if r, ok := strings.CutPrefix(p, "wasDealtCombatDamageThisTurnBy "); ok { // by at least so many sources of a kind
		i := strings.LastIndex(r, " ")
		if i < 0 || len(r)-i < 4 || getFilter(r[:i]).err != nil {
			return nil
		}
		f.use(r[i+3:])
		return func(g *Game, p int, rc *rctx) bool {
			by := map[Ref]bool{}
			g.past("DamageDone", func(e *Event) bool {
				if e.Combat && *e.Target == PlayerRef(p) && g.refFits(r[:i], e.Source, rc) {
					by[*e.Source] = true
				}
				return false
			})
			return compare(g, rc, len(by), r[i+1:])
		}
	}
	switch p {
	case "IsTriggerRemembered":
		return func(g *Game, p int, rc *rctx) bool {
			return slices.Contains(g.defined(rc, "DelayTriggerRemembered"), PlayerRef(p))
		}
	case "CardOwner":
		return func(g *Game, p int, rc *rctx) bool { return rc.src.K == "c" && g.S.Cards[rc.src.I].Owner == p }
	case "attackedYouTheirCurrentTurn":
		return func(g *Game, p int, rc *rctx) bool {
			return g.past("Attacks", func(e *Event) bool { return e.Player == p && *e.Target == PlayerRef(rc.you) }) > 0
		}
	case "attackedYouCtrlTheirCurrentTurn_Planeswalker":
		return func(g *Game, p int, rc *rctx) bool {
			return g.past("Attacks", func(e *Event) bool {
				return e.Player == p && e.Target.K == "c" && g.Defends(*e.Target) == rc.you && g.charsLast(*e.Target).Is("Planeswalker")
			}) > 0
		}
	case "MaxSpeed":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Marks["speed"] >= 4 }
	case "committedCrimeThisTurn":
		return happened("CommitCrime", func(e *Event, p int) bool { return e.Player == p })
	case "wasDealtCombatDamageThisTurnBySourceTimes EQ1":
		return func(g *Game, p int, rc *rctx) bool {
			return g.past("DamageDone", func(e *Event) bool { return *e.Target == PlayerRef(p) && e.Combat && e.Source.I == rc.src.I }) == 1
		}
	case "attackedWithCreaturesThisTurn":
		return func(g *Game, p int, rc *rctx) bool {
			return g.past("Attacks", func(e *Event) bool { return e.Player == p }) > 0
		}
	case "castSpellThisTurn":
		return happened("SpellCast", func(e *Event, p int) bool { return e.Player == p })
	case "attackedBySourceThisTurn":
		return func(g *Game, p int, rc *rctx) bool {
			return g.past("Attacks", func(e *Event) bool { return e.Card.I == rc.src.I && *e.Target == PlayerRef(p) }) > 0
		}
	case "attackedYouTheirLastTurn":
		return func(g *Game, p int, _ *rctx) bool {
			x := &g.S.Players[p]
			last := ternary(g.S.Active == p, x.Prev, x.Now)
			return last > 0 && x.Marks["hit"] == last
		}
	case "hasMoreLifeThanYou":
		return func(g *Game, p int, rc *rctx) bool { return g.S.Players[p].Life > g.S.Players[rc.you].Life }
	case "withMoreCreaturesThanYou", "withMoreCreaturesThanTriggeredPlayer":
		return func(g *Game, x int, rc *rctx) bool {
			than := rc.you
			if strings.HasSuffix(p, "Player") {
				for _, r := range g.defined(rc, "TriggeredPlayer") {
					than = r.I
				}
			}
			n := func(p int) int { return g.countValid(&rctx{you: p}, "Creature.YouCtrl", Battlefield) }
			return n(x) > n(than)
		}
	case "Active":
		return func(g *Game, p int, _ *rctx) bool { return p == g.S.Active }
	case "EnchantedController", "TriggeredDefendingPlayer", "TriggeredPlayer", "TargetedController", "TriggeredAttackingPlayer", "TriggeredCardController", "TriggeredActivator", "Targeted", "Imprinted", "TargetedPlayer", "TriggeredTarget":
		return func(g *Game, x int, rc *rctx) bool { return slices.Contains(g.defined(rc, p), PlayerRef(x)) }
	case "descended":
		return happened("ChangesZone", func(e *Event, p int) bool { return e.To == Graveyard && e.Player == p && !e.Alone })
	case "withMoreLandsThanYou", "withAtLeast1MoreLandsThanYou", "withAtLeast2MoreLandsThanYou":
		least := 1
		if p[11] == '2' {
			least = 2
		}
		return func(g *Game, p int, rc *rctx) bool {
			n := func(p int) int { return g.countValid(&rctx{you: p}, "Land.YouCtrl", Battlefield) }
			return n(p) >= n(rc.you)+least
		}
	case "hasFewerCreaturesInPlayThanYou":
		return func(g *Game, p int, rc *rctx) bool {
			n := func(p int) int { return g.countValid(&rctx{you: p}, "Creature.YouCtrl", Battlefield) }
			return n(p) < n(rc.you)
		}
	case "withMostLife":
		return func(g *Game, p int, _ *rctx) bool {
			return !g.anyFoe(p, func(q int) bool { return g.S.Players[q].Life > g.S.Players[p].Life })
		}
	case "withLeastLife":
		return func(g *Game, p int, _ *rctx) bool {
			return !g.anyFoe(p, func(q int) bool { return g.S.Players[q].Life < g.S.Players[p].Life })
		}
	case "withMostCardsInHand":
		return func(g *Game, p int, _ *rctx) bool {
			return !g.anyFoe(p, func(q int) bool { return len(g.S.Players[q].Hand) > len(g.S.Players[p].Hand) })
		}
	case "isMonarch":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Monarch == p+1 }
	case "IsRememberedOrController":
		return func(g *Game, p int, rc *rctx) bool {
			return slices.Contains(g.playersOf(rc, g.defined(rc, "Remembered"), false), PlayerRef(p))
		}
	case "FlippedTails":
		return func(g *Game, p int, rc *rctx) bool { return g.notes(rc.src).Vars["tails:"+strconv.Itoa(p)] > 0 }
	case "hasInitiative":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Holder == p+1 }
	case "hasBlessing", "HasBlessing":
		return func(g *Game, p int, _ *rctx) bool { return g.blessed(p) }
	case "IsPoisoned", "isPoisoned":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Poison > 0 }
	case "IsCorrupted", "isCorrupted":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Poison >= 3 }
	case "BeenAttackedThisCombat", "BeenAttackedThisTurn":
		return happened("Attacks", func(e *Event, p int) bool { return *e.Target == PlayerRef(p) })
	case "attackedYouThisTurn", "attackedThisTurn", "attackedYouOrPlaneswalkerThisTurn":
		return happened("Attacks", func(e *Event, p int) bool { return e.Player == p })
	case "LostLifeThisTurn GE3":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Lost >= 3 }
	case "LostLifeThisTurn", "lostLifeThisTurn":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Lost > 0 }
	case "wasDealtDamageThisTurn", "wasDealtCombatDamageThisTurn", "wasDealtDamageBySourceThisTurn", "wasDealtCombatDamageThisTurnBySource":
		return func(g *Game, x int, rc *rctx) bool {
			return g.past("DamageDone", func(e *Event) bool {
				return *e.Target == PlayerRef(x) && (e.Combat || !strings.Contains(p, "Combat")) && (!strings.Contains(p, "BySource") || e.Source.I == rc.src.I)
			}) > 0
		}
	case "wasDealtNonCombatDamageThisTurn":
		return func(g *Game, p int, _ *rctx) bool { return g.burnt(p) }
	case "wasDealtNonCombatDamageLastTurn":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Burnt }
	case "CompletedDungeon", "hasCompletedDungeon":
		return func(g *Game, p int, _ *rctx) bool { return g.S.Players[p].Marks["dungeons"] > 0 }
	case "IsRingBearer":
		return nil
	}
	if r, ok := strings.CutPrefix(p, "HasCardsIn"); ok { // HasCardsInHand_Card_LE1
		w := strings.Split(r, "_")
		if len(w) != 3 || zoneNames[w[0]] == NoZone || len(w[2]) < 3 {
			return nil
		}
		f.use(w[2][2:])
		if getFilter(w[1]).err != nil {
			return nil
		}
		return func(g *Game, p int, rc *rctx) bool {
			n := 0
			for _, id := range g.matching(rc, w[1], zoneNames[w[0]]) {
				if c := &g.S.Cards[id]; ternary(c.Zone == Battlefield, c.Ctrl, c.Owner) == p {
					n++
				}
			}
			return compare(g, rc, n, w[2])
		}
	}
	if r, ok := strings.CutPrefix(p, "controls"); ok { // controlsIsland, controlsCreature.powerGE4_GE2
		w, op, ok := strings.Cut(r, "_")
		if !ok {
			op = "GE1"
		}
		fl := getFilter(strings.ReplaceAll(w, "&", "+"))
		if fl.err != nil || len(op) < 3 {
			return nil
		}
		f.uses = append(f.uses, fl.uses...)
		f.use(op[2:])
		return func(g *Game, p int, rc *rctx) bool {
			n := 0
			for _, id := range g.S.Field {
				if g.S.Cards[id].Ctrl == p && fl.card(g, id, rc) {
					n++
				}
			}
			return compare(g, rc, n, op)
		}
	}
	return nil
}

// noted is the variable that says that a player has been noted for something.
func noted(what string, p int) string { return "NotedFor:" + what + ":" + strconv.Itoa(p) }

// ---- spells and abilities

// act is a spell being cast, an ability being activated, or something on the stack.
type act struct {
	id   int
	d    *CardDef
	a    *Ability // nil for a spell
	kind string   // Spell, Activated or Triggered
	it   *Item    // once it exists
	by   int
}

// asAct describes something on the stack.
func (g *Game) asAct(it *Item) act {
	x := act{id: it.Src.I, d: g.DB.Get(it.Def), it: it, by: it.Ctrl, kind: map[string]string{"spell": "Spell", "ability": "Activated", "trigger": "Triggered"}[it.Kind]}
	if it.Kind != "spell" && len(it.Parts) > 0 {
		x.a = x.d.Ability(it.Parts[0].Key)
	}
	return x
}

type actTest func(g *Game, x *act, rc *rctx) bool

// sorts are the kinds of ability that a parameter on them marks.
var sorts = map[string]string{"Loyalty": "Planeswalker", "Equip": "Equip", "Cycling": "Cycling", "Crew": "Crew", "Exhaust": "Exhaust", "Adapt": "Adapt", "Boast": "Boast", "Ninjutsu": "Ninjutsu", "Embalm": "Embalm", "Eternalize": "Eternalize",
	"PowerUp": "PowerUp", "Station": "Station", "Saddle": "Saddle", "Outlast": "Outlast", "Reconfigure": "Reconfigure", "LevelUp": "LevelUp", "Forecast": "Forecast"}

func compileAct(s string) ([]actTest, []string, bool) {
	var alts []actTest
	var uses []string
	for _, w := range strings.Split(s, ",") {
		kind, props, _ := strings.Cut(strings.TrimSpace(w), ".")
		switch kind {
		case "Static": // what does not use the stack
			if props == "Unlock" { // see unlockCost
				alts = append(alts, func(*Game, *act, *rctx) bool { return false })
				continue
			}
			if props == "Plotting" {
				alts = append(alts, func(_ *Game, x *act, _ *rctx) bool { return x.a != nil && x.a.P["MarkAs"] == "plotted" })
				continue
			}
			return nil, nil, false
		case "LandAbility": // playing a land, which is none of these; see eventOK
			alts = append(alts, func(*Game, *act, *rctx) bool { return false })
			continue
		case "Spell", "Activated", "Triggered", "Ability", "SpellAbility", "Instant", "Sorcery":
		default:
			return nil, nil, false
		}
		var all []actTest
		if props != "" {
			for _, p := range strings.Split(props, "+") {
				t, use := actProp(p)
				if t == nil {
					return nil, nil, false
				}
				all, uses = append(all, t), append(uses, use...)
			}
		}
		alts = append(alts, func(g *Game, x *act, rc *rctx) bool {
			if kind == "Instant" || kind == "Sorcery" {
				if x.kind != "Spell" || !x.d.Is(kind) {
					return false
				}
			} else if kind == "Ability" {
				if x.kind == "Spell" {
					return false
				}
			} else if kind != "SpellAbility" && kind != x.kind {
				return false
			}
			for _, t := range all {
				if !t(g, x, rc) {
					return false
				}
			}
			return true
		})
	}
	return alts, uses, true
}

func actProp(p string) (actTest, []string) {
	if r, ok := strings.CutPrefix(p, "!"); ok {
		if t, u := actProp(r); t != nil {
			return func(g *Game, x *act, rc *rctx) bool { return !t(g, x, rc) }, u
		}
	}
	if r, ok := strings.CutPrefix(p, "CountersRemovedToPay"); ok && len(r) > 2 {
		return func(g *Game, x *act, rc *rctx) bool {
			n := 0
			if x.a != nil {
				for _, c := range x.a.Cost.Parts {
					if k, _ := strconv.Atoi(c.N); c.Kind == "SubCounter" && c.N != "X" {
						n += k
					} else if c.Kind == "SubCounter" && x.it != nil {
						n += x.it.X
					}
				}
			}
			return compare(g, rc, n, r)
		}, used(r[2:])
	}
	if k := sorts[p]; k != "" {
		return func(_ *Game, x *act, _ *rctx) bool { return x.a != nil && x.a.P.is(k) }, nil
	}
	targets := func(x *act) (n int) {
		if x.it != nil {
			for _, q := range x.it.Parts {
				n += len(q.Targets)
			}
		}
		return
	}
	switch p {
	case "SacrificedToPay":
		return func(_ *Game, x *act, _ *rctx) bool {
			return x.a != nil && slices.ContainsFunc(x.a.Cost.Parts, func(c CostPart) bool { return c.Kind == "Sac" })
		}, nil
	case "otherAbility":
		return func(_ *Game, x *act, rc *rctx) bool { return x.it != nil && rc.it != nil && x.it.ID != rc.it.ID }, nil
	case "LastChapter": // the last one of a Saga
		return func(_ *Game, x *act, _ *rctx) bool {
			if x.it == nil || x.it.TKey == "" {
				return false
			}
			t := x.d.trigger(x.it.TKey)
			return t != nil && t.P.is("Chapter") && t.P["Reaches"] == strconv.Itoa(x.d.chapters())
		}, nil
	case "ManaAbility":
		return func(_ *Game, x *act, _ *rctx) bool { return x.a != nil && isMana(x.a) }, nil
	case "isCastFaceDown":
		return func(g *Game, x *act, _ *rctx) bool {
			return x.a == nil && strings.HasPrefix(g.S.Cards[x.id].As, "facedown")
		}, nil
	case "singleTarget":
		return func(_ *Game, x *act, _ *rctx) bool { return targets(x) == 1 }, nil
	case "hasTapCost":
		return func(_ *Game, x *act, _ *rctx) bool { return x.a != nil && x.a.Cost.Tap }, nil
	case "YouCtrl":
		return func(_ *Game, x *act, rc *rctx) bool { return x.by == rc.you }, nil
	case "OppCtrl":
		return func(_ *Game, x *act, rc *rctx) bool { return x.by != rc.you }, nil
	case "Kicked":
		return func(_ *Game, x *act, _ *rctx) bool { return x.it != nil && x.it.Cast.kicks() > 0 }, nil
	case "Foretelling", "Unearth", "Bargain", "Buyback", "hasXCost", "MayPlaySource":
		if p == "Bargain" || p == "Buyback" {
			return func(_ *Game, x *act, _ *rctx) bool { return x.it != nil && x.it.Cast.times(p) > 0 }, nil
		} else if p == "hasXCost" {
			return func(_ *Game, x *act, _ *rctx) bool {
				return x.a == nil && x.d.Cost.X > 0 || x.a != nil && x.a.Cost.Mana.X > 0
			}, nil
		} else if p == "MayPlaySource" {
			return func(_ *Game, x *act, rc *rctx) bool {
				return x.it != nil && x.it.Cast != nil && x.it.Cast.Via == rc.src.I+1
			}, nil
		}
		return nil, nil
	}
	if op, ok := strings.CutPrefix(p, "ManaSpent "); ok && len(op) > 2 {
		return func(g *Game, x *act, rc *rctx) bool {
			if x.it == nil {
				return false
			}
			n := x.it.Mana
			if x.it.Cast != nil && x.kind == "Spell" {
				n = x.it.Cast.Mana
			}
			return compare(g, rc, n, op)
		}, used(op[2:])
	}
	if w, ok := strings.CutPrefix(p, "IsTargeting "); ok {
		w = strings.ReplaceAll(w, "~", "+")
		f, valid := strings.CutPrefix(w, "Valid ")
		who, err := definedFunc(f)
		if valid || err != nil {
			if fl := getFilter(f); fl.err != nil {
				return nil, nil
			}
			who = nil
		}
		return func(g *Game, x *act, rc *rctx) bool {
			if x.it == nil {
				return false
			}
			for _, part := range x.it.Parts {
				for _, r := range part.Targets {
					if who != nil && slices.Contains(who(g, rc), r) || who == nil && r.K != "s" && g.refFits(f, &r, rc) {
						return true
					}
				}
			}
			return false
		}, nil
	}
	if op, ok := strings.CutPrefix(p, "numTargets "); ok && len(op) > 2 {
		return func(g *Game, x *act, rc *rctx) bool { return compare(g, rc, targets(x), op) }, used(op[2:])
	}
	if how := map[string]string{"Flashback": "Flashback", "Escape": "Escape", "Dash": "Dash", "Evoke": "Evoke", "Warp": "Warp", "Emerge": "Emerge", "Foretold": "Foretell", "BeamMeUp": "Beam me up", "Bestow": "Bestow", "Mutate": "Mutate", "Sneak": "Sneak", "Madness": "Madness", "Blitz": "Blitz"}[p]; how != "" {
		return func(g *Game, x *act, _ *rctx) bool {
			return x.it != nil && x.it.Cast != nil && x.it.Cast.How == how || x.it == nil && x.a == nil && g.priced == x.id+1 && g.asCast.How == how
		}, nil
	}
	if t, ok := strings.CutPrefix(p, "ManaFrom"); ok { // mana that such a permanent made was spent on it
		t, num, _ := strings.Cut(t, "_") // or so much of it
		least := 1
		if num != "" {
			n, err := strconv.Atoi(num)
			if err != nil {
				return nil, nil
			}
			least = n
		}
		return func(_ *Game, x *act, rc *rctx) bool {
			if x.it == nil || x.it.Cast == nil {
				return false
			}
			if t == "Card.StrictlySelf" {
				return x.it.Cast.from("#"+strconv.Itoa(rc.src.I)) >= least
			}
			return x.it.Cast.from(t) >= least
		}, nil
	}
	if strings.HasPrefix(p, "IsRemembered") {
		return nil, nil
	}
	for _, base := range []string{"Card.", ""} { // otherwise it says what the card is
		if fl := getFilter(base + p); fl.err == nil {
			return func(g *Game, x *act, rc *rctx) bool { return fl.card(g, x.id, rc) }, fl.uses
		}
	}
	return nil, nil
}

func used(s string) []string {
	if _, err := strconv.Atoi(s); err == nil {
		return nil
	}
	return []string{s}
}

type actFilter struct {
	alts []actTest
	uses []string
	ok   bool
}

func getAct(s string) actFilter {
	if f, ok := actCache.Load(s); ok {
		return f.(actFilter)
	}
	var f actFilter
	f.alts, f.uses, f.ok = compileAct(s)
	actCache.Store(s, f)
	return f
}

// actOK tests a spell or ability against something like "Activated.Equip,Spell.Instant".
func (g *Game) actOK(s string, x act, rc *rctx) bool {
	return slices.ContainsFunc(getAct(s).alts, func(t actTest) bool { return t(g, &x, rc) })
}
