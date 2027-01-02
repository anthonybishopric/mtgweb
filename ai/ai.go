package ai

import (
	"slices"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/engine"
)

// Player makes the decisions for one seat. It remembers the rest of a move it
// has worked out, so a spell's targets follow the plan it was cast for.
type Player struct {
	Seat   int
	Budget time.Duration // how long to think about one decision
	plan   []engine.Answer
}

// deep is a stack so tall, usually of one trigger many times over, that thinking
// about each item would take minutes. The AI lets them resolve.
const deep = 15

// Decide answers the current decision of g. simulate says whether g's state can
// be played forward (see engine.View.Open).
func (a *Player) Decide(g *engine.Game, simulate bool) engine.Answer {
	d := g.D
	if d.Kind == "priority" && len(g.S.Stack) > deep {
		return engine.Answer{Picks: []int{0}}
	}
	if d.Why == "order" && d.Options[0].Ref == nil { // abilities, which are listed in a good order
		return instinct(g, d)
	}
	if len(a.plan) > 0 {
		next := a.plan[0]
		a.plan = a.plan[1:]
		if len(g.Answers()) > 0 && d.Check(next) == nil {
			return next
		}
		a.plan = nil
	}
	if !simulate || d.Kind == "mulligan" {
		return instinct(g, d)
	}
	deadline := time.Now().Add(a.Budget)
	if a.Budget == 0 {
		deadline = time.Now().Add(1500 * time.Millisecond)
	}
	switch d.Kind {
	case "attack":
		tries := []engine.Answer{}
		for _, ids := range attacks(g, a.Seat, optionCards(d)) {
			tries = append(tries, attackAnswer(d, ids))
		}
		return a.best(g, tries, deadline)
	case "block":
		tries := []engine.Answer{{}}
		for _, caution := range []int{0, 6, 100, -100} {
			tries = append(tries, engine.Answer{Pairs: chooseBlocks(g, d, caution)})
		}
		return a.best(g, tries, deadline)
	}
	ans, plan := a.search(g, deadline)
	a.plan = plan
	return ans
}

func optionCards(d *engine.Decision) (out []int) {
	for _, o := range d.Options {
		out = append(out, o.Ref.I)
	}
	return
}

func attackAnswer(d *engine.Decision, ids []int) engine.Answer {
	var a engine.Answer
	for i, o := range d.Options {
		if slices.Contains(ids, o.Ref.I) {
			a.Picks = append(a.Picks, i)
		}
	}
	return a
}

// best plays each answer forward and returns the one that leads to the most. It
// compares two at least, however long that takes: the first may be to do nothing.
func (a *Player) best(g *engine.Game, tries []engine.Answer, deadline time.Time) engine.Answer {
	best, top := tries[0], -1<<60
	for i, t := range tries {
		if i > 1 && time.Now().After(deadline) {
			break
		}
		if v, _, ok := a.play(g, []engine.Answer{t}); ok && v > top {
			best, top = t, v
			if v >= 1000000-g.S.Turn*100 { // it wins this turn
				break
			}
		}
	}
	return best
}

// asked is a decision that came up while playing a line forward, and the answer
// that instinct gave it.
type asked struct {
	ans  engine.Answer
	alts []engine.Answer // the other answers worth trying, for the first of them
	some *several        // that one, if it takes several picks
}

// several is a choice of more than one thing, such as "discard any number of
// cards". There are far too many combinations to try each.
type several struct {
	d    *engine.Decision
	idx  []int // the options, best first
	line []engine.Answer
	from engine.Answer // where to start
	v    int           // and what that led to
}

func choosesSeveral(g *engine.Game, d *engine.Decision) *several {
	if d.Kind != "choose" || d.Max < 2 || d.Why == "order" || d.Why == "pile" {
		return nil
	}
	return &several{d: d, idx: ranked(g, d)}
}

// climb looks for better picks one at a time: it adds an option, or takes one
// away, and keeps that if it leads to more, until nothing does.
func (c *several) climb(weigh func([]engine.Answer) (int, bool)) {
	picks, top := slices.Clone(c.from.Picks), c.v
	for better := true; better; {
		better = false
		for _, i := range c.idx {
			var next []int
			if at := slices.Index(picks, i); at >= 0 {
				next = slices.Delete(slices.Clone(picks), at, at+1)
			} else {
				next = slices.Clone(picks)
				if len(next) == c.d.Max { // in the place of the worst
					for k := len(c.idx) - 1; k >= 0; k-- {
						if at := slices.Index(next, c.idx[k]); at >= 0 {
							next = slices.Delete(next, at, at+1)
							break
						}
					}
				}
				next = append(next, i)
			}
			a := engine.Answer{Picks: next}
			if c.d.Check(a) != nil {
				continue
			}
			v, ok := weigh(append(slices.Clone(c.line), a))
			if ok && v > top {
				picks, top, better = next, v, true
			}
		}
	}
}

// play answers the current decision and the ones after it in the same step with
// line, falls back to instinct, and scores where that leads: the end of the
// opponent's next turn, with neither side casting anything more.
func (a *Player) play(g *engine.Game, line []engine.Answer) (value int, more []asked, ok bool) {
	f := g.Fork()
	n, first := 0, true
	luck := 0
	f.Agent = func(d *engine.Decision) engine.Answer {
		luck += a.picks(f, d)
		if first {
			n++
			if n <= len(line) {
				if d.Check(line[n-1]) == nil {
					return line[n-1]
				}
				return engine.Answer{Cancel: true}
			}
			ans := instinct(f, d)
			if d.Player == a.Seat {
				q := asked{ans: ans}
				if len(more) == 0 {
					q.alts = alternatives(f, d)
					q.some = choosesSeveral(f, d)
				}
				more = append(more, q)
			}
			return ans
		}
		return instinct(f, d)
	}
	if !f.StepSim() {
		return 0, nil, false
	}
	first = false
	f.ClearAnswers()
	f.Skip = true
	end := f.S.Turn + len(f.S.Foes(a.Seat))
	if f.S.Active != a.Seat { // until it is its own turn
		end = f.S.Turn
		for p := f.S.After(f.S.Active); p != a.Seat && p != f.S.Active; p = f.S.After(p) {
			end++
		}
	}
	start := time.Now()
	guesses := 2
	for i := 0; i < 600 && !f.S.Over && f.S.Turn <= end; i++ {
		// On a crowded table, judge what there is so far, but not an attack before
		// it has done its damage.
		fought := g.D.Kind != "attack" || f.S.Turn > g.S.Turn || f.S.Phase >= engine.Main2
		if i%8 == 7 && fought && time.Since(start) > 2*a.Budget {
			break
		}
		if !stepWisely(f, &guesses) {
			return 0, more, false
		}
	}
	return score(f, a.Seat) + luck, more, true
}

// picks is what it adds to choose the card that the other player loses from a
// hand not seen yet, where all cards still look alike.
func (a *Player) picks(g *engine.Game, d *engine.Decision) int {
	if d.Player == a.Seat && len(d.Options) > 0 && (d.Why == "surveil" || d.Why == "scry") {
		return look + 5*(len(d.Options)-1)
	}
	if d.Player != a.Seat || d.Max < 1 || d.Why != "take" && d.Why != "search" {
		return 0
	}
	for _, o := range d.Options {
		if o.Ref == nil || o.Ref.K != "c" {
			return 0
		}
		if c := &g.S.Cards[o.Ref.I]; c.Zone != engine.Hand || c.Owner == a.Seat || c.Def != "" {
			return 0
		}
	}
	return pickOf(len(d.Options))
}

// declined says whether instinct takes as little as it may of a choice of
// several things that could well be worth having.
func declined(d *engine.Decision, a engine.Answer) bool {
	switch d.Why {
	case "target", "scry", "surveil", "order", "pile":
		return false
	}
	return d.Kind == "choose" && d.Max > 1 && d.Min < d.Max && len(a.Picks) == d.Min
}

// stepWisely runs one step of a simulation on instinct. For the first few choices
// that instinct declines, such as the modes of Rankle or what to discard to
// Indominus Rex, it looks at what each option leads to once the stack is empty.
func stepWisely(f *engine.Game, guesses *int) bool {
	if *guesses == 0 || len(f.S.Stack)+len(f.S.Waiting) == 0 {
		return f.StepSim()
	}
	was := f.S.Clone()
	var line []engine.Answer // what was answered in this step before that choice
	var hard *several
	usual := f.Agent
	f.Agent = func(d *engine.Decision) engine.Answer {
		ans := usual(d)
		if hard == nil {
			if declined(d, ans) {
				hard = &several{d: d, idx: ranked(f, d), from: ans}
			} else {
				line = append(line, ans)
			}
		}
		return ans
	}
	ok := f.StepSim()
	f.Agent = usual
	if hard == nil {
		return ok
	}
	*guesses--
	hard.line = line
	run := func(line []engine.Answer) *engine.Game {
		h := &engine.Game{DB: f.DB, S: was.Clone(), Skip: true}
		n := 0
		h.Agent = func(d *engine.Decision) engine.Answer {
			if n++; n <= len(line) {
				if d.Check(line[n-1]) != nil {
					return engine.Answer{Cancel: true}
				}
				return line[n-1]
			}
			return instinct(h, d)
		}
		if !h.StepSim() {
			return nil
		}
		n = len(line)
		return h
	}
	best, top := []engine.Answer(nil), -1<<60
	weigh := func(line []engine.Answer) (int, bool) {
		h := run(line)
		if h == nil {
			return 0, false
		}
		for i := 0; i < 12 && !h.S.Over && len(h.S.Stack)+len(h.S.Waiting) > 0; i++ {
			if !h.StepSim() {
				return 0, false
			}
		}
		v := score(h, hard.d.Player)
		if v > top {
			best, top = line, v
		}
		return v, true
	}
	if v, ok := weigh(append(slices.Clone(line), hard.from)); ok {
		hard.v = v
		hard.climb(weigh)
	}
	if best != nil {
		if h := run(best); h != nil {
			f.S = h.S
			return true
		}
	}
	return ok
}

// search tries every option of a decision and, for spells, the choices that
// follow: modes, targets, X and optional costs.
func (a *Player) search(g *engine.Game, deadline time.Time) (engine.Answer, []engine.Answer) {
	d := g.D
	best, top := []engine.Answer{instinct(g, d)}, -1<<60
	sims := 0
	late := func() bool { return sims > 0 && (sims >= 400 || time.Now().After(deadline)) }
	weigh := func(line []engine.Answer, bonus int) (int, []asked, bool) {
		if late() {
			return 0, nil, false
		}
		sims++
		v, more, ok := a.play(g, line)
		if !ok {
			return 0, nil, false
		}
		if v += bonus; v > top {
			top = v
			best = slices.Clone(line)
			for _, m := range more {
				best = append(best, m.ans)
			}
		}
		return v, more, true
	}
	// Choices of several things wait until everything else has had its turn.
	type later struct {
		*several
		bonus int
	}
	var climbs []later
	var try func(line []engine.Answer, bonus, depth int)
	try = func(line []engine.Answer, bonus, depth int) {
		v, more, ok := weigh(line, bonus)
		if !ok || depth == 0 || len(more) == 0 {
			return
		}
		if c := more[0].some; c != nil {
			c.line, c.from, c.v = line, more[0].ans, v
			climbs = append(climbs, later{c, bonus})
		}
		for _, alt := range more[0].alts {
			if !same(alt, more[0].ans) {
				try(append(slices.Clone(line), alt), bonus, depth-1)
			}
		}
	}
	if d.Kind == "priority" {
		// Playing a land first is almost always right, and it frees the search
		// to consider everything the land allows.
		if i := bestLand(g, d); i >= 0 {
			return engine.Answer{Picks: []int{i}}, nil
		}
		order := make([]int, len(d.Options))
		for i := range order {
			order[i] = i
		}
		// Pass first, as the baseline; then the most expensive spells.
		slices.SortStableFunc(order[1:], func(x, y int) int { return optionCMC(g, d.Options[y]) - optionCMC(g, d.Options[x]) })
		pass, drawn := -1<<60, -1<<60 // what it is worth to do nothing, and to draw with a planeswalker
		var draw []engine.Answer
		seen := map[string]bool{}
		for _, i := range order {
			o := d.Options[i]
			if o.Act == "mana" || o.Act == "untap" { // spells pay for themselves
				continue
			}
			if o.Act == "cast" { // two copies of a card are one option
				k := o.Label
				if seen[k] {
					continue
				}
				seen[k] = true
			}
			bonus := 0
			if o.Act == "ability" {
				bonus = -12 // so that an ability that does nothing is not repeated forever
			}
			ab := spends(g, o)
			if ab != nil {
				bonus = 0 // it can't be, in the same turn
			}
			was, had := top, best
			if ab != nil && ab.API == "Draw" {
				top = -1 << 60
			}
			try([]engine.Answer{{Picks: []int{i}}}, bonus, 3)
			if o.Act == "pass" {
				pass = top
			} else if ab != nil && ab.API == "Draw" {
				if top > drawn {
					drawn, draw = top, best
				}
				if top < was {
					top, best = was, had
				}
			}
		}
		// What is drawn may be played this turn, so that comes before other spells.
		if drawn > pass && top < 900000 && g.S.Phase <= engine.Main1 && len(best[0].Picks) == 1 && d.Options[best[0].Picks[0]].Act == "cast" {
			return draw[0], draw[1:]
		}
	} else {
		for _, alt := range alternatives(g, d) {
			try([]engine.Answer{alt}, 0, 2)
		}
		if c := choosesSeveral(g, d); c != nil {
			c.from = instinct(g, d)
			if v, _, ok := weigh([]engine.Answer{c.from}, 0); ok {
				c.v = v
				climbs = append(climbs, later{c, 0})
			}
		}
	}
	slices.SortStableFunc(climbs, func(x, y later) int { return y.v - x.v })
	for _, c := range climbs {
		if late() {
			break
		}
		c.climb(func(line []engine.Answer) (int, bool) {
			v, _, ok := weigh(line, c.bonus)
			return v, ok
		})
	}
	return best[0], best[1:]
}

func same(a, b engine.Answer) bool { return slices.Equal(a.Picks, b.Picks) }

func optionCMC(g *engine.Game, o engine.Option) int {
	if o.Act != "cast" || o.Ref == nil {
		return 0
	}
	return g.CMC(o.Ref.I)
}

// alternatives lists the answers worth trying for a decision, instinct's first.
func alternatives(g *engine.Game, d *engine.Decision) []engine.Answer {
	out := []engine.Answer{instinct(g, d)}
	if d.Max != 1 {
		if d.Min == 0 {
			out = append(out, engine.Answer{})
		}
		return out
	}
	if d.Min == 0 {
		out = append(out, engine.Answer{})
	}
	idx := ranked(g, d)
	if d.Why == "x" {
		idx = []int{len(d.Options) - 1, len(d.Options) / 2, 1, 2, 3}
	}
	for _, i := range idx[:min(len(idx), 7)] {
		if x := (engine.Answer{Picks: []int{i}}); d.Check(x) == nil && !same(x, out[0]) {
			out = append(out, x)
		}
	}
	return out
}

func bestLand(g *engine.Game, d *engine.Decision) int {
	best, top := -1, -1
	have := uint8(0)
	s := g.S
	for _, id := range s.Field {
		if s.Cards[id].Ctrl == d.Player {
			have |= g.Def(id).ManaColors()
		}
	}
	want := uint8(0)
	for _, id := range s.Players[d.Player].Hand {
		want |= g.Def(id).Colors
	}
	for i, o := range d.Options {
		if o.Act != "land" {
			continue
		}
		c := g.Def(o.Ref.I).ManaColors()
		v := 1
		for b := uint8(1); b < 32; b <<= 1 {
			if c&want&b != 0 {
				v++
				if have&b == 0 {
					v += 4
				}
			}
		}
		if v > top {
			best, top = i, v
		}
	}
	return best
}

// ranked orders a decision's options from best to worst for the player choosing.
func ranked(g *engine.Game, d *engine.Decision) []int {
	val := make([]int, len(d.Options))
	idx := make([]int, len(d.Options))
	for i, o := range d.Options {
		idx[i] = i
		if o.Ref == nil {
			val[i] = -i
			continue
		}
		switch o.Ref.K {
		case "p":
			val[i] = 60
			if (o.Ref.I == d.Player) == d.Harm {
				val[i] = -200
			}
		case "s":
			val[i] = 100
			for _, it := range g.S.Stack {
				if it.ID == o.Ref.I && it.Ctrl == d.Player {
					val[i] = -100
				}
			}
		default:
			id := o.Ref.I
			c := &g.S.Cards[id]
			if c.Zone == engine.Battlefield {
				val[i] = permanentValue(g, id)
			} else {
				val[i] = cardValue(g, id, c.Owner)
			}
			if d.Why == "target" && c.Zone == engine.Battlefield {
				if (c.Ctrl == d.Player) == d.Harm {
					val[i] = -val[i]
				}
			} else if d.Harm && (c.Owner == d.Player || c.Zone != engine.Hand) {
				val[i] = -val[i] // give up the least, but take the most
			}
		}
	}
	slices.SortStableFunc(idx, func(a, b int) int { return val[b] - val[a] })
	return idx
}

func refWorth(g *engine.Game, id int) int {
	c := &g.S.Cards[id]
	if c.Zone == engine.Battlefield {
		return permanentValue(g, id)
	}
	return cardValue(g, id, c.Owner)
}

func byWorth(g *engine.Game, d *engine.Decision) []int {
	idx := make([]int, len(d.Options))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return refWorth(g, d.Options[b].Ref.I) - refWorth(g, d.Options[a].Ref.I) })
	return idx
}

// instinct answers without looking ahead. Simulations use it for both sides.
func instinct(g *engine.Game, d *engine.Decision) engine.Answer {
	s := g.S
	switch d.Kind {
	case "mulligan":
		lands := 0
		h := s.Players[d.Player].Hand
		for _, id := range h {
			if g.Def(id).Is("Land") {
				lands++
			}
		}
		if s.Players[d.Player].Mulligans < 2 && (lands < 2 || lands > 5) {
			return engine.Answer{Picks: []int{1}}
		}
		return engine.Answer{Picks: []int{0}}
	case "priority":
		return engine.Answer{Picks: []int{0}}
	case "attack":
		return attackAnswer(d, chooseAttackers(g, d.Player, optionCards(d), 3))
	case "block":
		return engine.Answer{Pairs: chooseBlocks(g, d, 0)}
	}
	n := d.Min
	idx := ranked(g, d)
	switch d.Why {
	case "pile": // two that are worth the same, as the other player gets to choose
		var a engine.Answer
		one, two := 0, 0
		for _, i := range byWorth(g, d) {
			if v := refWorth(g, d.Options[i].Ref.I); one <= two {
				a.Picks = append(a.Picks, i)
				one += v
			} else {
				two += v
			}
		}
		return a
	case "pick pile":
		var v [2]int
		for i := range d.Options[:2] {
			for _, id := range d.Options[i].Can {
				v[i] += refWorth(g, id)
			}
		}
		if v[1] > v[0] != d.Harm && v[0] != v[1] {
			return engine.Answer{Picks: []int{1}}
		}
		return engine.Answer{Picks: []int{0}}
	case "x", "number":
		return engine.Answer{Picks: []int{len(d.Options) - 1}}
	case "legend": // the one that has more to it, or can still do more
		best, top := 0, -1<<60
		for i, o := range d.Options {
			id := o.Ref.I
			c := &s.Cards[id]
			v := permanentValue(g, id)
			for _, x := range s.Field {
				if a := s.Cards[x].Att; a != nil && *a == *o.Ref && g.Chars(x).Is("Aura") {
					if s.Cards[x].Ctrl == d.Player {
						v += permanentValue(g, x)
					} else {
						v -= 60
					}
				}
			}
			if c.Used["loyalty"] == 0 && s.Active == d.Player && s.Phase <= engine.Main2 {
				v += 30
			}
			if c.Tapped {
				v -= 12
			}
			if c.Sick && g.Chars(id).Is("Creature") {
				v -= 10
			}
			if v >= top { // the newer of two alike
				best, top = i, v
			}
		}
		return engine.Answer{Picks: []int{best}}
	case "commander to hand": // from there it costs no more than before
		return engine.Answer{Picks: []int{1}}
	case "defender":
		// Planeswalkers first, while there is one the attacker can take down.
		p := 0
		if d.Source != nil {
			p = g.Chars(d.Source.I).P
		}
		best, top := 0, 0
		for i, o := range d.Options {
			if o.Ref != nil && *o.Ref == engine.PlayerRef(prey(g, d.Player)) {
				best = i
				break
			}
		}
		for i, o := range d.Options {
			if o.Ref != nil && o.Ref.K == "c" {
				if n := s.Cards[o.Ref.I].Counters["LOYALTY"]; n > 0 && n <= p && permanentValue(g, o.Ref.I) > top {
					best, top = i, permanentValue(g, o.Ref.I)
				}
			}
		}
		return engine.Answer{Picks: []int{best}}
	case "divide":
		// Just enough for each creature that is meant to die.
		if d.Harm && len(d.Options) > 0 && d.Options[0].Ref != nil && d.Options[0].Ref.K == "c" {
			id := d.Options[0].Ref.I
			left := g.Chars(id).T - s.Cards[id].Dmg
			return engine.Answer{Picks: []int{min(max(left, 1), len(d.Options)) - 1}}
		}
		return engine.Answer{Picks: []int{(len(d.Options) - 1) / 2}}
	case "order":
		var a engine.Answer
		for i := range d.Min {
			a.Picks = append(a.Picks, i)
		}
		return a
	case "scry", "surveil":
		var a engine.Answer
		for i, o := range d.Options {
			if cardValue(g, o.Ref.I, d.Player) < 60 {
				a.Picks = append(a.Picks, i)
			}
		}
		return a
	case "search", "play", "take", "reveal", "copy", "untap", "uncounter", "counter":
		if !d.Harm {
			n = d.Max
		}
	case "target", "proliferate":
		// Optional targets are taken while they are on the right side.
		for n < d.Max && n < len(idx) {
			r := d.Options[idx[n]].Ref
			mine := r.K == "p" && r.I == d.Player || r.K == "c" && s.Cards[r.I].Ctrl == d.Player
			if mine == d.Harm {
				break
			}
			n++
		}
	case "mode":
		n = d.Min
	}
	n = min(max(n, d.Min), d.Max, len(idx))
	return engine.Answer{Picks: slices.Clone(idx[:n])}
}

// Describe names a decision for logs.
func Describe(d *engine.Decision, a engine.Answer) string {
	var l []string
	for _, i := range a.Picks {
		l = append(l, d.Options[i].Label)
	}
	return d.Kind + " " + d.Why + ": " + strings.Join(l, ", ")
}
