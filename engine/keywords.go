package engine

import (
	_ "embed"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// KW is a set of the keywords that rules code tests for often.
type KW uint64

const (
	Flying KW = 1 << iota
	Trample
	Vigilance
	Haste
	Flash
	Reach
	Menace
	FirstStrike
	DoubleStrike
	Lifelink
	Deathtouch
	Defender
	Indestructible
	Hexproof
	Shroud
	Fear
	Intimidate
	Shadow
	Skulk
	Horsemanship
	Infect
	Wither
	Changeling
	Devoid
	Unblockable
	CantAttack
	CantBlock
	MustAttack
	NoUntap
	EntersTapped
	Persist
	Undying
	Uncounterable
	SkipUntap // stays tapped through its controller's next untap step
	NotAlone  // can't attack or block alone
	Goaded
	Saddled
	Detained // its activated abilities can't be activated
	LureOne  // must be blocked if able
	LureAll  // everything able to block it does
	MayStay  // its controller may leave it tapped
	Phasing
	LoneAttack
	LoneBlock
	Swapped // power and toughness are switched
	Banding
)

var kwNames = map[string]KW{
	"Flying": Flying, "Trample": Trample, "Vigilance": Vigilance, "Haste": Haste, "Flash": Flash, "Reach": Reach,
	"Menace": Menace, "First Strike": FirstStrike, "Double Strike": DoubleStrike, "Lifelink": Lifelink,
	"Deathtouch": Deathtouch, "Defender": Defender, "Indestructible": Indestructible, "Hexproof": Hexproof,
	"Shroud": Shroud, "Fear": Fear, "Intimidate": Intimidate, "Shadow": Shadow, "Skulk": Skulk,
	"Horsemanship": Horsemanship, "Infect": Infect, "Wither": Wither, "Changeling": Changeling, "Devoid": Devoid,
	"Unblockable": Unblockable, "CARDNAME can't be blocked.": Unblockable, "CARDNAME can't attack.": CantAttack,
	"CARDNAME can't block.": CantBlock, "CARDNAME can't attack or block.": CantAttack | CantBlock,
	"CARDNAME attacks each combat if able.": MustAttack, "CARDNAME attacks each turn if able.": MustAttack,
	"CARDNAME attacks this turn if able.":                        MustAttack,
	"CARDNAME doesn't untap during your untap step.":             NoUntap,
	"This card doesn't untap during your untap step.":            NoUntap,
	"CARDNAME doesn't untap during its controller's untap step.": NoUntap,
	"This card doesn't untap during your next untap step.":       SkipUntap,
	"Banding": Banding, "Persist": Persist, "Undying": Undying, "CARDNAME can't be countered.": Uncounterable,
	"This spell can't be countered.": Uncounterable, "CARDNAME can't attack or block alone.": NotAlone,
	"CARDNAME can't attack alone.": LoneAttack, "CARDNAME can't block alone.": LoneBlock,
	"Goaded": Goaded, "Saddled": Saddled, "Phasing": Phasing, "CARDNAME must be blocked if able.": LureOne, "MustBeBlockedBy Creature": LureOne, "All creatures able to block CARDNAME do so.": LureAll,
	"You may choose not to untap CARDNAME during your untap step.": MayStay, "CARDNAME's power and toughness are switched": Swapped,
}

// parseKW turns a keyword's text into a set bit, or reports that it must be kept as text.
func parseKW(s string) (KW, bool) {
	k, ok := kwNames[strings.TrimPrefix(s, "HIDDEN ")]
	return k, ok
}

// Names lists the keywords in a set for display.
func (k KW) Names() (out []string) {
	for _, n := range []string{"Flying", "First Strike", "Double Strike", "Deathtouch", "Defender", "Haste", "Hexproof", "Shroud",
		"Indestructible", "Lifelink", "Menace", "Reach", "Trample", "Vigilance", "Fear", "Intimidate", "Shadow", "Skulk",
		"Horsemanship", "Infect", "Wither", "Unblockable", "Persist", "Undying", "Banding"} {
		if k&kwNames[n] != 0 {
			out = append(out, n)
		}
	}
	if k&Goaded != 0 {
		out = append(out, "Goaded")
	}
	if k&CantAttack != 0 {
		out = append(out, "Can't attack")
	}
	if k&CantBlock != 0 {
		out = append(out, "Can't block")
	}
	return
}

// textKeywords are kept as text and read where they matter.
// onlyAlone is the keyword of a creature that attacks by itself or not at all.
const onlyAlone = "CARDNAME can only attack alone."

func isTextKeyword(s string) bool {
	if s == "Prismatic" { // see convert
		return true
	}
	if s == onlyAlone {
		return true
	}
	_, isLandwalk := landwalk(s)
	_, isProt := protectionFrom(s)
	if c, ok := strings.CutPrefix(s, lifeInstead); ok { // a player's, see forLife
		m, ok := ParseManaCost(c)
		return ok && len(m.Pips) > 0
	}
	return isLandwalk || isProt
}

// landwalk is the filter for the land that makes a creature unblockable.
func landwalk(s string) (string, bool) {
	t, ok := strings.CutPrefix(s, "Landwalk:")
	t, _, _ = strings.Cut(t, ":")
	return t, ok && getFilter(t).err == nil
}

// protection is what "protection from" or "hexproof from" keeps off.
type protection struct {
	hexproof bool // it only stops the other player's targeting
	filter   string
}

func protectionFrom(s string) (p protection, ok bool) {
	f, ok := strings.CutPrefix(s, "Hexproof:")
	if ok {
		p.hexproof = true
	} else if f, ok = strings.CutPrefix(s, "Protection:"); !ok {
		if f, ok = strings.CutPrefix(strings.ToLower(s), "protection from "); !ok {
			return p, false
		}
		switch f {
		case "everything":
			f = "Card"
		case "each color", "all colors":
			f = "nonColorless"
		case "colorless":
			f = "Colorless"
		case "the chosen color":
			f = "ChosenColor"
		case "cardcolors": // those of the card itself
			f = "Card.SharesColorWith Self"
		case "colorsyouctrl":
			f = "Card.SharesColorWith Valid Permanent.YouCtrl"
		case "the chosen player":
			f = "Card.ControlledBy ChosenPlayer"
		default:
			if colorNames[f] == 0 {
				return p, false
			}
		}
	}
	f, _, _ = strings.Cut(f, ":")
	var alts []string
	for _, x := range strings.Split(f, ",") {
		x = strings.TrimSpace(x)
		if colorNames[strings.ToLower(x)] != 0 {
			x = strings.ToLower(x)
		}
		if x == "Spell" || strings.HasPrefix(x, "Spell.") { // whatever is on the stack
			x = strings.Replace(strings.Replace(x, ".", "+", 1), "Spell", "Card.inRealZoneStack", 1)
		}
		if x == "nonColorless" || x == "Colorless" || x == "ChosenColor" || colorNames[x] != 0 {
			x = "Card." + x
		}
		alts = append(alts, x)
	}
	p.filter = strings.Join(alts, ",")
	return p, getFilter(p.filter).err == nil
}

// protected reports whether protection keeps src off a permanent. targeting adds "hexproof from".
func (g *Game) protected(id int, src Ref, targeting bool) bool {
	return g.protectedBy(id, src, targeting, nil)
}

// sheds reports whether protection takes an Aura or Equipment off a permanent,
// which some say that they don't do to certain ones.
func (g *Game) sheds(host, id int) bool {
	return g.protectedBy(host, g.ref(id), false, func(t string) bool {
		f := strings.Split(t, ":")
		if len(f) < 4 {
			return false
		}
		return slices.ContainsFunc(strings.Split(f[3], ","), func(x string) bool {
			kind, who, _ := strings.Cut(x, ".")
			by, yours := strings.CutPrefix(who, "by")
			return (kind == "Card" || g.Chars(id).Is(kind)) &&
				(who == "" || who == "id"+strconv.Itoa(id) || yours && by == strconv.Itoa(g.S.Cards[id].Ctrl))
		})
	})
}

func (g *Game) protectedBy(id int, src Ref, targeting bool, spares func(text string) bool) bool {
	c := g.Chars(id)
	for _, t := range c.Text {
		p, ok := protectionFrom(t)
		if ok && spares != nil && spares(t) {
			continue
		}
		if !ok || p.hexproof && (!targeting || g.ctrlLast(src) == g.S.Cards[id].Ctrl) || src.K != "c" {
			continue
		}
		if g.keepsOff(p, src, &rctx{src: g.ref(id), you: g.S.Cards[id].Ctrl}) {
			return true
		}
	}
	return false
}

// keepsOff reports whether a source is what a protection is from: a kind of card, or a player's.
func (g *Game) keepsOff(p protection, src Ref, rc *rctx) bool {
	fl := getFilter(p.filter)
	return g.refMatches(fl, src, rc) || fl.player(g, g.ctrlLast(src), rc)
}

//go:embed keywords.txt
var keywordText string

// keywordLines is keywords.txt: what each keyword stands for.
var keywordLines = func() map[string][]string {
	m := map[string][]string{}
	name := ""
	for _, l := range strings.Split(keywordText, "\n") {
		if n, ok := strings.CutPrefix(l, "# "); ok {
			name = n
			m[name] = []string{}
		} else if name != "" && l != "" {
			m[name] = append(m[name], l)
		}
	}
	return m
}()

// knownKeyword reports whether filters may ask about a keyword.
func knownKeyword(s string) bool {
	n, _, _ := strings.Cut(s, ":")
	_, a := keywordLines[n]
	_, b := readOnCast[n]
	return a || b || n == "Enchant" || n == "Landwalk" || n == "Backup" || n == "TypeCycling" || n == "Class" || n == "Protection"
}

// hasKeyword looks for a keyword that is not one of the KW bits.
func (g *Game) hasKeyword(c *Chars, k string) bool {
	is := func(s string) bool {
		return s == k || strings.HasPrefix(s, k) && len(s) > len(k) && (s[len(k)] == ':' || s[len(k)] == ' ')
	}
	for _, t := range c.Text {
		if is(t) {
			return true
		}
	}
	for _, e := range c.Extra {
		if e.K == "K" && is(strings.TrimPrefix(e.Def, "kw:")) {
			return true
		}
	}
	return !c.NoAbil && slices.ContainsFunc(g.DB.Get(c.Def).Keywords, is)
}

var orElse = regexp.MustCompile(`\{(\d)\|([^{}]*)\}`)

// expandKeywords writes the abilities that a keyword stands for in the same
// script language the cards use, so the rules code needs no special case.
func (d *CardDef) expandKeywords(l *lines) {
	for i, k := range d.Keywords {
		if _, ok := parseKW(k); !ok && !isTextKeyword(k) {
			d.expandKeyword(l, k, strconv.Itoa(i))
		}
	}
}

func (d *CardDef) expandKeyword(l *lines, k, nth string) {
	const enters = "Event$ Moved | ValidCard$ Card.Self | Destination$ Battlefield | ReplacementResult$ Updated | "
	name, arg, _ := strings.Cut(k, ":")
	args := strings.Split(arg, ":")
	if name == "Equip" { // what the ability is called is only for show
		args = slices.DeleteFunc(args, func(a string) bool { return strings.HasPrefix(a, "Flavor ") })
	}
	at := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch name {
	case "MayEffectFromOpeningHand":
		l.also = append(l.also, args[0])
	case "Bestow":
		d.SVars["Bestow"] = "SP$ Attach | ValidTgts$ Creature"
		l.also = append(l.also, "Bestow")
	case "Mutate":
		d.SVars["Mutate"] = "SP$ Pump | ValidTgts$ Creature.nonHuman+YouOwn | TgtPrompt$ Choose a creature to mutate with"
		l.also = append(l.also, "Mutate")
	}
	if _, ok := readOnCast[name]; ok && name != "Awaken" && name != "Replicate" {
		if _, more := keywordLines[name]; !more {
			return
		}
	}
	if body, ok := keywordLines[name]; ok {
		pre := "Kw" + nth
		if name == "Ward" && at(1) != "" { // for the one cost or the other
			body = append(slices.Clone(body[:1]), "SVar:@Do:DB$ GenericChoice | Defined$ TriggeredActivator | Choices$ @One,@Two")
			for i, n := range []string{"One", "Two"} {
				body = append(body, "SVar:@"+n+":DB$ Counter | Defined$ TriggeredSpellAbility | UnlessCost$ "+args[i]+" | UnlessPayer$ TriggeredActivator | SpellDescription$ "+ternary(i == 0, "Discard a card", "Pay {"+args[i]+"}"))
			}
		}
		for _, line := range body {
			line = orElse.ReplaceAllStringFunc(line, func(m string) string {
				p := orElse.FindStringSubmatch(m)
				n, _ := strconv.Atoi(p[1])
				if a := at(n - 1); a != "" {
					return a
				}
				return p[2]
			})
			for n := 1; n <= 3; n++ {
				line = strings.ReplaceAll(line, "named$"+strconv.Itoa(n), "named"+strings.ReplaceAll(at(n-1), ",", ";"))
				line = strings.ReplaceAll(line, "$"+strconv.Itoa(n), at(n-1))
			}
			line = strings.ReplaceAll(line, "@", pre)
			k, v, _ := strings.Cut(line, ":")
			switch k {
			case "A":
				x := at(3)
				if name != "Equip" {
					x = ""
				}
				if name == "Reconfigure" && at(1) != "" {
					x = "AlternateCost$ " + at(1)
				}
				if x == "" {
					l.abil = append(l.abil, v)
				} else if c, ok := strings.CutPrefix(x, "AlternateCost$ "); ok { // for the one cost or the other
					l.abil = append(l.abil, v, strings.Replace(v, "Cost$ "+args[0]+" ", "Cost$ "+c+" ", 1))
				} else { // it costs less, or can only be done once each turn
					l.abil = append(l.abil, v+" | "+x)
				}
			case "T":
				l.trig = append(l.trig, v)
			case "S":
				l.stat = append(l.stat, v)
			case "R":
				l.repl = append(l.repl, v)
			case "K":
				d.expandKeyword(l, v, nth+"k")
			case "SVar":
				n, v, _ := strings.Cut(v, ":")
				d.SVars[n] = v
			case "X":
				if n, v, ok := strings.Cut(v, ":"); ok {
					d.SVars[n] = v
				} else {
					v = d.svar(n)
				}
				n, _, _ := strings.Cut(v, ":")
				l.also = append(l.also, n)
			}
		}
		if name == "Champion" {
			d.SVars[pre+"Kinds"] = ""
			var alts []string
			for _, t := range strings.Split(args[0], ",") {
				alts = append(alts, t+".Other+YouCtrl")
			}
			d.SVars[pre+"Take"] = strings.Replace(d.SVars[pre+"Take"], pre+"Kinds", strings.Join(alts, ","), 1)
		}
		return
	}
	switch name {
	case "Enchant", "Starting intensity": // read directly by the casting code, and by Count$Intensity
	case "Assist", "DeckLimit", "CARDNAME can be your commander.", "You can't enter this dungeon unless you \"venture into Undercity.\"":
		// Nothing to do: the other player would not help, and the rest is about decks.
	case "Dungeon":
		l.also = append(l.also, strings.Split(arg, ",")...)
	case "Sunburst":
		if len(d.Types) == 0 { // given by another card, to it is not known what
			d.expandKeyword(l, "etbCounter:P1P1:Count$Converge:IsPresent$ Creature.Self", nth+"s")
			d.expandKeyword(l, "etbCounter:CHARGE:Count$Converge:IsPresent$ Card.Self+nonCreature", nth+"t")
			return
		}
		d.expandKeyword(l, "etbCounter:"+ternary(slices.Contains(d.Types, "Creature"), "P1P1", "CHARGE")+":Count$Converge", nth+"s")
	case "TypeCycling":
		if len(args) < 2 {
			d.bad("keyword %s", name)
			return
		}
		ct := args[0]
		if ct == "Basic" {
			ct = "Land.Basic"
		} else if ct == "Affinity" {
			ct = "Card.withAffinity"
		}
		l.abil = append(l.abil, "AB$ ChangeZone | Cost$ "+args[1]+" Discard<1/CARDNAME> | ActivationZone$ Hand | Origin$ Library | Destination$ Hand | ChangeType$ "+ct+" | ChangeNum$ 1 | Cycling$ True | SpellDescription$ "+ternary(args[0] == "Basic", "Basic land", args[0])+"cycling")
	case "Haunt": // Haunt:TrigDrain
		if !d.IsPermanent() { // the spell does it, and haunts as it has resolved
			l.abil = append(l.abil, strings.Replace(d.SVars[args[0]], "DB$", "SP$", 1))
			l.trig = append(l.trig, "Mode$ ChangesZone | Origin$ Stack | Destination$ Graveyard | ValidCard$ Card.Self | Why$ resolve | TriggerZones$ Graveyard | Execute$ KwHaunt | TriggerDescription$ When this spell card is put into a graveyard after resolving, exile it haunting target creature.")
		} else {
			l.trig = append(l.trig, "Mode$ ChangesZone | Origin$ Any | Destination$ Battlefield | ValidCard$ Card.Self | Execute$ "+args[0]+" | TriggerDescription$ When CARDNAME enters",
				"Mode$ ChangesZone | Origin$ Battlefield | Destination$ Graveyard | ValidCard$ Card.Self | Execute$ KwHaunt | TriggerDescription$ When CARDNAME dies, exile it haunting target creature.")
		}
		d.SVars["KwHaunt"] = "DB$ Haunt | ValidTgts$ Creature | SpellDescription$ Exile CARDNAME haunting target creature."
		l.trig = append(l.trig, "Mode$ ChangesZone | Origin$ Battlefield | Destination$ Graveyard | ValidCard$ Creature.IsImprinted | TriggerZones$ Exile | Execute$ "+args[0]+" | TriggerDescription$ When the creature CARDNAME haunts dies")
	case "Epic": // see resolveSpell
		for _, a := range l.abil {
			if r, ok := strings.CutPrefix(a, "SP$"); ok {
				d.SVars["KwEpicCopy"] = "DB$" + r
			}
		}
		l.also = append(l.also, "KwEpic")
		d.SVars["KwEpic"] = "DB$ Effect | Triggers$ KwEpicUpkeep | StaticAbilities$ KwEpicCast | Duration$ Permanent"
		d.SVars["KwEpicCast"] = "Mode$ CantBeCast | ValidCard$ Card | Caster$ You | Description$ You can't cast spells."
		d.SVars["KwEpicUpkeep"] = "Mode$ Phase | Phase$ Upkeep | ValidPlayer$ You | Execute$ KwEpicCopy | TriggerDescription$ At the beginning of each of your upkeeps, copy CARDNAME except for its epic ability."
	case "Chapter": // Chapter:3:DBOne,DBTwo,DBThree
		d.SVars["KwLore"] = "DB$ PutCounter | Defined$ Self | CounterType$ LORE | CounterNum$ 1"
		saga := func(f, with string) string {
			return strings.Replace(enters, "Card.Self", "Card.Self+"+f+"Read ahead", 1) + "ReplaceWith$ " + with + " | Description$ Saga"
		}
		l.repl = append(l.repl, saga("without", "KwLoreEnters"), saga("with", "KwLoreAsk"))
		d.SVars["KwLoreEnters"] = "DB$ PutCounter | Defined$ Self | CounterType$ LORE | CounterNum$ 1 | ETB$ True"
		d.SVars["KwLoreAsk"] = "DB$ ChooseNumber | Min$ 1 | Max$ " + args[0] + " | ListTitle$ start on which chapter? | SubAbility$ KwLoreAhead"
		d.SVars["KwLoreAhead"] = "DB$ PutCounter | Defined$ Self | CounterType$ LORE | CounterNum$ Count$ChosenNumber | ETB$ True"
		l.trig = append(l.trig, "Mode$ Phase | Phase$ Main1 | ValidPlayer$ You | TriggerZones$ Battlefield | Static$ True | Execute$ KwLore | TriggerDescription$ Lore counter")
		for i, body := range strings.Split(at(1), ",") {
			n := strconv.Itoa(i + 1)
			l.trig = append(l.trig, "Mode$ CounterAdded | ValidCard$ Card.Self | CounterType$ LORE | TriggerZones$ Battlefield | Reaches$ "+n+
				" | Chapter$ True | Execute$ "+strings.TrimSpace(body)+" | TriggerDescription$ Chapter "+n)
		}
	case "etbCounter":
		// etbCounter:kind:amount[:condition params[:description]]
		if ks, ok := strings.CutPrefix(args[0], "EACH "); ok { // one of each
			for i, k := range names(ks) {
				d.expandKeyword(l, "etbCounter:"+k+":"+at(1), nth+"e"+strconv.Itoa(i))
			}
			return
		}
		n := "Kw" + nth + "Etb"
		d.SVars[n] = "DB$ PutCounter | Defined$ Self | CounterType$ " + args[0] + " | CounterNum$ " + at(1) + " | ETB$ True"
		cond := at(2)
		if cond != "" && cond != "no Condition" {
			cond = " | " + cond
		} else {
			cond = ""
		}
		l.repl = append(l.repl, enters+"ReplaceWith$ "+n+cond)
	case "ETBReplacement":
		// ETBReplacement:layer:body[:Optional[:zones[:valid]]]
		r := "Event$ Moved | Destination$ Battlefield | ReplacementResult$ Updated | ReplaceWith$ " + at(1)
		if args[0] == "Copy" {
			r += " | Layer$ Copy"
		}
		if at(2) == "Optional" {
			r += " | Optional$ True"
		} else if at(2) != "" && at(2) != "Mandatory" {
			d.bad("keyword ETBReplacement form")
		}
		if z := at(3); z != "" {
			r += " | ActiveZones$ " + z
		}
		l.repl = append(l.repl, r+" | ValidCard$ "+ternary(at(4) == "", "Card.Self", at(4)))
	case "Backup": // Backup:n:the SVar that says what the creature gains
		get := parseParams("DB$ Animate | " + strings.TrimPrefix(d.svar(at(1)), "DB$ Pump | "))
		var ps []string
		for _, k := range sortedKeys(get) {
			if k == "KW" {
				ps = append(ps, "Keywords$ "+get[k])
			} else if k != "DB" && k != "Defined" && k != "ConditionDefined" && k != "ConditionPresent" {
				ps = append(ps, k+"$ "+get[k])
			}
		}
		d.SVars["KwBackupGain"] = "DB$ Animate | ConditionDefined$ Targeted | ConditionPresent$ Card.Other | Defined$ Targeted | " + strings.Join(ps, " | ")
		d.SVars["KwBackup"] = "DB$ PutCounter | ValidTgts$ Creature | CounterType$ P1P1 | CounterNum$ " + args[0] + " | SubAbility$ KwBackupGain"
		l.trig = append(l.trig, "Mode$ ChangesZone | Destination$ Battlefield | ValidCard$ Card.Self | Execute$ KwBackup | TriggerDescription$ Backup")
	case "Class": // Class:level:cost:params of the static ability it adds
		n, _ := strconv.Atoi(args[0])
		l.abil = append(l.abil, "AB$ ClassLevelUp | Cost$ "+at(1)+" | SorcerySpeed$ True | CheckSVar$ Count$ClassLevel | SVarCompare$ EQ"+strconv.Itoa(n-1)+" | SpellDescription$ Level "+args[0])
		l.stat = append(l.stat, "Mode$ Continuous | Affected$ Card.Self | CheckSVar$ Count$ClassLevel | SVarCompare$ GE"+args[0]+" | "+strings.Join(args[2:], ":"))
	default:
		d.bad("keyword %s", name)
	}
}

// kwArg returns the argument of a printed keyword such as "Kicker:2 R".
func (d *CardDef) kwArg(name string) (string, bool) {
	for _, k := range d.Keywords {
		if n, a, _ := strings.Cut(k, ":"); n == name {
			return a, true
		}
	}
	return "", false
}
