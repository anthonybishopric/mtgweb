package limited

import (
	"errors"
	"math/bits"
	"math/rand/v2"
	"slices"

	"github.com/anthonybishopric/mtgweb/engine"
)

// Cube is a list of cards to draft, each of them once. Its rules are those of
// the Sunset Commander Cube: packs of twenty cards that hold at least two
// commanders, two picks at a time, and decks of sixty cards beside their
// commanders. Any card may go into any deck, but basic lands have to be of the
// commanders' colours. Commanders of one colour or none can lead in pairs.
type Cube struct {
	Code  string   `json:"code"`
	Name  string   `json:"name"`
	From  string   `json:"from"` // where the list is kept
	Cards []string `json:"cards"`
	Score []int    `json:"score"`           // how early to pick them, 0 to 100
	Leads []string `json:"leads"`           // the cards that packs are seeded with
	Given []string `json:"given,omitempty"` // what everybody has from the start
	Mark  bool     `json:"mark,omitempty"`  // whether the cards that can lead a deck are marked in packs
	Art   []string `json:"art,omitempty"`   // the printing of each card, as Scryfall's id of its picture
}

const (
	cubePacks = 3
	cubePack  = 20
	cubeLeads = 2 // in every pack
)

// Colorless is the basic land that makes no colour.
const Colorless = "Wastes"

// ScoreOf finds how early a card is picked, or -1.
func (c *Cube) ScoreOf(name string) int {
	if i := slices.Index(c.Cards, name); i >= 0 && i < len(c.Score) {
		return c.Score[i]
	}
	return -1
}

// open deals the packs of a whole draft, without giving out a card twice.
func (c *Cube) open(r *rand.Rand) (rounds [][][]Picked, err error) {
	n := cubePacks * table
	if len(c.Leads) < n*cubeLeads || len(c.Cards) < n*cubePack {
		return nil, errors.New("that cube is too small for a table of eight")
	}
	shuffled := func(l []string) []string {
		l = slices.Clone(l)
		r.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
		return l
	}
	leads := shuffled(c.Leads)[:n*cubeLeads]
	dealt := map[string]bool{}
	for _, x := range leads {
		dealt[x] = true
	}
	rest := slices.DeleteFunc(shuffled(c.Cards), func(x string) bool { return dealt[x] })
	take := func(from *[]string, k int) (out []Picked) {
		for _, x := range (*from)[:k] {
			out = append(out, Picked{x, c.Code})
		}
		*from = (*from)[k:]
		return
	}
	for range cubePacks {
		var round [][]Picked
		for range table {
			p := append(take(&leads, cubeLeads), take(&rest, cubePack-cubeLeads)...)
			r.Shuffle(len(p), func(i, j int) { p[i], p[j] = p[j], p[i] })
			round = append(round, p)
		}
		rounds = append(rounds, round)
	}
	return rounds, nil
}

// NewCube deals a cube for a draft and the Commander games that follow.
func NewCube(player string, c *Cube, r *rand.Rand) (*Event, error) {
	rounds, err := c.open(r)
	if err != nil {
		return nil, err
	}
	e := seat(Commander, player, r)
	e.Sets, e.Waiting, e.Given = slices.Repeat([]string{c.Code}, cubePacks), rounds, len(c.Given)
	for i := range e.Seats {
		for _, n := range c.Given {
			e.Seats[i].Pool = append(e.Seats[i].Pool, Picked{n, c.Code})
		}
	}
	e.open()
	return e, nil
}

// alone reports whether a commander can lead with another one of its kind.
func alone(c *Card) bool { return c.Partner != "*" && bits.OnesCount8(c.Identity) > 1 }

// CanPair reports whether two cards can be the commanders of one deck.
func CanPair(a, b *Card) bool {
	switch {
	case a.Leads == 0 || b.Leads == 0 || a.Name == b.Name || a.Leads+b.Leads > 3:
		return false
	case a.Leads == 2:
		return !alone(b)
	case b.Leads == 2:
		return !alone(a)
	case a.Partner == engine.TheDoctor && b.Doctor, b.Partner == engine.TheDoctor && a.Doctor:
		return true
	case a.Partner != "" && a.Partner != "*" && a.Partner != engine.TheDoctor && (a.Partner == b.Name || a.Partner == b.Partner):
		return true
	}
	return !alone(a) && !alone(b)
}

// CheckLeads reports what is wrong with a choice of commanders, and their
// colour identity.
func CheckLeads(leads []engine.Lead, card func(string) *Card) (colors uint8, err error) {
	return checkLeads(leads, card, CanPair)
}

func checkLeads(leads []engine.Lead, card func(string) *Card, canPair func(a, b *Card) bool) (colors uint8, err error) {
	var l []*Card
	for _, x := range leads {
		c := card(x.Name)
		switch {
		case c.Leads == 0:
			return 0, errors.New(x.Name + " cannot be a commander")
		case c.Chooses && bits.OnesCount8(x.Color&31) != 1:
			return 0, errors.New("choose a color for " + x.Name)
		case !c.Chooses && x.Color != 0:
			return 0, errors.New(x.Name + " has its own colors")
		}
		l = append(l, c)
		colors |= c.Identity | x.Color
	}
	switch {
	case len(l) == 0 || len(l) > 2:
		return 0, errors.New("choose one commander, or two that can be partners")
	case len(l) == 1 && l[0].Leads == 2:
		return 0, errors.New("a Background needs a creature to lead with")
	case len(l) == 2 && !canPair(l[0], l[1]):
		return 0, errors.New(l[0].Name + " and " + l[1].Name + " cannot lead together")
	}
	return colors, nil
}

var commanderShape = shape{size: 60, picks: 60, spells: 35, bodies: 24, lands: 25, special: 12, curve: [7]int{0, 4, 9, 9, 6, 5, 5}}

// breadth is how well a deck of so many colours works, from none to five.
var breadth = [6]float64{.7, .85, 1, .97, .85, .75}

// choose finds the commanders that a pool makes the best deck for.
func choose(pool []*Card) (best []engine.Lead, colors uint8) {
	scores := map[uint8]float64{}
	deck := func(m uint8) float64 { // the cards that a deck of these colours would play
		if v, ok := scores[m]; ok {
			return v
		}
		var v []int
		for _, c := range pool {
			if c.Kind != "basic" && c.Kind != "land" && c.Avoid != 2 && c.fits(m) {
				v = append(v, c.Score)
			}
		}
		slices.SortFunc(v, func(a, b int) int { return b - a })
		sum := 0
		for _, x := range v[:min(len(v), commanderShape.spells)] {
			sum += x
		}
		scores[m] = float64(sum) * breadth[bits.OnesCount8(m)]
		return scores[m]
	}
	top := -1e9
	try := func(cards []*Card, leads []engine.Lead) {
		m, v := uint8(0), 0.0
		for i, c := range cards {
			m |= c.Identity | leads[i].Color
			v += 2 * float64(c.Score)
			if c.Avoid == 2 {
				v -= 60
			}
		}
		if v += deck(m); v > top {
			best, colors, top = leads, m, v
		}
	}
	as := func(c *Card) (out []engine.Lead) { // with each colour that it can have
		if !c.Chooses {
			return []engine.Lead{{Name: c.Name}}
		}
		for m := uint8(1); m < 32; m <<= 1 {
			out = append(out, engine.Lead{Name: c.Name, Color: m})
		}
		return
	}
	for i, a := range pool {
		if a.Leads == 0 {
			continue
		}
		for _, x := range as(a) {
			if a.Leads == 1 {
				try([]*Card{a}, []engine.Lead{x})
			}
			for _, b := range pool[i+1:] {
				if CanPair(a, b) {
					for _, y := range as(b) {
						try([]*Card{a, b}, []engine.Lead{x, y})
					}
				}
			}
		}
	}
	return
}

// RankCommander is Rank for a draft of decks with commanders.
func RankCommander(pack, pool []*Card) []Ranked {
	_, colors := choose(pool)
	return rank(pack, pool, colors, min(50, float64(len(pool)*len(pool))/30), commanderShape)
}

// CommanderDeck is a deck and what leads it.
type CommanderDeck struct {
	Deck  []string      `json:"deck"`
	Leads []engine.Lead `json:"leads"`
}

// BuildCommander makes a deck with commanders from a pool.
func BuildCommander(pool []*Card) (d CommanderDeck) {
	leads, colors := choose(pool)
	left, with := slices.Clone(pool), []*Card{}
	for _, l := range leads {
		i := slices.IndexFunc(left, func(c *Card) bool { return c.Name == l.Name })
		with = append(with, left[i])
		left = slices.Delete(left, i, i+1)
	}
	d.Leads = leads
	d.Deck = build(left, with, colors, commanderShape)
	return
}
