package forge

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Save is what a player has in a saved game of Forge's adventure mode.
type Save struct {
	Title  string // what the game was saved as
	Name   string
	Level  string // Easy, Normal, Hard or Insane
	Mode   string // Standard, Constructed, Commander and others
	Race   int
	Female bool
	Gold   int
	Shards int
	Life   int
	Max    int
	Cards  []Line // everything owned, what is in decks too
	Decks  []Deck
	Deck   int // the one in use
	Items  []Item
	Tasks  []Task         // quests underway
	Flags  map[string]int // of quests and of the character
	World  *World
	Raw    []byte // all of the player's part, as in the file
}

// Line is some copies of a card, as in a deck list.
type Line struct {
	N           int
	Name        string
	Set, Number string
	Foil        bool
}

type Deck struct {
	Name                  string
	Main, Side, Commander []Line
	Worn                  map[string]int // the id of the item in each slot
}

// Item is an item in the inventory.
type Item struct {
	ID         int
	Name, Slot string
	Broken     bool // "cracked"
}

// most is how large a save may be once it is unpacked. Real ones have 10 MB.
const most = 64 << 20

// ErrSave means that a file is something else.
var ErrSave = errors.New("this is not a saved game of Forge’s adventure mode")

// ReadSave reads a .sav file.
func ReadSave(b []byte) (*Save, error) {
	z, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, ErrSave
	}
	raw, err := io.ReadAll(io.LimitReader(z, most+1))
	if err != nil || len(raw) > most {
		return nil, ErrSave
	}
	all, err := readJava(raw)
	if err != nil || len(all) < 2 {
		return nil, ErrSave
	}
	s := &Save{}
	if h, ok := all[0].(*Object); ok && len(h.Extra) > 0 {
		if b, ok := h.Extra[0].([]byte); ok && len(b) > 2 {
			s.Title = (&javaReader{b: b}).title()
		}
	}
	d := saveData(all[1])
	if d == nil || d["player"] == nil {
		return nil, ErrSave
	}
	if err := s.readPlayer(d["player"]); err != nil {
		return nil, err
	}
	if l, err := readJava(d["player"]); err == nil {
		s.World = readWorld(d["world"], d["pointOfInterestChanges"], saveData(l[0]))
	}
	return s, nil
}

// title is a string at the start, or nothing if there is none.
func (r *javaReader) title() (s string) {
	defer func() { recover() }()
	return r.utf()
}

// ReadPlayer reads the player's part alone, as Raw has it.
func ReadPlayer(raw []byte) (*Save, error) {
	s := &Save{}
	return s, s.readPlayer(raw)
}

// values is a SaveFileData of Forge: a map of names to streams of their own.
type values map[string][]byte

func saveData(v any) values {
	o, ok := v.(*Object)
	if !ok || !strings.HasSuffix(o.Class, ".SaveFileData") {
		return nil
	}
	out := values{}
	// A HashMap writes some bytes about itself, and then every key and value.
	for i := 1; i+1 < len(o.Extra); i += 2 {
		k, _ := o.Extra[i].(string)
		if b, ok := o.Extra[i+1].([]byte); ok {
			out[k] = b
		}
	}
	return out
}

// bytes is the plain data under a name, or nil.
func (v values) bytes(k string, n int) []byte {
	if l, err := readJava(v[k]); err == nil && len(l) > 0 {
		if b, ok := l[0].([]byte); ok && len(b) >= n {
			return b
		}
	}
	return make([]byte, n)
}

func (v values) int(k string) int     { return int(int32((&javaReader{b: v.bytes(k, 4)}).u32())) }
func (v values) bool(k string) bool   { return v.bytes(k, 1)[0] != 0 }
func (v values) text(k string) string { return (&javaReader{b: v.bytes(k, 2)}).title() }

func (v values) list(k string) (out []any) {
	if l, err := readJava(v[k]); err == nil && len(l) > 0 {
		out, _ = l[0].([]any)
	}
	for i := range out {
		out[i] = plain(out[i])
	}
	return
}

func (v values) lines(k string) (out []Line) {
	for _, x := range v.list(k) {
		s, _ := x.(string)
		if l, ok := readLine(s); ok {
			out = append(out, l)
		}
	}
	return
}

// readLine reads "2 Forest|LTR|[280]|#{noSellValue=true}". A foil card has a + after its name.
func readLine(s string) (l Line, ok bool) {
	num, rest, _ := strings.Cut(strings.TrimSpace(s), " ")
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 || n > 100000 || rest == "" {
		return l, false
	}
	p := strings.Split(rest, "|")
	l = Line{N: n, Name: strings.TrimSpace(p[0])}
	l.Name, l.Foil = strings.CutSuffix(l.Name, "+")
	if len(p) > 1 {
		l.Set = p[1]
	}
	for _, x := range p[min(2, len(p)):] {
		if strings.HasPrefix(x, "[") {
			l.Number = strings.Trim(x, "[]")
		}
	}
	return l, l.Name != ""
}

func (s *Save) readPlayer(raw []byte) error {
	all, err := readJava(raw)
	if err != nil || len(all) == 0 {
		return ErrSave
	}
	v := saveData(all[0])
	if v == nil || v["name"] == nil || v["cards"] == nil {
		return ErrSave
	}
	s.Raw = raw
	s.Name, s.Mode = v.text("name"), v.text("adventure_mode")
	s.Level = v.text("difficultyName")
	s.Race, s.Female = v.int("heroRace"), v.bool("isFemale")
	s.Gold, s.Shards, s.Life, s.Max = v.int("gold"), v.int("shards"), v.int("life"), v.int("maxLife")
	s.Cards = v.lines("cards")
	s.Tasks, s.Flags = v.tasks(), v.flags()
	for _, x := range v.list("inventory") {
		switch x := x.(type) {
		case string: // as it was at first
			s.Items = append(s.Items, Item{Name: x})
		case *Object:
			it := Item{}
			it.Name, _ = x.Fields["name"].(string)
			it.Slot, _ = x.Fields["equipmentSlot"].(string)
			it.Broken, _ = x.Fields["isCracked"].(bool)
			it.ID, _ = plain(x.Fields["longID"]).(int)
			if it.Name != "" {
				s.Items = append(s.Items, it)
			}
		}
	}
	n := 10 // which it was before it said so
	if v["deckCount"] != nil {
		n = min(max(v.int("deckCount"), 0), 99)
	}
	s.Deck = v.int("selectedDeckIndex")
	for i := range n {
		at := fmt.Sprintf("_%d", i)
		d := Deck{Name: v.text("deck_name" + at), Main: v.lines("deck" + at), Side: v.lines("sideBoardCards" + at), Commander: v.lines("commanderCards" + at)}
		if i == s.Deck && v["deckCards"] != nil { // this one is newer
			d = Deck{Name: v.text("deckName"), Main: v.lines("deckCards"), Side: v.lines("sideBoardCards"), Commander: v.lines("commanderCards")}
		}
		slots, items := v.list("deckLoadout_slots"+at), v.list("deckLoadout_items"+at)
		if i == s.Deck {
			slots, items = v.list("equippedSlots"), v.list("equippedItems")
		}
		for k := range min(len(slots), len(items)) {
			slot, a := slots[k].(string)
			id, b := items[k].(int)
			if a && b {
				if d.Worn == nil {
					d.Worn = map[string]int{}
				}
				d.Worn[slot] = id
			}
		}
		s.Decks = append(s.Decks, d)
	}
	if s.Deck < 0 || s.Deck >= len(s.Decks) {
		s.Deck = 0
	}
	return nil
}
