package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Every script feature is declared once, next to the code that runs it: an
// effect, trigger mode, static ability or replacement event lists the
// parameters it understands, each with its kind. Validate has no knowledge of
// its own; it checks a card's lines against these declarations.
//
// A kind says how a value is read:
//
//	num      an amount            valid    a filter for cards or players
//	who      a Defined$ name      zone     one or more zones
//	kw       keywords             counter  a counter type
//	token    token scripts        types    card types to add
//	colors   colours              dur      how long it lasts
//	flag     True or False        cmp      a comparison such as GE3
//	sub(s)   effect lines         trigs, stats, repls  lines of those sorts
//	cost     a cost               text     words for people, or hints for Forge's AI
//	a|b|c    exactly one of these words
type spec map[string]string

func parseSpec(s ...string) spec {
	sp := spec{}
	for _, f := range strings.Fields(strings.Join(s, " ")) {
		n, k, ok := strings.Cut(f, ":")
		if !ok {
			k = "flag"
		}
		for _, x := range strings.Split(n, ",") {
			sp[x] = k
		}
	}
	return sp
}

func (s spec) kind(p string) string {
	if k, ok := s[p]; ok {
		return k
	}
	return commonParams[p]
}

// turnConds are conditions that scripts also write as a flag, "Threshold$ True".
// They are read into If$, which presentOK tests.
var turnConds = map[string]bool{"Threshold": true, "Hellbent": true, "Metalcraft": true, "Delirium": true, "Revolt": true, "Blessing": true, "Morbid": true, "Raid": true}

// commonParams are understood by abilities of every sort. The code that reads
// them is runParts, presentOK, conditionOK and buildParts.
var commonParams = parseSpec(`ManaRestriction:ChosenColor SP,AB,DB,Mode,Event:text Cost:text SubAbility:sub Defined:who ValidTgts:valid TargetMin,TargetMax:num TargetUnique,ThisDefinedAndTgts:tgt
	SorcerySpeed,PlayerTurn,OpponentTurn ActivationZone:azone ActivationLimit:num Planeswalker,Ultimate:text
	IsPresent,IsPresent2:valid PresentCompare,PresentCompare2:cmp PresentZone:zone PresentDefined:who CheckSVar:num SVarCompare:cmp
	ConditionPlayerDefined:who ConditionPlayerContains:valid ConditionPresent:valid ConditionDefined:who ConditionCompare,ConditionSVarCompare:cmp ConditionZone:zone ConditionCheckSVar:num Condition:cond
	Cycling Optional:optional OptionalDecider:optional UnlessCost:cost UnlessPayer:who UnlessSwitched UnlessTimes:num RememberTargets IsCurse
	Activator:valid ActivationPhases:phases GameActivationLimit:num Activation:cond Special,AsCast,Exhaust,Boast,Crew,Saddle,Station,Ninjutsu,Equip,Outlast,Embalm,Eternalize ReduceCost:num ModeCost:cost
	RoomName,NextRoom,Pawprint,SpellDescription,StackDescription,TgtPrompt,ValidTgtsDesc,AILogic,AiChoiceLogic,AITgts,AINoRecursiveCheck,PrecostDesc,CostDesc,ConditionDescription:text
	ActivationGameTypes:Commander,Brawl,TinyLeaders,Oathbreaker RaiseCost:num
	SelectPrompt,AIManaPref,AIPhyrexianPayment,AIPreference,AIActivateLast,AIMaxTgtsCount,UnlessAI,SacMessage,AIValid,ValidDescription,ShowCurrentCard:text
	Description,Secondary,TriggerDescription,AICheckSVar,AISVarCompare,CostDesc,ETB,IfDesc,Notify,AILifeThreshold,AIMinTgts,AIXMax,AITgtsStrict,AITgtOwnCards,ValidCardsDesc:text
	ChangeNumDesc,PrimaryPrompt,OptionQuestion,VoteMessage,InstantSpeed,AdditionalDesc,DefinedDesc,ChoiceTitle,SorcerySpeedDesc:text
	If:cond PresentPlayer:who ResolvedLimit:num CheckDefinedPlayer:who UnlessResolveSubs:WhenPaid|WhenNotPaid TgtZone:zone PowerUp
	ConditionLifeTotal:who ConditionLifeAmount:cmp XMax:num XMin:1 ConditionPlayerTurn,ConditionOpponentTurn,ConditionFirstCombat,ActivationFirstCombat,ActivationAfterBlockers,Forecast ConditionPhases:phases ConditionManaSpent,ConditionManaNotSpent:pips
	ConditionNotPresent:valid TargetsWithDefinedController,TargetsWithSharedCardType:who TargetsForEachPlayer,TargetsWithSameController,TargetsWithDifferentControllers,TargetsWithDifferentNames,TargetsWithDifferentCMC
	TargetsWithEqualToughness,TargetsWithSameCreatureType,TargetsWithSameCardType MaxTotalTargetCMC,MaxTotalTargetPower:num TargetValidTargeting:valid Announce:X TargetsAtRandom TargetingPlayer:who ForgetOtherTargets CheckSecondSVar:num SecondSVarCompare:cmp DayTime:Neither|Day|Night|Not TargetType:sa Craft XColor:hues XAnnounceTitle,AnnounceTitle:text
	TargetsWithControllerProperty:cmcLECardsInGraveyard|powerLECardsInGraveyard`)

// Validate lists every reason the engine cannot play a card faithfully. An empty
// result means that every line of its script is declared and implemented.
func (db *DB) Validate(d *CardDef) []string {
	c := &checker{db: db}
	c.face(d)
	if f := d.cleave(); f != nil {
		f.Key = d.Key + cleft
		c.face(f)
	}
	if d.Alt != nil {
		switch d.AltMode {
		case "DoubleFaced", "Modal", "Split", "Adventure", "Omen", "Flip", "Prepare", "Meld":
		default:
			c.bad("faces %s", d.AltMode)
		}
		c.face(d.Alt)
		if f := d.fuse(); f != nil {
			f.Key = d.Key + fused
			c.face(f)
		}
	} else if d.AltMode != "" && d.AltMode != "Meld" { // half of a pair is a card like any other
		c.bad("faces %s", d.AltMode)
	}
	return c.why
}

type checker struct {
	db  *DB
	d   *CardDef
	at  string // the parameter being looked at
	p   Params // and those beside it
	why []string
}

func (c *checker) bad(f string, a ...any) {
	if s := fmt.Sprintf(f, a...); !slices.Contains(c.why, s) {
		c.why = append(c.why, s)
	}
}

func (c *checker) face(d *CardDef) {
	c.d = d
	c.why = append(c.why, d.problem...)
	for _, t := range []string{"Plane", "Phenomenon", "Scheme", "Vanguard", "Conspiracy", "Attraction", "Contraption"} {
		if d.Is(t) {
			c.bad("type %s", t)
		}
	}
	for _, a := range d.subs {
		e, ok := effects[a.API]
		if !ok {
			c.bad("effect %s", a.API)
			continue
		}
		if a.API != "DelayedTrigger" { // those are checked as a trigger, below
			c.params(a.API, e.spec, a.P)
		}
		c.cost(a.Cost)
		if a.P.has("Announce") && !a.Cost.hasX(d) && d.Cost.X == 0 {
			c.bad("announces X")
		}
		if a.API == "Mana" {
			c.mana(a)
		}
		if a.API == "Effect" {
			for _, n := range names(a.P["Abilities"]) {
				if x := d.Ability("V:" + n); x == nil || !isMana(x) {
					c.bad("effect with ability")
				}
			}
		}
		if a.API == "DelayedTrigger" {
			c.trigger(d.trigs[a.Key], true)
		}
	}
	for k, t := range d.trigs {
		if d.subs[k] == nil || d.subs[k].API != "DelayedTrigger" {
			c.trigger(t, false)
		}
	}
	for _, s := range d.stats {
		sp, ok := staticModes[s.Mode]
		if !ok {
			c.bad("static %s", s.Mode)
			continue
		}
		if z, ok := s.P["ExcludeZone"]; ok && (z != "Battlefield" || s.P["Affected"] != "Card.Self" || s.P.has("SetPower") && !isNumber(s.P["SetPower"]+s.P["SetToughness"])) {
			c.bad("static elsewhere") // see awayChars
		}
		c.params(s.Mode+" static", sp, s.P)
		if s.Mode == "Continuous" && (s.P.has("ManaConversion") && !s.P.has("GainsAbilitiesOf") && !s.P.has("GainsAbilitiesOfDefined") || s.P.has("ReplaceGraveyard") && !s.P.is("MayPlay")) {
			c.bad("static to spend or lose otherwise")
		}
		if s.Mode == "Continuous" && !s.P.has("Affected") && !s.P.has("AffectedDefined") && !s.P.is("CharacteristicDefining") {
			c.bad("static affects nothing")
		}
	}
	for _, r := range d.repls {
		m, ok := replaceEvents[r.Event]
		if !ok {
			c.bad("replacement %s", r.Event)
			continue
		}
		c.params(r.Event+" replacement", m.spec, r.P)
		if r.Body == nil && !r.P.is("Prevent") && r.P["Layer"] != "CantHappen" && !r.P.is("Skip") {
			c.bad("replacement without body")
		}

	}
	for _, k := range d.Keywords {
		n, arg, _ := strings.Cut(k, ":")
		first, _, _ := strings.Cut(arg, ":")
		if n == "Enchant" {
			c.value("valid", first)
		}
		if kinds := readOnCast[n]; kinds != "" && arg != "" {
			ks := strings.Split(kinds, ",")
			for i, x := range strings.Split(arg, ":") {
				if i >= len(ks) {
					c.bad("keyword %s form", n)
				} else if ks[i] == "cost" {
					if _, err := d.costOf(x); err != nil {
						c.bad("%v", err)
					} else {
						c.value("cost", strings.ReplaceAll(x, "CardManaCost", d.CostStr))
					}
				} else {
					c.value(ks[i], x)
				}
			}
		}
	}
	if d.Loyalty != "" {
		c.value("num", d.Loyalty)
	}
	if (d.Is("Instant") || d.Is("Sorcery")) && d.Spell == nil {
		c.bad("spell without effect")
	}
	if d.Is("Aura") && d.enchants() == "" {
		c.bad("aura without enchant")
	}
	if d.Is("Creature") && !d.Token && d.P == "" {
		c.bad("no power")
	}
}

func (c *checker) params(what string, sp spec, p Params) {
	for k, v := range p {
		kind := sp.kind(k)
		if kind == "" {
			c.bad("%s param %s", what, k)
			continue
		}
		c.at, c.p = what+" "+k, p
		if kind == "kw" && p.has("SharedKeywordsZone") {
			v = strings.Join(slices.DeleteFunc(splitKW(v), func(k string) bool { return k == "Landwalk" || k == "Protection" }), " & ")
		}
		if what == "Pump" && kind == "kw" { // filled in when it is granted
			v = strings.ReplaceAll(v, "CardManaCost", "1")
		}
		c.value(kind, v)
	}
}

func (c *checker) trigger(t *Trigger, delayed bool) {
	m, ok := triggerModes[t.Mode]
	if !ok {
		c.bad("trigger %s", t.Mode)
		return
	}
	for k, v := range t.P {
		kind := m.spec.kind(k)
		if kind == "" && delayed {
			kind = effects["DelayedTrigger"].spec.kind(k)
		}
		if kind == "" {
			c.bad("%s trigger param %s", t.Mode, k)
			continue
		}
		c.at = t.Mode + " trigger " + k
		c.value(kind, v)
	}
}

// value checks one parameter against its kind.
func (c *checker) value(kind, v string) {
	if k, ok := eventKinds[kind]; ok {
		kind = k
	}
	switch kind {
	case "text", "sub", "subs", "trigs", "stats", "repls", "ranges":
	case "flag":
		if v != "True" && v != "False" {
			c.bad("%s flag %s", c.at, v)
		}
	case "num":
		if err := amountErr(c.d, v); err != nil {
			c.bad("%v", err)
		}
	case "numland": // or as many as the player has lands
		if v != "Land" {
			c.value("num", v)
		}
	case "less":
		if n, ok := strings.CutPrefix(v, "ReduceCost$ "); ok {
			c.value("num", n)
		} else if v != "" {
			c.bad("keyword %s form", c.at)
		}
	case "numorT":
		if v != "Toughness" {
			c.value("num", v)
		}
	case "numall":
		if v != "All" {
			c.value("num", v)
		}
	case "newvalue": // who it happens to instead, or how much of it does
		if c.p["VarName"] == "Affected" {
			c.value("who", v)
		} else {
			c.value("num", v)
		}
	case "stackspells":
		c.value("who", "ValidStack "+v)
	case "whoflag":
		if v != "True" {
			c.value("who", v)
		}
	case "tokenchosen":
		if v != "Chosen" {
			c.value("token", v)
		}
	case "numany":
		if v != "All" && v != "Any" {
			c.value("num", v)
		}
	case "numtimes":
		if t := strings.TrimPrefix(v, "+"); t != "Double" && t != "Triple" {
			c.value("num", v)
		}
	case "counterhere":
		if v != "ExistingCounter" {
			c.value("counter", v)
		}
	case "counterany":
		if v != "Any" && v != "All" {
			c.value("counter", v)
		}
	case "cmp":
		if len(v) < 3 {
			c.bad("comparison %s", v)
		} else {
			c.value("num", v[2:])
		}
	case "valid":
		f := getFilter(strings.ReplaceAll(strings.ReplaceAll(v, "; ", "\x00"), ";", ","))
		if f.err != nil {
			c.bad("%v", f.err)
		}
		for _, n := range f.uses {
			if err := amountErr(c.d, n); err != nil {
				c.bad("%v", err)
			}
		}
	case "2":
		if v != "2" {
			c.bad("phase count")
		}
	case "sa", "spellsa":
		f := getAct(v)
		if !f.ok {
			c.bad("ability kind %s", strings.SplitN(v, " ", 2)[0])
		}
		for _, w := range strings.Split(v, ",") {
			if kind == "spellsa" && !strings.HasPrefix(w, "Spell") {
				c.bad("ability kind %s", v)
			}
		}
		for _, n := range f.uses {
			if err := amountErr(c.d, n); err != nil {
				c.bad("%v", err)
			}
		}
	case "sacvalid":
		if v != "Self" {
			c.value("valid", v)
		}
	case "each":
		for _, f := range eachTypes(v) {
			c.value("valid", f)
		}
	case "who":
		if _, err := definedFunc(v); err != nil {
			c.bad("%v", err)
		}
	case "zone":
		for _, z := range strings.Split(v, ",") {
			if _, ok := zoneNames[z]; !ok && z != "Any" && z != "All" && z != "Command" && z != "Ante" {
				c.bad("zone %s", z)
			}
		}
	case "ezone":
		for _, z := range strings.Split(v, ",") {
			if _, ok := zoneNames[z]; !ok && z != "All" && z != "Command" {
				c.bad("static in %s", z)
			}
		}
	case "counterall":
		if v != "All" && v != "Any" {
			c.value("counter", v)
		}
	case "lose":
		for _, w := range strings.Split(v, ",") {
			switch w {
			case "EOT", "LeavesPlay", "LoseControl", "Untap", "EndOfCombat", "UntilTheEndOfYourNextTurn", "UntilYourNextTurn":
			default:
				c.bad("control until %s", w)
			}
		}
	case "host":
		if _, err := definedFunc(v); err != nil {
			c.value("valid", v)
		}
	case "gains":
		if v == "CardType" {
			break
		}
		v = strings.TrimSuffix(strings.TrimSuffix(v, ",colorless"), ",Artifact")
		if v != "Choice" && v != "ChosenColor" && v != "AnyColor" && v != "TargetedCardColor" && v != "Artifact" {
			c.value("colors", v)
		}
	case "never":
		c.bad("restriction %s", strings.SplitN(v, ".", 2)[0])
	case "unlimited":
		if v != "Unlimited" {
			c.value("num", v)
		}
	case "azone":
		for _, z := range strings.Split(v, ",") {
			if z != "Battlefield" && z != "Hand" && z != "Graveyard" && z != "Exile" && z != "Command" {
				c.bad("ability in %s", z)
			}
		}
	case "kw":
		for _, k := range splitKW(v) {
			if !c.db.knowsKeyword(k) {
				c.bad("grants %s", strings.SplitN(k, ":", 2)[0])
			}
		}
	case "kwlist": // to choose from
		for _, k := range names(v) {
			c.value("kw", k)
		}
	case "kwbits":
		for _, k := range splitKW(v) {
			if _, ok := parseKW(k); !ok && !strings.HasPrefix(k, "Enchant:") { // that comes with another one instead
				c.bad("removes %s", k)
			}
		}
	case "counter":
		for _, k := range strings.Split(v, ",") {
			if !knowsCounter(k) && !(k == "ChosenFromList" && c.p.has("TypeList")) {
				c.bad("counter %s", k)
			}
		}
	case "hues":
		if _, ok := hues(v); !ok {
			c.bad("colors %s", v)
		}
	case "pips":
		if _, ok := ParseManaCost(v); !ok {
			c.bad("mana %s", v)
		}
	case "playerprop":
		c.value("valid", "Player."+v)

	case "token":
		for _, t := range strings.Split(v, ",") {
			if c.db.Get(TokenKey(strings.TrimSpace(t))) == unknownCard {
				c.bad("token")
			}
		}
	case "types":
		for _, t := range names(v) {
			if (strings.Contains(t, "Chosen") || strings.HasPrefix(t, "All") && t != "Ally") && t != "ChosenType" && t != "ChosenType2" && t != "AllBasicLandType" && t != "AllNonBasicLandType" {
				c.bad("chosen type")
			}
		}
	case "aimer":
		c.value(ternary(strings.HasPrefix(v, "Spell") || strings.HasPrefix(v, "Ability.num"), "sa", "valid"), v)
	case "step":
		if v != "You" && v != "Player.Activator" {
			c.bad("step of %s", v)
		}
	case "made":
		if v != "C" {
			c.value("colors", v)
		}
	case "numcmp":
		n, op, _ := strings.Cut(v, " ")
		c.value("num", n)
		c.value("cmp", op)
	case "plus":
		if w := strings.Split(v, "_"); len(w) != 3 {
			c.bad("mana with counters")
		} else {
			c.value("valid", w[0])
			c.value("counter", w[1])
			c.value("num", w[2])
		}
	case "colors":
		if v == "Colorless" || v == "All" || v == "ChosenColor" {
			return
		}
		for _, x := range names(v) {
			if colorOf(x) == 0 {
				c.bad("colour %s", x)
			}
		}
	case "dur":
		if _, ok := durations[v]; !ok {
			c.bad("duration %s", v)
		}
	case "cond":
		if conditions[v] == nil {
			c.bad("condition %s", v)
		}
	case "phases":
		for _, n := range strings.FieldsFunc(strings.ReplaceAll(v, "->", ","), func(r rune) bool { return r == ',' }) {
			if _, ok := phaseNamed[n]; !ok {
				c.bad("phase %s", n)
			}
		}
	case "restrict":
		for _, w := range strings.Split(v, ",") {
			if k, props, has := strings.Cut(w, "."); restrictions[w] != nil {
				continue
			} else if k != "Spell" && k != "Activated" {
				if restrictions[w] == nil {
					c.bad("restriction %s", w)
				}
			} else if has && getFilter("Card."+props).err != nil {
				c.value("valid", props)
			}
		}
	case "phase":
		for _, n := range strings.Split(v, ",") {
			if !slices.ContainsFunc([]Phase{Untap, Upkeep, Draw, Main1, Main2, BeginCombat, Attackers, Blockers, EndCombat, End, Cleanup}, func(p Phase) bool { return phaseIs(n, p) }) {
				c.bad("phase %s", n)
			}
		}
	case "optional":
		if v != "True" && v != "You" {
			c.value("who", v)
		}
	case "tgt":
		if v != "True" && v != "Self" {
			c.bad("target rule %s", v)
		}
	case "cost":
		v = strings.ReplaceAll(v, "ConvertedManaCost", "1")
		if v == "LifeTotalHalfUp" {
			return
		}
		if _, ok := c.d.SVars[v]; ok || v == "X" || v == "Y" {
			c.value("num", v)
			return
		}
		k, err := parseCost(v)
		if err != nil {
			c.bad("unless %v", err)
		}
		c.cost(k)
	case "libpos":
		if v != "-1" {
			c.value("num", v)
		}
	case "produced":
	default:
		if !slices.Contains(strings.Split(kind, "|"), strings.ReplaceAll(v, " ", "_")) && !slices.Contains(strings.Split(kind, "|"), v) {
			c.bad("%s value %s", c.at, v)
		}
	}
}

func (c *checker) cost(k Cost) {
	for _, p := range k.Parts {
		if p.N != "Any" && !(p.N == "All" && (costKinds[p.Kind].cards() || p.Kind == "SubCounter" || p.Kind == "RemoveAnyCounter")) && !(p.N == "X" && c.d.payX()) { // chosen as it is paid
			c.value("num", p.N)
		}
		switch k := costKinds[p.Kind]; k.kind {
		case "cards", "lib":
			f := p.Filter
			if k.kind == "lib" {
				_, f, _ = strings.Cut(f, "/")
			}
			f = totals.ReplaceAllString(f, "")
			if f != "" && !isSelf(f) && f != "Random" && f != "Hand" {
				c.value("valid", f)
			}
		case "counter":
			kind, f, ok := strings.Cut(p.Filter, "/")
			if !knowsCounter(kind) {
				c.bad("cost counters")
			}
			if ok {
				c.value("valid", f)
			}
		case "anycounter":
			if _, f, _ := strings.Cut(p.Filter, "/"); !isSelf(f) {
				c.value("valid", f)
			}
		default:
			if p.Kind == "Crew" {
				c.value("valid", p.Filter)
			}
		}
	}
}

func (c *checker) mana(a *Ability) {
	if v := a.P["Produced"]; !strings.Contains(v, "Chosen") {
		if _, ok := parseProduced(v); !ok {
			c.bad("mana %s", strings.SplitN(v, " ", 2)[0])
		}
	}
}

func isNumber(s string) bool { _, err := strconv.Atoi(s); return err == nil }

func knowsCounter(k string) bool {
	switch k {
	case "", "ANY", "ALL", "TICKET":
		return false
	}
	if counterWords[k] != "" || k == "Shield" {
		return true
	}
	if _, ok := kwNames[k]; ok {
		return true // a keyword counter
	}
	return k == strings.ToUpper(k) && !strings.ContainsAny(k, " ,&")
}

// onPlayers are the counters that players get, rather than permanents.
var onPlayers = map[string]bool{"ENERGY": true, "EXPERIENCE": true, "POISON": true, "RAD": true}

// payX reports whether X in this card's costs is a number the player chooses.
func (d *CardDef) payX() bool {
	x, ok := d.SVars["X"]
	return !ok || x == "Count$xPaid"
}

// xByTargets reports whether X goes by what has been targeted, so that a cost
// with X in it is known only then: "costs 3 life more for each target".
func (d *CardDef) xByTargets() bool {
	x := d.SVars["X"]
	if y, ok := strings.CutPrefix(x, "SVar$"); ok {
		y, _, _ = strings.Cut(y, "/")
		x = d.SVars[y]
	}
	return strings.HasPrefix(x, "Targeted$Amount") || strings.HasPrefix(x, "TargetedObjects$Amount") || strings.HasPrefix(x, "AllTargeted$")
}

// setX reports whether the card itself says what X is, so that nobody gets to
// choose it: "X is the number of pin counters on Voodoo Doll".
func (d *CardDef) setX() bool {
	x, ok := d.SVars["X"]
	return ok && !strings.Contains(x, "xPaid") && !d.xByTargets() && !strings.HasPrefix(x, "Targeted$") && !strings.HasPrefix(x, "SVar$")
}

func (c Cost) withX(x int) Cost {
	if c.Mana.Hue != 0 {
		c.Mana.Pips = append(slices.Clone(c.Mana.Pips), slices.Repeat([]uint8{c.Mana.Hue}, x*c.Mana.X)...)
	} else {
		c.Mana.Generic += x * c.Mana.X
	}
	c.Mana.X = 0
	c.Parts = slices.Clone(c.Parts)
	for i := range c.Parts {
		if c.Parts[i].N == "X" {
			c.Parts[i].N = strconv.Itoa(x)
		}
		c.Parts[i].Filter = worthX.ReplaceAllString(c.Parts[i].Filter, "cmcEQ"+strconv.Itoa(x))
	}
	return c
}

// worthX is in a cost such as "discard a card with mana value X".
var worthX = regexp.MustCompile(`\bcmcEQX\b`)

func (c Cost) hasX(d *CardDef) bool {
	return c.Mana.X > 0 || d.payX() && slices.ContainsFunc(c.Parts, func(p CostPart) bool { return p.N == "X" || worthX.MatchString(p.Filter) })
}
