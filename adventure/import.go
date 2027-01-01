package adventure

import (
	"math/rand/v2"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/engine"
)

// Deck is one of a player's decks. Of the one in use, Save.Deck has the cards.
type Deck struct {
	Name  string            `json:"name"`
	Deck  []string          `json:"deck"`
	Leads []engine.Lead     `json:"leads,omitempty"`
	Worn  map[string]string `json:"worn,omitempty"` // the id of the item in each slot
}

// Item is something in the inventory. What it does is up to Forge's data.
type Item struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Broken bool   `json:"broken,omitempty"`
}

// MaxDecks is how many decks a player can have.
const MaxDecks = 20

// Brought says what came of bringing over a saved game of Forge.
type Brought struct {
	Name   string         `json:"name"`
	Mode   string         `json:"mode,omitempty"`
	Level  string         `json:"level,omitempty"`
	Hero   string         `json:"hero"`
	Gold   int            `json:"gold"`
	Shards int            `json:"shards"`
	Life   int            `json:"life"`
	Cards  int            `json:"cards"` // that can be used
	Decks  []BroughtDeck  `json:"decks"`
	Items  int            `json:"items"`
	Lacks  map[string]int `json:"lacks"` // cards that are not here yet
	Quests int            `json:"quests"`
	Places int            `json:"places"` // of their own world, or 0 if it could not be read
}

type BroughtDeck struct {
	Name  string `json:"name"`
	Cards int    `json:"cards"`
	Lacks int    `json:"lacks"`
}

// Bring makes an adventure of a game saved by Forge: the character, with everything
// that they have, in the world they were in. find gives the name of a card as it is here,
// or "". Cards that are not here yet are kept apart, see Settle.
func Bring(d *Data, seed uint64, f *forge.Save, heroes []forge.Hero, kinds map[string]string, levels []forge.Level, find func(string) string) (*Save, *World, *Brought) {
	var w *World
	if f.World != nil {
		w = FromForge(d, f.World, kinds)
	} else {
		w = Generate(d, seed)
	}
	s := &Save{Seed: seed, Hero: "human_f", Name: f.Name, X: w.StartX, Y: w.StartY, Life: max(1, f.Life), Max: max(1, f.Max), Gold: max(0, f.Gold), Shards: max(0, f.Shards),
		Cards: map[string]int{}, Lacks: map[string]int{}, Moved: time.Now(), Own: f.World != nil}
	if f.Mode == "Commander" || f.Mode == "CommanderPrecon" {
		s.Mode = "Commander"
	}
	for i := range levels {
		if levels[i].Name == f.Level {
			s.Level = levelOf(&levels[i])
		}
	}
	if s.Own {
		s.X, s.Y = w.near(f.World.X+Tile/2, f.World.Y-Tile/4) // where they were
	}
	s.Life = min(s.Life, s.Max)
	if f.Race >= 0 && f.Race < len(heroes) {
		s.Hero = heroes[f.Race].Sheet(f.Female) // dragons and Phyrexians too, which a new adventure does not offer
	}
	r := &Brought{Name: f.Name, Mode: s.Mode, Level: f.Level, Hero: s.Hero, Gold: s.Gold, Shards: s.Shards, Life: s.Max, Decks: []BroughtDeck{}, Items: len(f.Items), Quests: len(f.Tasks)}
	for _, p := range w.Places {
		if s.Own && !p.Hidden {
			r.Places++
		}
	}
	for _, l := range f.Cards {
		if n := find(l.Name); n != "" {
			s.Cards[n] += l.N
			r.Cards += l.N
		} else {
			s.Lacks[l.Name] += l.N
		}
	}
	r.Lacks = s.Lacks
	for _, x := range f.Items {
		s.Items = append(s.Items, Item{ID: itemID(x.ID), Name: x.Name, Broken: x.Broken})
	}
	for i, x := range f.Decks {
		dk, b := Deck{Name: x.Name, Deck: []string{}}, BroughtDeck{Name: x.Name}
		main := slices.Concat(x.Commander, x.Main)
		if s.Commander() {
			main = x.Main
			for _, l := range x.Commander {
				if n := find(l.Name); n != "" && len(dk.Leads) < 2 {
					dk.Leads = append(dk.Leads, engine.Lead{Name: n})
				} else {
					b.Lacks += l.N
				}
			}
		}
		for _, l := range main {
			n := find(l.Name)
			if n == "" {
				b.Lacks += l.N
				continue
			}
			for range min(l.N, 250) {
				dk.Deck = append(dk.Deck, n)
			}
		}
		for slot, id := range x.Worn {
			if dk.Worn == nil {
				dk.Worn = map[string]string{}
			}
			dk.Worn[slot] = itemID(id)
		}
		if b.Cards = len(dk.Deck) + len(dk.Leads); b.Cards == 0 || len(s.Decks) == MaxDecks {
			continue // an empty place for one
		}
		slices.Sort(dk.Deck)
		if i == f.Deck {
			s.Pick = len(s.Decks)
		}
		s.Decks = append(s.Decks, dk)
		r.Decks = append(r.Decks, b)
	}
	if len(s.Decks) == 0 {
		s.Decks = []Deck{{Name: "First deck", Deck: []string{}}}
	}
	s.draw()
	s.Flags = f.Flags
	s.populate(d, w, nil, rand.New(rand.NewPCG(seed, 2)))
	return s, w, r
}

// itemID is written out because a browser cannot tell such large numbers apart.
func itemID(n int) string {
	const digits = "0123456789abcdef"
	b := make([]byte, 16)
	for i, u := 15, uint64(n); i >= 0; i, u = i-1, u>>4 {
		b[i] = digits[u&15]
	}
	return string(b)
}

// Settle gives a player the cards they brought that were not here then, and are by
// now. It reports whether there were any.
func (s *Save) Settle(find func(string) string) (some bool) {
	for old, k := range s.Lacks {
		if n := find(old); n != "" {
			s.Cards[n] += k
			delete(s.Lacks, old)
			some = true
		}
	}
	return
}
