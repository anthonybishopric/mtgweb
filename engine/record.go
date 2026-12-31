package engine

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
)

// Log is a whole game: how it stood once the cards were dealt, and everything that
// anybody did from then on, in order. The state has the seed of what is random in it,
// so the same moves make the same game again, as long as the rules stay the same.
//
// They do not: cards are corrected all the time. So each move also notes what the game
// looked like after it, by which one can tell where a game goes another way now, and
// every so often there is the state itself, from which to go on then.
type Log struct {
	Start *State
	Marks []Mark
	Moves []Move
}

// Move is something that a player did.
type Move struct {
	Kind   string  `json:"k,omitempty"` // empty for an answer; full, rest, concede or abandon
	Player int     `json:"p,omitempty"`
	Answer *Answer `json:"a,omitempty"`
	After  int     `json:"s,omitempty"` // seconds since the move before, if somebody noted it
	Turn   int     `json:"t,omitempty"` // the turn that it is after it, if that is another one
	Quiet  bool    `json:"q,omitempty"` // nothing happened that anybody could see
	Check  uint32  `json:"c"`           // of the game after it, see check
}

// Mark is the game before a move, which is the first of a step.
type Mark struct {
	At    int    `json:"at"`
	State *State `json:"state"`
}

// markEvery is how many moves there are at least from one mark to the next.
const markEvery = 60

// Tape is a log that is being written. A mark is not changed any more, so all of
// them are kept as they are stored, and only the moves are packed again each time.
type Tape struct {
	Moves []Move
	head  []byte // what is before the moves: the start and the marks
	last  int    // the move of the last mark
	turn  int
	event int // the last that happened
	done  bool
}

// tapeHead is the first thing in a log.
type tapeHead struct {
	V     int    `json:"v"`
	Start *State `json:"start"`
}

// Record has a game that has just begun keep a log.
func (g *Game) Record() error {
	b, err := squeeze(tapeHead{Version, g.base})
	g.Tape = &Tape{head: b, turn: g.S.Turn, event: g.lastEvent()}
	return err
}

func (g *Game) lastEvent() int {
	if n := len(g.S.Events); n > 0 {
		return g.S.Events[n-1].Seq
	}
	return 0
}

// RecordOn goes on with the log of a saved game. It must be as old as that.
func (g *Game) RecordOn(b []byte) error {
	head, moves, err := cut(b)
	if err != nil {
		return err
	}
	t := &Tape{head: slices.Clone(head), turn: g.S.Turn, event: g.lastEvent()}
	if err := json.NewDecoder(moves).Decode(&t.Moves); err != nil {
		return err
	}
	n := len(t.Moves)
	t.last = n / markEvery * markEvery // near enough
	if n > 0 && t.Moves[n-1].Check != g.check() {
		t.last = -markEvery // the rules have just changed, so what comes next needs a mark soon
	}
	g.Tape = t
	return nil
}

// check tells states apart by what players see of them, rather than by how they are
// kept, so that it stays the same while only the engine's own bookkeeping changes.
func (g *Game) check() uint32 {
	h, s := fnv.New32a(), g.S
	fmt.Fprint(h, s.Turn, s.Active, s.Phase, s.Over, s.Winner, s.Rng, len(s.Stack), s.Field)
	for _, p := range s.Players {
		fmt.Fprint(h, p.Life, p.Out, p.Library, p.Hand, p.Grave, p.Exile)
	}
	for _, id := range s.Field {
		c := &s.Cards[id]
		fmt.Fprint(h, c.Def, c.Ctrl, c.Tapped, c.Dmg)
		for _, k := range sortedKeys(c.Counters) {
			fmt.Fprint(h, k, c.Counters[k])
		}
	}
	if d := g.D; d != nil {
		fmt.Fprint(h, d.Player, d.Kind, d.Min, d.Max, len(d.Options))
	}
	return h.Sum32()
}

// record notes a move that has been carried out.
func (g *Game) record(m Move) {
	t := g.Tape
	if t == nil {
		return
	}
	m.Check = g.check()
	if g.S.Turn != t.turn {
		m.Turn, t.turn = g.S.Turn, g.S.Turn
	}
	m.Quiet = !g.S.Over && !slices.ContainsFunc(g.S.Events, func(e Event) bool { return e.Seq > t.event && e.Mode != "Phase" })
	t.event, t.done = g.lastEvent(), g.S.Over
	t.Moves = append(t.Moves, m)
	if n := len(t.Moves); n-t.last >= markEvery && g.D != nil && g.AtStep() {
		if b, err := squeeze(Mark{n, g.base}); err == nil {
			t.head, t.last = append(t.head, b...), n
		}
	}
}

func squeeze(v any) ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	err := errors.Join(json.NewEncoder(z).Encode(v), z.Close())
	return b.Bytes(), err
}

// Pack is the log as it is stored: how long the first part is, the start and the marks
// in that, and the moves. Each is JSON of its own, compressed.
func (t *Tape) Pack() ([]byte, error) {
	b, err := squeeze(t.Moves)
	if t.done { // the states are much alike, so together they take less room
		z, e := gzip.NewReader(bytes.NewReader(t.head))
		if e != nil {
			return nil, e
		}
		var one bytes.Buffer
		w, _ := gzip.NewWriterLevel(&one, gzip.BestCompression)
		_, e = io.Copy(w, z)
		err = errors.Join(err, e, w.Close())
		t.head = one.Bytes()
	}
	return slices.Concat(binary.BigEndian.AppendUint32(nil, uint32(len(t.head))), t.head, b), err
}

// cut finds the two parts of what Pack has written.
func cut(b []byte) (head []byte, moves io.Reader, err error) {
	if len(b) < 4 || int(binary.BigEndian.Uint32(b)) > len(b)-4 {
		return nil, nil, errors.New("this is not a log")
	}
	n := 4 + binary.BigEndian.Uint32(b)
	moves, err = gzip.NewReader(bytes.NewReader(b[n:]))
	return b[4:n], moves, err
}

// ReadLog reads what Pack has written.
func ReadLog(b []byte) (*Log, error) {
	head, moves, err := cut(b)
	if err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(bytes.NewReader(head))
	if err != nil {
		return nil, err
	}
	l := &Log{}
	if err := json.NewDecoder(moves).Decode(&l.Moves); err != nil {
		return nil, err
	}
	d := json.NewDecoder(z)
	var h tapeHead
	if err := d.Decode(&h); err != nil {
		return nil, err
	}
	if h.V != Version || h.Start == nil {
		return nil, ErrVersion
	}
	l.Start = h.Start
	for {
		var m Mark
		if err := d.Decode(&m); err == io.EOF {
			return l, nil
		} else if err != nil {
			return nil, err
		}
		l.Marks = append(l.Marks, m)
	}
}

// Replay plays a game again from its log.
type Replay struct {
	*Game
	*Log
	At    int   // how many moves have been made
	Off   []int // the moves after which the game was not as it had been, because the rules have changed since
	Stray bool  // it is not as it was, up to the next mark
}

func NewReplay(db *DB, l *Log) *Replay {
	r := &Replay{Game: &Game{DB: db}, Log: l}
	r.set(0, l.Start)
	return r
}

func (r *Replay) set(at int, s *State) {
	r.At, r.Stray = at, false
	r.Game = Resume(r.DB, Saved{V: Version, Base: s.Clone()})
}

// Next makes the next move.
func (r *Replay) Next() {
	m := r.Moves[r.At]
	r.At++
	r.do(m)
	if r.check() == m.Check {
		return
	}
	r.Off, r.Stray = append(r.Off, r.At), true
	for _, k := range r.Marks {
		if k.At == r.At {
			r.set(k.At, k.State)
		}
	}
}

func (r *Replay) do(m Move) {
	if m.Player < 0 || m.Player >= len(r.S.Players) {
		return
	}
	switch m.Kind {
	case "":
		if m.Answer != nil && r.D != nil {
			r.Submit(r.D.Player, *m.Answer)
		}
	case "full", "rest":
		r.SetFull(m.Player, m.Kind == "full")
	case "concede":
		r.Concede(m.Player)
	case "abandon":
		r.Abandon(m.Player)
	}
}

// Go goes to the game as it was after n moves, from the nearest mark.
func (r *Replay) Go(n int) {
	n = max(0, min(n, len(r.Moves)))
	from, s := 0, r.Start
	for _, k := range r.Marks {
		if k.At <= n {
			from, s = k.At, k.State
		}
	}
	if n < r.At || from > r.At {
		r.set(from, s)
	}
	for r.At < n {
		r.Next()
	}
}
