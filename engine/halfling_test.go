package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// Mana that is only for some spells, and keeps them from being countered.
func TestDelightedHalfling(t *testing.T) {
	blue := side{full: true, field: many(2, "Island"), hand: []string{"Counterspell"}, lib: many(9, "Island")}
	for _, x := range []struct {
		what, spell string
		field       []string
		byHand      []string // what to tap first
		can, stays  bool
	}{
		{"any colour for a legendary spell", "Isamaru, Hound of Konda", []string{"Delighted Halfling"}, nil, true, true},
		{"no colour for another", "Savannah Lions", []string{"Delighted Halfling"}, nil, false, false},
		{"no colour for another, with lands", "Grizzly Bears", []string{"Delighted Halfling", "Mountain"}, nil, false, false},
		{"{C} for another", "Grizzly Bears", []string{"Delighted Halfling", "Forest"}, nil, true, false},
		{"generic mana for a legendary spell", "Adeline, Resplendent Cathar", cards(many(2, "Plains"), []string{"Delighted Halfling"}), nil, true, true},
		{"legendary, when lands alone would do", "Isamaru, Hound of Konda", []string{"Plains", "Delighted Halfling"}, nil, true, true},
		{"legendary, paid with lands by choice", "Isamaru, Hound of Konda", []string{"Plains", "Delighted Halfling"}, []string{"Plains: "}, true, false},
		{"legendary, with its {C} by choice", "Adeline, Resplendent Cathar", cards(many(2, "Plains"), []string{"Delighted Halfling"}), []string{"Delighted Halfling: "}, true, false},
		{"Boseiju for a sorcery", "Divination", []string{"Island", "Island", "Boseiju, Who Shelters All"}, nil, true, true},
		{"Boseiju by hand", "Divination", []string{"Island", "Island", "Island", "Boseiju, Who Shelters All"}, []string{"Boseiju, Who Shelters All: "}, true, true},
		{"Boseiju for a creature", "Hill Giant", []string{"Mountain", "Mountain", "Mountain", "Boseiju, Who Shelters All"}, []string{"Boseiju, Who Shelters All: "}, true, false},
	} {
		g := board(t, side{full: true, field: x.field, hand: []string{x.spell}, lib: many(9, "Plains")}, blue)
		pick(t, g, x.byHand...)
		if can := options(g, x.spell) > 0; can != x.can {
			t.Errorf("%s: can cast %v", x.what, can)
			continue
		} else if !can {
			continue
		}
		pick(t, g, x.spell)
		for g.D.Player != 1 {
			do(t, g, "Pass")
		}
		pick(t, g, "Counterspell", x.spell)
		settle(t, g)
		countered := count(g, Battlefield, x.spell) == 0 && len(g.S.Players[0].Hand) == 0 // Divination draws
		if countered == x.stays {
			t.Errorf("%s: countered %v", x.what, countered)
		}
	}
	// It is no help with the abilities of legendary permanents.
	g := table(t, side{field: []string{"Delighted Halfling", "Kumano, Master Yamabushi", "Mountain"}}, side{})
	want(t, "Kumano's ability, for {1}{R}", options(g, "Kumano"), 1) // with {C} and the Mountain
	g = table(t, side{field: []string{"Delighted Halfling", "Kumano, Master Yamabushi", "Island"}}, side{})
	want(t, "Kumano's ability without red", options(g, "Kumano"), 0)
}

func TestCavernOfSouls(t *testing.T) {
	for _, x := range []struct {
		what, spell string
		lands       []string
		can, stays  bool
	}{
		{"a creature of the type", "Raging Goblin", nil, true, true},
		{"generic mana for the type", "Goblin Piker", []string{"Mountain"}, true, true},
		{"a creature of another type", "Savannah Lions", nil, false, false},
		{"{C} for another type", "Grizzly Bears", []string{"Forest"}, true, false},
		{"a spell that is no creature", "Shock", nil, false, false},
	} {
		blue := side{full: true, field: many(2, "Island"), hand: []string{"Counterspell"}, lib: many(9, "Island")}
		g := board(t, side{full: true, field: x.lands, hand: []string{"Cavern of Souls", x.spell}}, blue)
		pick(t, g, "Cavern of Souls")
		settle(t, g, "Goblin")
		if can := options(g, x.spell) > 0; can != x.can {
			t.Errorf("%s: can cast %v", x.what, can)
			continue
		} else if !can {
			continue
		}
		pick(t, g, x.spell)
		for g.D.Player != 1 {
			do(t, g, "Pass")
		}
		pick(t, g, "Counterspell", x.spell)
		settle(t, g)
		if stays := count(g, Battlefield, x.spell) == 1; stays != x.stays {
			t.Errorf("%s: it resolved: %v", x.what, stays)
		}
	}
}
