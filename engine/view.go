package engine

import (
	"slices"
	"strings"
)

// View is the game as one player may see it. It is what the server sends, to a
// person's page and to the AI alike, so neither can look at hidden cards.
type View struct {
	You      int               `json:"you"`
	State    *State            `json:"state"`
	Base     *State            `json:"base,omitempty"` // the start of the step, if State is part-way through it
	Ans      []Answer          `json:"ans,omitempty"`
	Decision *Decision         `json:"decision,omitempty"`
	Beside   map[int][]Cant    `json:"beside,omitempty"` // see Game.Beside
	Waiting  int               `json:"waiting"`          // whose decision it is, -1 if the game is over
	Now      map[int]Now       `json:"now"`              // permanents as they are after continuous effects
	Defs     map[string]string `json:"defs,omitempty"`
}

// Now is what the page needs to draw a permanent.
type Now struct {
	P     int      `json:"p"`
	T     int      `json:"t"`
	Types []string `json:"types,omitempty"`
	KW    []string `json:"kw,omitempty"`
	Sick  bool     `json:"sick,omitempty"`
	Color uint8    `json:"col,omitempty"`
	Name  string   `json:"name,omitempty"`  // if it is not the one on the card
	Inten *int     `json:"inten,omitempty"` // its intensity, if it has one
}

// redact blanks every card that p may not see and has not seen. The cards offered in p's own
// decision are shown, such as the ones p is searching a library for.
func (g *Game) redact(s *State, p int, d *Decision) *State {
	n := s.Clone()
	n.Rng = 0
	// The page iterates over these, so an empty list must not become null.
	lists := []*[]int{&n.Field}
	for i := range n.Players {
		q := &n.Players[i]
		lists = append(lists, &q.Library, &q.Hand, &q.Grave, &q.Exile)
	}
	for _, l := range lists {
		if *l == nil {
			*l = []int{}
		}
	}
	show := map[int]bool{}
	if d != nil && d.Player == p {
		for _, o := range d.Options {
			if o.Ref != nil && o.Ref.K == "c" {
				show[o.Ref.I] = true
			}
		}
	}
	for _, id := range g.handShown(p) {
		show[id] = true
	}
	for q := range n.Players {
		n.Players[q].Tokens = nil // they tell what is in a deck
		if l := n.Players[q].Library; len(l) > 0 && g.topShown(q)&(1<<p) != 0 {
			show[l[len(l)-1]] = true
		}
	}
	n.Events = slices.DeleteFunc(n.Events, func(e Event) bool { return e.Only != 0 && e.Only != p+1 })
	for i := range n.Cards {
		c := &n.Cards[i]
		if c.Notes != nil && c.Notes.Hush != 0 && c.Notes.Hush != p+1 {
			x := *c.Notes
			x.N, c.Notes = 0, &x
		}
		c.Seen &= 1 << p // what others know is a secret too
		if c.Down != 0 && c.Down != p+1 && !show[i] {
			c.Def, c.Art, c.Last, c.Side, c.Grow = "", "", nil, 0, 0
			if !strings.HasPrefix(c.As, "facedown") {
				c.As = ""
			}
		}
		if c.Zone == Library && !show[i] || (c.Zone == Hand || c.Zone == Sideboard) && c.Owner != p && !show[i] && !(c.Zone == Hand && n.Ruled == p+1 && c.Owner == n.Active) {
			c.Last, c.Notes, c.Did = nil, nil, c.Did&^WasDrawn
			if c.Seen&(1<<p) != 0 {
				continue // but p remembers it
			}
			c.Def, c.Art, c.Grow = "", "", 0
			for j := range n.Commanders { // or it would give away where one is
				if n.Commanders[j].ID == i {
					n.Commanders[j].ID = -1
				}
			}
		}
	}
	return n
}

// ViewOpen is ViewFor with everybody's hand open, for a game that is over.
func (g *Game) ViewOpen(p int, known map[string]bool) *View {
	n := *g
	n.S = g.S.Clone()
	for i := range n.S.Players {
		for _, id := range n.S.Players[i].Hand {
			n.S.Cards[id].Seen |= 1 << p
		}
	}
	n.fresh = false
	return n.ViewFor(p, known)
}

// ViewFor describes the game to player p. known is the set of card definitions
// their browser already has; it is updated with the ones sent.
func (g *Game) ViewFor(p int, known map[string]bool) *View {
	v := &View{You: p, State: g.redact(g.S, p, g.D), Waiting: -1, Now: map[int]Now{}}
	if g.D != nil {
		v.Waiting = g.D.Player
		if g.D.Player == p {
			v.Decision = g.D
			// To simulate, the AI replays the step up to this question. That is only
			// possible, and only safe to send, if every choice so far was its own.
			mine := !slices.ContainsFunc(g.ans, func(a Answer) bool { return a.By != p })
			if mine && (len(g.ans) > 0 || g.D.Kind != "priority") {
				v.Base, v.Ans = g.redact(g.base, p, g.D), g.ans
			}
		}
	}
	for _, id := range g.S.Field {
		c := g.Chars(id)
		v.Now[id] = Now{P: c.P, T: c.T, Color: c.Colors, Types: c.Types, KW: append(c.KW.Names(), c.Text...),
			Sick: g.S.Cards[id].Sick && c.Is("Creature") && !c.Has(Haste)}
		if n := g.name(id); n != g.def(id).Name {
			x := v.Now[id]
			x.Name = n
			v.Now[id] = x
		}
		if _, ok := g.def(id).kwArg("Starting intensity"); ok {
			x, n := v.Now[id], g.amount(&rctx{src: g.ref(id), you: g.S.Cards[id].Ctrl, def: g.def(id)}, "Count$Intensity")
			x.Inten = &n
			v.Now[id] = x
		}
	}
	var keys []string
	need := func(k string) {
		if k != "" && !known[k] {
			keys = append(keys, k)
		}
	}
	for _, s := range []*State{v.State, v.Base} {
		if s == nil {
			continue
		}
		for i := range s.Cards {
			need(s.Cards[i].Def)
			need(s.Cards[i].As)
			if l := s.Cards[i].Last; l != nil {
				need(l.Chars.Def)
			}
		}
		for _, l := range [][]Item{s.Stack, s.Gone, s.Waiting} {
			for _, it := range l {
				need(it.Def)
			}
		}
		for _, l := range s.Lasting {
			need(l.Item.Def)
		}
		for p := range s.Players {
			need(s.Players[p].Dungeon)
		}
		for _, e := range s.Effects {
			for _, x := range e.Grants {
				need(x.Def)
			}
		}
		for _, e := range s.Events {
			for _, d := range e.Defs {
				need(d)
			}
		}
	}
	v.Defs = g.DB.Closure(keys)
	for k := range v.Defs {
		if known[k] {
			delete(v.Defs, k)
		} else if known != nil {
			known[k] = true
		}
	}
	return v
}

// Open rebuilds a game from a view so it can be simulated. It reports false if
// the current decision cannot be reproduced, because it depended on something
// hidden; the view's decision is then still set as g.D.
func (v *View) Open(db *DB) (*Game, bool) {
	base := v.Base
	if base == nil {
		base = v.State
	}
	g := &Game{DB: db, S: base.Clone(), base: base, ans: slices.Clone(v.Ans)}
	ok := func() (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		g.guess = true
		g.advance()
		g.guess = false
		return g.D != nil && v.Decision != nil && g.D.Kind == v.Decision.Kind && g.D.Why == v.Decision.Why &&
			g.D.Player == v.Decision.Player && len(g.D.Options) == len(v.Decision.Options) && len(g.ans) == len(v.Ans)
	}()
	g.D, g.guess = v.Decision, false
	if !ok {
		g.S, g.base = v.State.Clone(), v.State
	}
	return g, ok
}

// Card details for a page that has only a script to go on.
type Face struct {
	Name   string   `json:"name"`
	Cost   string   `json:"cost"`
	Types  string   `json:"types"`
	PT     string   `json:"pt,omitempty"`
	Text   string   `json:"text"`
	Loy    string   `json:"loy,omitempty"`
	Colors uint8    `json:"colors"`
	CMC    int      `json:"cmc"`
	KW     []string `json:"kw,omitempty"`
	Art    string   `json:"art,omitempty"`  // which picture of Scryfall's shows it
	Mode   string   `json:"mode,omitempty"` // how it has another side, such as Split
	Other  *Face    `json:"other,omitempty"`
}

func (d *CardDef) Face() Face {
	f := d.face()
	if d.Alt != nil {
		o := d.Alt.face()
		f.Mode, f.Other = d.AltMode, &o
	}
	return f
}

func (d *CardDef) face() Face {
	f := Face{Name: d.Name, Cost: d.CostStr, Types: strings.Join(d.Types, " "), Text: strings.ReplaceAll(strings.ReplaceAll(d.Oracle, "CARDNAME", d.Name), "NICKNAME", d.nick()), Colors: d.Colors, CMC: d.Cost.CMC(), Loy: d.Loyalty}
	if a, ok := strings.CutPrefix(d.Raw, "Art:"); ok {
		f.Art, _, _ = strings.Cut(a, "\n")
	}
	if d.P != "" {
		f.PT = d.P + "/" + d.T
	}
	if f.Cost == "no cost" {
		f.Cost = ""
	}
	return f
}

// Answers is how many choices have been made in the current step.
func (g *Game) Answers() []Answer { return g.ans }

// ClearAnswers forgets the current step's answers, once a simulation has finished that step.
func (g *Game) ClearAnswers() { g.ans = nil }

// ManaColors is every colour the card's mana abilities can make.
func (d *CardDef) ManaColors() (c uint8) {
	for _, a := range d.Abils {
		if a.API == "Mana" {
			u, _ := parseProduced(a.P["Produced"])
			for _, m := range u {
				c |= m
			}
		}
	}
	return
}

// ZoneCards lists both players' cards in a zone.
func (g *Game) ZoneCards(z Zone) []int { return g.zoneCards(z) }
