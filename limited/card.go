package limited

import (
	"slices"
	"strings"

	"github.com/anthonybishopric/mtgweb/engine"
)

// Card is what drafting and deck building need to know about a card. It is made
// from a script on the server and sent to browsers as it is.
type Card struct {
	Name   string `json:"name"`
	Cost   int    `json:"cost"`
	Colors uint8  `json:"colors"`           // of its cost, or of the mana a land makes
	Pips   []int  `json:"pips,omitempty"`   // the coloured symbols of its cost, each a set of colours that pay for it
	Kind   string `json:"kind"`             // creature, walker, spell, land or basic
	Score  int    `json:"score"`            // how early to pick it, 0 to 100
	Guess  bool   `json:"guess,omitempty"`  // the score is estimated, for want of a ranking
	Rarity string `json:"rarity,omitempty"` // in its set: C, U, R, M, S or L; none in a cube
	Art    string `json:"art,omitempty"`    // which picture shows it as it is in its set
	// The rest is for finding cards that go together; see Forge's DeckHints.
	Types    string `json:"types"`
	Keywords string `json:"kw,omitempty"`
	Has      []Hint `json:"has,omitempty"`
	Hints    []Hint `json:"hints,omitempty"` // what it is better with
	Needs    []Hint `json:"needs,omitempty"` // what it is bad without
	Avoid    int    `json:"avoid,omitempty"` // 1: only with cards it needs or hints at; 2: the AI cannot play it
	Any      bool   `json:"any,omitempty"`   // makes mana of the commander's colours
	// And this is for decks with a commander.
	Identity uint8  `json:"identity,omitempty"`
	Most     int    `json:"most,omitempty"`    // how many a constructed deck may have; 0 for any number
	Banned   bool   `json:"banned,omitempty"`  // in constructed Commander
	Leads    int    `json:"leads,omitempty"`   // see engine.CardDef.CanLead
	Partner  string `json:"partner,omitempty"` // see engine.CardDef.Partner
	Doctor   bool   `json:"doctor,omitempty"`  // see engine.CardDef.IsTheDoctor
	Chooses  bool   `json:"chooses,omitempty"` // its colour is chosen before the game
}

// Hint names a sort of card: "Type", "Keyword", "Color", "Name" or "Ability",
// and any of several values.
type Hint struct {
	By string   `json:"by"`
	Of []string `json:"of"`
}

// CardOf reads a card's script. A score below 0 is estimated.
func CardOf(d *engine.CardDef, score int) Card {
	c := Card{Name: d.Name, Cost: d.Cost.CMC(), Colors: d.Cost.Colors(), Kind: "spell", Score: score, Types: strings.Join(d.Types, " "), Keywords: strings.Join(d.Keywords, "|"),
		Any: strings.Contains(d.Raw, "Combo ColorIdentity"), Identity: d.Identity(), Most: most(d), Leads: d.CanLead(), Partner: d.Partner(), Doctor: d.IsTheDoctor(), Chooses: d.ChoosesColor()}
	for _, p := range d.Cost.Pips {
		c.Pips = append(c.Pips, int(p&engine.AnyColor))
	}
	switch {
	case d.Is("Land") && d.Is("Basic"):
		c.Kind = "basic"
	case d.Is("Land"):
		c.Kind, c.Colors = "land", d.ManaColors()&engine.AnyColor
	case d.Is("Creature"):
		c.Kind = "creature"
	case d.Is("Planeswalker"):
		c.Kind = "walker"
	}
	for _, l := range strings.Split(d.Raw, "\n") {
		k, v, _ := strings.Cut(l, ":")
		switch k {
		case "DeckHints":
			c.Hints = append(c.Hints, hints(v)...)
		case "DeckNeeds":
			c.Needs = append(c.Needs, hints(v)...)
		case "DeckHas":
			c.Has = append(c.Has, hints(v)...)
		case "AI":
			if v == "RemoveDeck:All" {
				c.Avoid = 2
			} else if v == "RemoveDeck:Random" {
				c.Avoid = max(c.Avoid, 1)
			}
		}
	}
	if score < 0 {
		c.Score, c.Guess = estimate(d, c), true
	}
	return c
}

func hints(s string) (out []Hint) {
	for _, p := range strings.Split(s, "&") {
		if by, of, ok := strings.Cut(strings.TrimSpace(p), "$"); ok {
			out = append(out, Hint{by, strings.Split(of, "|")})
		}
	}
	return
}

// estimate stands in for a ranking: cheap for their size, evasive and removing
// things is good.
func estimate(d *engine.CardDef, c Card) int {
	v := 35
	switch c.Kind {
	case "basic":
		return 0
	case "land":
		return 40
	case "walker":
		return 90
	case "creature":
		ch := d.Face()
		p, t, _ := strings.Cut(ch.PT, "/")
		v = 30 + 6*(num(p)+num(t)-2*c.Cost) + 3*min(c.Cost, 6)
		for _, k := range []string{"Flying", "Deathtouch", "Lifelink", "Double Strike", "Haste", "Vigilance", "Menace", "First Strike", "Trample"} {
			if slices.Contains(d.Keywords, k) {
				v += 6
			}
		}
	}
	for k, n := range map[string]int{"DestroyAll": 25, "Destroy": 20, "DealDamage": 15, "ChangeZone": 5, "Draw": 8, "Token": 10, "GainControl": 20, "Fight": 12, "Counter": 6, "PumpAll": 6} {
		if strings.Contains(d.Raw, "$ "+k+" |") {
			v += n
		}
	}
	return max(1, min(v, 95))
}

// fits reports whether a deck of the given colours can use the card.
func (c *Card) fits(colors uint8) bool {
	if c.Kind == "land" {
		return c.Colors&^colors == 0
	}
	for _, p := range c.Pips {
		if p != 0 && uint8(p)&colors == 0 {
			return false
		}
	}
	return true
}

func num(s string) (n int) {
	for _, r := range s {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return
}

var colorNames = []string{"White", "Blue", "Black", "Red", "Green"}

// is reports whether c is what a hint asks for.
func (h Hint) is(c *Card) bool {
	for _, x := range h.Of {
		for _, y := range c.Has {
			if y.By == h.By && slices.Contains(y.Of, x) {
				return true
			}
		}
		switch h.By {
		case "Type":
			if slices.Contains(strings.Fields(c.Types), x) || c.Kind == "creature" && strings.Contains(c.Keywords, "Changeling") {
				return true
			}
		case "Keyword":
			if strings.Contains(strings.ToLower(c.Keywords), strings.ToLower(x)) {
				return true
			}
		case "Name":
			if c.Name == x {
				return true
			}
		case "Color":
			if i := slices.Index(colorNames, x); i >= 0 && c.Colors&(1<<i) != 0 {
				return true
			}
		}
	}
	return false
}
