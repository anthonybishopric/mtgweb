package engine

import (
	"slices"
	"strings"
)

// event records something for the page to show. fire also lets triggers see it.
func (g *Game) event(e Event) Event {
	s := g.S
	s.Seq++
	e.Seq = s.Seq
	if g.Agent == nil {
		if n := len(s.Events); n >= 60 {
			s.Events = append([]Event{}, s.Events[n-40:]...)
		}
		s.Events = append(s.Events, e)
	}
	return e
}

func (g *Game) fire(e Event) {
	e = g.event(e)
	s := g.S
	seen := map[int]bool{}
	check := func(id int, z int, last bool) {
		if seen[id] {
			return
		}
		seen[id] = true
		c := &s.Cards[id]
		d := g.DB.Get(c.Def)
		for i, t := range d.Triggers {
			self := strings.Contains(t.P["ValidCard"], "Self") && e.Card != nil && e.Card.I == id
			if zs, ok := t.P["TriggerZones"]; ok {
				if !last && !slices.ContainsFunc(strings.Split(zs, ","), func(n string) bool { return zoneNames[n] == c.Zone }) {
					continue
				}
			} else if c.Zone != Battlefield && !last && !self {
				continue
			}
			ctrl := c.Ctrl
			if last {
				ctrl = c.Last.Ctrl
			}
			rc := &rctx{src: Ref{K: "c", I: id, Z: z}, you: ctrl}
			if !g.matches(t, rc, &e) || !g.presentOK(rc, t.P) {
				continue
			}
			if n, ok := t.P["ActivationLimit"]; ok {
				k := "T" + t.Exec
				if c.Used[k] >= g.amount(rc, n) {
					continue
				}
				c.Used = bump(c.Used, k)
			}
			ev := e
			s.Waiting = append(s.Waiting, Item{Kind: "trigger", Def: c.Def, Src: rc.src, Ctrl: ctrl, TKey: i + 1, Trig: &ev, Text: d.Name + " trigger"})
		}
	}
	if e.From == Battlefield && e.Mode == "ChangesZone" || e.Mode == "Sacrificed" {
		for _, r := range g.leaving {
			if s.Cards[r.I].Last != nil && s.Cards[r.I].Z != r.Z {
				check(r.I, r.Z, true)
			}
		}
		if e.Card != nil && s.Cards[e.Card.I].Last != nil && s.Cards[e.Card.I].Z != s.Cards[e.Card.I].Last.Z {
			check(e.Card.I, s.Cards[e.Card.I].Last.Z, true)
		}
	}
	for _, id := range s.Field {
		check(id, s.Cards[id].Z, false)
	}
	if e.Card != nil {
		check(e.Card.I, s.Cards[e.Card.I].Z, false)
	}
	for p := range s.Players {
		for _, id := range s.Players[p].Grave {
			for _, t := range g.DB.Get(s.Cards[id].Def).Triggers {
				if strings.Contains(t.P["TriggerZones"], "Graveyard") {
					check(id, s.Cards[id].Z, false)
					break
				}
			}
		}
	}
}

// matches reports whether a trigger's own conditions accept an event.
func (g *Game) matches(t *Trigger, rc *rctx, e *Event) bool {
	if t.Mode != e.Mode {
		return false
	}
	p := t.P
	card := func(param string, r *Ref, last bool) bool {
		f, ok := p[param]
		if !ok {
			return true
		}
		if r == nil {
			return false
		}
		fl := getFilter(f)
		if r.K == "p" {
			return fl.player(g, r.I, rc)
		}
		if r.K != "c" {
			return false
		}
		x := *rc
		x.last = last
		return fl.card(g, r.I, &x)
	}
	player := func(param string, pl int) bool {
		f, ok := p[param]
		return !ok || getFilter(f).player(g, pl, rc)
	}
	switch e.Mode {
	case "ChangesZone":
		zone := func(param string, z Zone) bool {
			v := p.or(param, "Any")
			return v == "Any" || slices.ContainsFunc(strings.Split(v, ","), func(n string) bool { return zoneNames[n] == z })
		}
		return zone("Origin", e.From) && zone("Destination", e.To) && card("ValidCard", e.Card, e.From == Battlefield)
	case "Phase":
		return phaseIs(p["Phase"], e.Phase) && player("ValidPlayer", e.Player)
	case "Attacks":
		return card("ValidCard", e.Card, false) && (!p.is("Alone") || e.Alone)
	case "AttackersDeclared":
		return player("AttackingPlayer", e.Player)
	case "Blocks":
		return card("ValidCard", e.Card, false) && card("ValidBlocked", e.Target, false)
	case "AttackerBlocked", "AttackerUnblocked":
		return card("ValidCard", e.Card, false)
	case "DamageDone":
		if p.has("CombatDamage") && p.is("CombatDamage") != e.Combat {
			return false
		}
		return card("ValidSource", e.Source, !g.onField(*e.Source)) && card("ValidTarget", e.Target, false)
	case "SpellCast":
		if f, ok := p["TargetsValid"]; ok && !g.itemTargets(e.Item, f, rc) {
			return false
		}
		if n, ok := p["ActivatorThisTurnCast"]; ok && !compare(g, rc, g.S.Players[e.Player].Spells, n) {
			return false
		}
		return card("ValidCard", e.Card, false) && player("ValidActivatingPlayer", e.Player)
	case "LifeGained", "LifeLost", "Drawn":
		if e.Card != nil && !card("ValidCard", e.Card, false) {
			return false
		}
		if n, ok := p["Number"]; ok && g.amount(rc, n) != e.N {
			return false
		}
		return player("ValidPlayer", e.Player)
	case "Sacrificed":
		return card("ValidCard", e.Card, true) && player("ValidPlayer", e.Player)
	case "Discarded", "LandPlayed", "Taps":
		return card("ValidCard", e.Card, false) && player("ValidPlayer", e.Player)
	}
	return false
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

func phaseIs(name string, ph Phase) bool {
	switch name {
	case "Upkeep":
		return ph == Upkeep
	case "Draw":
		return ph == Draw
	case "Main1":
		return ph == Main1
	case "Main2":
		return ph == Main2
	case "BeginCombat":
		return ph == BeginCombat
	case "EndCombat":
		return ph == EndCombat
	case "End of Turn":
		return ph == End
	}
	return false
}

func (g *Game) shuffle(p int) {
	// Card contents move between the library's slots, so an id seen before the
	// shuffle says nothing about where that card is now.
	l := g.S.Players[p].Library
	for i := len(l) - 1; i > 0; i-- {
		j := g.S.rand(i + 1)
		a, b := &g.S.Cards[l[i]], &g.S.Cards[l[j]]
		a.Def, b.Def = b.Def, a.Def
	}
}

func remove(l []int, id int) []int {
	if i := slices.Index(l, id); i >= 0 {
		return slices.Delete(l, i, i+1)
	}
	return l
}

// lift takes a card out of its zone, remembering it if it was a permanent.
func (g *Game) lift(id int) (from Zone) {
	s := g.S
	c := &s.Cards[id]
	from = c.Zone
	o := &s.Players[c.Owner]
	switch from {
	case Library:
		o.Library = remove(o.Library, id)
	case Hand:
		o.Hand = remove(o.Hand, id)
	case Graveyard:
		o.Grave = remove(o.Grave, id)
	case Exile:
		o.Exile = remove(o.Exile, id)
	case Battlefield:
		c.Last = &Last{Ctrl: c.Ctrl, Chars: *g.Chars(id), Counters: c.Counters, Tapped: c.Tapped, Att: c.Att, Z: c.Z}
		s.Field = remove(s.Field, id)
		for i := range s.Attacks {
			s.Attacks[i].Blockers = slices.DeleteFunc(s.Attacks[i].Blockers, func(r Ref) bool { return r.I == id })
		}
		s.Attacks = slices.DeleteFunc(s.Attacks, func(a Attack) bool { return a.Card.I == id })
	}
	c.Z++
	c.Tapped, c.Sick, c.Dmg, c.DT, c.Counters, c.Att, c.Used = false, false, 0, false, nil, nil, nil
	if from != StackZone {
		c.X, c.Kicked = 0, false
	}
	g.touch()
	return
}

// put moves a card to any zone but the battlefield.
func (g *Game) put(id int, to Zone, bottom bool) {
	s := g.S
	c := &s.Cards[id]
	token := strings.HasPrefix(c.Def, "token:")
	from := g.lift(id)
	c.Ctrl = c.Owner
	c.Zone = to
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
	case Graveyard:
		o.Grave = append(o.Grave, id)
	case Exile:
		o.Exile = append(o.Exile, id)
	}
	if to != StackZone {
		c.X, c.Kicked = 0, false
	}
	e := Event{Mode: "ChangesZone", Card: refp(g.ref(id)), Player: c.Owner, From: from, To: to}
	g.fire(e)
	if from == Battlefield && to == Graveyard && !token {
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
	if token && from == Battlefield {
		g.lift(id)
		c.Zone = NoZone
	}
}

// putAll moves permanents at the same moment, so they see each other leave.
func (g *Game) putAll(ids []int, to Zone) {
	g.leaving = nil
	for _, id := range ids {
		if g.S.Cards[id].Zone == Battlefield {
			g.leaving = append(g.leaving, g.ref(id))
		}
	}
	for _, id := range ids {
		g.put(id, to, false)
	}
	g.leaving = nil
}

type enterOpts struct {
	tapped   bool
	attacked bool // it enters attacking
	att      *Ref
	counters map[string]int
}

// enter puts a card onto the battlefield under a player's control.
func (g *Game) enter(id, ctrl int, o enterOpts) {
	s := g.S
	c := &s.Cards[id]
	d := g.DB.Get(c.Def)
	from := g.lift(id)
	c.Ctrl, c.Zone, c.Sick, c.Att = ctrl, Battlefield, true, o.att
	s.Clock++
	c.TS = s.Clock
	s.Field = append(s.Field, id)
	c.Tapped = o.tapped || d.base.Has(EntersTapped)
	g.touch()
	rc := &rctx{src: g.ref(id), you: ctrl, it: &Item{Kind: "ability", Def: c.Def, Src: g.ref(id), Ctrl: ctrl, X: c.X, Kicked: c.Kicked}}
	// "Enters with" and "enters tapped" replace the event, so they happen before triggers look.
	for _, k := range d.Keywords {
		if f := strings.Split(k, ":"); f[0] == "etbCounter" && len(f) > 2 {
			g.addCounters(id, f[1], g.amount(rc, f[2]))
		}
	}
	for k, n := range o.counters {
		g.addCounters(id, k, n)
	}
	for _, r := range d.Replace {
		if r["Event"] != "Moved" {
			continue
		}
		a := d.Ability("V:" + r["ReplaceWith"])
		if a == nil || !g.presentOK(rc, r) || !g.conditionOK(rc, a.P) {
			continue
		}
		if u := a.P["UnlessCost"]; u != "" && g.offerCost(ctrl, id, u, g.name(id)+": pay "+costText(u)+" so it enters untapped?") {
			continue
		}
		switch a.API {
		case "Tap":
			c.Tapped = true
		case "PutCounter":
			g.addCounters(id, a.P["CounterType"], g.amount(rc, a.P.or("CounterNum", "1")))
		}
	}
	g.touch()
	g.fire(Event{Mode: "ChangesZone", Card: refp(g.ref(id)), Player: ctrl, From: from, To: Battlefield})
}

func costText(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "PayLife<", "life <"), "<", " ")
	return strings.ReplaceAll(s, ">", "")
}

// offerCost asks a player to pay an optional cost and pays it.
func (g *Game) offerCost(p, src int, cost, prompt string) bool {
	c, err := parseCost(cost)
	if err != nil {
		return false
	}
	c.Mana.Generic += c.Mana.X * g.S.Cards[src].X
	if !g.canPay(p, src, c, g.manaSources(p, -1)) || !g.yes(p, "pay", prompt, g.ref(src), false) {
		return false
	}
	g.pay(p, src, c, false)
	return true
}

func (g *Game) makeToken(script string, ctrl int, o enterOpts) int {
	s := g.S
	id := len(s.Cards)
	s.Cards = append(s.Cards, Card{ID: id, Def: TokenKey(script), Owner: ctrl, Ctrl: ctrl, Zone: NoZone})
	g.touch()
	g.enter(id, ctrl, o)
	return id
}

func (g *Game) draw(p, n int) {
	pl := &g.S.Players[p]
	for ; n > 0; n-- {
		if len(pl.Library) == 0 {
			pl.DrewEmpty = true
			return
		}
		id := pl.Library[len(pl.Library)-1]
		g.put(id, Hand, false)
		pl.Drawn++
		g.fire(Event{Mode: "Drawn", Card: refp(g.ref(id)), Player: p, N: pl.Drawn})
	}
}

func (g *Game) discard(id int) {
	p := g.S.Cards[id].Owner
	g.put(id, Graveyard, false)
	g.fire(Event{Mode: "Discarded", Card: refp(g.ref(id)), Player: p})
}

func (g *Game) sacrifice(id int) {
	p := g.S.Cards[id].Ctrl
	g.leaving = append(g.leaving, g.ref(id))
	g.put(id, Graveyard, false)
	g.fire(Event{Mode: "Sacrificed", Card: refp(g.ref(id)), Player: p})
	g.leaving = nil
}

func (g *Game) tap(id int) {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield || c.Tapped {
		return
	}
	c.Tapped = true
	g.touch()
	g.fire(Event{Mode: "Taps", Card: refp(g.ref(id)), Player: c.Ctrl})
}

func (g *Game) addCounters(id int, kind string, n int) {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield || n == 0 {
		return
	}
	if c.Counters == nil {
		c.Counters = map[string]int{}
	}
	c.Counters[kind] = max(0, c.Counters[kind]+n)
	if c.Counters[kind] == 0 {
		delete(c.Counters, kind)
	}
	g.touch()
	g.event(Event{Mode: "Counter", Card: refp(g.ref(id)), N: n, Text: kind, Player: c.Ctrl})
}

func (g *Game) gainLife(p, n int) {
	if n <= 0 {
		return
	}
	g.S.Players[p].Life += n
	g.S.Players[p].Gained += n
	g.touch()
	g.fire(Event{Mode: "LifeGained", Player: p, N: n})
}

func (g *Game) loseLife(p, n int) {
	if n <= 0 {
		return
	}
	g.S.Players[p].Life -= n
	g.S.Players[p].Lost += n
	g.touch()
	g.fire(Event{Mode: "LifeLost", Player: p, N: n})
}

// damage deals damage from a source to a permanent or player.
func (g *Game) damage(src, to Ref, n int, combat bool) {
	if n <= 0 {
		return
	}
	sc := g.charsLast(src)
	if to.K == "p" {
		if sc.Has(Infect) {
			g.S.Players[to.I].Poison += n
		} else {
			g.loseLife(to.I, n)
		}
	} else {
		if !g.onField(to) || protected(g.Chars(to.I), sc.Colors) {
			return
		}
		c := &g.S.Cards[to.I]
		if sc.Has(Infect | Wither) {
			g.addCounters(to.I, "M1M1", n)
		} else {
			c.Dmg += n
		}
		if sc.Has(Deathtouch) {
			c.DT = true
		}
		g.touch()
	}
	if sc.Has(Lifelink) {
		g.gainLife(g.ctrlLast(src), n)
	}
	e := Event{Mode: "DamageDone", Card: &src, Source: &src, Target: &to, N: n, Combat: combat, Player: g.ctrlLast(src)}
	g.fire(e)
}

func (g *Game) destroy(ids []int, noRegen bool) {
	var gone []int
	for _, id := range ids {
		if !noRegen && g.regenerate(id) {
			continue
		}
		if c := &g.S.Cards[id]; c.Zone == Battlefield && !g.Chars(id).Has(Indestructible) {
			gone = append(gone, id)
		}
	}
	g.putAll(gone, Graveyard)
}

// regenerate uses up a regeneration shield if the permanent has one.
func (g *Game) regenerate(id int) bool {
	s := g.S
	r := g.ref(id)
	i := slices.IndexFunc(s.Effects, func(e Effect) bool { return e.Regen && e.Ref == r })
	if i < 0 || s.Cards[id].Zone != Battlefield {
		return false
	}
	s.Effects = slices.Delete(s.Effects, i, i+1)
	c := &s.Cards[id]
	c.Tapped, c.Dmg, c.DT = true, 0, false
	for i := range s.Attacks {
		s.Attacks[i].Blockers = slices.DeleteFunc(s.Attacks[i].Blockers, func(b Ref) bool { return b == r })
	}
	s.Attacks = slices.DeleteFunc(s.Attacks, func(a Attack) bool { return a.Card == r })
	g.touch()
	g.event(Event{Mode: "Regenerated", Card: &r, Player: c.Ctrl})
	return true
}

// stateBased applies state-based actions once and reports whether any did anything.
func (g *Game) stateBased() bool {
	s := g.S
	lose := [2]string{}
	for p := range s.Players {
		pl := &s.Players[p]
		switch {
		case pl.Life <= 0:
			lose[p] = pl.Name + " has no life left"
		case pl.Poison >= 10:
			lose[p] = pl.Name + " was poisoned"
		case pl.DrewEmpty:
			lose[p] = pl.Name + " has no cards left to draw"
		}
	}
	switch {
	case lose[0] != "" && lose[1] != "":
		g.finish(-1, "Both players lost")
		return true
	case lose[0] != "":
		g.finish(1, lose[0])
		return true
	case lose[1] != "":
		g.finish(0, lose[1])
		return true
	}
	var die, gone []int
	did := false
	legends := map[string]int{}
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
		if ch.Is("Creature") {
			if ch.T <= 0 {
				gone = append(gone, id)
				continue
			}
			if c.Dmg >= ch.T || c.DT && c.Dmg > 0 {
				if !ch.Has(Indestructible) {
					if g.regenerate(id) {
						did = true
					} else {
						die = append(die, id)
					}
				}
				continue
			}
		}
		aura := ch.Is("Aura")
		if aura || c.Att != nil {
			ok := c.Att != nil && (c.Att.K == "p" || g.onField(*c.Att))
			if ok && c.Att.K == "c" {
				host := g.Chars(c.Att.I)
				ok = !protected(host, ch.Colors) && (aura || host.Is("Creature"))
				if aura && ok {
					ok = getFilter(g.DB.Get(c.Def).enchants()).card(g, c.Att.I, &rctx{src: g.ref(id), you: c.Ctrl})
				}
			}
			if !ok && aura {
				gone = append(gone, id)
			} else if !ok {
				c.Att = nil
				did = true
				g.touch()
			}
		}
		if ch.Is("Legendary") {
			k := g.name(id) + string(rune('0'+c.Ctrl))
			if old, dup := legends[k]; dup { // the newest one stays
				gone = append(gone, old)
			}
			legends[k] = id
		}
	}
	if all := append(gone, die...); len(all) > 0 {
		g.putAll(all, Graveyard)
		return true
	}
	return did
}

// enchants is the filter for what an Aura can be attached to.
func (d *CardDef) enchants() string {
	a, _ := d.kwArg("Enchant")
	a, _, _ = strings.Cut(a, ":")
	return a
}
