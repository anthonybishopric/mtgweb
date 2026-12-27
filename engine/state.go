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

import "maps"

type Zone uint8

const (
	NoZone Zone = iota
	Library
	Hand
	Battlefield
	Graveyard
	Exile
	StackZone
)

var zoneNames = map[string]Zone{"Library": Library, "Hand": Hand, "Battlefield": Battlefield, "Graveyard": Graveyard, "Exile": Exile, "Stack": StackZone}

func (z Zone) hidden() bool { return z == Library || z == Hand }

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
	Owner    int            `json:"own"`
	Ctrl     int            `json:"ctl"`
	Zone     Zone           `json:"zone"`
	Z        int            `json:"z,omitempty"`
	Tapped   bool           `json:"tap,omitempty"`
	Sick     bool           `json:"sick,omitempty"`
	Dmg      int            `json:"dmg,omitempty"`
	DT       bool           `json:"dt,omitempty"` // damaged by deathtouch
	Counters map[string]int `json:"cnt,omitempty"`
	Att      *Ref           `json:"att,omitempty"` // what this is attached to
	TS       int            `json:"ts,omitempty"`  // timestamp for continuous effects
	Kicked   bool           `json:"kick,omitempty"`
	X        int            `json:"x,omitempty"`
	Used     map[string]int `json:"used,omitempty"` // activations this turn, by ability
	Last     *Last          `json:"last,omitempty"`
}

// Last is what a permanent looked like as it left the battlefield.
type Last struct {
	Ctrl     int            `json:"ctl"`
	Chars    Chars          `json:"ch"`
	Counters map[string]int `json:"cnt,omitempty"`
	Tapped   bool           `json:"tap,omitempty"`
	Att      *Ref           `json:"att,omitempty"`
	Z        int            `json:"z"`
}

type Player struct {
	Name      string `json:"name"`
	Life      int    `json:"life"`
	Poison    int    `json:"poison,omitempty"`
	Library   []int  `json:"lib"` // the last element is the top
	Hand      []int  `json:"hand"`
	Grave     []int  `json:"grave"`
	Exile     []int  `json:"exile"`
	Pool      [6]int `json:"pool"`
	LandsLeft int    `json:"lands"`
	Mulligans int    `json:"mull,omitempty"`
	Full      bool   `json:"full,omitempty"` // stop at every priority
	DrewEmpty bool   `json:"empty,omitempty"`
	Drawn     int    `json:"drawn,omitempty"`  // this turn
	Gained    int    `json:"gained,omitempty"` // life this turn
	Lost      int    `json:"lost,omitempty"`   // life this turn
	Spells    int    `json:"spells,omitempty"` // cast this turn
	Conceded  bool   `json:"conceded,omitempty"`
}

// Part is one node of a stack item's effect chain with the targets chosen for it.
type Part struct {
	Key     string `json:"key"`
	Targets []Ref  `json:"tg,omitempty"`
}

// Item is a spell or ability on the stack.
type Item struct {
	ID     int    `json:"id"`
	Kind   string `json:"kind"` // "spell", "ability" or "trigger"
	Def    string `json:"def"`  // the card definition its parts belong to
	Src    Ref    `json:"src"`
	Ctrl   int    `json:"ctl"`
	Parts  []Part `json:"parts,omitempty"`
	X      int    `json:"x,omitempty"`
	Kicked bool   `json:"kick,omitempty"`
	Flash  bool   `json:"fb,omitempty"` // cast with flashback
	Trig   *Event `json:"trig,omitempty"`
	Exec   string `json:"exec,omitempty"` // for delayed triggers, the ability to run
	TKey   int    `json:"tkey,omitempty"` // which trigger of the card, plus one
	Paid   []Ref  `json:"paid,omitempty"` // cards sacrificed or discarded as a cost
	Mem    []Ref  `json:"mem,omitempty"`  // Forge's "Remembered"
	Text   string `json:"text,omitempty"`
}

// Effect is a continuous effect that a resolved spell or ability made.
type Effect struct {
	Ref   Ref      `json:"ref"`
	P     int      `json:"p,omitempty"`
	T     int      `json:"t,omitempty"`
	Set   bool     `json:"set,omitempty"` // P and T replace the base values
	KW    KW       `json:"kw,omitempty"`
	Text  []string `json:"text,omitempty"` // protection and landwalk
	Types []string `json:"types,omitempty"`
	Color uint8    `json:"color,omitempty"`
	Steal bool     `json:"steal,omitempty"` // Prev regains control when it ends
	Prev  int      `json:"prev,omitempty"`
	Regen bool     `json:"regen,omitempty"` // a regeneration shield
	Until string   `json:"until"`           // "eot", "next" (By's next turn) or "perm"
	By    int      `json:"by"`
	TS    int      `json:"ts"`
}

type Attack struct {
	Card     Ref   `json:"card"`
	Blockers []Ref `json:"blk,omitempty"`
	Blocked  bool  `json:"blocked,omitempty"`
}

// Delayed is a triggered ability that a resolved effect set up for later.
type Delayed struct {
	Phase string `json:"phase"`
	Turn  int    `json:"turn"` // the first turn it can happen on
	Of    int    `json:"of"`   // only on this player's turn, or -1
	Item  Item   `json:"item"`
}

// Event is something that happened. Triggers match on it, and the page animates it.
type Event struct {
	Seq    int    `json:"seq"`
	Mode   string `json:"m"`
	Card   *Ref   `json:"c,omitempty"`
	Source *Ref   `json:"src,omitempty"`
	Target *Ref   `json:"tg,omitempty"`
	Item   int    `json:"item,omitempty"`
	Player int    `json:"p"`
	N      int    `json:"n,omitempty"`
	From   Zone   `json:"from,omitempty"`
	To     Zone   `json:"to,omitempty"`
	Combat bool   `json:"cb,omitempty"`
	Phase  Phase  `json:"ph,omitempty"`
	Alone  bool   `json:"alone,omitempty"`
	Text   string `json:"text,omitempty"`
}

type State struct {
	Turn     int       `json:"turn"`
	Active   int       `json:"active"`
	Priority int       `json:"prio"`
	Passes   int       `json:"passes"`
	Phase    Phase     `json:"phase"`
	Began    bool      `json:"began"` // the phase's own action has been done
	Setup    int       `json:"setup"` // players still to keep an opening hand
	Players  [2]Player `json:"players"`
	Cards    []Card    `json:"cards"`
	Field    []int     `json:"field"`
	Stack    []Item    `json:"stack"`
	Waiting  []Item    `json:"waiting,omitempty"` // triggers not yet on the stack
	Effects  []Effect  `json:"fx,omitempty"`
	Later    []Delayed `json:"later,omitempty"`
	Attacks  []Attack  `json:"attacks,omitempty"`
	FirstHit []int     `json:"firsthit,omitempty"` // dealt first-strike damage this combat
	Events   []Event   `json:"events,omitempty"`
	Seq      int       `json:"seq"`
	NextItem int       `json:"next"`
	Clock    int       `json:"clock"`
	Rng      uint64    `json:"rng,omitempty"`
	Over     bool      `json:"over"`
	Winner   int       `json:"winner"` // -1 for a draw or while playing
}

func cp[T any](s []T) []T {
	if s == nil {
		return nil
	}
	return append(make([]T, 0, len(s)+2), s...)
}

// Clone copies the state so that neither copy sees the other's changes.
// Slices inside items, effects and attacks are replaced and never written in
// place, except blockers, which are copied.
func (s *State) Clone() *State {
	n := *s
	for i := range n.Players {
		p := &n.Players[i]
		p.Library, p.Hand, p.Grave, p.Exile = cp(p.Library), cp(p.Hand), cp(p.Grave), cp(p.Exile)
	}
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
	n.Later = cp(s.Later)
	n.Attacks, n.FirstHit, n.Events = cp(s.Attacks), cp(s.FirstHit), cp(s.Events)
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
