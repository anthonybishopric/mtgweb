package engine

import (
	"slices"
	"strconv"
	"strings"
)

// A creature that others have mutated with is one permanent that several cards
// are parts of (rule 725). It goes on being the card that was there first, the
// other cards are nowhere until it leaves (Card.Parts), and what it is like is a
// definition of its own: the card on top with the abilities of all the others.

const mergedEnd = "//&"

// mergedKey names what the definitions make together, the one on top first.
func mergedKey(top, under string) string {
	return strings.TrimSuffix(top, mergedEnd) + mergedEnd + strings.TrimSuffix(under, mergedEnd) + mergedEnd
}

// mergedOf lists the definitions that a key such as "Gemrazer//&Grizzly Bears//&" is made of.
func mergedOf(key string) []string {
	if k, ok := strings.CutSuffix(key, mergedEnd); ok {
		return strings.Split(k, mergedEnd)
	}
	return nil
}

func (db *DB) merged(key string) *CardDef {
	ks := mergedOf(key)
	if ks == nil {
		return nil
	}
	face := func(k string) (*CardDef, string) {
		d := db.Get(k)
		front, back, _ := strings.Cut(d.Raw, "\nALTERNATE")
		return d, strings.TrimSpace(ternary(d.Back, back, front))
	}
	top, src := face(ks[0])
	if top == unknownCard {
		return nil
	}
	out := slices.DeleteFunc(strings.Split(src, "\n"), func(l string) bool { return strings.HasPrefix(l, "AlternateMode:") || strings.HasPrefix(l, "Oracle:") })
	text := strings.ReplaceAll(top.Oracle, "\n", "\\n")
	for i, k := range ks[1:] {
		x, add := face(k)
		if x == unknownCard {
			return nil
		}
		for n := range x.SVars {
			if _, ok := top.SVars[n]; ok || i > 0 {
				add = rename(add, n, n+"Under"+strconv.Itoa(i+1))
			}
		}
		for _, l := range strings.Split(add, "\n") {
			k, v, _ := strings.Cut(l, ":")
			switch k {
			case "S":
				if strings.Contains(v, "CharacteristicDefining$") {
					continue
				}
				out = append(out, l)
			case "A", "T", "R", "K", "SVar":
				out = append(out, l)
			}
		}
		text += "\\n" + x.Name + ": " + strings.ReplaceAll(x.Oracle, "\n", "\\n")
	}
	f, err := parseFace(strings.Join(append(out, "Oracle:"+text), "\n"))
	if err != nil {
		return nil
	}
	f.name(key)
	f.Token = top.Token
	return f
}

// mutate merges a creature spell with the creature it is for.
func (g *Game) mutate(it *Item) {
	s := g.S
	id, on := it.Src.I, it.Parts[0].Targets[0].I
	top := g.chooseN(it.Ctrl, "mutate", g.name(id)+": over or under "+g.name(on)+"?", g.ref(on), []string{"On top", "Underneath"}) == 0
	mine := g.defKey(id)
	g.lift(id)
	s.Cards[id].Zone = NoZone
	c := &s.Cards[on]
	c.Parts = append(slices.Clone(c.Parts), id)
	c.Mutated++
	switch {
	case top:
		if c.Down != 0 {
			c.Down = 0
		}
		c.As = mergedKey(mine, g.defKey(on))
	case c.Down == 0:
		c.As = mergedKey(g.defKey(on), mine)
	}
	g.recolor(on)
	g.touch()
	g.fire(Event{Mode: "Mutates", Card: refp(g.ref(on)), Player: it.Ctrl})
}

// part puts the cards that a permanent was made of where it has gone itself.
func (g *Game) part(id int, parts []int, to Zone, bottom bool, why string) {
	s := g.S
	with := []Ref{g.ref(id)}
	for _, x := range parts {
		s.Cards[x].Ctrl = s.Cards[x].Owner
		g.putFor(x, to, bottom, why)
		with = append(with, g.ref(x))
	}
	for i, r := range with {
		if s.Cards[r.I].Zone != NoZone {
			s.Cards[r.I].Along = slices.Delete(slices.Clone(with), i, i+1)
		}
	}
}

// meld exiles two cards and returns them as the one permanent that they make together.
func (g *Game) meld(rc *rctx, a *Ability) {
	s := g.S
	first, second := a.P["Primary"], a.P["Secondary"]
	mine := func(id int, name string) bool {
		c := &s.Cards[id]
		return c.Zone == Battlefield && c.Ctrl == rc.you && c.Owner == rc.you && g.name(id) == name
	}
	if !g.onField(rc.src) || !mine(rc.src.I, first) {
		return
	}
	var can []int
	for _, id := range s.Field {
		if id != rc.src.I && mine(id, second) && g.Chars(id).Is(a.P.or("SecondaryType", "Creature")) {
			can = append(can, id)
		}
	}
	got := g.chooseCards(rc.you, can, min(1, len(can)), 1, "meld", g.name(rc.src.I)+": meld with which?", false)
	if len(got) == 0 {
		return
	}
	id, with := rc.src.I, got[0]
	g.putAll([]int{id, with}, Exile, false)
	for i, n := range []string{first, second} { // not a token, nor a copy
		c := &s.Cards[[]int{id, with}[i]]
		if c.Zone != Exile || c.Token || g.def(c.ID).Name != n {
			return
		}
	}
	g.lift(with)
	s.Cards[with].Zone = NoZone
	g.enter(id, rc.you, enterOpts{side: 1, tapped: a.P.is("Tapped"), attacked: a.P.is("Attacking"), parts: []int{with}})
}

// along adds the cards that left the battlefield as part of the same permanent,
// for an effect that finds what it has become (rule 725.3).
func (g *Game) along(rs []Ref) []Ref {
	for _, r := range slices.Clone(rs) {
		if r.K != "c" {
			continue
		}
		for _, x := range g.S.Cards[r.I].Along {
			if g.S.Cards[x.I].Z == x.Z && !slices.ContainsFunc(rs, func(y Ref) bool { return y.K == "c" && y.I == x.I }) {
				rs = append(rs, x)
			}
		}
	}
	return rs
}
