package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Filter is a compiled Forge "valid" expression, such as
// "Creature.YouCtrl+withFlying,Player.Opponent": comma-separated alternatives,
// each a type and then properties that must all hold.
type Filter struct {
	alts    []cardAlt
	players []playerAlt
	err     error
}

type cardAlt []func(g *Game, id int, rc *rctx) bool
type playerAlt func(g *Game, p int, rc *rctx) bool

var filterCache sync.Map

func getFilter(s string) *Filter {
	if f, ok := filterCache.Load(s); ok {
		return f.(*Filter)
	}
	f := compileFilter(s)
	filterCache.Store(s, f)
	return f
}

func (f *Filter) card(g *Game, id int, rc *rctx) bool {
	for _, a := range f.alts {
		ok := true
		for _, t := range a {
			if !t(g, id, rc) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (f *Filter) player(g *Game, p int, rc *rctx) bool {
	for _, a := range f.players {
		if a(g, p, rc) {
			return true
		}
	}
	return false
}

func compileFilter(s string) *Filter {
	f := &Filter{}
	for _, alt := range strings.Split(s, ",") {
		base, props, _ := strings.Cut(strings.TrimSpace(alt), ".")
		switch base {
		case "Any":
			f.alts = append(f.alts, cardAlt{typeTest("Creature")})
			f.players = append(f.players, func(*Game, int, *rctx) bool { return true })
			continue
		case "You":
			f.players = append(f.players, func(_ *Game, p int, rc *rctx) bool { return p == rc.you })
			continue
		case "Opponent":
			f.players = append(f.players, func(_ *Game, p int, rc *rctx) bool { return p != rc.you })
			continue
		case "Player":
			switch props {
			case "":
				f.players = append(f.players, func(*Game, int, *rctx) bool { return true })
			case "You":
				f.players = append(f.players, func(_ *Game, p int, rc *rctx) bool { return p == rc.you })
			case "Opponent", "Other":
				f.players = append(f.players, func(_ *Game, p int, rc *rctx) bool { return p != rc.you })
			default:
				f.err = fmt.Errorf("player filter %s", props)
			}
			continue
		}
		var a cardAlt
		switch {
		case base == "Card" || base == "Spell":
		case base == "Permanent":
			a = append(a, func(g *Game, id int, rc *rctx) bool {
				c := g.look(id, rc)
				return !c.Is("Instant") && !c.Is("Sorcery")
			})
		case base != "" && base[0] >= 'A' && base[0] <= 'Z' && !strings.ContainsAny(base, " _$"):
			a = append(a, typeTest(base))
		default:
			f.err = fmt.Errorf("filter base %q", base)
		}
		if props != "" {
			for _, p := range strings.Split(props, "+") {
				t, err := compileProp(p)
				if err != nil {
					f.err = err
					continue
				}
				a = append(a, t)
			}
		}
		f.alts = append(f.alts, a)
	}
	return f
}

func typeTest(t string) func(*Game, int, *rctx) bool {
	return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Is(t) }
}

// look is a card's characteristics as the thing being resolved should see them:
// the last known ones if it is a permanent that has just left.
func (g *Game) look(id int, rc *rctx) *Chars {
	if rc != nil && rc.last && g.S.Cards[id].Last != nil {
		return &g.S.Cards[id].Last.Chars
	}
	return g.Chars(id)
}

func (g *Game) lookCtrl(id int, rc *rctx) int {
	if rc != nil && rc.last && g.S.Cards[id].Last != nil {
		return g.S.Cards[id].Last.Ctrl
	}
	return g.S.Cards[id].Ctrl
}

func compileProp(p string) (func(*Game, int, *rctx) bool, error) {
	card := func(f func(g *Game, c *Card, rc *rctx) bool) (func(*Game, int, *rctx) bool, error) {
		return func(g *Game, id int, rc *rctx) bool { return f(g, &g.S.Cards[id], rc) }, nil
	}
	switch p {
	case "YouCtrl", "YouControl":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) == rc.you }, nil
	case "OppCtrl", "YouDontCtrl":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) != rc.you }, nil
	case "YouOwn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.Owner == rc.you })
	case "OppOwn", "YouDontOwn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.Owner != rc.you })
	case "Self":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.ID == rc.src.I })
	case "Other", "StrictlyOther":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.ID != rc.src.I })
	case "tapped":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return c.Tapped })
	case "untapped":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return !c.Tapped })
	case "token":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return strings.HasPrefix(c.Def, "token:") })
	case "nonToken", "!token":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return !strings.HasPrefix(c.Def, "token:") })
	case "attacking":
		return func(g *Game, id int, _ *rctx) bool { return g.attackIndex(id) >= 0 }, nil
	case "nonattacking", "!attacking", "notattacking":
		return func(g *Game, id int, _ *rctx) bool { return g.attackIndex(id) < 0 }, nil
	case "blocking":
		return func(g *Game, id int, _ *rctx) bool { return g.blocking(id) >= 0 }, nil
	case "blocked":
		return func(g *Game, id int, _ *rctx) bool { i := g.attackIndex(id); return i >= 0 && g.S.Attacks[i].Blocked }, nil
	case "unblocked":
		return func(g *Game, id int, _ *rctx) bool {
			i := g.attackIndex(id)
			return i >= 0 && !g.S.Attacks[i].Blocked && g.S.Phase >= Blockers
		}, nil
	case "EnchantedBy", "EquippedBy", "AttachedBy":
		return func(g *Game, id int, rc *rctx) bool {
			src := &g.S.Cards[rc.src.I]
			a := src.Att
			if src.Z != rc.src.Z && src.Last != nil {
				a = src.Last.Att
			}
			return a != nil && a.K == "c" && a.I == id
		}, nil
	case "IsRemembered":
		return card(func(_ *Game, c *Card, rc *rctx) bool {
			return rc.it != nil && slices.ContainsFunc(rc.it.Mem, func(r Ref) bool { return r.K == "c" && r.I == c.ID })
		})
	case "enchanted", "equipped":
		want := map[string]string{"enchanted": "Aura", "equipped": "Equipment"}[p]
		return func(g *Game, id int, _ *rctx) bool {
			for _, x := range g.S.Field {
				if a := g.S.Cards[x].Att; a != nil && a.K == "c" && a.I == id && g.DB.Get(g.S.Cards[x].Def).Is(want) {
					return true
				}
			}
			return false
		}, nil
	case "Colorless":
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Colors == 0 }, nil
	case "nonColorless":
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Colors != 0 }, nil
	case "MultiColor", "nonMultiColor", "MonoColor":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.look(id, rc).Colors
			switch p {
			case "MultiColor":
				return c&(c-1) != 0
			case "MonoColor":
				return c != 0 && c&(c-1) == 0
			}
			return c&(c-1) == 0
		}, nil
	case "Historic":
		return func(g *Game, id int, rc *rctx) bool {
			c := g.look(id, rc)
			return c.Is("Artifact") || c.Is("Legendary") || c.Is("Saga")
		}, nil
	case "ThisTurnEntered":
		return card(func(g *Game, c *Card, _ *rctx) bool { return c.Sick })
	case "TopLibrary":
		return card(func(g *Game, c *Card, _ *rctx) bool {
			l := g.S.Players[c.Owner].Library
			return len(l) > 0 && l[len(l)-1] == c.ID
		})
	case "kicked":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return c.Kicked })
	}
	if k, ok := strings.CutPrefix(p, "without"); ok {
		if b, ok := parseKW(k); ok {
			return func(g *Game, id int, rc *rctx) bool { return !g.look(id, rc).Has(b) }, nil
		}
	} else if k, ok := strings.CutPrefix(p, "with"); ok {
		if b, ok := parseKW(k); ok {
			return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Has(b) }, nil
		}
	}
	if n, ok := strings.CutPrefix(p, "named"); ok {
		return func(g *Game, id int, _ *rctx) bool { return g.DB.Get(g.S.Cards[id].Def).Name == n }, nil
	}
	if r, ok := strings.CutPrefix(p, "counters_"); ok {
		op, kind, _ := strings.Cut(r, "_")
		if len(op) < 3 || amountErr(nil, op[2:]) != nil {
			return nil, fmt.Errorf("property %s", p)
		}
		return func(g *Game, id int, rc *rctx) bool {
			c := &g.S.Cards[id]
			n := c.Counters[kind]
			if rc.last && c.Last != nil {
				n = c.Last.Counters[kind]
			}
			return compare(g, rc, n, op)
		}, nil
	}
	for _, m := range []string{"cmc", "power", "toughness"} {
		r, ok := strings.CutPrefix(p, m)
		if !ok || len(r) < 3 {
			continue
		}
		switch r[:2] {
		case "LE", "GE", "EQ", "LT", "GT", "NE":
		default:
			continue
		}
		return func(g *Game, id int, rc *rctx) bool {
			c, n := g.look(id, rc), 0
			switch m {
			case "cmc":
				n = g.CMC(id)
			case "power":
				n = c.P
			case "toughness":
				n = c.T
			}
			return compare(g, rc, n, r)
		}, nil
	}
	neg := false
	q := p
	for _, pre := range []string{"non", "!"} {
		if r, ok := strings.CutPrefix(q, pre); ok {
			neg, q = true, r
			break
		}
	}
	if b, ok := colorNames[strings.ToLower(q)]; ok {
		return func(g *Game, id int, rc *rctx) bool { return (g.look(id, rc).Colors&b != 0) != neg }, nil
	}
	if notCreatureTypes[q] || knownSubtypes[q] {
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Is(q) != neg }, nil
	}
	return nil, fmt.Errorf("property %s", p)
}

// knownSubtypes guards against reading an unknown property as a type name. It is
// filled from the types of the cards that are parsed.
var knownSubtypes = map[string]bool{}

// RegisterSubtypes must be called with every parsed card's types before any filter is compiled.
func RegisterSubtypes(types []string) {
	for _, t := range types {
		if creatureType(t) {
			knownSubtypes[t] = true
		}
	}
}

// CMC is a card's mana value; on the stack it counts X.
func (g *Game) CMC(id int) int {
	c := &g.S.Cards[id]
	d := g.DB.Get(c.Def)
	n := d.Cost.CMC()
	if c.Zone == StackZone {
		n += d.Cost.X * c.X
	}
	return n
}

func (g *Game) countValid(rc *rctx, f string, z Zone) (n int) {
	fl := getFilter(f)
	for _, id := range g.zoneCards(z) {
		if fl.card(g, id, rc) {
			n++
		}
	}
	return
}

// zoneCards lists every card in a zone, both players' together.
func (g *Game) zoneCards(z Zone) []int {
	a, b := &g.S.Players[0], &g.S.Players[1]
	switch z {
	case Battlefield:
		return g.S.Field
	case Library:
		return slices.Concat(a.Library, b.Library)
	case Hand:
		return slices.Concat(a.Hand, b.Hand)
	case Graveyard:
		return slices.Concat(a.Grave, b.Grave)
	case Exile:
		return slices.Concat(a.Exile, b.Exile)
	case StackZone:
		var out []int
		for _, it := range g.S.Stack {
			if it.Kind == "spell" {
				out = append(out, it.Src.I)
			}
		}
		return out
	}
	return nil
}

// rctx is the context an expression is read in: who "you" is, what the source
// is, and, while something resolves, which stack item and which of its parts.
type rctx struct {
	src  Ref
	you  int
	it   *Item
	part int
	last bool // read the last known characteristics of cards that have left
}

// amount evaluates a number in a script: a literal, "X", or the name of an SVar
// that holds a Count$ expression. amountErr accepts exactly what this handles.
func (g *Game) amount(rc *rctx, s string) int {
	neg := false
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	} else if strings.HasPrefix(s, "-") {
		s, neg = s[1:], true
	}
	n := 0
	if v, err := strconv.Atoi(s); err == nil {
		n = v
	} else {
		d := g.DB.Get(g.S.Cards[rc.src.I].Def)
		if rc.it != nil {
			d = g.DB.Get(rc.it.Def)
		}
		if e, ok := d.SVars[s]; ok {
			n = g.eval(rc, e)
		} else {
			n = g.eval(rc, s)
		}
	}
	if neg {
		return -n
	}
	return n
}

func mathOps(e string) (string, []string) {
	f := strings.Split(e, "/")
	return f[0], f[1:]
}

func (g *Game) eval(rc *rctx, e string) int {
	e, ops := mathOps(e)
	n := g.evalBase(rc, e)
	for _, op := range ops {
		k, a, _ := strings.Cut(op, ".")
		v := 0
		if a != "" {
			v = g.amount(rc, a)
		}
		switch k {
		case "Plus":
			n += v
		case "Minus":
			n -= v
		case "NMinus":
			n = v - n
		case "Times":
			n *= v
		case "Twice":
			n *= 2
		case "Thrice":
			n *= 3
		case "HalfUp":
			n = (n + 1) / 2
		case "HalfDown":
			n /= 2
		case "Negative":
			n = -n
		case "LimitMax":
			n = min(n, v)
		case "LimitMin":
			n = max(n, v)
		}
	}
	return n
}

func (g *Game) cardNumber(r Ref, what string) int {
	c := g.charsLast(r)
	switch what {
	case "CardPower":
		return c.P
	case "CardToughness":
		return c.T
	case "CardManaCost":
		return g.CMC(r.I)
	case "Amount":
		return 1
	}
	if k, ok := strings.CutPrefix(what, "CardCounters."); ok {
		card := &g.S.Cards[r.I]
		if card.Z != r.Z && card.Last != nil {
			return card.Last.Counters[k]
		}
		return card.Counters[k]
	}
	return 0
}

func (g *Game) evalBase(rc *rctx, e string) int {
	s := g.S
	kind, arg, _ := strings.Cut(e, "$")
	switch kind {
	case "Number":
		n, _ := strconv.Atoi(arg)
		return n
	case "SVar":
		return g.amount(rc, arg)
	case "TriggerCount":
		if rc.it != nil && rc.it.Trig != nil {
			return rc.it.Trig.N
		}
		return 0
	case "Targeted", "ParentTargeted", "TriggeredCard", "Sacrificed", "Remembered", "Discarded", "Enchanted", "Equipped":
		if kind == "ParentTargeted" {
			kind = "Targeted"
		}
		rs := g.defined(rc, kind)
		if kind == "Sacrificed" || kind == "Discarded" {
			rs = nil
			if rc.it != nil {
				rs = rc.it.Paid
			}
		}
		n := 0
		for _, r := range rs {
			if r.K == "c" {
				n += g.cardNumber(r, arg)
			}
		}
		return n
	case "Count":
	default:
		return 0
	}
	me, opp := &s.Players[rc.you], &s.Players[1-rc.you]
	switch arg {
	case "xPaid":
		if rc.it != nil && rc.it.Kind != "trigger" {
			return rc.it.X
		}
		return s.Cards[rc.src.I].X
	case "YourLifeTotal":
		return me.Life
	case "OppGreatestLifeTotal":
		return opp.Life
	case "InYourHand":
		return len(me.Hand)
	case "InOppHand":
		return len(opp.Hand)
	case "InYourGraveyard":
		return len(me.Grave)
	case "InYourLibrary":
		return len(me.Library)
	case "LifeYouGainedThisTurn":
		return me.Gained
	case "LifeOppsLostThisTurn":
		return opp.Lost
	case "YouDrewThisTurn":
		return me.Drawn
	case "AttackersDeclared":
		if s.Active == rc.you {
			return len(s.Attacks)
		}
		return 0
	case "Domain":
		n := 0
		for _, t := range []string{"Plains", "Island", "Swamp", "Mountain", "Forest"} {
			if g.countValid(rc, "Land.YouCtrl+"+t, Battlefield) > 0 {
				n++
			}
		}
		return n
	}
	if strings.HasPrefix(arg, "Card") {
		return g.cardNumber(rc.src, arg)
	}
	if r, ok := strings.CutPrefix(arg, "Kicked."); ok {
		a, b, _ := strings.Cut(r, ".")
		if s.Cards[rc.src.I].Kicked || rc.it != nil && rc.it.Kicked {
			return g.amount(rc, a)
		}
		return g.amount(rc, b)
	}
	if n, a, b, op, ok := countCompare(arg); ok {
		if compare(g, rc, g.amount(rc, n), op) {
			return g.amount(rc, a)
		}
		return g.amount(rc, b)
	}
	if k, f, ok := strings.Cut(arg, " "); ok {
		if z, ok := countZone(k); ok {
			return g.countValid(rc, f, z)
		}
	}
	return 0
}

// countCompare splits "Compare Y GE3.4.2": if Y is at least 3 then 4, else 2.
func countCompare(arg string) (n, yes, no, op string, ok bool) {
	r, ok := strings.CutPrefix(arg, "Compare ")
	if !ok {
		return
	}
	n, r, _ = strings.Cut(r, " ")
	f := strings.Split(r, ".")
	if len(f) != 3 || len(f[0]) < 3 {
		return n, "", "", "", false
	}
	return n, f[1], f[2], f[0], true
}

func countZone(k string) (Zone, bool) {
	z, ok := strings.CutPrefix(k, "Valid")
	if !ok {
		return NoZone, false
	}
	if z == "" {
		return Battlefield, true
	}
	zn, ok := zoneNames[z]
	return zn, ok
}

// amountErr reports why an amount cannot be evaluated. d is nil where no SVar may be used.
func amountErr(d *CardDef, s string) error {
	s = strings.TrimLeft(s, "+-")
	if _, err := strconv.Atoi(s); err == nil {
		return nil
	}
	if d == nil {
		// Filters are compiled without a card, so an SVar's name is trusted here
		// and the card's own SVars are checked by Validate.
		if s == "X" || s == "Y" || s == "Z" {
			return nil
		}
		return fmt.Errorf("amount %s", s)
	}
	e, ok := d.SVars[s]
	if !ok {
		e = s
	}
	base, ops := mathOps(e)
	for _, op := range ops {
		k, a, _ := strings.Cut(op, ".")
		switch k {
		case "Plus", "Minus", "NMinus", "Times", "LimitMax", "LimitMin":
			if a == s {
				return fmt.Errorf("amount loop")
			}
			if err := amountErr(d, a); err != nil {
				return err
			}
		case "Twice", "Thrice", "HalfUp", "HalfDown", "Negative":
		default:
			return fmt.Errorf("math %s", k)
		}
	}
	kind, arg, _ := strings.Cut(base, "$")
	cardNum := func(a string) bool {
		return a == "CardPower" || a == "CardToughness" || a == "CardManaCost" || strings.HasPrefix(a, "CardCounters.") && a != "CardCounters.ALL"
	}
	switch kind {
	case "Number":
		return nil
	case "SVar":
		return amountErr(d, arg)
	case "TriggerCount":
		if arg == "DamageAmount" || arg == "LifeAmount" || arg == "Amount" {
			return nil
		}
	case "Targeted", "ParentTargeted", "TriggeredCard", "Sacrificed", "Remembered", "Discarded", "Enchanted", "Equipped":
		if arg == "Amount" || cardNum(arg) {
			return nil
		}
	case "Count":
		switch arg {
		case "xPaid", "YourLifeTotal", "OppGreatestLifeTotal", "InYourHand", "InOppHand", "InYourGraveyard", "InYourLibrary",
			"LifeYouGainedThisTurn", "LifeOppsLostThisTurn", "YouDrewThisTurn", "AttackersDeclared", "Domain":
			return nil
		}
		if cardNum(arg) {
			return nil
		}
		if r, ok := strings.CutPrefix(arg, "Kicked."); ok {
			a, b, _ := strings.Cut(r, ".")
			if err := amountErr(d, a); err != nil {
				return err
			}
			return amountErr(d, b)
		}
		if n, a, b, op, ok := countCompare(arg); ok {
			for _, x := range []string{n, a, b, op[2:]} {
				if x == s {
					return fmt.Errorf("amount loop")
				}
				if err := amountErr(d, x); err != nil {
					return err
				}
			}
			return nil
		}
		if k, f, ok := strings.Cut(arg, " "); ok {
			if _, ok := countZone(k); ok {
				return getFilter(f).err
			}
		}
	}
	return fmt.Errorf("amount %s", strings.SplitN(base, " ", 2)[0])
}

// ForgetFilters drops compiled filters. A browser learns cards as it goes, and a
// filter that named a creature type nobody had yet would otherwise stay invalid.
func ForgetFilters() { filterCache.Clear() }
