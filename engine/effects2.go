package engine

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// This file holds the effects behind particular mechanics, most of which came
// in with one set or another. effects.go has the common ones.

// shorthand rewrites the parameters of effects that stand for a longer line, as
// the script is parsed.
var shorthand = map[string]func(d *CardDef, p Params){
	"Earthbend": func(_ *CardDef, p Params) {
		p["ValidTgts"], p["TgtPrompt"] = "Land.YouCtrl", "Choose a land you control"
	},
	"PutCounter": func(d *CardDef, p Params) {
		if p.has("EachFromSource") || p.has("EachExistingCounter") {
			delete(p, "CounterType")
		}
		if n, ok := p["Support"]; ok {
			delete(p, "Support")
			p["ValidTgts"] = ternary(d.IsPermanent(), "Creature.Other", "Creature")
			p["TargetMin"], p["TargetMax"], p["CounterType"], p["CounterNum"] = "0", n, "P1P1", "1"
		}
		if !p.has("EachExistingCounter") && p["CounterType"] == "" && p["CounterTypes"] == "" && !p.has("SharedKeywords") && !p.has("EachFromSource") && !p.has("Monstrosity") {
			p["CounterType"] = "P1P1"
		}
	},
	"AddPhase": func(d *CardDef, p Params) { // what its trigger does is written here rather than there
		n, ok := p["ExtraPhaseDelayedTrigger"]
		if do := p["ExtraPhaseDelayedTriggerExecute"]; ok && do != "" && !strings.Contains(d.SVars[n], "Execute$") {
			d.SVars[n] += " | Execute$ " + do
		}
	},
	"ChooseType": func(_ *CardDef, p Params) { p["Type"] = strings.ReplaceAll(p["Type"], " ", "_") },
	"StoreSVar": func(d *CardDef, p Params) {
		x := p["Expression"]
		switch p["Type"] {
		case "Number":
			p["VarIs"] = x
		case "Count":
			p["VarIs"] = "Count$" + x
		case "CountSVar", "Calculate":
			n, op, ok := strings.Cut(x, "/")
			if body, has := d.SVars[n]; has && ok && !strings.HasPrefix(body, "Number$") && !strings.Contains(body, "/") && strings.Contains(body, "$") {
				p["VarIs"] = body + "/" + op
			} else if ok {
				p["VarIs"] = "SVar$" + x
			} else {
				p["VarIs"] = x
			}
		case "Targeted", "Remembered", "Triggered", "Sacrificed", "Paid":
			p["VarIs"] = p["Type"] + "$" + x
		default:
			p["VarIs"] = "unknown " + p["Type"]
		}
		delete(p, "Expression")
		delete(p, "Type")
	},
}

// implicit are the tokens that effects make without naming them.
var implicit = map[string][]string{
	"Investigate": {"c_a_clue_draw"}, "Amass": {"b_0_0_zombie_army", "b_0_0_orc_army", "b_0_0_sliver_army", "b_0_0_goblin_army", "b_0_0_army"},
	"Recruit": {"w_1_1_human_soldier"}, "Endure": {"w_x_x_spirit"}, "Empower": {"u_empower_jace"}, "Incubate": {"incubator_c_0_0_a_phyrexian"},
	"TakeInitiative": {"undercity"}, "Venture": append([]string{"undercity"}, dungeons...),
}

func title(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func init() {
	api("RollDice", "Sides,Amount:num ResultSubAbilities:ranges ResultSVar,ChosenSVar,OtherSVar:text Modifier:num MaxRollsResults,EvenOddResults,RememberHighestPlayer", (*Game).rollDice)
	api("ChaosEnsues", "", func(*Game, *rctx, *Ability) {}) // which takes planes
	api("Vote", "Choices:subs VotePlayer:Player|Other StoreVoteNum VoteTiedAbility,VoteSubAbility:sub RememberVotedObjects EachVote Secretly VoteCard:valid Zone:zone UpTo", (*Game).vote)
	api("ChangeX", "Value:text", func(g *Game, rc *rctx, a *Ability) { // X of a spell or ability becomes something else
		for _, r := range g.subjects(rc, a, "TriggeredSpellAbility") {
			it := g.item(r)
			if it == nil {
				continue
			}
			x := it.X * 2
			if v := a.P["Value"]; !strings.HasSuffix(v, ">Count$xPaid/Twice") {
				x = g.amount(rc, v)
			}
			if it.X = x; it.Kind == "spell" {
				g.S.Cards[it.Src.I].X = x
			}
			g.touch()
		}
	})
	api("Ripple", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P["Num"])
		top := g.top(rc.you, n)
		if len(top) == 0 || !g.yes(rc.you, "may", fmt.Sprintf("%s: reveal the top %d cards of your library?", g.name(rc.src.I), n), rc.src, false) {
			return
		}
		name := g.name(rc.src.I)
		for _, r := range g.defined(rc, "TriggeredCard") {
			name = g.name(r.I)
		}
		g.reveal(rc.you, top, 0)
		w, left := way{How: "free"}, slices.Clone(top)
		for {
			can := slices.DeleteFunc(slices.Clone(left), func(id int) bool { return g.name(id) != name || !g.castableNow(rc.you, id, w) })
			pick := g.chooseCards(rc.you, can, 0, min(1, len(can)), "play", "Ripple: cast a spell without paying its mana cost", false)
			if len(pick) == 0 {
				break
			}
			left = remove(left, pick[0])
			if !g.attempt(func() { g.cast(rc.you, pick[0], w, false) }) {
				left = append(left, pick[0])
				break
			}
		}
		for _, id := range left {
			g.put(id, Library, true)
		}
	})
	api("VillainousChoice", "Choices:subs", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.trigger(Event{Mode: "FacesDilemma", Player: p})
		}
		effects["GenericChoice"].run(g, rc, a.cloneWith("TempRemember", "Chooser"))
	})
	api("Discover", "Num:num Cascade RememberDiscovered", (*Game).discover)
	api("NameCard", "ValidCards:valid ChooseFromList,SelectPrompt:text AtRandom", func(g *Game, rc *rctx, a *Ability) {
		if a.P.is("AtRandom") {
			if l := slices.DeleteFunc(names(a.P["ChooseFromList"]), func(k string) bool { return !g.DB.Has(k) }); len(l) > 0 {
				g.note(rc.src).Name = l[g.S.rand(len(l))]
				return
			}
			g.note(rc.src).Name = g.anyCard(rc, a.P.or("ValidCards", "Card"))
			return
		}
		for _, p := range g.players(rc, a, "You") {
			opts := names(a.P["ChooseFromList"])
			name := ""
			if len(opts) == 0 {
				name = g.nameCard(p, a.P.or("ValidCards", "Card"), rc)
			} else {
				name = opts[g.chooseN(p, "name", g.name(rc.src.I)+": name a card", rc.src, opts)]
			}
			if name != "" {
				g.event(Event{Mode: "Named", Card: refp(rc.src), Player: p, Text: name})
				if was := g.notes(rc.src).Name; a.P["Defined"] == "ChosenPlayer" && was != "" && was != name { // one each
					name = was + "\n" + name
				}
				g.note(rc.src).Name = name
			}
		}
	})
	api("Goad", "NoLonger Duration:dur RememberGoaded", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			if a.P.is("NoLonger") {
				for i := range g.S.Effects {
					if e := &g.S.Effects[i]; e.Ref == g.ref(id) {
						e.KW &^= Goaded
					}
				}
				g.touch()
				continue
			}
			g.addEffect(Effect{Ref: g.ref(id), KW: Goaded}, rc, a.cloneWith("Duration", a.P.or("Duration", "UntilYourNextTurn")))
			if a.P.is("RememberGoaded") {
				g.remember(rc, g.ref(id))
			}
		}
	})
	api("Detain", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			g.addEffect(Effect{Ref: g.ref(id), KW: Detained | CantAttack | CantBlock}, rc, a.cloneWith("Duration", "UntilYourNextTurn"))
		}
	})
	api("Myriad", "", func(g *Game, rc *rctx, a *Ability) { // a copy for each opponent who is not the one it attacks
		def, fx := g.copiedFrom(rc.src)
		var made []int
		for _, p := range g.S.Foes(rc.you) {
			if at := PlayerRef(p); !slices.Contains(g.defender(rc, true), at) && g.yes(rc.you, "may", g.name(rc.src.I)+": attack "+g.S.Players[p].Name+" with a copy?", rc.src, false) {
				made = append(made, g.makeTokens(def, 1, rc.you, enterOpts{tapped: true, attacked: true, at: &at, fx: fx})...)
			}
		}
		g.atEnd(rc, "ExileCombat", g.refs(made))
	})
	api("Clash", "WinSubAbility,OtherwiseSubAbility:sub", func(g *Game, rc *rctx, a *Ability) {
		opp := g.pickFoe(rc.you, g.name(rc.src.I)+": clash with whom?", rc.src)
		score := [MaxPlayers]int{-1, -1, -1, -1}
		for _, p := range []int{rc.you, opp} {
			if top := g.top(p, 1); len(top) > 0 {
				g.reveal(p, top, 0)
				score[p] = g.CMC(top[0])
				if g.yes(p, "bottom", "Put "+g.name(top[0])+" on the bottom of your library?", rc.src, false) {
					g.put(top[0], Library, true)
				}
			}
		}
		won := score[rc.you] > score[opp]
		g.trigger(Event{Mode: "Clashed", Player: rc.you, Combat: won})
		g.trigger(Event{Mode: "Clashed", Player: opp, Combat: score[opp] > score[rc.you]})
		if k := a.P[ternary(won, "WinSubAbility", "OtherwiseSubAbility")]; k != "" {
			g.runSub(rc, "V:"+k)
		}
	})
	api("Phases", "AllValid:valid RememberAffected AnyNumber", func(g *Game, rc *rctx, a *Ability) {
		var ids []int
		if f, ok := a.P["AllValid"]; ok {
			ids = g.matching(rc, f, Battlefield)
		} else {
			ids = g.permanents(rc, a, "Self")
		}
		if a.P.is("AnyNumber") {
			ids = g.chooseCards(rc.you, ids, 0, len(ids), "card", g.name(rc.src.I)+": choose what phases out", false)
		}
		if a.P.is("RememberAffected") {
			g.remember(rc, g.refs(ids)...)
		}
		g.phaseOut(ids)
	})
	api("ChooseSource", "Choices:valid RememberChosen", func(g *Game, rc *rctx, a *Ability) {
		f := strings.TrimSuffix(a.P.or("Choices", "Card"), ",Emblem")
		rs := g.refs(slices.Concat(g.matching(rc, f, Battlefield), g.matching(rc, f, StackZone)))
		for i := range g.S.Stack { // and what an ability came from, wherever that is now
			r := g.S.Stack[i].Src
			if r.K != "c" || slices.Contains(rs, r) {
				continue
			}
			as := *rc
			if as.last = g.lastOf(r) != nil; (as.last || g.S.Cards[r.I].Z == r.Z) && getFilter(f).card(g, r.I, &as) {
				rs = append(rs, r)
			}
		}
		if len(rs) > 0 {
			got := g.chooseRef(Decision{Player: rc.you, Why: "card", Prompt: g.name(rc.src.I) + ": choose a source of damage", Min: 1, Max: 1, Harm: true}, rs)
			g.note(rc.src).Cards = got
			if a.P.is("RememberChosen") {
				g.remember(rc, got...)
			}
		}
	})
	api("MustBlock", "DefinedAttacker:who Duration:dur Choices:valid BlockAllDefined", func(g *Game, rc *rctx, a *Ability) {
		for _, atk := range g.defined(rc, a.P.or("DefinedAttacker", "Self")) {
			for _, id := range g.permanents(rc, a, "Targeted") {
				if atk.K == "c" {
					g.addEffect(Effect{Ref: g.ref(id), Blk: refp(g.ref(atk.I))}, rc, a)
				}
			}
		}
	})
	api("BecomesBlocked", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			if i := g.attackIndex(id); i >= 0 && !g.S.Attacks[i].Blocked {
				g.S.Attacks[i].Blocked = true
				g.fire(Event{Mode: "AttackerBlocked", Card: refp(g.ref(id)), Player: g.S.Active})
			}
		}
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
	clear := func(g *Game, rc *rctx) { // all spells are exiled, this one too
		for _, it := range g.S.Stack {
			if it.Kind == "spell" {
				g.put(it.Src.I, Exile, false)
			}
		}
		if g.S.Cards[rc.src.I].Zone == StackZone {
			g.put(rc.src.I, Exile, false)
		}
	}
	api("EndTurn", "Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		s := g.S
		clear(g, rc)
		s.Stack, s.Gone, s.Waiting, s.Attacks, s.Fell, s.More, s.Queue, s.Lead = nil, nil, nil, nil, nil, nil, nil, nil
		s.Phase, s.Began = Cleanup, false
	})
	api("EndCombatPhase", "Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		clear(g, rc)
		g.S.Stack, g.S.Waiting = nil, nil
		g.S.Attacks, g.S.Fell, g.S.Phase = nil, nil, EndCombat
	})
	api("Bookkeeping", "RememberObjects,ForgetObjects,ImprintCards,ForgetImprinted:who RememberAll:valid RememberZone:zone NoteNumber:num NoteCards:Self NoteCardsFor,ClearNotedCardsFor:text", func(g *Game, rc *rctx, a *Ability) {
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
	})
	const down = "Amount:num RememberManifested,RememberCloaked,Shuffle DefinedPlayer:who Choices:valid ChoiceZone:zone"
	faceDown := func(cloak bool) func(g *Game, rc *rctx, a *Ability) {
		return func(g *Game, rc *rctx, a *Ability) {
			n := g.amount(rc, a.P.or("Amount", "1"))
			who := []int{rc.you}
			if v, ok := a.P["DefinedPlayer"]; ok {
				who = nil
				for _, r := range g.playersOf(rc, g.defined(rc, v), false) {
					who = append(who, r.I)
				}
			}
			for _, p := range who {
				ids := g.top(p, n)
				if f, ok := a.P["Choices"]; ok {
					can := g.matching(rc, f, zoneNames[a.P.or("ChoiceZone", "Hand")])
					ids = g.chooseCards(p, can, min(n, len(can)), n, "card", g.name(rc.src.I)+": choose a card to put onto the battlefield face down", false)
				} else if d := a.P["Defined"]; d != "" && d != "TopOfLibrary" {
					ids = nil
					for _, r := range g.defined(rc, d) {
						if r.K == "c" {
							ids = append(ids, r.I)
						}
					}
					if a.P.is("Shuffle") {
						ids = g.random(ids, len(ids))
					}
				}
				rs := g.manifest(p, ids, cloak)
				if a.P.is("RememberManifested") || a.P.is("RememberCloaked") {
					g.remember(rc, rs...)
				}
			}
		}
	}
	api("Manifest", down, faceDown(false))
	api("Cloak", down, faceDown(true))
	api("ManifestDread", "DefinedPlayer:who RememberManifested Amount:num", func(g *Game, rc *rctx, a *Ability) {
		for _, r := range g.defined(rc, a.P.or("DefinedPlayer", a.P.or("Defined", "You"))) {
			if r.K != "p" {
				continue
			}
			p := r.I
			for range g.amount(rc, a.P.or("Amount", "1")) {
				top := g.top(p, 2)
				if len(top) == 0 {
					continue
				}
				g.reveal(p, top, p+1)
				pick := g.chooseCards(p, top, 1, 1, "take", "Manifest dread: choose a card to manifest", false)
				rs := g.manifest(p, pick, false)
				var gone []Ref
				for _, id := range top {
					if id != pick[0] {
						if g.put(id, Graveyard, false); g.S.Cards[id].Zone == Graveyard {
							gone = append(gone, g.ref(id))
						}
					}
				}
				if a.P.is("RememberManifested") {
					g.remember(rc, rs...)
				}
				g.trigger(Event{Mode: "ManifestDread", Player: p, Cards: gone})
			}
		}
	})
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
	api("AlterAttribute", "Attributes:text Activate Optional:optional RememberTarget:text", func(g *Game, rc *rctx, a *Ability) {
		on := a.P["Activate"] != "False"
		for _, r := range g.subjects(rc, a, "Self") {
			if r.K != "c" || g.S.Cards[r.I].Z != r.Z || !g.optional(rc, a, rc.you) {
				continue
			}
			c := &g.S.Cards[r.I]
			for _, w := range names(a.P["Attributes"]) {
				if w == "Saddled" {
					g.addEffect(Effect{Ref: r, KW: Saddled}, rc, a)
					g.fire(Event{Mode: "BecomesSaddled", Card: refp(r), Player: c.Ctrl})
					continue
				}
				w = strings.ToLower(w)
				if c.marked(w) == on || w == "prepared" && g.def(r.I).AltMode != "Prepare" {
					continue
				}
				c.mark(w, on)
				g.touch()
				g.event(Event{Mode: "Mark", Card: refp(r), Player: c.Ctrl, Text: ternary(on, w, "not "+w)})
				switch w {
				case "solved":
					g.trigger(Event{Mode: "CaseSolved", Card: refp(r), Player: rc.you})
				case "plotted":
					c.Since = g.S.Turn
					g.trigger(Event{Mode: "BecomesPlotted", Card: refp(r), Player: rc.you})
				}
			}
		}
	})
	effects["AlterAttribute"].spec["Attributes"] = "Prepared|Suspected|Solved|Plotted|Suspect|Harnessed|Saddled"
	api("Haunt", "", func(g *Game, rc *rctx, a *Ability) {
		ts := targets(rc, rc.part, "c")
		if c := &g.S.Cards[rc.src.I]; len(ts) == 0 || c.Zone != Graveyard || c.Z > rc.src.Z+1 {
			return
		}
		if g.put(rc.src.I, Exile, false); g.S.Cards[rc.src.I].Zone == Exile {
			g.note(g.ref(rc.src.I)).Imp = ts
		}
	})
	api("ChooseDirection", "", func(g *Game, rc *rctx, a *Ability) {
		g.setVar(rc.src, "direction", g.chooseN(rc.you, "direction", g.name(rc.src.I)+": choose a direction", rc.src, []string{"Left", "Right"}))
	})
	api("Airbend", "", func(g *Game, rc *rctx, a *Ability) {
		for _, r := range g.subjects(rc, a, "Self") {
			if it := g.item(r); it != nil && it.Kind == "spell" {
				n := it.ID
				r = it.Src
				g.S.Stack = slices.DeleteFunc(slices.Clone(g.S.Stack), func(x Item) bool { return x.ID == n })
			}
			if r.K != "c" || g.S.Cards[r.I].Z != r.Z {
				continue
			}
			g.put(r.I, Exile, false)
			if g.S.Cards[r.I].Zone == Exile {
				g.moved(rc, a, g.ref(r.I), Battlefield)
				g.last(Lasting{Item: Item{Kind: "effect", Def: "rules", Src: rc.src, Ctrl: g.S.Cards[r.I].Owner, Own: []Ref{g.ref(r.I)}, Eff: 1}, Stats: []string{"V:Airbent"}, Until: "perm"})
			}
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
	api("Endure", "Num:num", func(g *Game, rc *rctx, a *Ability) {
		n := g.amount(rc, a.P.or("Num", "1"))
		for _, r := range g.subjects(rc, a, "Self") {
			if n <= 0 || r.K != "c" {
				continue
			}
			p := g.ctrlLast(r)
			if g.onField(r) && g.chooseN(p, "mode", g.name(r.I)+" endures "+strconv.Itoa(n), r, []string{fmt.Sprintf("Put %d +1/+1 counters on it", n), fmt.Sprintf("Create a %d/%d Spirit", n, n)}) == 0 {
				g.addCounters(r.I, "P1P1", n)
				continue
			}
			g.makeTokens(TokenKey("w_x_x_spirit"), 1, p, enterOpts{fx: []Effect{{Copy: true, Set: true, Until: "perm", P: n, T: n}}})
		}
	})
	api("Recruit", "", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			g.draw(p, 1)
			for _, id := range g.chooseCards(p, g.S.Players[p].Hand, 1, 1, "discard", "Recruit: discard a card", true) {
				land := g.def(id).Is("Land")
				g.discard(id)
				if !land {
					g.makeTokens(TokenKey("w_1_1_human_soldier"), 1, p, enterOpts{})
				}
			}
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
	api("Incubate", "Amount,Times:num", func(g *Game, rc *rctx, a *Ability) {
		who := rc.you
		for _, p := range g.players(rc, a, "You") {
			who = p
		}
		for range g.amount(rc, a.P.or("Times", "1")) {
			g.makeTokens(TokenKey("incubator_c_0_0_a_phyrexian"), 1, who, enterOpts{counters: map[string]int{"P1P1": g.amount(rc, a.P.or("Amount", "1"))}})
		}
	})
	api("ProtectionAll", "Gains:gains Choices:gains ValidCards,ValidPlayers:valid Duration:dur", func(g *Game, rc *rctx, a *Ability) {
		text := g.protections(rc, a)
		for _, id := range slices.Clone(g.matching(rc, a.P.or("ValidCards", "Card.!inRealZoneBattlefield"), Battlefield)) {
			g.addEffect(Effect{Ref: g.ref(id), Text: text}, rc, a)
		}
		if f, ok := a.P["ValidPlayers"]; ok {
			for p := range g.S.Players {
				if getFilter(f).player(g, p, rc) {
					g.addEffect(Effect{Ref: PlayerRef(p), Text: text}, rc, a)
				}
			}
		}
	})
	api("AddOrRemoveCounter", "CounterType:counter CounterNum:num DefinedPlayer:who EachExistingCounter Optional:optional", func(g *Game, rc *rctx, a *Ability) {
		p := rc.you
		for _, r := range g.defined(rc, a.P["DefinedPlayer"]) {
			p = r.I
		}
		n := g.amount(rc, a.P.or("CounterNum", "1"))
		for _, r := range g.subjects(rc, a, "Self") {
			if r.K != "c" || g.S.Cards[r.I].Z != r.Z || !g.optional(rc, a, p) {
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
	})
	api("DigMultiple", "SourceZone:Library DigNum:num ChangeValid:valid Reveal,RestRandomOrder Optional:optional DestinationZone,DestinationZone2:zone RememberChanged LibraryPosition:libpos ChooseAmount:never", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			top := g.top(p, g.amount(rc, a.P["DigNum"]))
			g.reveal(p, top, ternary(a.P.is("Reveal"), 0, p+1))
			var got []int
			for _, kind := range strings.Split(a.P["ChangeValid"], ",") {
				var can []int
				for _, id := range top {
					if !slices.Contains(got, id) && getFilter(kind).card(g, id, rc) {
						can = append(can, id)
					}
				}
				got = append(got, g.chooseCards(p, can, ternary(a.P.has("Optional"), 0, min(1, len(can))), 1, "search", g.name(rc.src.I)+": take a card ("+strings.TrimPrefix(kind, "Card.")+")", false)...)
			}
			for _, id := range top {
				if slices.Contains(got, id) {
					if to := zoneNames[a.P.or("DestinationZone", "Hand")]; to == Battlefield {
						g.enter(id, p, enterOpts{})
					} else {
						g.put(id, to, false)
					}
					if a.P.is("RememberChanged") {
						g.remember(rc, g.ref(id))
					}
				} else {
					g.put(id, zoneNames[a.P.or("DestinationZone2", "Library")], true)
				}
			}
			if a.P.is("RestRandomOrder") {
				g.forget(slices.DeleteFunc(top, func(id int) bool { return slices.Contains(got, id) }))
			}
		}
	})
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
	api("StoreSVar", "SVar:text VarIs:num", func(g *Game, rc *rctx, a *Ability) { g.setVar(rc.src, a.P["SVar"], g.amount(rc, a.P["VarIs"])) })
	api("Meld", "Name,Primary,Secondary,SecondaryType:text Tapped Attacking", (*Game).meld)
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
	api("Seek", "Type,Types:valid Num:num RememberFound,ImprintFound", func(g *Game, rc *rctx, a *Ability) {
		for _, p := range g.players(rc, a, "You") {
			kinds := []string{a.P.or("Type", "Card")}
			if v, ok := a.P["Types"]; ok {
				kinds = strings.Split(v, ",")
			}
			for _, k := range kinds {
				var can []int
				for _, id := range g.S.Players[p].Library {
					if getFilter(k).card(g, id, rc) {
						can = append(can, id)
					}
				}
				for _, id := range g.random(can, g.amount(rc, a.P.or("Num", "1"))) {
					g.put(id, Hand, false)
					if a.P.is("RememberFound") {
						g.remember(rc, g.ref(id))
					}
					if a.P.is("ImprintFound") {
						g.imprint(rc, g.ref(id))
					}
				}
			}
		}
	})
	api("ManaReflected", "ColorOrType:Color|Type Valid:text ReflectProperty:Is|Produce|Produced Amount:num RestrictValid:restrict", func(g *Game, rc *rctx, a *Ability) {
		units := g.makes(rc, a)
		for _, p := range g.players(rc, a, "You") {
			if oneColor(a, nil, units) {
				units = g.sameColor(p, rc.src, units)
			}
			g.addUnits(p, rc.src, units)
		}
	})
	nothing := func(*Game, *rctx, *Ability) {}
	api("PermanentCreature", "", nothing) // the line only says what else the spell costs
	api("PermanentNoncreature", "", nothing)
	api("Bond", "ValidCards:valid", func(g *Game, rc *rctx, a *Ability) {
		if !g.onField(rc.src) || g.S.Cards[rc.src.I].Pair != nil {
			return
		}
		if ids := g.matching(rc, a.P["ValidCards"], Battlefield); len(ids) > 0 {
			x := g.chooseCards(rc.you, ids, 1, 1, "card", "Soulbond: pair with", false)[0]
			g.S.Cards[rc.src.I].Pair, g.S.Cards[x].Pair = refp(g.ref(x)), refp(rc.src)
			g.touch()
		}
	})
	api("ClassLevelUp", "", func(g *Game, rc *rctx, a *Ability) {
		if g.onField(rc.src) {
			n := g.notes(rc.src).Vars["class"] + 1
			g.setVar(rc.src, "class", n)
			g.touch()
			g.fire(Event{Mode: "ClassLevelGained", Card: refp(rc.src), Player: rc.you, N: n + 1})
		}
	})
	api("UnlockDoor", "Mode:Unlock|LockOrUnlock Choices:valid", func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Targeted")
		if f, ok := a.P["Choices"]; ok {
			if ids = g.matching(rc, f, Battlefield); len(ids) > 1 {
				ids = g.chooseCards(rc.you, ids, 1, 1, "card", "Unlock a door of", false)
			}
		}
		for _, id := range ids {
			closed := g.locked(id)
			var labels []string
			for _, n := range closed {
				labels = append(labels, "Unlock "+g.door(id, n).Name)
			}
			if a.P["Mode"] == "LockOrUnlock" {
				for n := 1; n <= 2; n++ {
					if !slices.Contains(closed, n) {
						closed, labels = append(closed, -n), append(labels, "Lock "+g.door(id, n).Name)
					}
				}
			}
			if len(closed) == 0 {
				continue
			}
			n := closed[0]
			if len(closed) > 1 {
				n = closed[g.chooseN(rc.you, "mode", g.name(id), g.ref(id), labels)]
			}
			if n > 0 {
				g.unlock(id, n)
				continue
			}
			c := &g.S.Cards[id]
			c.mark(fmt.Sprint("door", -n), false)
			if c.marked(fmt.Sprint("door", 3+n)) && c.As == "" {
				c.Side = 2 + n
			}
			g.touch()
		}
	})
	api("DayTime", "Value:Day|Night|Switch", func(g *Game, rc *rctx, a *Ability) {
		d := strings.ToLower(a.P["Value"])
		if d == "switch" {
			d = ternary(g.S.Day == "night", "day", "night")
		}
		g.setDay(d)
	})
	api("ReplaceMana", "ReplaceType:text ReplaceMana:text ReplaceColor:text ReplaceAmount:num ReplaceOnly:text", nothing) // see produced
	effects["ReplaceMana"].spec["ReplaceType"] = "W|U|B|R|G|C|Red|Any"
	effects["ReplaceMana"].spec["ReplaceMana"] = "W|U|B|R|G|C|Any"
	effects["ReplaceMana"].spec["ReplaceColor"] = "W|U|B|R|G|C|Any"
	effects["ReplaceMana"].spec["ReplaceOnly"] = "W|U|B|R|G|C"
	api("ReplaceSplitDamage", "DamageTarget:who VarName:num", func(g *Game, rc *rctx, a *Ability) {
		e := rc.it.rep
		if e == nil {
			return
		}
		for _, r := range g.defined(rc, a.P["DamageTarget"]) {
			n := g.nextDamage(rc, g.amount(rc, a.P.or("VarName", "1")))
			n = min(e.N, n)
			if n <= 0 || r.K == "c" && !g.onField(r) || r == *e.Target {
				continue
			}
			g.useUp(rc, g.amount(rc, a.P.or("VarName", "1")), n)
			e.N -= n
			e.upd = e.N > 0
			g.damage(*e.Source, r, n, e.Combat)
			return
		}
		e.upd = true
	})
	api("TapOrUntapAll", "ValidCards:valid ValidMessage:text", func(g *Game, rc *rctx, a *Ability) {
		ids := g.matching(rc, a.P["ValidCards"], Battlefield)
		if a.P.has("ValidTgts") {
			ps := g.players(rc, a, "You")
			ids = slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return !slices.Contains(ps, g.S.Cards[id].Ctrl) })
		}
		tap := g.chooseN(rc.you, "mode", g.name(rc.src.I), rc.src, []string{"Tap", "Untap"}) == 0
		for _, id := range ids {
			if tap {
				g.tap(id)
			} else {
				g.untap(id)
			}
		}
	})
	api("Cascade", "", func(g *Game, rc *rctx, a *Ability) { g.discover(rc, a) })
	delete(effects, "Cascade")
}

// nextDamage is what is left of a lasting effect about the next n damage.
func (g *Game) nextDamage(rc *rctx, n int) int {
	for _, l := range g.S.Lasting {
		if rc.it.Eff != 0 && l.ID == rc.it.Eff {
			return max(0, n-l.Used)
		}
	}
	return n
}

// useUp takes k away from it. When nothing is left, the effect is over.
func (g *Game) useUp(rc *rctx, n, k int) {
	for i := range g.S.Lasting {
		if l := &g.S.Lasting[i]; rc.it.Eff != 0 && l.ID == rc.it.Eff {
			if l.Used += k; l.Used >= n {
				g.S.Lasting = slices.Delete(slices.Clone(g.S.Lasting), i, i+1)
			}
			return
		}
	}
}

func (g *Game) rollDice(rc *rctx, a *Ability) {
	sides := g.amount(rc, a.P.or("Sides", "6"))
	mod := g.amount(rc, a.P.or("Modifier", "0"))
	n := max(1, g.amount(rc, a.P.or("Amount", "1")))
	if a.P.has("Amount") && g.amount(rc, a.P["Amount"]) <= 0 {
		return
	}
	var best []Ref // who rolled the most
	most := math.MinInt
	for _, p := range g.players(rc, a, "You") {
		sum := 0
		var rolls []int
		e := Event{Mode: "RollDice", Player: p, N: n}
		if !g.replace(&e) {
			continue
		}
		for range min(e.N, 40) {
			rolls = append(rolls, g.S.rand(max(1, sides))+1+mod)
		}
		for range min(e.Item, len(rolls)-1) { // as if it had not been rolled
			i := slices.Index(rolls, slices.Min(rolls))
			rolls = slices.Delete(rolls, i, i+1)
		}
		even, top := 0, 0
		for _, r := range rolls {
			sum += r
			even += ternary(r%2 == 0, 1, 0)
			top += ternary(r == sides, 1, 0)
			g.fire(Event{Mode: "RolledDie", Player: p, N: r, Item: sides})
		}
		g.trigger(Event{Mode: "RolledDieOnce", Player: p, N: sum, Item: sides})
		if v := a.P["ChosenSVar"]; v != "" && len(rolls) == 2 {
			i := g.chooseN(p, "number", g.name(rc.src.I)+": choose a result", rc.src, []string{strconv.Itoa(rolls[0]), strconv.Itoa(rolls[1])})
			g.setVar(rc.src, v, rolls[i])
			g.setVar(rc.src, a.P.or("OtherSVar", "Other"), rolls[1-i])
		}
		if v := a.P["ResultSVar"]; v != "" {
			g.setVar(rc.src, v, sum)
		}
		if a.P.is("EvenOddResults") {
			g.setVar(rc.src, "EvenResults", even)
			g.setVar(rc.src, "OddResults", len(rolls)-even)
		}
		if a.P.is("MaxRollsResults") {
			g.setVar(rc.src, "MaxRolls", top)
		}
		if sum > most {
			best, most = nil, sum
		}
		if sum == most {
			best = append(best, PlayerRef(p))
		}
		for _, r := range rolls {
			if k := inRange(a.P["ResultSubAbilities"], r); k != "" {
				g.runSub(rc, "V:"+k)
			}
		}
	}
	if a.P.is("RememberHighestPlayer") {
		g.remember(rc, best...)
	}
}

// inRange finds the effect for a number in "1-9:Low,10-20:High,Else:Other".
func inRange(s string, n int) string {
	for _, w := range strings.Split(s, ",") {
		r, k, _ := strings.Cut(strings.TrimSpace(w), ":")
		lo, hi, ok := strings.Cut(r, "-")
		a, err := strconv.Atoi(lo)
		b := a
		if ok {
			b, _ = strconv.Atoi(hi)
		}
		if r == "Else" || err == nil && n >= a && n <= b {
			return k
		}
	}
	return ""
}

func (g *Game) vote(rc *rctx, a *Ability) {
	if a.P.has("VoteCard") {
		g.voteCard(rc, a)
		return
	}
	if a.P.has("VotePlayer") {
		g.votePlayer(rc, a)
		return
	}
	keys := names(a.P["Choices"])
	var labels []string
	for _, k := range keys {
		labels = append(labels, a.Def.Ability("V:"+k).P.or("SpellDescription", k))
	}
	var chose []string // who voted for what
	count, by := make([]int, len(keys)), make([][]Ref, len(keys))
	order := g.S.Around(rc.you)
	ps := g.players(rc, a, "Player")
	for _, p := range order {
		if slices.Contains(ps, p) {
			for k := range 1 + g.mustVote(p) + g.moreVotes(p) {
				opts := labels
				if k > g.mustVote(p) {
					opts = append(slices.Clone(labels), "Do not vote again")
				}
				i := g.chooseN(p, "vote", g.name(rc.src.I)+": vote", rc.src, opts)
				if i == len(labels) {
					break
				}
				count[i]++
				chose = append(chose, fmt.Sprint(p, ":", i))
				by[i] = append(by[i], PlayerRef(p))
				g.event(Event{Mode: "Voted", Player: p, Text: labels[i]})
			}
		}
	}
	g.trigger(Event{Mode: "Vote", Player: rc.you, Text: strings.Join(chose, " ")})
	if a.P.is("EachVote") { // once for each vote, about who cast it
		for i, k := range keys {
			for _, r := range by[i] {
				g.remember(rc, r)
				g.runSub(rc, "V:"+k)
				g.memo(rc, func(m []Ref) []Ref { return slices.DeleteFunc(slices.Clone(m), func(x Ref) bool { return x == r }) })
			}
		}
		return
	}
	if a.P.is("StoreVoteNum") {
		for i, k := range keys {
			if count[i] > 0 {
				g.setVar(rc.src, "VoteNum", count[i])
				g.runSub(rc, "V:"+k)
			}
		}
		return
	}
	best := slices.Max(count)
	var won []int
	for i, n := range count {
		if n == best {
			won = append(won, i)
		}
	}
	if k := a.P["VoteTiedAbility"]; k != "" && len(won) > 1 {
		g.runSub(rc, "V:"+k)
		return
	}
	for _, i := range won {
		g.runSub(rc, "V:"+keys[i])
	}
}

// votedLike is the opponents of a player who voted for something that the player voted for,
// or for something else.
func (g *Game) votedLike(p int, votes string, same bool) (out []Ref) {
	mine := map[string]bool{}
	for _, v := range strings.Fields(votes) {
		if who, what, _ := strings.Cut(v, ":"); who == strconv.Itoa(p) {
			mine[what] = true
		}
	}
	for _, v := range strings.Fields(votes) {
		who, what, _ := strings.Cut(v, ":")
		if q, _ := strconv.Atoi(who); q != p && mine[what] == same && !slices.Contains(out, PlayerRef(q)) {
			out = append(out, PlayerRef(q))
		}
	}
	return
}

// mustVote is how many more votes than one a player has, and moreVotes how many they may cast after those.
func (g *Game) mustVote(p int) int  { return g.votesBy(p, "AdditionalVote") }
func (g *Game) moreVotes(p int) int { return g.votesBy(p, "AdditionalOptionalVote") }

func (g *Game) votesBy(p int, k string) (n int) {
	g.eachStatic("Continuous", func(l *live) {
		if v, ok := l.P[k]; ok && g.about(l, "Affected", PlayerRef(p)) {
			n += g.amount(&l.rc, v)
		}
	})
	return
}

// nextTo is the player beside another one: to the left, or to the right.
func (g *Game) nextTo(p, right int) int {
	around := g.S.Around(p)
	return around[ternary(right > 0, len(around)-1, min(1, len(around)-1))]
}

// votesFor is what the number of votes for a player or card is kept as.
func votesFor(r Ref) string { return "VotesFor " + r.K + strconv.Itoa(r.I) }

// votePlayer has players vote for players. What follows asks for the number of votes of each.
func (g *Game) votePlayer(rc *rctx, a *Ability) {
	ps, votes := g.players(rc, a, "Player"), map[int]int{}
	var said []Event
	var chose []string // who voted for what
	for _, p := range g.S.Around(rc.you) {
		if !slices.Contains(ps, p) {
			continue
		}
		can := playerRefs(g.S.Around(p))
		if a.P["VotePlayer"] == "Other" {
			can = can[1:]
		}
		for k := range 1 + g.mustVote(p) + g.moreVotes(p) {
			for _, r := range g.chooseRef(Decision{Player: p, Why: "vote", Prompt: g.name(rc.src.I) + ": vote for a player", Min: ternary(k > g.mustVote(p), 0, 1), Max: 1, Source: &rc.src}, can) {
				votes[r.I]++
				chose = append(chose, fmt.Sprint(p, ":", r.I))
				e := Event{Mode: "Voted", Player: p, Text: g.S.Players[r.I].Name}
				if said = append(said, e); !a.P.is("Secretly") {
					g.event(e)
				}
			}
		}
	}
	if a.P.is("Secretly") {
		for _, e := range said {
			g.event(e)
		}
	}
	g.trigger(Event{Mode: "Vote", Player: rc.you, Text: strings.Join(chose, " ")})
	for p := range g.S.Players {
		g.setVar(rc.src, votesFor(PlayerRef(p)), votes[p])
	}
}

// voteCard has players vote for a card, and then something happens to those with
// the most votes.
func (g *Game) voteCard(rc *rctx, a *Ability) {
	can := g.matching(rc, a.P["VoteCard"], zoneNames[a.P.or("Zone", "Battlefield")])
	if len(can) == 0 {
		return
	}
	ps, votes := g.players(rc, a, "Player"), map[int]int{}
	var said []Event
	var chose []string // who voted for what
	for _, p := range g.S.Around(rc.you) {
		if !slices.Contains(ps, p) {
			continue
		}
		for k := range 1 + g.mustVote(p) + g.moreVotes(p) {
			for _, id := range g.chooseCards(p, can, ternary(a.P.is("UpTo") || k > g.mustVote(p), 0, 1), 1, "vote", g.name(rc.src.I)+": vote", true) {
				votes[id]++
				chose = append(chose, fmt.Sprint(p, ":", id))
				e := Event{Mode: "Voted", Player: p, Text: g.name(id)}
				if said = append(said, e); !a.P.is("Secretly") {
					g.event(e)
				}
			}
		}
	}
	if a.P.is("Secretly") {
		for _, e := range said {
			g.event(e)
		}
	}
	g.trigger(Event{Mode: "Vote", Player: rc.you, Text: strings.Join(chose, " ")})
	if a.P.is("RememberVotedObjects") { // and what follows is about each of them
		for _, id := range can {
			if n := votes[id]; n > 0 {
				g.setVar(rc.src, votesFor(g.ref(id)), n)
				g.remember(rc, g.ref(id))
			}
		}
		return
	}
	most := 0
	for _, n := range votes {
		most = max(most, n)
	}
	for _, id := range can {
		if most > 0 && votes[id] == most {
			g.remember(rc, g.ref(id))
		}
	}
	g.runSub(rc, "V:"+a.P["VoteSubAbility"])
	g.memo(rc, func([]Ref) []Ref { return nil })
}

// discover is discover and cascade, which differ in what may be cast and where
// a card that is not cast goes.
func (g *Game) discover(rc *rctx, a *Ability) {
	n, cascade := g.amount(rc, a.P["Num"]), a.P.is("Cascade")
	for _, p := range g.players(rc, a, "You") {
		var out []int
		found := -1
		for _, id := range slices.Clone(g.top(p, len(g.S.Players[p].Library))) {
			g.put(id, Exile, false)
			d := g.def(id)
			if v := d.Cost.CMC(); !d.Is("Land") && (v < n || v == n && !cascade) {
				found = id
				break
			}
			out = append(out, id)
		}
		if found >= 0 {
			g.reveal(p, []int{found}, 0)
			if a.P.is("RememberDiscovered") {
				g.remember(rc, g.ref(found))
			}
			w := way{How: "free"}
			if g.castableNow(p, found, w) && g.yes(p, "play", "Cast "+g.name(found)+" without paying its mana cost?", g.ref(found), false) &&
				g.attempt(func() { g.cast(p, found, w, false) }) {
				// It is on the stack.
			} else if cascade {
				out = append(out, found)
			} else {
				g.put(found, Hand, false)
			}
		}
		for _, id := range g.random(out, len(out)) {
			if g.S.Cards[id].Zone == Exile {
				g.put(id, Library, true)
			}
		}
		g.forget(out)
		if !cascade {
			g.trigger(Event{Mode: "Discover", Player: p, N: n})
		}
	}
}

// nameCard has a player name a card that matches a filter. The options are only
// those of cardNames, but it can be any card there is.
func (g *Game) nameCard(p int, f string, rc *rctx) string {
	opts := g.cardNames(p, f, rc)
	d := Decision{Player: p, Kind: "choose", Why: "name", Prompt: g.name(rc.src.I) + ": name a card", Min: 1, Max: 1, Source: &rc.src, Any: true, Among: g.inSearch(f, rc)}
	for i, l := range opts {
		d.Options = append(d.Options, Option{Label: l, N: i})
	}
	if len(opts) == 0 && (g.Agent != nil || g.S.Players[p].Out) { // who can only pick
		return ""
	}
	a := g.ask(d)
	if a.Name == "" {
		return opts[a.Picks[0]]
	}
	if !slices.Contains(g.nameable([]string{a.Name}, f, rc), a.Name) {
		panic(undo{fmt.Errorf("%s is no card that can be named here", a.Name)})
	}
	return a.Name
}

// inSearch puts a filter of NameCard as a search. What it does not know it leaves
// out, as the answer is checked anyway.
func (g *Game) inSearch(f string, rc *rctx) string {
	var out []string
	for _, p := range strings.FieldsFunc(f, func(r rune) bool { return r == '.' || r == '+' }) {
		not, n := "", p
		if x, ok := strings.CutPrefix(p, "non"); ok {
			not, n = "-", x
		}
		if x, ok := strings.CutPrefix(p, "cmcEQ"); ok {
			out = append(out, fmt.Sprintf("mv=%d", g.amount(rc, x)))
		} else if n == "Basic" || slices.Contains(cardTypes, n) {
			out = append(out, not+"t:"+strings.ToLower(n))
		}
	}
	return strings.Join(out, " ")
}

// cardNames are the names a player is offered: those of their own cards
// and of every card that everyone can see.
func (g *Game) cardNames(p int, f string, rc *rctx) []string {
	seen := map[string]int{}
	fl := getFilter(f)
	for id := range g.S.Cards {
		c := &g.S.Cards[id]
		open := c.Zone == Battlefield || c.Zone == Graveyard || c.Zone == StackZone || c.Zone == Exile
		if c.Token || c.Down != 0 || c.Owner != p && !open || !fl.card(g, id, rc) {
			continue
		}
		seen[g.DB.Get(c.Def).Name] += ternary(c.Owner == p, 0, 1)
	}
	out := sortedKeys(seen)
	slices.SortStableFunc(out, func(a, b string) int { return seen[b] - seen[a] })
	return out
}

// protections reads Gains$ and Choices$ of a protection effect.
func (g *Game) protections(rc *rctx, a *Ability) (text []string) {
	add := func(c uint8) {
		for i, n := range colorList {
			if c&(1<<i) != 0 {
				text = append(text, "Protection from "+n)
			}
		}
		if c&Colorless != 0 {
			text = append(text, "Protection from colorless")
		}
	}
	switch v := a.P["Gains"]; v {
	case "Choice":
		if a.P["Choices"] == "CardType" {
			t := cardTypes[g.chooseN(rc.you, "type", g.name(rc.src.I)+": protection from which card type?", rc.src, cardTypes)]
			return []string{"Protection:" + t + ":" + strings.ToLower(t) + "s"}
		}
		among, metal := strings.CutSuffix(a.P["Choices"], ",Artifact")
		if metal && g.yes(rc.you, "may", g.name(rc.src.I)+": protection from artifacts, rather than from a color?", rc.src, false) {
			return []string{"Protection:Artifact:artifacts"}
		}
		among, bare := strings.CutSuffix(among, ",colorless")
		add(g.chooseColor(rc.you, rc.src, parseColors(strings.Replace(among, "AnyColor", "All", 1))|ternary(bare, Colorless, 0)))
	case "ChosenColor":
		add(g.hue(rc))
	case "TargetedCardColor":
		for _, r := range g.defined(rc, "Targeted") {
			if r = g.asCard(r); r.K == "c" {
				add(g.charsLast(r).Colors)
			}
		}
	default:
		add(parseColors(v))
	}
	return
}

// produced applies what changes the mana a permanent makes when tapped.
func (g *Game) produced(p, id int, a *Ability, units []uint8) []uint8 {
	if len(units) == 0 {
		return units
	}
	e := Event{Mode: "ProduceMana", Card: refp(g.ref(id)), Player: p, N: len(units)}
	for _, r := range g.replacements(&e, map[string]bool{}) {
		if r.Body == nil || r.Body.API != "ReplaceMana" {
			continue
		}
		units = slices.Clone(units)
		b := r.Body.P
		to := b.or("ReplaceType", b.or("ReplaceMana", b["ReplaceColor"]))
		if to != "" {
			c := AnyColor
			if i := strings.Index(manaLetters, to); i >= 0 && to != "Any" {
				c = 1 << i
			}
			for i := range units {
				if only := b["ReplaceOnly"]; only == "" || units[i]&(1<<strings.Index(manaLetters, only)) != 0 {
					units[i] = uint8(c)
				}
			}
		}
		if v, ok := b["ReplaceAmount"]; ok {
			n := g.amount(&r.rc, v)
			var more []uint8
			for range max(0, n) {
				more = append(more, units...)
			}
			units = more
		}
		if b.has("ReplaceMana") && len(units) > 1 { // that much instead of any other amount
			units = units[:1]
		}
	}
	return units
}

func upTo(n int) (out []string) {
	for i := 0; i <= n; i++ {
		out = append(out, strconv.Itoa(i))
	}
	return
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
			if r.K == "c" && g.S.Cards[r.I].Z == r.Z {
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

// exileDying exiles what dies of the damage an effect is about to deal.
func (g *Game) exileDying(rc *rctx, a *Ability) {
	if d, ok := a.P["ReplaceDyingDefined"]; ok {
		if rs := g.defined(rc, d); len(rs) > 0 {
			g.last(Lasting{Item: Item{Def: "rules", Src: rc.src, Ctrl: rc.you, Own: slices.Clone(rs), Eff: 1}, Repls: []string{"V:ExileDying"}, Until: "eot"})
		}
	}
}

// replaceToken changes which tokens an effect is making, or how many.
func (g *Game) replaceToken(rc *rctx, a *Ability) {
	e := rc.it.rep
	if e == nil {
		return
	}
	e.upd = true
	var defs []string
	for _, t := range names(a.P["TokenScript"]) {
		if t != "Chosen" {
			defs = append(defs, TokenKey(t))
		} else if ids := g.matching(rc, a.P.or("ValidChoices", "Creature"), Battlefield); len(ids) > 0 {
			for _, id := range g.chooseCards(rc.you, ids, 1, 1, "copy", g.name(rc.src.I)+": make copies of", false) {
				def, _ := g.copiedFrom(g.ref(id))
				defs = append(defs, def)
			}
		}
	}
	all := func(f func(def string, n int) []string) { // both the tokens it began with and those added since
		out := f(e.Text, e.N)
		by := map[string]int{}
		var kinds []string
		for _, t := range e.tokens {
			if by[t]++; by[t] == 1 {
				kinds = append(kinds, t)
			}
		}
		e.tokens = nil
		for _, k := range kinds {
			out = append(out, f(k, by[k])...)
		}
		if e.N = 0; len(out) > 0 {
			e.Text = out[0]
			for _, t := range out[:min(len(out), 2*maxTokens)] {
				if t == e.Text {
					e.N++
				} else {
					e.tokens = append(e.tokens, t)
				}
			}
		}
	}
	switch a.P["Type"] {
	case "AddToken":
		n := min(e.N+len(e.tokens), maxTokens) // that many
		if v, ok := a.P["Amount"]; ok {
			n = g.amount(rc, v)
		}
		for range n {
			e.tokens = append(e.tokens, defs...)
		}
	case "ReplaceToken":
		if len(defs) == 0 {
			return
		}
		first := g.DB.Get(e.Text)
		all(func(def string, n int) (out []string) {
			if def != first.Key && !slices.Contains(defs, def) && !(first.Is("Creature") && g.DB.Get(def).Is("Creature")) {
				return slices.Repeat([]string{def}, n) // it is not about these
			}
			return slices.Repeat(defs, n)
		})
	default:
		all(func(def string, n int) []string {
			switch a.P.or("Amount", "Twice") {
			case "Twice":
				n *= 2
			case "Thrice":
				n *= 3
			case "HalfDown":
				n /= 2
			case "HalfUp":
				n = (n + 1) / 2
			}
			return slices.Repeat([]string{def}, min(n, 2*maxTokens))
		})
	}
}

// downAs is the definition of what an effect turns cards into that it turns face down.
func (g *Game) downAs(rc *rctx, a *Ability) string {
	l := strings.Split(a.P["FaceDownSetType"], " & ")
	if l[0] == "" {
		return "facedown"
	}
	slices.SortStableFunc(l, func(x, y string) int { // card types come before the others
		return ternary(slices.Contains(cardTypes, x), 0, 1) - ternary(slices.Contains(cardTypes, y), 0, 1)
	})
	pt := ""
	if v, ok := a.P["FaceDownPower"]; ok {
		pt = fmt.Sprintf("%d/%d", g.amount(rc, v), g.amount(rc, a.P["FaceDownToughness"]))
	}
	return "facedown:" + strings.Join(l, " ") + ":" + pt
}

// setState turns permanents over, or face up or down.
func (g *Game) setState(rc *rctx, a *Ability) {
	ids := g.permanents(rc, a, "Self")
	if f, ok := a.P["Choices"]; ok {
		can := g.matching(rc, f, Battlefield)
		ids = g.chooseCards(rc.you, can, min(1, len(can)), 1, "card", g.called(a.P.or("ChoiceTitle", g.name(rc.src.I)+": choose a permanent"), rc.src.I), false)
	}
	for _, id := range ids {
		if !g.optional(rc, a, rc.you) {
			continue
		}
		done := false
		switch c := &g.S.Cards[id]; a.P["Mode"] {
		case "TurnFaceUp":
			done = g.faceUp(id)
		case "TurnFaceDown":
			d := g.DB.Get(c.Def)
			if done = c.Down == 0 && (!c.Token || c.As == "") && (d.Alt == nil || !d.turns()); done {
				c.Down, c.As = c.Ctrl+1, g.downAs(rc, a)
				g.touch()
			}
		default:
			// Its own ability does so only if it hasn't since that was put onto the stack or, if it is a delayed one, set up.
			if it := rc.it; it == nil || rc.src.I != id || c.Turned <= cmp.Or(it.Made, it.ID) {
				done = g.transform(id)
			}
		}
		if done && a.P.is("RememberChanged") {
			g.remember(rc, g.ref(id))
		}
	}
}

// detach takes an attachment off whatever it is on.
func (g *Game) detach(id int) {
	c := &g.S.Cards[id]
	if c.Att == nil {
		return
	}
	was := *c.Att
	c.Att = nil
	g.touch()
	g.fire(Event{Mode: "Unattached", Card: refp(g.ref(id)), Source: refp(g.ref(id)), Target: &was, Player: c.Ctrl})
}

func (g *Game) cantAttach(o, to Ref) bool {
	return g.anyStatic("CantAttach", func(l *live) bool { return g.about(l, "ValidCard", o) && g.about(l, "Target", to) })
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

// assimilate puts cards under a player's control as Borg artifact creatures
// with a +1/+1 counter.
func (g *Game) assimilate(rc *rctx, a *Ability) {
	borg := Effect{Types: []string{"Artifact", "Creature", "Borg"}, Drop: true, Until: "perm", By: rc.you}
	for _, r := range g.subjects(rc, a, "Self") {
		if r.K != "c" || g.S.Cards[r.I].Z != r.Z {
			continue
		}
		switch g.S.Cards[r.I].Zone {
		case Battlefield:
			forever := a.cloneWith("Duration", "Permanent")
			borg.Ref = r
			g.addEffect(borg, rc, forever)
			g.addEffect(Effect{Ref: r, Ctl: rc.you + 1}, rc, forever)
			g.addCounters(r.I, "P1P1", 1)
		case Graveyard, Exile, Hand, Library:
			g.enter(r.I, rc.you, enterOpts{counters: map[string]int{"P1P1": 1}, fx: []Effect{borg}})
		}
	}
}

// landTypes are the types that only lands have.
var landTypes = strings.Fields("Plains Island Swamp Mountain Forest Cave Cloud Desert Gate Lair Locus Mine Planet Power-Plant Sphere Tower Town Urza's")

func landType(t string) bool { return slices.Contains(landTypes, t) }

// chooseSome has a player choose up to n cards one at a time, each of which has
// to fit with those already chosen.
func (g *Game) chooseSome(p int, ids []int, n int, prompt string, fits func(got []int, id int) bool) (got []int) {
	for len(got) < n {
		left := slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return slices.Contains(got, id) || !fits(got, id) })
		one := g.chooseCards(p, left, 0, 1, "search", prompt, false)
		if len(one) == 0 {
			break
		}
		got = append(got, one...)
	}
	return
}

// within is a limit on the total mana value of the cards for chooseSome.
func (g *Game) within(most int) func(got []int, id int) bool {
	return func(got []int, id int) bool {
		sum := g.CMC(id)
		for _, x := range got {
			sum += g.CMC(x)
		}
		return sum <= most
	}
}
