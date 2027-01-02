package engine

import (
	"fmt"
	"slices"
	"strings"
)

// This file holds the mechanics that live in the rules rather than on a card:
// the monarch and the initiative, dungeons, the Ring, day and night, speed,
// phasing, battles and rooms.

// distinctions grants what a player keeps for the rest of the game once earned.
func (g *Game) distinctions() {
	for p := range g.S.Players {
		m := g.S.Players[p].Marks
		has := func(kw string) bool {
			return slices.ContainsFunc(g.S.Field, func(id int) bool { return g.S.Cards[id].Ctrl == p && g.hasKeyword(g.Chars(id), kw) })
		}
		rc := &rctx{you: p}
		if m["blessing"] == 0 && has("Ascend") {
			g.ascend(rc)
		}
		if m["story"] == 0 && has("Storied") && g.countValid(rc, "Permanent.YouCtrl+Historic", Battlefield) >= 3 {
			g.markPlayer(p, "story", 1)
		}
		if m["speed"] == 0 && has("Start your engines") {
			g.markPlayer(p, "speed", 1)
		}
	}
}

// blessed reports whether a player has the city's blessing, which ascend gives
// at once, even while something is still resolving.
func (g *Game) blessed(p int) bool {
	g.distinctions()
	return g.S.Players[p].Marks["blessing"] > 0
}

func (g *Game) ascend(rc *rctx) {
	if g.S.Players[rc.you].Marks["blessing"] == 0 && g.countValid(rc, "Permanent.YouCtrl", Battlefield) >= 10 {
		g.markPlayer(rc.you, "blessing", 1)
	}
}

// later puts a rule's own triggered ability on the stack.
func (g *Game) later(p int, src Ref, def, key, text string, own ...Ref) {
	g.S.Waiting = append(g.S.Waiting, Item{Kind: "trigger", Def: def, Src: src, Ctrl: p, Exec: key, Text: text, Own: own})
}

// takeTitle makes a player the monarch or gives them the initiative.
func (g *Game) takeTitle(p int, src Ref, what string) {
	s := g.S
	if what == "monarch" {
		if s.Monarch == p+1 {
			return
		}
		e := Event{Mode: "BecomeMonarch", Player: p, Aims: holder(s.Monarch)}
		s.Monarch, s.Title[0] = p+1, src
		g.touch()
		g.fire(e)
		return
	}
	e := Event{Mode: "TakesInitiative", Player: p, Aims: holder(s.Holder)}
	s.Holder, s.Title[1] = p+1, src
	g.touch()
	g.fire(e)
	g.venture(p, src, "undercity")
}

// holder is who had a title until now, for the log.
func holder(p int) []Ref {
	if p == 0 {
		return nil
	}
	return []Ref{PlayerRef(p - 1)}
}

var dungeons = []string{"lost_mine_of_phandelver", "tomb_of_annihilation", "dungeon_of_the_mad_mage"}

// venture moves a player into the next room of their dungeon, or into a new one.
func (g *Game) venture(p int, src Ref, into string) {
	pl := &g.S.Players[p]
	var next []string
	d := g.DB.Get(pl.Dungeon)
	if pl.Dungeon != "" && d.Ability("V:"+pl.Room) != nil {
		next = names(d.Ability("V:" + pl.Room).P["NextRoom"])
	}
	if len(next) == 0 {
		names := slices.DeleteFunc(slices.Clone(dungeons), func(n string) bool { return !g.DB.Has(TokenKey(n)) })
		if into != "" {
			names = []string{into}
		}
		i := 0
		if len(names) > 1 {
			var labels []string
			for _, n := range names {
				labels = append(labels, g.DB.Get(TokenKey(n)).Name)
			}
			i = g.chooseN(p, "dungeon", "Choose a dungeon", src, labels)
		}
		pl.Dungeon = TokenKey(names[i])
		d = g.DB.Get(pl.Dungeon)
		rooms, _ := d.kwArg("Dungeon")
		next = strings.Split(rooms, ",")[:1]
	}
	i := 0
	if len(next) > 1 {
		var labels []string
		for _, n := range next {
			a := d.Ability("V:" + n)
			labels = append(labels, a.P["RoomName"]+": "+a.P["SpellDescription"])
		}
		i = g.chooseN(p, "room", d.Name+": choose a room", src, labels)
	}
	pl.Room = next[i]
	a := d.Ability("V:" + pl.Room)
	g.fire(Event{Mode: "RoomEntered", Player: p, Text: a.P["RoomName"]})
	g.later(p, src, pl.Dungeon, a.Key, a.P["RoomName"])
	if a.P["NextRoom"] == "" { // the last one: the dungeon is complete
		pl.Dungeon, pl.Room = "", ""
		g.markPlayer(p, "dungeon:"+d.Name, pl.Marks["dungeon:"+d.Name]+1)
		g.markPlayer(p, "dungeons", pl.Marks["dungeons"]+1)
		g.fire(Event{Mode: "DungeonCompleted", Player: p})
	}
}

// tempt is "the Ring tempts you".
func (g *Game) tempt(p int, src Ref) {
	g.markPlayer(p, "ring", min(4, g.S.Players[p].Marks["ring"]+1))
	e := Event{Mode: "RingTemptsYou", Player: p}
	if ids := g.matching(&rctx{you: p, src: src}, "Creature.YouCtrl", Battlefield); len(ids) > 0 {
		id := g.chooseCards(p, ids, 1, 1, "counter", "Choose your Ring-bearer", false)[0]
		for _, x := range g.S.Field {
			if c := &g.S.Cards[x]; c.Ctrl == p {
				c.mark("ringbearer", x == id)
			}
		}
		e.Card = refp(g.ref(id))
	}
	g.touch()
	g.fire(e)
}

// setDay makes it day or night, and turns over what depends on it.
func (g *Game) setDay(d string) {
	if g.S.Day == d {
		return
	}
	was := g.S.Day
	g.S.Day = d
	g.event(Event{Mode: "Day", Text: d})
	for _, id := range slices.Clone(g.S.Field) {
		if _, ok := g.def(id).kwArg(ternary(d == "night", "Daybound", "Nightbound")); ok {
			g.turnOver(id)
		}
	}
	if was != "" {
		g.trigger(Event{Mode: "DayTimeChanges"})
	}
}

// phase takes permanents out of the game's sight, or brings one back.
func (g *Game) phaseOut(ids []int) {
	s := g.S
	for _, id := range slices.Clone(ids) {
		for _, x := range slices.Clone(s.Field) {
			if a := s.Cards[x].Att; a != nil && *a == g.ref(id) && !slices.Contains(ids, x) {
				g.phaseOut([]int{x})
			}
		}
		if c := &s.Cards[id]; c.Zone == Battlefield {
			s.Field = remove(s.Field, id)
			g.leaveCombat(id)
			c.Zone, c.Back = Phased, c.Ctrl+1
			g.touch()
			g.fire(Event{Mode: "PhaseOut", Card: refp(g.ref(id)), Player: c.Ctrl})
		}
	}
}

func (g *Game) phaseIn(p int) {
	var ids []int // what is phased out when this begins says what may return
	for id := range g.S.Cards {
		if c := &g.S.Cards[id]; c.Zone == Phased && c.Back == p+1 && !g.anyStatic("CantPhaseIn", func(l *live) bool { return g.about(l, "ValidCard", g.ref(id)) }) {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		if c := &g.S.Cards[id]; c.Zone == Phased {
			c.Zone, c.Back = Battlefield, 0
			g.S.Field = append(g.S.Field, id)
			g.touch()
			g.fire(Event{Mode: "PhaseIn", Card: refp(g.ref(id)), Player: p})
		}
	}
}

// defeat is what happens to a battle with no defence left.
func (g *Game) defeat(id int) {
	p := g.S.Cards[id].Ctrl
	if !g.Chars(id).Is("Siege") {
		g.put(id, Graveyard, false)
		return
	}
	g.put(id, Exile, false)
	if g.S.Cards[id].Zone == Exile {
		g.later(p, g.ref(id), "rules", "V:Siege", g.name(id)+" was defeated")
	}
}

// unlocked is what follows opening one door of a room.
func (g *Game) unlocked(id int, door string) {
	c := &g.S.Cards[id]
	g.fire(Event{Mode: "UnlockDoor", Card: refp(g.ref(id)), Player: c.Ctrl, Text: door})
	if c := &g.S.Cards[id]; c.marked("door1") && c.marked("door2") {
		g.trigger(Event{Mode: "FullyUnlock", Card: refp(g.ref(id)), Player: c.Ctrl})
	}
}

// locked lists the doors of a room that are still closed: 1, 2 or both.
func (g *Game) locked(id int) (out []int) {
	c := &g.S.Cards[id]
	d := g.DB.Get(c.Def)
	if c.As != "" {
		d = g.DB.Get(strings.TrimSuffix(c.As, "//2"))
	}
	if !d.Is("Room") || d.Alt == nil {
		return nil
	}
	for n := 1; n <= 2; n++ {
		if !c.marked(fmt.Sprint("door", n)) {
			out = append(out, n)
		}
	}
	return
}

// door is the half of a room behind its first or second door.
func (g *Game) door(id, n int) *CardDef {
	c := &g.S.Cards[id]
	k := strings.TrimSuffix(ternary(c.As != "", c.As, c.Def), "//2")
	return g.DB.Get(k + ternary(n == 2, "//2", ""))
}

func (g *Game) unlock(id, n int) {
	c := &g.S.Cards[id]
	if len(g.locked(id)) == 2 { // the first one decides which face is up
		if c.As == "" {
			c.Side = n - 1
		}
	}
	c.mark(fmt.Sprint("door", n), true)
	g.touch()
	g.unlocked(id, g.door(id, n).Key)
}

// manifest puts cards onto the battlefield face down.
func (g *Game) manifest(p int, ids []int, cloak bool) (out []Ref) {
	for _, id := range ids {
		if c := &g.S.Cards[id]; c.Token {
			continue
		} else if c.Zone == Hand {
			g.slips(c.Owner, id)
		}
		g.enter(id, p, enterOpts{down: p + 1, as: ternary(cloak, "facedown ward", "facedown"), mark: "manifested"})
		if g.S.Cards[id].Zone == Battlefield {
			out = append(out, g.ref(id))
		}
	}
	return
}

// radiate is what rad counters do at the start of a player's first main phase.
func (g *Game) radiate(p int) {
	e := Event{Mode: "Mill", Player: p, N: g.playerCounter(p, "RAD")}
	if e.N == 0 || !g.replace(&e) {
		return
	}
	n := 0
	for _, id := range g.top(p, e.N) {
		if !g.def(id).Is("Land") {
			n++
		}
		g.putFor(id, Graveyard, false, "mill")
	}
	for range n {
		if g.anyStatic("GainLifeRadiation", func(l *live) bool { return g.about(l, "ValidPlayer", PlayerRef(p)) }) {
			g.gainLife(p, 1)
		} else {
			g.loseLife(p, 1)
		}
		if g.playerCounter(p, "RAD") > 0 {
			g.playerCounters(p, "RAD", -1)
		}
	}
}

// convert is a mana cost as a player may pay it, given "you may spend mana as
// though it were mana of any color".
func (g *Game) convert(p int, m ManaCost, sp *spend) ManaCost {
	m = g.forLife(p, m)
	if len(m.Pips) == 0 || sp == nil {
		return m
	}
	less := uint8(0) // mana of this kind alone may be of any color
	only := func(l *live) bool {
		k, ok := map[string]uint8{"C->AnyColor": Colorless, "Blue->AnyColor": 1 << 1}[l.P["ManaConversion"]]
		less |= k
		return ok
	}
	any := g.anyStatic("ManaConvert", func(l *live) bool {
		x := act{id: sp.id, d: sp.d, a: sp.a, by: p, kind: ternary(sp.a == nil, "Spell", "Activated")}
		ok := g.about(l, "ValidPlayer", PlayerRef(p)) && g.about(l, "ValidCard", g.ref(sp.id)) && (!l.P.has("ValidSA") || g.actOK(l.P["ValidSA"], x, &l.rc))
		return ok && !only(l)
	})
	any = any || sp.a == nil && slices.Contains(g.Chars(sp.id).Text, "Prismatic")
	any = any || sp.a != nil && sp.a.Def != nil && g.anyStatic("Continuous", func(l *live) bool { // for an ability it has from something else
		return l.P.has("ManaConversion") && g.about(l, "Affected", g.ref(sp.id)) && (l.src == sp.id || !l.P.has("AffectedDefined")) && l.rc.you == p && sp.a.Def.Key != g.defKey(sp.id) && !only(l)
	})
	if !any {
		if less != 0 {
			m.Pips = slices.Clone(m.Pips)
			for i := range m.Pips {
				m.Pips[i] |= less
			}
		}
		return m
	}
	n := ManaCost{Generic: m.Generic, X: m.X, None: m.None, Two: m.Two}
	for _, pip := range m.Pips {
		if pip&phyrexian != 0 {
			n.Pips = append(n.Pips, AnyColor|Colorless|phyrexian)
		} else {
			n.Generic++
		}
	}
	return n
}

// counterWords are the keywords that counters named after them give.
var counterWords = map[string]string{}

func init() {
	for _, k := range []string{"Flying", "First Strike", "Double Strike", "Deathtouch", "Haste", "Hexproof", "Indestructible", "Lifelink", "Menace", "Reach", "Trample", "Vigilance",
		"Shadow", "Decayed", "Exalted", "Changeling", "Skulk", "Prowess", "Shroud"} {
		counterWords[k], counterWords[strings.ToUpper(k)] = k, k
	}
}
