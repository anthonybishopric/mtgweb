package engine

import (
	"fmt"
	"regexp"
	"slices"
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
		if k, v = strings.TrimSpace(k), strings.TrimSpace(v); v == "true" { // so written on three planeswalkers
			v = "True"
		}
		if turnConds[k] && v == "True" {
			k, v = "If", k
		}
		p[k] = v
	}
	return p
}

// Ability is one node of an effect chain. Sub is the next node.
//
// Abilities, triggers, statics and replacement effects all know the definition
// they were written on. A permanent can have ones that came from another card,
// and their amounts and sub-abilities are still looked up where they were written.
type Ability struct {
	Def   *CardDef
	Key   string // how a saved game finds this ability again, see CardDef.Ability
	API   string
	Kind  string // SP (spell), AB (activated), DB (sub-ability or trigger body)
	P     Params
	Cost  Cost
	Sub   *Ability
	Modes []*Ability // the choices of a Charm
}

// says is what an ability does, which may be written on a later part of it.
func (a *Ability) says() string {
	for x := a; x != nil; x = x.Sub {
		if s := x.P["SpellDescription"]; s != "" {
			return s
		}
	}
	return a.API
}

type Trigger struct {
	Def  *CardDef
	Key  string
	Mode string
	P    Params
	Exec string // key of the ability it runs
}

type Static struct {
	Def  *CardDef
	Key  string
	Mode string
	P    Params
}

// Repl is a replacement or prevention effect.
type Repl struct {
	Def   *CardDef
	Key   string
	Event string
	P     Params
	Body  *Ability
}

// Cost is what must be paid to cast or activate something.
type Cost struct {
	Mana  ManaCost
	Tap   bool
	Untap bool
	Must  bool // it is not optional even where costs usually are
	Least int  // the least that X may be
	Most  int  // and the most, if that is limited
	Parts []CostPart
}

type CostPart struct {
	Kind   string
	N      string
	Filter string
}

var manyTimes = regexp.MustCompile(`^Mana<(.+)\\NumTimes>$`)

var severalFor = regexp.MustCompile(`<(?:1\+|X)/([^>]*\+with(?:Total|Types)[A-Za-z_]*GE\d+)`)

func parseCost(s string) (Cost, error) {
	if strings.Contains(s, "GE") { // any number of cards that come to so much together
		s = severalFor.ReplaceAllString(s, "<Any/$1")
	}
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
				part.Filter = strings.Replace(f[1], "Card+With", "Card.With", 1)
			}
			if k == "RevealChosen" { // a player, or a type
				part.N = "1"
			}
			if part.Filter == "LastDrawn" {
				part.Filter = "Card.LastDrawn"
			}
			if part.Filter == "All" && strings.HasPrefix(k, "Exile") { // the whole of that zone
				part.Filter = "Hand"
			}
			if (k == "RemoveAnyCounter" || strings.HasPrefix(k, "PutCardToLib")) && len(f) > 2 {
				part.Filter += "/" + f[2] // the last field is what it is removed from
			}
			if k == "SubCounter" && len(f) > 2 && !isSelf(f[2]) && (len(f) < 5 || strings.Contains(f[2], "suspended")) {
				part.Kind, part.Filter = "RemoveAnyCounter", part.Filter+"/"+f[2]
			}
			if k == "AddCounter" && len(f) > 2 && !isSelf(f[2]) {
				part.Filter += "/" + f[2] // or put on
			}
			if part.N == "OriginalHost" {
				part.N, part.Filter = "1", "OriginalHost"
			} else if k == "Exert" || k == "Unattach" {
				if part.Filter = "CARDNAME"; isSelf(part.N) {
					part.N = "1"
				}
			}
			if _, ok := costKinds[k]; !ok {
				return c, fmt.Errorf("cost %s", k)
			}
			c.Parts = append(c.Parts, part)
			continue
		}
		if tok == "T" {
			c.Tap = true
		} else if tok == "Q" {
			c.Untap = true
		} else if tok == "Mandatory" {
			c.Must = true
		} else if n, ok := strings.CutPrefix(tok, "XMin"); ok {
			c.Least, _ = strconv.Atoi(n)
		} else if tok == "Forage" {
			c.Parts = append(c.Parts, CostPart{Kind: tok, N: "1"})
		} else if !parseManaSymbol(tok, &c.Mana) {
			return c, fmt.Errorf("cost symbol %s", tok)
		}
	}
	return c, nil
}

// CardDef is a card, or one face of a card, as printed.
type CardDef struct {
	Key      string // its name in the DB
	Name     string
	Cost     ManaCost
	CostStr  string
	Types    []string
	P, T     string
	Loyalty  string
	Defense  string
	Colors   uint8
	Keywords []string
	Gives    *given
	Spell    *Ability // what an instant or sorcery does
	Abils    []*Ability
	Triggers []*Trigger
	Statics  []*Static
	Replace  []*Repl
	SVars    map[string]string
	Oracle   string
	Raw      string
	Token    bool

	AltMode string   // how the two faces relate, such as DoubleFaced or Adventure
	Alt     *CardDef // the other face
	Back    bool     // this is the second face

	typeSet map[string]bool
	base    Chars     // characteristics before anything changes them
	sizes   []*Static // those that define its power and toughness, which it has in every zone
	away    *Chars    // and those it has everywhere but on the battlefield, if they differ
	subs    map[string]*Ability
	trigs   map[string]*Trigger
	stats   map[string]*Static
	repls   map[string]*Repl
	always  bool            // has a state trigger
	watches bool            // remembers what has happened in the turn while it is in hand, such as damage
	from    map[Zone]bool   // zones other than the battlefield that its triggers work from
	vars    map[string]bool // amounts its abilities store as they resolve
	problem []string
}

func newDef(raw string) *CardDef {
	return &CardDef{SVars: map[string]string{}, subs: map[string]*Ability{}, trigs: map[string]*Trigger{}, stats: map[string]*Static{},
		repls: map[string]*Repl{}, typeSet: map[string]bool{}, from: map[Zone]bool{}, vars: map[string]bool{"VoteNum": true, "AFLifeLost": true, "Wins": true, "Losses": true, "Votes": true, "EvenResults": true, "OddResults": true, "MaxRolls": true, "CostCountersRemoved": false}, Raw: raw}
}

func (d *CardDef) Is(t string) bool { return d.typeSet[t] }
func (d *CardDef) IsPermanent() bool {
	return !d.Is("Instant") && !d.Is("Sorcery")
}

// These find an ability by the key a saved game stores.
func (d *CardDef) Ability(key string) *Ability { return d.subs[key] }

// Does says whether any of its abilities has an effect of this kind.
func (d *CardDef) Does(api string) bool {
	for _, a := range d.subs {
		if a.API == api {
			return true
		}
	}
	return d.Alt != nil && !d.Back && d.Alt.Does(api)
}
func (d *CardDef) trigger(key string) *Trigger { return d.trigs[key] }
func (d *CardDef) static(key string) *Static   { return d.stats[key] }
func (d *CardDef) repl(key string) *Repl       { return d.repls[key] }

func (d *CardDef) bad(f string, a ...any) { d.problem = append(d.problem, fmt.Sprintf(f, a...)) }

// svar finds a named line that another line refers to.
func (d *CardDef) svar(name string) string {
	v, ok := d.SVars[name]
	if !ok {
		d.bad("missing svar")
	}
	return v
}

func names(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '&' })
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	return f
}

// follow parses the lines that an ability's parameters name, as its spec says.
func (d *CardDef) follow(sp spec, p Params, depth int) {
	for k, v := range p {
		kind := sp.kind(k)
		switch kind {
		case "sub", "subs", "trigs", "stats", "repls":
		case "ranges": // "1-9:Low,10-20:High"
			for _, r := range strings.Split(v, ",") {
				if _, n, _ := strings.Cut(r, ":"); n != "" && d.svar(n) != "" {
					d.parseAbility("V:"+n, d.SVars[n], depth+1)
				}
			}
			continue
		default:
			continue
		}
		for _, n := range names(v) {
			body := d.svar(n)
			switch {
			case body == "":
			case kind == "trigs":
				d.parseTrigger("V:"+n, body, depth+1)
			case kind == "stats":
				d.parseStatic("V:"+n, body, depth+1)
			case kind == "repls":
				d.parseRepl("V:"+n, body, depth+1)
			default:
				d.parseAbility("V:"+n, body, depth+1)
			}
		}
	}
}

// parseAbility parses an ability line and everything it leads to.
func (d *CardDef) parseAbility(key, line string, depth int) *Ability {
	if a, ok := d.subs[key]; ok {
		return a
	}
	p := parseParams(line)
	a := &Ability{Def: d, Key: key, P: p}
	d.subs[key] = a
	for _, k := range []string{"SP", "AB", "DB"} {
		if p.has(k) {
			a.Kind, a.API = k, p[k]
		}
	}
	if a.API == "" || depth > 24 {
		d.bad("unparsed ability")
		return a
	}
	if m := manyTimes.FindStringSubmatch(p["Cost"]); m != nil && a.API == "ImmediateTrigger" { // "you may pay {1} any number of times"
		delete(p, "Cost")
		delete(p, "Announce")
		delete(p, "ConditionCheckSVar")
		delete(p, "RememberSVarAmount")
		p["PayMany"] = m[1]
	}
	if p.has("Cost") {
		c, err := parseCost(p["Cost"])
		if err != nil {
			d.bad("%v", err)
		}
		if a.Cost = c; a.P.has("XMin") {
			a.Cost.Least, _ = strconv.Atoi(a.P["XMin"])
		}
	}
	for _, k := range []string{"CounterType", "CounterType2"} {
		if v := p[k]; v == "Experience" || v == "Stun" || v == "Shield" || v == "Energy" || v == "Verse" {
			p[k] = strings.ToUpper(v)
		}
	}
	if a.Kind == "AB" && p["SpellDescription"] == "" { // what these do is known by a keyword
		say := ""
		for _, k := range [][2]string{
			{"Adapt", "Adapt %s: put +1/+1 counters on it if it has none"}, {"Monstrosity", "Monstrosity %s: put +1/+1 counters on it, once"},
			{"Bolster", "Bolster %s: put +1/+1 counters on your creature with the least toughness"}, {"Support", "Support %s: put a +1/+1 counter on each of up to that many creatures"},
			{"Populate", "Populate: make a copy of a creature token you control"},
		} {
			if n := p[k[0]]; n != "" {
				say = strings.ReplaceAll(k[1], "%s", n)
			}
		}
		if a.API == "Charm" {
			say = "Choose one of its modes"
		}
		if say != "" {
			p["SpellDescription"] = say
		}
	}
	if p.is("NoteDoubles") {
		d.SVars["Doubles"], d.vars["Doubles"] = "Number$0", true
	}
	if f := shorthand[a.API]; f != nil {
		f(d, p)
	}
	for _, k := range []string{"SVar", "ResultSVar", "ChosenSVar", "OtherSVar", "ExcessSVar"} {
		if v := p[k]; v != "" {
			if _, ok := d.SVars[v]; !ok {
				d.SVars[v] = "Number$0"
			}
			d.vars[v] = true
		}
	}
	if v, ok := p["AtEOTCondition"]; ok && p["AtEOT"] == "Exile" {
		d.SVars["DoEndIf"] = "DB$ ChangeZone | Defined$ DelayTriggerRemembered | Origin$ Battlefield | Destination$ Exile | ConditionCheckSVar$ " + v
		d.parseTrigger("V:EndIf", "Mode$ Phase | Phase$ End of Turn | Execute$ DoEndIf | TriggerDescription$ "+p["AtEOTDesc"], 0)
	}
	if n := p["ExtraTurnDelayedTrigger"]; n != "" && !strings.Contains(d.SVars[n], "Execute$") {
		d.SVars[n] += " | Execute$ " + p["ExtraTurnDelayedTriggerExecute"]
	}
	if n := p["Announce"]; n != "" && n != "X" && d.SVars["X"] == "SVar$"+n { // X by another name
		p["Announce"], d.SVars["X"], d.SVars[n] = "X", "Count$xPaid", "Count$xPaid"
	}
	if h, ok := hues(p["XColor"]); ok && h != 0 {
		a.Cost.Mana.Hue = h
		if a.Kind == "SP" {
			d.Cost.Hue = h
		}
	}
	d.follow(effects[a.API].spec, p, depth)
	if s := p["SubAbility"]; s != "" {
		a.Sub = d.subs["V:"+s]
	}
	if a.API == "Charm" {
		for _, s := range names(p["Choices"]) {
			if m := d.subs["V:"+s]; m != nil {
				a.Modes = append(a.Modes, m)
			}
		}
	}
	if a.API == "DelayedTrigger" { // its parameters are those of the trigger it sets up
		d.trigs[key] = &Trigger{Def: d, Key: key, Mode: p["Mode"], P: p, Exec: "V:" + p["Execute"]}
	}
	return a
}

func (d *CardDef) parseTrigger(key, line string, depth int) *Trigger {
	if t, ok := d.trigs[key]; ok {
		return t
	}
	p := parseParams(line)
	if p["Mode"] == "ManaAdded" && p["ValidSource"] == "Land" && p["ValidSA"] == "SpellAbility.ManaAbility" { // every land's mana comes from tapping it for mana
		p = Params{"Mode": "TapsForMana", "ValidCard": "Land", "Activator": p.or("Player", "You"), "Produced": p["Produced"], "Execute": p["Execute"], "TriggerZones": p["TriggerZones"], "Static": "True", "TriggerDescription": p["TriggerDescription"]}
	}
	if p["DamageAmount"] == "EQTargetToughness" {
		delete(p, "DamageAmount")
		p["AsToughness"] = "True"
	}
	t := &Trigger{Def: d, Key: key, Mode: p["Mode"], P: p}
	d.trigs[key] = t
	d.follow(triggerModes[t.Mode].spec, p, depth)
	if ex := p["Execute"]; ex != "" {
		t.Exec = "V:" + ex
	} else {
		d.bad("trigger without body")
	}
	return t
}

func (d *CardDef) parseStatic(key, line string, depth int) *Static {
	if s, ok := d.stats[key]; ok {
		return s
	}
	p := parseParams(line)
	if p["Mode"] == "FlipCoinMod" && p["CheckSVar"] == "Count$YouFlipThisTurn" { // see flip
		delete(p, "CheckSVar")
		delete(p, "SVarCompare")
	}
	if p["Mode"] == "CastWithFlash" && p["PlayerTurn"] == "Opponent" {
		delete(p, "PlayerTurn")
		p["FoesTurn"] = "True"
	}
	s := &Static{Def: d, Key: key, Mode: p["Mode"], P: p}
	d.stats[key] = s
	d.follow(staticModes[s.Mode], p, depth)
	return s
}

func (d *CardDef) parseRepl(key, line string, depth int) *Repl {
	if r, ok := d.repls[key]; ok {
		return r
	}
	p := parseParams(line)
	r := &Repl{Def: d, Key: key, Event: p["Event"], P: p}
	d.repls[key] = r
	d.follow(replaceEvents[r.Event].spec, p, depth)
	if s := p["ReplaceWith"]; s != "" {
		r.Body = d.subs["V:"+s]
	}
	return r
}

// lines are a card's ability lines, before they are parsed.
type lines struct {
	abil, trig, stat, repl []string
	also                   []string // SVars that rules code runs by name
}

// ParseCard reads one card script. Features it cannot parse are recorded and
// reported by Validate rather than ignored.
func ParseCard(src string) (*CardDef, error) {
	front, back, two := strings.Cut(src, "\nALTERNATE")
	d, err := parseFace(front)
	if err != nil {
		return nil, err
	}
	d.Raw = src
	if strings.Contains(src, "\nSPECIALIZE") {
		d.bad("specialize")
	}
	if two {
		b, err := parseFace(strings.TrimSpace(back))
		if err != nil {
			return nil, err
		}
		d.Alt, b.Alt, b.Back, b.AltMode = b, d, true, d.AltMode
		if b.Colors == 0 && d.AltMode == "Flip" {
			b.Colors, b.base.Colors = d.Colors, d.Colors
		}
	}
	return d, nil
}

func parseFace(src string) (*CardDef, error) {
	d := newDef(src)
	var l lines
	for _, line := range strings.Split(src, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r "), ":")
		if !ok || strings.HasPrefix(k, "# ") {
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
			d.Cost, d.CostStr = c, strings.ReplaceAll(v, "/", "")
		case "Types":
			d.Types = strings.Fields(v)
		case "PT":
			d.P, d.T, _ = strings.Cut(v, "/")
		case "Loyalty":
			d.Loyalty = v
		case "Defense":
			d.Defense = v
		case "Colors":
			d.Colors |= parseColors(ternary(v == "all", "All", v))
		case "AlternateMode":
			d.AltMode = v
		case "K":
			d.Keywords = append(d.Keywords, v)
		case "A":
			if c, ok := parseParams(v)["AlternateCost"]; ok { // for the one cost or the other
				whole := strings.Split(v, " | ")
				for _, x := range []string{"Cost$ ", "AlternateCost$ "} {
					var l2 []string
					for _, w := range whole {
						switch {
						case strings.HasPrefix(w, "AlternateCost$ "):
						case strings.HasPrefix(w, "Cost$ ") && x == "AlternateCost$ ":
							l2 = append(l2, "Cost$ "+c)
						default:
							l2 = append(l2, w)
						}
					}
					l.abil = append(l.abil, strings.Join(l2, " | "))
				}
				continue
			}
			l.abil = append(l.abil, v)
		case "T":
			l.trig = append(l.trig, v)
		case "S":
			if c, rest, ok := strings.Cut(v, " | IgnoreEffectCost$ "); ok && strings.Contains(v, "Affected$ Player | ") { // a player may pay that not to be affected until the turn ends
				cost, rest, _ := strings.Cut(rest, " | ")
				v = strings.Replace(c, "Affected$ Player", "Affected$ Player.!IsRemembered", 1) + " | " + rest
				l.abil = append(l.abil, "AB$ Bookkeeping | Cost$ "+cost+" | Activator$ Player | Special$ True | RememberObjects$ You | SpellDescription$ Ignore this effect until end of turn.")
				l.trig = append(l.trig, "Mode$ Phase | Phase$ Cleanup | Static$ True | Execute$ IgnoreNoMore")
				d.SVars["IgnoreNoMore"] = "DB$ Cleanup | ClearRemembered$ True"
			}
			l.stat = append(l.stat, v)
		case "R":
			l.repl = append(l.repl, v)
		case "SVar":
			n, body, _ := strings.Cut(v, ":")
			d.SVars[n] = strings.ReplaceAll(body, "ORIGINALHOST", d.Name) // it may be another card's ability by the time it is read
		case "Oracle":
			d.Oracle = strings.ReplaceAll(v, "\\n", "\n")
		case "Art", "AI", "DeckHints", "DeckHas", "DeckNeeds", "Text", "HandLifeModifier", "SetColorID", "Variant", "MeldPair":
		case "DeckRule":
		default:
			d.bad("line %s", k)
		}
	}
	if d.Name == "" {
		return nil, fmt.Errorf("script has no name")
	}
	d.Colors |= d.Cost.Colors()
	if !strings.Contains(src, "\nManaCost:") && !strings.HasPrefix(src, "ManaCost:") {
		d.Cost.None = true
	}
	for _, t := range d.Types {
		d.typeSet[t] = true
	}
	d.finish(l)
	return d, nil
}

// finish parses the ability lines together with those that keywords stand for.
func (d *CardDef) finish(l lines) {
	d.expandKeywords(&l)
	d.addBasicLandMana(&l.abil)
	for i, x := range l.stat { // an additional cost with X, which has to be known before the targets
		if strings.Contains(x, "Mode$ RaiseCost | ValidCard$ Card.Self") && strings.Contains(x, "Cost$ Waterbend<X>") {
			for k, a := range l.abil {
				if strings.HasPrefix(a, "SP$") && !strings.Contains(a, "| Cost$") {
					l.abil[k] = a + " | Cost$ Waterbend<X> " + d.CostStr
					l.stat = slices.Delete(slices.Clone(l.stat), i, i+1)
				}
			}
			break
		}
	}
	d.parseGiven(&l)
	for i, x := range l.abil {
		if cleaved(x) { // see cleave
			if m := regexp.MustCompile(`\| Cost\$ ([^|]*)`).FindStringSubmatch(x); m != nil {
				d.Keywords = append(d.Keywords, "Cleave:"+strings.TrimSpace(m[1]))
			}
			continue
		}
		a := d.parseAbility("A"+strconv.Itoa(i), x, 0)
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
		if strings.Contains(l, inGraveyard) {
			l += " | TgtZone$ Graveyard"
		}
		if d.SVars["AttachAILogic"] == "Curse" || d.SVars["AttachAILogic"] == "GainControl" {
			l += " | Curse$ True"
		}
		d.Spell = d.parseAbility("Aura", l, 0)
	}
	for i, x := range l.trig {
		if strings.Contains(x, "Mode$ ManaAdded") && strings.Contains(x, "SpellAbility.!ManaAbility") {
			continue // see parseTrigger
		}
		t := d.parseTrigger("T"+strconv.Itoa(i), x, 0)
		d.Triggers = append(d.Triggers, t)
		d.always = d.always || t.Mode == "Always"
		if (t.Mode == "DamageDone" || t.Mode == "Destroyed" || t.Mode == "Countered") && t.P.is("Static") && !t.P.has("TriggerZones") {
			d.watches = true
			d.from[Hand] = true
		}
		for _, z := range strings.Split(t.P["TriggerZones"], ",") {
			if z := zoneNames[z]; z != Battlefield && z != NoZone {
				d.from[z] = true
			}
		}
	}
	for i, x := range l.stat {
		d.Statics = append(d.Statics, d.parseStatic("S"+strconv.Itoa(i), x, 0))
	}
	for i, x := range l.repl {
		d.Replace = append(d.Replace, d.parseRepl("R"+strconv.Itoa(i), x, 0))
	}
	for _, n := range l.also {
		if b := d.svar(n); b != "" {
			d.parseAbility("V:"+n, b, 0)
		}
	}
	d.base = d.baseChars()
	d.away, d.sizes = d.awayChars(), nil
	for _, s := range d.Statics {
		if z := s.P["EffectZone"]; s.P.is("CharacteristicDefining") && (s.P.has("SetPower") || s.P.has("SetToughness")) && (z == "" || z == "All") && !s.P.has("ExcludeZone") {
			d.sizes = append(d.sizes, s)
		}
	}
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
	// Fault, if set, is told of crashes in the rules, and the game steps around them.
	Fault func(err any, stack []byte)
}

func NewDB() *DB { return &DB{Cards: map[string]*CardDef{}} }

// builtin makes the definitions that belong to the rules rather than to a card.
// "kw:" and a keyword gives the abilities that keyword stands for, so that a
// permanent can be granted it; "rules" holds the rest.
func builtin(key string) *CardDef {
	var d *CardDef
	if k, ok := strings.CutPrefix(key, "kw:"); ok {
		d = newDef("")
		d.Name = k
		if t, ok := strings.CutPrefix(k, "Basic "); ok {
			d.typeSet[t] = true
		} else {
			d.Keywords = []string{k}
		}
		d.finish(lines{})
	} else if look, ok := strings.CutPrefix(key, "facedown:"); ok { // as something else than a 2/2 creature
		types, pt, _ := strings.Cut(look, ":")
		first, _, _ := strings.Cut(types, " ")
		d, _ = parseFace("Name:Face-down " + ternary(pt == "", strings.ToLower(first), "creature") + "\nManaCost:3\nTypes:" + types + ternary(pt == "", "", "\nPT:"+pt))
		d.Colors, d.base.Colors, d.Cost, d.CostStr = 0, 0, ManaCost{}, "no cost"
	} else if key == "facedown" || key == "facedown ward" {
		d, _ = parseFace("Name:Face-down creature\nManaCost:3\nTypes:Creature\nPT:2/2" + strings.Replace(key[8:], " ward", "\nK:Ward:2", 1))
		d.Colors, d.base.Colors, d.Cost, d.CostStr = 0, 0, ManaCost{}, "no cost"
	} else if key == "rules" {
		d = newDef("")
		d.Name = "Rules"
		for _, k := range []string{"M1M1", "P1P1"} {
			d.parseAbility("V:Return"+k, "DB$ ChangeZone | Defined$ Self | Origin$ Graveyard | Destination$ Battlefield | WithCountersType$ "+k, 0)
		}
		for k, body := range map[string]string{"Sacrifice": "SacrificeAll", "Exile": "ChangeZone | Origin$ Battlefield | Destination$ Exile",
			"Destroy": "Destroy", "Hand": "ChangeZone | Origin$ Battlefield | Destination$ Hand"} {
			d.SVars["Do"+k] = "DB$ " + body + " | Defined$ DelayTriggerRemembered"
			d.parseTrigger("V:End"+k, "Mode$ Phase | Phase$ End of Turn | Execute$ Do"+k, 0)
			d.parseTrigger("V:EndYour"+k, "Mode$ Phase | Phase$ End of Turn | ValidPlayer$ You | Execute$ Do"+k, 0)
			d.parseTrigger("V:EndYour"+k+"Upkeep", "Mode$ Phase | Phase$ Upkeep | ValidPlayer$ You | Execute$ Do"+k, 0)
			d.parseTrigger("V:End"+k+"Upkeep", "Mode$ Phase | Phase$ Upkeep | Execute$ Do"+k, 0)
			d.parseTrigger("V:End"+k+"Combat", "Mode$ Phase | Phase$ EndCombat | Execute$ Do"+k, 0)
		}
		d.SVars["DoExileDying"] = "DB$ ChangeZone | Defined$ ReplacedCard | Destination$ Exile"
		d.parseRepl("V:ExileDying", "Event$ Moved | ValidCard$ Card.IsRemembered | Origin$ Battlefield | Destination$ Graveyard | ReplaceWith$ DoExileDying", 0)
		d.parseRepl("V:Fog", "Event$ DamageDone | Prevent$ True | IsCombat$ True", 0)
		d.SVars["DoExileLeaving"] = "DB$ ChangeZone | Defined$ ReplacedCard | Destination$ Exile"
		d.parseRepl("V:ExileLeaving", "Event$ Moved | ValidCard$ Card.Self | Origin$ Battlefield | ExcludeDestination$ Exile | ReplaceWith$ DoExileLeaving", 0)
		d.SVars["DoFlashSac"] = "DB$ SacrificeAll | Defined$ Self"
		d.parseTrigger("V:FlashSac", "Mode$ Phase | Phase$ Cleanup | Execute$ DoFlashSac", 0)
		d.SVars["Draw"] = "DB$ Draw"
		d.parseAbility("V:Monarch", "DB$ Draw", 0)
		d.parseAbility("V:Siege", "DB$ Play | Defined$ Self | CastHow$ Transformed | Optional$ True", 0)
		d.SVars["DoParadigm"] = "DB$ Play | Defined$ DelayTriggerRemembered | CopyCard$ True | WithoutManaCost$ True | Optional$ True"
		d.parseTrigger("V:Paradigm", "Mode$ Phase | Phase$ Main1 | ValidPlayer$ You | Execute$ DoParadigm", 0)
		d.SVars["DoRebound"] = "DB$ Play | Defined$ DelayTriggerRemembered | WithoutManaCost$ True | Optional$ True"
		d.parseTrigger("V:Rebound", "Mode$ Phase | Phase$ Upkeep | ValidPlayer$ You | Execute$ DoRebound", 0)
		d.parseStatic("V:Airbent", "Mode$ Continuous | Affected$ Card.IsRemembered | AffectedZone$ Exile | MayPlay$ True | MayPlayAltManaCost$ 2", 0)
		d.SVars["DoCipher"] = "DB$ Play | Defined$ Self | CopyCard$ True | WithoutManaCost$ True | Optional$ True"
		d.parseTrigger("V:Cipher", "Mode$ DamageDone | ValidSource$ Card.IsRemembered | ValidTarget$ Player | CombatDamage$ True | TriggerController$ DelayTriggerRememberedController | Execute$ DoCipher", 0)
		d.SVars["DoEarth"] = "DB$ ChangeZone | Defined$ DelayTriggerRemembered | Origin$ Graveyard,Exile | Destination$ Battlefield | Tapped$ True | GainControl$ True"
		d.parseTrigger("V:EarthDies", "Mode$ ChangesZone | Origin$ Battlefield | Destination$ Graveyard | ValidCard$ Card.IsRemembered | Execute$ DoEarth", 0)
		d.parseTrigger("V:EarthExiled", "Mode$ ChangesZone | Origin$ Battlefield | Destination$ Exile | ValidCard$ Card.IsRemembered | Execute$ DoEarth", 0)
		for _, n := range []string{"Untap", "Upkeep", "Draw", "Main1", "Main2", "BeginCombat", "Main"} {
			d.parseRepl("V:Skip"+n, "Event$ BeginPhase | Phase$ "+n+" | ValidPlayer$ You | Skip$ True", 0)
		}
		d.parseStatic("V:MustBlock", "Mode$ MustBlock | ValidCreature$ Card.IsRemembered", 0)
	} else {
		return nil
	}
	d.Key, d.base.Def = key, key
	return d
}

// TokenKey is the name a token script is stored under, so it cannot collide with a card.
func TokenKey(script string) string { return "token:" + script }

func (db *DB) Add(key string, d *CardDef) {
	db.mu.Lock()
	defer db.mu.Unlock()
	d.Token = strings.HasPrefix(key, "token:")
	d.name(key)
	db.Cards[key] = d
	if b := d.Alt; b != nil {
		b.name(key + "//2")
		b.Token = d.Token
		db.Cards[b.Key] = b
	}
	if f := d.fuse(); f != nil {
		f.name(key + fused)
		db.Cards[f.Key] = f
	}
	if f := d.cleave(); f != nil {
		f.name(key + cleft)
		db.Cards[f.Key] = f
	}
	if f := d.prototype(); f != nil {
		f.name(key + small)
		db.Cards[f.Key] = f
	}
}

// name records the key that a definition is stored under.
func (d *CardDef) name(key string) {
	if d.Key, d.base.Def = key, key; d.away != nil {
		d.away.Def = key
	}
}

// respelled are cards whose names Forge has corrected, as decks saved before that have them.
var respelled = map[string]string{"Kharis & The Beholder": "Kharis & the Beholder"}

func (db *DB) Get(key string) *CardDef {
	if now, ok := respelled[key]; ok {
		key = now
	}
	db.mu.RLock()
	d := db.Cards[key]
	db.mu.RUnlock()
	if d != nil {
		return d
	}
	if d = db.spliced(key); d == nil {
		d = db.merged(key)
	}
	if d == nil {
		d = builtin(key)
	}
	if d == nil {
		return unknownCard
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if old := db.Cards[key]; old != nil {
		return old
	}
	db.Cards[key] = d
	return d
}

// unknownCard stands in for a card its viewer is not allowed to see.
var unknownCard = func() *CardDef {
	d := newDef("")
	d.Cost.None = true
	return d
}()

// Tokens lists the keys of the tokens that a card can make.
func (d *CardDef) Tokens() []string { return d.tokensOf() }

// tokensOf lists the token scripts a card can make.
func (d *CardDef) tokensOf() (out []string) {
	if d.Alt != nil && !d.Back {
		out = d.Alt.tokensOf()
	}
	for _, a := range d.subs {
		for _, t := range implicit[a.API] {
			out = append(out, TokenKey(t))
		}
		if s := a.P["TokenScript"]; s != "" {
			for _, t := range strings.Split(s, ",") {
				out = append(out, TokenKey(strings.TrimSpace(t)))
			}
		}
	}
	return
}

// Has reports whether a card is in the database.
func (db *DB) Has(key string) bool { return db.Cards[key] != nil }

// Closure returns the scripts of the named cards and of every token they lead
// to, which is all a browser needs to run the engine on a game.
func (db *DB) Closure(keys []string) map[string]string {
	out := map[string]string{}
	for len(keys) > 0 {
		if ks := mergedOf(keys[0]); ks != nil {
			keys = append(keys[1:], ks...)
			continue
		}
		k, more, _ := strings.Cut(keys[0], splicedOn)
		if keys = keys[1:]; more != "" {
			keys = append(keys, strings.Split(more, splicedOn)...)
		}
		k = scriptKey(k)
		d := db.Get(k)
		if _, seen := out[k]; seen || d == unknownCard {
			continue
		}
		out[k] = d.Raw
		keys = append(append(keys, d.tokensOf()...), d.Conjures()...)
		for _, f := range []*CardDef{d, d.Alt} { // and those of keywords it grants
			if f == nil {
				continue
			}
			for _, x := range f.stats {
				for _, w := range splitKW(x.P["AddKeyword"]) {
					keys = append(keys, db.Get("kw:"+w).tokensOf()...)
				}
			}
			for _, x := range f.subs {
				for _, w := range splitKW(x.P["KW"] + " & " + x.P["Keywords"] + " & " + x.P["AddKeywords"] + " & " + x.P["PumpKeywords"]) {
					keys = append(keys, db.Get("kw:"+w).tokensOf()...)
				}
			}
		}
	}
	return out
}
