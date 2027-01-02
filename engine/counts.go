package engine

import (
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

// This file counts things that only some mechanics care about, above all what
// has happened so far this turn.

// kept are the events that are remembered until the turn ends.
var kept = map[string]bool{}

func init() {
	for _, m := range strings.Fields(`ChangesZone DamageDone SpellCast Discarded Sacrificed LandPlayed Attacks AttackersDeclared AttackersDeclaredOneTarget
		LifeLost LifeGained Scry Surveil BecomesTarget CommitCrime Investigated DiscardedAll Crewed Saddled RolledDie Drawn Cycled Taps DamageDealtOnce DamageDoneOnce ChangesZoneAll
		FacesDilemma TokenCreatedOnce SpellCastOrCopy CounterAddedOnce CounterTypeAddedAll PlayerCounter Destroyed Exploited AbilityCast SpellAbilityCast SearchedLibrary ExcessDamage FlippedCoin CounterRemovedOnce Countered Blocks TurnFaceUp Equip MilledOnce`) {
		kept[m] = true
	}
}

// past counts the events of a kind this turn that pass a test.
func (g *Game) past(mode string, test func(e *Event) bool) (n int) {
	for i := range g.S.Past {
		if e := &g.S.Past[i]; e.Mode == mode && test(e) {
			n++
		}
	}
	return
}

// burnt reports whether a player was dealt noncombat damage this turn.
func (g *Game) burnt(p int) bool {
	return g.past("DamageDone", func(e *Event) bool { return *e.Target == PlayerRef(p) && !e.Combat }) > 0
}

// struck reports whether a player was dealt combat damage this turn.
func (g *Game) struck(p int) bool {
	return g.past("DamageDone", func(e *Event) bool { return *e.Target == PlayerRef(p) && e.Combat }) > 0
}

// pastSum adds up their amounts instead.
func (g *Game) pastSum(mode string, test func(e *Event) bool) (n int) {
	g.past(mode, func(e *Event) bool {
		if test(e) {
			n += e.N
		}
		return false
	})
	return
}

// refFits tests a card or player from a past event against a filter.
func (g *Game) refFits(f string, r *Ref, rc *rctx) bool {
	if r == nil {
		return false
	}
	if r.K == "p" {
		return getFilter(f).player(g, r.I, rc)
	}
	return r.K == "c" && g.refMatches(getFilter(f), *r, rc)
}

func (g *Game) playerCounter(p int, kind string) int {
	if strings.EqualFold(kind, "Poison") {
		return g.S.Players[p].Poison
	}
	return g.S.Players[p].Counters[strings.ToUpper(kind)]
}

// cards wraps a count over cards that match a filter.
func (n *number) filter(f string) *Filter {
	fl := getFilter(f)
	if fl.err != nil {
		n.err = fl.err
	}
	n.uses = append(n.uses, fl.uses...)
	return fl
}

func moreCounts(arg string, n *number, set func(func(g *Game, rc *rctx, me *Player) int) *number, foes func(func(p *Player) int, bool) *number, choice func(func(g *Game, rc *rctx) bool, string) *number) *number {
	flat := func(f func(g *Game, rc *rctx) int) *number {
		return set(func(g *Game, rc *rctx, _ *Player) int { return f(g, rc) })
	}
	cast := func(f func(c *Cast) int) *number {
		return flat(func(g *Game, rc *rctx) int {
			if c := g.castOf(rc); c != nil {
				return f(c)
			}
			return 0
		})
	}
	switch arg {
	case "TimesKicked":
		return cast((*Cast).kicks)
	case "Converge":
		return cast(func(c *Cast) int { return colorCount(c.Colors) })
	case "CastTotalManaSpent":
		return cast(func(c *Cast) int { return c.Mana })
	case "PhyrexianLife":
		return cast(func(c *Cast) int { return c.Life })
	case "StormCount":
		return cast(func(c *Cast) int { return max(0, c.Storm-1) })
	case "ResolvedThisTurn":
		return flat(func(g *Game, rc *rctx) int {
			if rc.it == nil {
				return 0
			}
			return g.S.Cards[rc.src.I].Used["R"+rc.it.TKey+partKey(rc.it)]
		})
	case "Party":
		return flat((*Game).party)
	case "YourStartingLife":
		return set(func(_ *Game, _ *rctx, me *Player) int { return max(me.Start, 20) })
	case "YourSpeed":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Marks["speed"] })
	case "TotalOppPoisonCounters":
		return foes(func(p *Player) int { return p.Poison }, false)
	case "TotalCommanderCastFromCommandZone":
		return flat(func(g *Game, rc *rctx) (k int) {
			for _, m := range g.S.Commanders {
				if m.ID >= 0 && g.S.Cards[m.ID].Owner == rc.you {
					k += m.Casts
				}
			}
			return
		})
	case "CommanderCastFromCommandZone":
		return flat(func(g *Game, rc *rctx) int { return g.led(rc.src) })
	case "ColorsColorIdentity":
		return set(func(_ *Game, _ *rctx, me *Player) int { return colorCount(me.Identity) })
	case "ThisTurnActivated_Activated.Equip+YouCtrl":
		return flat(func(g *Game, rc *rctx) int {
			return g.past("Equip", func(e *Event) bool { return e.Player == rc.you })
		})
	case "FinishedEndOfTurnsThisTurn":
		return flat(func(g *Game, _ *rctx) int {
			return g.past("Began", func(e *Event) bool { return e.Phase == End }) - ternary(g.S.Phase == End, 1, 0)
		})
	case "Mutates":
		return flat(func(*Game, *rctx) int { return 0 })
	case "YouDescendedThisTurn":
		return flat(func(g *Game, rc *rctx) int {
			return g.past("ChangesZone", func(e *Event) bool {
				return e.To == Graveyard && e.Player == rc.you && !e.Alone && g.DB.Get(g.S.Cards[e.Card.I].Def).IsPermanent()
			})
		})
	case "SearchedLibrary.Opponent": // how many searched their own
		return flat(func(g *Game, rc *rctx) int {
			return g.past("SearchedLibrary", func(e *Event) bool { return e.Combat && e.Player != rc.you })
		})
	case "Devoured", "Devoured Card":
		return flat(func(g *Game, rc *rctx) int { return g.notes(rc.src).Vars["devoured"] })
	case "CrewSize":
		return flat(func(g *Game, rc *rctx) int { return len(crew(g, rc)) })
	case "ClassLevel":
		return flat(func(g *Game, rc *rctx) int { return 1 + g.notes(rc.src).Vars["class"] })
	case "LowerPT":
		return flat(func(g *Game, rc *rctx) int { c := g.charsLast(rc.src); return min(c.P, c.T) })
	case "TopOfLibraryCMC":
		return set(func(g *Game, _ *rctx, me *Player) int {
			if len(me.Library) == 0 {
				return 0
			}
			return g.CMC(me.Library[len(me.Library)-1])
		})
	case "MostCardName":
		return flat(func(g *Game, rc *rctx) int {
			return most(g, rc, "Permanent", func(id int) []string { return []string{g.name(id)} })
		})
	case "MostProminentCreatureType":
		return flat(func(g *Game, rc *rctx) int {
			return mostShared(g, rc, "Creature.YouCtrl")
		})
	case "CreaturesAttackedThisTurn":
		return flat(func(g *Game, _ *rctx) int { return g.past("Attacks", func(*Event) bool { return true }) })
	case "YouScryThisTurn":
		return flat(func(g *Game, rc *rctx) int { return g.past("Scry", func(e *Event) bool { return e.Player == rc.you }) })
	case "YouFaceDilemmaThisTurn":
		return flat(func(g *Game, rc *rctx) int {
			return g.past("FacesDilemma", func(e *Event) bool { return e.Player == rc.you })
		})
	case "MaxOppDamageThisTurn":
		return flat(func(g *Game, rc *rctx) (most int) {
			for _, p := range g.S.Foes(rc.you) {
				most = max(most, g.hurt(p))
			}
			return
		})
	case "TotalDamageDoneByThisTurn":
		return flat(func(g *Game, rc *rctx) int {
			return g.pastSum("DamageDone", func(e *Event) bool { return e.Source.I == rc.src.I })
		})
	case "EnchantedControllerCreatures":
		return flat(func(g *Game, rc *rctx) int { return g.countValid(rc, "Creature.EnchantedControllerCtrl", Battlefield) })
	case "Devotion.Chosen":
		return flat(func(g *Game, rc *rctx) int { return g.devoted(rc.you, g.notes(rc.src).Color) })
	case "Landfall":
		return nil
	case "BloodthirstAmount", "OppDamageThisTurn":
		return flat(func(g *Game, rc *rctx) int { return g.sumFoes(rc.you, g.hurt) })
	case "SingleMaxDamageThisTurn":
		return flat(func(g *Game, _ *rctx) (most int) {
			g.past("DamageDone", func(e *Event) bool { most = max(most, e.N); return false })
			return
		})
	}
	if f, what, ok := strings.Cut(strings.TrimPrefix(arg, "ValidAll "), "$"); ok && strings.HasPrefix(arg, "ValidAll ") { // something about cards anywhere
		n.filter(f)
		of := overRefs(what)
		if of == nil {
			return nil
		}
		return flat(func(g *Game, rc *rctx) int {
			var rs []Ref
			for _, z := range []Zone{Battlefield, Hand, Graveyard, Exile, Library, StackZone, CommandZone} {
				rs = append(rs, g.refs(g.matching(rc, f, z))...)
			}
			return of(g, rc, rs)
		})
	}
	if f, ok := strings.CutPrefix(arg, "DifferentCounterKinds_"); ok {
		n.filter(f)
		return flat(func(g *Game, rc *rctx) int {
			kinds := map[string]bool{}
			for _, id := range g.matching(rc, f, Battlefield) {
				for k := range g.S.Cards[id].Counters {
					kinds[k] = true
				}
			}
			return len(kinds)
		})
	}
	if r, ok := strings.CutPrefix(arg, "Initiative."); ok {
		return choice(func(g *Game, rc *rctx) bool { return g.S.Holder == rc.you+1 }, r)
	}
	if r, ok := strings.CutPrefix(arg, "Foretold."); ok {
		return choice(castHow("Foretell"), r)
	}
	if v, r, ok := strings.Cut(strings.TrimPrefix(arg, "IsPrime "), "."); ok && strings.HasPrefix(arg, "IsPrime ") {
		is := getNumber("Count$IsPrime " + v)
		n.need(v)
		return choice(func(g *Game, rc *rctx) bool { return is.f(g, rc) > 0 }, r)
	}
	switch {
	case strings.HasPrefix(arg, "Chroma."):
		return flat(func(g *Game, rc *rctx) int {
			return g.devotion(rc.you, colorNames[strings.ToLower(arg[7:])], Battlefield)
		})
	case arg == "Bloodthirst X": // whatever else the card calls X
		return flat(func(g *Game, rc *rctx) int { return g.sumFoes(rc.you, g.hurt) })
	case strings.HasPrefix(arg, "Bloodthirst "):
		n.need(arg[12:])
		return flat(func(g *Game, rc *rctx) int { return ternary(g.sumFoes(rc.you, g.hurt) > 0, g.amount(rc, arg[12:]), 0) })
	case strings.HasPrefix(arg, "CastTotalManaSpent "):
		t := arg[19:]
		return cast(func(c *Cast) (n int) {
			if t == "Snow" {
				return c.Snow
			}
			return c.from(t)
		})
	case strings.HasPrefix(arg, "YourCounters"):
		k := arg[12:]
		return set(func(g *Game, rc *rctx, _ *Player) int { return g.playerCounter(rc.you, k) })
	case strings.HasPrefix(arg, "MostCardName "):
		n.filter(arg[13:])
		return flat(func(g *Game, rc *rctx) int {
			return most(g, rc, arg[13:], func(id int) []string { return []string{g.name(id)} })
		})
	case strings.HasPrefix(arg, "HasNumChosenColors."): // how many of the chosen colors it is
		who := compileDefined(arg[len("HasNumChosenColors."):])
		if who == nil {
			return nil
		}
		return flat(func(g *Game, rc *rctx) (k int) {
			for _, r := range who(g, rc) {
				if r = g.asCard(r); r.K == "c" {
					k += bits.OnesCount8(g.charsLast(r).Colors & g.hue(rc))
				}
			}
			return
		})
	case arg == "RememberedNumber":
		return flat(func(g *Game, rc *rctx) int { return g.notes(rc.src).Vars["RememberedNumber"] })
	case strings.HasPrefix(arg, "NotedNumber"):
		return flat(func(g *Game, rc *rctx) int { return g.notes(rc.src).Vars["NotedNumber"] })
	case strings.HasPrefix(arg, "MostProminentCreatureType "):
		n.filter(arg[26:])
		return flat(func(g *Game, rc *rctx) int {
			return mostShared(g, rc, arg[26:])
		})
	case strings.HasPrefix(arg, "CreaturesAttackedThisTurn "):
		n.filter(arg[26:])
		return flat(func(g *Game, rc *rctx) int {
			return g.past("Attacks", func(e *Event) bool { return g.refFits(arg[26:], e.Card, rc) })
		})
	case strings.HasPrefix(arg, "Presence_"):
		_, rest, _ := strings.Cut(arg, ".")
		return choice(func(g *Game, rc *rctx) bool {
			return g.castOf(rc).times("Presence") > 0
		}, rest)
	case strings.HasPrefix(arg, "PromisedGift."), strings.HasPrefix(arg, "OptionalGenericCostPaid."):
		k, rest, _ := strings.Cut(arg, ".")
		k = map[string]string{"PromisedGift": "Gift"}[k]
		return choice(func(g *Game, rc *rctx) bool { return g.castOf(rc).times(ternary(k == "", "Optional", k)) > 0 }, rest)
	case strings.HasPrefix(arg, "ValidSelf "):
		t := n.filter(arg[10:])
		return flat(func(g *Game, rc *rctx) int { return ternary(g.refMatches(t, rc.src, rc), 1, 0) })
	case arg == "YouSurveilThisTurn":
		return flat(func(g *Game, rc *rctx) int {
			return g.past("Surveil", func(e *Event) bool { return e.Player == rc.you })
		})
	case arg == "DungeonsCompleted":
		return flat(func(g *Game, rc *rctx) int { return g.S.Players[rc.you].Marks["dungeons"] })
	case arg == "TriggeredTargetCount": // how many targets the spell that set this off has
		return flat(func(g *Game, rc *rctx) int {
			var all []Ref
			for _, r := range g.defined(rc, "TriggeredSpellAbility") {
				it := g.item(r)
				if it == nil {
					it = g.left(r)
				}
				if it != nil {
					for _, x := range it.Parts {
						for _, t := range x.Targets {
							if !slices.Contains(all, t) {
								all = append(all, t)
							}
						}
					}
				}
			}
			return len(all)
		})
	case arg == "VotedDiff":
		return flat(func(g *Game, rc *rctx) int { return len(g.votedLike(rc.you, trigText(rc), false)) })
	case arg == "PlayersAttacked":
		return flat(func(g *Game, _ *rctx) int {
			var all []Ref
			for _, a := range g.S.Attacks {
				if a.Target.K == "p" && !slices.Contains(all, a.Target) {
					all = append(all, a.Target)
				}
			}
			return len(all)
		})
	case strings.HasPrefix(arg, "DungeonCompleted "):
		return flat(func(g *Game, rc *rctx) int { return g.S.Players[rc.you].Marks["dungeon:"+arg[17:]] })
	case strings.HasPrefix(arg, "TypesSharedWith Valid"): // how many card types of a card are among those of others
		z, f, _ := strings.Cut(arg[21:], " ")
		if n.filter(f); zoneNames[z] == NoZone {
			return nil
		}
		return flat(func(g *Game, rc *rctx) (k int) {
			x := *rc
			if rc.host != nil {
				x.src = *rc.host
			}
			var are []string
			for _, id := range g.matching(&x, f, zoneNames[z]) {
				are = union(are, g.Chars(id).Types)
			}
			for _, t := range cardTypes {
				if slices.Contains(are, t) && g.Chars(rc.src.I).Is(t) {
					k++
				}
			}
			return
		})
	case arg == "ImprintedSize":
		return flat(func(g *Game, rc *rctx) int { return len(g.notes(rc.src).Imp) })
	case arg == "UnlockedDoors":
		return flat(func(g *Game, rc *rctx) (k int) {
			for _, id := range g.S.Field {
				if c := &g.S.Cards[id]; c.Ctrl == rc.you {
					k += ternary(c.marked("door1"), 1, 0) + ternary(c.marked("door2"), 1, 0)
				}
			}
			return
		})
	case strings.HasPrefix(arg, "IsPrime "):
		n.need(arg[8:])
		return flat(func(g *Game, rc *rctx) int {
			v := g.amount(rc, arg[8:])
			for d := 2; d*d <= v; d++ {
				if v%d == 0 {
					return 0
				}
			}
			return ternary(v > 1, 1, 0)
		})
	case arg == "TriggerRememberAmount":
		return flat(func(g *Game, rc *rctx) int {
			if rc.it != nil {
				return rc.it.X
			}
			return 0
		})
	case strings.HasPrefix(arg, "AltCost."):
		return choice(func(g *Game, rc *rctx) bool { c := g.castOf(rc); return c != nil && strings.HasPrefix(c.How, "alt:") }, arg[8:])
	case strings.HasPrefix(arg, "Random."):
		f := strings.Split(arg, ".")
		if len(f) != 3 {
			return nil
		}
		n.need(f[1], f[2])
		return flat(func(g *Game, rc *rctx) int {
			lo, hi := g.amount(rc, f[1]), g.amount(rc, f[2])
			return lo + g.S.rand(max(1, hi-lo+1))
		})
	case strings.HasPrefix(arg, "Adamant"): // "Adamant.Red.2.0" or "Adamant_2.Red.2.0"
		k, rest, _ := strings.Cut(arg, ".")
		col, rest, _ := strings.Cut(rest, ".")
		want := 3
		if _, x, ok := strings.Cut(k, "_"); ok {
			want, _ = strconv.Atoi(x)
		}
		return choice(func(g *Game, rc *rctx) bool { return g.castOf(rc).spent(col) >= want }, rest)
	case strings.HasPrefix(arg, "wasCastFrom"):
		k, rest, _ := strings.Cut(arg, ".")
		t := getFilter("Card." + k)
		if t.err != nil {
			return nil
		}
		return choice(func(g *Game, rc *rctx) bool { return g.refMatches(t, rc.src, rc) }, rest)
	case strings.HasPrefix(arg, "IfCastInOwnMainPhase."):
		return choice(func(g *Game, rc *rctx) bool {
			return g.S.Active == rc.you && (g.S.Phase == Main1 || g.S.Phase == Main2) && g.castOf(rc) != nil
		}, arg[21:])
	case strings.HasPrefix(arg, "ThisTurnCast_"), strings.HasPrefix(arg, "LastTurnCast_"):
		f, top := strings.CutSuffix(arg[13:], "$GreatestCardManaCost")
		f, worth := strings.CutSuffix(f, "$CardManaCost") // what they cost together
		fl := n.filter(f)
		if arg[0] == 'L' {
			return nil
		}
		if worth || top {
			return flat(func(g *Game, rc *rctx) (k int) {
				for p := range g.S.Players {
					g.eachCast(p, fl, rc, func(id int) { k = ternary(top, max(k, g.CMC(id)), k+g.CMC(id)) })
				}
				return
			})
		}
		return flat(func(g *Game, rc *rctx) (k int) {
			for p := range g.S.Players {
				k += g.castBy(p, fl, rc)
			}
			return
		})
	case strings.HasPrefix(arg, "LeftGraveyardThisTurn "), strings.HasPrefix(arg, "LeftBattlefieldThisTurn "):
		k, f, _ := strings.Cut(arg, " ")
		z := ternary(strings.HasPrefix(k, "LeftG"), Graveyard, Battlefield)
		n.filter(f)
		return flat(func(g *Game, rc *rctx) int {
			return g.past("ChangesZone", func(e *Event) bool { return e.From == z && g.leftFits(f, e, rc) })
		})
	case strings.HasPrefix(arg, "Devoured Card."):
		return flat(func(g *Game, rc *rctx) int { return g.notes(rc.src).Vars["devoured:"+arg[len("Devoured Card."):]] })
	case strings.HasPrefix(arg, "LastTurnEntered_Battlefield_"):
		f := arg[len("LastTurnEntered_Battlefield_"):]
		n.filter(f)
		return flat(func(g *Game, rc *rctx) (k int) {
			for _, r := range g.S.Came {
				k += ternary(g.refFits(f, &r, rc), 1, 0)
			}
			return
		})
	case arg == "TotalDamageReceivedThisTurn":
		f := refNumber(arg)
		return flat(func(g *Game, rc *rctx) int { return f(g, rc, rc.src) })
	case strings.HasPrefix(arg, "TotalManaSpent "): // on activating this, from such sources
		return flat(func(_ *Game, rc *rctx) int {
			if rc.it == nil {
				return 0
			}
			return (&Cast{Srcs: rc.it.Srcs}).from(arg[len("TotalManaSpent "):])
		})
	case strings.HasPrefix(arg, "CountersRemovedThisTurn "): // from players or permanents
		f := strings.Split(arg, " ")
		if len(f) != 3 {
			return nil
		}
		from := strings.TrimSuffix(f[2], "+inRealZoneBattlefield")
		if n.filter(from); n.err != nil {
			return nil
		}
		return flat(func(g *Game, rc *rctx) int {
			return g.pastSum("CounterRemovedOnce", func(e *Event) bool { return e.Text == f[1] && g.refFits(from, e.Card, rc) }) -
				g.pastSum("PlayerCounter", func(e *Event) bool {
					return e.N < 0 && e.Text == f[1] && g.refFits(from, refp(PlayerRef(e.Player)), rc)
				})
		})
	case strings.HasPrefix(arg, "ThisTurnActivated_"):
		f := arg[len("ThisTurnActivated_"):]
		f, aim, _ := strings.Cut(f, "+IsTargeting Valid ")
		aim = strings.TrimSuffix(aim, "~inZoneBattlefield")
		if n.filter(ternary(aim == "", "Card", aim)); n.err != nil {
			return nil
		}
		f, grave := strings.CutSuffix(f, "+inZoneGraveyard") // where it was, and it may have left since
		t := getAct(f)
		f, field := strings.CutSuffix(f, "+inZoneBattlefield")
		if t = getAct(f); !t.ok || strings.Contains(f, "Targeting") || strings.Contains(f, "inZone") {
			return nil
		}
		n.uses = append(n.uses, t.uses...)
		return flat(func(g *Game, rc *rctx) int {
			return g.past("AbilityCast", func(e *Event) bool {
				a := g.AbilityOf(e.Card.I, e.Text)
				return a != nil && (!field || !a.P.has("ActivationZone")) && (aim == "" || slices.ContainsFunc(e.Cards, func(r Ref) bool { return r.K == "c" && g.refFits(aim, &r, rc) })) && (!grave || zoneIn(a.P["ActivationZone"], Graveyard)) && g.actOK(f, act{id: e.Card.I, d: g.def(e.Card.I), a: a, kind: "Activated", by: e.Player}, rc)
			})
		})
	case strings.HasPrefix(arg, "ManaPool:"): // unspent mana of a color, or all
		c := uint8(63)
		if k := arg[len("ManaPool:"):]; k != "All" {
			if c = colorNames[strings.ToLower(k)]; c == 0 {
				return nil
			}
		}
		return set(func(_ *Game, _ *rctx, me *Player) (n int) {
			for i, k := range me.Pool {
				n += ternary(c&(1<<i) != 0, k, 0)
			}
			for _, h := range me.Held {
				n += ternary(c&(1<<h.C) != 0, h.N, 0)
			}
			return
		})
	case arg == "LeftGraveyardThisTurn":
		return flat(func(g *Game, rc *rctx) int {
			return g.past("ChangesZone", func(e *Event) bool { return e.From == Graveyard && e.Player == rc.you })
		})
	case strings.HasPrefix(arg, "NumDamageThisTurn "): // how many sources matching one filter hurt something matching the other
		f := strings.Split(arg[18:], " ")
		if len(f) != 2 {
			return nil
		}
		n.filter(strings.ReplaceAll(f[0], "Emblem.YouCtrl", "Card.YouCtrl"))
		n.filter(f[1])
		return flat(func(g *Game, rc *rctx) int {
			seen := map[Ref]bool{}
			g.past("DamageDone", func(e *Event) bool {
				if g.refFits(f[0], e.Source, rc) && g.refFits(f[1], e.Target, rc) {
					seen[*e.Source] = true
				}
				return false
			})
			return len(seen)
		})
	case strings.HasPrefix(arg, "NonCombatDamageThisTurn "):
		from, to, ok := strings.Cut(arg[24:], " ")
		if !ok {
			return nil
		}
		n.filter(from)
		if to != "Any" {
			n.filter(to)
		}
		return flat(func(g *Game, rc *rctx) int {
			return g.pastSum("DamageDone", func(e *Event) bool {
				return !e.Combat && g.refFits(from, e.Source, rc) && (to == "Any" || g.refFits(to, e.Target, rc))
			})
		})
	case strings.HasPrefix(arg, "CountersAddedThisTurn "): // kind, who put them, on what
		f := strings.SplitN(arg[22:], " ", 3)
		if len(f) != 3 {
			return nil
		}
		n.filter(f[1])
		n.filter(f[2])
		return flat(func(g *Game, rc *rctx) int {
			return g.pastSum("CounterAddedOnce", func(e *Event) bool {
				return (f[0] == "Any" || f[0] == e.Text) && getFilter(f[1]).player(g, e.Source.I, rc) && g.refFits(f[2], e.Card, rc)
			})
		})
	case strings.HasPrefix(arg, "LastStateBattlefieldWithFallback "), strings.HasPrefix(arg, "LastStateBattlefield "), strings.HasPrefix(arg, "LastStateGraveyardWithFallback "):
		k, f, _ := strings.Cut(arg, " ")
		z := ternary(strings.Contains(k, "Grave"), Graveyard, Battlefield)
		n.filter(f)
		return flat(func(g *Game, rc *rctx) int {
			k := g.countValid(rc, f, z)
			if z == Battlefield && rc.it != nil && rc.it.Trig != nil && rc.it.Trig.From == z { // things that left together count
				seq := rc.it.Trig.Seq
				k += g.past("ChangesZone", func(e *Event) bool { return e.From == z && e.Seq >= seq-1 && e.Seq <= seq+1 && g.leftFits(f, e, rc) })
			}
			return k
		})
	case strings.HasPrefix(arg, "Valid$CreatureType"):
		return nil
	case strings.HasPrefix(arg, "ValidAll "), strings.HasPrefix(arg, "ValidCommand "):
		_, f, _ := strings.Cut(arg, " ")
		n.filter(f)
		if arg[5] == 'C' {
			return flat(func(g *Game, rc *rctx) int { return g.countValid(rc, f, CommandZone) })
		}
		return flat(func(g *Game, rc *rctx) (k int) {
			for _, z := range []Zone{Battlefield, Hand, Graveyard, Exile, Library, StackZone} {
				k += g.countValid(rc, f, z)
			}
			return
		})
	}
	return nil
}

func partKey(it *Item) string {
	if len(it.Parts) > 0 {
		return it.Parts[0].Key
	}
	return ""
}

// leftFits tests a card that has left a zone as it was there.
func (g *Game) leftFits(f string, e *Event, rc *rctx) bool {
	c := &g.S.Cards[e.Card.I]
	if e.From != Battlefield || c.Last == nil {
		return getFilter(f).card(g, e.Card.I, rc)
	}
	x := *rc
	x.last = true
	return getFilter(f).card(g, e.Card.I, &x)
}

// hurt is how much damage a player has been dealt this turn.
func (g *Game) hurt(p int) int {
	return g.pastSum("DamageDone", func(e *Event) bool { return *e.Target == PlayerRef(p) })
}

func colorCount(c uint8) (n int) {
	for b := uint8(1); b <= Green; b <<= 1 {
		if c&b != 0 {
			n++
		}
	}
	return
}

// spent is how much mana of a colour was spent to cast something.
func (c *Cast) spent(color string) int {
	if c == nil {
		return 0
	}
	if color == "Colorless" {
		return c.Each[5]
	}
	b := colorNames[strings.ToLower(color)]
	for i := range c.Each {
		if b == 1<<i {
			return c.Each[i]
		}
	}
	return 0
}

// from is how much of the mana came from sources of a type.
func (c *Cast) from(t string) (n int) {
	for _, s := range c.Srcs {
		if slices.Contains(strings.Fields(s), t) {
			n++
		}
	}
	return
}

// devoted is a player's devotion to a colour, or to either of two.
func (g *Game) devoted(p int, col uint8) int {
	n := g.devotion(p, col, Battlefield)
	g.eachStatic("Devotion", func(l *live) { n += ternary(g.about(l, "ValidPlayer", PlayerRef(p)), 1, 0) })
	return n
}

func (g *Game) devotion(p int, col uint8, z Zone) (n int) {
	for _, id := range g.zoneCards(z) {
		if g.S.Cards[id].Ctrl == p {
			for _, l := range [][]uint8{g.def(id).Cost.Pips, g.def(id).Cost.Two} {
				for _, x := range l {
					if x&col != 0 {
						n++
					}
				}
			}
		}
	}
	return
}

// most is the size of the largest group of matching permanents that share a word.
func most(g *Game, rc *rctx, f string, words func(id int) []string) (best int) {
	m := map[string]int{}
	for _, id := range g.matching(rc, f, Battlefield) {
		for _, w := range words(id) {
			m[w]++
			best = max(best, m[w])
		}
	}
	return
}

// mostShared is the greatest number of permanents with a creature type in common.
func mostShared(g *Game, rc *rctx, f string) int {
	all := 0 // those with every type
	n := most(g, rc, f, func(id int) []string {
		c := g.Chars(id)
		if c.Has(Changeling) {
			all++
			return nil
		}
		return creatureWords(c)
	})
	return n + all
}

// party is how many of Cleric, Rogue, Warrior and Wizard a player's creatures
// can stand for, one each.
func (g *Game) party(rc *rctx) int {
	var can [][]int
	for _, id := range g.matching(rc, "Creature.YouCtrl", Battlefield) {
		var l []int
		for i, t := range []string{"Cleric", "Rogue", "Warrior", "Wizard"} {
			if g.Chars(id).Is(t) {
				l = append(l, i)
			}
		}
		can = append(can, l)
	}
	taken := [4]int{-1, -1, -1, -1}
	var place func(i int, seen *[4]bool) bool
	place = func(i int, seen *[4]bool) bool {
		for _, r := range can[i] {
			if !seen[r] {
				seen[r] = true
				if taken[r] < 0 || place(taken[r], seen) {
					taken[r] = i
					return true
				}
			}
		}
		return false
	}
	n := 0
	for i := range can {
		if place(i, &[4]bool{}) {
			n++
		}
	}
	return n
}

// moreRefNumber compiles rarer things counted about one card or player.
func moreRefNumber(what string) func(g *Game, rc *rctx, r Ref) int {
	player := func(f func(g *Game, rc *rctx, p int) int) func(*Game, *rctx, Ref) int {
		return func(g *Game, rc *rctx, r Ref) int {
			if r.K != "p" {
				return 0
			}
			return f(g, rc, r.I)
		}
	}
	mine := func(mode, f string) func(*Game, *rctx, Ref) int {
		if f != "" && getFilter(f).err != nil {
			return nil
		}
		return player(func(g *Game, rc *rctx, p int) int {
			return g.past(mode, func(e *Event) bool { return e.Player == p && (f == "" || g.refFits(f, e.Card, rc)) })
		})
	}
	k, f, _ := strings.Cut(what, " ")
	switch k {
	case "TotalCommanderCastFromCommandZone":
		return player(func(g *Game, rc *rctx, p int) int { x := *rc; x.you = p; return getNumber("Count$"+k).f(g, &x) })
	case "AttachedTo": // how many such things are on it, or were as it left
		fl := getFilter(f)
		if f == "" || fl.err != nil {
			return nil
		}
		return func(g *Game, rc *rctx, r Ref) (n int) {
			for i := range g.S.Cards {
				c, x := &g.S.Cards[i], *rc
				on := func(a *Ref) bool { return a != nil && (*a == r || *a == r.before()) }
				x.last = c.Last != nil && on(c.Last.Att)
				was := g.lastOf(r)
				if (x.last || c.Zone == Battlefield && (on(c.Att) || was != nil && slices.Contains(was.Worn, g.ref(i)))) && fl.card(g, i, &x) {
					n++
				}
			}
			return
		}
	case "SacrificedThisTurn":
		return mine("Sacrificed", f)
	case "CardsDiscardedThisTurn":
		return mine("Discarded", f)
	case "LandsPlayed":
		fl := getFilter(ternary(f == "", "Card", f))
		if fl.err != nil {
			return nil
		}
		return player(func(g *Game, rc *rctx, p int) int {
			return g.past("LandPlayed", func(e *Event) bool {
				c := &g.S.Cards[e.Card.I]
				defer func(z Zone) { c.Zone = z }(c.Zone)
				c.Zone = e.From // where it was when it was played
				return e.Player == p && fl.card(g, e.Card.I, rc)
			})
		})
	case "SpellsCastThisTurn":
		return player(func(g *Game, _ *rctx, p int) int { return g.S.Players[p].Spells })
	case "CardNumAttacksThisTurn":
		return func(g *Game, _ *rctx, r Ref) int {
			return g.past("Attacks", func(e *Event) bool { return r.K == "c" && *e.Card == r })
		}
	case "AttackersDeclared":
		return mine("Attacks", f)
	case "NonCombatDamageDealtThisTurn":
		return player(func(g *Game, _ *rctx, p int) int {
			return g.pastSum("DamageDone", func(e *Event) bool { return *e.Target == PlayerRef(p) && !e.Combat })
		})
	case "DamageThisTurn":
		return player(func(g *Game, _ *rctx, p int) int { return g.hurt(p) })
	case "LifeLostLastTurn":
		return player(func(g *Game, _ *rctx, p int) int { return g.S.Players[p].LostWas })
	case "CreaturesInPlay":
		return player(func(g *Game, _ *rctx, p int) int { return g.countValid(&rctx{you: p}, "Creature.YouCtrl", Battlefield) })
	case "DomainPlayer":
		return player(func(g *Game, rc *rctx, p int) int { x := *rc; x.you = p; return getNumber("Count$Domain").f(g, &x) })
	case "OpponentsAttackedThisTurn", "OpponentsAttackedThisCombat":
		return player(func(g *Game, _ *rctx, p int) int {
			return g.sumFoes(p, func(q int) int {
				return min(1, g.past("Attacks", func(e *Event) bool { return e.Player == p && *e.Target == PlayerRef(q) }))
			})
		})
	case "TimesKicked", "CastTotalManaSpent", "Converge":
		if f != "" && k != "CastTotalManaSpent" {
			return nil
		}
		return func(g *Game, rc *rctx, r Ref) int {
			if r = g.asCard(r); r.K != "c" {
				return 0
			}
			c := g.S.Cards[r.I].Cast
			if l := g.lastOf(r); l != nil {
				c = l.Cast
			} else if c == nil {
				c = g.S.Cards[r.I].Was
			}
			if c == nil {
				return 0
			}
			switch k {
			case "TimesKicked":
				return c.kicks()
			case "Converge":
				return colorCount(c.Colors)
			}
			if f != "" {
				return c.from(f)
			}
			return c.Mana
		}
	case "CardNumTypes":
		return func(g *Game, rc *rctx, r Ref) int { return overRefs("CardTypes")(g, rc, []Ref{g.asCard(r)}) }
	}
	if c, ok := strings.CutPrefix(what, "Counters."); ok {
		return player(func(g *Game, _ *rctx, p int) int { return g.playerCounter(p, c) })
	}
	if c, ok := strings.CutPrefix(what, "HasProperty"); ok {
		fl := getFilter("Player." + c)
		if fl.err != nil || len(fl.uses) > 0 {
			return nil
		}
		return player(func(g *Game, rc *rctx, p int) int { return ternary(fl.player(g, p, rc), 1, 0) })
	}
	if z, ok := strings.CutPrefix(k, "Valid"); ok && f != "" { // cards a player has somewhere
		zs := []Zone{Battlefield}
		if z != "" {
			zs = nil
			for _, n := range strings.Split(z, ",") {
				if zoneNames[n] == NoZone {
					return nil
				}
				zs = append(zs, zoneNames[n])
			}
		}
		if getFilter(f).err != nil {
			return nil
		}
		return player(func(g *Game, rc *rctx, p int) (n int) {
			x := *rc
			x.you = p // "you" is that player here
			for _, z := range zs {
				n += len(g.matching(&x, f, z))
			}
			return
		})
	}
	return nil
}

// mark gives a player a lasting distinction.
func (g *Game) markPlayer(p int, what string, n int) {
	m := map[string]int{}
	for k, v := range g.S.Players[p].Marks {
		m[k] = v
	}
	m[what] = n
	g.S.Players[p].Marks = m
	g.touch()
	g.event(Event{Mode: "Mark", Player: p, Text: what, N: n})
}

// setVar stores an amount on a card for its other abilities.
func (g *Game) setVar(r Ref, name string, n int) {
	if r.K != "c" {
		return
	}
	x := g.note(r)
	m := map[string]int{}
	for k, v := range x.Vars {
		m[k] = v
	}
	m[name] = n
	x.Vars = m
}

// isIn reports whether a card is one of those a name stands for.
func (g *Game) isIn(rc *rctx, id int, who string) bool {
	return slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool { r = g.asCard(r); return r.K == "c" && r.I == id })
}

func creatureWords(c *Chars) (out []string) {
	for _, t := range c.Types {
		if creatureType(t) {
			out = append(out, t)
		}
	}
	return
}
