// Package limited is everything about playing with cards opened from booster
// packs: sets, packs, drafting, deck building, and the computer players that
// draft. It has no I/O, so it runs on the server and in the browser alike.
package limited

// Set is an edition that came in booster packs.
type Set struct {
	Code     string              `json:"code"`
	Name     string              `json:"name"`
	Date     string              `json:"date"`
	Pack     Slots               `json:"pack"`
	Cards    map[string][]string `json:"cards"`           // playable cards by rarity: C, U, R, M, S and L for basics
	Score    map[string][]int    `json:"score,omitempty"` // how early to pick them, 0 to 100, in the order of Cards; -1 if unknown
	Playable int                 `json:"playable"`        // percentage of the set's cards the engine can play
	Missing  []string            `json:"missing,omitempty"`
}

// Slots is how many cards of each sort a pack holds. W is a card of any rarity.
type Slots struct {
	C int `json:"c"`
	U int `json:"u"`
	R int `json:"r"`
	W int `json:"w,omitempty"`
	L int `json:"l,omitempty"`
}

// Draftable reports whether packs of the set are large and varied enough to
// make decks from: the first sets came in packs of eight, for one.
func (s *Set) Draftable() bool {
	return s.Pack.C+s.Pack.U+s.Pack.R+s.Pack.W >= 10 && len(s.Cards["C"])+len(s.Cards["U"]) >= 60
}
