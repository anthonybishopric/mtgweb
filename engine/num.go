package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// rctx is the context an expression is read in: who "you" is, what the source
// is, and, while something resolves, which stack item and which of its parts.
type rctx struct {
	src  Ref
	you  int
	it   *Item
	part int
	last bool     // read the last known characteristics of cards that have left
	def  *CardDef // where the text being read was written
	own  []Ref    // what a lasting effect was set up with
	host *Ref     // what has the ability, when src is a card that it is applied to
}

// def is the definition whose SVars rc's text refers to.
func (g *Game) rcDef(rc *rctx) *CardDef {
	if rc.def != nil {
		return rc.def
	}
	if rc.it != nil {
		return g.DB.Get(rc.it.Def)
	}
	return g.def(rc.src.I)
}

// number is a compiled amount expression, such as "Count$Valid Creature.YouCtrl/Twice".
type number struct {
	f    func(g *Game, rc *rctx) int
	uses []string // names of other amounts it needs
	err  error
}

var numberCache sync.Map

func getNumber(e string) *number {
	if n, ok := numberCache.Load(e); ok {
		return n.(*number)
	}
	n := compileNumber(e)
	numberCache.Store(e, n)
	return n
}

// amount evaluates a number in a script: a literal, "X", or the name of an SVar
// that holds an expression.
func (g *Game) amount(rc *rctx, s string) int {
	neg := false
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	} else if strings.HasPrefix(s, "-") {
		s, neg = s[1:], true
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		if d := g.rcDef(rc); d.vars[s] {
			vars := g.notes(rc.src).Vars
			if _, ok := vars[s]; rc.it != nil && rc.it.Kept != nil && rc.it.Kept.Vars != nil && (!ok || rc.it.Kind != "trigger") {
				vars = rc.it.Kept.Vars
			}
			if v, ok := vars[s]; ok {
				return ternary(neg, -v, v)
			}
		}
		if e, ok := g.rcDef(rc).SVars[s]; ok {
			s = e
		} else if s == "X" {
			s = "Count$xPaid"
		}
		if n, err = strconv.Atoi(s); err != nil {
			n = 0
			if x := getNumber(s); x.f != nil {
				n = x.f(g, rc)
			}
		}
	}
	if neg {
		return -n
	}
	return n
}

// amountErr reports why an amount in a card's script cannot be evaluated.
func amountErr(d *CardDef, s string) error { return amountCheck(d, s, 0) }

func amountCheck(d *CardDef, s string, depth int) error {
	s = strings.TrimLeft(s, "+-")
	if depth > 8 {
		return fmt.Errorf("amount loop")
	}
	if d.vars[s] {
		return nil
	} else if e, ok := d.SVars[s]; ok {
		s = e
	} else if s == "X" {
		return nil
	}
	if _, err := strconv.Atoi(s); err == nil {
		return nil
	}
	n := getNumber(s)
	if n.err != nil {
		return n.err
	}
	for _, u := range n.uses {
		if err := amountCheck(d, u, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func badNumber(e string) *number {
	return &number{err: fmt.Errorf("amount %s", strings.SplitN(e, " ", 2)[0])}
}

// need records that an expression refers to another amount.
func (n *number) need(names ...string) {
	for _, s := range names {
		if _, err := strconv.Atoi(strings.TrimLeft(s, "+-")); err != nil {
			n.uses = append(n.uses, s)
		}
	}
}

func compileNumber(e string) *number {
	if r, ok := strings.CutPrefix(e, "DungeonsCompleted$Amount"); ok {
		e = "Count$DungeonsCompleted" + r
	}
	if r, ok := strings.CutPrefix(e, "TriggeredSpellAbility>TargetedObjects$Amount"); ok {
		e = "Count$TriggeredTargetCount" + r
	}
	if r, ok := strings.CutPrefix(e, "TriggeredPlayersOpponentVotedDiff$Amount"); ok {
		e = "Count$VotedDiff" + r
	}
	if r, ok := strings.CutPrefix(e, "TriggeredPlayersAttackedTarget$Amount"); ok {
		e = "Count$PlayersAttacked" + r
	}
	if r, ok := strings.CutPrefix(e, "DungeonsCompleted$Valid Card.named"); ok {
		e = "Count$DungeonCompleted " + r
	}
	for _, k := range []string{"Discarded$", "Returned$"} {
		if r, ok := strings.CutPrefix(e, "CastSA>"+k); ok {
			e = "Collected$" + r // what was given up as the permanent was cast
		}
	}
	e = strings.TrimPrefix(e, "CastSA>")      // the spell that became this permanent, whose Cast the permanent keeps
	if e == "Chosen" || e == "ChosenNumber" { // as in "cmcEQChosen"
		e = "Count$ChosenNumber"
	}
	base, rest, _ := strings.Cut(e, "/")
	// Filters may not contain a slash, so everything after the first is arithmetic.
	n := compileBase(base)
	if n.err != nil || rest == "" {
		return n
	}
	for _, op := range strings.Split(rest, "/") {
		k, a, _ := strings.Cut(op, ".")
		var f func(n, v int) int
		switch k {
		case "Plus":
			f = func(n, v int) int { return n + v }
		case "Minus":
			f = func(n, v int) int { return n - v }
		case "NMinus":
			f = func(n, v int) int { return v - n }
		case "Times":
			f = func(n, v int) int { return n * v }
		case "Twice":
			f = func(n, _ int) int { return n * 2 }
		case "Thrice":
			f = func(n, _ int) int { return n * 3 }
		case "ThirdUp":
			f = func(n, _ int) int { return (n + 2) / 3 }
		case "HalfUp":
			f = func(n, _ int) int { return (n + 1) / 2 }
		case "HalfDown":
			f = func(n, _ int) int { return n / 2 }
		case "Pow":
			f = func(n, v int) int {
				k := 1
				for ; v > 0 && k < 1<<20; v-- {
					k *= n
				}
				return k
			}
		case "Mod":
			f = func(n, v int) int { return n % max(1, v) }
		case "DivideEvenlyDown":
			f = func(n, v int) int { return n / max(1, v) }
		case "DivideEvenlyUp":
			f = func(n, v int) int { return (n + max(1, v) - 1) / max(1, v) }
		case "Negative":
			f = func(n, _ int) int { return -n }
		case "Abs":
			f = func(n, _ int) int { return max(n, -n) }
		case "LimitMax":
			f = func(n, v int) int { return min(n, v) }
		case "LimitMin":
			f = func(n, v int) int { return max(n, v) }
		default:
			return badNumber("math " + k)
		}
		if a != "" {
			n.need(a)
		}
		prev := n.f
		n.f = func(g *Game, rc *rctx) int {
			v := 0
			if a != "" {
				v = g.amount(rc, a)
			}
			return f(prev(g, rc), v)
		}
	}
	return n
}

// refNumber compiles something counted about one card or player.
func refNumber(what string) func(g *Game, rc *rctx, r Ref) int {
	card := func(f func(g *Game, r Ref, c *Chars) int) func(*Game, *rctx, Ref) int {
		return func(g *Game, rc *rctx, r Ref) int {
			r = g.asCard(r)
			if r.K != "c" {
				return 0
			}
			return f(g, r, g.charsLast(r))
		}
	}
	player := func(f func(p *Player) int) func(*Game, *rctx, Ref) int {
		return func(g *Game, rc *rctx, r Ref) int {
			if r.K != "p" {
				return 0
			}
			return f(&g.S.Players[r.I])
		}
	}
	if f, ok := strings.CutPrefix(what, "TotalDamageThisTurn "); ok { // dealt to it by such sources
		if getFilter(f).err != nil {
			return nil
		}
		return func(g *Game, rc *rctx, r Ref) int {
			r = g.asPermanent(r)
			return g.pastSum("DamageDone", func(e *Event) bool {
				return *e.Target == r && e.Source != nil && g.refFits(f, e.Source, rc)
			})
		}
	}
	switch what {
	case "Amount":
		return func(*Game, *rctx, Ref) int { return 1 }
	case "CardPower":
		return card(func(_ *Game, _ Ref, c *Chars) int { return c.P })
	case "StationPower":
		return func(g *Game, rc *rctx, r Ref) int {
			if g.onField(r) {
				return g.crewPower(r.I, rc.src.I, true)
			}
			return g.charsLast(g.asCard(r)).P
		}
	case "CardBasePower":
		return card(func(_ *Game, _ Ref, c *Chars) int { return c.BP })
	case "CardNumNotedTypes":
		return func(g *Game, _ *rctx, r Ref) (n int) {
			for k := range g.notes(r).Vars {
				if strings.HasPrefix(k, "noted:") {
					n++
				}
			}
			return
		}
	case "CardToughness":
		return card(func(_ *Game, _ Ref, c *Chars) int { return c.T })
	case "ChromaSource", "ChromaSource.White", "ChromaSource.Blue", "ChromaSource.Black", "ChromaSource.Red", "ChromaSource.Green": // the colored symbols in its mana cost
		hue := uint8(AnyColor)
		if _, c, ok := strings.Cut(what, "."); ok {
			hue = parseColors(c)
		}
		return func(g *Game, _ *rctx, r Ref) (n int) {
			if r = g.asCard(r); r.K != "c" {
				return
			}
			c := g.def(r.I).Cost
			for _, p := range append(slices.Clone(c.Pips), c.Two...) {
				n += ternary(p&hue != 0, 1, 0)
			}
			return
		}
	case "CardSumPT":
		return card(func(_ *Game, _ Ref, c *Chars) int { return c.P + c.T })
	case "CardManaCost", "CardManaCostLKI":
		now := card(func(g *Game, r Ref, _ *Chars) int { return g.CMC(r.I) })
		return func(g *Game, rc *rctx, r Ref) int {
			if it := g.left(r); it != nil && it.Kind == "spell" {
				return it.MV
			}
			return now(g, rc, r)
		}
	case "CardNumColors":
		return card(func(_ *Game, _ Ref, c *Chars) int {
			n := 0
			for b := uint8(1); b <= Green; b <<= 1 {
				if c.Colors&b != 0 {
					n++
				}
			}
			return n
		})
	case "TotalDamageReceivedThisTurn":
		return func(g *Game, _ *rctx, r Ref) int {
			r = g.asPermanent(r)
			return g.pastSum("DamageDone", func(e *Event) bool { return *e.Target == r })
		}
	case "CommanderCastFromCommandZone":
		return func(g *Game, _ *rctx, r Ref) int { return g.led(g.asCard(r)) }
	case "LifeTotal":
		return player(func(p *Player) int { return p.Life })
	case "RingTemptedYou":
		return player(func(p *Player) int { return p.Marks["ring"] }) // which stops at four
	case "CardsInHand":
		return player(func(p *Player) int { return len(p.Hand) })
	case "CardsInGraveyard":
		return player(func(p *Player) int { return len(p.Grave) })
	case "CardsInLibrary":
		return player(func(p *Player) int { return len(p.Library) })
	case "Counters.Poison":
		return player(func(p *Player) int { return p.Poison })
	case "LifeLostThisTurn":
		return player(func(p *Player) int { return p.Lost })
	case "LifeGainedThisTurn":
		return player(func(p *Player) int { return p.Gained })
	case "CardsDrawn":
		return player(func(p *Player) int { return p.Drawn })
	}
	if f, ok := strings.CutPrefix(what, "Valid "); ok { // whether it is that
		if getFilter(f).err != nil {
			return nil
		}
		return func(g *Game, rc *rctx, r Ref) int { return ternary(g.refFits(f, &r, rc), 1, 0) }
	}
	if k, ok := strings.CutPrefix(what, "CardCounters."); ok {
		if counterWords[k] == "" {
			k = strings.ToUpper(k) // Forge has "Time" as well as "TIME"
		}
		return func(g *Game, _ *rctx, r Ref) int {
			if r = g.asCard(r); r.K == "p" {
				return g.playerCounter(r.I, k)
			} else if r.K != "c" {
				return 0
			}
			c := g.S.Cards[r.I].Counters
			if l := g.lastOf(r); l != nil {
				c = l.Counters
			}
			if k == "ALL" {
				n := 0
				for _, x := range c {
					n += x
				}
				return n
			}
			return c[k]
		}
	}
	return moreRefNumber(what)
}

// sums combine a number over several cards.
func overRefs(what string) func(g *Game, rc *rctx, rs []Ref) int {
	for _, pre := range []string{"Greatest", "Highest", "Lowest", "Least"} {
		k, ok := strings.CutPrefix(what, pre)
		if !ok {
			continue
		}
		f := refNumber(k)
		if f == nil {
			return nil
		}
		low := pre == "Lowest" || pre == "Least"
		return func(g *Game, rc *rctx, rs []Ref) int {
			best := 0
			for i, r := range rs {
				if v := f(g, rc, r); i == 0 || (v < best) == low && v != best {
					best = v
				}
			}
			return best
		}
	}
	distinct := func(f func(g *Game, r Ref) []string) func(*Game, *rctx, []Ref) int {
		return func(g *Game, rc *rctx, rs []Ref) int {
			m := map[string]bool{}
			for _, r := range rs {
				if r.K == "c" {
					for _, s := range f(g, r) {
						m[s] = true
					}
				}
			}
			return len(m)
		}
	}
	if f, of, ok := strings.Cut(strings.TrimPrefix(what, "Valid "), "$"); ok && strings.HasPrefix(what, "Valid ") { // something about those that match
		fl, over := getFilter(f), overRefs(of)
		if fl.err != nil || over == nil {
			return nil
		}
		return func(g *Game, rc *rctx, rs []Ref) int {
			return over(g, rc, slices.DeleteFunc(slices.Clone(rs), func(r Ref) bool { return r.K != "c" || !g.refMatches(fl, r, rc) }))
		}
	}
	if f, ok := strings.CutPrefix(what, "Valid "); ok { // how many of them match
		fl := getFilter(f)
		if fl.err != nil {
			return nil
		}
		return func(g *Game, rc *rctx, rs []Ref) (n int) {
			for _, r := range rs {
				if r = g.asCard(r); r.K == "c" && g.refMatches(fl, r, rc) || r.K == "p" && fl.player(g, r.I, rc) {
					n++
				} else if r.K == "p" && len(fl.players) == 0 && !strings.Contains(f, "Remembered") { // what that player has of it
					x := *rc
					x.you = r.I
					n += g.countValid(&x, f, Battlefield)
				}
			}
			return
		}
	}
	switch what {
	case "CreatureType":
		return distinct(func(g *Game, r Ref) (out []string) {
			for _, t := range g.charsLast(r).Types {
				if creatureType(t) {
					out = append(out, t)
				}
			}
			return
		})
	case "PlaneswalkerType":
		return distinct(func(g *Game, r Ref) (out []string) {
			for _, t := range g.charsLast(r).Types {
				if walkerTypes[t] {
					out = append(out, t)
				}
			}
			return
		})
	case "DifferentCardNames":
		return distinct(func(g *Game, r Ref) []string { return []string{g.name(r.I)} })
	case "DifferentCardPower":
		return distinct(func(g *Game, r Ref) []string { return []string{strconv.Itoa(g.charsLast(r).P)} })
	case "DifferentCardManaCost":
		return distinct(func(g *Game, r Ref) []string { return []string{strconv.Itoa(g.CMC(r.I))} })
	case "Colors":
		return distinct(func(g *Game, r Ref) (out []string) {
			for i, l := range manaLetters[:5] {
				if g.charsLast(r).Colors&(1<<i) != 0 {
					out = append(out, string(l))
				}
			}
			return
		})
	case "SharesCardTypes": // the most cards that have one type in common
		return func(g *Game, _ *rctx, rs []Ref) int {
			most := 1
			for _, t := range cardTypes {
				n := 0
				for _, r := range rs {
					if r.K == "c" && g.charsLast(r).Is(t) {
						n++
					}
				}
				most = max(most, n)
			}
			return most
		}
	case "CardTypes", "CardTypesPermanent":
		return distinct(func(g *Game, r Ref) (out []string) {
			for _, t := range cardTypes {
				if g.charsLast(r).Is(t) && !(what != "CardTypes" && slices.Contains([]string{"Instant", "Sorcery", "Kindred", "Tribal"}, t)) {
					out = append(out, t)
				}
			}
			return
		})
	}
	if f := refNumber(what); f != nil {
		return func(g *Game, rc *rctx, rs []Ref) int {
			n := 0
			for _, r := range rs {
				n += f(g, rc, r)
			}
			return n
		}
	}
	return nil
}

func compileBase(e string) *number {
	kind, arg, _ := strings.Cut(e, "$")
	n := &number{}
	players, among := strings.CutPrefix(kind, "PlayerCountDefined")
	if kind == "PlayerCountRememberedOwner" {
		players, among = "RememberedOwner", true
	} else if strings.HasPrefix(players, "Registered") { // all there are
		among = false
	}
	if among {
		if _, err := definedFunc(players); err != nil {
			return badNumber(kind)
		}
		kind = "PlayerCountPlayers"
	}
	if p, ok := strings.CutPrefix(kind, "PlayerCountProperty"); ok && arg == "Amount" { // how many players have it
		fl := n.filter("Player." + p)
		n.f = func(g *Game, rc *rctx) (k int) {
			for p := range g.S.Players {
				if fl.player(g, p, rc) {
					k++
				}
			}
			return
		}
		if n.err == nil {
			return n
		}
		n = &number{}
	}
	switch kind {
	case "AllTargeted":
		f := overRefs(arg)
		if f == nil {
			return badNumber(e)
		}
		n.f = func(g *Game, rc *rctx) int {
			var all []Ref
			if rc.it != nil {
				for _, p := range rc.it.Parts {
					all = append(all, p.Targets...)
				}
			}
			return f(g, rc, all)
		}
		return n
	case "Number":
		v, err := strconv.Atoi(arg)
		if err != nil {
			return badNumber(e)
		}
		n.f = func(*Game, *rctx) int { return v }
		return n
	case "CostCountersRemoved":
		n.f = func(_ *Game, rc *rctx) int {
			if rc.it == nil {
				return 0
			}
			return rc.it.Less
		}
		return n
	case "SVar":
		n.need(arg)
		n.f = func(g *Game, rc *rctx) int { return g.amount(rc, arg) }
		return n
	case "TriggerCount":
		if !slices.Contains([]string{"DamageAmount", "LifeAmount", "Amount", "Result", "ScryNum", "Number", "CounterNum", "ScryBottom", "CounterAmount"}, arg) {
			return badNumber(e)
		}
		n.f = func(_ *Game, rc *rctx) int {
			if rc.it == nil || rc.it.Trig == nil {
				return 0
			}
			if arg == "ScryBottom" {
				return rc.it.Trig.Item
			}
			if e := rc.it.Trig; arg == "Amount" && e.N == 0 {
				return len(e.Cards)
			}
			return rc.it.Trig.N
		}
		return n
	case "ReplaceCount":
		n.f = func(_ *Game, rc *rctx) int {
			if rc.it != nil && rc.it.rep != nil {
				return rc.it.rep.full
			}
			return 0
		}
		return n
	case "PlayerCountHasLost": // the game is over by then
		n.f = func(*Game, *rctx) int { return 0 }
		return n
	case "PlayerCountPlayers", "PlayerCountOpponents", "PlayerCountPropertyYou", "PlayerCountRemembered", "PlayerCountRememberedController", "PlayerCountDefinedTriggeredPlayer", "PlayerCountRegisteredOpponents", "PlayerCountOther", "PlayerCountDefinedRegistered", "PlayerCountDefinedRegistered.Other", "PlayerCount":
		who := map[string]string{"PlayerCountDefinedRegistered": "Player", "PlayerCountDefinedRegistered.Other": "Player.Other", "PlayerCount": "Player", "PlayerCountPlayers": "Player", "PlayerCountPropertyYou": "You", "PlayerCountRemembered": "Remembered", "PlayerCountRememberedController": "RememberedController", "PlayerCountDefinedTriggeredPlayer": "TriggeredPlayer"}[kind]
		if among {
			who = players
		} else if who == "" {
			who = "Opponent"
		}
		for _, pre := range []string{"Highest", "Lowest", ""} {
			if f, ok := strings.CutPrefix(arg, pre+"Valid"); ok { // each player's own count of something
				c := compileCount("Valid" + f)
				n.err, n.uses = c.err, c.uses
				n.f = func(g *Game, rc *rctx) int {
					best := 0
					for i, r := range g.defined(rc, who) {
						x := *rc
						x.you = r.I
						v := c.f(g, &x)
						if i == 0 || pre == "Highest" && v > best || pre == "Lowest" && v < best {
							best = v
						} else if pre == "" {
							best += v
						}
					}
					return best
				}
				return n
			}
		}
		if arg == "BeenDealtCombatDamageSinceLastTurn" {
			n.f = func(g *Game, rc *rctx) (k int) {
				for _, r := range g.defined(rc, who) {
					pl := &g.S.Players[r.I]
					if g.struck(r.I) || pl.Struck > ternary(pl.Now == g.S.Turn, pl.Prev, pl.Now) {
						k++
					}
				}
				return
			}
			return n
		}
		if p, ok := strings.CutPrefix(arg, "HasProperty"); ok { // how many of them do
			fl := &Filter{}
			if strings.Contains(p, ",") { // within the property
				alt := fl.playerProp(p)
				if alt == nil {
					return badNumber(e)
				}
				fl.players = []playerAlt{alt}
				n.uses = append(n.uses, fl.uses...)
			} else {
				fl = n.filter("Player." + p)
			}
			n.f = func(g *Game, rc *rctx) (k int) {
				for _, r := range g.defined(rc, who) {
					if r.K == "p" && fl.player(g, r.I, rc) {
						k++
					}
				}
				return
			}
			return n
		}
		if r, ok := strings.CutPrefix(arg, "Condition"); ok { // for how many of them a number is so: "ConditionGE3 SpellsCastThisTurn"
			op, what, _ := strings.Cut(r, " ")
			f := refNumber(what)
			if f == nil { // it may be a count that is about "you"
				c := compileCount(what)
				n.err, n.uses = c.err, c.uses
				f = func(g *Game, rc *rctx, r Ref) int { x := *rc; x.you = r.I; return c.f(g, &x) }
			}
			if len(op) < 3 {
				return badNumber(kind + "$" + arg)
			}
			n.need(op[2:])
			n.f = func(g *Game, rc *rctx) (k int) {
				for _, r := range g.defined(rc, who) {
					if compare(g, rc, f(g, rc, r), op) {
						k++
					}
				}
				return
			}
			return n
		}
		f := overRefs(arg)
		if f == nil {
			return badNumber(kind + "$" + arg)
		}
		n.f = func(g *Game, rc *rctx) int { return f(g, rc, g.defined(rc, who)) }
		return n
	case "TriggerObjectsCurrentCastSpells": // what was cast this turn up to and including the spell that triggered this
		f, ok := strings.CutPrefix(arg, "Valid ")
		if !ok {
			return badNumber(e)
		}
		fl := n.filter(f)
		n.f = func(g *Game, rc *rctx) int {
			if rc.it == nil || rc.it.Trig == nil {
				return 0
			}
			return g.past("SpellCast", func(e *Event) bool {
				c := &g.S.Cards[e.Card.I]
				defer func(was int) { c.Ctrl = was }(c.Ctrl)
				c.Ctrl = e.Player // whoever cast it controlled it then
				return e.Seq <= rc.it.Trig.Seq && fl.card(g, e.Card.I, rc)
			})
		}
		return n
	case "Count":
		return compileCount(arg)
	case "":
		return badNumber(e)
	}
	// Otherwise the first word names cards or players: Remembered$CardPower.
	if kind == "ParentTargeted" {
		kind = "ParentTarget"
	}
	who, err := definedFunc(kind)
	f := overRefs(arg)
	if err != nil || f == nil {
		return badNumber(e)
	}
	// What has left the battlefield counts as it last was there, with its
	// counters and all, not as the card that it is now.
	asItWas := strings.HasPrefix(strings.TrimPrefix(kind, "Spawner>"), "TriggeredCard") && regexp.MustCompile(`^(Greatest|Highest|Lowest|Least)?Card(Power|Toughness|SumPT|NumColors|Counters\.)`).MatchString(arg)
	n.f = func(g *Game, rc *rctx) int {
		rs := who(g, rc)
		if asItWas {
			rs = g.asTheyWere(rc, rs)
		}
		if kind == "Remembered" { // the players among them are remembered for something else
			rs = slices.DeleteFunc(slices.Clone(rs), func(r Ref) bool { return r.K == "p" })
		}
		if kind == "ExiledWith" { // cards that have left exile no longer count
			rs = slices.DeleteFunc(slices.Clone(rs), func(r Ref) bool { return g.S.Cards[r.I].Zone != Exile || !g.same(r) })
		}
		return f(g, rc, rs)
	}
	return n
}

func compileCount(arg string) *number {
	n := &number{}
	set := func(f func(g *Game, rc *rctx, me *Player) int) *number {
		n.f = func(g *Game, rc *rctx) int { return f(g, rc, &g.S.Players[rc.you]) }
		return n
	}
	foes := func(f func(p *Player) int, most bool) *number { // the opponents' numbers together, or the greatest of them
		n.f = func(g *Game, rc *rctx) (k int) {
			for i, p := range g.S.Foes(rc.you) {
				if v := f(&g.S.Players[p]); !most {
					k += v
				} else if i == 0 || v > k {
					k = v
				}
			}
			return
		}
		return n
	}
	choice := func(test func(g *Game, rc *rctx) bool, r string) *number { // "Kicked.4.2"
		a, b, ok := strings.Cut(r, ".")
		if !ok {
			return badNumber("Count$" + arg)
		}
		n.need(a, b)
		n.f = func(g *Game, rc *rctx) int { return g.amount(rc, ternary(test(g, rc), a, b)) }
		return n
	}
	switch arg {
	case "TimesMutated":
		return set(func(g *Game, rc *rctx, _ *Player) int {
			if l := g.lastOf(rc.src); l != nil {
				return l.Mutated
			}
			return g.S.Cards[rc.src.I].Mutated
		})
	case "Intensity":
		return set(func(g *Game, rc *rctx, _ *Player) int {
			w, _ := g.def(rc.src.I).kwArg("Starting intensity")
			n, _ := strconv.Atoi(w)
			return n + g.S.Cards[rc.src.I].Grow
		})
	case "xColorPaid B": // of the mana for X; the card costs one more
		return set(func(g *Game, rc *rctx, _ *Player) int {
			if c := g.castOf(rc); c != nil {
				return min(rc.it.X, max(0, c.Each[2]-1))
			}
			return 0
		})
	case "xPaid":
		return set(func(g *Game, rc *rctx, _ *Player) int {
			if rc.it != nil && (rc.it.Kind != "trigger" || rc.it.X > 0) {
				return rc.it.X
			}
			if rc.it != nil && rc.it.Trig != nil && rc.it.Trig.Mode == "Cycled" && rc.it.Trig.Card.I == rc.src.I {
				return rc.it.Trig.N
			}
			if rc.it != nil && rc.it.Trig != nil && rc.it.Trig.Mode == "SpellCast" {
				for i := range g.S.Gone { // countered since
					if x := &g.S.Gone[i]; x.ID == rc.it.Trig.Item && (x.Src.I == rc.src.I || rc.it.Exec == "") {
						return x.X
					}
				}
				if t := rc.it.Trig; rc.it.Exec == "" && t.Card != nil && t.Card.I != rc.src.I { // of somebody's spell
					return g.S.Cards[t.Card.I].X
				}
			}
			return g.S.Cards[rc.src.I].X
		})
	case "YourLifeTotal":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Life })
	case "OppGreatestLifeTotal":
		return foes(func(p *Player) int { return p.Life }, true)
	case "InYourHand", "CardsInYourHand":
		return set(func(_ *Game, _ *rctx, me *Player) int { return len(me.Hand) })
	case "InOppHand":
		return foes(func(p *Player) int { return len(p.Hand) }, false)
	case "InYourGraveyard":
		return set(func(_ *Game, _ *rctx, me *Player) int { return len(me.Grave) })
	case "InYourLibrary":
		return set(func(_ *Game, _ *rctx, me *Player) int { return len(me.Library) })
	case "LifeYouGainedThisTurn":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Gained })
	case "LifeYouLostThisTurn":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Lost })
	case "LifeOppsLostThisTurn":
		return foes(func(p *Player) int { return p.Lost }, false)
	case "YouDrewThisTurn":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Drawn })
	case "YourExtraTurns":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Extras })
	case "YouCastThisGame":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Casts })
	case "YourTurns":
		return set(func(_ *Game, _ *rctx, me *Player) int { return me.Turns })
	case "AttackersDeclared":
		return set(func(g *Game, rc *rctx, _ *Player) int {
			n := 0
			for i := range g.S.Cards {
				if c := &g.S.Cards[i]; c.Did&DidAttack != 0 && g.S.Active == rc.you {
					n++
				}
			}
			return n
		})
	case "RememberedSize":
		return set(func(g *Game, rc *rctx, _ *Player) int {
			return len(g.defined(rc, "Remembered")) + g.notes(rc.src).Vars["RememberedCounters"]
		})
	case "ChosenNumber":
		return set(func(g *Game, rc *rctx, _ *Player) int { return g.notes(rc.src).N })
	case "Domain":
		return set(func(g *Game, rc *rctx, _ *Player) int {
			n := 0
			for _, t := range basicTypes {
				if g.countValid(rc, "Land.YouCtrl+"+t, Battlefield) > 0 {
					n++
				}
			}
			return n
		})
	}
	if m := moreCounts(arg, n, set, foes, choice); m != nil {
		return m
	}
	if strings.HasPrefix(arg, "Card") {
		if f := refNumber(arg); f != nil {
			return set(func(g *Game, rc *rctx, _ *Player) int { return f(g, rc, rc.src) })
		}
	}
	if c, ok := strings.CutPrefix(arg, "Devotion."); ok {
		b := colorNames[strings.ToLower(c)]
		if b == 0 {
			return badNumber("Count$" + arg)
		}
		return set(func(g *Game, rc *rctx, _ *Player) int { return g.devoted(rc.you, b) })
	}
	if c, ok := strings.CutPrefix(arg, "DevotionDual."); ok { // a symbol that is both colours counts once
		x, y, _ := strings.Cut(strings.ToLower(c), ".")
		a, b := colorNames[x], colorNames[y]
		if a == 0 || b == 0 {
			return badNumber("Count$" + arg)
		}
		return set(func(g *Game, rc *rctx, _ *Player) int { return g.devoted(rc.you, a|b) })
	}
	if o, ok := strings.CutPrefix(arg, "OptCost "); ok {
		return set(func(g *Game, rc *rctx, _ *Player) int { return g.castOf(rc).times(o) })
	}
	if r, ok := strings.CutPrefix(arg, "Kicked."); ok {
		return choice(func(g *Game, rc *rctx) bool { return g.castOf(rc).kicks() > 0 }, r)
	}
	if name, r, ok := strings.Cut(arg, "."); ok && conditions[name] != nil {
		return choice(func(g *Game, rc *rctx) bool { return conditions[name](g, rc) }, r)
	}
	if r, ok := strings.CutPrefix(arg, "Compare "); ok { // "Compare Y GE3.4.2": if Y is at least 3 then 4, else 2
		x, r, _ := strings.Cut(r, " ")
		f := strings.SplitN(r, ".", 2)
		if len(f) != 2 || len(f[0]) < 3 {
			return badNumber("Count$" + arg)
		}
		n.need(x, f[0][2:])
		return choice(func(g *Game, rc *rctx) bool { return compare(g, rc, g.amount(rc, x), f[0]) }, f[1])
	}
	if r, ok := strings.CutPrefix(arg, "ThisTurnEntered_"); ok {
		z, r, _ := strings.Cut(r, "_")
		to, from := zoneNames[z], NoZone
		if x, ok := strings.CutPrefix(r, "from_"); ok {
			z, r, _ = strings.Cut(x, "_")
			from = zoneNames[z]
		}
		if to == NoZone {
			return badNumber("Count$" + arg)
		}
		fl := getFilter(r)
		n.err, n.uses = fl.err, fl.uses
		cardsOnly := from == NoZone && to != Battlefield && strings.HasPrefix(r, "Card") // a token is no card
		return set(func(g *Game, rc *rctx, _ *Player) int {
			// It does not matter where they are by now.
			return g.past("ChangesZone", func(e *Event) bool {
				if e.To != to || from != NoZone && e.From != from || e.Alone && cardsOnly {
					return false
				}
				x := *rc
				x.last = from == Battlefield || to == Battlefield && !g.same(*e.Card)
				return fl.card(g, e.Card.I, &x)
			})
		})
	}
	// "Valid Creature.YouCtrl" and "ValidGraveyard Card.YouOwn$GreatestCardPower"
	if k, f, ok := strings.Cut(arg, " "); ok {
		var zs []Zone
		z, isValid := strings.CutPrefix(k, "Valid")
		if z == "" {
			zs = []Zone{Battlefield}
		} else {
			for _, x := range strings.Split(z, ",") {
				if zoneNames[x] == NoZone {
					isValid = false
				}
				zs = append(zs, zoneNames[x])
			}
		}
		if isValid {
			f, over, has := strings.Cut(f, "$")
			if !has {
				over = "Amount"
			}
			sum, fl := overRefs(over), getFilter(f)
			if sum == nil {
				return badNumber("Count$Valid$" + over)
			}
			n.err, n.uses = fl.err, fl.uses
			return set(func(g *Game, rc *rctx, _ *Player) int {
				var rs []Ref
				for _, z := range zs {
					for _, id := range g.zoneCards(z) {
						if fl.card(g, id, rc) && !g.arriving(id, rc, f) {
							rs = append(rs, g.ref(id))
						}
					}
					if id := g.entering - 1; rc.src.K == "c" && rc.src.I == id && g.stillThere(id, z) && fl.card(g, id, rc) {
						rs = append(rs, g.ref(id))
					}
				}
				return sum(g, rc, rs)
			})
		}
	}
	return badNumber("Count$" + arg)
}

// compare tests n against a Forge comparison such as "GE3" or "LTX".
func compare(g *Game, rc *rctx, n int, op string) bool {
	if len(op) < 3 {
		return false
	}
	m := g.amount(rc, op[2:])
	switch op[:2] {
	case "GE":
		return n >= m
	case "LE":
		return n <= m
	case "EQ":
		return n == m
	case "GT":
		return n > m
	case "LT":
		return n < m
	case "NE":
		return n != m
	}
	return false
}

func (g *Game) countValid(rc *rctx, f string, z Zone) (n int) {
	fl := getFilter(f)
	for _, id := range g.zoneCards(z) {
		if fl.card(g, id, rc) && !g.arriving(id, rc, f) {
			n++
		}
	}
	if id := g.entering - 1; rc.src.K == "c" && rc.src.I == id && g.stillThere(id, z) && fl.card(g, id, rc) {
		n++
	}
	return
}

// arriving reports whether a card is one that counts what matches f as it enters
// the battlefield, tapped or with counters, and so does not count itself yet.
func (g *Game) arriving(id int, rc *rctx, f string) bool {
	if g.entering != id+1 {
		return false
	}
	if rc.it != nil && rc.it.rep != nil && rc.src.I != id { // another card's effect on how it enters, like Giada's
		return rc.it.rep.Card != nil && rc.it.rep.Card.I == id
	}
	return rc.src.K == "c" && rc.src.I == id && !strings.Contains(f, "Self")
}

// stillThere reports whether a card is one that comes from a graveyard and counts
// the cards there as it does: it is still among them.
func (g *Game) stillThere(id int, z Zone) bool {
	return z == Graveyard && id >= 0 && g.entering == id+1 && g.exhumed && g.S.Cards[id].Owner == g.S.Cards[id].Ctrl
}

// conditions are named states of the game that abilities check.
var conditions map[string]func(g *Game, rc *rctx) bool

func init() {
	conditions = map[string]func(g *Game, rc *rctx) bool{
		"Solved":        func(g *Game, rc *rctx) bool { return g.S.Cards[rc.src.I].marked("solved") },
		"PlayerTurn":    func(g *Game, rc *rctx) bool { return g.S.Active == rc.you },
		"NotPlayerTurn": func(g *Game, rc *rctx) bool { return g.S.Active != rc.you },
		"Kicked":        func(g *Game, rc *rctx) bool { return g.castOf(rc).kicks() > 0 },
		"Emerged":       castHow("Emerge"),
		"Madness":       castHow("Madness"),
		"Foretold":      castHow("Foretell"),
		"Threshold":     func(g *Game, rc *rctx) bool { return len(g.S.Players[rc.you].Grave) >= 7 },
		"Hellbent":      func(g *Game, rc *rctx) bool { return len(g.S.Players[rc.you].Hand) == 0 },
		"Metalcraft":    func(g *Game, rc *rctx) bool { return g.countValid(rc, "Artifact.YouCtrl", Battlefield) >= 3 },
		"Delirium": func(g *Game, rc *rctx) bool {
			return getNumber("Count$ValidGraveyard Card.YouOwn$CardTypes").f(g, rc) >= 4
		},
		"Morbid": func(g *Game, rc *rctx) bool {
			return slices.ContainsFunc(g.S.Cards, func(c Card) bool {
				return c.Last != nil && c.From == Battlefield && c.Since == g.S.Turn && (c.Zone == Graveyard || c.Zone == NoZone) && c.Last.Chars.Is("Creature")
			})
		},
		"Raid": func(g *Game, rc *rctx) bool {
			return g.S.Active == rc.you && slices.ContainsFunc(g.S.Cards, func(c Card) bool { return c.Did&DidAttack != 0 })
		},
		"Revolt": func(g *Game, rc *rctx) bool {
			return g.past("ChangesZone", func(e *Event) bool { return e.From == Battlefield && e.Item == rc.you }) > 0
		},
		"Landfall": func(g *Game, rc *rctx) bool {
			return g.past("ChangesZone", func(e *Event) bool { return e.To == Battlefield && e.Player == rc.you && g.def(e.Card.I).Is("Land") }) > 0
		},
		"CommittedCrimeThisTurn": func(g *Game, rc *rctx) bool {
			return g.past("CommitCrime", func(e *Event) bool { return e.Player == rc.you }) > 0
		},
		"Void": func(g *Game, rc *rctx) bool {
			return g.past("ChangesZone", func(e *Event) bool {
				return e.From == Battlefield && g.S.Cards[e.Card.I].Last != nil && !g.S.Cards[e.Card.I].Last.Chars.Is("Land")
			}) > 0 ||
				g.past("SpellCast", func(e *Event) bool { return e.Text == "Warp" }) > 0
		},
		"Blessing":      func(g *Game, rc *rctx) bool { return g.blessed(rc.you) },
		"EnduringStory": func(g *Game, rc *rctx) bool { g.distinctions(); return g.S.Players[rc.you].Marks["story"] > 0 },
		"ExtraTurn":     func(g *Game, _ *rctx) bool { return g.S.Bonus },
		"Monarch":       func(g *Game, rc *rctx) bool { return g.S.Monarch == rc.you+1 },
		"MaxSpeed":      func(g *Game, rc *rctx) bool { return g.S.Players[rc.you].Marks["speed"] >= 4 },
		"FatefulHour":   func(g *Game, rc *rctx) bool { return g.S.Players[rc.you].Life <= 5 },
		"Ferocious":     func(g *Game, rc *rctx) bool { return g.countValid(rc, "Creature.YouCtrl+powerGE4", Battlefield) > 0 },
		"Desert": func(g *Game, rc *rctx) bool {
			return g.countValid(rc, "Desert.YouCtrl", Battlefield)+g.countValid(rc, "Desert.YouOwn", Graveyard) > 0
		},
		"Bargain":        func(g *Game, rc *rctx) bool { return g.castOf(rc).times("Bargain") > 0 },
		"Teamwork":       func(g *Game, rc *rctx) bool { return g.castOf(rc).times("Teamwork") > 0 },
		"OptionalCost":   func(g *Game, rc *rctx) bool { return g.castOf(rc).times("Optional") > 0 },
		"StartingPlayer": func(g *Game, rc *rctx) bool { return g.S.First == rc.you },
		"UrzaLands": func(g *Game, rc *rctx) bool {
			for _, t := range []string{"Mine", "Power-Plant", "Tower"} {
				if g.countValid(rc, "Urza's.YouCtrl+"+t, Battlefield) == 0 {
					return false
				}
			}
			return true
		},
	}
}

func castHow(how string) func(g *Game, rc *rctx) bool {
	return func(g *Game, rc *rctx) bool { c := g.castOf(rc); return c != nil && c.How == how }
}

// durations maps Forge's Duration$ words to Until values. "host" lasts while the source stays.
var durations = map[string]string{"": "eot", "Perpetual": "ever", "UntilUnattached": "unattached", "EOT": "eot", "Permanent": "perm", "UntilYourNextTurn": "next", "UntilEndOfCombat": "eoc", "UntilHostLeavesPlayOrEndOfCombat": "eoc", "UntilHostLeavesPlay": "host",
	"UntilEndOfTurn": "eot", "EndOfTurn": "eot", "AsLongAsInPlay": "host", "UntilHostLeavesPlayOrEOT": "eothost", "AsLongAsControl": "hostctl", "UntilTheEndOfYourNextTurn": "nextend", "UntilTheEndOfYourNextUntap": "nextuntap",
	"UntilUntaps": "hosttap", "UntilYourNextEndStep": "nextstep", "UntilNextEndStep": "anystep", "UntilYourNextUpkeep": "nextup", "UntilLoseControlOfHost": "hostctl", "UntilTargetedUntaps": "tgttap"}
