// Package engine is a Magic: The Gathering rules engine that runs Forge card
// scripts.
//
// A game is plain data (State) plus a function that advances it. Whenever a
// player has to choose something the engine stops and describes the choice as a
// Decision; Submit answers it. Nothing blocks and nothing lives only on a
// goroutine's stack, so a game can be saved and resumed at any choice, cloned
// for the AI to search, or sent to a browser.
//
// The package does no I/O and depends only on the standard library, so the same
// code runs on the server and, as WebAssembly, in the browser.
package engine

import (
	"maps"
	"slices"
	"strings"
)

type Zone uint8

const (
	NoZone Zone = iota
	Library
	Hand
	Battlefield
	Graveyard
	Exile
	StackZone
	Phased    // on the battlefield, but treated as though it does not exist
	Sideboard // outside the game
	CommandZone
)

var zoneNames = map[string]Zone{"Library": Library, "Hand": Hand, "Battlefield": Battlefield, "Graveyard": Graveyard, "Exile": Exile, "Stack": StackZone, "Sideboard": Sideboard, "Command": CommandZone}

func (z Zone) hidden() bool { return z == Library || z == Hand || z == Sideboard }

type Phase uint8

const (
	Untap Phase = iota
	Upkeep
	Draw
	Main1
	BeginCombat
	Attackers
	Blockers
	FirstDamage
	Damage
	EndCombat
	Main2
	End
	Cleanup
	numPhases
)

var PhaseNames = [...]string{"Untap", "Upkeep", "Draw", "Main 1", "Combat", "Attackers", "Blockers", "First strike", "Damage", "End combat", "Main 2", "End step", "Cleanup"}

// Ref names a card, player or stack item. Z is the card's zone-change count when
// the reference was made: a card that has moved since is a different object.
type Ref struct {
	K string `json:"k"` // "c" card, "p" player, "s" stack item
	I int    `json:"i"`
	Z int    `json:"z,omitempty"`
}

func PlayerRef(p int) Ref { return Ref{K: "p", I: p} }

type Card struct {
	ID       int            `json:"id"`
	Def      string         `json:"def,omitempty"` // empty when the viewer may not see it
	Art      string         `json:"art,omitempty"` // which picture shows it, if not the usual one; as secret as Def
	Owner    int            `json:"own"`
	Ctrl     int            `json:"ctl"`
	Zone     Zone           `json:"zone"`
	Z        int            `json:"z,omitempty"`
	Tapped   bool           `json:"tap,omitempty"`
	Sick     bool           `json:"sick,omitempty"`
	Dmg      int            `json:"dmg,omitempty"`
	DT       bool           `json:"dt,omitempty"` // damaged by deathtouch
	Counters map[string]int `json:"cnt,omitempty"`
	Att      *Ref           `json:"att,omitempty"`  // what this is attached to
	TS       int            `json:"ts,omitempty"`   // timestamp for continuous effects
	Cast     *Cast          `json:"cast,omitempty"` // how it was cast, if it was
	Was      *Cast          `json:"was,omitempty"`  // the same, for a card that was a spell until it got where it is
	X        int            `json:"x,omitempty"`
	Used     map[string]int `json:"used,omitempty"` // activations this turn, by ability
	Last     *Last          `json:"last,omitempty"`

	Token   bool   `json:"tok,omitempty"`  // stops existing outside the battlefield and stack
	Side    int    `json:"side,omitempty"` // 1 while its other face is up
	As      string `json:"as,omitempty"`   // the definition it is a copy of
	Base    int    `json:"base,omitempty"` // who controls it when no effect says otherwise
	Notes   *Notes `json:"notes,omitempty"`
	From    Zone   `json:"from,omitempty"`   // where it was before
	Since   int    `json:"since,omitempty"`  // the turn it came to its zone
	Did     uint16 `json:"did,omitempty"`    // what happened to it this turn
	Mark    string `json:"mark,omitempty"`   // words such as foretold, plotted, monstrous or prepared; see marked
	Down    int    `json:"down,omitempty"`   // face down, except to this player plus one
	Hit     int    `json:"hit,omitempty"`    // the last turn it attacked on
	Struck  bool   `json:"struck,omitempty"` // it has dealt combat damage since it came
	Pair    *Ref   `json:"pair,omitempty"`   // the creature it is soulbonded with
	Back    int    `json:"back,omitempty"`   // while phased out: whose untap step returns it, plus one
	Guard   int    `json:"guard,omitempty"`  // the player who protects this battle, plus one, if there are several to choose from
	Parts   []int  `json:"parts,omitempty"`  // the other cards that this permanent is made of, see merge.go
	Mutated int    `json:"mut,omitempty"`
	Turned  int    `json:"trn,omitempty"`   // what Game.NextItem was when it last transformed
	Grow    int    `json:"grow,omitempty"`  // by how much it has intensified, which lasts wherever it goes
	Along   []Ref  `json:"along,omitempty"` // those that it was one permanent with, until one of them moves
	Seen    uint8  `json:"seen,omitempty"`  // in a hand or library: the players who know it, as bits; see known.go
}

// marked reports whether a card has been given a designation.
func (c *Card) marked(w string) bool { return slices.Contains(strings.Fields(c.Mark), w) }

func (c *Card) mark(w string, on bool) {
	l := slices.DeleteFunc(strings.Fields(c.Mark), func(x string) bool { return x == w })
	if on {
		l = append(l, w)
	}
	c.Mark = strings.Join(l, " ")
}

// What a card did, or had done to it, this turn.
const (
	DidAttack uint16 = 1 << iota
	DidBlock
	WasDamaged
	DidHit       // dealt combat damage to a player
	WasDiscarded // it was put where it is by being discarded
	DidCrew
	WasHit // dealt noncombat damage
	DidDamage
	WasTargeted
	WasDrawn
	DidExert
	HadTo // it had to attack
	Fought
)

// Notes is what a card's own abilities have recorded on it. Notes are shared
// between copies of a State, so change them only through Game.note.
type Notes struct {
	Mem    []Ref          `json:"mem,omitempty"`  // Forge's "Remembered"
	With   []Ref          `json:"with,omitempty"` // cards it exiled
	Imp    []Ref          `json:"imp,omitempty"`  // imprinted
	Cards  []Ref          `json:"cards,omitempty"`
	Player int            `json:"p,omitempty"` // the chosen player, plus one
	Color  uint8          `json:"col,omitempty"`
	Type   string         `json:"type,omitempty"`
	Type2  string         `json:"type2,omitempty"`
	Name   string         `json:"name,omitempty"`
	N      int            `json:"n,omitempty"`
	Hush   int            `json:"hush,omitempty"` // the one player who knows N, plus one
	Vars   map[string]int `json:"vars,omitempty"` // amounts its abilities have stored; replaced, never written in place
}

// Last is what a permanent looked like as it left the battlefield.
type Last struct {
	Ctrl     int            `json:"ctl"`
	Chars    Chars          `json:"ch"`
	Mutated  int            `json:"mut,omitempty"`
	Counters map[string]int `json:"cnt,omitempty"`
	Tapped   bool           `json:"tap,omitempty"`
	Att      *Ref           `json:"att,omitempty"`
	Z        int            `json:"z"`
	Notes    *Notes         `json:"notes,omitempty"`
	Cast     *Cast          `json:"cast,omitempty"`
	X        int            `json:"x,omitempty"`
	Mark     string         `json:"mark,omitempty"`
	Down     int            `json:"down,omitempty"`
	Did      uint16         `json:"did,omitempty"`
	Worn     []Ref          `json:"worn,omitempty"` // what was attached to it
}

// Held is mana in a pool that may be spent only on some things.
type Held struct {
	C     int    `json:"c"` // its place in a pool
	N     int    `json:"n"`
	Src   Ref    `json:"src"`
	Def   string `json:"def"` // the ability that made it
	Key   string `json:"key"`
	Keep  bool   `json:"keep,omitempty"`  // it lasts until the turn ends
	Fight bool   `json:"fight,omitempty"` // or combat does
	Text  string `json:"text,omitempty"`  // what it is for
}

type Player struct {
	Name      string         `json:"name"`
	Life      int            `json:"life"`
	Start     int            `json:"start,omitempty"` // starting life
	Poison    int            `json:"poison,omitempty"`
	Shards    int            `json:"shards,omitempty"` // mana shards of an adventure, which pay for its items
	Open      int            `json:"open,omitempty"`   // how many cards more than seven it begins with
	Counters  map[string]int `json:"cnt,omitempty"`    // energy and the like; replaced, never written in place
	Cast      []Ref          `json:"cast,omitempty"`   // spells cast this turn
	Sides     []int          `json:"sides,omitempty"`  // which face of each
	Froms     []Zone         `json:"froms,omitempty"`  // and where it was cast from
	Library   []int          `json:"lib"`              // the last element is the top
	Hand      []int          `json:"hand"`
	Grave     []int          `json:"grave"`
	Exile     []int          `json:"exile"`
	Command   []int          `json:"command,omitempty"`   // the cards in the command zone
	Side      []int          `json:"side,omitempty"`      // the cards this player owns outside the game
	Marks     map[string]int `json:"marks,omitempty"`     // ring, speed, blessing and the like; replaced, never written in place
	Now       int            `json:"now,omitempty"`       // the turn number of this player's latest turn
	Prev      int            `json:"prev,omitempty"`      // and of the one before
	Ruler     int            `json:"ruler,omitempty"`     // who will control this player's next turn, plus one
	Identity  uint8          `json:"identity,omitempty"`  // the colours of "your commander's color identity"
	Skip      int            `json:"skip,omitempty"`      // turns to miss
	SpellsWas int            `json:"spellsWas,omitempty"` // spells cast in the turn before this one
	LostWas   int            `json:"lostWas,omitempty"`   // life lost in the turn before this one
	Burnt     bool           `json:"burnt,omitempty"`     // was dealt noncombat damage in the turn before this one
	Struck    int            `json:"struck,omitempty"`    // the last turn before this one in which it was dealt combat damage
	Pool      [6]int         `json:"pool"`
	Keep      [6]int         `json:"keep"`           // how much of it lasts until the turn ends
	Fight     [6]int         `json:"fight,omitzero"` // and of that, only until combat does
	Held      []Held         `json:"held,omitempty"`
	LandsLeft int            `json:"lands"`
	Mulligans int            `json:"mull,omitempty"`
	Full      bool           `json:"full,omitempty"` // stop at every priority
	DrewEmpty bool           `json:"empty,omitempty"`
	Drawn     int            `json:"drawn,omitempty"`    // this turn
	DrawnWas  int            `json:"drawnWas,omitempty"` // before the draw step
	Gained    int            `json:"gained,omitempty"`   // life this turn
	Lost      int            `json:"lost,omitempty"`     // life this turn
	Spells    int            `json:"spells,omitempty"`   // cast this turn
	Conceded  bool           `json:"conceded,omitempty"`
	Out       bool           `json:"out,omitempty"`    // has lost, while others play on
	Turns     int            `json:"turns,omitempty"`  // turns taken, this one included
	Extra     int            `json:"extra,omitempty"`  // extra turns to come
	Extras    int            `json:"extras,omitempty"` // extra turns begun, this one included
	Drowsy    int            `json:"drowsy,omitempty"` // extra turns to come without an untap step
	Asleep    int            `json:"asleep,omitempty"` // the turn whose untap step is skipped
	Casts     int            `json:"casts,omitempty"`  // spells cast this game
	Spent     int            `json:"spent,omitempty"`  // mana spent this turn
	Dungeon   string         `json:"dungeon,omitempty"`
	Room      string         `json:"room,omitempty"`
	// Tokens are the pictures of tokens, from the sets of the cards that make them.
	Tokens map[string]string `json:"tokens,omitempty"`
}

// Part is one node of a stack item's effect chain with the targets chosen for it.
type Part struct {
	Key     string `json:"key"`
	Targets []Ref  `json:"tg,omitempty"`
	Div     []int  `json:"div,omitempty"` // how much each target gets, when divided
}

// Item is a spell or ability on the stack.
type Item struct {
	ID    int      `json:"id"`
	Kind  string   `json:"kind"` // "spell", "ability" or "trigger"
	Def   string   `json:"def"`  // the card definition its parts belong to
	Src   Ref      `json:"src"`
	Ctrl  int      `json:"ctl"`
	Parts []Part   `json:"parts,omitempty"`
	X     int      `json:"x,omitempty"`
	Cast  *Cast    `json:"cast,omitempty"`
	Exile bool     `json:"ex,omitempty"`   // it is exiled as it leaves the stack
	Sure  bool     `json:"sure,omitempty"` // it can't be countered, because of the mana spent on it
	Trig  *Event   `json:"trig,omitempty"`
	Exec  string   `json:"exec,omitempty"` // for delayed triggers, the ability to run
	TKey  string   `json:"tkey,omitempty"` // which trigger of Def this is
	Paid  []Ref    `json:"paid,omitempty"` // cards sacrificed or discarded as a cost
	Mana  int      `json:"mana,omitempty"` // spent on activating it
	Srcs  []string `json:"srcs,omitempty"` // and what made that, as for a spell
	Less  int      `json:"less,omitempty"` // the counters removed to pay for it
	MV    int      `json:"mv,omitempty"`   // the mana value of a spell that has left the stack
	Own   []Ref    `json:"own,omitempty"`  // what a delayed trigger or lasting effect was set up with
	Imp   []Ref    `json:"imp,omitempty"`  // and what it was set up with as well, under the other name for that
	Hue   uint8    `json:"hue,omitempty"`  // the color that had been chosen then
	Made  int      `json:"made,omitempty"` // for delayed triggers, what Game.NextItem was when it was set up
	Eff   int      `json:"eff,omitempty"`  // the lasting effect it belongs to, rather than its source card
	Text  string   `json:"text,omitempty"`
	Kept  *Notes   `json:"kept,omitempty"` // for a lasting effect, what its source had chosen when it began

	rep *Event // the event being replaced, while a replacement effect runs
}

// Effect is a continuous effect that a resolved spell or ability made.
type Effect struct {
	Ref     Ref      `json:"ref"`
	P       int      `json:"p,omitempty"`
	T       int      `json:"t,omitempty"`
	Set     bool     `json:"set,omitempty"`  // P and T replace the base values
	Half    string   `json:"half,omitempty"` // only one of them does: "P" or "T"
	KW      KW       `json:"kw,omitempty"`
	Text    []string `json:"text,omitempty"` // protection and landwalk
	Types   []string `json:"types,omitempty"`
	Color   uint8    `json:"color,omitempty"`
	Paint   bool     `json:"paint,omitempty"`  // Color replaces the old colours, even with none
	Ctl     int      `json:"ctl,omitempty"`    // the player who controls it, plus one
	Regen   bool     `json:"regen,omitempty"`  // a regeneration shield
	Shield  int      `json:"shield,omitempty"` // damage still to be prevented; Ref may be a player
	Lose    bool     `json:"lose,omitempty"`   // loses all abilities
	LoseKW  KW       `json:"losekw,omitempty"`
	Forget  string   `json:"forget,omitempty"`  // it loses the landwalks that start like this
	NeverKW KW       `json:"neverkw,omitempty"` // it can't have or gain them
	Drop    bool     `json:"drop,omitempty"`    // loses its creature types
	NoCard  bool     `json:"nocard,omitempty"`  // loses its card types
	NoLand  bool     `json:"noland,omitempty"`  // loses its land types
	Name    string   `json:"name,omitempty"`    // a copy with another name
	Gone    []string `json:"gone,omitempty"`    // types it loses
	NoTrig  string   `json:"notrig,omitempty"`  // a triggered ability it does not have, as its definition and key
	NonLeg  bool     `json:"nonleg,omitempty"`  // is not legendary
	NoCost  bool     `json:"nocost,omitempty"`  // has no mana cost
	Copy    bool     `json:"copy,omitempty"`    // part of a copy effect, so it applies before anything else
	Over    int      `json:"over,omitempty"`    // copy effects on Ref up to this time are passed over while this one lasts
	Grants  []Grant  `json:"grants,omitempty"`
	While   *Ref     `json:"while,omitempty"` // it ends when this permanent leaves
	Held    string   `json:"held,omitempty"`  // more ways for it to end: Untap or LoseControl of While
	Back    Zone     `json:"back,omitempty"`  // where Ref returns to when it ends
	Then    *Item    `json:"then,omitempty"`  // triggers as Ref returns, if it is Fits then
	Fits    string   `json:"fits,omitempty"`
	Was     *string  `json:"was,omitempty"` // what Ref was a copy of before
	Until   string   `json:"until"`         // "eot", "eoc" (end of combat), "next" (By's next turn) or "perm"
	By      int      `json:"by"`
	TS      int      `json:"ts"`
	Blk     *Ref     `json:"blk,omitempty"`    // Ref must block this if it can
	Blocks  int      `json:"blocks,omitempty"` // how many more creatures it can block
}

type Attack struct {
	Card     Ref   `json:"card"`
	Target   Ref   `json:"at"` // the player or planeswalker under attack
	Blockers []Ref `json:"blk,omitempty"`
	Blocked  bool  `json:"blocked,omitempty"`
	Band     int   `json:"band,omitempty"` // those with the same number attack as one
}

// Tap is a mana ability a player used by hand rather than to pay for something.
type Tap struct {
	Player int    `json:"p"`
	Card   Ref    `json:"card"`
	Key    string `json:"key"`
	Mana   [6]int `json:"mana"`
	Held   []Held `json:"held,omitempty"` // what it made that is only for some things
	Undo   bool   `json:"undo,omitempty"` // nothing has happened since that it could matter to
}

// Lasting is a set of abilities that a resolved spell or ability left behind
// without a card to carry them: emblems, "until end of turn" rules, and delayed
// triggers. The keys name abilities of Item.Def.
type Lasting struct {
	ID     int      `json:"id"`
	Item   Item     `json:"item"` // the context its abilities are read in
	Stats  []string `json:"s,omitempty"`
	Trigs  []string `json:"t,omitempty"`
	Repls  []string `json:"r,omitempty"`
	Abils  []string `json:"a,omitempty"`    // mana abilities that Item.Ctrl can use
	Once   bool     `json:"once,omitempty"` // gone after it triggers
	Turn   int      `json:"turn,omitempty"` // the first turn it works on
	Until  string   `json:"until"`
	While  *Ref     `json:"while,omitempty"`
	Tapped bool     `json:"tapped,omitempty"` // and only while that stays tapped
	Hold   int      `json:"hold,omitempty"`   // and only while this player controls that, plus one
	Name   string   `json:"name,omitempty"`   // for an emblem
	Extra  bool     `json:"extra,omitempty"`  // it waits for the phase that was added together with it, see State.Added
	Late   bool     `json:"late,omitempty"`   // it is for an extra turn, which other ones may still come before
	Need   string   `json:"need,omitempty"`   // it ends when Item.Own has none of these counters
	Follow bool     `json:"fol,omitempty"`    // it goes on being about a card of Item.Own that is cast
	Cast   string   `json:"cast,omitempty"`   // it ends when Item.Ctrl casts one of these
	TS     int      `json:"ts"`
	Used   int      `json:"used,omitempty"` // how much of "the next N damage" there has been
}

// Event is something that happened. Triggers match on it, and the page animates it.
type Event struct {
	Seq    int      `json:"seq"`
	Mode   string   `json:"m"`
	Card   *Ref     `json:"c,omitempty"`
	Source *Ref     `json:"src,omitempty"`
	Target *Ref     `json:"tg,omitempty"`
	Item   int      `json:"item,omitempty"`
	Player int      `json:"p"`
	N      int      `json:"n,omitempty"`
	From   Zone     `json:"from,omitempty"`
	To     Zone     `json:"to,omitempty"`
	Combat bool     `json:"cb,omitempty"`
	Phase  Phase    `json:"ph,omitempty"`
	Alone  bool     `json:"alone,omitempty"`
	Cards  []Ref    `json:"cs,omitempty"`
	Defs   []string `json:"defs,omitempty"` // cards shown, by definition
	Only   int      `json:"only,omitempty"` // seen only by this player, plus one
	Text   string   `json:"text,omitempty"`
	Aims   []Ref    `json:"aims,omitempty"` // the targets of a spell or trigger, for the log; the rules do not read it

	tokens []string       // a replacement effect adds these tokens to those made
	each   []int          // how much damage came from, or went to, each of the Cards
	noted  bool           // it is in Past already
	cause  *Item          // the spell or ability whose effect did it
	full   int            // how much it was before the replacement effect that runs changed it
	upd    bool           // a replacement effect changed it, and it still happens
	with   map[string]int // counters that the card goes there with
}

type State struct {
	Deal     bool      `json:"deal,omitempty"` // players say where combat damage goes; not in games from before that was asked
	Turn     int       `json:"turn"`
	Active   int       `json:"active"`
	Priority int       `json:"prio"`
	Passes   int       `json:"passes"`
	Phase    Phase     `json:"phase"`
	Began    bool      `json:"began"`              // the phase's own action has been done
	Setup    int       `json:"setup"`              // players still to keep an opening hand
	Friendly bool      `json:"friendly,omitempty"` // the first mulligan is free, as it always is with several opponents
	Players  []Player  `json:"players"`
	Cards    []Card    `json:"cards"`
	Field    []int     `json:"field"`
	Stack    []Item    `json:"stack"`
	Waiting  []Item    `json:"waiting,omitempty"` // triggers not yet on the stack
	Effects  []Effect  `json:"fx,omitempty"`
	Lasting  []Lasting `json:"lasting,omitempty"`
	Attacks  []Attack  `json:"attacks,omitempty"`
	Gone     []Item    `json:"gone,omitempty"`     // what has left the stack before it resolved, while something that it set off waits there
	Fell     []Attack  `json:"fell,omitempty"`     // this combat's attacks as they were when a creature left them
	FirstHit []int     `json:"firsthit,omitempty"` // dealt first-strike damage this combat
	Events   []Event   `json:"events,omitempty"`
	Taps     []Tap     `json:"taps,omitempty"` // for mana, by hand, in this step
	Seq      int       `json:"seq"`
	NextItem int       `json:"next"`
	Clock    int       `json:"clock"`
	Rng      uint64    `json:"rng,omitempty"`
	Over     bool      `json:"over"`
	Winner   int       `json:"winner"` // -1 for a draw or while playing

	Past    []Event `json:"past,omitempty"`    // what has happened this turn, for "if ... this turn"
	Monarch int     `json:"monarch,omitempty"` // the player who is, plus one
	Ruled   int     `json:"ruled,omitempty"`   // the player who makes the active player's decisions, plus one
	Holder  int     `json:"holder,omitempty"`  // the player with the initiative, plus one
	Title   [2]Ref  `json:"title"`             // the cards that made those
	Day     string  `json:"day,omitempty"`     // "day" or "night" once it matters
	Combats int     `json:"combats,omitempty"` // combat phases begun this turn
	Bonus   bool    `json:"bonus,omitempty"`   // it is an extra turn
	Came    []Ref   `json:"came,omitempty"`    // what entered the battlefield in the turn before this one
	More    []Extra `json:"more,omitempty"`    // phases that have been added to this turn
	Queue   []Phase `json:"queue,omitempty"`   // where the turn goes on, if not to the next phase in order
	Lead    []int   `json:"lead,omitempty"`    // for each phase in Queue, the lasting effect that was added with it, or 0
	Added   int     `json:"added,omitempty"`   // the same for the current phase
	First   int     `json:"first,omitempty"`   // who took the first turn
	Due     int     `json:"due,omitempty"`     // with more than two players: whose the latest turn was that was not an extra one

	Commanders []Commander `json:"commanders,omitempty"`
}

// Extra is phases added to a turn: they happen once After ends. BeginCombat
// stands for the whole combat phase.
type Extra struct {
	After Phase   `json:"after"`
	Then  []Phase `json:"then"`
	With  int     `json:"with,omitempty"` // the lasting effect that waits for the first of them
}

func cp[T any](s []T) []T {
	if s == nil {
		return nil
	}
	return append(make([]T, 0, len(s)+2), s...)
}

// Clone copies the state so that neither copy sees the other's changes.
// Slices inside items, effects and attacks, and notes, are replaced and never
// written in place, except blockers, which are copied.
func (s *State) Clone() *State {
	n := *s
	n.Players = cp(s.Players)
	for i := range n.Players {
		p := &n.Players[i]
		p.Library, p.Hand, p.Grave, p.Exile, p.Side, p.Command = cp(p.Library), cp(p.Hand), cp(p.Grave), cp(p.Exile), cp(p.Side), cp(p.Command)
		p.Held = cp(p.Held)
	}
	n.Past, n.More = cp(s.Past), cp(s.More)
	n.Cards = cp(s.Cards)
	for i := range n.Cards {
		c := &n.Cards[i]
		if c.Counters != nil {
			c.Counters = maps.Clone(c.Counters)
		}
		if c.Used != nil {
			c.Used = maps.Clone(c.Used)
		}
	}
	n.Field, n.Stack, n.Waiting, n.Effects = cp(s.Field), cp(s.Stack), cp(s.Waiting), cp(s.Effects)
	n.Lasting, n.Commanders, n.Taps = cp(s.Lasting), cp(s.Commanders), cp(s.Taps)
	n.Attacks, n.FirstHit, n.Events, n.Fell = cp(s.Attacks), cp(s.FirstHit), cp(s.Events), cp(s.Fell)
	n.Gone = cp(s.Gone)
	for i := range n.Attacks {
		n.Attacks[i].Blockers = cp(n.Attacks[i].Blockers)
	}
	return &n
}

// rand is splitmix64: small, and its whole state is one number that is saved with the game.
func (s *State) rand(n int) int {
	s.Rng += 0x9e3779b97f4a7c15
	z := s.Rng
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return int((z ^ z>>31) % uint64(n))
}
