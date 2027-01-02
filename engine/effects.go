package engine

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type effect struct {
	spec spec // the parameters it understands, besides the common ones
	run  func(g *Game, rc *rctx, a *Ability)
}

// effects implements Forge's ability types, which are in the files effects_*.go by
// what they are about. A card that uses a type or a
// parameter that is not declared here is rejected by Validate.
var effects = map[string]effect{}

func api(name, params string, run func(g *Game, rc *rctx, a *Ability)) {
	effects[name] = effect{parseSpec(params), run}
}

// cloneWith copies an ability with some parameters changed, for effects that are
// defined in terms of another.
func (a *Ability) cloneWith(kv ...string) *Ability {
	b := *a
	b.P = Params{}
	for k, v := range a.P {
		b.P[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		if kv[i+1] == "" {
			delete(b.P, kv[i])
		} else {
			b.P[kv[i]] = kv[i+1]
		}
	}
	return &b
}

// optional asks a player whether to do something, if it is optional.
func (g *Game) optional(rc *rctx, a *Ability, p int) bool {
	return !a.P.has("Optional") || g.yes(p, "may", g.name(rc.src.I)+": "+optionText(g, rc, a)+"?", rc.src, false)
}

const copyParams = ` NewName:text AddTypes:types AddKeywords,PumpKeywords:kw SetPower,SetToughness:num NonLegendary SetColor,AddColors:colors SetCreatureTypes:types

	AddTriggers:trigs AddAbilities:subs AddStaticAbilities:stats AddReplacementEffects:repls AddSVars:text ChoiceTitle:text `

func (g *Game) valids(rc *rctx, a *Ability, f string) []int {
	z := strings.Split(a.P.or("ZoneOf", "Battlefield"), ",")
	var ids []int
	for _, x := range z {
		ids = append(ids, g.matching(rc, f, zoneNames[x])...)
	}
	return ids
}

// hue is the color that has been chosen, which a lasting effect keeps to when
// its source forgets it or another is chosen.
func (g *Game) hue(rc *rctx) uint8 {
	if rc.it != nil && rc.it.Eff != 0 && rc.it.Hue != 0 {
		return rc.it.Hue
	}
	return g.notes(rc.src).Color
}

func (g *Game) imprint(rc *rctx, rs ...Ref) {
	g.imprints(rc, func(m []Ref) []Ref { return append(slices.Clone(m), rs...) })
}

// imprints changes what the running ability has imprinted: for a lasting effect
// what it was set up with, as long as there is any of that.
func (g *Game) imprints(rc *rctx, f func([]Ref) []Ref) {
	if rc.it == nil || rc.it.Eff == 0 || len(rc.it.Imp) == 0 {
		n := g.note(rc.src)
		n.Imp = f(n.Imp)
		return
	}
	rc.it.Imp = f(rc.it.Imp)
	for i := range g.S.Lasting {
		if g.S.Lasting[i].ID == rc.it.Eff {
			g.S.Lasting[i].Item.Imp = rc.it.Imp
		}
	}
}

var colorList = []string{"white", "blue", "black", "red", "green"}

// commonTypes can be named even if none of the player's cards has them.
var commonTypes = strings.Fields(`Angel Beast Bird Cat Cleric Demon Dinosaur Dragon Druid Elemental Elf Faerie Giant Goblin Human Insect Knight Merfolk Ninja Pirate

	Rogue Samurai Shaman Skeleton Soldier Spider Spirit Vampire Warrior Werewolf Wizard Wolf Zombie`)

// sacrificeable keeps what an effect can have a player sacrifice.
func (g *Game) sacrificeable(ids []int, p int) []int { return g.givable(ids, p, false) }

// turns tells whether a card has two faces it can turn between.
func (d *CardDef) turns() bool { return d.AltMode == "DoubleFaced" || d.AltMode == "Modal" }

// fromHandIfYouLike finds in a card's text that picking cards from a hand is up to the player.
var fromHandIfYouLike = regexp.MustCompile(`(?i)you may (exile|choose) an? [^.]*card|any number of cards from your hand|choose up to`)

// saysMay reports whether a text lets a player take fewer cards from a hand than there
// are, which a script leaves out. A trigger that asks whether to use it has asked already.
func (g *Game) saysMay(rc *rctx, a *Ability) bool {
	text := a.P["SpellDescription"]
	if it := rc.it; it != nil && it.TKey != "" {
		if t := g.DB.Get(it.Def).trigger(it.TKey); t != nil && !t.P.has("OptionalDecider") {
			text += t.P["TriggerDescription"]
		}
	} else if it != nil && len(it.Parts) > 0 {
		if r := g.DB.Get(it.Def).Ability(it.Parts[0].Key); r != nil {
			text += r.P["SpellDescription"]
		}
	}
	return fromHandIfYouLike.MatchString(text)
}

// shorthand rewrites the parameters of effects that stand for a longer line, as
// the script is parsed.
var shorthand = map[string]func(d *CardDef, p Params){
	"RepeatEach": func(_ *CardDef, p Params) {
		if p["RepeatTargeted"] == "True" {
			p["RepeatTargeted"] = "Targeted"
		}
	},
	"LoseLife":  func(_ *CardDef, p Params) { delete(p, "NumCards") },
	"Sacrifice": func(_ *CardDef, p Params) { delete(p, "OrString") },
	"ExchangeControl": func(d *CardDef, p Params) {
		if p["TargetsWithRelatedProperty"] == "LECMC" { // than that of the other target
			delete(p, "TargetsWithRelatedProperty")
			p["ValidTgts"], d.SVars["CMCOfTheOther"] = p["ValidTgts"]+"+cmcLECMCOfTheOther", "ParentTarget$CardManaCost"
		}
	},
	"Tap": func(_ *CardDef, p Params) {
		if p.has("TargetingPlayerControls") && !strings.Contains(p["ValidTgts"], ".") {
			p["ValidTgts"] += ".OppCtrl"
		}
	},
	"DelayedTrigger": func(_ *CardDef, p Params) { delete(p, "Stackable") },
	"Debuff": func(_ *CardDef, p Params) {
		if strings.HasPrefix(p["Keywords"], "Landwalk:") {
			p["LoseWalk"] = p["Keywords"]
			delete(p, "Keywords")
		}
	},
	"Earthbend": func(_ *CardDef, p Params) {
		p["ValidTgts"], p["TgtPrompt"] = "Land.YouCtrl", "Choose a land you control"
	},
	"PutCounter": func(d *CardDef, p Params) {
		if p.has("EachFromSource") || p.has("EachExistingCounter") {
			delete(p, "CounterType")
		}
		if n, ok := p["Support"]; ok {
			delete(p, "Support")
			p["ValidTgts"] = ternary(d.IsPermanent(), "Creature.Other", "Creature")
			p["TargetMin"], p["TargetMax"], p["CounterType"], p["CounterNum"] = "0", n, "P1P1", "1"
		}
		if !p.has("EachExistingCounter") && p["CounterType"] == "" && p["CounterTypes"] == "" && !p.has("SharedKeywords") && !p.has("EachFromSource") && !p.has("Monstrosity") {
			p["CounterType"] = "P1P1"
		}
	},
	"AddPhase": func(d *CardDef, p Params) { // what its trigger does is written here rather than there
		n, ok := p["ExtraPhaseDelayedTrigger"]
		if do := p["ExtraPhaseDelayedTriggerExecute"]; ok && do != "" && !strings.Contains(d.SVars[n], "Execute$") {
			d.SVars[n] += " | Execute$ " + do
		}
	},
	"ChooseType": func(_ *CardDef, p Params) { p["Type"] = strings.ReplaceAll(p["Type"], " ", "_") },
	"StoreSVar": func(d *CardDef, p Params) {
		x := p["Expression"]
		switch p["Type"] {
		case "Number":
			p["VarIs"] = x
		case "Count":
			p["VarIs"] = "Count$" + x
		case "CountSVar", "Calculate":
			n, op, ok := strings.Cut(x, "/")
			if body, has := d.SVars[n]; has && ok && !strings.HasPrefix(body, "Number$") && !strings.Contains(body, "/") && strings.Contains(body, "$") {
				p["VarIs"] = body + "/" + op
			} else if ok {
				p["VarIs"] = "SVar$" + x
			} else {
				p["VarIs"] = x
			}
		case "Targeted", "Remembered", "Triggered", "Sacrificed", "Paid":
			p["VarIs"] = p["Type"] + "$" + x
		default:
			p["VarIs"] = "unknown " + p["Type"]
		}
		delete(p, "Expression")
		delete(p, "Type")
	},
}

// implicit are the tokens that effects make without naming them.
var implicit = map[string][]string{
	"Investigate": {"c_a_clue_draw"}, "Amass": {"b_0_0_zombie_army", "b_0_0_orc_army", "b_0_0_sliver_army", "b_0_0_goblin_army", "b_0_0_army"},
	"Recruit": {"w_1_1_human_soldier"}, "Endure": {"w_x_x_spirit"}, "Empower": {"u_empower_jace"}, "Incubate": {"incubator_c_0_0_a_phyrexian"},
	"TakeInitiative": {"undercity"}, "Venture": append([]string{"undercity"}, dungeons...),
}

func title(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// votesFor is what the number of votes for a player or card is kept as.
func votesFor(r Ref) string { return "VotesFor " + r.K + strconv.Itoa(r.I) }

// landTypes are the types that only lands have.
var landTypes = strings.Fields("Plains Island Swamp Mountain Forest Cave Cloud Desert Gate Lair Locus Mine Planet Power-Plant Sphere Tower Town Urza's")

func landType(t string) bool { return slices.Contains(landTypes, t) }
