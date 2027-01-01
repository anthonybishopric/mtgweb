package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// A creature that was blocked stays so when its blocker is gone, and deals no damage then.
func TestBlockedForGood(t *testing.T) {
	for _, trick := range []string{"Lightning Strike", "Lightning Helix", "Murder", "Swords to Plowshares", "Unsummon"} {
		for _, at := range []string{"Serra Angel", "Wind Drake", "Boros Swiftblade"} {
			g := board(t, side{field: []string{at, "Mountain", "Mountain", "Swamp", "Swamp", "Plains", "Plains", "Island"}, full: true, hand: []string{trick}}, side{field: []string{"Cloud Sprite", "Giant Spider"}})
			for g.D != nil && g.D.Kind != "attack" && g.S.Turn == 3 {
				pick(t, g, "Pass")
			}
			if err := g.Submit(g.D.Player, Answer{Picks: []int{0}}); err != nil {
				t.Fatal(err)
			}
			killed := false
			for g.D != nil && g.S.Phase <= Damage && g.S.Turn == 3 {
				if g.D.Kind == "block" {
					if err := g.Submit(g.D.Player, Answer{Pairs: [][2]int{{g.D.Options[0].Ref.I, g.D.Options[0].Can[0]}}}); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if g.D.Player == 0 && g.S.Phase == Blockers && !killed && options(g, trick) > 0 {
					killed = true
					b := g.S.Cards[g.S.Attacks[0].Blockers[0].I].Def
					pick(t, g, trick, b)
					continue
				}
				if err := g.Submit(g.D.Player, Answer{Picks: []int{0}}); err != nil {
					t.Fatal(err)
				}
			}
			if !killed || g.S.Players[1].Life < 20 {
				t.Errorf("%s, and %s for its blocker (%v): Bob has %d life", at, trick, killed, g.S.Players[1].Life)
			}
		}
	}
}
