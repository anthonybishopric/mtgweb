package limited

import (
	"math/rand/v2"
	"slices"
)

// Open makes the cards of a booster pack. Basic lands are left out: there are
// as many as anybody wants when decks are built.
func (s *Set) Open(r *rand.Rand) (pack []string) {
	take := func(rarity string) bool {
		var from []string
		for _, n := range s.Cards[rarity] {
			if !slices.Contains(pack, n) {
				from = append(from, n)
			}
		}
		if len(from) == 0 {
			return false
		}
		pack = append(pack, from[r.IntN(len(from))])
		return true
	}
	rare := func() {
		// A mythic takes the place of one rare in eight.
		if r.IntN(8) != 0 || !take("M") {
			_ = take("R") || take("M") || take("U")
		}
	}
	for range s.Pack.R {
		rare()
	}
	for range s.Pack.U {
		_ = take("U") || take("C")
	}
	for range s.Pack.C {
		_ = take("C") || take("U")
	}
	for range s.Pack.W {
		switch x := r.IntN(100); {
		case x < 8:
			rare()
		case x < 12 && take("S"):
		case x < 40:
			_ = take("U") || take("C")
		default:
			_ = take("C") || take("U")
		}
	}
	if len(pack) == 0 { // a set with nothing but special cards
		for range 14 {
			_ = take("S") || take("R")
		}
	}
	return
}

// RarityOf is the letter for how rare a card of the set is, or "".
func (s *Set) RarityOf(name string) string {
	for r, l := range s.Cards {
		if slices.Contains(l, name) {
			return r
		}
	}
	return ""
}

// ScoreOf finds how early a card of the set is picked, or -1.
func (s *Set) ScoreOf(name string) int {
	for r, l := range s.Score {
		if i := slices.Index(s.Cards[r], name); i >= 0 && i < len(l) {
			return l[i]
		}
	}
	return -1
}
