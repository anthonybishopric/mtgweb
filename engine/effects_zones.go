package engine

import (
	"slices"
	"strconv"
	"strings"
)

// Effects about moving cards from one zone to another.

func init() {
	api("Draw", "TapCreaturesForMana GiftDescription,NumCardsDesc:text Reveal:True|All Upto NumCards:num RememberDrawn:True|AllReplaced|AllDrawn Optional:optional", func(g *Game, rc *rctx, a *Ability) {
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
	api("Destroy", "NoRegen RememberDestroyed RememberLKI:text", func(g *Game, rc *rctx, a *Ability) {
		g.destroyed(rc, a, g.permanents(rc, a, "Self"))
	})
	api("DestroyAll", "ValidCards:valid NoRegen RememberDestroyed Hidden Zone:Battlefield", func(g *Game, rc *rctx, a *Ability) {
		g.destroyed(rc, a, g.among(rc, a, a.P["ValidCards"], Battlefield))
	})
	api("Discard", "NumCards:num Mode:TgtChoose|YouChoose|Random|Hand|RevealYouChoose|LookYouChoose|Defined|RevealDiscardAll DiscardValid:valid RememberDiscarded Optional:optional AnyNumber DefinedCards:who DiscardValidDesc:text UnlessType:valid RevealNumber:num RememberDiscardingPlayers", (*Game).discardEffect)
	api("Mill", "NumCards:num RememberMilled,ShowMilledCards Destination:zone Imprint", func(g *Game, rc *rctx, a *Ability) {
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
	api("Sacrifice", "ShowSacrificedCards ChangeNum:text SacValid:sacvalid ValidCard:Card.Self Devour StrictAmount Amount:num RememberSacrificed Optional:optional Exploit AIPermanentSacPreference:text", (*Game).doSacrifice)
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
	api("ChangeZone", `Foretold,ForetoldCost Origin,Destination:zone ChangeType:each ChangeNum:num GainControl:whoflag Hidden,Mandatory,Tapped,Shuffle,ShuffleNonMandatory,Reveal,NoReveal
		RememberChanged LibraryPosition:libpos DefinedPlayer,Chooser:who ChangeTypeDesc:text NoLooking WithCountersType:counter WithCountersAmount:num TgtZone:zone
		ForgetOtherRemembered ExileFaceDown,WithMayLook Optional:optional StaticEffect:stats StaticEffectCheckSVar:num StaticEffectSVarCompare:cmp Duration:dur Imprint Transformed AtRandom Attacking:whoflag FaceDown FaceDownSetType:text FaceDownPower,FaceDownToughness:num LeaveBattlefield:Exile AttachedTo:host AttachAfter:valid ChoiceZone:zone NumCards:text
		AtEOT:Sacrifice|YourSacrifice|YourExile|YourSacrificeUpkeep|Exile|Destroy|Hand RememberLKI:text OriginAlternative:zone MarkAs:foretold|plotted|warped DestinationAlternative:zone LibraryPositionAlternative:libpos AlternativeDecider:who DestAltSVar:text DestAltSVarCompare:cmp RandomOrder,DifferentPower,DifferentCMC OptionalPrompt:text AlternativeDestinationMessage:text ChooseFromDefined:who LockInText:text Exactly ForgetChanged,NoShuffle,DifferentNames,Reorder,Champion RememberSearcher AlreadyRevealed,SelectPrompt:text AttachedToPlayer:who AnyNumber ShareLandType Unimprint,ImprintLast WithTotalCMC,WithTotalCardTypes:num ReturnAbility:sub ReturnValid:valid ExiledWithEffectSource Amount:1`, (*Game).changeZone)
	api("ChangeZoneAll", `ChangeNum:All FaceDown FaceDownSetType:text FaceDownPower,FaceDownToughness:num Origin,Destination:zone ChangeType:valid Tapped,GainControl,Shuffle,RememberChanged,ExileFaceDown,RandomOrder,ForgetOtherRemembered,ForgetChanged Imprint
		UseAllOriginZones RememberLKI LibraryPosition:libpos Duration:dur DefinedPlayer:who WithCountersType:counter WithCountersAmount:num StaticEffect:stats`, (*Game).changeZoneAll)
	api("Haunt", "", func(g *Game, rc *rctx, a *Ability) {
		ts := targets(rc, rc.part, "c")
		if c := &g.S.Cards[rc.src.I]; len(ts) == 0 || c.Zone != Graveyard || !g.same(rc.src) && !g.moved(rc.src) {
			return
		}
		if g.put(rc.src.I, Exile, false); g.S.Cards[rc.src.I].Zone == Exile {
			g.note(g.ref(rc.src.I)).Imp = ts
		}
	})
	api("Airbend", "", func(g *Game, rc *rctx, a *Ability) {
		for _, r := range g.subjects(rc, a, "Self") {
			if it := g.item(r); it != nil && it.Kind == "spell" {
				n := it.ID
				r = it.Src
				g.S.Stack = slices.DeleteFunc(slices.Clone(g.S.Stack), func(x Item) bool { return x.ID == n })
			}
			if !g.same(r) {
				continue
			}
			g.put(r.I, Exile, false)
			if g.S.Cards[r.I].Zone == Exile {
				g.arrived(rc, a, g.ref(r.I), Battlefield)
				g.last(Lasting{Item: Item{Kind: "effect", Def: "rules", Src: rc.src, Ctrl: g.S.Cards[r.I].Owner, Own: []Ref{g.ref(r.I)}, Eff: 1}, Stats: []string{"V:Airbent"}, Until: "perm"})
			}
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
}

// doSacrifice is the effect Sacrifice.
func (g *Game) doSacrifice(rc *rctx, a *Ability) {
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

func (g *Game) discardEffect(rc *rctx, a *Ability) {
	mode := a.P.or("Mode", "TgtChoose")
	want := g.amount(rc, a.P.or("NumCards", "1"))
	fl := getFilter(a.P.or("DiscardValid", "Card"))
	drop := func(ids []int) {
		if len(ids) > 0 && g.now != nil && g.anyStatic("CantDiscard", func(l *live) bool {
			return g.about(l, "ValidPlayer", PlayerRef(g.S.Cards[ids[0]].Owner)) && g.actOK(l.P.or("ValidCause", "SpellAbility"), g.asAct(g.now), &l.rc)
		}) {
			return
		}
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

// arrived does what follows any effect that moves cards.
func (g *Game) arrived(rc *rctx, a *Ability, r Ref, from Zone) {
	c := &g.S.Cards[r.I]
	if a.P.is("ForgetChanged") {
		g.memo(rc, func(m []Ref) []Ref {
			return slices.DeleteFunc(m, func(x Ref) bool { return x.K == "c" && x.I == r.I })
		})
	}
	m := a.P["MarkAs"]
	if a.P.is("Foretold") {
		m = "foretold" // for {2} less, see castCost
	}
	if m != "" {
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
			g.remember(rc, r.before())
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

// mover is a ChangeZone effect at work.
type mover struct {
	g        *Game
	rc       *rctx
	a        *Ability
	from     string // the zones, with commas between them
	to       Zone
	o        enterOpts
	only     string // each goes on something of this kind
	hostless bool   // what it should go on is gone, so an Aura stays where it is
	got      []Ref  // what has arrived
}

func (g *Game) changeZone(rc *rctx, a *Ability) {
	from := a.P["Origin"]
	if v, ok := a.P["OriginAlternative"]; ok {
		from += "," + v
	}
	if a.P.is("NoShuffle") {
		a = a.cloneWith("Shuffle", "False")
	}
	if v, ok := a.P["DestinationAlternative"]; ok && g.insteadTo(rc, a, v) {
		a = a.cloneWith("Destination", v, "LibraryPosition", a.P.or("LibraryPositionAlternative", "0"))
	}
	if rc.it.Eff != 0 && from == "Command" { // the effect ends itself
		g.S.Lasting = slices.DeleteFunc(g.S.Lasting, func(l Lasting) bool { return l.ID == rc.it.Eff })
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
	m := &mover{g: g, rc: rc, a: a, from: from, to: zoneNames[a.P["Destination"]]}
	if !a.P.has("ChangeType") { // else the choice may be among them
		m.forget()
	}
	m.prepare()
	// Where everyone sees the cards, it is this card unless something else is said.
	hidden := a.P.is("Hidden") || (zoneIn(from, Library) || zoneIn(from, Hand)) && !a.P.has("Defined")
	// With a ChangeType, cards are looked for, and a target is the player to whom they belong.
	if !a.P.has("ChangeType") && (a.P.has("ValidTgts") || a.P.has("Defined") || !hidden) {
		m.take(what)
	} else {
		m.search()
	}
	m.finish()
}

// insteadTo reports whether the cards go to the other zone that the effect allows.
func (g *Game) insteadTo(rc *rctx, a *Ability, v string) bool {
	alt := false
	if x := a.P["DestAltSVar"]; x != "" { // a number says whether, and MANDATORY that there is no choice
		n, must := strings.CutPrefix(x, "MANDATORY ")
		alt = compare(g, rc, g.amount(rc, n), a.P.or("DestAltSVarCompare", "GE1")) && (must || g.yes(rc.you, "may", g.name(rc.src.I)+": put it onto the "+strings.ToLower(v)+" instead?", rc.src, false))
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
	return alt
}

func (m *mover) forget() {
	if m.a.P.is("ForgetOtherRemembered") {
		m.g.memo(m.rc, func([]Ref) []Ref { return nil })
	}
}

// prepare finds out how the cards enter the battlefield, if that is where they go.
func (m *mover) prepare() {
	g, rc, a := m.g, m.rc, m.a
	m.o = enterOpts{tapped: a.P.is("Tapped"), attacked: a.P.or("Attacking", "False") != "False", at: g.aim(rc, a.P["Attacking"]), side: ternary(a.P.is("Transformed"), 1, 0)}
	if a.P.has("LeaveBattlefield") {
		m.o.fx = append(m.o.fx, Effect{Until: "perm", By: rc.you, Grants: []Grant{{K: "R", Def: "rules", Key: "V:ExileLeaving"}}})
	}
	m.o.counters = g.withCounters(rc, a)
	if v := a.P["AttachedTo"]; v != "" {
		if _, err := definedFunc(v); err != nil {
			m.only = v
		}
	}
	if v := a.P.or("AttachedTo", a.P["AttachedToPlayer"]); v != "" && m.only == "" {
		if rs := slices.Clone(g.defined(rc, v)); len(rs) > 0 {
			rs[0] = g.became(rs[0], Battlefield) // it may just have been put there
			if rs[0].K == "p" || g.onField(rs[0]) {
				m.o.att = &rs[0]
			}
		}
		m.hostless = m.o.att == nil
	}
}

// take moves the cards that the effect names, or is aimed at.
func (m *mover) take(what []Ref) {
	g, rc, a, s, from, to := m.g, m.rc, m.a, m.g.S, m.from, m.to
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
			e.To, e.upd, e.with = to, true, m.o.counters // it goes there instead
			if to == Exile && rc.src.K == "c" {
				n := g.note(rc.src)
				n.With = append(slices.Clone(n.With), g.ref(r.I).next())
			}
			continue
		}
		// A dies trigger's card is one zone change on from the event's permanent.
		if to == Exile && c.Zone == Battlefield && g.kept("CantExile", r.I, false) {
			continue
		}
		if c.Zone == NoZone || from != "" && !zoneIn(from, c.Zone) || !g.same(r) && !g.moved(r) {
			continue
		}
		ids = append(ids, r.I)
	}
	m.move(ids)
	if to == Library && a.P.is("Shuffle") {
		for p := range s.Players {
			if slices.ContainsFunc(ids, func(id int) bool { return s.Cards[id].Owner == p }) || a.P.has("Defined") && p == rc.you {
				g.shuffle(p)
			}
		}
	}
}

// search has each player whom the effect is about choose cards, from a library most of all, and moves those.
func (m *mover) search() {
	g, rc, a, s, from, to := m.g, m.rc, m.a, m.g.S, m.from, m.to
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
		picked := m.pick(p, who, known)
		if i == 0 {
			m.forget()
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
			m.move(picked)
			g.found = false
			g.trigger(Event{Mode: "SearchedLibrary", Player: ternary(searches, p, who), Combat: searches})
			continue
		}
		m.move(picked)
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

// pick is what a player, who, chooses among the cards of another or their own.
func (m *mover) pick(p, who int, known bool) []int {
	g, rc, a, s, from, to := m.g, m.rc, m.a, m.g.S, m.from, m.to
	aimed := a.P.has("ValidTgts")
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
		} else if a.P.is("DifferentPower") || a.P.is("DifferentCMC") {
			val := func(id int) int { return ternary(a.P.is("DifferentCMC"), g.CMC(id), g.Chars(id).P) }
			ids = g.chooseSome(who, ids, n, g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), func(got []int, id int) bool {
				return !slices.ContainsFunc(got, func(x int) bool { return val(x) == val(id) })
			})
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
		} else if v, ok := a.P["WithTotalCardTypes"]; ok {
			ids = g.chooseCards(who, ids, 0, n, "search", g.name(rc.src.I)+": choose cards with "+strconv.Itoa(g.amount(rc, v))+" or more card types among them, or none", true)
			have := 0
			for _, t := range cardTypes {
				have += ternary(slices.ContainsFunc(ids, func(id int) bool { return g.Chars(id).Is(t) }), 1, 0)
			}
			if have < g.amount(rc, v) {
				ids = nil
			}
		} else if v, ok := a.P["WithTotalCMC"]; ok {
			ids = g.chooseSome(who, ids, n, g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), g.within(g.amount(rc, v)))
		} else {
			ids = g.chooseCards(who, ids, lo, n, "search", g.name(rc.src.I)+": choose "+a.P.or("ChangeTypeDesc", "a card"), false)
		}
		picked = append(picked, ids...)
	}
	return picked
}

// move puts the cards where they go.
func (m *mover) move(ids []int) {
	g, rc, a, s, to := m.g, m.rc, m.a, m.g.S, m.to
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
		if a.P.is("RandomOrder") {
			ids = g.random(ids, len(ids))
		}
		g.putAll(ids, to, a.P["LibraryPosition"] == "-1")
	} else {
		for _, id := range ids {
			if to != Battlefield {
				g.put(id, to, a.P["LibraryPosition"] == "-1")
				continue
			}
			if m.o.side == 1 && (g.def(id).Alt == nil || !g.def(id).turns()) {
				continue
			}
			if d := g.def(id); m.hostless && (m.o.side == 0 && d.Is("Aura") || m.o.side == 1 && d.Alt.Is("Aura")) {
				continue
			}
			ctrl, ok := m.ready(id)
			if !ok {
				continue
			}
			g.enter(id, ctrl, m.o)
		}
	}
	for i, id := range ids {
		if g.gotTo(id, to) {
			if to != Battlefield && s.Cards[id].Zone == to {
				for _, k := range sortedKeys(m.o.counters) {
					g.addCounters(id, k, m.o.counters[k])
				}
			}
			m.got = append(m.got, g.ref(id))
			g.arrived(rc, a, g.ref(id), was[i])
			if to == Battlefield && (a.P["Defined"] == "Remembered" && !a.P.is("RememberChanged") || a.P.is("RememberTargets")) { // what follows is about the card as it is now
				m.renew(id)
			}
		}
	}
}

// ready settles how one card enters: under whose control, and attached to what. It may not enter at all.
func (m *mover) ready(id int) (ctrl int, ok bool) {
	g, rc, a, s := m.g, m.rc, m.a, m.g.S
	ctrl = s.Cards[id].Owner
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
		m.o.down, m.o.as = ctrl+1, g.downAs(rc, a)
	}
	if m.o.side == 1 {
		m.o.with = g.notes(g.ref(id)).With
	}
	if m.only != "" {
		c := &s.Cards[id]
		by := c.Ctrl
		c.Ctrl, c.Att = ctrl, nil
		g.chooseHostOf(id, m.only, rc)
		m.o.att, c.Att, c.Ctrl = c.Att, nil, by
		if m.o.att == nil {
			return 0, false
		}
	}
	return ctrl, true
}

// renew makes what the effect remembers of a card be about the card as it is now.
func (m *mover) renew(id int) {
	now := func(l []Ref) []Ref {
		l = slices.Clone(l)
		for k := range l {
			if l[k].K == "c" && l[k].I == id {
				l[k] = m.g.ref(id)
			}
		}
		return l
	}
	if m.rc.it.Eff != 0 { // the effect itself was about the card as it was
		m.rc.it.Own = now(m.rc.it.Own)
	} else {
		m.g.memo(m.rc, now)
	}
}

// finish does what comes after everything has arrived.
func (m *mover) finish() {
	g, rc, a := m.g, m.rc, m.a
	if m.to == Battlefield {
		g.atEnd(rc, a.P["AtEOT"], m.got)
	}
	if f, ok := a.P["AttachAfter"]; ok {
		for _, r := range m.got {
			on := slices.DeleteFunc(slices.Clone(g.matching(rc, f, Battlefield)), func(id int) bool { return id == r.I || g.cantAttach(r, g.ref(id)) })
			for _, id := range g.chooseCards(rc.you, on, min(1, len(on)), 1, "target", g.name(r.I)+": attach to", false) {
				g.attach(rc.you, r, g.ref(id))
			}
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
			g.arrived(rc, a, g.ref(id), was[i])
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
