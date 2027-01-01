package find

import (
	"strings"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

// Source is what a browser has to know of a card to look for it by itself.
type Source struct {
	Raw    string            `json:"raw"`
	Rarity string            `json:"rarity"`
	Sets   map[string]string `json:"sets,omitempty"`
	Banned bool              `json:"banned,omitempty"`
}

// Source is the other way round from New.
func (c *Card) Source() Source { return Source{c.Def.Raw, c.Rarity, c.Sets, c.Banned} }

// Pool is somebody's own cards, which their browser looks through without the server.
type Pool struct {
	cards map[string]*Card
	sets  map[string]string
}

// Learn adds cards by name, and with sets their names by code.
func (p *Pool) Learn(cards map[string]Source, sets map[string]string) error {
	if p.cards == nil {
		p.cards = map[string]*Card{}
	}
	if sets != nil {
		p.sets = sets
	}
	for n, x := range cards {
		d, err := engine.ParseCard(x.Raw)
		if err != nil {
			return err
		}
		engine.RegisterSubtypes(d.Types)
		c := New(d, x.Rarity)
		c.Banned = x.Banned
		if x.Sets != nil {
			c.Sets = x.Sets
		}
		p.cards[n] = c
	}
	return nil
}

// Find gives those of the names that a query matches.
func (p *Pool) Find(q string, names []string) ([]string, error) {
	query, err := Parse(q, func(n string) string { return SetCode(p.sets, n) })
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, n := range names {
		if c := p.cards[n]; c != nil && query.Match(c) {
			out = append(out, n)
		}
	}
	return out, nil
}

// SetCode finds a set by its code or name, or "". The names are by code.
func SetCode(sets map[string]string, name string) string {
	if c := strings.ToUpper(name); sets[c] != "" {
		return c
	}
	for c, x := range sets {
		if strings.EqualFold(c, name) || limited.Plain(x) == limited.Plain(name) {
			return c
		}
	}
	return ""
}
