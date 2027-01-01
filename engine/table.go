package engine

import "slices"

// Who sits at the table. A game has two to four players, who take turns in the
// order of their seats. One who loses while two or more others still play leaves
// the game, with everything they own, and the others go on.

// MaxPlayers is how many can play one game.
const MaxPlayers = 4

// Around lists the players still in the game in turn order, starting with p or,
// if p has left, with whoever comes next.
func (s *State) Around(p int) (out []int) {
	for i := range s.Players {
		if q := (p + i) % len(s.Players); !s.Players[q].Out {
			out = append(out, q)
		}
	}
	return
}

// Foes lists the opponents of p who are still in the game, the next one first.
func (s *State) Foes(p int) []int {
	return slices.DeleteFunc(s.Around(p), func(q int) bool { return q == p })
}

// After is the player whose turn it is once p has had theirs.
func (s *State) After(p int) int {
	if f := s.Foes(p); len(f) > 0 {
		return f[0]
	}
	return p
}

func playerRefs(ps []int) (out []Ref) {
	for _, p := range ps {
		out = append(out, PlayerRef(p))
	}
	return
}

// anyFoe reports whether something is true of an opponent of p.
func (g *Game) anyFoe(p int, test func(q int) bool) bool {
	return slices.ContainsFunc(g.S.Foes(p), test)
}

// sumFoes adds up a number of each opponent of p.
func (g *Game) sumFoes(p int, n func(q int) int) (sum int) {
	for _, q := range g.S.Foes(p) {
		sum += n(q)
	}
	return
}

// pickFoe has p choose one of their opponents, if there are several.
func (g *Game) pickFoe(p int, prompt string, src Ref) int {
	f := g.S.Foes(p)
	switch len(f) {
	case 0:
		return p
	case 1:
		return f[0]
	}
	return g.chooseRef(Decision{Player: p, Why: "player", Prompt: prompt, Min: 1, Max: 1, Source: &src}, playerRefs(f))[0].I
}

// single narrows several players down to one, where a rule says "an opponent":
// whoever controls the spell chooses which.
func (g *Game) single(rc *rctx, rs []Ref, prompt string) []Ref {
	if len(rs) < 2 || slices.ContainsFunc(rs, func(r Ref) bool { return r.K != "p" }) {
		return rs
	}
	return g.chooseRef(Decision{Player: rc.you, Why: "player", Prompt: prompt, Min: 1, Max: 1, Source: &rc.src}, rs)
}

// Defends is the player who is under attack when that player, their planeswalker,
// or a battle that they protect is.
func (g *Game) Defends(r Ref) int {
	if len(g.S.Players) == 2 {
		return 1 - g.S.Active
	}
	if r.K == "p" {
		return r.I
	}
	if g.charsLast(r).Is("Battle") {
		return g.protector(r.I)
	}
	return g.ctrlLast(r)
}

// protector is the player who guards a Siege: the opponent that its controller
// chose or, once they are gone, the next one.
func (g *Game) protector(id int) int {
	c := &g.S.Cards[id]
	if p := c.Guard - 1; p >= 0 && p != c.Ctrl && !g.S.Players[p].Out {
		return p
	}
	return g.S.After(c.Ctrl)
}

// defending lists the players under attack, in turn order.
func (g *Game) defending() (out []int) {
	if len(g.S.Players) == 2 {
		return []int{1 - g.S.Active}
	}
	for _, p := range g.S.Foes(g.S.Active) {
		if slices.ContainsFunc(g.S.Attacks, func(a Attack) bool { return g.Defends(a.Target) == p }) {
			out = append(out, p)
		}
	}
	return
}

// defender is whom "defending player" means: the one whom the creature that this
// is about attacks, or did.
func (g *Game) defender(rc *rctx, triggered bool) []Ref {
	if len(g.S.Players) == 2 {
		return []Ref{PlayerRef(1 - g.S.Active)}
	}
	attacked := func(r *Ref) []Ref {
		if r == nil || r.K != "c" {
			return nil
		}
		if i := g.attackIndex(r.I); i >= 0 {
			return []Ref{PlayerRef(g.Defends(g.S.Attacks[i].Target))}
		}
		for i := len(g.S.Past) - 1; i >= 0; i-- { // it has left combat since
			if e := &g.S.Past[i]; e.Mode == "Attacks" && e.Card.I == r.I {
				return []Ref{PlayerRef(g.Defends(*e.Target))}
			}
		}
		return nil
	}
	if rc.it != nil && rc.it.Trig != nil {
		switch e := rc.it.Trig; e.Mode {
		case "Attacks", "AttackersDeclaredOneTarget":
			return []Ref{PlayerRef(g.Defends(*e.Target))}
		case "Blocks":
			if out := attacked(e.Target); out != nil {
				return out
			}
		default:
			if out := attacked(e.Card); out != nil && triggered {
				return out
			}
		}
	}
	src := rc.src
	if out := attacked(&src); out != nil {
		return out
	}
	if a := g.S.Cards[rc.src.I].Att; rc.src.K == "c" && a != nil {
		if out := attacked(a); out != nil {
			return out
		}
	}
	return playerRefs(g.defending())
}

// aims finds what something that enters attacking attacks: what the card says or,
// if that is up to its controller, whom they choose. It gives nil if nothing can be.
func (g *Game) aims(id, ctrl int, at *Ref) *Ref {
	f := g.S.Foes(ctrl)
	if len(g.S.Players) == 2 {
		return refp(PlayerRef(1 - ctrl))
	}
	if at != nil && (at.K == "p" && !g.S.Players[at.I].Out && at.I != ctrl || at.K == "c" && g.onField(*at)) {
		return at
	}
	if len(f) == 0 {
		return nil
	}
	return refp(PlayerRef(g.pickFoe(ctrl, g.name(id)+" attacks", g.ref(id))))
}

// aim is the player or planeswalker that a card says something attacks, if it does.
func (g *Game) aim(rc *rctx, v string) *Ref {
	if len(g.S.Players) == 2 || v == "" || v == "True" || v == "False" {
		return nil
	}
	if rs := g.defined(rc, v); len(rs) > 0 {
		return &rs[0]
	}
	return nil
}

// lose has some players lose the game at once. It ends if that leaves one or none.
func (g *Game) lose(why map[int]string) {
	s := g.S
	var left []int
	first := ""
	for _, p := range s.Around(0) {
		if why[p] == "" {
			left = append(left, p)
		} else if first == "" {
			first = why[p]
		}
	}
	switch {
	case len(why) == 0:
	case len(left) == 0:
		g.finish(-1, ternary(len(s.Players) == 2, "Both players lost", "Everybody lost"))
	case len(left) == 1:
		g.finish(left[0], first)
	default:
		for _, p := range s.Around(0) {
			if why[p] != "" {
				g.leaves(p, why[p])
			}
		}
	}
}

// leaves takes a player out of a game that goes on without them. Everything they
// own goes too, what they control of others' goes back or is exiled, and their
// spells and abilities are gone.
func (g *Game) leaves(p int, why string) {
	s := g.S
	s.Players[p].Out = true
	g.event(Event{Mode: "Left", Player: p, Text: why})
	s.Stack = slices.DeleteFunc(slices.Clone(s.Stack), func(it Item) bool { return it.Ctrl == p || it.Kind == "spell" && s.Cards[it.Src.I].Owner == p })
	s.Waiting = slices.DeleteFunc(slices.Clone(s.Waiting), func(it Item) bool { return it.Ctrl == p })
	s.Lasting = slices.DeleteFunc(slices.Clone(s.Lasting), func(l Lasting) bool { return l.Item.Ctrl == p })
	s.Effects = slices.DeleteFunc(slices.Clone(s.Effects), func(e Effect) bool {
		return e.Ctl == p+1 || e.Ref == PlayerRef(p) || e.Ref.K == "c" && s.Cards[e.Ref.I].Owner == p || e.By == p && (e.Until == "next" || e.Until == "nextup" || e.Until == "nextstep" || e.Until == "nextend" || e.Until == "nextuntap")
	})
	s.Attacks = slices.DeleteFunc(slices.Clone(s.Attacks), func(a Attack) bool {
		return s.Cards[a.Card.I].Owner == p || g.Defends(a.Target) == p
	})
	for i := range s.Cards {
		if c := &s.Cards[i]; c.Owner == p && c.Zone != NoZone {
			g.vanish(i)
		}
	}
	g.touch()
	g.control()
	for _, id := range slices.Clone(s.Field) { // what came in under their control
		if c := &s.Cards[id]; c.Ctrl == p {
			g.put(id, Exile, false)
		}
	}
	if s.Ruled == p+1 {
		s.Ruled = 0
	}
	for i := range s.Players {
		if s.Players[i].Ruler == p+1 {
			s.Players[i].Ruler = 0
		}
	}
	next := s.After(p)
	if s.Active != p { // whoever's turn it is takes these over
		next = s.Active
	}
	if s.Monarch == p+1 {
		g.takeTitle(next, s.Title[0], "monarch")
	}
	if s.Holder == p+1 {
		g.takeTitle(next, s.Title[1], "initiative")
	}
	s.Passes, s.Priority = 0, s.first()
	g.touch()
}

// first is the player who gets priority first: the active one, if still there.
func (s *State) first() int { return s.Around(s.Active)[0] }

// vanish takes a card out of the game along with its owner. Nothing sees it go.
func (g *Game) vanish(id int) {
	s := g.S
	c := &s.Cards[id]
	pl := &s.Players[c.Owner]
	if c.Zone == Battlefield {
		g.leaveCombat(id)
		s.Field = remove(slices.Clone(s.Field), id)
	}
	for _, l := range []*[]int{&pl.Library, &pl.Hand, &pl.Grave, &pl.Exile, &pl.Side, &pl.Command} {
		if slices.Contains(*l, id) {
			*l = remove(*l, id)
		}
	}
	c.Zone, c.Att, c.Last, c.Seen = NoZone, nil, nil, 0
	c.Z++
}
