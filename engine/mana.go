package engine

import (
	"math/bits"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Colour bits. Colourless mana has its own bit because {C} costs need it.
const (
	White uint8 = 1 << iota
	Blue
	Black
	Red
	Green
	Colorless
	AnyColor = White | Blue | Black | Red | Green

	snowMana  uint8 = 1 << 6 // in a pip: snow mana is needed; in a unit: it is from a snow source
	phyrexian uint8 = 1 << 7 // in a pip: 2 life will do instead
	onlyPips  uint8 = 1 << 7 // in a unit: it cannot pay for generic mana
)

const manaLetters = "WUBRGC"

var colorNames = map[string]uint8{"white": White, "blue": Blue, "black": Black, "red": Red, "green": Green}

// colorOf reads the name of a color or its letter.
func colorOf(s string) uint8 {
	if i := strings.Index("WUBRG", s); i >= 0 && len(s) == 1 {
		return 1 << i
	}
	return colorNames[strings.ToLower(s)]
}

// ManaCost is a parsed cost. Each pip is the set of colours that can pay it,
// so a hybrid symbol is simply a pip with two bits set.
type ManaCost struct {
	Generic int
	Pips    []uint8
	Two     []uint8 // one of these colours, or two of anything
	X       int
	Hue     uint8 `json:",omitempty"` // the colours that X must be paid with, or 0 for any
	None    bool  // the card has no mana cost and cannot be cast for it
}

func (m ManaCost) CMC() int { return m.Generic + len(m.Pips) + 2*len(m.Two) }

func (m ManaCost) Colors() (c uint8) {
	for _, p := range append(m.Pips[:len(m.Pips):len(m.Pips)], m.Two...) {
		c |= p & AnyColor
	}
	return
}

func (m ManaCost) add(o ManaCost) ManaCost {
	return ManaCost{Generic: m.Generic + o.Generic, X: m.X + o.X, Hue: m.Hue | o.Hue, Pips: append(append([]uint8{}, m.Pips...), o.Pips...), Two: append(append([]uint8{}, m.Two...), o.Two...)}
}

// parseManaSymbol parses one symbol of a Forge cost string into m.
func parseManaSymbol(s string, m *ManaCost) bool {
	if n, err := strconv.Atoi(s); err == nil {
		m.Generic += n
		return true
	}
	if s == "X" {
		m.X++
		return true
	}
	if s = strings.ReplaceAll(s, "/", ""); len(s) == 0 || len(s) > 3 {
		return false
	}
	var pip uint8
	for i := range s {
		if s[i] == 'S' && len(s) == 1 {
			pip |= snowMana
			continue
		} else if s[i] == 'P' && i > 0 {
			pip |= phyrexian
			continue
		} else if s[i] == '2' && len(s) == 2 {
			continue
		}
		k := strings.IndexByte(manaLetters, s[i])
		if k < 0 {
			return false
		}
		pip |= 1 << k
	}
	if pip == 0 {
		return false
	}
	if strings.Contains(s, "2") {
		m.Two = append(m.Two, pip)
	} else {
		m.Pips = append(m.Pips, pip)
	}
	return true
}

func ParseManaCost(s string) (ManaCost, bool) {
	var m ManaCost
	if s = strings.TrimSpace(s); s == "" || s == "no cost" {
		m.None = true
		return m, true
	}
	for _, t := range strings.Fields(s) {
		if !parseManaSymbol(t, &m) {
			return m, false
		}
	}
	return m, true
}

const colorIdentity = "Combo ColorIdentity"

// eachColor is one mana of each colour among some permanents or cards.
const eachColor = "Special EachColorAmong_"

// doubled is as much again of each type of mana in the pool, and notedMana what
// paid for an ability of the card that noted it.
const doubled, notedMana = "Special DoubleManaInPool", "Special LastNotedType"

// anyDifferent is an amount of mana in which no two are of the same color.
const anyDifferent = "Combo AnyDifferent"

// parseProduced returns the units of mana an ability makes, each as the set of
// colours that unit may be.
func parseProduced(s string) ([]uint8, bool) {
	if s == "Any" || s == anyDifferent || s == "Combo Any" {
		return []uint8{AnyColor}, true
	}
	if s == colorIdentity { // see makes, which knows whose
		return []uint8{AnyColor}, true
	}
	if who, ok := strings.CutPrefix(s, eachColor); ok { // likewise
		_, err := definedFunc(who)
		return []uint8{AnyColor}, err == nil
	}
	if s == doubled || s == notedMana {
		return []uint8{AnyColor | Colorless}, true
	}
	combo := strings.HasPrefix(s, "Combo ")
	var out []uint8
	for _, t := range strings.Fields(strings.TrimPrefix(s, "Combo ")) {
		k := strings.Index(manaLetters, t)
		if k < 0 || len(t) != 1 {
			return nil, false
		}
		out = append(out, 1<<k)
	}
	if combo && len(out) > 0 {
		var m uint8
		for _, u := range out {
			m |= u
		}
		out = []uint8{m}
	}
	return out, len(out) > 0
}

type manaSource struct {
	card  int
	abil  *Ability
	units []uint8
	rank  int      // lower is spent first
	need  ManaCost // what using it costs, for a signet or filter land
	of    uint8    // the colours it could be instead, when all of it has to be the same one
	keep  int      // among those of a rank, lower is spent first; see bestPlan
	via   string   // how something that is not a mana ability pays: tap or exile it, or it is held in the pool
	held  int      // where in Player.Held, for the last
}

// flex is how many colours the source could make, for all of its mana.
func (s manaSource) flex() (n int) {
	for _, u := range s.units {
		n += bits.OnesCount8((u | s.of) & AnyColor)
	}
	return
}

// before reports whether a source is spent before another: the one with fewer
// colours for each mana, so that a Sol Ring goes before an Island.
func (s manaSource) before(t manaSource) bool {
	if s.rank != t.rank {
		return s.rank < t.rank
	} else if s.keep != t.keep {
		return s.keep < t.keep
	}
	return s.flex()*len(t.units) < t.flex()*len(s.units)
}

// solveMana picks which sources to spend on a cost. It returns the indexes used
// and the pool that is left over. Coloured pips are matched by backtracking;
// generic mana then takes the least flexible sources that remain.
func solveMana(cost ManaCost, pool [6]int, srcs []manaSource) (used []int, left [6]int, ok bool) {
	total := 0
	for _, n := range pool {
		total += n
	}
	for _, s := range srcs {
		total += len(s.units)
	}
	if total < cost.CMC() {
		return nil, pool, false
	}
	order := make([]int, len(srcs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return srcs[order[a]].before(srcs[order[b]])
	})
	most := slices.Clone(order) // for when a card's smaller ability is not enough
	sort.SliceStable(most, func(a, b int) bool { return len(srcs[most[a]].units) > len(srcs[most[b]].units) })
	pips := append([]uint8{}, cost.Pips...)
	sort.Slice(pips, func(a, b int) bool { return bits.OnesCount8(pips[a]) < bits.OnesCount8(pips[b]) })

	spent := make([]bool, len(srcs))
	// A card whose abilities are listed separately can still be tapped only once.
	busy := func(k int) bool {
		for j := range srcs {
			if spent[j] && srcs[j].card == srcs[k].card {
				return true
			}
		}
		return false
	}
	loose := []uint8{} // unspent units of tapped sources and of the pool
	for c, n := range pool {
		for ; n > 0; n-- {
			loose = append(loose, 1<<c)
		}
	}
	any := func(us []uint8) (n int) { // how many of these can pay for generic mana
		for _, u := range us {
			n += int(1 - u>>7)
		}
		return
	}
	budget := 4000
	var dfs func(i int) bool
	dfs = func(i int) bool {
		if budget--; budget < 0 {
			return false
		}
		if i == len(pips) {
			was, had := slices.Clone(spent), loose
			for _, in := range [][]int{order, most} {
				need := cost.Generic - any(loose)
				for _, k := range in {
					if need <= 0 {
						break
					}
					if n := any(srcs[k].units); n > 0 && !busy(k) {
						spent[k] = true
						loose = append(slices.Clip(loose), srcs[k].units...)
						need -= n
					}
				}
				if need <= 0 {
					return true
				}
				copy(spent, was)
				loose = had
			}
			return false
		}
		for j, u := range loose {
			if u&pips[i] != 0 {
				rest := append(append([]uint8{}, loose[:j]...), loose[j+1:]...)
				save := loose
				loose = rest
				if dfs(i + 1) {
					return true
				}
				loose = save
				break
			}
		}
		tried := map[string]bool{}
		for _, k := range order {
			sig := string(srcs[k].units) + string(rune(100+srcs[k].rank))
			if busy(k) || tried[sig] {
				continue
			}
			for j, u := range srcs[k].units {
				if u&pips[i] == 0 {
					continue
				}
				tried[sig] = true
				save := loose
				spent[k] = true
				loose = append(append(append([]uint8{}, loose...), srcs[k].units[:j]...), srcs[k].units[j+1:]...)
				if dfs(i + 1) {
					return true
				}
				spent[k] = false
				loose = save
				break
			}
		}
		return false
	}
	if !dfs(0) {
		return nil, pool, false
	}
	// Generic mana is paid from the loose units, least flexible first. What cannot
	// pay for it is lost if it is left over, as the pool does not know of that.
	stiff := func(u uint8) int { return bits.OnesCount8(u&^(snowMana|onlyPips)) + int(u>>7)*8 }
	sort.SliceStable(loose, func(a, b int) bool { return stiff(loose[a]) < stiff(loose[b]) })
	left = [6]int{}
	for _, u := range loose[cost.Generic:] {
		if u &^= snowMana; u != 0 && u&onlyPips == 0 {
			left[bits.TrailingZeros8(u)]++
		}
	}
	for k, s := range spent {
		if s {
			used = append(used, k)
		}
	}
	return used, left, true
}

// hues reads a list of colors, such as Black,Red or R.
func hues(s string) (c uint8, ok bool) {
	for _, w := range names(s) {
		k, known := colorNames[strings.ToLower(w)]
		if i := strings.Index(manaLetters, w); !known && len(w) == 1 && i >= 0 {
			k, known = 1<<i, true
		}
		if !known {
			return 0, false
		}
		c |= k
	}
	return c, true
}
