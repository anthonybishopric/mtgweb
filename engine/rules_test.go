package engine_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/engine"
)

type side struct {
	field, hand, lib, grave []string
	full                    bool // stop at every priority
}

// board starts a game in player 0's first main phase with the given cards.
func board(t *testing.T, a, b side) *Game {
	t.Helper()
	return round(t, a, b)
}

// round is board for any number of players: Ann, Bob, Cat and Dan.
func round(t *testing.T, sides ...side) *Game {
	t.Helper()
	db := data.Load().DB
	s := &State{Deal: true, Turn: 3, Phase: Main1, Began: true, Winner: -1, NextItem: 1, Rng: 1, Players: make([]Player, len(sides))}
	for p, x := range sides {
		s.Players[p] = Player{Name: []string{"Ann", "Bob", "Cat", "Dan"}[p], Life: 20, LandsLeft: 1, Full: x.full}
		add := func(names []string, z Zone) (ids []int) {
			for _, n := range names {
				if db.Get(n).Name != n {
					t.Fatalf("no card %q", n)
				}
				id := len(s.Cards)
				s.Cards = append(s.Cards, Card{ID: id, Def: n, Owner: p, Ctrl: p, Base: p, Zone: z})
				ids = append(ids, id)
			}
			return
		}
		s.Field = append(s.Field, add(x.field, Battlefield)...)
		for _, id := range s.Field {
			if n, _ := strconv.Atoi(db.Get(s.Cards[id].Def).Loyalty); n > 0 {
				s.Cards[id].Counters = map[string]int{"LOYALTY": n}
			}
		}
		s.Players[p].Hand = add(x.hand, Hand)
		s.Players[p].Library = add(append([]string{"Plains", "Plains", "Plains"}, x.lib...), Library)
		s.Players[p].Grave = add(x.grave, Graveyard)
	}
	return Resume(db, Saved{Base: s})
}

// do picks options by label. A label starting with "!" must not be offered.
func do(t *testing.T, g *Game, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if g.D == nil {
			t.Fatalf("%q: the game is over", l)
		}
		if l == "none" {
			if err := g.Submit(g.D.Player, Answer{}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		found := -1
		var have []string
		for i, o := range g.D.Options {
			have = append(have, o.Label)
			if o.Label == strings.TrimPrefix(l, "!") && found < 0 {
				found = i
			}
		}
		if strings.HasPrefix(l, "!") {
			if found >= 0 {
				t.Fatalf("%s should not be offered", l[1:])
			}
			continue
		}
		if found < 0 {
			t.Fatalf("no option %q for %q (%s), only %q", l, g.D.Prompt, g.D.Kind, have)
		}
		if err := g.Submit(g.D.Player, Answer{Picks: []int{found}}); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
	}
}

func count(g *Game, z Zone, name string) (n int) {
	for i := range g.S.Cards {
		if c := &g.S.Cards[i]; c.Zone == z && g.DB.Get(c.Def).Name == name {
			n++
		}
	}
	return
}

func find(t *testing.T, g *Game, name string) int {
	t.Helper()
	for _, id := range g.S.Field {
		if g.DB.Get(g.S.Cards[id].Def).Name == name {
			return id
		}
	}
	t.Fatalf("%s is not on the battlefield", name)
	return -1
}

func want(t *testing.T, what string, got, exp int) {
	t.Helper()
	if got != exp {
		t.Errorf("%s is %d, want %d", what, got, exp)
	}
}

func TestBolt(t *testing.T) {
	g := board(t, side{field: []string{"Mountain"}, hand: []string{"Lightning Bolt"}}, side{field: []string{"Serra Angel", "Grizzly Bears"}})
	do(t, g, "Lightning Bolt", "Grizzly Bears")
	want(t, "dead bears", count(g, Graveyard, "Grizzly Bears"), 1)
	want(t, "bolts in graveyard", count(g, Graveyard, "Lightning Bolt"), 1)
	want(t, "angels", count(g, Battlefield, "Serra Angel"), 1)
}

func TestTakeBack(t *testing.T) {
	g := board(t, side{field: []string{"Mountain"}, hand: []string{"Lightning Bolt"}}, side{})
	do(t, g, "Lightning Bolt")
	if err := g.Submit(0, Answer{Cancel: true}); err != ErrCanceled {
		t.Fatal(err)
	}
	want(t, "bolts in hand", count(g, Hand, "Lightning Bolt"), 1)
	do(t, g, "Lightning Bolt", "Bob")
	want(t, "Bob's life", g.S.Players[1].Life, 17)
}

func TestCounterspell(t *testing.T) {
	g := board(t, side{field: []string{"Mountain"}, hand: []string{"Lightning Bolt"}}, side{field: []string{"Island", "Island"}, hand: []string{"Counterspell"}})
	do(t, g, "Lightning Bolt", "Bob", "Counterspell", "Lightning Bolt")
	want(t, "Bob's life", g.S.Players[1].Life, 20)
	want(t, "countered bolt", count(g, Graveyard, "Lightning Bolt"), 1)
}

func TestManaColours(t *testing.T) {
	g := board(t, side{field: []string{"Forest", "Forest"}, hand: []string{"Lightning Bolt", "Grizzly Bears"}}, side{})
	do(t, g, "!Lightning Bolt", "Grizzly Bears")
	want(t, "bears", count(g, Battlefield, "Grizzly Bears"), 1)
}

func TestStatics(t *testing.T) {
	g := board(t, side{field: []string{"Grizzly Bears", "Glorious Anthem", "Forest"}, hand: []string{"Giant Growth"}}, side{field: []string{"Grizzly Bears"}})
	do(t, g, "Giant Growth", "Grizzly Bears")
	want(t, "power", g.Chars(find(t, g, "Grizzly Bears")).P, 6)
	want(t, "Bob's bears' power", g.Chars(g.S.Field[len(g.S.Field)-1]).P, 2)
}

func TestEnterTriggerAndPersist(t *testing.T) {
	g := board(t, side{field: []string{"Plains", "Plains", "Plains", "Plains", "Island"}, hand: []string{"Wrath of God"}}, side{field: []string{"Kitchen Finks"}})
	do(t, g, "Wrath of God")
	f := find(t, g, "Kitchen Finks")
	want(t, "Finks' power", g.Chars(f).P, 2)
	want(t, "Bob's life", g.S.Players[1].Life, 22)
}

func TestCultivate(t *testing.T) {
	g := board(t, side{field: []string{"Forest", "Forest", "Forest"}, hand: []string{"Cultivate"}, lib: []string{"Island", "Swamp"}}, side{})
	do(t, g, "Cultivate")
	if err := g.Submit(0, Answer{Picks: []int{3, 4}}); err != nil {
		t.Fatal(err)
	}
	do(t, g, "Island")
	want(t, "islands in play", count(g, Battlefield, "Island"), 1)
	want(t, "swamps in hand", count(g, Hand, "Swamp"), 1)
}

func attackWith(t *testing.T, g *Game, name string) {
	t.Helper()
	for g.D.Kind == "priority" {
		do(t, g, "Pass")
	}
	if g.D.Kind != "attack" {
		t.Fatalf("expected an attack decision, got %s", g.D.Kind)
	}
	do(t, g, name)
}

func block(g *Game, pairs ...[2]int) error { return g.Submit(1, Answer{Pairs: pairs}) }

func TestMenace(t *testing.T) {
	g := board(t, side{field: []string{"Boggart Brute"}}, side{field: []string{"Grizzly Bears", "Serra Angel"}})
	attackWith(t, g, "Boggart Brute")
	a, b, c := find(t, g, "Boggart Brute"), find(t, g, "Grizzly Bears"), find(t, g, "Serra Angel")
	if err := block(g, [2]int{b, a}); err == nil {
		t.Fatal("one creature blocked a creature with menace")
	}
	if err := block(g, [2]int{b, a}, [2]int{c, a}); err != nil {
		t.Fatal(err)
	}
	if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil { // whom it kills first
		t.Fatal(err)
	}
	want(t, "dead brutes", count(g, Graveyard, "Boggart Brute"), 1)
}

func TestFirstStrikeAndTrample(t *testing.T) {
	g := board(t, side{field: []string{"White Knight", "Colossal Dreadmaw"}}, side{field: []string{"Grizzly Bears", "Grizzly Bears"}})
	do(t, g)
	for g.D.Kind == "priority" {
		do(t, g, "Pass")
	}
	if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	if err := block(g, [2]int{g.S.Field[2], g.S.Field[0]}, [2]int{g.S.Field[3], g.S.Field[1]}); err != nil {
		t.Fatal(err)
	}
	want(t, "knights", count(g, Battlefield, "White Knight"), 1)
	want(t, "bears", count(g, Battlefield, "Grizzly Bears"), 0)
	want(t, "Bob's life", g.S.Players[1].Life, 16)
}

func TestAuraAndFlying(t *testing.T) {
	g := board(t, side{field: []string{"Serra Angel", "Plains", "Plains"}, hand: []string{"Pacifism"}}, side{field: []string{"Grizzly Bears"}})
	do(t, g, "Pacifism", "Grizzly Bears")
	angel, bears := find(t, g, "Serra Angel"), find(t, g, "Grizzly Bears")
	if g.CanBlock(bears, angel) {
		t.Error("bears can block a flyer")
	}
	attackWith(t, g, "Serra Angel")
	want(t, "Bob's life", g.S.Players[1].Life, 16)
	if g.S.Cards[angel].Tapped {
		t.Error("vigilance did not work")
	}
	if g.CanAttack(bears) {
		t.Error("a pacified creature can attack")
	}
}

func TestEquipment(t *testing.T) {
	g := board(t, side{field: []string{"Bonesplitter", "Grizzly Bears", "Forest"}}, side{})
	do(t, g, "Bonesplitter: Equip {1}", "Grizzly Bears")
	want(t, "power", g.Chars(find(t, g, "Grizzly Bears")).P, 4)
}

func TestXAndKicker(t *testing.T) {
	g := board(t, side{field: []string{"Mountain", "Mountain", "Mountain", "Mountain"}, hand: []string{"Blaze"}}, side{})
	do(t, g, "Blaze", "3", "Bob")
	want(t, "Bob's life", g.S.Players[1].Life, 17)
	g = board(t, side{field: []string{"Mountain", "Mountain", "Mountain", "Mountain", "Mountain", "Mountain"}, hand: []string{"Burst Lightning"}}, side{})
	do(t, g, "Burst Lightning", "Yes", "Bob")
	want(t, "Bob's life", g.S.Players[1].Life, 16)
}

func TestFlashbackAndRegenerate(t *testing.T) {
	g := board(t, side{field: []string{"Mountain", "Mountain", "Mountain", "Mountain", "Mountain"}, grave: []string{"Firebolt"}}, side{field: []string{"Swamp", "Drudge Skeletons"}})
	do(t, g, "Firebolt (flashback)", "Drudge Skeletons")
	if g.D.Player != 1 {
		t.Fatal("Bob was not asked")
	}
	do(t, g, g.D.Options[1].Label)
	want(t, "skeletons", count(g, Battlefield, "Drudge Skeletons"), 1)
	want(t, "exiled bolts", count(g, Exile, "Firebolt"), 1)
}

func TestHexproofAndProtection(t *testing.T) {
	g := board(t, side{field: []string{"Swamp", "Swamp"}, hand: []string{"Doom Blade"}}, side{field: []string{"Gladecover Scout", "White Knight"}})
	do(t, g, "!Doom Blade")
}

func TestViewHidesCards(t *testing.T) {
	g := board(t, side{hand: []string{"Lightning Bolt"}, field: []string{"Mountain"}}, side{hand: []string{"Counterspell"}})
	v := g.ViewFor(0, nil)
	for _, c := range v.State.Cards {
		if c.Zone == Library && c.Def != "" || c.Zone == Hand && c.Owner == 1 && c.Def != "" {
			t.Errorf("card %d (%s) is visible", c.ID, c.Def)
		}
	}
	if _, ok := v.Defs["Counterspell"]; ok || v.State.Rng != 0 {
		t.Error("the view leaks hidden information")
	}
	if g.ViewFor(1, nil).Decision != nil {
		t.Error("Bob can see Ann's decision")
	}
}

func TestCostText(t *testing.T) {
	g := board(t, side{field: []string{"Plains", "Plains", "Seal of Fire", "Yahenni, Undying Partisan", "Grizzly Bears", "Merfolk Looter"}}, side{})
	have := map[string]bool{}
	for _, o := range g.D.Options {
		have[o.Label] = true
	}
	for _, l := range []string{"Seal of Fire: Sacrifice this: It deals 2 damage to any target.", "Yahenni, Undying Partisan: Sacrifice another creature: Yahenni, Undying Partisan gains indestructible until end of turn.",
		"Merfolk Looter: {T}: Draw a card, then discard a card."} {
		if !have[l] {
			t.Errorf("no %q among %v", l, have)
		}
	}
}
