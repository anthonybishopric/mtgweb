package engine

import (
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
	"This spell can't be countered.": Uncounterable,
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

// expandKeywords writes the abilities that a keyword stands for in the same
// script language the cards use, so the rules code needs no special case.
func (d *CardDef) expandKeywords() (abil, trig, stat []string) {
	sv := func(prefix, body string) string {
		n := prefix + strconv.Itoa(len(d.SVars))
		d.SVars[n] = body
		return n
	}
	for _, k := range d.Keywords {
		name, arg, _ := strings.Cut(k, ":")
		if _, ok := parseKW(k); ok || isTextKeyword(k) {
			continue
		}
		arg1, _, _ := strings.Cut(arg, ":")
		switch name {
		case "Enchant", "Kicker", "Flashback":
			// read directly by the casting code
		case "Ward":
			sv0 := "WardCounter"
			d.SVars[sv0] = "DB$ Counter | Defined$ TriggeredSpell | UnlessCost$ " + arg1 + " | UnlessPayer$ TriggeredActivator"
			d.parseAbility("V:"+sv0, d.SVars[sv0], 0)
		case "Prowess":
			x := sv("KwProwess", "DB$ Pump | Defined$ Self | NumAtt$ +1 | NumDef$ +1")
			trig = append(trig, "Mode$ SpellCast | ValidCard$ Card.nonCreature | ValidActivatingPlayer$ You | TriggerZones$ Battlefield | Execute$ "+x+" | TriggerDescription$ Prowess")
		case "Exalted":
			x := sv("KwExalted", "DB$ Pump | Defined$ TriggeredAttacker | NumAtt$ +1 | NumDef$ +1")
			trig = append(trig, "Mode$ Attacks | ValidCard$ Creature.YouCtrl | Alone$ True | TriggerZones$ Battlefield | Execute$ "+x+" | TriggerDescription$ Exalted")
		case "Affinity":
			d.SVars["KwAffinity"] = "Count$Valid " + strings.SplitN(arg1, ".", 2)[0] + ".YouCtrl"
			stat = append(stat, "Mode$ ReduceCost | ValidCard$ Card.Self | Type$ Spell | Amount$ KwAffinity | EffectZone$ All")
		case "Unearth":
			d.SVars["KwUnearthPump"] = "DB$ Pump | Defined$ Remembered | KW$ Haste | Duration$ Permanent | SubAbility$ KwUnearthEnd"
			d.SVars["KwUnearthEnd"] = "DB$ DelayedTrigger | Mode$ Phase | Phase$ End of Turn | RememberObjects$ Remembered | Execute$ KwUnearthExile"
			d.SVars["KwUnearthExile"] = "DB$ ChangeZone | Defined$ Remembered | Origin$ Battlefield | Destination$ Exile"
			abil = append(abil, "AB$ ChangeZone | Cost$ "+arg1+" | ActivationZone$ Graveyard | SorcerySpeed$ True | Defined$ Self | Origin$ Graveyard | Destination$ Battlefield | RememberChanged$ True | SubAbility$ KwUnearthPump | SpellDescription$ Unearth")
		case "Bushido":
			x := sv("KwBushido", "DB$ Pump | Defined$ Self | NumAtt$ +"+arg1+" | NumDef$ +"+arg1)
			trig = append(trig, "Mode$ Blocks | ValidCard$ Card.Self | Execute$ "+x+" | TriggerDescription$ Bushido",
				"Mode$ AttackerBlocked | ValidCard$ Card.Self | Execute$ "+x+" | TriggerDescription$ Bushido")
		case "Equip":
			abil = append(abil, "AB$ Attach | Cost$ "+arg1+" | ValidTgts$ Creature.YouCtrl | SorcerySpeed$ True | SpellDescription$ Equip")
		case "Cycling":
			abil = append(abil, "AB$ Draw | Cost$ "+arg1+" Discard<1/CARDNAME> | ActivationZone$ Hand | SpellDescription$ Cycling")
		case "TypeCycling":
			f := strings.SplitN(arg, ":", 2)
			if len(f) == 2 {
				ct := f[0]
				if ct == "Basic" {
					ct = "Land.Basic"
				}
				abil = append(abil, "AB$ ChangeZone | Cost$ "+strings.SplitN(f[1], ":", 2)[0]+" Discard<1/CARDNAME> | ActivationZone$ Hand | Origin$ Library | Destination$ Hand | ChangeType$ "+ct+" | ChangeNum$ 1 | SpellDescription$ "+ct+"cycling")
			}
		case "etbCounter":
			f := strings.Split(arg, ":")
			if len(f) > 2 && f[2] != "" && f[2] != "no Condition" {
				d.bad("conditional etbCounter")
			}
		default:
			d.bad("keyword %s", name)
		}
	}
	return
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
