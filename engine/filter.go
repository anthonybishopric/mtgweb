package engine

import (
	"fmt"
	"regexp"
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
	uses    []string // names of amounts it needs
	err     error
}

type cardAlt []func(g *Game, id int, rc *rctx) bool
type playerAlt func(g *Game, p int, rc *rctx) bool

var filterCache, actCache sync.Map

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

// referred matches filters such as "Targeted.Self,Targeted.sameName", which are
// about another card: all of one is judged as that card would, so that "Self" is
// the target, and "Other" anything else.
var referred = regexp.MustCompile(`^(Targeted|Remembered|Triggered)(Card|Object|Attacker|Blocker)?(\.|$)`)

func compileReferred(s, who string) *Filter {
	rest := regexp.MustCompile(`(^|,)`+who+`\b`).ReplaceAllString(s, "${1}Card")
	if s == who {
		rest = "Card.Self"
	}
	in := compileFilter(rest)
	f := &Filter{uses: in.uses, err: in.err}
	if who == "Triggered" {
		who = "TriggeredCard"
	}
	if _, err := definedFunc(who); err != nil {
		f.err = err
	}
	if s == who { // it may be a player
		f.players = []playerAlt{func(g *Game, p int, rc *rctx) bool { return slices.Contains(g.defined(rc, who), PlayerRef(p)) }}
	}
	f.alts = []cardAlt{{func(g *Game, id int, rc *rctx) bool {
		return slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool {
			r = g.asCard(r)
			as := *rc
			as.def, as.src = g.rcDef(rc), r
			return r.K == "c" && in.card(g, id, &as)
		})
	}}}
	return f
}

func compileFilter(s string) *Filter {
	if m := referred.FindStringSubmatch(s); m != nil {
		return compileReferred(s, m[1]+m[2])
	}
	f := &Filter{}
	for _, alt := range strings.Split(s, ",") {
		base, props, _ := strings.Cut(strings.TrimSpace(alt), ".")
		switch base {
		case "Any":
			players := playerAlt(func(*Game, int, *rctx) bool { return true })
			var more cardAlt
			if props != "" {
				t, err := f.compileProp(props)
				if f.err = err; err == nil {
					more = cardAlt{t}
				}
				if t := f.playerProp(props); t != nil {
					players = t
				}
			}
			for _, t := range []string{"Creature", "Planeswalker", "Battle"} {
				f.alts = append(f.alts, append(cardAlt{typeTest(t)}, more...))
			}
			f.players = append(f.players, players)
			continue
		case "NonChosenPlayer":
			f.players = append(f.players, func(g *Game, p int, rc *rctx) bool { return g.picked(rc).Player != p+1 })
			continue
		case "OppNonTriggeredTarget":
			f.players = append(f.players, func(g *Game, p int, rc *rctx) bool {
				return p != rc.you && !slices.Contains(g.defined(rc, "TriggeredTarget"), PlayerRef(p))
			})
			continue
		case "TargetedController", "ChosenCardController", "ThisTargetedPlayer":
			if props == "" { // whoever that is, or the card
				f.players = append(f.players, func(g *Game, p int, rc *rctx) bool { return slices.Contains(g.defined(rc, base), PlayerRef(p)) })
			}
		case "You", "Opponent", "Player":
			alts := []playerAlt{map[string]playerAlt{
				"You":      func(_ *Game, p int, rc *rctx) bool { return p == rc.you },
				"Opponent": func(_ *Game, p int, rc *rctx) bool { return p != rc.you },
				"Player":   func(*Game, int, *rctx) bool { return true },
			}[base]}
			if props != "" {
				for _, p := range strings.Split(props, "+") {
					t := f.playerProp(p)
					if t == nil {
						f.err = fmt.Errorf("player property %s", p)
						break
					}
					alts = append(alts, t)
				}
			}
			f.players = append(f.players, func(g *Game, p int, rc *rctx) bool {
				for _, a := range alts {
					if !a(g, p, rc) {
						return false
					}
				}
				return true
			})
			continue
		}
		var a cardAlt
		switch {
		case base == "Card":
		case base == "Spell": // not a permanent, nor what was one
			a = append(a, func(g *Game, id int, rc *rctx) bool {
				c := &g.S.Cards[id]
				return c.Zone != Battlefield && !(rc != nil && rc.last && c.Last != nil)
			})
		case base == "Time Lord": // one creature type, whose words are kept apart
			a = append(a, typeTest("Lord"))
		case base == "Permanent":
			a = append(a, typeTest(base))
		case base != "" && base[0] >= 'A' && base[0] <= 'Z' && !strings.ContainsAny(base, " _$"):
			a = append(a, typeTest(base))
		default:
			f.err = fmt.Errorf("filter base %q", base)
		}
		if props != "" {
			for _, p := range strings.Split(props, "+") {
				t, err := f.compileProp(p)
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
	if t == "Permanent" {
		return func(g *Game, id int, rc *rctx) bool {
			c := g.look(id, rc)
			return !c.Is("Instant") && !c.Is("Sorcery")
		}
	}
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

// worn lists what is attached to a permanent, or was when it left.
func (g *Game) worn(id int, rc *rctx) (out []int) {
	if l := g.S.Cards[id].Last; rc != nil && rc.last && l != nil {
		for _, r := range l.Worn {
			out = append(out, r.I)
		}
		return
	}
	for _, x := range g.S.Field {
		if a := g.S.Cards[x].Att; a != nil && a.K == "c" && a.I == id {
			out = append(out, x)
		}
	}
	return
}

func (g *Game) lookCtrl(id int, rc *rctx) int {
	if rc != nil && rc.last && g.S.Cards[id].Last != nil {
		return g.S.Cards[id].Last.Ctrl
	}
	return g.S.Cards[id].Ctrl
}

// playerProp compiles a condition on a player.
func (f *Filter) playerProp(p string) playerAlt {
	switch p {
	case "You":
		return func(_ *Game, p int, rc *rctx) bool { return p == rc.you }
	case "Opponent", "Other":
		return func(_ *Game, p int, rc *rctx) bool { return p != rc.you }
	case "Active":
		return func(g *Game, p int, _ *rctx) bool { return p == g.S.Active }
	case "NonActive":
		return func(g *Game, p int, _ *rctx) bool { return p != g.S.Active }
	case "Chosen":
		return func(g *Game, p int, rc *rctx) bool { return g.picked(rc).Player == p+1 }
	case "IsRemembered":
		return func(g *Game, p int, rc *rctx) bool { return slices.Contains(g.defined(rc, "Remembered"), PlayerRef(p)) }
	case "targetedBy":
		return func(g *Game, p int, rc *rctx) bool { return slices.Contains(targets(rc, rc.part, "p"), PlayerRef(p)) }
	case "EnchantedBy":
		return func(g *Game, p int, rc *rctx) bool {
			a := g.attachedTo(rc.src)
			return a != nil && *a == PlayerRef(p)
		}
	}
	uid, foe := strings.CutPrefix(p, "OpponentOf ")
	if uid, ok := strings.CutPrefix(uid, "PlayerUID_"); ok { // one in particular, see fillKeyword
		n, err := strconv.Atoi(uid)
		if err != nil && uid != "ChosenPlayerUID" {
			return nil
		}
		return func(_ *Game, p int, _ *rctx) bool { return err == nil && n >= 0 && (p == n) != foe }
	}
	if t := f.morePlayerProp(p); t != nil {
		return t
	}
	if op, ok := strings.CutPrefix(p, "life"); ok && len(op) > 2 {
		f.use(op[2:])
		return func(g *Game, p int, rc *rctx) bool { return compare(g, rc, g.S.Players[p].Life, op) }
	}
	return nil
}

func (f *Filter) use(s string) {
	if _, err := strconv.Atoi(s); err != nil {
		f.uses = append(f.uses, s)
	}
}

func (f *Filter) compileProp(p string) (func(*Game, int, *rctx) bool, error) {
	card := func(f func(g *Game, c *Card, rc *rctx) bool) (func(*Game, int, *rctx) bool, error) {
		return func(g *Game, id int, rc *rctx) bool { return f(g, &g.S.Cards[id], rc) }, nil
	}
	castProp := func(f func(c *Cast) bool) (func(*Game, int, *rctx) bool, error) {
		return func(g *Game, id int, rc *rctx) bool {
			c := g.S.Cards[id].Cast
			if l := g.S.Cards[id].Last; rc.last && l != nil {
				c = l.Cast
			}
			return c != nil && f(c)
		}, nil
	}
	in := func(who string) (func(*Game, int, *rctx) bool, error) {
		return func(g *Game, id int, rc *rctx) bool {
			z := g.S.Cards[id].Z
			if l := g.S.Cards[id].Last; rc.last && l != nil {
				z = l.Z
			}
			return slices.ContainsFunc(g.defined(rc, who), func(r Ref) bool {
				// What a lasting effect is about stops being that when it moves; what
				// a resolving ability remembers may just have been moved by it.
				return r.K == "c" && r.I == id && (r.Z == z || rc.own == nil || g.entering == id+1 && r.Z == z-1)
			})
		}, nil
	}
	switch p {
	case "YouCtrl", "YouControl", "YourTeamCtrl":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) == rc.you }, nil
	case "OppCtrl", "YouDontCtrl":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) != rc.you }, nil
	case "YouOwn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.Owner == rc.you })
	case "OppOwn", "YouDontOwn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.Owner != rc.you })
	case "Self", "StrictlySelf", "EffectSource":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.ID == rc.src.I })
	case "Other", "StrictlyOther":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.ID != rc.src.I })
	case "tapped":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return c.Tapped })
	case "untapped":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return !c.Tapped })
	case "token":
		return card(func(_ *Game, c *Card, _ *rctx) bool { return c.Token })
	case "attacking":
		return func(g *Game, id int, _ *rctx) bool { return g.attackOf(id) != nil }, nil
	case "nonattacking", "notattacking":
		return func(g *Game, id int, _ *rctx) bool { return g.attackOf(id) == nil }, nil
	case "blocking":
		return func(g *Game, id int, _ *rctx) bool { return len(g.facing(id)) > 0 }, nil
	case "blocked":
		return func(g *Game, id int, _ *rctx) bool { a := g.attackOf(id); return a != nil && a.Blocked }, nil
	case "unblocked":
		return func(g *Game, id int, _ *rctx) bool {
			a := g.attackOf(id)
			return a != nil && !a.Blocked && g.S.Phase >= Blockers
		}, nil
	case "EnchantedBy", "EquippedBy", "AttachedBy":
		return func(g *Game, id int, rc *rctx) bool {
			a := g.attachedTo(rc.src)
			return a != nil && a.K == "c" && a.I == id
		}, nil
	case "IsRemembered":
		return in("Remembered")
	case "IsImprinted":
		return in("Imprinted")
	case "ChosenCard", "ChosenCardStrict":
		return in("ChosenCard")
	case "ExiledWithSource":
		return in("ExiledWith")
	case "targetedBy":
		return in("Targeted")
	case "NotDefinedParentTarget":
		is, err := in("ParentTarget")
		return func(g *Game, id int, rc *rctx) bool { return !is(g, id, rc) }, err
	case "Attached":
		return func(g *Game, id int, rc *rctx) bool {
			if l := g.lastOf(rc.src); l != nil && slices.Contains(l.Worn, g.ref(id)) { // as it was
				return true
			}
			at := g.S.Cards[id].Att
			return at != nil && at.K == "c" && at.I == rc.src.I
		}, nil
	case "ChosenType":
		return func(g *Game, id int, rc *rctx) bool {
			t := g.notes(rc.src).Type
			return t != "" && g.look(id, rc).Is(t)
		}, nil
	case "ChosenColor", "AnyChosenColor":
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Colors&g.hue(rc) != 0 }, nil
	case "NamedCard":
		return func(g *Game, id int, rc *rctx) bool {
			n := g.nameChosen(rc)
			return g.name(id) == n || strings.Contains(n, "\n") && slices.Contains(strings.Split(n, "\n"), g.name(id))
		}, nil
	case "HasCounters":
		return card(func(_ *Game, c *Card, rc *rctx) bool {
			has := c.Counters
			if rc.last && c.Last != nil {
				has = c.Last.Counters
			}
			return len(has) > 0
		})
	case "attackedThisTurn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.did(rc)&DidAttack != 0 })
	case "hadToAttackThisCombat":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.did(rc)&HadTo != 0 })
	case "blockedThisTurn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.did(rc)&DidBlock != 0 })
	case "wasDealtDamageThisTurn":
		return card(func(_ *Game, c *Card, rc *rctx) bool { return c.did(rc)&WasDamaged != 0 })
	case "attackingYou":
		return func(g *Game, id int, rc *rctx) bool {
			a := g.attackOf(id)
			return a != nil && a.Target == PlayerRef(rc.you)
		}, nil
	case "blockingSource", "blockedBySource":
		return func(g *Game, id int, rc *rctx) bool {
			a, b := rc.src.I, id
			if p == "blockedBySource" {
				a, b = b, a
			}
			return slices.Contains(g.facing(b), g.was(a))
		}, nil
	case "sameName":
		return func(g *Game, id int, rc *rctx) bool { return g.name(id) == g.name(rc.src.I) }, nil
	case "RememberedPlayerCtrl", "TargetedPlayerCtrl", "TargetedPlayerOwn", "RememberedPlayerOwn":
		who := map[bool]string{true: "RememberedPlayer", false: "TargetedPlayer"}[p[0] == 'R']
		return func(g *Game, id int, rc *rctx) bool {
			x := g.lookCtrl(id, rc)
			if strings.HasSuffix(p, "Own") {
				x = g.S.Cards[id].Owner
			}
			return slices.Contains(g.defined(rc, who), PlayerRef(x))
		}, nil
	case "DefenderCtrl":
		return func(g *Game, id int, rc *rctx) bool { return g.lookCtrl(id, rc) != g.S.Active }, nil
	case "enchanted", "equipped":
		want := map[string]string{"enchanted": "Aura", "equipped": "Equipment"}[p]
		return func(g *Game, id int, rc *rctx) bool {
			return slices.ContainsFunc(g.worn(id, rc), func(x int) bool { return g.look(x, rc).Is(want) })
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
		return card(func(g *Game, c *Card, _ *rctx) bool { return c.Since == g.S.Turn })
	case "TopLibrary":
		return card(func(g *Game, c *Card, _ *rctx) bool {
			l := g.S.Players[c.Owner].Library
			return len(l) > 0 && l[len(l)-1] == c.ID
		})
	case "kicked":
		return castProp(func(c *Cast) bool { return c.kicks() > 0 })
	}
	if n, ok := strings.CutPrefix(p, "kicked "); ok { // with that one of its kicker costs
		return castProp(func(c *Cast) bool { return c.times("Kicker "+n) > 0 })
	}
	if t := f.moreProp(p, card, castProp, in); t != nil {
		return t, nil
	}
	if n, ok := strings.CutPrefix(p, "cast_"); ok {
		return castProp(func(c *Cast) bool { return c.How == n })
	}
	for _, w := range []string{"without", "with", "hasKeyword"} {
		k, ok := strings.CutPrefix(p, w)
		if !ok {
			continue
		}
		if b, ok := parseKW(k); ok {
			return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Has(b) == (w != "without") }, nil
		}
		if isTextKeyword(k) || knownKeyword(k) {
			return func(g *Game, id int, rc *rctx) bool { return g.hasKeyword(g.look(id, rc), k) == (w != "without") }, nil
		}
	}
	for _, w := range []string{"ControlledBy ", "OwnedBy "} {
		if n, ok := strings.CutPrefix(p, w); ok {
			who, err := definedFunc(n)
			if err != nil {
				return nil, err
			}
			return func(g *Game, id int, rc *rctx) bool {
				x := ternary(w == "OwnedBy ", g.S.Cards[id].Owner, g.lookCtrl(id, rc))
				rs := who(g, rc)
				player := slices.ContainsFunc(rs, func(r Ref) bool { return r.K == "p" })
				return slices.ContainsFunc(rs, func(r Ref) bool {
					return r == PlayerRef(x) || r.K == "c" && !player && g.ctrlLast(r) == x // "that player or that planeswalker's controller"
				})
			}, nil
		}
	}
	if z, ok := strings.CutPrefix(p, "inZone"); ok && zoneNames[z] != NoZone {
		return card(func(_ *Game, c *Card, rc *rctx) bool {
			return c.Zone == zoneNames[z] || z == "Battlefield" && rc.last && c.Last != nil // it was there
		})
	}
	if z, ok := strings.CutPrefix(p, "ThisTurnEnteredFrom_"); ok && zoneNames[z] != NoZone {
		return card(func(g *Game, c *Card, _ *rctx) bool { return c.Since == g.S.Turn && c.From == zoneNames[z] })
	}
	if n, ok := strings.CutPrefix(p, "named"); ok {
		n = strings.NewReplacer(";", ",", "_", " ").Replace(n) // which stand between filters and words
		return func(g *Game, id int, _ *rctx) bool { return g.name(id) == n }, nil
	}
	if r, ok := strings.CutPrefix(p, "counters_"); ok {
		op, kind, _ := strings.Cut(r, "_")
		if len(op) < 3 {
			return nil, fmt.Errorf("property %s", p)
		}
		f.use(op[2:])
		return func(g *Game, id int, rc *rctx) bool {
			c := &g.S.Cards[id]
			n := c.Counters[kind]
			if rc.last && c.Last != nil {
				n = c.Last.Counters[kind]
			}
			return compare(g, rc, n, op)
		}, nil
	}
	if p == "ExiledWithEffectSource" {
		return f.compileProp("ExiledWithSource")
	}
	for _, m := range []string{"cmc", "power", "toughness", "basePower", "baseToughness"} {
		r, ok := strings.CutPrefix(p, m)
		if !ok || len(r) < 3 {
			continue
		}
		switch r[:2] {
		case "LE", "GE", "EQ", "LT", "GT", "NE":
		default:
			continue
		}
		f.use(r[2:])
		return func(g *Game, id int, rc *rctx) bool {
			c, n := g.look(id, rc), 0
			switch m {
			case "cmc":
				n = g.CMC(id)
			case "power":
				n = c.P
			case "basePower":
				n = c.BP
			case "baseToughness":
				n = c.BT
			case "toughness":
				n = c.T
			}
			return compare(g, rc, n, r)
		}, nil
	}
	for _, pre := range []string{"non", "!"} {
		if r, ok := strings.CutPrefix(p, pre); ok {
			t, err := f.compileProp(r)
			if err != nil {
				return nil, fmt.Errorf("property %s", p)
			}
			return func(g *Game, id int, rc *rctx) bool { return !t(g, id, rc) }, nil
		}
	}
	if b, ok := colorNames[strings.ToLower(p)]; ok {
		return func(g *Game, id int, rc *rctx) bool { return g.look(id, rc).Colors&b != 0 }, nil
	}
	if notCreatureTypes[p] || knownSubtypes[p] {
		return typeTest(p), nil
	}
	return nil, fmt.Errorf("property %s", p)
}

// knownSubtypes guards against reading an unknown property as a type name. It is
// filled from the types of the cards that are parsed.
var knownSubtypes = map[string]bool{"Blinkmoth": true}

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
	d := g.def(id)
	if c.As == "" && c.Side == 1 && d.AltMode == "DoubleFaced" {
		d = d.Alt // a transformed permanent has its front's mana value
	}
	if c.Zone == Battlefield && g.costless(g.ref(id)) {
		return 0
	}
	n := d.Cost.CMC()
	if d.AltMode == "Meld" && c.Zone == Battlefield && c.As == "" && c.Side == 1 { // what its two halves have together
		n = d.Alt.Cost.CMC()
		for _, x := range c.Parts {
			n += g.DB.Get(g.S.Cards[x].Def).Cost.CMC()
		}
	}
	if d.AltMode == "Split" && c.Zone != StackZone && c.As == "" {
		n += d.Alt.Cost.CMC()
	}
	if c.Zone == StackZone {
		n += d.Cost.X * c.X
	}
	return n
}

// zoneCards lists every card in a zone, both players' together.
func (g *Game) zoneCards(z Zone) []int {
	var out []int
	switch z {
	case Battlefield:
		return g.S.Field
	case Phased:
		for i := range g.S.Cards {
			if g.S.Cards[i].Zone == Phased {
				out = append(out, i)
			}
		}
		return out
	case StackZone:
		for _, it := range g.S.Stack {
			if it.Kind == "spell" {
				out = append(out, it.Src.I)
			}
		}
		return out
	}
	of := func(p *Player) []int {
		switch z {
		case Library:
			return p.Library
		case Hand:
			return p.Hand
		case Graveyard:
			return p.Grave
		case Exile:
			return p.Exile
		case CommandZone:
			return p.Command
		case Sideboard:
			return p.Side
		}
		return nil
	}
	var all [MaxPlayers][]int
	for i := range g.S.Players {
		all[i] = of(&g.S.Players[i])
	}
	return slices.Concat(all[:]...)
}

// ForgetFilters drops compiled filters. A browser learns cards as it goes, and a
// filter that named a creature type nobody had yet would otherwise stay invalid.
func ForgetFilters() {
	filterCache.Clear()
	numberCache.Clear()
	whoCache.Clear()
	actCache.Clear()
}

// did is what happened to a card this turn, or had happened when it left the battlefield.
func (c *Card) did(rc *rctx) uint16 {
	if rc.last && c.Last != nil {
		return c.Last.Did
	}
	return c.Did
}
