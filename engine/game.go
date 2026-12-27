package engine

import (
	"encoding/json"
	"errors"
	"fmt"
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
	Flash bool   `json:"fb,omitempty"`
	Side  int    `json:"side,omitempty"` // which face is played
	Free  bool   `json:"free,omitempty"` // without paying its mana cost
	N     int    `json:"n,omitempty"`
	Can   []int  `json:"can,omitempty"` // for blocks: the attackers this creature can block
}

// Decision is a choice the game is waiting for.
type Decision struct {
	Seq     int      `json:"seq"`
	Player  int      `json:"player"`
	Kind    string   `json:"kind"` // mulligan, priority, attack, block, choose
	Why     string   `json:"why,omitempty"`
	Prompt  string   `json:"prompt"`
	Source  *Ref     `json:"src,omitempty"`
	Options []Option `json:"options"`
	Min     int      `json:"min"`
	Max     int      `json:"max"`
	Cancel  bool     `json:"cancel,omitempty"` // the whole action may be taken back
	Harm    bool     `json:"harm,omitempty"`   // being picked is bad for what is picked
}

// Answer picks options by index. Blocks answer with [blocker, attacker] card pairs instead.
type Answer struct {
	Picks  []int    `json:"picks,omitempty"`
	Pairs  [][2]int `json:"pairs,omitempty"`
	Cancel bool     `json:"cancel,omitempty"`
	By     int      `json:"by,omitempty"` // set by Submit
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

	base *State // the state when the current step began
	ans  []Answer
	pos  int

	// Agent, if set, answers every decision at once. Simulations use it to
	// avoid unwinding and copying.
	Agent func(*Decision) Answer
	// Skip makes both players pass whenever they get priority.
	Skip bool

	ch      []Chars // computed characteristics of permanents, valid while fresh
	live    []live  // static abilities that are working, likewise
	fresh   bool
	batch   []Event // events of this effect, for triggers that look at them together
	leaving []Ref   // permanents leaving at the same time, which see each other go
}

type needAnswer struct{}
type undo struct{ err error }

type Seat struct {
	Name string
	Deck []string
	Life int
}

func NewGame(db *DB, seed uint64, seats [2]Seat) *Game {
	s := &State{Winner: -1, Rng: seed, Setup: 2, NextItem: 1, Phase: Untap}
	g := &Game{DB: db, S: s}
	for p, seat := range seats {
		if seat.Life == 0 {
			seat.Life = 20
		}
		s.Players[p] = Player{Name: seat.Name, Life: seat.Life}
		for _, n := range seat.Deck {
			id := len(s.Cards)
			s.Cards = append(s.Cards, Card{ID: id, Def: n, Owner: p, Ctrl: p, Base: p, Zone: Library})
			s.Players[p].Library = append(s.Players[p].Library, id)
		}
		g.shuffle(p)
		g.draw(p, 7)
	}
	s.Events, s.Waiting = nil, nil
	s.Active = s.rand(2)
	s.Priority = s.Active
	g.advance()
	return g
}

// Version changes whenever a saved game would no longer mean the same thing.
const Version = 2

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
	if !d.Cancel && d.Kind == "choose" && d.Why != "order" && (len(d.Options) == 0 || d.Min >= len(d.Options)) {
		a := Answer{} // nothing to choose
		for i := range d.Options {
			a.Picks = append(a.Picks, i)
		}
		return a
	}
	d.Max = min(d.Max, len(d.Options))
	d.Min = min(d.Min, d.Max)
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
		seen := map[int]bool{}
		for _, p := range a.Pairs {
			ok := false
			for _, o := range d.Options {
				ok = ok || o.Ref.I == p[0] && slices.Contains(o.Can, p[1])
			}
			if !ok || seen[p[0]] {
				return ErrIllegal
			}
			seen[p[0]] = true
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
	return g.advance()
}

// advance runs steps until a decision is needed, starting with the current step
// again if some of its questions have been answered.
func (g *Game) advance() (err error) {
	first := len(g.ans) > 0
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
			first = true // run it again from the start, now with no answers
			g.pos = 0
			if stop, _ = g.guard(); stop {
				return err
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
			panic(r)
		}
	}()
	g.touch()
	g.leaving, g.batch = nil, nil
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

func (g *Game) Concede(p int) {
	if g.S.Over {
		return
	}
	g.S = g.base.Clone()
	g.S.Players[p].Conceded = true
	g.finish(1-p, g.S.Players[p].Name+" conceded")
	g.base, g.ans, g.D = g.S, nil, nil
}

// SetFull turns stopping at every priority on or off for a player.
func (g *Game) SetFull(p int, on bool) {
	g.base.Players[p].Full, g.S.Players[p].Full = on, on
}

// step does one indivisible piece of the game.
func (g *Game) step() {
	s := g.S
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
		s.Passes, s.Priority = 0, s.Active
		g.beginPhase()
		return
	}
	if s.Passes >= 2 {
		s.Passes, s.Priority = 0, s.Active
		if len(s.Stack) > 0 {
			g.resolveTop()
		} else {
			g.nextPhase()
		}
		return
	}
	if s.Phase == Untap || s.Phase == Cleanup && len(s.Stack) == 0 {
		s.Passes = 2 // nobody gets priority
		return
	}
	g.priority(s.Priority)
}

func (g *Game) openingHand() {
	s := g.S
	p := s.Active
	if s.Setup == 1 {
		p = 1 - p
	}
	pl := &s.Players[p]
	if pl.Mulligans < 6 {
		a := g.ask(Decision{Player: p, Kind: "mulligan", Prompt: "Keep this hand?", Min: 1, Max: 1, Options: []Option{{Label: "Keep"}, {Label: "Mulligan"}}})
		if a.Picks[0] == 1 {
			pl.Mulligans++
			for len(pl.Hand) > 0 {
				g.put(pl.Hand[0], Library, false)
			}
			g.shuffle(p)
			g.draw(p, 7)
			return
		}
	}
	if pl.Mulligans > 0 {
		for _, id := range g.chooseCards(p, pl.Hand, pl.Mulligans, pl.Mulligans, "bottom", "Put cards on the bottom of your library", true) {
			g.put(id, Library, true)
		}
	}
	s.Setup--
	if s.Setup == 0 {
		s.Turn, s.Phase, s.Began = 1, Untap, false
		s.Waiting = nil
	}
}

func (g *Game) beginPhase() {
	s := g.S
	me := &s.Players[s.Active]
	if s.Phase != Untap {
		if e := (Event{Mode: "BeginPhase", Player: s.Active, Phase: s.Phase}); !g.replace(&e) {
			s.Passes = 2 // the phase is skipped
			return
		}
		// Untap clears turn-long state below before anything can trigger.
		g.fire(Event{Mode: "Phase", Player: s.Active, Phase: s.Phase})
	}
	switch s.Phase {
	case Untap:
		me.LandsLeft = 1
		me.Turns++
		for i := range s.Players {
			p := &s.Players[i]
			p.Drawn, p.Gained, p.Lost, p.Spells = 0, 0, 0, 0
		}
		for i := range s.Cards {
			s.Cards[i].Did, s.Cards[i].Used = 0, nil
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
		for _, id := range slices.Clone(s.Field) {
			c := &s.Cards[id]
			if c.Ctrl != s.Active {
				continue
			}
			c.Sick = false
			if c.Tapped && !g.Chars(id).Has(NoUntap|SkipUntap) && g.replace(&Event{Mode: "Untap", Card: refp(g.ref(id)), Player: s.Active}) {
				g.untap(id)
			}
		}
		g.endEffects(func(e *Effect) bool { return e.KW&SkipUntap != 0 && s.Cards[e.Ref.I].Ctrl == s.Active })
		g.event(Event{Mode: "Turn", Player: s.Active, N: s.Turn})
	case Draw:
		if s.Turn > 1 {
			g.draw(s.Active, 1)
		}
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
			s.Cards[id].Dmg, s.Cards[id].DT = 0, false
		}
		g.endEffects(func(e *Effect) bool { return e.Until == "eot" })
		s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == "eot" })
		g.touch()
	}
}

func (g *Game) nextPhase() {
	s := g.S
	for i := range s.Players {
		s.Players[i].Pool = [6]int{}
	}
	s.Began = false
	g.touch()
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
		s.Attacks, s.FirstHit = nil, nil
		g.endEffects(func(e *Effect) bool { return e.Until == "eoc" })
		s.Lasting = slices.DeleteFunc(s.Lasting, func(l Lasting) bool { return l.Until == "eoc" })
	case Cleanup:
		s.Phase = Untap
		s.Turn++
		for _, p := range []int{s.Active, 1 - s.Active} {
			if s.Players[p].Extra > 0 {
				s.Players[p].Extra--
				s.Active = p
				return
			}
		}
		s.Active = 1 - s.Active
		return
	}
	s.Phase++
}

func (g *Game) onField(r Ref) bool {
	c := &g.S.Cards[r.I]
	return r.K == "c" && c.Zone == Battlefield && c.Z == r.Z
}

func (g *Game) ref(id int) Ref { return Ref{K: "c", I: id, Z: g.S.Cards[id].Z} }

func (g *Game) name(id int) string { return g.def(id).Name }

// wantsStop decides whether to offer priority. Unless a player asked to stop
// everywhere, the game only stops where people usually act: their own main
// phases and after blocks, and on the other turn at attacks, blocks, the end
// step, and whenever something of the opponent's is on the stack.
func (g *Game) wantsStop(p int) bool {
	s := g.S
	if s.Players[p].Full {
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

func (g *Game) priority(p int) {
	s := g.S
	pass := func() { s.Passes++; s.Priority = 1 - p }
	if g.Skip || !g.wantsStop(p) {
		pass()
		return
	}
	acts := g.Actions(p)
	if len(acts) == 0 && !s.Players[p].Full {
		pass()
		return
	}
	opts := append([]Option{{Label: "Pass", Act: "pass"}}, acts...)
	o := opts[g.ask(Decision{Player: p, Kind: "priority", Prompt: g.priorityPrompt(p), Options: opts, Min: 1, Max: 1}).Picks[0]]
	switch o.Act {
	case "pass":
		pass()
		return
	case "land":
		g.playLand(p, o.Ref.I, o.Side)
	case "cast":
		g.cast(p, o.Ref.I, way{o.Side, o.Free, o.Flash}, true)
	case "ability":
		g.activate(p, o.Ref.I, o.Key)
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
	return s.Players[1-p].Name + "'s " + strings.ToLower(PhaseNames[s.Phase])
}

func refp(r Ref) *Ref { return &r }

func (g *Game) sorceryTime(p int) bool {
	s := g.S
	return s.Active == p && (s.Phase == Main1 || s.Phase == Main2) && len(s.Stack) == 0
}

// way is how a card is cast: which face, and what for.
type way struct {
	Side  int
	Free  bool
	Flash bool // it is exiled afterwards; from a graveyard, this is flashback
}

func (g *Game) playLand(p, id, side int) {
	g.S.Players[p].LandsLeft--
	g.enter(id, p, enterOpts{side: side})
	g.fire(Event{Mode: "LandPlayed", Card: refp(g.ref(id)), Player: p})
}

// side is the definition of one face of a card.
func (g *Game) side(id, side int) *CardDef {
	d := g.def(id)
	if side == 1 && d.Alt != nil && !d.Back {
		return d.Alt
	}
	return d
}

// ways lists how a player could play a card from where it is, without looking
// at costs or timing.
func (g *Game) ways(p, id int) (out []way) {
	c := &g.S.Cards[id]
	d := g.def(id)
	sides := func(free bool) {
		out = append(out, way{Free: free})
		switch d.AltMode {
		case "Modal", "Split", "Adventure", "Omen":
			if d.Alt != nil {
				out = append(out, way{Side: 1, Free: free})
			}
		}
	}
	may, free := g.playPermission(p, id)
	if c.Zone == Hand && c.Owner == p || may {
		sides(false)
	} else if c.Zone == Exile && c.Adv && c.Owner == p {
		out = append(out, way{})
	}
	if free && !d.Is("Land") {
		sides(true)
	}
	if c.Zone == Graveyard && c.Owner == p {
		if _, ok := d.kwArg("Flashback"); ok {
			out = append(out, way{Flash: true})
		}
	}
	return
}

// castableNow reports whether a card could be cast now, apart from timing.
func (g *Game) castableNow(p, id int, w way) bool {
	d := g.side(id, w.Side)
	if d.Is("Land") || d.Cost.None && !w.Flash && !w.Free {
		return false
	}
	if g.anyStaticOn("CantBeCast", p, id, d, func(l *live) bool {
		if n, ok := l.P["NumLimitEachTurn"]; ok && g.S.Players[p].Spells < g.amount(&l.rc, n) {
			return false
		}
		return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Caster", PlayerRef(p)) && (!l.P.has("Origin") || zoneIn(l.P["Origin"], g.S.Cards[id].Zone)) &&
			(!l.P.is("OnlySorcerySpeed") || !g.sorceryTime(p))
	}) {
		return false
	}
	cost, ok := g.spellCost(p, id, w)
	return ok && g.canPay(p, id, cost, g.manaSources(p, -1)) && (d.Spell == nil || g.targetable(p, id, d.Spell, d.Is("Instant") || d.Is("Sorcery")))
}

// Actions lists what a player with priority could do now, other than pass.
func (g *Game) Actions(p int) (out []Option) {
	s := g.S
	pl := &s.Players[p]
	slow := g.sorceryTime(p)
	lands := slow && g.landsLeft(p) > 0
	play := func(id int) {
		for _, w := range g.ways(p, id) {
			d := g.side(id, w.Side)
			o := Option{Label: d.Name, Act: "cast", Ref: refp(g.ref(id)), Flash: w.Flash, Side: w.Side, Free: w.Free}
			if d.Is("Land") {
				if o.Act = "land"; !lands || w.Free || g.anyStatic("CantPlayLand", func(l *live) bool {
					return g.about(l, "Player", PlayerRef(p)) && g.about(l, "ValidCard", g.ref(id))
				}) {
					continue
				}
			} else {
				if !slow && !d.Is("Instant") && !d.base.Has(Flash) && !g.anyStaticOn("CastWithFlash", p, id, d, func(l *live) bool {
					return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Caster", PlayerRef(p))
				}) || !g.castableNow(p, id, w) {
					continue
				}
				if w.Flash {
					o.Label += " (flashback)"
				} else if w.Free {
					o.Label += " (free)"
				}
			}
			out = append(out, o)
		}
	}
	for _, id := range pl.Hand {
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
	}
	abils := func(id int, z Zone) {
		for _, a := range g.Abils(g.Chars(id)) {
			if a.API == "Mana" || zoneNames[a.P.or("ActivationZone", "Battlefield")] != z || !g.canActivate(p, id, a, slow) {
				continue
			}
			if !g.canPay(p, id, a.Cost, g.manaSources(p, ternary(a.Cost.Tap, id, -1))) || !g.targetable(p, id, a, true) {
				continue
			}
			l := a.P["SpellDescription"]
			if l == "" {
				l = a.API
			}
			out = append(out, Option{Label: g.name(id) + ": " + strings.ReplaceAll(l, "CARDNAME", g.name(id)), Act: "ability", Ref: refp(g.ref(id)), Key: g.abilityKey(id, a)})
		}
	}
	for _, id := range s.Field {
		if s.Cards[id].Ctrl == p {
			abils(id, Battlefield)
		}
	}
	for _, id := range pl.Hand {
		abils(id, Hand)
	}
	for _, id := range pl.Grave {
		abils(id, Graveyard)
	}
	return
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
	if (pw || a.P.is("SorcerySpeed")) && !slow || pw && c.Used["loyalty"] > 0 {
		return false
	}
	if a.Cost.Tap && (c.Tapped || c.Sick && g.Chars(id).Is("Creature") && !g.Chars(id).Has(Haste)) {
		return false
	}
	rc := &rctx{src: g.ref(id), you: p, def: a.Def}
	if n, ok := a.P["ActivationLimit"]; ok && c.Used[g.abilityKey(id, a)] >= g.amount(rc, n) {
		return false
	}
	if g.anyStatic("CantBeActivated", func(l *live) bool {
		return g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Activator", PlayerRef(p)) && !(a.API == "Mana" && strings.Contains(l.P["ValidSA"], "!ManaAbility"))
	}) {
		return false
	}
	return g.presentOK(rc, a.P)
}

// targetable reports whether every required target of an ability has a candidate.
func (g *Game) targetable(p, id int, a *Ability, required bool) bool {
	rc := &rctx{src: g.ref(id), you: p, def: a.Def}
	if a.API == "Charm" {
		n := 0
		for _, m := range a.Modes {
			if g.targetable(p, id, m, true) {
				n++
			}
		}
		return n >= g.amount(rc, a.P.or("MinCharmNum", a.P.or("CharmNum", "1")))
	}
	for ; a != nil; a = a.Sub {
		if a.P.has("ValidTgts") {
			need := a.P.or("TargetMin", "1")
			if _, err := strconv.Atoi(need); err != nil && a.Cost.hasX(a.Def) {
				continue
			}
			if need != "0" && len(g.legalTargets(rc, a)) < g.amount(rc, need) {
				return false
			}
		}
	}
	return true
}

// spellCost is the full cost of casting a card, after increases and reductions.
func (g *Game) spellCost(p, id int, w way) (Cost, bool) {
	d := g.side(id, w.Side)
	c := Cost{Mana: d.Cost}
	if d.Spell != nil {
		// A spell ability's own Cost$ lists additional costs together with the mana cost.
		c.Parts = d.Spell.Cost.Parts
	}
	if w.Free {
		c.Mana = ManaCost{}
	} else if w.Flash {
		s, _ := d.kwArg("Flashback")
		fc, err := parseCost(s)
		if err != nil {
			return c, false
		}
		c = fc
	}
	c.Mana.None = false
	delta := 0
	for _, mode := range []string{"ReduceCost", "RaiseCost"} {
		sign := ternary(mode == "ReduceCost", -1, 1)
		g.anyStaticOn(mode, p, id, d, func(l *live) bool {
			if g.about(l, "ValidCard", g.ref(id)) && g.about(l, "Activator", PlayerRef(p)) && g.staticOn(&l.rc, l.P) {
				delta += sign * g.amount(&l.rc, l.P.or("Amount", "1"))
			}
			return false
		})
	}
	c.Mana.Generic = max(0, c.Mana.Generic+delta)
	return c, true
}

// manaSources lists a player's untapped mana abilities, except those of one card.
func (g *Game) manaSources(p, except int) (out []manaSource) {
	for _, id := range g.S.Field {
		c := &g.S.Cards[id]
		if c.Ctrl != p || id == except {
			continue
		}
		creature := g.Chars(id).Is("Creature")
		first := len(out)
		for _, a := range g.Abils(g.Chars(id)) {
			if a.API != "Mana" || !g.canActivate(p, id, a, false) {
				continue
			}
			u, _ := parseProduced(a.P["Produced"])
			var units []uint8
			for n := g.amount(&rctx{src: g.ref(id), you: p, def: a.Def}, a.P.or("Amount", "1")); n > 0; n-- {
				units = append(units, u...)
			}
			if len(units) == 0 {
				continue
			}
			if len(a.Cost.Parts) > 0 && !g.canPay(p, id, Cost{Parts: a.Cost.Parts}, nil) {
				continue
			}
			rank := 0
			if len(a.Cost.Parts) > 0 {
				rank = 9 // sacrificing is a last resort
			} else if a.Sub != nil {
				rank = 4 // so is a pain land's damage, less so
			}
			if creature {
				rank += 2
			}
			// Free abilities that make as much mana as each other are one source
			// with more colours. Others are alternatives that solveMana picks between.
			if n := len(out) - 1; n >= first && out[n].rank == rank && a.Sub == nil && len(a.Cost.Parts) == 0 && len(out[n].units) == len(units) {
				for i := range units {
					out[n].units[i] |= units[i]
				}
				continue
			}
			out = append(out, manaSource{id, a, units, rank})
		}
	}
	return
}

func (g *Game) canPay(p, src int, c Cost, srcs []manaSource) bool {
	rc := &rctx{src: g.ref(src), you: p}
	for _, part := range c.Parts {
		if part.Kind == "PayLife" {
			if g.S.Players[p].Life < g.amount(rc, part.N) {
				return false
			}
		} else if part.Kind == "SubCounter" {
			if n := g.amount(rc, part.N); g.S.Cards[src].Counters[part.Filter] < n {
				return false
			}
		} else if part.Kind == "AddCounter" || part.Kind == "Discard" && part.Filter == "Hand" {
			continue
		} else if part.Kind == "Crew" {
			n := 0
			for _, x := range g.costCandidates(p, src, part, c.Tap) {
				n += max(0, g.Chars(x).P)
			}
			if n < g.amount(rc, part.N) {
				return false
			}
		} else if part.N == "X" && g.rcDef(rc).payX() {
			continue // it will be chosen
		} else if len(g.costCandidates(p, src, part, c.Tap)) < g.amount(rc, part.N) {
			return false
		}
	}
	_, _, ok := solveMana(c.Mana, g.S.Players[p].Pool, srcs)
	return ok
}

// costCandidates lists the cards that could be used for a sacrifice, discard or similar cost.
func (g *Game) costCandidates(p, src int, part CostPart, tapping bool) (out []int) {
	pl := &g.S.Players[p]
	if part.Filter == "CARDNAME" || part.Filter == "NICKNAME" {
		want := map[string]Zone{"Sac": Battlefield, "Return": Battlefield, "Discard": Hand, "ExileFromGrave": Graveyard, "ExileFromHand": Hand, "Exile": Battlefield}[part.Kind]
		if g.S.Cards[src].Zone == want {
			return []int{src}
		}
		return nil
	}
	var from []int
	switch part.Kind {
	case "Sac":
		from = g.sacrificeable(g.S.Field, p)
	case "Return", "tapXType", "Exile", "Crew":
		from = g.S.Field
	case "Discard", "ExileFromHand":
		from = pl.Hand
		if part.Filter == "Random" || part.Filter == "Hand" {
			return slices.Clone(from)
		}
	case "ExileFromGrave":
		from = pl.Grave
	}
	fl := getFilter(strings.ReplaceAll(part.Filter, ";", ","))
	rc := &rctx{src: g.ref(src), you: p}
	for _, id := range from {
		c := &g.S.Cards[id]
		if c.Ctrl != p || !fl.card(g, id, rc) || (part.Kind == "tapXType" || part.Kind == "Crew") && (c.Tapped || tapping && id == src) {
			continue
		}
		out = append(out, id)
	}
	return
}

// pay pays a cost or undoes the action. It returns the cards given up.
func (g *Game) pay(p, src int, c Cost, cancel bool) (paid []Ref) {
	rc := &rctx{src: g.ref(src), you: p}
	name := g.name(src)
	if c.Mana.CMC() > 0 {
		g.payMana(p, c.Mana, ternary(c.Tap, src, -1))
	}
	if c.Tap {
		g.tap(src)
	}
	for _, part := range c.Parts {
		n := g.amount(rc, part.N)
		switch part.Kind {
		case "PayLife":
			g.loseLife(p, n)
			continue
		case "SubCounter":
			g.addCounters(src, part.Filter, -n)
			continue
		case "AddCounter":
			g.addCounters(src, part.Filter, n)
			continue
		case "Crew":
			for sum := 0; sum < n; {
				id := g.chooseFrom(Decision{Player: p, Why: "crew", Prompt: fmt.Sprintf("%s: tap creatures with total power %d or more (%d so far)", name, n, sum), Min: 1, Max: 1, Cancel: cancel, Source: refp(g.ref(src))},
					slices.DeleteFunc(g.costCandidates(p, src, part, c.Tap), func(id int) bool { return g.Chars(id).P <= 0 }))[0]
				sum += g.Chars(id).P
				g.tap(id)
			}
			continue
		}
		cand := g.costCandidates(p, src, part, c.Tap)
		if part.Filter == "Hand" {
			n = len(cand)
		} else if part.Filter == "Random" {
			cand = g.random(cand, n)
		}
		if len(cand) < n {
			panic(undo{ErrIllegal})
		}
		if len(cand) == 1 && cand[0] == src || len(cand) > n {
			verb := map[string]string{"Sac": "Sacrifice", "Discard": "Discard", "Return": "Return", "ExileFromGrave": "Exile", "ExileFromHand": "Exile", "Exile": "Exile", "tapXType": "Tap"}[part.Kind]
			if len(cand) > n {
				cand = g.chooseFrom(Decision{Player: p, Why: strings.ToLower(verb), Prompt: fmt.Sprintf("%s: %s %d", name, verb, n), Min: n, Max: n, Cancel: cancel, Harm: true, Source: refp(g.ref(src))}, cand)
			}
		}
		for _, id := range cand {
			paid = append(paid, g.ref(id))
			switch part.Kind {
			case "Sac":
				g.sacrifice(id)
			case "Discard":
				g.discard(id)
			case "Return":
				g.put(id, Hand, false)
			case "ExileFromGrave", "ExileFromHand", "Exile":
				g.put(id, Exile, false)
			case "tapXType":
				g.tap(id)
			}
		}
	}
	return
}

func (g *Game) payMana(p int, m ManaCost, except int) {
	srcs := g.manaSources(p, except)
	used, left, ok := solveMana(m, g.S.Players[p].Pool, srcs)
	if !ok {
		panic(undo{errors.New("you cannot pay for that")})
	}
	g.S.Players[p].Pool = left
	for _, k := range used {
		g.useMana(p, srcs[k])
	}
}

func (g *Game) useMana(p int, src manaSource) {
	a := src.abil
	if a.Cost.Tap {
		g.tap(src.card)
	}
	c := &g.S.Cards[src.card]
	c.Used = bump(c.Used, g.abilityKey(src.card, a))
	r := g.ref(src.card)
	for _, part := range a.Cost.Parts {
		switch part.Kind {
		case "Sac":
			g.sacrifice(src.card)
		case "PayLife":
			g.loseLife(p, 1)
		case "SubCounter":
			g.addCounters(src.card, part.Filter, -1)
		}
	}
	if a.Sub != nil { // a pain land's damage
		it := &Item{Kind: "ability", Def: a.Def.Key, Src: r, Ctrl: p, Parts: flatten(a.Sub)}
		g.runParts(it, 0)
	}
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

// cast puts a card on the stack and pays for it. cancel allows the player to
// take the whole thing back, which only makes sense when nothing else is going on.
func (g *Game) cast(p, id int, w way, cancel bool) {
	s := g.S
	d := g.side(id, w.Side)
	cost, _ := g.spellCost(p, id, w)
	it := Item{Kind: "spell", Def: d.Key, Ctrl: p, Flash: w.Flash, Text: d.Name}
	from := s.Cards[id].Zone
	as := s.Cards[id].As
	g.put(id, StackZone, false)
	s.Cards[id].Ctrl, s.Cards[id].Side, s.Cards[id].As = p, w.Side, as
	it.Src = g.ref(id)
	if k, ok := d.kwArg("Kicker"); ok {
		kc, _ := parseCost(k)
		both := cost
		both.Mana = cost.Mana.add(kc.Mana)
		both.Parts = append(slices.Clone(cost.Parts), kc.Parts...)
		if g.canPay(p, id, both, g.manaSources(p, -1)) && g.yes(p, "kicker", "Pay the kicker ("+costText(k)+")?", it.Src, cancel) {
			it.Kicked, cost = true, both
			s.Cards[id].Kicked = true
		}
	}
	if cost.hasX(d) {
		it.X = g.chooseX(p, it.Src, cost, cancel)
		cost = cost.withX(it.X)
		s.Cards[id].X = it.X
	}
	if d.Spell != nil {
		g.buildParts(&it, d.Spell, cancel)
	}
	it.Paid = g.pay(p, id, cost, cancel)
	g.push(it)
	s.Players[p].Spells++
	n := s.Stack[len(s.Stack)-1].ID
	g.fire(Event{Mode: "SpellCast", Card: &it.Src, Player: p, From: from, Item: n})
	g.trigger(Event{Mode: "SpellCastOrCopy", Card: &it.Src, Player: p, From: from, Item: n})
	g.targeted(s.Stack[len(s.Stack)-1])
}

func (g *Game) chooseX(p int, src Ref, cost Cost, cancel bool) int {
	srcs := g.manaSources(p, ternary(cost.Tap, src.I, -1))
	var opts []Option
	for x := 0; x <= 60; x++ {
		if !g.canPay(p, src.I, cost.withX(x), srcs) {
			break
		}
		opts = append(opts, Option{Label: fmt.Sprint(x), N: x})
	}
	if len(opts) == 0 {
		panic(undo{ErrIllegal})
	}
	return g.ask(Decision{Player: p, Kind: "choose", Why: "x", Prompt: "Choose X", Options: opts, Min: 1, Max: 1, Cancel: cancel, Source: &src}).Picks[0]
}

func (g *Game) activate(p, id int, key string) {
	s := g.S
	a := g.AbilityOf(id, key)
	it := Item{Kind: "ability", Def: a.Def.Key, Src: g.ref(id), Ctrl: p, Text: g.name(id)}
	cost := a.Cost
	if cost.hasX(a.Def) {
		it.X = g.chooseX(p, it.Src, cost, true)
		cost = cost.withX(it.X)
	}
	g.buildParts(&it, a, true)
	s.Cards[id].Used = bump(s.Cards[id].Used, key)
	if a.P.is("Planeswalker") {
		s.Cards[id].Used = bump(s.Cards[id].Used, "loyalty")
	}
	it.Paid = g.pay(p, id, cost, true)
	g.push(it)
	g.event(Event{Mode: "Ability", Card: &it.Src, Player: p})
	if a.P.is("Cycling") {
		g.fire(Event{Mode: "Cycled", Card: refp(g.ref(id)), Player: p})
	}
	g.targeted(s.Stack[len(s.Stack)-1])
}

func (g *Game) push(it Item) {
	it.ID = g.S.NextItem
	g.S.NextItem++
	g.S.Stack = append(g.S.Stack, it)
}

// targeted sets off what triggers on becoming a target, ward among it.
func (g *Game) targeted(it Item) {
	var seen []Ref
	for _, part := range it.Parts {
		for _, t := range part.Targets {
			if t.K != "s" && !slices.Contains(seen, t) {
				seen = append(seen, t)
				g.trigger(Event{Mode: "BecomesTarget", Target: refp(t), Source: &it.Src, Player: it.Ctrl, Item: it.ID})
			}
		}
	}
}

// buildParts chooses modes and targets, in the order they are written.
func (g *Game) buildParts(it *Item, a *Ability, cancel bool) {
	if a.API == "Charm" {
		rc := &rctx{src: it.Src, you: it.Ctrl, it: it}
		hi := g.amount(rc, a.P.or("CharmNum", "1"))
		lo := g.amount(rc, a.P.or("MinCharmNum", a.P.or("CharmNum", "1")))
		var opts []Option
		var modes []*Ability
		for _, m := range a.Modes {
			if g.targetable(it.Ctrl, it.Src.I, m, true) {
				opts = append(opts, Option{Label: strings.ReplaceAll(m.P.or("SpellDescription", m.API), "CARDNAME", g.name(it.Src.I)), Key: m.Key})
				modes = append(modes, m)
			}
		}
		if len(modes) < lo {
			panic(undo{ErrIllegal})
		}
		picks := g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "mode", Prompt: g.name(it.Src.I) + ": choose", Options: opts, Min: lo, Max: hi, Cancel: cancel, Source: &it.Src}).Picks
		picks = slices.Sorted(slices.Values(picks))
		for _, i := range picks {
			g.buildParts(it, modes[i], cancel)
		}
		return
	}
	for ; a != nil; a = a.Sub {
		part := Part{Key: a.Key}
		it.Parts = append(it.Parts, part)
		if !a.P.has("ValidTgts") {
			continue
		}
		rc := &rctx{src: it.Src, you: it.Ctrl, it: it, part: len(it.Parts) - 1}
		lo, hi := g.amount(rc, a.P.or("TargetMin", "1")), g.amount(rc, a.P.or("TargetMax", "1"))
		cand := g.legalTargets(rc, a)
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
		opts := make([]Option, len(cand))
		for i := range cand {
			opts[i] = Option{Label: g.refName(cand[i]), Ref: &cand[i]}
		}
		prompt := a.P.or("TgtPrompt", "Choose a target")
		for _, i := range g.ask(Decision{Player: it.Ctrl, Kind: "choose", Why: "target", Prompt: g.name(it.Src.I) + ": " + prompt, Options: opts,
			Min: lo, Max: hi, Cancel: cancel, Harm: harmful(a), Source: &it.Src}).Picks {
			it.Parts[len(it.Parts)-1].Targets = append(it.Parts[len(it.Parts)-1].Targets, cand[i])
		}
		if total > 0 {
			it.Parts[len(it.Parts)-1].Div = g.divide(it, it.Parts[len(it.Parts)-1].Targets, total, cancel)
		}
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
	fl := getFilter(a.P["ValidTgts"])
	if t := a.P["TargetType"]; t != "" || a.API == "Counter" {
		for _, it := range g.S.Stack {
			kind := map[string]string{"spell": "Spell", "ability": "Activated", "trigger": "Triggered"}[it.Kind]
			if !strings.Contains(","+ternary(t == "", "Spell", t)+",", ","+kind+",") || rc.it != nil && rc.it.ID == it.ID && it.ID != 0 || it.Kind == "spell" && it.Src.I == rc.src.I {
				continue
			}
			if it.Kind == "spell" && fl.card(g, it.Src.I, rc) || it.Kind != "spell" && a.P["ValidTgts"] == "Card" {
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
		if fl.player(g, p, rc) && !g.untargetable(PlayerRef(p), rc) {
			out = append(out, PlayerRef(p))
		}
	}
	return
}

// untargetable looks for static abilities that stop something from being targeted.
func (g *Game) untargetable(r Ref, rc *rctx) bool {
	return g.anyStatic("CantTarget", func(l *live) bool {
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

func (g *Game) canTarget(id int, rc *rctx) bool {
	if g.untargetable(g.ref(id), rc) {
		return false
	}
	if g.S.Cards[id].Zone != Battlefield {
		return true
	}
	c := g.Chars(id)
	if c.Has(Shroud) || c.Has(Hexproof) && g.S.Cards[id].Ctrl != rc.you {
		return false
	}
	return !protected(c, g.charsLast(rc.src).Colors)
}

func protected(c *Chars, from uint8) bool {
	for _, t := range c.Text {
		if b, ok := protectionFrom(t); ok && b&from != 0 {
			return true
		}
	}
	return false
}

// stackTriggers puts waiting triggers on the stack, the active player's first.
func (g *Game) stackTriggers() {
	s := g.S
	w := s.Waiting
	s.Waiting = nil
	slices.SortStableFunc(w, func(a, b Item) int { return (a.Ctrl ^ s.Active) - (b.Ctrl ^ s.Active) })
	for _, it := range w {
		exec := it.Exec
		if it.TKey != "" {
			exec = g.DB.Get(it.Def).trigger(it.TKey).Exec
		}
		if exec != "" && !g.tryParts(&it, g.DB.Get(it.Def).Ability(exec)) {
			continue // no legal target
		}
		g.push(it)
		g.event(Event{Mode: "Trigger", Card: &it.Src, Player: it.Ctrl, Text: it.Text})
		g.targeted(s.Stack[len(s.Stack)-1])
	}
	s.Passes, s.Priority = 0, s.Active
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
