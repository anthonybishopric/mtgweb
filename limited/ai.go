package limited

import (
	"math/bits"
	"slices"
)

// The computer drafter is modelled on Forge's (LimitedPlayerAI, CardRanker and
// LimitedDeckBuilder): it goes by how highly each card of a set is ranked, by
// how well cards go together, and by its colours, and it builds decks along a
// mana curve. It differs in how it settles on colours. Forge takes those of its
// first two cards; this one leans towards the colours of its best cards a little
// more with every pick, so a great card can still change its mind early on.

// weights of a card that goes with another, by the kind of hint.
var (
	hintBonus = map[string]float64{"Ability": 3, "Color": 1, "Keyword": 3, "Name": 10, "Type": 3}
	hintGoal  = map[string]float64{"Ability": 5, "Color": 10, "Keyword": 8, "Name": 2, "Type": 8}
)

// value is what a card is worth next to others.
func value(c *Card, with []*Card) float64 {
	v := float64(c.Score)
	if c.Avoid == 2 {
		v -= 20
	}
	bonus := 0.0
	for _, o := range with {
		if o == c {
			continue
		}
		for _, h := range o.Hints {
			if h.is(c) {
				bonus += hintBonus[h.By]
			}
		}
	}
	v += min(bonus, 25) // so that ten Elves do not make up for a card that does nothing
	for _, h := range c.Needs {
		n := 0.0
		for _, o := range with {
			if o != c && h.is(o) {
				n++
			}
		}
		if goal := hintGoal[h.By]; goal > 0 {
			v -= max(goal-n, 0) / goal * hintBonus[h.By]
		}
	}
	return v
}

// pairs are the two-colour decks, the single colours among them.
var pairs = func() (out []uint8) {
	for m := uint8(1); m < 32; m++ {
		if bits.OnesCount8(m) <= 2 {
			out = append(out, m)
		}
	}
	return
}()

// colorsOf is the pair of colours that the best 23 cards of a pool are in.
func colorsOf(pool []*Card) (best uint8) {
	top := -1.0
	for _, m := range pairs {
		if bits.OnesCount8(m) != 2 {
			continue
		}
		var v []float64
		for _, c := range pool {
			if c.Kind != "basic" && c.Kind != "land" && c.fits(m) && c.Score > 0 {
				v = append(v, float64(c.Score))
			}
		}
		slices.SortFunc(v, func(a, b float64) int { return int(b - a) })
		sum := 0.0
		for i, x := range v[:min(23, len(v))] {
			sum += x * (1 - float64(i)/60)
		}
		if sum > top {
			best, top = m, sum
		}
	}
	return
}

// Ranked is a card of a pack with what the AI thinks of it for a pool.
type Ranked struct {
	Card  int     `json:"card"` // its place in the pack
	Value float64 `json:"value"`
}

// Rank sorts the cards of a pack from the best pick to the worst.
func Rank(pack, pool []*Card) (out []Ranked) {
	// How much a card of another colour loses: next to nothing for the first
	// picks, and all hope of being played in the last pack.
	return rank(pack, pool, colorsOf(pool), min(50, float64(len(pool)*len(pool))/8), limitedShape)
}

// balance is what a deck of some colours, being drafted, gains from a card that
// fills a gap in it, or loses from one more of what it has enough of. It counts for
// little in the first picks, when there is hardly a deck, and in full in the last.
// Decks drafted this way won as often as those without it, no more: it is there
// for people who follow the advice and wonder about their creatures and curve.
func balance(pool []*Card, colors uint8, f shape) func(*Card) float64 {
	bodies, dear, have := 0, 0, [7]int{}
	for _, c := range pool {
		if c.Kind == "land" || c.Kind == "basic" || c.Avoid == 2 || !c.fits(colors) {
			continue
		}
		if c.Cost >= 5 {
			dear++
		}
		if c.Kind == "creature" {
			bodies++
			have[max(1, min(c.Cost, 6))]++
		}
	}
	done := min(1, float64(len(pool))/float64(f.picks))
	return func(c *Card) (v float64) {
		if c.Kind == "land" || c.Kind == "basic" || !c.fits(colors) {
			return 0
		}
		if c.Cost >= 5 { // of any kind, or the hand is stuck
			v -= 5 * float64(max(0, dear+1-f.curve[5]-f.curve[6]))
		}
		if c.Kind == "creature" {
			// As many as there should be by now, all told and of this cost.
			k := max(1, min(c.Cost, 6))
			v += 2 * max(0, float64(f.bodies)*done-float64(bodies))
			v += 3 * max(0, float64(f.curve[k])*done-float64(have[k]))
			v -= 5 * float64(max(0, have[k]+1-f.curve[k]))
			v -= 3 * float64(max(0, bodies+1-f.bodies))
		}
		return done * max(-20, min(v, 15))
	}
}

func rank(pack, pool []*Card, colors uint8, loss float64, f shape) (out []Ranked) {
	fill := balance(pool, colors, f)
	for i, c := range pack {
		v := value(c, pool)
		switch c.Kind {
		case "basic":
			v = -100
		case "land":
			if !c.Any && !c.fits(colors) {
				v -= loss
			}
		default:
			if !c.fits(colors) {
				v -= loss
				for m := uint8(1); m < 32; m <<= 1 {
					if colors&m != 0 && bits.OnesCount8(c.Colors) == 1 && c.fits(m|c.Colors) {
						v += loss / 8 // it would go with half of the deck
						break
					}
				}
			}
		}
		out = append(out, Ranked{i, v + fill(c)})
	}
	slices.SortStableFunc(out, func(a, b Ranked) int {
		if a.Value > b.Value {
			return -1
		} else if a.Value < b.Value {
			return 1
		}
		return 0
	})
	return
}

// Pick chooses a card from a pack.
func Pick(pack, pool []*Card) int { return Rank(pack, pool)[0].Card }

const DeckSize = 40

// shape is what a deck is made of.
type shape struct {
	size, spells, bodies int
	picks                int    // how many cards are drafted for it
	lands                int    // with spells of the usual cost
	special              int    // how many of the lands are not basic, at most
	curve                [7]int // how many creatures of each cost it wants at most; the last is for everything dearer
	splash               bool   // whether it can have basic lands of another colour
}

var limitedShape = shape{size: DeckSize, picks: 42, spells: 22, bodies: 16, lands: 18, special: 4, curve: [7]int{0, 2, 6, 7, 4, 3, 2}, splash: true}

var Basics = [5]string{"Plains", "Island", "Swamp", "Mountain", "Forest"}

// Build makes a 40-card deck from a pool, basic lands included.
func Build(pool []*Card) []string { return build(pool, nil, colorsOf(pool), limitedShape) }

// build makes a deck of some colours. It goes with cards that are not in it, such as commanders.
func build(pool, with []*Card, colors uint8, f shape) (deck []string) {
	left := slices.Clone(pool)
	var in []*Card
	sorted := func(cards []*Card, with []*Card) []*Card {
		val := map[*Card]float64{}
		for _, c := range cards {
			val[c] = value(c, with)
		}
		out := slices.Clone(cards)
		slices.SortStableFunc(out, func(a, b *Card) int { return int(1000 * (val[b] - val[a])) })
		return out
	}
	// add moves up to n of the wanted cards into the deck, the best first.
	add := func(n int, want func(*Card) bool) {
		for _, c := range sorted(left, slices.Concat(with, in, left)) {
			if n > 0 && want(c) {
				in = append(in, c)
				left = slices.DeleteFunc(left, func(x *Card) bool { return x == c })
				n--
			}
		}
	}
	spell := func(c *Card) bool { return c.Kind != "basic" && c.Kind != "land" && c.fits(colors) }
	good := func(c *Card) bool { return spell(c) && c.Avoid != 2 && !lonely(c, pool) }

	add(f.spells, func(c *Card) bool { return good(c) && c.Kind == "walker" })
	have := [7]int{}
	add(f.bodies, func(c *Card) bool {
		k := max(1, min(c.Cost, 6))
		if !good(c) || c.Kind != "creature" || have[k] >= f.curve[k] {
			return false
		}
		have[k]++
		return true
	})
	add(f.spells-len(in), func(c *Card) bool { return good(c) && c.Kind == "spell" })
	add(f.spells-len(in), good)
	lands := f.lands
	if cost := 0; len(in) >= f.spells {
		for _, c := range in {
			cost += c.Cost
		}
		if cost < 4*len(in) { // a cheap deck does with a land less
			add(1, good)
			lands--
		}
	}
	add(f.spells-len(in), spell)
	if len(in) < f.spells && f.splash { // a splash: the third colour that adds the most
		var third uint8
		top := 0.0
		for m := uint8(1); m < 32; m <<= 1 {
			if colors&m != 0 {
				continue
			}
			sum := 0.0
			for _, c := range left {
				if c.Kind != "basic" && c.Kind != "land" && c.fits(colors|m) {
					sum += max(1, value(c, in))
				}
			}
			if sum > top {
				third, top = m, sum
			}
		}
		colors |= third
		add(f.spells-len(in), spell)
	}
	need := [5]int{}
	for _, c := range slices.Concat(with, in) {
		for _, p := range c.Pips {
			for i := range need {
				if uint8(p)&colors&(1<<i) != 0 {
					need[i]++
				}
			}
		}
	}
	lands = max(lands, f.size-len(in))
	add(min(f.special, lands), func(c *Card) bool {
		return c.Kind == "land" && c.Avoid != 2 && (c.Any || c.Colors != 0 && c.fits(colors))
	})
	for _, c := range in {
		deck = append(deck, c.Name)
	}
	if colors == 0 {
		return append(deck, slices.Repeat([]string{Colorless}, f.size-len(deck))...)
	}
	return append(deck, Mana(need, f.size-len(deck))...)
}

// lonely reports whether the cards that c depends on are not there.
func lonely(c *Card, pool []*Card) bool {
	if c.Avoid != 1 {
		return false
	}
	for _, h := range slices.Concat(c.Needs, c.Hints) {
		if slices.ContainsFunc(pool, func(o *Card) bool { return o != c && h.is(o) }) {
			return false
		}
	}
	return true
}

// Mana is n basic lands in proportion to the mana symbols of each colour, but
// at least two of every colour that is needed at all.
func Mana(need [5]int, n int) (out []string) {
	total, count := 0, [5]int{}
	for _, k := range need {
		total += k
	}
	if total == 0 {
		need[0], total = 1, 1
	}
	left := n
	for i, k := range need {
		if k > 0 && left >= 2 {
			count[i] = 2
			left -= 2
		}
	}
	for i, k := range need {
		if k > 0 {
			x := (left*k + total/2) / total // rounds
			count[i] += x
			left -= x
			total -= k
		}
	}
	for i, k := range count {
		out = append(out, slices.Repeat([]string{Basics[i]}, k)...)
	}
	return
}

// Colors names the colours of a deck, such as "WU".
func Colors(deck []*Card) (s string) {
	count := [5]int{}
	for _, c := range deck {
		for i := range count {
			if c.Kind != "land" && c.Kind != "basic" && c.Colors&(1<<i) != 0 {
				count[i]++
			}
		}
	}
	for i, k := range count {
		if k >= 3 {
			s += string("WUBRG"[i])
		}
	}
	return
}

func isBasic(name string) bool { return slices.Contains(Basics[:], name) }
