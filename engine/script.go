package engine

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// This file parses Forge's card scripts. The format is documented in Forge's
// docs/Card-scripting-API; a card is lines of "Key:Value", and an ability is a
// list of "Param$ Value" pairs joined by " | ".

// Params holds one ability line's parameters.
type Params map[string]string

func (p Params) has(k string) bool { _, ok := p[k]; return ok }
func (p Params) is(k string) bool  { return p[k] == "True" }
func (p Params) or(k, d string) string {
	if v, ok := p[k]; ok {
		return v
	}
	return d
}

func parseParams(s string) Params {
	p := Params{}
	for _, part := range strings.Split(s, "|") {
		k, v, ok := strings.Cut(part, "$")
		if !ok {
			continue
		}
		p[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return p
}

// Ability is one node of an effect chain. Sub is the next node.
type Ability struct {
	Key   string // how a saved game finds this ability again, see CardDef.Ability
	API   string
	Kind  string // SP (spell), AB (activated), DB (sub-ability or trigger body)
	P     Params
	Cost  Cost
	Sub   *Ability
	Modes []*Ability // the choices of a Charm
	bad   string     // why it could not be parsed
}

type Trigger struct {
	Mode string
	P    Params
	Exec string // key of the ability it runs
}

type Static struct{ P Params }

// Cost is what must be paid to cast or activate something.
type Cost struct {
	Mana  ManaCost
	Tap   bool
	Parts []CostPart
}

type CostPart struct {
	Kind   string // Sac, Discard, PayLife, SubCounter, AddCounter, ExileFromGrave, tapXType, Return
	N      string
	Filter string
}

func parseCost(s string) (Cost, error) {
	var c Cost
	// Cost parts look like Sac<1/Creature.Other/another creature>; the text may hold spaces.
	for i := 0; i < len(s); {
		if s[i] == ' ' {
			i++
			continue
		}
		j, depth := i, 0
		for j < len(s) && (s[j] != ' ' || depth > 0) {
			if s[j] == '<' {
				depth++
			} else if s[j] == '>' {
				depth--
			}
			j++
		}
		tok := s[i:j]
		i = j
		if k, rest, ok := strings.Cut(tok, "<"); ok {
			f := strings.Split(strings.TrimSuffix(rest, ">"), "/")
			part := CostPart{Kind: k, N: f[0]}
			if len(f) > 1 {
				part.Filter = f[1]
			}
			switch k {
			case "Sac", "Discard", "PayLife", "SubCounter", "ExileFromGrave", "tapXType", "Return":
				c.Parts = append(c.Parts, part)
			default:
				return c, fmt.Errorf("cost %s", k)
			}
			continue
		}
		if tok == "T" {
			c.Tap = true
		} else if !parseManaSymbol(tok, &c.Mana) {
			return c, fmt.Errorf("cost symbol %s", tok)
		}
	}
	return c, nil
}

// CardDef is a card as printed.
type CardDef struct {
	Name     string
	Cost     ManaCost
	CostStr  string
	Types    []string
	P, T     string
	Colors   uint8
	Keywords []string
	Spell    *Ability // what an instant or sorcery does
	Abils    []*Ability
	Triggers []*Trigger
	Statics  []*Static
	Replace  []Params
	SVars    map[string]string
	Oracle   string
	Raw      string
	Token    bool

	typeSet map[string]bool
	base    Chars // characteristics before anything changes them
	subs    map[string]*Ability
	problem []string
}

func (d *CardDef) Is(t string) bool { return d.typeSet[t] }
func (d *CardDef) IsPermanent() bool {
	return !d.Is("Instant") && !d.Is("Sorcery")
}

// Ability finds an ability by the key a stack item stores.
func (d *CardDef) Ability(key string) *Ability { return d.subs[key] }

func (d *CardDef) bad(f string, a ...any) { d.problem = append(d.problem, fmt.Sprintf(f, a...)) }

// parseAbility parses an ability line and everything it leads to.
func (d *CardDef) parseAbility(key, line string, depth int) *Ability {
	if a, ok := d.subs[key]; ok {
		return a
	}
	p := parseParams(line)
	a := &Ability{Key: key, P: p}
	d.subs[key] = a
	for _, k := range []string{"SP", "AB", "DB"} {
		if p.has(k) {
			a.Kind, a.API = k, p[k]
		}
	}
	if a.API == "" || depth > 12 {
		d.bad("unparsed ability")
		return a
	}
	if p.has("Cost") {
		c, err := parseCost(p["Cost"])
		if err != nil {
			d.bad("%v", err)
		}
		a.Cost = c
	}
	if s := p["SubAbility"]; s != "" {
		if v, ok := d.SVars[s]; ok {
			a.Sub = d.parseAbility("V:"+s, v, depth+1)
		} else {
			d.bad("missing svar")
		}
	}
	if s := p["Execute"]; s != "" { // the body of a delayed trigger
		if v, ok := d.SVars[s]; ok {
			d.parseAbility("V:"+s, v, depth+1)
		} else {
			d.bad("missing svar")
		}
	}
	if a.API == "Charm" {
		for _, s := range strings.Split(p["Choices"], ",") {
			if v, ok := d.SVars[strings.TrimSpace(s)]; ok {
				a.Modes = append(a.Modes, d.parseAbility("V:"+strings.TrimSpace(s), v, depth+1))
			}
		}
	}
	return a
}

// ParseCard reads one card script. Features it cannot parse are recorded and
// reported by Validate rather than ignored.
func ParseCard(src string) (*CardDef, error) {
	d := &CardDef{SVars: map[string]string{}, subs: map[string]*Ability{}, typeSet: map[string]bool{}, Raw: src}
	var abil, trig, stat []string
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimRight(line, "\r ")
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			if strings.HasPrefix(line, "ALTERNATE") || strings.HasPrefix(line, "SPECIALIZE") {
				d.bad("multiple faces")
				break
			}
			continue
		}
		switch k {
		case "Name":
			d.Name = v
		case "ManaCost":
			c, ok := ParseManaCost(v)
			if !ok {
				d.bad("mana cost symbols")
			}
			d.Cost, d.CostStr = c, v
		case "Types":
			d.Types = strings.Fields(v)
		case "PT":
			d.P, d.T, _ = strings.Cut(v, "/")
		case "Colors":
			for _, c := range strings.Split(v, ",") {
				d.Colors |= colorNames[strings.ToLower(strings.TrimSpace(c))]
			}
		case "K":
			d.Keywords = append(d.Keywords, v)
		case "A":
			abil = append(abil, v)
		case "T":
			trig = append(trig, v)
		case "S":
			stat = append(stat, v)
		case "R":
			d.Replace = append(d.Replace, parseParams(v))
		case "SVar":
			n, body, _ := strings.Cut(v, ":")
			d.SVars[n] = body
		case "Oracle":
			d.Oracle = strings.ReplaceAll(v, "\\n", "\n")
		case "AI", "DeckHints", "DeckHas", "DeckNeeds", "Text", "HandLifeModifier", "SetColorID", "Variant":
		default:
			d.bad("line %s", k)
		}
	}
	if d.Name == "" {
		return nil, fmt.Errorf("script has no name")
	}
	d.Colors |= d.Cost.Colors()
	for _, t := range d.Types {
		d.typeSet[t] = true
	}
	a2, t2, s2 := d.expandKeywords()
	abil, trig, stat = append(abil, a2...), append(trig, t2...), append(stat, s2...)
	d.addBasicLandMana(&abil)

	for i, l := range abil {
		a := d.parseAbility("A"+strconv.Itoa(i), l, 0)
		if a.Kind == "SP" {
			if d.Spell != nil {
				d.bad("two spell abilities")
			}
			d.Spell = a
		} else {
			d.Abils = append(d.Abils, a)
		}
	}
	if d.Is("Aura") && d.Spell == nil {
		l := "SP$ Attach | ValidTgts$ " + d.enchants()
		if d.SVars["AttachAILogic"] == "Curse" || d.SVars["AttachAILogic"] == "GainControl" {
			l += " | Curse$ True"
		}
		d.Spell = d.parseAbility("Aura", l, 0)
	}
	for _, l := range trig {
		p := parseParams(l)
		t := &Trigger{Mode: p["Mode"], P: p}
		if ex := p["Execute"]; ex != "" {
			t.Exec = "V:" + ex
			if v, ok := d.SVars[ex]; ok {
				d.parseAbility(t.Exec, v, 0)
			} else {
				d.bad("missing trigger body")
			}
		} else {
			d.bad("trigger without body")
		}
		d.Triggers = append(d.Triggers, t)
	}
	for _, l := range stat {
		d.Statics = append(d.Statics, &Static{P: parseParams(l)})
	}
	for _, r := range d.Replace {
		if v, ok := d.SVars[r["ReplaceWith"]]; ok {
			d.parseAbility("V:"+r["ReplaceWith"], v, 0)
		}
	}
	d.base = d.baseChars()
	return d, nil
}

func (d *CardDef) addBasicLandMana(abil *[]string) {
	for i, t := range []string{"Plains", "Island", "Swamp", "Mountain", "Forest"} {
		if d.Is(t) {
			*abil = append(*abil, "AB$ Mana | Cost$ T | Produced$ "+manaLetters[i:i+1])
		}
	}
}

// DB is the set of cards a game can use. It is read-only once built.
type DB struct {
	mu    sync.RWMutex
	Cards map[string]*CardDef
}

func NewDB() *DB { return &DB{Cards: map[string]*CardDef{"rules": rulesCard()}} }

// rulesCard holds abilities that belong to the rules rather than to a card.
func rulesCard() *CardDef {
	d := &CardDef{Name: "Rules", SVars: map[string]string{}, subs: map[string]*Ability{}, typeSet: map[string]bool{}}
	for _, k := range []string{"M1M1", "P1P1"} {
		d.parseAbility("V:Return"+k, "DB$ ChangeZone | Defined$ Self | Origin$ Graveyard | Destination$ Battlefield | WithCountersType$ "+k, 0)
	}
	return d
}

// TokenKey is the name a token script is stored under, so it cannot collide with a card.
func TokenKey(script string) string { return "token:" + script }

func (db *DB) Add(key string, d *CardDef) {
	db.mu.Lock()
	defer db.mu.Unlock()
	d.Token = strings.HasPrefix(key, "token:")
	db.Cards[key] = d
}

func (db *DB) Get(key string) *CardDef {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if d := db.Cards[key]; d != nil {
		return d
	}
	return unknownCard
}

// unknownCard stands in for a card its viewer is not allowed to see.
var unknownCard = func() *CardDef {
	d := &CardDef{Name: "", SVars: map[string]string{}, subs: map[string]*Ability{}, typeSet: map[string]bool{}, Cost: ManaCost{None: true}}
	return d
}()

// tokensOf lists the token scripts a card can make.
func (d *CardDef) tokensOf() (out []string) {
	for _, a := range d.subs {
		if s := a.P["TokenScript"]; s != "" {
			for _, t := range strings.Split(s, ",") {
				out = append(out, TokenKey(strings.TrimSpace(t)))
			}
		}
	}
	return
}

// Closure returns the scripts of the named cards and of every token they lead
// to, which is all a browser needs to run the engine on a game.
func (db *DB) Closure(keys []string) map[string]string {
	out := map[string]string{}
	for len(keys) > 0 {
		k := keys[0]
		keys = keys[1:]
		d := db.Get(k)
		if _, seen := out[k]; seen || d == unknownCard {
			continue
		}
		out[k] = d.Raw
		keys = append(keys, d.tokensOf()...)
	}
	return out
}
