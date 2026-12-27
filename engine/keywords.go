package engine

import (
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
	"Persist": Persist, "Undying": Undying, "CARDNAME can't be countered.": Uncounterable,
	"This spell can't be countered.": Uncounterable, "CARDNAME can't attack or block alone.": NotAlone,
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
		"Horsemanship", "Infect", "Wither", "Unblockable", "Persist", "Undying"} {
		if k&kwNames[n] != 0 {
			out = append(out, n)
		}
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
func isTextKeyword(s string) bool {
	_, isLandwalk := landwalk(s)
	_, isProt := protectionFrom(s)
	return isLandwalk || isProt
}

func landwalk(s string) (string, bool) {
	if t, ok := strings.CutPrefix(s, "Landwalk:"); ok {
		switch t {
		case "Plains", "Island", "Swamp", "Mountain", "Forest":
			return t, true
		}
	}
	return "", false
}

func protectionFrom(s string) (uint8, bool) {
	c, ok := strings.CutPrefix(strings.ToLower(s), "protection from ")
	if !ok {
		return 0, false
	}
	b, ok := colorNames[c]
	return b, ok
}

// knownKeyword lists keywords that expandKeywords handles and that filters may ask about.
func knownKeyword(s string) bool {
	switch s {
	case "Exalted", "Prowess", "Cycling", "Flashback", "Kicker", "Equip", "Ward", "Unearth":
		return true
	}
	return false
}

// hasKeyword looks for a keyword that is not one of the KW bits.
func (g *Game) hasKeyword(c *Chars, k string) bool {
	is := func(s string) bool { return s == k || strings.HasPrefix(s, k+":") }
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

// expandKeywords writes the abilities that a keyword stands for in the same
// script language the cards use, so the rules code needs no special case.
func (d *CardDef) expandKeywords(l *lines) {
	sv := func(prefix, body string) string {
		n := prefix + strconv.Itoa(len(d.SVars))
		d.SVars[n] = body
		return n
	}
	abil := func(s string) { l.abil = append(l.abil, s) }
	trig := func(s string) { l.trig = append(l.trig, s) }
	stat := func(s string) { l.stat = append(l.stat, s) }
	repl := func(s string) { l.repl = append(l.repl, s) }
	const enters = "Event$ Moved | ValidCard$ Card.Self | Destination$ Battlefield | ReplacementResult$ Updated | "
	for _, k := range d.Keywords {
		name, arg, _ := strings.Cut(k, ":")
		if _, ok := parseKW(k); ok || isTextKeyword(k) {
			continue
		}
		args := strings.Split(arg, ":")
		arg1 := args[0]
		at := func(i int) string {
			if i < len(args) {
				return args[i]
			}
			return ""
		}
		switch name {
		case "Enchant", "Kicker", "Flashback":
			// read directly by the casting code
		case "Ward":
			x := sv("KwWard", "DB$ Counter | Defined$ TriggeredSpellAbility | UnlessCost$ "+arg1+" | UnlessPayer$ TriggeredActivator")
			trig("Mode$ BecomesTarget | ValidTarget$ Card.Self | ValidSource$ Card.OppCtrl | TriggerZones$ Battlefield | Execute$ " + x + " | TriggerDescription$ Ward")
		case "Prowess":
			x := sv("KwProwess", "DB$ Pump | Defined$ Self | NumAtt$ +1 | NumDef$ +1")
			trig("Mode$ SpellCast | ValidCard$ Card.nonCreature | ValidActivatingPlayer$ You | TriggerZones$ Battlefield | Execute$ " + x + " | TriggerDescription$ Prowess")
		case "Exalted":
			x := sv("KwExalted", "DB$ Pump | Defined$ TriggeredAttacker | NumAtt$ +1 | NumDef$ +1")
			trig("Mode$ Attacks | ValidCard$ Creature.YouCtrl | Alone$ True | TriggerZones$ Battlefield | Execute$ " + x + " | TriggerDescription$ Exalted")
		case "Battle cry":
			x := sv("KwBattleCry", "DB$ PumpAll | ValidCards$ Creature.attacking+Other | NumAtt$ +1")
			trig("Mode$ Attacks | ValidCard$ Card.Self | Execute$ " + x + " | TriggerDescription$ Battle cry")
		case "Annihilator":
			x := sv("KwAnnihilator", "DB$ Sacrifice | Defined$ TriggeredDefendingPlayer | SacValid$ Permanent | Amount$ "+arg1)
			trig("Mode$ Attacks | ValidCard$ Card.Self | Execute$ " + x + " | TriggerDescription$ Annihilator")
		case "Afterlife":
			x := sv("KwAfterlife", "DB$ Token | TokenAmount$ "+arg1+" | TokenScript$ wb_1_1_spirit_flying")
			trig("Mode$ ChangesZone | Origin$ Battlefield | Destination$ Graveyard | ValidCard$ Card.Self | Execute$ " + x + " | TriggerDescription$ Afterlife")
		case "Flanking":
			x := sv("KwFlanking", "DB$ Pump | Defined$ TriggeredBlocker | NumAtt$ -1 | NumDef$ -1")
			trig("Mode$ AttackerBlockedByCreature | ValidCard$ Card.Self | ValidBlocker$ Creature.!hasKeywordFlanking | Execute$ " + x + " | TriggerDescription$ Flanking")
		case "Affinity":
			d.SVars["KwAffinity"] = "Count$Valid " + strings.SplitN(arg1, ".", 2)[0] + ".YouCtrl"
			stat("Mode$ ReduceCost | ValidCard$ Card.Self | Type$ Spell | Amount$ KwAffinity | EffectZone$ All")
		case "Unearth":
			d.SVars["KwUnearthPump"] = "DB$ Pump | Defined$ Remembered | KW$ Haste | Duration$ Permanent | SubAbility$ KwUnearthEnd"
			d.SVars["KwUnearthEnd"] = "DB$ DelayedTrigger | Mode$ Phase | Phase$ End of Turn | RememberObjects$ Remembered | Execute$ KwUnearthExile | SubAbility$ KwUnearthClean"
			d.SVars["KwUnearthClean"] = "DB$ Cleanup | ClearRemembered$ True"
			d.SVars["KwUnearthExile"] = "DB$ ChangeZone | Defined$ DelayTriggerRemembered | Origin$ Battlefield | Destination$ Exile"
			abil("AB$ ChangeZone | Cost$ " + arg1 + " | ActivationZone$ Graveyard | SorcerySpeed$ True | Defined$ Self | Origin$ Graveyard | Destination$ Battlefield | RememberChanged$ True | SubAbility$ KwUnearthPump | SpellDescription$ Unearth")
		case "Bushido":
			x := sv("KwBushido", "DB$ Pump | Defined$ Self | NumAtt$ +"+arg1+" | NumDef$ +"+arg1)
			trig("Mode$ Blocks | ValidCard$ Card.Self | Execute$ " + x + " | TriggerDescription$ Bushido")
			trig("Mode$ AttackerBlocked | ValidCard$ Card.Self | Execute$ " + x + " | TriggerDescription$ Bushido")
		case "Equip":
			abil("AB$ Attach | Cost$ " + arg1 + " | ValidTgts$ Creature.YouCtrl | SorcerySpeed$ True | SpellDescription$ Equip")
		case "Cycling":
			abil("AB$ Draw | Cost$ " + arg1 + " Discard<1/CARDNAME> | ActivationZone$ Hand | Cycling$ True | SpellDescription$ Cycling")
		case "TypeCycling":
			if len(args) > 1 {
				ct := args[0]
				if ct == "Basic" {
					ct = "Land.Basic"
				}
				abil("AB$ ChangeZone | Cost$ " + args[1] + " Discard<1/CARDNAME> | ActivationZone$ Hand | Origin$ Library | Destination$ Hand | ChangeType$ " + ct + " | ChangeNum$ 1 | Cycling$ True | SpellDescription$ " + ct + "cycling")
			}
		case "Crew":
			abil("AB$ Animate | Cost$ Crew<" + arg1 + "/Creature.Other> | Defined$ Self | Types$ Creature | SpellDescription$ Crew " + arg1)
		case "Chapter": // Chapter:3:DBOne,DBTwo,DBThree
			d.SVars["KwLore"] = "DB$ PutCounter | Defined$ Self | CounterType$ LORE | CounterNum$ 1"
			repl(enters + "ReplaceWith$ KwLoreEnters | Description$ Saga")
			d.SVars["KwLoreEnters"] = "DB$ PutCounter | Defined$ Self | CounterType$ LORE | CounterNum$ 1 | ETB$ True"
			trig("Mode$ Phase | Phase$ Main1 | ValidPlayer$ You | TriggerZones$ Battlefield | Static$ True | Execute$ KwLore | TriggerDescription$ Lore counter")
			for i, body := range strings.Split(at(1), ",") {
				trig("Mode$ CounterAdded | ValidCard$ Card.Self | CounterType$ LORE | TriggerZones$ Battlefield | Reaches$ " + strconv.Itoa(i+1) + " | Execute$ " + strings.TrimSpace(body) + " | TriggerDescription$ Chapter " + strconv.Itoa(i+1))
			}
		case "etbCounter":
			// etbCounter:kind:amount[:condition params[:description]]
			x := sv("KwEtb", "DB$ PutCounter | Defined$ Self | CounterType$ "+arg1+" | CounterNum$ "+at(1)+" | ETB$ True")
			cond := at(2)
			if cond != "" && cond != "no Condition" {
				cond = " | " + cond
			} else {
				cond = ""
			}
			repl(enters + "ReplaceWith$ " + x + cond)
		case "ETBReplacement":
			// ETBReplacement:layer:body[:Optional[:...]]
			r := enters + "ReplaceWith$ " + at(1)
			if arg1 == "Copy" {
				r += " | Layer$ Copy"
			}
			if at(2) == "Optional" {
				r += " | Optional$ True"
			} else if at(2) != "" && at(2) != "Mandatory" || at(3) != "" {
				d.bad("keyword ETBReplacement form")
			}
			repl(r)
		case "Prevent all combat damage that would be dealt to and dealt by CARDNAME.":
			repl("Event$ DamageDone | Prevent$ True | IsCombat$ True | ValidTarget$ Card.Self | ActiveZones$ Battlefield")
			repl("Event$ DamageDone | Prevent$ True | IsCombat$ True | ValidSource$ Card.Self | ActiveZones$ Battlefield")
		case "Prevent all damage that would be dealt to CARDNAME.":
			repl("Event$ DamageDone | Prevent$ True | ValidTarget$ Card.Self | ActiveZones$ Battlefield")
		default:
			d.bad("keyword %s", name)
		}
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
