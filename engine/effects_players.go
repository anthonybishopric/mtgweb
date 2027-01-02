package engine

import (
	"slices"
	"strings"
)

// Effects about life, turns, and what a player has or is.

func init() {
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
	api("EndOfTurn", "AtEOT:Sacrifice|Exile|Destroy|Hand ConditionActivationLimit:cmp", func(g *Game, rc *rctx, a *Ability) {
		if v, ok := a.P["ConditionActivationLimit"]; ok { // how often this ability was activated this turn
			key := g.abilityKey(rc.src.I, g.DB.Get(rc.it.Def).Ability(rc.it.Parts[0].Key))
			if !compare(g, rc, g.S.Cards[rc.src.I].Used[key], v) {
				return
			}
		}
		g.atEnd(rc, a.P["AtEOT"], g.refs(g.permanents(rc, a, "Self")))
	})
	api("ExchangeLifeVariant", "Mode:Toughness|Power", func(g *Game, rc *rctx, a *Ability) { // a life total for the source's toughness
		if !g.onField(rc.src) || !g.Chars(rc.src.I).Is("Creature") {
			return
		}
		for _, p := range g.players(rc, a, "You") {
			c, life := g.Chars(rc.src.I), g.S.Players[p].Life
			e, n := Effect{Ref: rc.src, Set: true, P: life, T: c.BT}, c.P
			if a.P["Mode"] == "Toughness" {
				e.P, e.T, n = c.BP, life, c.T
			}
			g.setLife(p, n)
			g.addEffect(e, rc, a.cloneWith("Duration", "Permanent"))
		}
	})
	api("Balance", "Valid:valid Zone:Hand", func(g *Game, rc *rctx, a *Ability) { // down to as many as whoever has the fewest
		hand, f := a.P["Zone"] == "Hand", a.P.or("Valid", "Card")
		var has [MaxPlayers][]int
		for _, id := range slices.Clone(g.matching(rc, f, ternary(hand, Hand, Battlefield))) {
			p := ternary(hand, g.S.Cards[id].Owner, g.S.Cards[id].Ctrl)
			has[p] = append(has[p], id)
		}
		all := g.S.Around(g.S.Active)
		n := len(has[all[0]])
		for _, p := range all {
			n = min(n, len(has[p]))
		}
		for _, p := range all {
			k := len(has[p]) - n
			if k <= 0 {
				continue
			}
			if hand {
				for _, id := range g.chooseCards(p, has[p], k, k, "discard", g.name(rc.src.I)+": discard", true) {
					g.discard(id)
				}
				continue
			}
			can := g.sacrificeable(has[p], p)
			for _, id := range g.chooseCards(p, can, min(k, len(can)), k, "sacrifice", g.name(rc.src.I)+": sacrifice", true) {
				g.sacrifice(id)
			}
		}
	})
	api("AddPhase", "ExtraPhase:Combat|Upkeep|Beginning|End_of_Turn AfterPhase:EndCombat|Main2|Main1|End_of_Turn FollowedBy:Main2|Main NumPhases:num ExtraPhaseDelayedTrigger:trigs ExtraPhaseDelayedTriggerExecute:sub BeforeFirstPostCombatMainEnd", func(g *Game, rc *rctx, a *Ability) {
		then := map[string][]Phase{"Upkeep": {Upkeep}, "Beginning": {Untap, Upkeep, Draw}, "End of Turn": {End}}[a.P["ExtraPhase"]]
		if then == nil {
			then = []Phase{BeginCombat}
		}
		if a.P.has("FollowedBy") {
			then = append(then, Main2)
		}
		after := g.S.Phase
		if n, ok := a.P["AfterPhase"]; ok {
			after = phaseNamed[n]
		} else if after >= BeginCombat && after < EndCombat {
			after = EndCombat
		}
		with := 0
		if t := a.P["ExtraPhaseDelayedTrigger"]; t != "" {
			it := g.laterItem(rc, a)
			g.last(Lasting{Item: it, Trigs: []string{"V:" + t}, Once: true, Turn: g.S.Turn, Until: "eot", Extra: true})
			with = g.S.Lasting[len(g.S.Lasting)-1].ID
		}
		for range g.amount(rc, a.P.or("NumPhases", "1")) {
			g.S.More = append(g.S.More, Extra{After: after, Then: then, With: with})
			with = 0
		}
	})
	api("SkipPhase", "Step,Phase:Untap|Upkeep|Draw|Main1|Main2|BeginCombat|Combat|Main Duration:dur", func(g *Game, rc *rctx, a *Ability) {
		n := strings.Replace(a.P.or("Step", a.P["Phase"]), "Combat", "BeginCombat", 1)
		n = strings.Replace(n, "BeginBegin", "Begin", 1)
		for _, p := range g.players(rc, a, "You") {
			g.last(Lasting{Item: Item{Kind: "effect", Def: "rules", Src: rc.src, Ctrl: p, Eff: 1}, Repls: []string{"V:Skip" + n}, Once: !a.P.has("Duration"), Until: ternary(a.P.has("Duration"), "eot", "perm")})
		}
	})
	api("SkipTurn", "NumTurns:num", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.S.Players[p].Skip += g.amount(rc, a.P.or("NumTurns", "1"))
		}
	})
	api("EndTurn", "Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		s := g.S
		exileStack(g, rc)
		s.Stack, s.Gone, s.Waiting, s.Attacks, s.Fell, s.More, s.Queue, s.Lead = nil, nil, nil, nil, nil, nil, nil, nil
		s.Phase, s.Began = Cleanup, false
	})
	api("EndCombatPhase", "Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		exileStack(g, rc)
		g.S.Stack, g.S.Waiting = nil, nil
		g.S.Attacks, g.S.Fell, g.S.Phase = nil, nil, EndCombat
	})
	api("BecomeMonarch", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.takeTitle(p, rc.src, "monarch")
		}
	})
	api("TakeInitiative", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.takeTitle(p, rc.src, "initiative")
		}
	})
	api("Venture", "Dungeon:text", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.venture(p, rc.src, strings.ToLower(a.P["Dungeon"]))
		}
	})
	effects["Venture"].spec["Dungeon"] = "Undercity"
	api("RingTemptsYou", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.tempt(p, rc.src)
		}
	})
	api("Radiation", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.playerCounters(p, "RAD", g.amount(rc, a.P.or("Num", "1")))
		}
	})
	api("DayTime", "Value:Day|Night|Switch", func(g *Game, rc *rctx, a *Ability) {
		d := strings.ToLower(a.P["Value"])
		if d == "switch" {
			d = ternary(g.S.Day == "night", "day", "night")
		}
		g.setDay(d)
	})
}

// nextTo is the player beside another one: to the left, or to the right.
func (g *Game) nextTo(p, right int) int {
	around := g.S.Around(p)
	return around[ternary(right > 0, len(around)-1, min(1, len(around)-1))]
}

func exileStack(g *Game, rc *rctx) { // all spells are exiled, this one too
	for _, it := range g.S.Stack {
		if it.Kind == "spell" {
			g.put(it.Src.I, Exile, false)
		}
	}
	if g.S.Cards[rc.src.I].Zone == StackZone {
		g.put(rc.src.I, Exile, false)
	}
}
