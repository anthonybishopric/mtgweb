package engine_test

import (
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/engine"
)

// led is a board where Ann has a commander in the command zone.
func led(t *testing.T, name string, a, b side) *Game {
	t.Helper()
	return change(table(t, a, b), func(s *State) {
		id := len(s.Cards)
		s.Cards = append(s.Cards, Card{ID: id, Def: name, Zone: CommandZone})
		s.Players[0].Command = []int{id}
		s.Commanders = []Commander{{ID: id}}
		s.Players[0].Life, s.Players[1].Life = 40, 40
	})
}

func TestCommanderTax(t *testing.T) {
	bear := "Isamaru, Hound of Konda"
	g := led(t, bear, side{field: many(9, "Plains"), hand: []string{"Swords to Plowshares", "Swords to Plowshares"}}, side{})
	for i, spent := range []int{1, 1 + 3} { // {W}, then {2}{W}
		pick(t, g, bear)
		settle(t, g)
		tapped := 0
		for _, id := range g.S.Field {
			if g.S.Cards[id].Tapped {
				tapped++
			}
		}
		want(t, "mana spent", tapped, spent+i)
		pick(t, g, "Swords to Plowshares", bear)
		settle(t, g, "Yes")
		want(t, "commanders in the command zone", count(g, CommandZone, bear), 1)
	}
	want(t, "casts", g.S.Commanders[0].Casts, 2)
	do(t, g, "!"+bear, "!"+bear+" (commander tax {4})") // only three lands are left
}

func TestCommanderStays(t *testing.T) {
	bear := "Isamaru, Hound of Konda"
	g := led(t, bear, side{field: cards(many(9, "Plains"), []string{"Island"}), hand: []string{"Swords to Plowshares", "Unsummon"}}, side{})
	pick(t, g, bear)
	settle(t, g)
	h := change(g, func(*State) {})
	pick(t, g, "Swords to Plowshares", bear)
	settle(t, g, "No") // and it is not asked again
	want(t, "commanders in exile", count(g, Exile, bear), 1)
	pick(t, h, "Unsummon", bear)
	settle(t, h, "Yes")
	want(t, "commanders in the command zone", count(h, CommandZone, bear), 1)
}

func TestCommanderDamage(t *testing.T) {
	g := led(t, "Craw Wurm", side{field: []string{"Hill Giant"}}, side{})
	g = change(g, func(s *State) {
		s.Commanders[0].ID = cardIn(t, s, "Hill Giant").ID
		s.Commanders[0].Dmg[1] = 17
	})
	attackWith(t, g, "Hill Giant")
	to(t, g, 3, Main2)
	want(t, "damage from the commander", g.S.Commanders[0].Dmg[1], 20)
	want(t, "Bob's life", g.S.Players[1].Life, 37)
	to(t, g, 5, Main1)
	attackWith(t, g, "Hill Giant")
	for !g.S.Over && g.S.Turn == 5 {
		answer(t, g, "Pass")
	}
	if !g.S.Over || g.S.Winner != 0 {
		t.Error("23 combat damage from a commander did not win")
	}
}

func TestCommanderGame(t *testing.T) {
	db := data.Load().DB
	deck := many(60, "Plains")
	g := NewGame(db, 5, []Seat{{Name: "Ann", Deck: deck, Life: 40, Leads: []Lead{{Name: "The Prismatic Piper", Color: Blue}, {Name: "Isamaru, Hound of Konda"}}},
		{Name: "Bob", Deck: deck, Life: 40, Leads: []Lead{{Name: "Coram, the Undertaker"}}}})
	want(t, "Ann's identity", int(g.S.Players[0].Identity), int(White|Blue))
	want(t, "Bob's identity", int(g.S.Players[1].Identity), int(Black|Red|Green))
	want(t, "Bob's life", g.S.Players[1].Life, 40)
	want(t, "Ann's hand", len(g.S.Players[0].Hand), 7)
	piper := g.S.Players[0].Command[0]
	want(t, "the Piper's colour", int(g.Chars(piper).Colors), int(Blue))
	v := g.ViewFor(1, nil)
	want(t, "commanders that Bob sees", len(v.State.Players[0].Command), 2)
	if v.State.Cards[piper].Def == "" {
		t.Error("a commander is hidden")
	}
}

func TestIsCommander(t *testing.T) {
	g := led(t, "Isamaru, Hound of Konda", side{field: cards(many(3, "Swamp"), many(3, "Plains")), hand: []string{"Will of the Abzan"}, grave: []string{"Hill Giant"}}, side{field: []string{"Grizzly Bears"}})
	pick(t, g, "Isamaru")
	settle(t, g)
	pick(t, g, "Will of the Abzan") // both modes, as there is a commander
	want(t, "modes to choose at most", g.D.Max, 2)
}

func TestLandCommander(t *testing.T) {
	city := "The Magical City, New"
	g := led(t, city, side{field: many(1, "Plains")}, side{})
	pick(t, g, city)
	settle(t, g)
	want(t, "Cities", count(g, Battlefield, city), 1)
	want(t, "casts", g.S.Commanders[0].Casts, 1)
	g = led(t, city, side{field: many(1, "Plains")}, side{})
	g = change(g, func(s *State) { s.Commanders[0].Casts = 1 })
	if offered(g, city) {
		t.Error("the tax on a land was not asked for")
	}
}
