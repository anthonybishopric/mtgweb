package engine

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
)

// Option is one thing a player may pick.
type Option struct {
	Label string `json:"label"`
	Act   string `json:"act,omitempty"` // for priority: pass, land, cast, ability
	Ref   *Ref   `json:"ref,omitempty"`
	Key   string `json:"key,omitempty"`
	Side  int    `json:"side,omitempty"` // which face is played
	How   string `json:"how,omitempty"`  // the alternative cost it is cast for
	N     int    `json:"n,omitempty"`
	Can   []int  `json:"can,omitempty"` // for blocks: the attackers this creature can block; for a pile: its cards
	At    []Ref  `json:"at,omitempty"`  // for attacks: what this creature can attack
}

// Decision is a choice the game is waiting for.
type Decision struct {
	Seq     int      `json:"seq"`
	Player  int      `json:"player"`
	Kind    string   `json:"kind"` // mulligan, priority, attack, block, choose
	Why     string   `json:"why,omitempty"`
	Prompt  string   `json:"prompt"`
	Source  *Ref     `json:"src,omitempty"`
	Text    string   `json:"text,omitempty"` // the ability that asks, for a person
	Options []Option `json:"options"`
	Cant    []Cant   `json:"cant,omitempty"` // what there would be to choose besides, for the player to see
	Min     int      `json:"min"`
	Max     int      `json:"max"`
	Cancel  bool     `json:"cancel,omitempty"` // the whole action may be taken back
	Harm    bool     `json:"harm,omitempty"`   // being picked is bad for what is picked
	Any     bool     `json:"any,omitempty"`    // instead of an option it can be the name of any card
	Need    [][2]int `json:"need,omitempty"`   // for blocks: attackers that only so many creatures or more can block
	Among   string   `json:"among,omitempty"`  // and then a search, as in package find, that finds only those that are allowed
}

// Answer picks options by index. Blocks answer with [blocker, attacker] card pairs instead.
type Answer struct {
	Picks  []int    `json:"picks,omitempty"`
	Pairs  [][2]int `json:"pairs,omitempty"`
	At     []Ref    `json:"at,omitempty"` // what each of the attackers picked attacks; it is asked for those without
	Cancel bool     `json:"cancel,omitempty"`
	Name   string   `json:"name,omitempty"` // a card that is none of the options
	By     int      `json:"by,omitempty"`   // set by Submit
}

var (
	ErrIllegal  = errors.New("that choice is not legal")
	ErrCanceled = errors.New("action taken back")
	ErrOver     = errors.New("the game is over")
)

// Game advances a State.
//
// Rules code is ordinary sequential Go that calls ask when a player must
// choose. If no answer is known yet, ask unwinds the step with a panic; Submit
// records the answer, restores the state from the start of the step, and runs
// the step again. Steps are short and deterministic, so replaying one costs
// little and reaches the same question with the answer in hand.
type Game struct {
	DB *DB
	S  *State
	D  *Decision // what the game is waiting for, nil once it is over

	base  *State // the state when the current step began
	ans   []Answer
	guess bool // it is only how a player who can't see everything pictures the game, so it may not add up
	pos   int

	// Agent, if set, answers every decision at once. Simulations use it to
	// avoid unwinding and copying.
	Agent func(*Decision) Answer
	// Tape, if there is one, is told of everything that players do. See Record.
	Tape *Tape
	// Skip makes both players pass whenever they get priority.
	Skip bool

	ch       []Chars      // computed characteristics of permanents, valid while fresh
	live     []live       // static abilities that are working, likewise
	off      map[int]bool // cards off the battlefield whose characteristics are in ch
	sized    map[int]bool // those among them that have had the size that they define for themselves worked out
	fresh    bool
	batch    []Event         // events of this effect, for triggers that look at them together
	leaving  []Ref           // permanents leaving at the same time, which see each other go
	once     map[string]bool // triggers already set off by this batch of events
	actor    int             // who is putting counters on things
	lifting  int             // one more than the card in hand that is about to be cast
	priced   int             // one more than the card whose cost is being worked out before it is cast
	asCast   Cast            // and how it would be cast
	paying   bool            // a cost, which is not an effect
	cycling  bool            // what is being paid for
	busy     map[string]bool // the replacement effects being applied
	mixed    map[int]string  // which cards these were before a library was shuffled in this step
	now      *Item           // what is resolving
	owed     *Item           // what is asking for a cost as it resolves
	owedAt   int             // and which part of it
	had      map[int]Chars   // what had triggers from elsewhere just before hadFor left
	hadFor   Ref
	before   map[int]*Last // what leaves together, as it was before any of it did
	arrivals *[]Event      // what enters together, while it does
	asking   *rctx         // the part of a spell or ability that is being chosen for or carried out
	asked    int           // who made the last choice while it did, plus one
	bared    map[int]bool  // the cards that it has revealed to both players
	declared []int         // who attacks or blocks, while what that costs is paid
	found    bool          // what is moving was found by searching its owner's library
	exhumed  bool          // whether that one comes from a graveyard
	origin   Zone          // where it comes from
	entering int           // the card, plus one, that is about to be on the battlefield
	excess   map[Ref]int   // damage beyond what was lethal, while an effect wants to know
	dealt    int           // how much the last damage came to, after everything that changes it
	sure     bool          // the damage being dealt cannot be prevented
	incoming int           // 1 + the card that is entering: what it does to cards like it does not count for itself yet (614.12)
	linked   []linked      // life to be gained by lifelink once everything that deals damage at once has; not nil meanwhile
}

type needAnswer struct{}
type undo struct{ err error }

type Seat struct {
	Name string
	Deck []string
	Life int
	// Leads are the commanders, which are not in the deck.
	Leads []Lead
	// Art is the pictures of the copies of a card, taken in turn, and under its
	// key that of a token. Without any it has the usual one.
	Art map[string][]string
	// What an adventure adds: cards that begin on the battlefield or in the command
	// zone, more cards in the opening hand or fewer, and mana shards.
	Field, Command []string
	More, Shards   int
}

// picture is that of the next copy of a card.
func (s *Seat) picture(name string, used map[string]int) string {
	l := s.Art[name]
	if len(l) == 0 {
		return ""
	}
	used[name]++
	return l[(used[name]-1)%len(l)]
}

func NewGame(db *DB, seed uint64, seats []Seat, options ...func(*State)) *Game {
	s := &State{Deal: true, Winner: -1, Rng: seed, Setup: len(seats), NextItem: 1, Phase: Untap, Players: make([]Player, len(seats))}
	for _, f := range options {
		f(s)
	}
	g := &Game{DB: db, S: s}
	for p, seat := range seats {
		if seat.Life == 0 {
			seat.Life = 20
		}
		s.Players[p] = Player{Name: seat.Name, Life: seat.Life, Start: seat.Life}
		for n, l := range seat.Art {
			if strings.HasPrefix(n, "token:") && len(l) > 0 {
				if s.Players[p].Tokens == nil {
					s.Players[p].Tokens = map[string]string{}
				}
				s.Players[p].Tokens[n] = l[0]
			}
		}
		used := map[string]int{}
		for _, n := range seat.Deck {
			id := len(s.Cards)
			s.Cards = append(s.Cards, Card{ID: id, Def: n, Art: seat.picture(n, used), Owner: p, Ctrl: p, Base: p, Zone: Library})
			s.Players[p].Library = append(s.Players[p].Library, id)
		}
		s.Players[p].Identity = identity(db, seat.Deck)
		g.lead(p, seat.Leads)
		for _, id := range s.Players[p].Command {
			s.Cards[id].Art = seat.picture(s.Cards[id].Def, used)
		}
		for _, n := range seat.Field {
			g.begin(p, n, Battlefield)
		}
		for _, n := range seat.Command {
			g.begin(p, n, CommandZone)
		}
		s.Players[p].Shards, s.Players[p].Open = seat.Shards, seat.More
		g.shuffle(p)
		g.draw(p, s.Players[p].opening())
	}
	s.Events, s.Waiting = nil, nil
	s.Active = s.rand(len(seats))
	s.First = s.Active
	if len(seats) > 2 {
		s.Due = s.Active
	}
	s.Priority = s.Active
	g.advance()
	return g
}

// opening is the size of an opening hand.
func (p *Player) opening() int { return max(0, 7+p.Open) }

// begin puts a card that is in no deck where it is when the game begins. It does not
// enter, so nothing triggers and it comes with no counters.
func (g *Game) begin(p int, name string, z Zone) {
	s := g.S
	id, d := len(s.Cards), g.DB.Get(name)
	s.Cards = append(s.Cards, Card{ID: id, Def: name, Owner: p, Ctrl: p, Base: p, Zone: z, Token: d.Token})
	if z == CommandZone {
		s.Players[p].Command = append(s.Players[p].Command, id)
		return
	}
	s.Field = append(s.Field, id)
	g.fresh = false
}

// Friendly is an option of a game in which the first mulligan is free for everybody.
func Friendly(s *State) { s.Friendly = true }

// identity is what stands in for a commander's colour identity in a game that
// is played without commanders: the colours of everything in the deck.
func identity(db *DB, deck []string) (c uint8) {
	for _, n := range deck {
		d := db.Get(n)
		if c |= d.Colors; d.Alt != nil {
			c |= d.Alt.Colors
		}
	}
	return
}

// startTurn is what happens once at the very beginning of a turn, before its untap step.
func (g *Game) startTurn() {
	s := g.S
	me := &s.Players[s.Active]
	me.LandsLeft = 1
	me.Turns++
	me.Prev, me.Now = me.Now, s.Turn
	s.Came = nil
	for _, e := range s.Past {
		if e.Mode == "ChangesZone" && e.To == Battlefield {
			s.Came = append(s.Came, *e.Card)
		}
	}
	for i := range s.Players {
		s.Players[i].Burnt = g.burnt(i)
		if g.struck(i) {
			s.Players[i].Struck = s.Turn - 1
		}
	}
	s.Past, s.Combats, s.More, s.Queue, s.Lead = nil, 0, nil, nil, nil
	for i := range s.Players {
		p := &s.Players[i]
		p.SpellsWas, p.LostWas = p.Spells, p.Lost
		p.Drawn, p.DrawnWas, p.Gained, p.Lost, p.Spells, p.Cast, p.Sides, p.Froms, p.Spent = 0, 0, 0, 0, 0, nil, nil, nil, 0
	}
	for i := range s.Cards {
		c := &s.Cards[i]
		c.Did = 0
		if c.Used != nil {
			maps.DeleteFunc(c.Used, func(k string, _ int) bool { return !strings.HasPrefix(k, "once:") })
		}
	}
	g.endEffects(func(e *Effect) bool { return e.Until == "next" && e.By == s.Active })
	s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == "next" && l.Item.Ctrl == s.Active })
	for i := range s.Effects {
		if e := &s.Effects[i]; e.Until == "nextend" && e.By == s.Active {
			e.Until = "eot"
		}
	}
	for i := range s.Lasting {
		if l := &s.Lasting[i]; l.Until == "nextend" && l.Item.Ctrl == s.Active {
			l.Until = "eot"
		}
	}
	g.touch()
	g.trigger(Event{Mode: "TurnBegin", Player: s.Active})
}

// nextDay is whether it is day or night from now on, by the spells of the turn before.
func (g *Game) nextDay() string {
	s := g.S
	for i := range s.Players {
		if p := &s.Players[i]; p.Now == s.Turn-1 && s.Turn > 1 {
			if s.Day == "day" && p.Spells == 0 {
				return "night"
			} else if s.Day == "night" && p.Spells >= 2 {
				return "day"
			}
		}
	}
	return s.Day
}

// untapLimits picks what stays tapped as players can't untap more than so many of a kind.
func (g *Game) untapLimits(can []int) map[int]bool {
	s, hold := g.S, map[int]bool{}
	g.eachStatic("Continuous", func(l *live) {
		f, n, ok := untapAdjust(l.P["AddKeyword"])
		if !ok || !g.about(l, "Affected", PlayerRef(s.Active)) {
			return
		}
		var of []int
		for _, id := range can {
			if !hold[id] && getFilter(f).card(g, id, &l.rc) {
				of = append(of, id)
			}
		}
		if len(of) <= n {
			return
		}
		got := g.chooseCards(s.Active, of, n, n, "untap", l.Def.Name+": choose what to untap", false)
		for _, id := range of {
			hold[id] = !slices.Contains(got, id)
		}
	})
	return hold
}

// untapAdjust reads "UntapAdjust:Land:1", a limit on what a player untaps.
func untapAdjust(k string) (filter string, n int, ok bool) {
	w := strings.Split(k, ":")
	if len(w) != 3 || w[0] != "UntapAdjust" || getFilter(w[1]).err != nil {
		return
	}
	n, err := strconv.Atoi(w[2])
	return w[1], n, err == nil
}

// Version changes whenever a saved game would no longer mean the same thing.
const Version = 4

var ErrVersion = errors.New("this game was saved by an older version and cannot be resumed")

// Saved is everything needed to resume a game.
type Saved struct {
	V    int      `json:"v"`
	Base *State   `json:"base"`
	Ans  []Answer `json:"ans,omitempty"`
}

func (g *Game) Save() ([]byte, error) { return json.Marshal(Saved{Version, g.base, g.ans}) }

func Load(db *DB, b []byte) (*Game, error) {
	var sv Saved
	if err := json.Unmarshal(b, &sv); err != nil {
		return nil, err
	}
	if sv.V != Version || sv.Base == nil {
		return nil, ErrVersion
	}
	return Resume(db, sv), nil
}

func Resume(db *DB, sv Saved) *Game {
	g := &Game{DB: db, S: sv.Base.Clone(), base: sv.Base, ans: sv.Ans}
	g.advance()
	return g
}

// AtStep reports whether the current decision is the first of its step, which
// means S is a complete state that can be simulated from.
func (g *Game) AtStep() bool { return len(g.ans) == 0 }

// Fork returns an independent copy for simulation. It can only be taken at the
// start of a step; mid-step it returns the step's beginning and its answers so far.
func (g *Game) Fork() *Game {
	n := &Game{DB: g.DB, S: g.base.Clone(), base: g.base, ans: slices.Clone(g.ans), D: g.D}
	return n
}

// ask returns the answer to d, or unwinds the step until there is one.
func (g *Game) ask(d Decision) Answer {
	if g.S.Ruled != 0 && d.Player == g.S.Active {
		d.Player = g.S.Ruled - 1
	}
	if g.S.Players[d.Player].Out { // whatever it was, it goes on without them
		a := Answer{}
		for i := range max(0, min(d.Min, len(d.Options))) {
			a.Picks = append(a.Picks, i)
		}
		return a
	}
	if d.Source != nil && d.Source.K != "p" {
		d.Prompt = g.called(d.Prompt, d.Source.I)
		for i, o := range d.Options {
			if l := g.called(o.Label, d.Source.I); l != o.Label {
				d.Options = slices.Clone(d.Options)
				d.Options[i].Label = l
			}
		}
	}
	g.asks(&d)
	if !d.Cancel && !d.Any && len(d.Cant) == 0 && d.Kind == "choose" && d.Why != "order" && (len(d.Options) == 0 || d.Min >= len(d.Options)) {
		a := Answer{} // nothing to choose
		for i := range d.Options {
			a.Picks = append(a.Picks, i)
		}
		return a
	}
	d.Max = max(0, min(d.Max, len(d.Options)))
	d.Min = max(0, min(d.Min, d.Max))
	d.Seq = g.S.Seq*64 + g.pos
	if g.pos < len(g.ans) {
		a := g.ans[g.pos]
		g.pos++
		if a.Cancel {
			panic(undo{ErrCanceled})
		}
		return a
	}
	if g.Agent != nil {
		a := g.Agent(&d)
		if a.Cancel {
			panic(undo{ErrCanceled})
		}
		return a
	}
	g.explain(&d)
	g.D = &d
	panic(needAnswer{})
}

// Check reports whether a is a well-formed answer to d.
func (d *Decision) Check(a Answer) error {
	if a.Cancel {
		if !d.Cancel {
			return ErrIllegal
		}
		return nil
	}
	if d.Kind == "block" {
		seen := map[int]int{}
		for i, p := range a.Pairs {
			ok := false
			for _, o := range d.Options {
				ok = ok || o.Ref.I == p[0] && slices.Contains(o.Can, p[1]) && seen[p[0]] < max(1, o.N)
			}
			if !ok || slices.Contains(a.Pairs[:i], p) {
				return ErrIllegal
			}
			seen[p[0]]++
		}
		return nil
	}
	if a.Name != "" {
		if !d.Any || len(a.Picks) > 0 {
			return ErrIllegal
		}
		return nil
	}
	if len(a.Picks) < d.Min || len(a.Picks) > d.Max {
		return ErrIllegal
	}
	for i, x := range a.Picks {
		if x < 0 || x >= len(d.Options) || slices.Contains(a.Picks[:i], x) {
			return ErrIllegal
		}
	}
	if len(a.At) > 0 && (d.Kind != "attack" || len(a.At) != len(a.Picks)) {
		return ErrIllegal
	}
	for i, r := range a.At {
		if r != (Ref{}) && !slices.Contains(d.Options[a.Picks[i]].At, r) {
			return ErrIllegal
		}
	}
	return nil
}

// Submit answers the current decision and runs the game to the next one. On an
// error the game is still waiting, possibly at the start of the step again.
func (g *Game) Submit(player int, a Answer) error {
	if g.D == nil {
		return ErrOver
	}
	if g.D.Player != player {
		return errors.New("it is not your decision")
	}
	if err := g.D.Check(a); err != nil {
		return err
	}
	g.S = g.base.Clone() // the step may have changed things before it asked
	a.By = player
	g.ans = append(slices.Clone(g.ans), a)
	err := g.advance()
	g.record(Move{Player: player, Answer: &a})
	return err
}

// advance runs steps until a decision is needed, starting with the current step
// again if some of its questions have been answered.
func (g *Game) advance() (err error) {
	first := len(g.ans) > 0
	faults := 0
	g.D = nil
	for n := 0; !g.S.Over; n++ {
		if n > 20000 {
			g.finish(-1, "The game went on forever")
			break
		}
		if !first {
			g.base, g.ans = g.S, nil
			g.S = g.base.Clone()
		}
		first = false
		g.pos = 0
		stop, e := g.guard()
		if e != nil {
			err = e
			g.S, g.ans = g.base.Clone(), nil
			if e == errFault {
				if faults++; g.stepAround(faults) {
					first = false
					continue
				}
			}
			first = true // run it again from the start, now with no answers
			g.pos = 0
			if stop, e = g.guard(); stop {
				return err
			} else if e == errFault {
				g.finish(-1, "The rules engine failed")
			}
			first = false
		}
		if stop {
			return err
		}
	}
	g.base, g.ans = g.S, nil
	return err
}

var errFault = errors.New("that card does not work here")

// stepAround gets past a step that crashed, so that one broken card does not
// end the game: what was resolving is dropped. It reports false if the step was
// a player's own action, which can simply be taken back.
func (g *Game) stepAround(faults int) bool {
	s := g.S
	switch {
	case faults > 5:
		g.finish(-1, "The rules engine failed")
	case len(s.Waiting) > 0:
		s.Waiting = nil
	case s.Passes >= len(s.Around(0)) && len(s.Stack) > 0:
		it := s.Stack[len(s.Stack)-1]
		s.Stack = s.Stack[:len(s.Stack)-1]
		s.Passes, s.Priority = 0, s.first()
		g.event(Event{Mode: "Fizzle", Card: &it.Src, Player: it.Ctrl, Item: it.ID, Text: it.Text})
		if it.Kind == "spell" {
			c := &s.Cards[it.Src.I]
			c.Zone = Graveyard
			s.Players[c.Owner].Grave = append(slices.Clone(s.Players[c.Owner].Grave), c.ID)
		}
	default:
		return false
	}
	return true
}

// guard runs one step, reporting whether it stopped to ask something.
func (g *Game) guard() (stopped bool, err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case needAnswer:
			stopped = true
		case undo:
			err = r.err
		default:
			if g.DB.Fault == nil || g.guess {
				panic(r)
			}
			g.DB.Fault(r, debug.Stack())
			err = errFault
		}
	}()
	g.touch()
	// A question breaks off whatever was going on, so nothing of it may be left.
	g.leaving, g.before, g.batch, g.once, g.had, g.excess = nil, nil, nil, nil, nil, nil
	g.declared, g.linked, g.incoming = nil, nil, 0
	g.entering, g.origin, g.exhumed, g.found, g.cycling = 0, NoZone, false, false, false
	g.step()
	g.flush()
	return false, nil
}

// StepSim runs one step with the Agent answering. It reports false if the agent
// tried something illegal, in which case the state is no longer meaningful.
func (g *Game) StepSim() bool {
	g.pos = 0
	_, err := g.guard()
	return err == nil
}

func (g *Game) finish(winner int, why string) {
	if g.S.Over {
		return
	}
	g.S.Over, g.S.Winner = true, winner
	g.event(Event{Mode: "GameOver", Player: winner, Text: why})
}

func (g *Game) Concede(p int) { g.quit(p, "concede", "conceded") }

// Abandon ends the game for a player who does not come back.
func (g *Game) Abandon(p int) { g.quit(p, "abandon", "left the game") }

func (g *Game) quit(p int, kind, how string) {
	if g.S.Over || g.S.Players[p].Out {
		return
	}
	g.S = g.base.Clone()
	g.S.Players[p].Conceded = true
	g.lose(map[int]string{p: g.S.Players[p].Name + " " + how})
	g.base, g.ans, g.D = g.S, nil, nil
	if !g.S.Over { // the others play on
		g.fresh = false
		g.advance()
	}
	g.record(Move{Kind: kind, Player: p})
}

// SetFull turns stopping at every priority on or off for a player.
func (g *Game) SetFull(p int, on bool) {
	g.base.Players[p].Full, g.S.Players[p].Full = on, on
	g.record(Move{Kind: map[bool]string{true: "full", false: "rest"}[on], Player: p})
}

// step does one indivisible piece of the game.
func (g *Game) step() {
	s := g.S
	g.now, g.owed, g.busy, g.asking, g.arrivals, g.mixed = nil, nil, nil, nil, nil, nil
	if s.Setup > 0 {
		g.openingHand()
		return
	}
	if g.stateBased() || s.Over {
		return
	}
	g.stateTriggers()
	if len(s.Waiting) > 0 {
		g.stackTriggers()
		return
	}
	if !s.Began {
		s.Began = true
		s.Passes, s.Priority = 0, s.first()
		g.beginPhase()
		return
	}
	if s.Passes >= len(s.Around(0)) {
		s.Passes, s.Priority = 0, s.first()
		if len(s.Stack) > 0 {
			g.resolveTop()
		} else {
			g.nextPhase()
		}
		return
	}
	if s.Phase == Untap || s.Phase == Cleanup && len(s.Stack) == 0 {
		s.Passes = len(s.Players) // nobody gets priority
		return
	}
	g.priority(s.Priority)
}

func (g *Game) openingHand() {
	s := g.S
	turns := s.Around(s.Active)
	if s.Setup > len(turns) { // someone left before the game began
		s.Setup = len(turns)
	}
	p := turns[len(turns)-s.Setup]
	pl := &s.Players[p]
	free := ternary(s.Friendly || len(s.Players) > 2, 1, 0)
	if pl.Mulligans < 6 {
		again := ternary(pl.Mulligans < free, "Free mulligan", "Mulligan")
		a := g.ask(Decision{Player: p, Kind: "mulligan", Prompt: "Keep this hand?", Min: 1, Max: 1, Options: []Option{{Label: "Keep"}, {Label: again}}})
		if a.Picks[0] == 1 {
			pl.Mulligans++
			for len(pl.Hand) > 0 {
				g.put(pl.Hand[0], Library, false)
			}
			g.shuffle(p)
			g.draw(p, pl.opening())
			return
		}
	}
	if n := pl.Mulligans - free; n > 0 {
		for _, id := range g.chooseCards(p, pl.Hand, n, n, "bottom", "Put cards on the bottom of your library", true) {
			g.put(id, Library, true)
		}
	}
	s.Setup--
	if s.Setup == 0 {
		s.Turn, s.Phase, s.Began = 1, Untap, false
		s.Waiting = nil
		for _, p := range s.Around(s.Active) {
			for _, id := range slices.Clone(s.Players[p].Hand) {
				if k, ok := g.def(id).kwArg("MayEffectFromOpeningHand"); ok && g.yes(p, "may", "Use "+g.name(id)+" from your opening hand?", g.ref(id), false) {
					it := Item{Kind: "ability", Def: g.def(id).Key, Src: g.ref(id), Ctrl: p, Text: g.name(id)}
					if g.tryParts(&it, g.def(id).Ability("V:"+strings.Split(k, ":")[0])) {
						g.runParts(&it, 0)
					}
				}
			}
		}
	}
}

func (g *Game) beginPhase() {
	s := g.S
	me := &s.Players[s.Active]
	skip := s.Phase == Untap && me.Asleep == s.Turn && s.Turn > 0 || s.Phase != Cleanup && !g.replace(&Event{Mode: "BeginPhase", Player: s.Active, Phase: s.Phase})
	if s.Phase != Untap {
		if skip {
			if s.Phase == BeginCombat {
				s.Phase = EndCombat
			}
			s.Passes = len(s.Players) // the phase is skipped
			return
		}
		until := map[Phase]string{Upkeep: "nextup", End: "nextstep"}[s.Phase]
		if until != "" {
			g.endEffects(func(e *Effect) bool {
				return e.Until == until && e.By == s.Active || e.Until == "anystep" && until == "nextstep"
			})
			s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == until && l.Item.Ctrl == s.Active })
		}
		if s.Phase == Upkeep || s.Phase == End { // there may be more than one
			s.Past = append(s.Past, Event{Mode: "Began", Phase: s.Phase, Player: s.Active, Seq: s.Seq})
		}
		// Untap clears turn-long state below before anything can trigger.
		g.fire(Event{Mode: "Phase", Player: s.Active, Phase: s.Phase})
	}
	switch s.Phase {
	case Untap:
		again := me.Now == s.Turn || len(s.Queue) > 0 // one that was added to the turn
		if !again {
			if s.Day != "" { // whoever's turn it was decides whether night falls
				if d := g.nextDay(); d != s.Day {
					defer g.setDay(d)
				}
			}
			g.startTurn()
		}
		out := g.matching(&rctx{you: s.Active}, "Permanent.YouCtrl+withPhasing", Battlefield)
		g.phaseIn(s.Active)
		g.phaseOut(out)
		untaps := func(id int) bool {
			c := &s.Cards[id]
			return c.Tapped && (c.Ctrl == s.Active || g.anyStatic("UntapOtherPlayer", func(l *live) bool {
				return g.about(l, "ValidCard", g.ref(id)) && l.rc.you == c.Ctrl && (!l.P.has("ValidPlayer") || g.about(l, "ValidPlayer", PlayerRef(s.Active)))
			})) && !(c.Ctrl == s.Active && g.Chars(id).Has(NoUntap|SkipUntap))
		}
		var hold map[int]bool
		if !skip && g.anyStatic("Continuous", func(l *live) bool { return strings.HasPrefix(l.P["AddKeyword"], "UntapAdjust:") }) {
			hold = g.untapLimits(slices.DeleteFunc(slices.Clone(s.Field), func(id int) bool { return !untaps(id) }))
		}
		var stay []int
		for _, id := range slices.Clone(s.Field) {
			if s.Cards[id].Ctrl == s.Active && !again {
				s.Cards[id].Sick = false
			}
			if !skip && !hold[id] && untaps(id) && g.replace(&Event{Mode: "Untap", Card: refp(g.ref(id)), Player: s.Active}) {
				if g.Chars(id).Has(MayStay) {
					stay = append(stay, id)
					continue
				}
				g.untap(id)
			}
		}
		if len(stay) > 0 {
			keep := g.chooseCards(s.Active, stay, 0, len(stay), "stay tapped", "Choose what to leave tapped", true)
			for _, id := range stay {
				if !slices.Contains(keep, id) {
					g.untap(id)
				}
			}
		}
		g.endEffects(func(e *Effect) bool {
			return e.KW&SkipUntap != 0 && s.Cards[e.Ref.I].Ctrl == s.Active || e.Until == "nextuntap" && e.By == s.Active
		})
		s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == "nextuntap" && l.Item.Ctrl == s.Active })
		if !skip { // what waited for this step is over
			g.trigger(Event{Mode: "Phase", Player: s.Active, Phase: Untap})
		}
		g.event(Event{Mode: "Turn", Player: s.Active, N: s.Turn})
	case Upkeep:
		if s.Holder == s.Active+1 {
			g.venture(s.Active, s.Title[1], "undercity")
		}
	case Draw:
		s.Players[s.Active].DrawnWas = s.Players[s.Active].Drawn
		if (s.Turn > 1 || len(s.Players) > 2) && !s.Players[s.Active].Out {
			g.draw(s.Active, 1)
		}
	case Main1:
		g.radiate(s.Active)
	case End:
		if s.Monarch == s.Active+1 {
			g.later(s.Active, s.Title[0], "rules", "V:Monarch", "The monarch draws a card")
		}
	case BeginCombat:
		s.Combats++
	case Attackers:
		g.declareAttackers()
	case Blockers:
		g.declareBlockers()
	case FirstDamage:
		g.combatDamage(true)
	case Damage:
		g.combatDamage(false)
	case Cleanup:
		if n := len(me.Hand) - g.handLimit(s.Active); n > 0 {
			for _, id := range g.chooseCards(s.Active, me.Hand, n, n, "discard", "Discard down to your maximum hand size", true) {
				g.discard(id)
			}
		}
		for _, id := range s.Field {
			if !g.restricted("NoCleanupDamage", id) {
				s.Cards[id].Dmg, s.Cards[id].DT = 0, false
			}
		}
		// Effects on what has since moved are of no more use.
		g.endEffects(func(e *Effect) bool { return e.Until == "eot" || e.Ref.K == "c" && !g.same(e.Ref) })
		g.control() // what waits for control to end this turn sees it
		s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == "eot" })
		g.touch()
	}
}

func (g *Game) nextPhase() {
	s := g.S
	lost := make([]int, len(s.Players))
	for i := range s.Players {
		p := &s.Players[i]
		for c := range p.Pool {
			if s.Phase == Cleanup {
				p.Keep[c] = 0
			} else if s.Phase == EndCombat {
				p.Keep[c] = max(0, p.Keep[c]-p.Fight[c])
			}
			if s.Phase == Cleanup || s.Phase == EndCombat {
				p.Fight[c] = 0
			}
			if p.Keep[c] = min(p.Keep[c], p.Pool[c]); p.Pool[c] > p.Keep[c] && !g.keepsMana(i, 1<<c) {
				lost[i] += p.Pool[c] - p.Keep[c]
				p.Pool[c] = p.Keep[c]
			}
		}
	}
	for i := range s.Players {
		p := &s.Players[i]
		p.Held = slices.DeleteFunc(p.Held, func(h Held) bool {
			out := !(h.Keep && s.Phase != Cleanup && !(h.Fight && s.Phase == EndCombat)) && !g.keepsMana(i, 1<<h.C)
			lost[i] += ternary(out, h.N, 0)
			return out
		})
	}
	g.pooled()
	if slices.Max(lost) > 0 && g.anyStatic("ManaBurn", func(*live) bool { return true }) {
		for i, n := range lost {
			g.loseLife(i, n)
		}
	}
	for i, n := range lost { // "that mana becomes red instead"
		if n > 0 {
			for _, r := range g.replacements(&Event{Mode: "LoseMana", Player: i, N: n}, map[string]bool{}) {
				if r.Body != nil && r.Body.API == "ReplaceMana" {
					k := 5 // colorless
					if c := parseColors(r.Body.P["ReplaceType"]) | colorOf(r.Body.P["ReplaceType"]); c != 0 {
						k = bits.TrailingZeros8(c)
					}
					s.Players[i].Pool[k] += n
					break
				}
			}
		}
	}
	s.Began, s.Taps, s.Added = false, nil, 0
	g.touch()
	was := s.Phase
	defer func() {
		if was < BeginCombat || was == EndCombat || was == Main2 || was == End {
			g.detour(was)
		}
	}()
	switch s.Phase {
	case Attackers:
		if len(s.Attacks) == 0 {
			s.Phase = EndCombat
			return
		}
	case Blockers:
		s.Phase = Damage
		for _, a := range s.Attacks {
			for _, r := range append([]Ref{a.Card}, a.Blockers...) {
				if g.onField(r) && g.Chars(r.I).Has(FirstStrike|DoubleStrike) {
					s.Phase = FirstDamage
				}
			}
		}
		return
	case EndCombat:
		s.Attacks, s.Fell, s.FirstHit = nil, nil, nil
		g.endEffects(func(e *Effect) bool { return e.Until == "eoc" })
		s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == "eoc" })
	case Cleanup:
		s.Phase = Untap
		s.Turn++
		for range 50 {
			before := s.Active
			next, extra := s.After(s.Active), false
			if len(s.Players) > 2 {
				next = s.After(s.Due)
			}
			for _, p := range s.Around(s.Active) {
				if s.Players[p].Extra > 0 {
					s.Players[p].Extra--
					next, extra = p, true
					break
				}
			}
			s.Active = next
			if len(s.Players) > 2 && !extra {
				s.Due = next
			}
			if s.Players[next].Skip > 0 {
				s.Players[next].Skip--
				continue
			}
			if g.replace(&Event{Mode: "BeginTurn", Player: next, Alone: extra}) { // Alone here means "an extra one"
				if s.Bonus = extra; extra {
					s.Players[next].Extras++
					if s.Players[next].Drowsy > 0 {
						s.Players[next].Drowsy--
						s.Players[next].Asleep = s.Turn
					}
				}
				break
			}
			if extra { // turns go on as if it had not been there
				s.Active = before
			}
		}
		me := &s.Players[s.Active]
		s.Ruled, me.Ruler = me.Ruler, 0
		return
	}
	s.Phase++
}

// detour sends the turn to phases that have been added to it.
func (g *Game) detour(after Phase) {
	s := g.S
	var q []Phase
	var with []int
	for _, x := range s.More {
		if x.After == after { // the last to be added comes first
			w := make([]int, len(x.Then))
			w[0] = x.With
			q, with = append(slices.Clone(x.Then), q...), append(w, with...)
		}
	}
	if q != nil {
		if len(s.Queue) == 0 {
			q, with = append(q, s.Phase), append(with, 0)
		}
		s.Queue, s.Lead = append(q, s.Queue...), append(with, s.Lead...)
		s.More = slices.DeleteFunc(slices.Clone(s.More), func(x Extra) bool { return x.After == after })
	}
	if len(s.Queue) > 0 {
		s.Phase = s.Queue[0]
		s.Queue = slices.Clone(s.Queue[1:])
		if len(s.Lead) > 0 {
			s.Added, s.Lead = s.Lead[0], slices.Clone(s.Lead[1:])
		}
	}
}

// keepsMana reports whether a player's unspent mana of a colour stays.
func (g *Game) keepsMana(p int, c uint8) bool {
	return g.anyStatic("UnspentMana", func(l *live) bool {
		t := l.P["ManaType"]
		return g.about(l, "ValidPlayer", PlayerRef(p)) && (t == "" || parseColors(t)&c != 0 || t == "Colorless" && c == Colorless)
	})
}

// called is a text of Forge's with the name of the card in it, and where it says
// so its short one.
func (g *Game) called(s string, id int) string {
	if !strings.Contains(s, "CARDNAME") && !strings.Contains(s, "NICKNAME") && !strings.Contains(s, "EFFECTSOURCE") {
		return s
	}
	return g.def(id).called(s, g.name(id))
}

func (d *CardDef) called(s, n string) string {
	short := d.nick()
	if n != d.Name { // it goes by another name
		short = nick(n)
	}
	return strings.NewReplacer("CARDNAME", n, "NICKNAME", short, "EFFECTSOURCE", n).Replace(s)
}

// nick is how a card's own text calls it: Kiora, the Rising Tide is Kiora.
func (d *CardDef) nick() string {
	s := nick(d.Name)
	if !strings.ContainsAny(d.Name, ",:") && !strings.Contains(strings.ReplaceAll(d.Oracle, d.Name, ""), s) {
		return d.Name // The Infernus is not The
	}
	return s
}

func nick(name string) string {
	if i := strings.IndexAny(name, ",:"); i > 0 {
		return name[:i]
	}
	w := strings.Fields(name)
	if len(w) > 1 && strings.HasSuffix(w[0], ".") { // Dr. Beverly Crusher
		return w[1]
	}
	if len(w) == 0 {
		return name
	}
	return w[0]
}

func (g *Game) name(id int) string {
	for _, e := range g.S.Effects {
		if e.Name != "" && e.Ref == g.ref(id) {
			return e.Name
		}
	}
	if g.S.Cards[id].Zone == Battlefield {
		if n := g.Chars(id).Name; n != "" {
			return n
		}
	}
	return g.def(id).Name
}

// wantsStop decides whether to offer priority. Unless a player asked to stop
// everywhere, the game only stops where people usually act: their own main
// phases and after blocks, and on the other turn at attacks, blocks, the end
// step, and whenever something of the opponent's is on the stack.
func (g *Game) wantsStop(p int) bool {
	s := g.S
	if g.full(p) {
		return true
	}
	if n := len(s.Stack); n > 0 {
		return s.Stack[n-1].Ctrl != p
	}
	if s.Active == p {
		return s.Phase == Main1 || s.Phase == Main2 || s.Phase == Blockers
	}
	return s.Phase == Attackers || s.Phase == Blockers || s.Phase == End
}

// full tells whether whoever decides for a player wants to be asked everywhere.
func (g *Game) full(p int) bool {
	if g.S.Ruled > 0 && p == g.S.Active {
		p = g.S.Ruled - 1
	}
	return g.S.Players[p].Full
}

func (g *Game) priority(p int) {
	s := g.S
	pass := func() { s.Passes++; s.Priority = s.After(p) }
	if g.Skip || !g.wantsStop(p) {
		pass()
		return
	}
	acts := g.Actions(p)
	floats := (s.Players[p].Pool != [6]int{} || len(s.Players[p].Held) > 0) && slices.ContainsFunc(s.Taps, func(t Tap) bool { return t.Player == p })
	if !g.full(p) && !floats && !slices.ContainsFunc(acts, func(o Option) bool { return o.Act != "mana" || o.N == 1 }) {
		pass()
		return
	}
	opts := append([]Option{{Label: "Pass", Act: "pass"}}, acts...)
	if g.Agent == nil { // last, as the computer's games go without them
		opts = append(opts, g.taps(p)...)
	}
	o := opts[g.ask(Decision{Player: p, Kind: "priority", Prompt: g.priorityPrompt(p), Options: opts, Min: 1, Max: 1}).Picks[0]]
	if o.How != "tap" && o.Act != "untap" {
		for i := range s.Taps {
			s.Taps[i].Undo = false
		}
	}
	switch o.Act {
	case "pass":
		pass()
		return
	case "land":
		via := 0 // what lets them play it
		if n, ok := strings.CutPrefix(o.How, "may:"); ok {
			i, _ := strconv.Atoi(n)
			if m := g.permissions(p, o.Ref.I)[i]; m.src >= 0 {
				s.Cards[m.src].Used = bump(s.Cards[m.src].Used, m.key)
				via = m.src + 1
			}
		}
		if n := g.tax(o.Ref.I); n > 0 {
			g.pay(p, o.Ref.I, Cost{Mana: ManaCost{Generic: n}}, true, &spend{id: o.Ref.I, d: g.def(o.Ref.I), a: &Ability{P: Params{}}})
		}
		if m := g.commander(o.Ref.I); m != nil && s.Cards[o.Ref.I].Zone == CommandZone {
			m.Casts++
		}
		g.playLand(p, o.Ref.I, o.Side, via)
	case "cast":
		g.cast(p, o.Ref.I, way{Side: o.Side, How: o.How, Exile: altCosts[o.How].exile}, true)
	case "ability":
		g.activate(p, o.Ref.I, o.Key)
	case "mana":
		if a := g.AbilityOf(o.Ref.I, o.Key); o.How != "" || marked(a) {
			g.tapByHand(p, o)
		} else {
			g.tapForMana(p, o.Ref.I, a)
		}
	case "untap":
		g.untapByHand(p, o)
	case "prepared": // it casts a copy of the spell
		s.Cards[o.Ref.I].mark("prepared", false)
		id := g.newToken(g.side(o.Ref.I, 1).Key, p, Exile)
		s.Cards[id].mark("readied", true)
		g.cast(p, id, way{}, true)
	case "unlock":
		d := g.door(o.Ref.I, o.N)
		g.pay(p, o.Ref.I, g.unlockCost(p, d), true, &spend{id: o.Ref.I, d: d, a: &Ability{P: Params{}}})
		g.unlock(o.Ref.I, o.N)
	case "faceup":
		c, _ := g.faceUpCost(o.Ref.I)
		sp := &spend{id: o.Ref.I, d: g.def(o.Ref.I), a: g.upBy(o.Ref.I)}
		if s.Cards[o.Ref.I].X = 0; c.Mana.X > 0 {
			s.Cards[o.Ref.I].X = g.chooseX(p, *o.Ref, c, sp, true, func(c Cost, _ int) Cost { return c })
		}
		g.pay(p, o.Ref.I, c.withX(s.Cards[o.Ref.I].X), true, sp)
		g.faceUp(o.Ref.I)
	}
	s.Passes, s.Priority = 0, p
}

func (g *Game) priorityPrompt(p int) string {
	s := g.S
	if n := len(s.Stack); n > 0 {
		return "Respond to " + s.Stack[n-1].Text + "?"
	}
	if s.Active == p {
		return "Your " + strings.ToLower(PhaseNames[s.Phase])
	}
	return s.Players[s.Active].Name + "'s " + strings.ToLower(PhaseNames[s.Phase])
}

func refp(r Ref) *Ref { return &r }

func (g *Game) sorceryTime(p int) bool {
	s := g.S
	return s.Active == p && (s.Phase == Main1 || s.Phase == Main2) && len(s.Stack) == 0
}

func (g *Game) playLand(p, id, side, via int) {
	from := g.S.Cards[id].Zone
	g.S.Players[p].LandsLeft--
	g.enter(id, p, enterOpts{side: side})
	g.fire(Event{Mode: "LandPlayed", Card: refp(g.ref(id)), Player: p, From: from, Item: via})
}

// unlockCost is what a player pays to unlock a door.
func (g *Game) unlockCost(p int, d *CardDef) Cost {
	c := Cost{Mana: d.Cost}
	g.eachStatic("ReduceCost", func(l *live) {
		if l.P["ValidSpell"] == "Static.Unlock" && g.about(l, "Activator", PlayerRef(p)) {
			c.Mana.Generic = max(0, c.Mana.Generic-g.amount(&l.rc, l.P.or("Amount", "1")))
		}
	})
	return c
}

// side is the definition of one face of a card.
func (g *Game) side(id, side int) *CardDef {
	d := g.def(id)
	if side == 1 && d.Alt != nil && !d.Back {
		return d.Alt
	}
	return d
}

// Actions lists what a player with priority could do now, other than pass.
func (g *Game) Actions(p int) (out []Option) {
	s := g.S
	pl := &s.Players[p]
	slow := g.sorceryTime(p)
	lands := slow && g.landsLeft(p) > 0
	play := func(id int) {
		for _, w := range g.ways(p, id) {
			d := g.face(id, w)
			o := Option{Label: g.side(id, w.Side).Name, Act: "cast", Ref: refp(g.ref(id)), Side: w.Side, How: w.How}
			if d.Is("Land") {
				if o.Act = "land"; !lands || w.How == "free" || hasAlt(w.How) || g.anyStatic("CantPlayLand", func(l *live) bool {
					return g.about(l, "Player", PlayerRef(p)) && g.about(l, "ValidCard", g.ref(id))
				}) || g.tax(id) > 0 && !g.canPay(p, id, Cost{Mana: ManaCost{Generic: g.tax(id)}}, &spend{id: id, d: d, a: &Ability{P: Params{}}}) {
					continue
				}
			} else {
				more, ok := "", slow || g.fast(p, id, w)
				if !ok && w.How == "" {
					_, more, ok = g.flashCost(p, id, d)
				}
				if !ok || !g.castableWith(p, id, w, "", more) {
					continue
				}
				if l := g.howLabel(p, id, w); l != "" {
					o.Label += " (" + l + ")"
				}
			}
			if n := g.tax(id); n > 0 {
				o.Label += fmt.Sprintf(" (commander tax {%d})", n)
			}
			out = append(out, o)
		}
	}
	for _, id := range slices.Concat(pl.Hand, pl.Command) {
		play(id)
	}
	for q := range s.Players {
		o := &s.Players[q]
		for _, id := range o.Grave {
			play(id)
		}
		for _, id := range o.Exile {
			play(id)
		}
		if n := len(o.Library); n > 0 {
			play(o.Library[n-1])
		}
		if q != p { // Sen Triplets
			for _, id := range o.Hand {
				if len(g.permissions(p, id)) > 0 {
					play(id)
				}
			}
		}
	}
	abils := func(id int, z Zone) {
		var seen []string
		for _, a := range g.Abils(g.Chars(id)) {
			auto := automatic(a)
			if auto && a.Cost.Mana.CMC() == 0 || !zoneIn(a.P.or("ActivationZone", ternary(a.P.is("Forecast"), "Hand", "Battlefield")), z) || !g.canActivate(p, id, a, slow) {
				continue
			}
			cost, sp := g.adjust(p, id, g.def(id), a, g.ownCost(p, id, a), nil), &spend{id: id, d: g.def(id), a: a}
			if a.byTarget() {
				if len(g.withinReach(p, id, a, g.legalTargets(&rctx{src: g.ref(id), you: p, def: a.Def}, a))) == 0 {
					continue
				}
			} else if !g.canPay(p, id, cost, sp) && len(g.insteadOf(p, id, a, nil, sp)) == 0 || !g.targetable(p, id, a, true) {
				continue
			}
			k := g.abilityKey(id, a)
			if slices.Contains(seen, k) {
				continue // the same ability, had twice over
			}
			seen = append(seen, k)
			out = append(out, Option{Label: g.name(id) + ": " + g.abilityText(id, a), Act: ternary(isMana(a), "mana", "ability"), Ref: refp(g.ref(id)), Key: k})
		}
	}
	for i := range s.Lasting { // mana abilities that a player has for a while
		l := &s.Lasting[i]
		for _, k := range l.Abils {
			a, id := g.DB.Get(l.Item.Def).Ability(k), l.Item.Src.I
			if l.Item.Ctrl == p && g.canPay(p, id, a.Cost, &spend{id: id, d: a.Def, a: a}) {
				out = append(out, Option{Label: a.Def.Name + ": " + g.called(describe(a.P, a), id), Act: "mana", Ref: refp(g.ref(id)), Key: a.Def.Key + "|" + k, N: ternary(slow, 1, 0)})
			}
		}
	}
	for _, id := range s.Field {
		if s.Cards[id].Ctrl == p {
			abils(id, Battlefield)
			if w := (way{Side: 1}); s.Cards[id].marked("prepared") && g.def(id).AltMode == "Prepare" && g.castableNow(p, id, w) && (slow || g.fast(p, id, w)) {
				out = append(out, Option{Label: g.side(id, 1).Name, Act: "prepared", Ref: refp(g.ref(id)), Side: 1})
			}
			if slow {
				for _, n := range g.locked(id) {
					if d := g.door(id, n); g.canPay(p, id, g.unlockCost(p, d), &spend{id: id, d: d, a: &Ability{P: Params{}}}) {
						out = append(out, Option{Label: "Unlock " + d.Name, Act: "unlock", Ref: refp(g.ref(id)), N: n})
					}
				}
			}
			if s.Cards[id].Down != 0 {
				if c, ok := g.faceUpCost(id); ok && g.canPay(p, id, c.withX(0), &spend{id: id, d: g.def(id), a: g.upBy(id)}) {
					out = append(out, Option{Label: "Turn " + g.DB.Get(s.Cards[id].Def).Name + " face up", Act: "faceup", Ref: refp(g.ref(id))})
				}
			}
		} else if slices.ContainsFunc(g.def(id).Abils, func(a *Ability) bool { return a.P.has("Activator") }) {
			abils(id, Battlefield)
		}
	}
	for _, id := range pl.Hand {
		abils(id, Hand)
	}
	for _, id := range pl.Grave {
		abils(id, Graveyard)
	}
	for _, id := range pl.Exile {
		abils(id, Exile)
	}
	for _, id := range pl.Command {
		abils(id, CommandZone)
	}
	return
}

// howLabel tells the player which way of casting a card an option is.
func (g *Game) howLabel(p, id int, w way) string {
	switch {
	case w.How == "":
		return ""
	case altCosts[w.How].label != "":
		return altCosts[w.How].label
	case strings.HasPrefix(w.How, "alt:"):
		def, key, _ := strings.Cut(w.How[4:], "|")
		return "for " + strings.TrimPrefix(costText(strings.ReplaceAll(g.DB.Get(def).static(key).P["Cost"], "ConvertedManaCost", strconv.Itoa(g.CMC(id)))), "pay ")
	case strings.HasPrefix(w.How, "may:"):
		i, _ := strconv.Atoi(w.How[4:])
		switch c := g.permissions(p, id)[i].cost; c {
		case "":
			return ""
		case "free":
			return "free"
		default:
			c = strings.NewReplacer("CardManaCost", g.def(id).CostStr, "ConvertedManaCost", strconv.Itoa(g.CMC(id))).Replace(c)
			return "for " + strings.TrimPrefix(costText(c), "pay ")
		}
	}
	return strings.ToLower(w.How)
}

// faceUpCost is what turning a face-down permanent up costs, if it can be.
func (g *Game) faceUpCost(id int) (Cost, bool) {
	c := &g.S.Cards[id]
	d := g.DB.Get(c.Def)
	if d == unknownCard {
		return Cost{}, false
	}
	for _, k := range []string{"Morph", "Megamorph", "Disguise"} {
		if a, ok := d.kwArg(k); ok {
			a, less, _ := strings.Cut(a, ":")
			x, err := d.costOf(a)
			if less, _, _ = strings.Cut(less, ":"); less != "" && err == nil { // "this cost is reduced by"
				x.Mana.Generic = max(0, x.Mana.Generic-g.amount(&rctx{src: g.ref(id), you: c.Ctrl, def: d}, less))
			}
			return x, err == nil
		}
	}
	if c.marked("manifested") && d.Is("Creature") && !d.Cost.None {
		return Cost{Mana: d.Cost}.withX(0), true
	}
	return Cost{}, false
}

// faceUp turns a face-down permanent up.
func (g *Game) faceUp(id int) bool {
	c := &g.S.Cards[id]
	if c.Zone != Battlefield || c.Down == 0 || !g.DB.Get(c.Def).IsPermanent() {
		return false
	}
	_, mega := g.DB.Get(c.Def).kwArg("Megamorph")
	c.Down, c.As = 0, ""
	c.mark("manifested", false)
	g.touch()
	if mega {
		g.addCounters(id, "P1P1", 1)
	}
	e := Event{Mode: "TurnFaceUp", Card: refp(g.ref(id)), Player: c.Ctrl}
	g.replace(&e)
	g.fire(e)
	return true
}

// abilityKey names an activated ability of a card. One that came from another
// card carries that card's name too.
func (g *Game) abilityKey(id int, a *Ability) string {
	if a.Def.Key == g.defKey(id) {
		return a.Key
	}
	return a.Def.Key + "|" + a.Key
}

// AbilityOf finds an ability by the key in an Option.
func (g *Game) AbilityOf(id int, key string) *Ability {
	if d, k, ok := strings.Cut(key, "|"); ok {
		return g.DB.Get(d).Ability(k)
	}
	return g.def(id).Ability(key)
}

func ternary[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}

func (g *Game) canActivate(p, id int, a *Ability, slow bool) bool {
	c := &g.S.Cards[id]
	pw := a.P.is("Planeswalker")
	if !isMana(a) && g.hushed() {
		return false
	}
	if (pw || a.P.is("SorcerySpeed")) && !slow {
		fast := func(l *live) bool {
			return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Caster", PlayerRef(p)) && l.P.has("ValidSA") && g.actOK(l.P["ValidSA"], act{id: id, d: a.Def, a: a, kind: "Activated", by: p}, &l.rc)
		}
		if !g.anyStatic("CastWithFlash", fast) {
			return false
		}
	}
	key := g.abilityKey(id, a)
	if g.Chars(id).Has(Detained) || a.P.is("PowerUp") && c.Used["once:"+key] > 0 || a.P.is("Forecast") && (g.S.Phase != Upkeep || g.S.Active != p || c.Used[key] > 0) ||
		!g.inTime(a.P) {
		return false
	}
	if pw && c.Used["loyalty"] >= g.loyalties(id) || a.P.is("Exhaust") && c.Used["once:"+key] > 0 || a.P.is("Boast") && (c.Did&DidAttack == 0 || c.Used[key] >= g.activations(p, id, a)) {
		return false
	}
	if (a.Cost.Tap && c.Tapped || a.Cost.Untap && !c.Tapped) || (a.Cost.Tap || a.Cost.Untap) && c.Sick && g.Chars(id).Is("Creature") && !g.Chars(id).Has(Haste) && !g.restricted("ActivateAbilityAsIfHaste", id) {
		return false
	}
	rc := &rctx{src: g.ref(id), you: p, def: a.Def}
	if w, ok := a.P["Activator"]; ok {
		// "You" is whoever controls it, whoever may use it.
		if !getFilter(w).player(g, p, &rctx{src: rc.src, you: c.Ctrl, def: a.Def}) {
			return false
		}
	} else if c.Zone == Battlefield && c.Ctrl != p {
		return false
	}
	if n, ok := a.P["ActivationLimit"]; ok && c.Used[key] >= g.amount(rc, n) {
		return false
	}
	if c.Used[key] > 0 && a.Def.Key != g.defKey(id) && g.anyStatic("Continuous", func(l *live) bool { // those of other cards that it has
		n, ok := l.P["GainsAbilitiesLimitPerTurn"]
		return ok && l.src == id && c.Used[key] >= g.amount(&l.rc, n)
	}) {
		return false
	}
	if n, ok := a.P["GameActivationLimit"]; ok && c.Used["once:"+key] >= g.amount(rc, n) {
		return false
	}
	if v, ok := a.P["Activation"]; ok && !conditions[v](g, rc) {
		return false
	}
	if a.P.has("ActivationGameTypes") && len(g.S.Commanders) == 0 {
		return false
	}
	if a.P.is("Special") && a.P.is("AsCast") && !g.DB.Get(c.Def).Is("Instant") && !g.Chars(id).Has(Flash) && !slow {
		return false
	}
	if g.anyStatic("CantBeActivated", func(l *live) bool {
		return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Activator", PlayerRef(p)) && (!l.P.has("Phases") || g.inPhases(l.P["Phases"])) &&
			zoneIn(l.P.or("AffectedZone", "All"), c.Zone) && (!l.P.has("ValidSA") || g.actOK(l.P["ValidSA"], act{id: id, d: a.Def, a: a, kind: "Activated", by: p}, &l.rc))
	}) {
		return false
	}
	return g.presentOK(rc, a.P)
}

// loyalties is how many loyalty abilities of a planeswalker may be used in a turn.
func (g *Game) loyalties(id int) int {
	n := 1
	g.eachStatic("NumLoyaltyAct", func(l *live) {
		if g.about(l, "ValidCard", g.ref(id)) {
			if v, ok := l.P["Twice"]; ok && v == "True" {
				n = max(n, 2)
			}
			n += g.amount(&l.rc, l.P.or("Additional", "0"))
		}
	})
	return n
}

// activations is how often an ability that can be activated once a turn may be.
func (g *Game) activations(p, id int, a *Ability) int {
	n := 1
	g.eachStatic("Activations", func(l *live) {
		if g.about(l, "ValidCard", g.ref(id)) && g.about(l, "ValidPlayer", PlayerRef(p)) && (!l.P.has("PlayerTurn") || g.S.Active == l.rc.you) &&
			g.actOK(l.P["ValidSA"], act{id: id, d: a.Def, a: a, kind: "Activated", by: p}, &l.rc) {
			n = max(n, g.amount(&l.rc, l.P["MinLimit"]))
		}
	})
	return n
}

// inPhases tests a list of phases, in which "A->B" is a range.
func (g *Game) inPhases(list string) bool {
	ph := g.S.Phase
	for _, w := range strings.Split(list, ",") {
		if a, b, ok := strings.Cut(w, "->"); ok {
			if ph >= phaseNamed[a] && ph <= phaseNamed[b] {
				return true
			}
		} else if ph == phaseNamed[w] {
			return true
		}
	}
	return false
}

// byTarget reports whether what has to be given up depends on the target, as in
// "discard a card with mana value X" where X is the target's.
func (a *Ability) byTarget() bool {
	return strings.HasPrefix(a.Def.SVars["X"], "Targeted$") && slices.ContainsFunc(a.Cost.Parts, func(p CostPart) bool { return strings.Contains(p.Filter, "cmcEQX") })
}

// ownCost is the cost of an ability, with X filled in if the card says what it is.
func (g *Game) ownCost(p, id int, a *Ability) Cost {
	if a.P["ManaRestriction"] == "ChosenColor" { // what would be generic has to be of that color
		if c := g.hue(&rctx{src: g.ref(id), you: p, def: a.Def}); c != 0 {
			x := a.Cost
			x.Mana.Pips = slices.Clone(x.Mana.Pips)
			for range x.Mana.Generic {
				x.Mana.Pips = append(x.Mana.Pips, c)
			}
			x.Mana.Generic = 0
			return x
		}
	}
	if a.Cost.Mana.X > 0 && a.Def.setX() {
		return a.Cost.withX(max(0, g.amount(&rctx{src: g.ref(id), you: p, def: a.Def}, "X")))
	}
	return a.Cost
}

// costFor is the cost of such an ability with a target.
func (g *Game) costFor(p, id int, a *Ability, r Ref) Cost {
	it := Item{Def: a.Def.Key, Src: g.ref(id), Ctrl: p, Parts: []Part{{Key: a.Key, Targets: []Ref{r}}}}
	x := g.amount(&rctx{src: it.Src, you: p, def: a.Def, it: &it}, "X")
	c := a.Cost
	c.Parts = slices.Clone(c.Parts)
	for i := range c.Parts {
		c.Parts[i].Filter = strings.ReplaceAll(c.Parts[i].Filter, "cmcEQX", "cmcEQ"+strconv.Itoa(x))
	}
	return c
}

// withinReach are the targets for which such a cost can be paid.
func (g *Game) withinReach(p, id int, a *Ability, rs []Ref) []Ref {
	sp := &spend{id: id, d: g.def(id), a: a}
	return slices.DeleteFunc(slices.Clone(rs), func(r Ref) bool {
		return !g.canPay(p, id, g.adjust(p, id, sp.d, a, g.costFor(p, id, a, r), nil), sp)
	})
}

// aimedByX finds comparisons with X in what an ability may target.
var aimedByX = regexp.MustCompile(`(EQ|LE|GE|LT|GT)X\b`)

// aimedByParent finds what an ability may target if that depends on its previous target.
var aimedByParent = regexp.MustCompile(`\bParentTarget`)

// xCost is the cost that an X in an ability's text is chosen for.
func xCost(a *Ability) Cost {
	if a.Kind == "SP" {
		return Cost{Mana: a.Def.Cost, Parts: a.Cost.Parts}
	}
	return a.Cost
}

// targetableX reports whether there is an X that can be paid for and gives an
// ability something to target, as with "target creature with mana value X".
func (g *Game) targetableX(p, id int, a *Ability, c Cost, need string) bool {
	sp := &spend{id: id, d: g.def(id)}
	if a.Kind != "SP" {
		sp.a = a
	}
	for x := range 30 {
		if y := g.adjust(p, id, sp.d, sp.a, c.withX(x), nil); !g.canPay(p, id, y, sp) && !(sp.a == nil && g.payableGiving(p, id, sp.d, y, sp)) {
			break
		}
		rc := &rctx{src: g.ref(id), you: p, def: a.Def, it: &Item{Src: g.ref(id), Ctrl: p, X: x}}
		if len(g.legalTargets(rc, a)) >= g.amount(rc, need) {
			return true
		}
	}
	return false
}

// inTime reports whether it is one of the phases that a spell or ability is limited to.
func (g *Game) inTime(p Params) bool {
	v, ok := p["ActivationPhases"]
	return (!ok || g.inPhases(v)) && !(p.is("ActivationFirstCombat") && g.S.Combats > 1) &&
		!(p.is("ActivationAfterBlockers") && (g.S.Phase < Blockers || g.S.Phase > EndCombat))
}

// targetable reports whether every required target of an ability has a candidate.
func (g *Game) targetable(p, id int, a *Ability, required bool) bool {
	return g.aimable(p, id, a, nil)
}

// aimable is targetable for something on the stack, whose targets may depend on what set it off.
func (g *Game) aimable(p, id int, a *Ability, it *Item) bool {
	rc := &rctx{src: g.ref(id), you: p, def: a.Def, it: it}
	if a.API == "Charm" {
		n := 0
		for _, m := range a.Modes {
			if g.aimable(p, id, m, it) {
				n++
			}
		}
		if a.P.is("CanRepeatModes") && n > 0 {
			return true
		}
		return n >= g.amount(rc, a.P.or("MinCharmNum", a.P.or("CharmNum", "1")))
	}
	z := g.S.Cards[id].Zone
	self := a.Kind == "SP" && z != StackZone && z != Battlefield // it will not be where it is now; a prepared creature stays
	var sets [][]Ref                                             // the candidates of each single target
	var others []bool                                            // whether it has to be another one than those before it
	var prev *Ability                                            // the part before
	for ; a != nil; prev, a = a, a.Sub {
		if a.P.has("ValidTgts") {
			need := a.P.or("TargetMin", "1")
			if _, err := strconv.Atoi(need); err != nil && a.Cost.hasX(a.Def) {
				continue
			}
			if need == "0" {
				continue
			}
			if prev != nil && prev.P.has("ValidTgts") && aimedByParent.MatchString(a.P["ValidTgts"]) { // what it can target depends on the one before
				n := g.amount(rc, need)
				if !slices.ContainsFunc(g.legalTargets(rc, prev), func(r Ref) bool {
					x, y := *rc, Item{Src: rc.src, Ctrl: p}
					if it != nil {
						y = *it
					}
					y.Parts = []Part{{Key: prev.Key, Targets: []Ref{r}}, {Key: a.Key}}
					x.it, x.part = &y, 1
					return len(g.legalTargets(&x, a)) >= n
				}) {
					return false
				}
				continue
			}
			if c := xCost(a); aimedByX.MatchString(a.P["ValidTgts"]) && c.hasX(a.Def) { // what it can target depends on X
				if !g.targetableX(p, id, a, c, need) {
					return false
				}
			} else {
				ts, n := g.legalTargets(rc, a), g.amount(rc, need)
				if self {
					ts = slices.DeleteFunc(slices.Clone(ts), func(r Ref) bool { return r.K == "c" && r.I == id })
				}
				if len(ts) < n || n > 1 && !fit(g.together(rc, a), nil, ts, n) {
					return false
				}
				if n == 1 {
					sets, others = append(sets, ts), append(others, a.P.is("TargetUnique"))
				}
			}
		}
	}
	return !slices.Contains(others, true) || apart(sets, others, make([]Ref, 0, len(sets)))
}

// apart reports whether each of the sets can give a target that is not among
// those before it, where that is asked.
func apart(sets [][]Ref, others []bool, had []Ref) bool {
	k := len(had)
	if k == len(sets) {
		return true
	}
	if len(sets[k]) >= len(sets) && k == len(sets)-1 {
		return true
	}
	for i, r := range sets[k] {
		if i > len(sets) { // one of so many is as good as another
			break
		}
		if others[k] && slices.Contains(had, r) {
			continue
		}
		if apart(sets, others, append(had, r)) {
			return true
		}
	}
	return false
}

func bump(m map[string]int, k string) map[string]int {
	if m == nil {
		m = map[string]int{}
	}
	m[k]++
	return m
}

func flatten(a *Ability) (out []Part) {
	for ; a != nil; a = a.Sub {
		out = append(out, Part{Key: a.Key})
	}
	return
}

// instead is a cost that can be paid in place of an ability's own.
type instead struct {
	Cost
	text string
}

// insteadOf lists what a player can pay now rather than the cost of an ability.
func (g *Game) insteadOf(p, id int, a *Ability, it *Item, sp *spend) (out []instead) {
	if a.Cost.hasX(a.Def) {
		return
	}
	g.eachStatic("AlternativeCost", func(l *live) {
		if !l.P.has("ValidSA") || !g.about(l, "ValidCard", g.ref(id)) || !g.about(l, "ValidPlayer", PlayerRef(p)) ||
			!g.actOK(l.P["ValidSA"], act{id: id, d: a.Def, a: a, kind: "Activated", by: p}, &l.rc) {
			return
		}
		c, err := l.Def.costOf(l.P["Cost"])
		if c = g.adjust(p, id, g.def(id), a, c, it); err == nil && g.canPay(p, id, c, sp) {
			out = append(out, instead{c, "{" + l.P.or("CostDesc", l.P["Cost"]) + "}"})
			if len(c.Parts) > 0 && !l.P.has("CostDesc") {
				out[len(out)-1].text = costText(l.P["Cost"])
			}
		}
	})
	return
}

func (g *Game) activate(p, id int, key string) {
	s := g.S
	a := g.AbilityOf(id, key)
	d := g.def(id)
	it := Item{Kind: "ability", Def: a.Def.Key, Src: g.ref(id), Ctrl: p, Text: g.name(id), Cast: s.Cards[id].Cast}
	cost := g.ownCost(p, id, a)
	sp := &spend{id: id, d: d, a: a}
	if cost.hasX(a.Def) {
		it.X = g.chooseX(p, it.Src, cost, sp, true, func(c Cost, _ int) Cost { return g.adjust(p, id, d, a, c, nil) })
		cost = cost.withX(it.X)
	}
	g.buildParts(&it, a, true)
	if a.byTarget() && len(it.Parts) > 0 && len(it.Parts[0].Targets) > 0 {
		cost = g.costFor(p, id, a, it.Parts[0].Targets[0])
	}
	if a.Def.xByTargets() {
		cost = cost.withX(g.amount(&rctx{src: it.Src, you: p, it: &it, def: a.Def}, "X"))
	}
	c := &s.Cards[id]
	c.Used = bump(c.Used, key)
	if a.P.is("Planeswalker") {
		c.Used = bump(c.Used, "loyalty")
	}
	if a.P.is("Exhaust") || a.P.is("PowerUp") || a.P.has("GameActivationLimit") {
		c.Used = bump(c.Used, "once:"+key)
	}
	cost = g.adjust(p, id, d, a, cost, &it)
	if other := g.insteadOf(p, id, a, &it, sp); len(other) > 0 {
		i := slices.IndexFunc(other, func(x instead) bool { return x.text == "{0}" })
		if i < 0 && g.canPay(p, id, cost, sp) {
			labels := []string{g.abilityText(id, a)}
			for _, x := range other {
				labels = append(labels, capital(x.text)+" instead")
			}
			if i = g.chooseN(p, "cost", d.Name+": how do you pay?", it.Src, labels); i > 0 {
				cost = other[i-1].Cost
			}
		} else {
			cost = other[max(i, 0)].Cost
		}
	}
	var r receipt
	it.Paid, r = g.payAll(p, id, cost, true, sp)
	it.Mana, it.Srcs, it.Less = r.n, r.srcs, r.less
	if a.P.is("RememberCostMana") {
		n := g.note(it.Src)
		n.Vars = maps.Clone(n.Vars)
		if n.Vars == nil {
			n.Vars = map[string]int{}
		}
		for i, k := range r.each {
			n.Vars["spent:"+manaLetters[i:i+1]] = k
		}
	}
	if a.P.is("Special") { // it does not use the stack
		g.runParts(&it, 0)
		return
	}
	g.push(it)
	n := s.Stack[len(s.Stack)-1].ID
	e := Event{Mode: "Ability", Card: &it.Src, Player: p}
	for _, x := range it.Parts {
		e.Cards = append(e.Cards, x.Targets...)
	}
	if a.P.is("Planeswalker") {
		e.Text = g.abilityText(id, a)
	}
	g.event(e)
	for _, x := range it.Paid {
		if x.K == "c" && x.I != id && s.Cards[x.I].Zone == Exile { // such as for craft, or as evidence
			g.note(g.ref(id)).With = append(slices.Clone(g.notes(g.ref(id)).With), g.ref(x.I))
		}
	}
	for _, k := range []string{"Cycling", "Crew", "Saddle", "Station", "Boast", "Exhaust", "Ninjutsu", "Equip"} {
		if a.P.is(k) {
			for _, x := range it.Paid {
				if k != "Cycling" && k != "Exhaust" && x.K == "c" && s.Cards[x.I].Zone == Battlefield {
					s.Cards[x.I].Did |= DidCrew
				}
			}
			g.fire(Event{Mode: map[string]string{"Cycling": "Cycled", "Crew": "Crewed", "Saddle": "Saddled", "Station": "Stationed"}[k] + ternary(k == "Cycling" || k == "Crew" || k == "Saddle" || k == "Station", "", k),
				Card: refp(g.ref(id)), Player: p, Cards: it.Paid, Item: n, N: it.X})
		}
	}
	if a.P.is("Crew") || a.P.is("Saddle") {
		g.trigger(Event{Mode: ternary(a.P.is("Crew"), "BecomesCrewed", "BecomesSaddled"), Card: refp(g.ref(id)), Player: p, Cards: it.Paid, Seq: s.Seq})
	}
	life := 2 * r.life
	for _, x := range cost.Parts {
		if x.Kind == "PayLife" {
			life += g.amount(&rctx{src: it.Src, you: p, it: &it, def: a.Def}, x.N)
		}
	}
	for _, m := range []string{"AbilityCast", "SpellAbilityCast"} {
		g.trigger(Event{Mode: m, Card: &it.Src, Player: p, Item: n, N: life, Text: key, Seq: s.Seq})
	}
	g.expend(p, r.n)
	g.targeted(s.Stack[len(s.Stack)-1])
}

// expend counts the mana a player has spent this turn.
func (g *Game) expend(p, n int) {
	if n > 0 {
		g.S.Players[p].Spent += n
		g.trigger(Event{Mode: "ManaExpend", Player: p, N: g.S.Players[p].Spent, Item: n})
	}
}

func (g *Game) push(it Item) {
	if len(g.S.Stack) == 0 {
		g.S.Gone = nil
	}
	it.ID = g.S.NextItem
	g.S.NextItem++
	g.S.Stack = append(g.S.Stack, it)
}

// targeted sets off what triggers on becoming a target, ward among it.
func (g *Game) targeted(it Item) {
	var seen []Ref
	crime := false
	for _, part := range it.Parts {
		for _, t := range part.Targets {
			switch t.K {
			case "p":
				crime = crime || t.I != it.Ctrl
			case "c":
				c := &g.S.Cards[t.I]
				crime = crime || c.Zone == Battlefield && c.Ctrl != it.Ctrl || c.Zone == Graveyard && c.Owner != it.Ctrl
			case "s":
				if x := g.item(t); x != nil {
					crime = crime || x.Ctrl != it.Ctrl
				}
			}
		}
	}
	if crime {
		g.fire(Event{Mode: "CommitCrime", Player: it.Ctrl})
	}
	for _, part := range it.Parts {
		for _, t := range part.Targets {
			if t.K != "s" && !slices.Contains(seen, t) {
				seen = append(seen, t)
				g.trigger(Event{Mode: "BecomesTarget", Target: refp(t), Source: &it.Src, Player: it.Ctrl, Item: it.ID, Seq: g.S.Seq*1000 + len(seen)})
			}
		}
	}
	if len(seen) > 0 {
		g.trigger(Event{Mode: "BecomesTargetOnce", Cards: seen, Source: &it.Src, Player: it.Ctrl, Item: it.ID, Seq: g.S.Seq})
	}
}

// buildModes chooses the modes of an ability that has some, and their targets.
func (g *Game) buildModes(it *Item, a *Ability, cancel bool) {
	rc := &rctx{src: it.Src, you: it.Ctrl, it: it}
	hi := g.amount(rc, a.P.or("CharmNum", "1"))
	lo := g.amount(rc, a.P.or("MinCharmNum", a.P.or("CharmNum", "1")))
	var opts []Option
	var modes []*Ability
	for _, m := range a.Modes {
		if g.aimable(it.Ctrl, it.Src.I, m, it) {
			opts = append(opts, Option{Label: modeText(g, it, m), Key: m.Key})
			modes = append(modes, m)
		}
	}
	if a.P.is("Random") {
		for _, i := range g.random(seq(len(modes)), min(hi, len(modes))) {
			g.buildParts(it, modes[i], cancel)
		}
		return
	}
	if v, ok := a.P["ChoiceRestriction"]; ok {
		pre := ternary(v == "ThisGame", "once:M", "M")
		used := g.S.Cards[it.Src.I].Used
		modes = slices.DeleteFunc(slices.Clone(modes), func(m *Ability) bool { return used[pre+m.Key] > 0 })
		if len(modes) == 0 {
			panic(undo{ErrIllegal})
		}
		cant := g.noMode(it, a.Modes, modes, "no legal target")
		for i := range cant {
			if used[pre+a.Modes[cant[i].At].Key] > 0 {
				cant[i].Why = "chosen before"
			}
		}
		opts = nil
		for i, l := range modeLabels(g, it, modes) {
			opts = append(opts, Option{Label: l, N: i})
		}
		i := g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "mode", Prompt: g.name(it.Src.I) + ": choose one", Options: opts, Cant: cant, Min: 1, Max: 1, Source: &it.Src}).Picks[0]
		g.S.Cards[it.Src.I].Used = bump(used, pre+modes[i].Key)
		g.buildParts(it, modes[i], cancel)
		return
	}
	if it.Cast.times("Entwine") > 0 {
		lo, hi = len(modes), len(modes)
	}
	if len(modes) < lo && !(a.P.is("CanRepeatModes") && len(modes) > 0) {
		panic(undo{ErrIllegal})
	}
	cant := g.noMode(it, a.Modes, modes, "no legal target")
	if v, ok := a.P["Pawprint"]; ok { // each mode has a price, and there is so much to spend
		for left := g.amount(&rctx{src: it.Src, you: it.Ctrl, it: it}, v); left > 0; {
			var can []*Ability
			var labels []Option
			for i, m := range modes {
				if n, _ := strconv.Atoi(m.P["Pawprint"]); n <= left {
					o := opts[i]
					o.Label = strings.Repeat("🐾", n) + " " + o.Label
					can, labels = append(can, m), append(labels, o)
				}
			}
			cant := g.noMode(it, a.Modes, can, "costs more than is left")
			for i := range cant {
				if m := a.Modes[cant[i].At]; !slices.Contains(modes, m) {
					cant[i].Why = "no legal target"
				}
			}
			if len(can) == 0 {
				break
			}
			i := g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "mode", Prompt: fmt.Sprintf("%s: choose modes (%d left)", g.name(it.Src.I), left), Options: labels, Cant: cant, Max: 1, Cancel: cancel && left == 5, Source: &it.Src}).Picks
			if len(i) == 0 || len(can) == 0 {
				break
			}
			n, _ := strconv.Atoi(can[i[0]].P["Pawprint"])
			left -= max(1, n)
			g.buildParts(it, can[i[0]], cancel)
		}
		return
	}
	if a.P.is("CanRepeatModes") {
		for n := 0; n < hi; n++ {
			i := g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "mode", Prompt: fmt.Sprintf("%s: choose (%d of %d)", g.name(it.Src.I), n+1, hi), Options: opts, Cant: cant, Min: ternary(n < lo, 1, 0), Max: 1, Cancel: cancel, Source: &it.Src}).Picks
			if len(i) == 0 {
				break
			}
			g.buildParts(it, modes[i[0]], cancel)
		}
		return
	}
	picks := g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "mode", Prompt: g.name(it.Src.I) + ": choose", Options: opts, Cant: cant, Min: lo, Max: hi, Cancel: cancel, Source: &it.Src}).Picks
	picks = slices.Sorted(slices.Values(picks))
	for _, i := range picks {
		g.buildParts(it, modes[i], cancel)
	}
}

// buildParts chooses modes and targets, in the order they are written.
func (g *Game) buildParts(it *Item, a *Ability, cancel bool) {
	if a.API == "Charm" {
		n := len(it.Parts)
		g.buildModes(it, a, cancel)
		if len(it.Parts) > n {
			g.trigger(Event{Mode: "FacesDilemma", Player: it.Ctrl})
		}
		return
	}
	defer func(was *rctx) { g.asking = was }(g.asking)
	for ; a != nil; a = a.Sub {
		part := Part{Key: a.Key}
		it.Parts = append(it.Parts, part)
		if !a.P.has("ValidTgts") {
			continue
		}
		rc := &rctx{src: it.Src, you: it.Ctrl, it: it, part: len(it.Parts) - 1}
		if a.P["Condition"] == "Kicked" && !conditions["Kicked"](g, rc) {
			continue
		}
		g.asking = rc
		lo, hi := g.amount(rc, a.P.or("TargetMin", "1")), g.amount(rc, a.P.or("TargetMax", "1"))
		cand := g.legalTargets(rc, a)
		if a.byTarget() && it.Kind == "ability" {
			cand = g.withinReach(it.Ctrl, it.Src.I, a, cand)
		}
		who := it.Ctrl
		for _, r := range g.single(rc, g.defined(rc, a.P["TargetingPlayer"]), "Which player chooses the target?") {
			who = r.I
		}
		if a.P.is("TargetingPlayerControls") {
			cand = slices.DeleteFunc(cand, func(r Ref) bool { return r.K != "c" || g.S.Cards[r.I].Ctrl != who })
		}
		if a.P.is("TargetUnique") {
			for _, q := range it.Parts[:len(it.Parts)-1] {
				cand = slices.DeleteFunc(cand, func(r Ref) bool { return slices.Contains(q.Targets, r) })
			}
		}
		total := 0
		if v, ok := a.P["DividedAsYouChoose"]; ok {
			total = g.amount(rc, v)
			hi = min(hi, total)
		}
		if len(cand) < lo {
			panic(undo{ErrIllegal})
		}
		prompt := g.called(a.P.or("TgtPrompt", "Choose a target"), it.Src.I)
		if a.API == "MoveCounter" && lo == 2 {
			prompt += " (first the one they leave, then the one they go to)"
		}
		pick := func(cand []Ref, lo, hi int) []Ref {
			opts := make([]Option, len(cand))
			for i := range cand {
				opts[i] = Option{Label: g.refName(cand[i]), Ref: &cand[i]}
			}
			var out []Ref
			for _, i := range g.ask(Decision{Player: who, Kind: "choose", Why: "target", Prompt: g.name(it.Src.I) + ": " + prompt, Options: opts,
				Min: lo, Max: hi, Cancel: cancel, Harm: harmful(a), Source: &it.Src}).Picks {
				out = append(out, cand[i])
			}
			return out
		}
		var ts []Ref
		together := g.together(rc, a)
		switch {
		case a.P.is("TargetsAtRandom"):
			for _, i := range g.random(seq(len(cand)), min(hi, len(cand))) {
				ts = append(ts, cand[i])
			}
		case together == nil:
			if hi > 0 {
				ts = pick(cand, lo, hi)
			}
		default: // which targets are legal depends on those already chosen
			for len(ts) < hi {
				cand = slices.DeleteFunc(slices.Clone(cand), func(r Ref) bool { return slices.Contains(ts, r) || !together(ts, r) })
				if len(cand) == 0 {
					break
				}
				one := pick(cand, ternary(len(ts) < lo, 1, 0), 1)
				if len(one) == 0 {
					break
				}
				ts = append(ts, one...)
			}
			if len(ts) < lo && !a.P.is("TargetsForEachPlayer") {
				panic(undo{ErrIllegal})
			}
		}
		it.Parts[len(it.Parts)-1].Targets = ts
		if total > 0 {
			it.Parts[len(it.Parts)-1].Div = g.divide(it, it.Parts[len(it.Parts)-1].Targets, total, cancel)
		}
	}
}

func seq(n int) (out []int) {
	for i := range n {
		out = append(out, i)
	}
	return
}

// fit reports whether n targets can be found that go together.
func fit(ok func(have []Ref, r Ref) bool, have, from []Ref, n int) bool {
	if ok == nil || len(have) == n {
		return true
	}
	for i, r := range from {
		if ok(have, r) && fit(ok, append(slices.Clip(have), r), from[i+1:], n) {
			return true
		}
	}
	return false
}

// together returns the test for whether a target can join those already chosen,
// or nil if an ability's targets do not depend on each other.
func (g *Game) together(rc *rctx, a *Ability) func(have []Ref, r Ref) bool {
	var tests []func(have []Ref, r Ref) bool
	each := func(param string, ok func(a, b Ref) bool) {
		if a.P.is(param) {
			tests = append(tests, func(have []Ref, r Ref) bool {
				return !slices.ContainsFunc(have, func(x Ref) bool { return !ok(x, r) })
			})
		}
	}
	side := func(r Ref) int {
		if r.K != "c" {
			return r.I
		}
		if c := &g.S.Cards[r.I]; c.Zone != Battlefield {
			return c.Owner
		}
		return g.S.Cards[r.I].Ctrl
	}
	each("TargetsForEachPlayer", func(a, b Ref) bool { return side(a) != side(b) })
	each("TargetsWithDifferentControllers", func(a, b Ref) bool { return side(a) != side(b) })
	each("TargetsWithSameController", func(a, b Ref) bool { return side(a) == side(b) })
	each("TargetsWithDifferentNames", func(a, b Ref) bool { return g.name(a.I) != g.name(b.I) })
	each("TargetsWithDifferentCMC", func(a, b Ref) bool { return g.CMC(a.I) != g.CMC(b.I) })
	each("TargetsWithEqualToughness", func(a, b Ref) bool { return g.Chars(a.I).T == g.Chars(b.I).T })
	each("TargetsWithSameCreatureType", func(a, b Ref) bool {
		return slices.ContainsFunc(g.Chars(a.I).Types, func(t string) bool { return creatureType(t) && g.Chars(b.I).Is(t) })
	})
	each("TargetsWithSameCardType", func(a, b Ref) bool {
		return slices.ContainsFunc(cardTypes, func(t string) bool { return g.Chars(a.I).Is(t) && g.Chars(b.I).Is(t) })
	})
	for k, val := range map[string]func(id int) int{"MaxTotalTargetCMC": g.CMC, "MaxTotalTargetPower": func(id int) int { return g.Chars(id).P }} {
		if v, ok := a.P[k]; ok {
			most := g.amount(rc, v)
			tests = append(tests, func(have []Ref, r Ref) bool {
				sum := val(r.I)
				for _, x := range have {
					sum += val(x.I)
				}
				return sum <= most
			})
		}
	}
	if tests == nil {
		return nil
	}
	return func(have []Ref, r Ref) bool {
		for _, t := range tests {
			if !t(have, r) {
				return false
			}
		}
		return true
	}
}

// divide splits an amount among targets, at least one each.
func (g *Game) divide(it *Item, ts []Ref, total int, cancel bool) (out []int) {
	for i, r := range ts {
		rest := len(ts) - i - 1
		n := total
		if rest > 0 && total > rest+1 {
			var opts []Option
			for k := 1; k <= total-rest; k++ {
				opts = append(opts, Option{Label: strconv.Itoa(k), N: k, Ref: refp(r)})
			}
			n = 1 + g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "divide", Prompt: fmt.Sprintf("%s: how much of %d for %s?", g.name(it.Src.I), total, g.refName(r)),
				Options: opts, Min: 1, Max: 1, Cancel: cancel, Source: &it.Src}).Picks[0]
		} else if rest > 0 {
			n = 1
		}
		total -= n
		out = append(out, n)
	}
	return
}

func (g *Game) refName(r Ref) string {
	switch r.K {
	case "p":
		return g.S.Players[r.I].Name
	case "s":
		for _, it := range g.S.Stack {
			if it.ID == r.I {
				return it.Text
			}
		}
	}
	return g.name(r.I)
}

// harmful guesses whether an effect is bad for its target, so the AI and the
// page know which side to suggest.
func harmful(a *Ability) bool {
	switch a.API {
	case "DealDamage", "Destroy", "Tap", "Discard", "LoseLife", "Sacrifice", "Counter", "Mill", "GainControl", "Fight", "LosesGame", "Poison", "Debuff":
		return true
	case "ChangeZone":
		return a.P["Origin"] == "Battlefield" && !a.P.has("RememberTargets")
	case "Pump", "Animate":
		return strings.HasPrefix(a.P["NumAtt"], "-") || strings.HasPrefix(a.P["NumDef"], "-") || strings.Contains(a.P["KW"], "can't") || a.P.is("IsCurse")
	case "PutCounter":
		return strings.HasPrefix(a.P["CounterType"], "M1") || a.P["CounterType"] == "STUN"
	case "Attach":
		return a.P.has("Curse")
	}
	return a.P.is("IsCurse")
}

// legalTargets lists what an ability node may target.
func (g *Game) legalTargets(rc *rctx, a *Ability) (out []Ref) {
	if rc.def == nil {
		x := *rc
		x.def = a.Def
		rc = &x
	}
	if w, ok := a.P["TargetsWithDefinedController"]; ok && (rc.it != nil || !strings.HasPrefix(w, "Parent")) { // before anything is chosen there may be some
		defer func() {
			who := g.defined(rc, w)
			out = slices.DeleteFunc(out, func(r Ref) bool {
				if r.K != "c" {
					return false
				}
				c := &g.S.Cards[r.I]
				return !slices.Contains(who, PlayerRef(ternary(c.Zone == Battlefield, c.Ctrl, c.Owner)))
			})
		}()
	}
	if w, ok := a.P["TargetsWithSharedCardType"]; ok && rc.it != nil {
		defer func() {
			out = slices.DeleteFunc(out, func(r Ref) bool {
				return r.K != "c" || !slices.ContainsFunc(g.defined(rc, w), func(x Ref) bool {
					return slices.ContainsFunc(cardTypes, func(t string) bool { return g.charsLast(x).Is(t) && g.Chars(r.I).Is(t) })
				})
			})
		}()
	}
	if w, ok := a.P["TargetsWithControllerProperty"]; ok { // no more than there are cards in its controller's graveyard
		defer func() {
			out = slices.DeleteFunc(out, func(r Ref) bool {
				id, p := r.I, 0
				if r.K == "p" {
					return true
				} else if r.K == "s" {
					it := g.item(r)
					id, p = it.Src.I, it.Ctrl
				} else {
					p = g.S.Cards[id].Ctrl
				}
				return ternary(strings.HasPrefix(w, "power"), g.Chars(id).P, g.CMC(id)) > len(g.S.Players[p].Grave)
			})
		}()
	}
	fl := getFilter(a.P["ValidTgts"])
	if t := a.P["TargetType"]; t != "" || a.API == "Counter" {
		for _, it := range g.S.Stack {
			if !g.actOK(ternary(t == "", "Spell", t), g.asAct(&it), rc) || rc.it != nil && rc.it.ID == it.ID && it.ID != 0 || it.Kind == "spell" && it.Src.I == rc.src.I {
				continue
			}
			if v, ok := a.P["TargetValidTargeting"]; ok && !g.itemTargets(it.ID, v, rc) {
				continue
			}
			if fl.card(g, it.Src.I, rc) {
				out = append(out, Ref{K: "s", I: it.ID})
			}
		}
		return
	}
	zs := "Battlefield"
	if a.API == "ChangeZone" && a.P.has("Origin") {
		zs = a.P["Origin"]
	}
	for _, zn := range strings.Split(a.P.or("TgtZone", zs), ",") {
		z := zoneNames[zn]
		for _, id := range g.zoneCards(z) {
			if fl.card(g, id, rc) && g.canTarget(id, rc) {
				if out = append(out, g.ref(id)); z == StackZone {
					out[len(out)-1] = Ref{K: "s", I: g.item(g.ref(id)).ID}
				}
			}
		}
	}
	for p := range g.S.Players {
		if fl.player(g, p, rc) && !g.untargetable(PlayerRef(p), rc) && !g.playerSafe(p, rc.src, rc.you) {
			out = append(out, PlayerRef(p))
		}
	}
	return
}

// untargetable looks for static abilities that stop something from being targeted.
func (g *Game) untargetable(r Ref, rc *rctx) bool {
	if rc.src.K == "c" && r.K == "c" && !slices.Contains([]Zone{Battlefield, StackZone, NoZone}, g.S.Cards[rc.src.I].Zone) {
		for _, x := range g.def(rc.src.I).Statics { // what a spell says about its own target counts only as it is cast
			if x.Mode == "CantTarget" && x.P["EffectZone"] == "Stack" && getFilter(x.P["ValidTarget"]).card(g, r.I, rc) {
				return true
			}
		}
	}
	return g.anyStatic("CantTarget", func(l *live) bool {
		if v, ok := l.P["ValidSA"]; ok {
			x := act{id: rc.src.I, d: g.rcDef(rc), kind: "Activated", by: rc.you}
			if rc.it != nil {
				x = g.asAct(rc.it)
			} else if d := g.def(rc.src.I); d.Spell != nil && g.S.Cards[rc.src.I].Zone != Battlefield {
				x.kind = "Spell"
			}
			if x.a == nil && x.kind != "Spell" {
				x.a = &Ability{P: Params{}}
			}
			if !g.actOK(v, x, &l.rc) {
				return false
			}
		}
		z := Battlefield
		if r.K == "c" {
			z = g.S.Cards[r.I].Zone
		}
		if !zoneIn(l.P.or("AffectedZone", "Battlefield"), z) {
			return false
		}
		return g.about(l, "ValidTarget", r) && g.about(l, "ValidSource", rc.src) && g.about(l, "Activator", PlayerRef(rc.you))
	})
}

// playerSafe reports whether hexproof, shroud or protection keeps something that
// player by controls from targeting player p.
func (g *Game) playerSafe(p int, src Ref, by int) bool {
	kw, text := g.playerKeywords(p)
	return kw&Shroud != 0 || kw&Hexproof != 0 && by != p || g.playerProtected(p, src, text, by != p)
}

// playerProtected reports whether player p has protection from a source or, if
// that is asked for, hexproof from it.
func (g *Game) playerProtected(p int, src Ref, text []string, hexproof bool) bool {
	return src.K == "c" && slices.ContainsFunc(text, func(t string) bool {
		x, ok := protectionFrom(t)
		return ok && (hexproof || !x.hexproof) && g.keepsOff(x, src, &rctx{src: src, you: p})
	})
}

// playerKeywords are the keywords that a player has been given.
func (g *Game) playerKeywords(p int) (kw KW, text []string) {
	for i := range g.S.Effects {
		if e := &g.S.Effects[i]; e.Ref == PlayerRef(p) {
			kw, text = kw|e.KW, append(text, e.Text...)
		}
	}
	g.anyStatic("Continuous", func(l *live) bool {
		if v, ok := l.P["AddKeyword"]; ok && l.P.has("Affected") && g.about(l, "Affected", PlayerRef(p)) && g.staticOn(&l.rc, l.P) {
			k, t, _ := splitKeywords(v)
			kw, text = kw|k, append(text, t...)
		}
		return false
	})
	return
}

func (g *Game) canTarget(id int, rc *rctx) bool {
	if g.untargetable(g.ref(id), rc) {
		return false
	}
	if g.S.Cards[id].Zone != Battlefield {
		return true
	}
	c := g.Chars(id)
	if c.Has(Shroud) || c.Has(Hexproof) && g.S.Cards[id].Ctrl != rc.you && !g.anyStatic("IgnoreHexproof", func(l *live) bool {
		return g.about(l, "Activator", PlayerRef(rc.you)) && g.about(l, "ValidEntity", g.ref(id))
	}) {
		return false
	}
	return !g.protected(id, rc.src, true)
}

// aims are all the targets of a spell or ability, each once.
func (it *Item) aims() (out []Ref) {
	for _, p := range it.Parts {
		for _, r := range p.Targets {
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return
}

// does is the ability that a waiting trigger runs, if it is one of a card.
func (g *Game) does(it *Item) *Ability {
	d, exec := g.DB.Get(it.Def), it.Exec
	if it.TKey != "" {
		exec = d.trigger(it.TKey).Exec
	}
	if exec == "" {
		return nil
	}
	return d.Ability(exec)
}

// orderTriggers lets a player choose how their triggers go on the stack, if there
// are different ones. The question lists them the way they will resolve, which is
// the other way round. Several of the same ability stay together.
func (g *Game) orderTriggers(w []Item) {
	if len(w) < 2 || g.Agent != nil && g.pos >= len(g.ans) { // a simulation keeps them as they are
		return
	}
	type kind struct{ def, key, exec, text string }
	var kinds []kind
	group := map[kind][]Item{}
	var rest []Item // what has no legal target will not get there
	for _, it := range slices.Backward(w) {
		if a := g.does(&it); a != nil && !g.aimable(it.Ctrl, it.Src.I, a, &it) {
			rest = append(rest, it)
			continue
		}
		k := kind{it.Def, it.TKey, it.Exec, it.Text}
		if group[k] == nil {
			kinds = append(kinds, k)
		}
		group[k] = append(group[k], it)
	}
	n := len(kinds)
	if n < 2 || g.pos < len(g.ans) && len(g.ans[g.pos].Picks) != n { // the latter in a game saved before this was asked
		return
	}
	d := Decision{Player: w[0].Ctrl, Kind: "choose", Why: "order", Prompt: "Which of your abilities should resolve first?", Min: n, Max: n}
	for _, k := range kinds {
		it := group[k][0]
		name := g.name(it.Src.I)
		l := g.saying(&rctx{src: it.Src, you: it.Ctrl, def: g.DB.Get(it.Def), it: &it})
		if l == "" {
			l = it.Text
		} else if !strings.Contains(l, name) {
			l = name + ": " + l
		}
		if m := len(group[k]); m > 1 {
			l += fmt.Sprintf(" (%d times)", m)
		}
		d.Options = append(d.Options, Option{Label: l})
	}
	picks := g.ask(d).Picks
	if slices.IsSorted(picks) {
		return // as they were
	}
	var out []Item
	for _, i := range picks {
		out = append(out, group[kinds[i]]...)
	}
	slices.Reverse(out)
	copy(w, append(rest, out...))
}

// stackTriggers puts waiting triggers on the stack, the active player's first.
func (g *Game) stackTriggers() {
	s := g.S
	w := s.Waiting
	s.Waiting = nil
	n := len(s.Players)
	// What strengthens a player's creatures goes under the rest and resolves
	// last, so that it finds the ones the others make: battle cry under the
	// tokens of Hero of Bladehold.
	late := func(it Item) int {
		if it.TKey != "" {
			d := g.DB.Get(it.Def)
			if a := d.Ability(d.trigger(it.TKey).Exec); a != nil && (a.API == "PumpAll" && strings.HasPrefix(a.P.or("NumAtt", a.P["NumDef"]), "+") || a.API == "PutCounterAll" && a.P["CounterType"] == "P1P1") {
				return 0
			}
		}
		return 1
	}
	slices.SortStableFunc(w, func(a, b Item) int {
		return cmp.Or((a.Ctrl-s.Active+n)%n-(b.Ctrl-s.Active+n)%n, late(a)-late(b))
	})
	for i := 0; i < len(w); {
		j := i + 1
		for j < len(w) && w[j].Ctrl == w[i].Ctrl {
			j++
		}
		g.orderTriggers(w[i:j])
		i = j
	}
	for _, it := range w {
		if a := g.does(&it); a != nil && !g.tryParts(&it, a) {
			continue // no legal target
		}
		g.push(it)
		g.event(Event{Mode: "Trigger", Card: &it.Src, Player: it.Ctrl, Text: it.Text, Aims: it.aims()})
		g.targeted(s.Stack[len(s.Stack)-1])
		if it.Trig != nil {
			g.trigger(Event{Mode: "AbilityTriggered", Card: &it.Src, Player: it.Ctrl, Item: s.Stack[len(s.Stack)-1].ID, Seq: s.Seq})
		}
	}
	s.Passes, s.Priority = 0, s.first()
}

func (g *Game) yes(p int, why, prompt string, src Ref, cancel bool) bool {
	return g.ask(Decision{Player: p, Kind: "choose", Why: why, Prompt: prompt, Options: []Option{{Label: "Yes"}, {Label: "No"}}, Min: 1, Max: 1, Source: &src, Cancel: cancel}).Picks[0] == 0
}

func (g *Game) chooseFrom(d Decision, ids []int) (out []int) {
	d.Kind = "choose"
	for _, id := range ids {
		d.Options = append(d.Options, Option{Label: g.name(id), Ref: refp(g.ref(id))})
	}
	ids = slices.Clone(ids)
	for _, i := range g.ask(d).Picks {
		out = append(out, ids[i])
	}
	return
}

func (g *Game) chooseCards(p int, ids []int, lo, hi int, why, prompt string, harm bool) []int {
	return g.chooseFrom(Decision{Player: p, Why: why, Prompt: prompt, Min: lo, Max: hi, Harm: harm}, ids)
}

func modeLabels(g *Game, it *Item, modes []*Ability) (out []string) {
	for _, m := range modes {
		out = append(out, optionText(g, &rctx{src: it.Src, you: it.Ctrl, it: it}, m))
	}
	return
}
