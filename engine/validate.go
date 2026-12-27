package engine

import (
	"fmt"
	"slices"
	"strings"
)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// Parameters any ability may have. The first group has meaning; the second is
// text or hints for Forge's AI, which are safe to ignore.
var commonParams = words(`SP AB DB Cost SubAbility Defined ValidTgts TargetMin TargetMax SorcerySpeed ActivationZone ActivationLimit PlayerTurn
	ConditionPresent ConditionDefined ConditionCompare ConditionZone ConditionCheckSVar ConditionSVarCompare Condition Optional OptionalDecider
	UnlessCost UnlessPayer UnlessSwitched IsPresent PresentCompare PresentZone CheckSVar SVarCompare RememberTargets IsCurse
	SpellDescription StackDescription TgtPrompt ValidTgtsDesc AILogic AITgts AINoRecursiveCheck PrecostDesc CostDesc ConditionDescription
	SelectPrompt AIPhyrexianPayment AIPreference AIActivateLast AIMaxTgtsCount UnlessAI SacMessage AIValid ValidDescription`)

var triggerParams = words(`Mode TriggerZones Execute OptionalDecider IsPresent PresentCompare PresentZone CheckSVar SVarCompare NoResolvingCheck
	ActivationLimit TriggerDescription Secondary AILogic IsPresent2 PresentCompare2`)

var triggerModes = map[string]map[string]bool{
	"ChangesZone": words("Origin Destination ValidCard"), "Phase": words("Phase ValidPlayer"), "Attacks": words("ValidCard Alone"),
	"AttackersDeclared": words("AttackingPlayer"), "Blocks": words("ValidCard ValidBlocked"), "AttackerBlocked": words("ValidCard"),
	"AttackerUnblocked": words("ValidCard"), "DamageDone": words("ValidSource ValidTarget CombatDamage"),
	"SpellCast": words("ValidCard ValidActivatingPlayer TargetsValid ActivatorThisTurnCast"), "LifeGained": words("ValidPlayer"), "LifeLost": words("ValidPlayer"),
	"Drawn": words("ValidCard ValidPlayer Number"), "Sacrificed": words("ValidCard ValidPlayer"), "Discarded": words("ValidCard ValidPlayer"),
	"LandPlayed": words("ValidCard"), "Taps": words("ValidCard"),
}

var staticCommon = words("Mode Description IsPresent PresentCompare PresentZone IsPresent2 PresentCompare2 CheckSVar SVarCompare Condition Secondary")
var staticModes = map[string]map[string]bool{
	"Continuous": words("Affected AffectedDefined AddPower AddToughness AddKeyword AddType SetPower SetToughness CharacteristicDefining"),
	"ReduceCost": words("ValidCard Type Activator Amount EffectZone"), "RaiseCost": words("ValidCard Type Activator Amount EffectZone"),
	"CantBlockBy": words("ValidAttacker ValidBlocker"), "CantAttack": words("ValidCard"), "CantBlock": words("ValidCard"),
	"CantAttack,CantBlock": words("ValidCard"), "MustAttack": words("ValidCreature"),
}

var counterKinds = words("P1P1 M1M1 CHARGE STUN AGE LOYALTY TIME QUEST STORAGE DEPLETION OIL LORE FADE VERSE LEVEL STUDY GROWTH SPORE ICE MINING BRICK PAGE FLAME DOOM")

// Validate lists every reason the engine cannot play a card faithfully. An empty
// result means that each line of its script is fully implemented.
func (db *DB) Validate(d *CardDef) (why []string) {
	bad := func(f string, a ...any) {
		if s := fmt.Sprintf(f, a...); !slices.Contains(why, s) {
			why = append(why, s)
		}
	}
	why = append(why, d.problem...)
	for _, t := range []string{"Planeswalker", "Battle", "Saga", "Vehicle", "Class", "Room", "Dungeon", "Plane", "Phenomenon", "Scheme", "Vanguard", "Conspiracy", "Case", "Attraction", "Contraption", "Fortification", "Siege", "Omen", "Adventure"} {
		if d.Is(t) {
			bad("type %s", t)
		}
	}
	filter := func(s string) {
		if err := getFilter(strings.ReplaceAll(s, ";", ",")).err; err != nil {
			bad("%v", err)
		}
		for _, x := range []string{"X", "Y", "Z"} { // numbers in filters read the card's SVars
			if e, ok := d.SVars[x]; ok && (strings.Contains(s, "LE"+x) || strings.Contains(s, "GE"+x) || strings.Contains(s, "EQ"+x) || strings.Contains(s, "LT"+x) || strings.Contains(s, "GT"+x)) {
				if amountErr(d, x) != nil {
					bad("amount %s", strings.SplitN(e, " ", 2)[0])
				}
			}
		}
	}
	amt := func(s string) {
		if s != "" {
			if err := amountErr(d, s); err != nil {
				bad("%v", err)
			}
		}
	}
	cmp := func(s string) {
		if len(s) > 2 {
			amt(s[2:])
		}
	}
	kws := func(s string) {
		if s == "" {
			return
		}
		_, text := splitKeywords(s)
		for _, t := range text {
			if !isTextKeyword(t) {
				bad("grants %s", strings.SplitN(t, ":", 2)[0])
			}
		}
	}
	def := func(s string) {
		for _, n := range strings.Split(s, " & ") {
			if f, ok := strings.CutPrefix(n, "Valid "); ok {
				filter(f)
			} else if n != "" && !definedNames[n] {
				bad("defined %s", strings.SplitN(n, " ", 2)[0])
			}
		}
	}
	zone := func(s string) {
		for _, z := range strings.Split(s, ",") {
			if _, ok := zoneNames[z]; !ok && s != "" && z != "Any" {
				bad("zone %s", z)
			}
		}
	}
	common := func(p Params) {
		if f := p["IsPresent"]; f != "" {
			filter(f)
		}
		cmp(p["PresentCompare"])
		cmp(p["SVarCompare"])
		amt(p["CheckSVar"])
		zone(p["PresentZone"])
	}
	cost := func(c Cost) {
		for _, p := range c.Parts {
			if p.N != "X" || p.Kind == "Sac" || p.Kind == "Discard" || p.Kind == "tapXType" {
				amt(p.N)
				if p.N == "X" {
					bad("cost X cards")
				}
			}
			switch p.Kind {
			case "PayLife":
			case "SubCounter":
				if p.Filter == "" || strings.Contains(p.Filter, "ANY") {
					bad("cost counters")
				}
			default:
				if p.Filter != "CARDNAME" && p.Filter != "NICKNAME" {
					if p.Filter == "Random" || p.Filter == "Hand" || p.Filter == "OriginalHost" {
						bad("cost %s", p.Filter)
					} else {
						filter(p.Filter)
					}
				}
			}
		}
	}
	unless := func(p Params) {
		if u, ok := p["UnlessCost"]; ok && u != "X" && u != "Y" {
			c, err := parseCost(u)
			if err != nil {
				bad("unless %v", err)
			}
			cost(c)
		} else if ok {
			amt(u)
		}
		def(p["UnlessPayer"])
	}

	keys := make([]string, 0, len(d.subs))
	for k := range d.subs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		a := d.subs[k]
		e, ok := effects[a.API]
		if !ok {
			bad("effect %s", a.API)
			continue
		}
		known := words(e.params)
		for p := range a.P {
			if !known[p] && !commonParams[p] {
				bad("%s param %s", a.API, p)
			}
		}
		common(a.P)
		cost(a.Cost)
		unless(a.P)
		if f := a.P["ConditionPresent"]; f != "" {
			filter(f)
		}
		if c := a.P["Condition"]; c != "" && c != "Kicked" {
			bad("condition %s", c)
		}
		cmp(a.P["ConditionCompare"])
		cmp(a.P["ConditionSVarCompare"])
		amt(a.P["ConditionCheckSVar"])
		zone(a.P["ConditionZone"])
		for _, n := range []string{"Defined", "ConditionDefined", "DefinedPlayer", "TokenOwner", "DamageSource"} {
			def(a.P[n])
		}
		for _, n := range []string{"NumDmg", "NumCards", "LifeAmount", "NumAtt", "NumDef", "TokenAmount", "Power", "Toughness", "ScryNum", "WithCountersAmount", "DigNum", "TargetMin", "TargetMax", "CharmNum", "MinCharmNum", "ActivationLimit"} {
			amt(a.P[n])
		}
		for _, n := range []string{"ChangeNum", "CounterNum"} {
			if a.P[n] != "All" {
				amt(a.P[n])
			}
		}
		for _, n := range []string{"ValidTgts", "ValidCards", "ValidPlayers", "ChangeType", "ChangeValid"} {
			if a.P.has(n) {
				filter(a.P[n])
			}
		}
		if s := a.P["SacValid"]; s != "" && s != "Self" {
			filter(s)
		}
		for _, n := range []string{"Origin", "Destination", "DestinationZone", "DestinationZone2", "TgtZone", "ActivationZone"} {
			zone(a.P[n])
		}
		if lp := a.P["LibraryPosition"]; lp != "" && lp != "0" && lp != "-1" {
			bad("library position")
		}
		if lp := a.P["LibraryPosition2"]; lp != "" && lp != "-1" {
			bad("library position")
		}
		if t := a.P["TargetType"]; t != "" && t != "Spell" {
			bad("target type %s", t)
		}
		if a.API == "DelayedTrigger" {
			ph := a.P["Phase"]
			if a.P["Mode"] != "Phase" || !slices.ContainsFunc([]Phase{Upkeep, Draw, Main1, Main2, BeginCombat, EndCombat, End}, func(p Phase) bool { return phaseIs(ph, p) }) {
				bad("delayed %s", a.P["Mode"])
			}
			if v := a.P["ValidPlayer"]; v != "" && v != "You" && v != "Player" {
				bad("delayed for %s", v)
			}
		}
		def(a.P["RememberObjects"])
		if m := a.P["Mode"]; a.API == "Discard" && !slices.Contains([]string{"TgtChoose", "Random", "Hand"}, m) {
			bad("discard mode %s", m)
		}
		if a.API == "Mana" || a.P.has("Produced") {
			if _, ok := parseProduced(a.P["Produced"]); !ok {
				bad("mana %s", strings.SplitN(a.P["Produced"], " ", 2)[0])
			}
			amt(a.P["Amount"])
			if a.Kind == "AB" {
				if a.Cost.Mana.CMC()+a.Cost.Mana.X > 0 || !a.Cost.Tap && len(a.Cost.Parts) == 0 {
					bad("mana ability cost")
				}
				for _, p := range a.Cost.Parts {
					if !(p.Kind == "Sac" && p.Filter == "CARDNAME" || p.Kind == "PayLife" && p.N == "1") {
						bad("mana ability cost")
					}
				}
				if z := a.P["ActivationZone"]; z != "" {
					bad("mana ability zone")
				}
			}
			if a.P.has("RestrictValid") {
				bad("restricted mana")
			}
			if strings.HasPrefix(a.P["Produced"], "Combo") && a.Kind != "AB" || a.P["Produced"] == "Any" && a.Kind != "AB" {
				bad("mana spell with a choice")
			}
		}
		if t := a.P["LoseControl"]; t != "" && t != "EOT" {
			bad("control until %s", t)
		}
		if a.P.has("NewController") {
			bad("GainControl param NewController")
		}
		if du := a.P["Duration"]; du != "" && du != "Permanent" && du != "UntilYourNextTurn" && du != "EOT" {
			bad("duration %s", du)
		}
		kws(a.P["KW"])
		kws(a.P["Keywords"])
		kws(a.P["AddKWs"])
		if c := a.P["CounterType"]; c != "" && !counterKinds[c] || a.P["WithCountersType"] != "" && !counterKinds[a.P["WithCountersType"]] {
			bad("counter %s", c)
		}
		if s := a.P["TokenScript"]; s != "" || a.API == "Token" {
			for _, t := range strings.Split(s, ",") {
				if db.Get(TokenKey(strings.TrimSpace(t))) == unknownCard {
					bad("token")
				}
			}
		}
		if a.API == "Investigate" && db.Get(TokenKey("c_a_clue_draw")) == unknownCard {
			bad("token")
		}
		if ty := a.P["Types"]; ty != "" && strings.Contains(ty, "Chosen") {
			bad("chosen type")
		}
		if col := a.P["Colors"]; col != "" {
			for _, c := range strings.Split(col, ",") {
				if colorNames[strings.ToLower(c)] == 0 {
					bad("colour %s", c)
				}
			}
		}
	}
	for _, t := range d.Triggers {
		m, ok := triggerModes[t.Mode]
		if !ok {
			bad("trigger %s", t.Mode)
			continue
		}
		for p := range t.P {
			if !m[p] && !triggerParams[p] {
				bad("%s trigger param %s", t.Mode, p)
			}
		}
		common(t.P)
		def(t.P["OptionalDecider"])
		for _, n := range []string{"ValidCard", "ValidPlayer", "ValidSource", "ValidTarget", "ValidBlocked", "ValidActivatingPlayer", "AttackingPlayer", "TargetsValid"} {
			if t.P.has(n) {
				filter(t.P[n])
			}
		}
		if t.Mode == "Phase" && !slices.ContainsFunc([]Phase{Upkeep, Draw, Main1, Main2, BeginCombat, EndCombat, End}, func(p Phase) bool { return phaseIs(t.P["Phase"], p) }) {
			bad("phase trigger %s", t.P["Phase"])
		}
		cmp(t.P["ActivatorThisTurnCast"])
		amt(t.P["Number"])
		zone(t.P["TriggerZones"])
	}
	for _, s := range d.Statics {
		m, ok := staticModes[s.P["Mode"]]
		if !ok {
			bad("static %s", s.P["Mode"])
			continue
		}
		for p := range s.P {
			if !m[p] && !staticCommon[p] {
				bad("%s static param %s", s.P["Mode"], p)
			}
		}
		common(s.P)
		if a := s.P["AffectedDefined"]; a != "" && a != "Self" && a != "Enchanted" && a != "Equipped" {
			bad("affected %s", a)
		}
		for _, n := range []string{"Affected", "ValidCard", "ValidAttacker", "ValidBlocker", "ValidCreature"} {
			if s.P.has(n) {
				filter(s.P[n])
			}
		}
		for _, n := range []string{"AddPower", "AddToughness", "SetPower", "SetToughness", "Amount"} {
			amt(s.P[n])
		}
		kws(s.P["AddKeyword"])
		if c := s.P["Condition"]; c != "" && c != "PlayerTurn" && c != "NotPlayerTurn" {
			bad("condition %s", c)
		}
		if strings.Contains(s.P["AddType"], "Chosen") || strings.Contains(s.P["AddType"], "Basic") {
			bad("chosen type")
		}
		if t := s.P["Type"]; t != "" && t != "Spell" {
			bad("cost of %s", t)
		}
		if t := s.P["Activator"]; t != "" && t != "You" && t != "Opponent" {
			bad("activator %s", t)
		}
		if z := s.P["EffectZone"]; z != "" && z != "All" && z != "Battlefield" {
			bad("static zone")
		}
	}
	for _, r := range d.Replace {
		if r["Event"] == "Untap" {
			for p := range r {
				if !words("Event ActiveZones ValidCard ValidStepTurnToController Layer Description IsPresent PresentCompare CheckSVar SVarCompare")[p] {
					bad("untap param %s", p)
				}
			}
			if r["Layer"] != "CantHappen" || r["ValidStepTurnToController"] != "You" {
				bad("replacement Untap")
			}
			filter(r["ValidCard"])
			common(r)
			continue
		}
		body, ok := d.SVars[r["ReplaceWith"]]
		if r["Event"] != "Moved" || r["ValidCard"] != "Card.Self" || r["Destination"] != "Battlefield" || !ok {
			bad("replacement %s", r["Event"])
			continue
		}
		for p := range r {
			if !words("Event ValidCard Destination ReplaceWith ReplacementResult Description IsPresent PresentCompare PresentZone CheckSVar SVarCompare")[p] {
				bad("replacement param %s", p)
			}
		}
		common(r)
		a := parseParams(body)
		if api := a["DB"]; api != "Tap" && api != "PutCounter" || a["SubAbility"] != "" || a.or("Defined", "Self") != "Self" {
			bad("replacement with %s", api)
			continue
		}
		if a["DB"] == "PutCounter" && !counterKinds[a["CounterType"]] {
			bad("counter %s", a["CounterType"])
		}
		for p := range a {
			if !commonParams[p] && !words("ETB CounterType CounterNum")[p] {
				bad("replacement param %s", p)
			}
		}
		unless(a)
		common(a)
		amt(a["CounterNum"])
		amt(a["ConditionCheckSVar"])
		cmp(a["ConditionSVarCompare"])
		cmp(a["ConditionCompare"])
		if f := a["ConditionPresent"]; f != "" {
			filter(f)
		}
	}
	for _, k := range d.Keywords {
		n, arg, _ := strings.Cut(k, ":")
		first, _, _ := strings.Cut(arg, ":")
		switch n {
		case "Enchant":
			filter(first)
		case "Kicker", "Flashback":
			if n == "Kicker" && strings.Contains(arg, ":") {
				bad("multikicker")
			}
			c, err := parseCost(first)
			if err != nil {
				bad("%v", err)
			}
			cost(c)
		case "etbCounter":
			f := strings.Split(k, ":")
			if len(f) < 3 || !counterKinds[f[1]] {
				bad("counter")
			} else {
				amt(f[2])
			}
		}
	}
	if (d.Is("Instant") || d.Is("Sorcery")) && d.Spell == nil {
		bad("spell without effect")
	}
	if d.Is("Aura") && d.enchants() == "" {
		bad("aura without enchant")
	}
	if d.Is("Creature") && !d.Token && d.P == "" {
		bad("no power")
	}
	return
}
