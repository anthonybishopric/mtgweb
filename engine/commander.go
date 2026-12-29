package engine

import (
	"regexp"
	"slices"
	"strings"
)

// Commander games: each player's commanders start in the command zone and are
// cast from there for {2} more every time, and 21 combat damage from one of
// them loses the game. A game has commanders if its seats name any.

// Lead names a card that a player's deck is led by.
type Lead struct {
	Name  string `json:"name"`
	Color uint8  `json:"color,omitempty"` // chosen before the game, for a card such as The Prismatic Piper
}

// Commander is what a game remembers about one.
type Commander struct {
	ID    int             `json:"c"` // its card, or -1 if the viewer may not know which that is
	Color uint8           `json:"color,omitempty"`
	Casts int             `json:"casts,omitempty"` // how often it was cast from the command zone
	Dmg   [MaxPlayers]int `json:"dmg"`             // the combat damage it has dealt to each player
	Asked int             `json:"asked,omitempty"` // the object of it, plus one, whose owner has chosen to leave it where it is
}

// lethalCommander is how much combat damage from one commander loses the game.
const lethalCommander = 21

// commander finds what is remembered about a card, if it is a commander.
func (g *Game) commander(id int) *Commander {
	for i := range g.S.Commanders {
		if c := &g.S.Commanders[i]; c.ID == id && id >= 0 {
			return c
		}
	}
	return nil
}

// led is how often a card was cast as a commander from the command zone.
func (g *Game) led(r Ref) int {
	if c := g.commander(r.I); c != nil && r.K == "c" {
		return c.Casts
	}
	return 0
}

// tax is what casting a card costs on top for having been cast from the command
// zone before.
func (g *Game) tax(id int) int {
	if c := g.commander(id); c != nil && g.S.Cards[id].Zone == CommandZone {
		return 2 * c.Casts
	}
	return 0
}

// lead puts a player's commanders into the command zone before the game.
func (g *Game) lead(p int, leads []Lead) {
	s := g.S
	pl := &s.Players[p]
	if len(leads) > 0 {
		pl.Identity = 0
	}
	for _, l := range leads {
		id := len(s.Cards)
		s.Cards = append(s.Cards, Card{ID: id, Def: l.Name, Owner: p, Ctrl: p, Base: p, Zone: CommandZone})
		s.Commanders = append(s.Commanders, Commander{ID: id, Color: l.Color})
		pl.Command = append(pl.Command, id)
		pl.Identity |= g.DB.Get(l.Name).Identity() | l.Color
		g.recolor(id)
	}
}

// recolor gives a commander the colour chosen for it, which it has everywhere.
func (g *Game) recolor(id int) {
	if c := g.commander(id); c != nil && c.Color != 0 {
		g.S.Cards[id].Notes = &Notes{Color: c.Color}
	}
}

// toCommand asks a commander's owner whether it goes to the command zone.
func (g *Game) toCommand(id int, why, where string) bool {
	return g.yes(g.S.Cards[id].Owner, why, "Put "+g.DB.Get(g.S.Cards[id].Def).Name+" into the command zone "+where+"?", g.ref(id), false)
}

// recall is the state-based action for commanders in graveyards and exile. An
// owner is asked once for each time a commander gets there.
func (g *Game) recall() (did bool) {
	for i := range g.S.Commanders {
		m := &g.S.Commanders[i]
		if m.ID < 0 {
			continue
		}
		c := &g.S.Cards[m.ID]
		if c.Zone != Graveyard && c.Zone != Exile || m.Asked == c.Z+1 {
			continue
		}
		m.Asked = c.Z + 1
		if g.toCommand(m.ID, "commander", "instead of leaving it in "+ternary(c.Zone == Exile, "exile", "the graveyard")) {
			g.put(m.ID, CommandZone, false)
			did = true
		}
	}
	return
}

// felled names the commander that has dealt a player enough damage to win.
func (g *Game) felled(p int) string {
	for _, m := range g.S.Commanders {
		if m.Dmg[p] >= lethalCommander {
			return ternary(m.ID < 0, "a commander", g.DB.Get(g.S.Cards[max(m.ID, 0)].Def).Name)
		}
	}
	return ""
}

var (
	reminder = regexp.MustCompile(`\([^)]*\)`)
	symbol   = regexp.MustCompile(`\{[^}]*\}`)
)

// Identity is a card's colour identity: its colours and those of the mana
// symbols in its rules text, on both faces.
func (d *CardDef) Identity() (c uint8) {
	c = d.Colors & AnyColor
	for i, t := range []string{"Plains", "Island", "Swamp", "Mountain", "Forest"} {
		if d.Is("Land") && d.Is(t) {
			c |= 1 << i
		}
	}
	for _, s := range symbol.FindAllString(reminder.ReplaceAllString(d.Oracle, ""), -1) {
		for i, l := range "WUBRG" {
			if strings.ContainsRune(s, l) {
				c |= 1 << i
			}
		}
	}
	if d.Alt != nil && !d.Back {
		c |= d.Alt.Identity()
	}
	return
}

// CanLead reports whether a card can be a commander: 1 if it can be the only
// one, 2 if it has to go with a creature, as a Background does.
func (d *CardDef) CanLead() int {
	switch {
	case !d.Is("Legendary"):
		return 0
	case d.Is("Background"):
		return 2
	case d.Is("Creature"), d.elsewhere().Is("Creature"), d.Is("Vehicle"), d.Is("Spacecraft") && strings.Contains(d.Raw, "SetPower$"), strings.Contains(d.Oracle, "can be your commander"):
		return 1
	}
	return 0
}

// Partner is "*" for a card that can lead together with any other that says so,
// TheDoctor for a Doctor's companion, the name of the only card it partners
// with, or "".
func (d *CardDef) Partner() string {
	for _, k := range d.Keywords {
		if k == "Doctor's companion" {
			return TheDoctor
		}
		if n, a, ok := strings.Cut(k, ":"); n == "Partner" && !ok {
			return "*"
		} else if n == "Partner" || n == "Partner with" {
			a, _, _ = strings.Cut(a, ":")
			return a
		}
	}
	return ""
}

// TheDoctor is who a Doctor's companion can lead with.
const TheDoctor = "the Doctor"

// IsTheDoctor reports whether a card is a Time Lord Doctor and no other type of
// creature, which is what a Doctor's companion asks for.
func (d *CardDef) IsTheDoctor() bool {
	return strings.Join(d.Types, " ") == "Legendary Creature Time Lord Doctor"
}

// ChoosesColor reports whether a card's colour is chosen before the game if it
// is a commander.
func (d *CardDef) ChoosesColor() bool {
	return slices.ContainsFunc(d.Statics, func(x *Static) bool {
		return x.P.is("CharacteristicDefining") && x.P["SetColor"] == "ChosenColor"
	})
}
