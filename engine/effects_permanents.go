package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Effects about what permanents are and can do: tapping, attaching, controlling, changing.

func init() {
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
	api("Tap", "ETB TargetingPlayerControls Tapper:who RememberTapped CardChoices:valid AnyNumber ChoiceAmount:num ChoicePrompt:text", func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Self")
		if f, ok := a.P["CardChoices"]; ok {
			can := g.matching(rc, f, Battlefield)
			n := min(len(can), g.amount(rc, a.P.or("ChoiceAmount", "1")))
			who := rc.you
			for _, r := range g.defined(rc, a.P["Tapper"]) {
				who = r.I
			}
			ids = g.chooseCards(who, can, ternary(a.P.is("AnyNumber"), 0, n), n, "tap", g.name(rc.src.I)+": "+g.called(a.P.or("ChoicePrompt", "tap a permanent"), rc.src.I), true)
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
	api("TapAll", "ValidCards:valid RememberTapped TapperController", func(g *Game, rc *rctx, a *Ability) {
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
	api("Pump", "RandomKeyword NumAtt,NumDef:numtimes KW:kw Duration:dur AtEOT:Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|Destroy|Hand|SacrificeCombat|ExileCombat RememberPumped KWChoice:kwlist ImprintCards:who CanBlockAmount:num CanBlockAny ReplaceDyingDefined:who DefinedKW:text PumpZone,SharedKeywordsZone:zone SharedRestrictions:valid LeaveBattlefield:Exile CounterNum:text", (*Game).doPump)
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
	api("Debuff", "Keywords:kwbits AllSuffixKeywords:walk LoseWalk:text Duration:dur", func(g *Game, rc *rctx, a *Ability) {
		k, _, _ := splitKeywords(a.P["Keywords"])
		walk := ternary(a.P.has("AllSuffixKeywords"), "Landwalk:", a.P["LoseWalk"])
		for _, id := range g.permanents(rc, a, "Self") {
			g.addEffect(Effect{Ref: g.ref(id), LoseKW: k, Forget: walk}, rc, a)
		}
	})
	api("Protection", "Radiance Gains:gains Choices:gains Duration:dur", func(g *Game, rc *rctx, a *Ability) {
		text := g.protections(rc, a)
		for _, r := range g.radiant(rc, a, g.refs(g.permanents(rc, a, "Self"))) {
			g.addEffect(Effect{Ref: r, Text: text}, rc, a)
		}
	})
	api("Animate", animateParams, func(g *Game, rc *rctx, a *Ability) {
		ids := g.permanents(rc, a, "Self")
		for _, r := range g.subjects(rc, a, "Self") { // a spell keeps what it is given when it becomes a permanent
			if r.K != "c" || !g.same(r) && (a.P["Duration"] != "Perpetual" || g.onField(g.ref(r.I)) || !g.carried(rc, r)) {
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
	api("AnimateAll", animateParams+"ValidCards:valid", func(g *Game, rc *rctx, a *Ability) {
		g.animate(rc, a, g.among(rc, a, a.P["ValidCards"], Battlefield))
	})
	api("Attach", "Curse Object:who Move Optional:optional Choices:valid ChoiceTitle:text RememberAttached:text", (*Game).doAttach)
	api("Unattach", "", func(g *Game, rc *rctx, a *Ability) {
		for _, id := range g.permanents(rc, a, "Self") {
			g.detach(id)
		}
	})
	api("GainControlVariant", "AllValid:valid ChangeController:CardOwner|Random|NextPlayerInChosenDirection", func(g *Game, rc *rctx, a *Ability) {
		if a.P["ChangeController"] == "Random" {
			ps := g.S.Around(rc.you)
			for _, id := range slices.Clone(g.matching(rc, a.P["AllValid"], Battlefield)) {
				if p := ps[g.S.rand(len(ps))]; g.S.Cards[id].Ctrl != p {
					g.addEffect(Effect{Ref: g.ref(id), Ctl: p + 1}, rc, a.cloneWith("Duration", "Permanent"))
				}
			}
			return
		}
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
	api("GainControl", "Choices:valid ChoiceTitle:text LoseControl:lose NewController:who Untap AddKWs:kw AllValid:valid RememberControlled", (*Game).gainControl)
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
	api("SetState", "Mode:Transform|Flip|TurnFaceUp|TurnFaceDown RememberChanged Mandatory Optional:optional Choices:valid ChoiceTitle:text FaceDownSetType:text FaceDownPower,FaceDownToughness:num RevealFirst ValidNewFace:types Amount,MinAmount:num", (*Game).setState)
	api("Assimilate", "", (*Game).assimilate)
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
	api("Manifest", manifestParams, faceDownBy(false))
	api("Cloak", manifestParams, faceDownBy(true))
	api("ManifestDread", "DefinedPlayer:who RememberManifested Amount:num", (*Game).manifestDread)
	api("AlterAttribute", "Attributes:text Activate Optional:optional RememberTarget:text", (*Game).alterAttribute)
	effects["AlterAttribute"].spec["Attributes"] = "Prepared|Suspected|Solved|Plotted|Suspect|Harnessed|Saddled"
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
	api("UnlockDoor", "Mode:Unlock|LockOrUnlock Choices:valid", (*Game).unlockDoor)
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
}

// doPump is the effect Pump.
func (g *Game) doPump(rc *rctx, a *Ability) {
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
	if a.P.is("RandomKeyword") {
		ks := strings.Split(a.P["KW"], " & ")
		a = a.cloneWith("KW", ks[g.S.rand(len(ks))])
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
}

// doAttach is the effect Attach.
func (g *Game) doAttach(rc *rctx, a *Ability) {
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
}

// gainControl is the effect GainControl.
func (g *Game) gainControl(rc *rctx, a *Ability) {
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
}

// manifestDread is the effect ManifestDread.
func (g *Game) manifestDread(rc *rctx, a *Ability) {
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
}

// alterAttribute is the effect AlterAttribute.
func (g *Game) alterAttribute(rc *rctx, a *Ability) {
	on := a.P["Activate"] != "False"
	for _, r := range g.subjects(rc, a, "Self") {
		if !g.same(r) || !g.optional(rc, a, rc.you) {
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
}

// unlockDoor is the effect UnlockDoor.
func (g *Game) unlockDoor(rc *rctx, a *Ability) {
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

// givable is that, or for a cost.
func (g *Game) givable(ids []int, p int, cost bool) (out []int) {
	for _, id := range ids {
		if g.S.Cards[id].Ctrl == p && !g.unsac(id, cost) {
			out = append(out, id)
		}
	}
	return
}

// transform turns a double-faced or flip permanent over.
func (g *Game) transform(id int) bool {
	if g.restricted("CantTransform", id) {
		return false
	}
	return g.turnOver(id)
}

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
	case "Artifact":
		return []string{"Protection:Artifact:artifacts"}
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
		most := min(len(can), g.amount(rc, a.P.or("Amount", "1")))
		ids = g.chooseCards(rc.you, can, min(most, g.amount(rc, a.P.or("MinAmount", "1"))), most, "card", g.called(a.P.or("ChoiceTitle", g.name(rc.src.I)+": choose a permanent"), rc.src.I), false)
	}
	for _, id := range ids {
		if a.P.is("RevealFirst") && g.S.Cards[id].Down != 0 {
			g.reveal(g.S.Cards[id].Ctrl, []int{id}, 0)
		}
		if v, ok := a.P["ValidNewFace"]; ok && !g.DB.Get(g.S.Cards[id].Def).Is(v) {
			continue
		}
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

// assimilate puts cards under a player's control as Borg artifact creatures
// with a +1/+1 counter.
func (g *Game) assimilate(rc *rctx, a *Ability) {
	borg := Effect{Types: []string{"Artifact", "Creature", "Borg"}, Drop: true, Until: "perm", By: rc.you}
	for _, r := range g.subjects(rc, a, "Self") {
		if !g.same(r) {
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

const animateParams = `Name:text RemoveTypes:types Power,Toughness:num Types:types Colors:colors Keywords:kw Duration:dur OverwriteColors RemoveCreatureTypes RemoveCardTypes RemoveAllAbilities RemoveLandTypes AddAllCreatureTypes HiddenKeywords:kw
	RememberAnimated LeaveBattlefield:Exile RemoveKeywords,CantHaveKeyword:kwbits Abilities:subs Triggers:trigs staticAbilities,StaticAbilities:stats Replacements:repls sVars:text AtEOT:Sacrifice|SacrificeCtrl|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|Destroy|Hand|SacrificeCombat|ExileCombat `

const manifestParams = "Tapped Amount:num RememberManifested,RememberCloaked,Shuffle DefinedPlayer:who Choices:valid ChoiceZone:zone"

func faceDownBy(cloak bool) func(g *Game, rc *rctx, a *Ability) {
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
			for _, r := range rs {
				if a.P.is("Tapped") && g.onField(r) {
					g.S.Cards[r.I].Tapped = true
					g.touch()
				}
			}
			if a.P.is("RememberManifested") || a.P.is("RememberCloaked") {
				g.remember(rc, rs...)
			}
		}
	}
}
