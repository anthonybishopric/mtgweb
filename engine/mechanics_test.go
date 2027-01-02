package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// many repeats a card name, for lands.
func many(n int, name string) (out []string) {
	for range n {
		out = append(out, name)
	}
	return
}

func cards(l ...[]string) (out []string) {
	for _, x := range l {
		out = append(out, x...)
	}
	return
}

// pass lets everything resolve until the stack is empty and a player has priority.
func pass(t *testing.T, g *Game) {
	t.Helper()
	for len(g.S.Stack) > 0 && g.D != nil && g.D.Kind == "priority" {
		do(t, g, "Pass")
	}
}

// until answers every question with its first option until the turn and phase come.
func until(t *testing.T, g *Game, turn int, ph Phase) {
	t.Helper()
	g.SetFull(0, true) // or steps in which nothing can be done go by
	for i := 0; i < 400 && g.D != nil && (g.S.Turn < turn || g.S.Phase != ph || g.D.Kind != "priority"); i++ {
		a := Answer{}
		if g.D.Kind == "priority" || g.D.Min > 0 {
			for k := range max(1, g.D.Min) {
				a.Picks = append(a.Picks, k)
			}
		}
		if err := g.Submit(g.D.Player, a); err != nil {
			t.Fatalf("%s: %v", g.D.Prompt, err)
		}
	}
	if g.S.Turn != turn || g.S.Phase != ph {
		t.Fatalf("stopped on turn %d in phase %d", g.S.Turn, g.S.Phase)
	}
}

func pt(t *testing.T, g *Game, id, p, x int) {
	t.Helper()
	if c := g.Chars(id); c.P != p || c.T != x {
		t.Errorf("%s is %d/%d, want %d/%d", g.Def(id).Name, c.P, c.T, p, x)
	}
}

func TestPlaneswalker(t *testing.T) {
	g := board(t, side{field: many(4, "Plains"), hand: []string{"Gideon, Ally of Zendikar"}}, side{field: []string{"Grizzly Bears"}})
	do(t, g, "Gideon, Ally of Zendikar")
	pass(t, g)
	id := find(t, g, "Gideon, Ally of Zendikar")
	want(t, "loyalty", g.S.Cards[id].Counters["LOYALTY"], 4)
	pick(t, g, "[0]")
	pass(t, g)
	want(t, "tokens", len(g.S.Field), 7)
	for _, o := range g.D.Options {
		if o.Ref != nil && o.Ref.I == id {
			t.Errorf("a second loyalty ability is offered: %s", o.Label)
		}
	}
	until(t, g, 4, BeginCombat)
}

// pick chooses the first option whose label contains a text.
func pick(t *testing.T, g *Game, parts ...string) {
	t.Helper()
next:
	for _, part := range parts {
		if g.D == nil {
			t.Fatalf("%q: the game is over", part)
		}
		var have []string
		for i, o := range g.D.Options {
			have = append(have, o.Label)
			if strings.Contains(o.Label, part) {
				if err := g.Submit(g.D.Player, Answer{Picks: []int{i}}); err != nil {
					t.Fatalf("%s: %v", part, err)
				}
				continue next
			}
		}
		t.Fatalf("no option with %q for %q (%s), only %q", part, g.D.Prompt, g.D.Kind, have)
	}
}

func TestMorph(t *testing.T) {
	g := board(t, side{field: many(5, "Island"), hand: []string{"Willbender"}}, side{})
	pick(t, g, "face down")
	pass(t, g)
	id := g.S.Field[5]
	pt(t, g, id, 2, 2)
	v := g.ViewFor(1, nil)
	if v.State.Cards[id].Def != "" || v.State.Cards[id].As != "facedown" {
		t.Errorf("Bob sees %+v", v.State.Cards[id])
	}
	if g.ViewFor(0, nil).State.Cards[id].Def == "" {
		t.Error("Ann cannot see her own card")
	}
	g.S.Cards[id].Sick = false
	pick(t, g, "ace up")
	pass(t, g)
	pt(t, g, id, 1, 2)
}

func TestTwoFaces(t *testing.T) {
	t.Run("modal", func(t *testing.T) {
		g := board(t, side{hand: []string{"Shatterskull Smashing"}}, side{})
		pick(t, g, "Shatterskull, the Hammer Pass", "No")
		if !g.Chars(g.S.Field[0]).Is("Land") {
			t.Error("the back face is not a land")
		}
	})
	t.Run("transform", func(t *testing.T) {
		g := board(t, side{field: []string{"Delver of Secrets"}, lib: []string{"Lightning Bolt"}}, side{})
		until(t, g, 5, Main1)
		if g.Def(g.S.Field[0]).Name != "Insectile Aberration" {
			t.Errorf("Delver is %s", g.Def(g.S.Field[0]).Name)
		}
		pt(t, g, g.S.Field[0], 3, 2)
	})
	t.Run("adventure", func(t *testing.T) {
		g := board(t, side{field: many(4, "Swamp"), hand: []string{"Foulmire Knight"}}, side{})
		pick(t, g, "Profane Insight")
		pass(t, g)
		want(t, "exiled knights", count(g, Exile, "Foulmire Knight"), 1)
		pick(t, g, "Foulmire Knight")
		pass(t, g)
		find(t, g, "Foulmire Knight")
	})
	t.Run("split", func(t *testing.T) {
		g := board(t, side{field: []string{"Mountain", "Mountain"}, hand: []string{"Fire"}}, side{})
		pick(t, g, "Fire", "Bob")
		pass(t, g)
		want(t, "Bob's life", g.S.Players[1].Life, 18)
	})
}

func TestSaga(t *testing.T) {
	g := board(t, side{field: many(3, "Plains"), hand: []string{"History of Benalia"}}, side{})
	do(t, g, "History of Benalia")
	pass(t, g)
	id := find(t, g, "History of Benalia")
	want(t, "lore", g.S.Cards[id].Counters["LORE"], 1)
	want(t, "permanents", len(g.S.Field), 5)
	until(t, g, 5, Main1)
	pass(t, g)
	want(t, "permanents after chapter two", len(g.S.Field), 6)
	until(t, g, 7, Main2)
	want(t, "finished sagas", count(g, Graveyard, "History of Benalia"), 1)
}

func TestMonarch(t *testing.T) {
	g := board(t, side{field: many(4, "Swamp"), hand: []string{"Thorn of the Black Rose"}}, side{lib: []string{"Swamp"}})
	do(t, g, "Thorn of the Black Rose")
	pass(t, g)
	want(t, "monarch", g.S.Monarch, 1)
}

func TestDungeon(t *testing.T) {
	g := board(t, side{field: many(4, "Plains"), hand: []string{"Veteran Dungeoneer"}}, side{})
	do(t, g, "Veteran Dungeoneer")
	pass(t, g)
	pick(t, g, "Lost Mine")
	pass(t, g)
	for g.D.Kind == "choose" {
		do(t, g, "none")
	}
	if g.S.Players[0].Dungeon == "" {
		t.Error("Ann is in no dungeon")
	}
}

func TestSuspend(t *testing.T) {
	g := board(t, side{field: []string{"Mountain"}, hand: []string{"Rift Bolt"}}, side{})
	pick(t, g, "uspend")
	want(t, "exiled", count(g, Exile, "Rift Bolt"), 1)
	until(t, g, 5, Upkeep)
	pass(t, g)
	pick(t, g, "Rift Bolt", "Bob")
	pass(t, g)
	want(t, "Bob's life", g.S.Players[1].Life, 17)
}

func TestForetellAndPlot(t *testing.T) {
	g := board(t, side{field: many(2, "Mountain"), hand: []string{"Demon Bolt"}}, side{field: []string{"Grizzly Bears"}})
	pick(t, g, "oretell")
	if g.ViewFor(1, nil).State.Cards[2].Def != "" {
		t.Error("Bob sees the foretold card")
	}
	do(t, g, "!Demon Bolt")
	until(t, g, 5, Main1)
	pick(t, g, "Demon Bolt", "Grizzly Bears")
	pass(t, g)
	want(t, "dead bears", count(g, Graveyard, "Grizzly Bears"), 1)

	g = board(t, side{field: many(2, "Mountain"), hand: []string{"Slickshot Show-Off"}}, side{})
	pick(t, g, "lot")
	until(t, g, 5, Main1)
	pick(t, g, "Slickshot Show-Off")
	pass(t, g)
	find(t, g, "Slickshot Show-Off")
}

func TestMadnessAndCycling(t *testing.T) {
	g := board(t, side{field: many(3, "Swamp"), hand: []string{"Fiery Temper", "Street Wraith"}}, side{})
	pick(t, g, "ycling")
	pass(t, g)
	want(t, "life", g.S.Players[0].Life, 18)
	want(t, "hand", len(g.S.Players[0].Hand), 2)
}

func TestEscapeAndDelve(t *testing.T) {
	g := board(t, side{field: many(1, "Mountain"), hand: nil, grave: cards([]string{"Ox of Agonas"}, many(8, "Shock"))}, side{})
	do(t, g, "!Ox of Agonas")
	g = board(t, side{field: many(2, "Mountain"), grave: cards([]string{"Ox of Agonas"}, many(8, "Shock"))}, side{})
	pick(t, g, "Ox of Agonas")
	pass(t, g)
	id := find(t, g, "Ox of Agonas")
	pt(t, g, id, 5, 3)
	want(t, "shocks exiled", count(g, Exile, "Shock"), 8)
	g = board(t, side{field: many(1, "Swamp"), hand: []string{"Gurmag Angler"}, grave: many(6, "Shock")}, side{})
	do(t, g, "Gurmag Angler")
	for g.D.Kind == "choose" {
		a := Answer{}
		for i := range g.D.Max {
			a.Picks = append(a.Picks, i)
		}
		if err := g.Submit(0, a); err != nil {
			t.Fatal(err)
		}
	}
	pass(t, g)
	find(t, g, "Gurmag Angler")
}

func TestRoom(t *testing.T) {
	g := board(t, side{field: many(8, "Plains"), hand: []string{"Dazzling Theater"}}, side{})
	pick(t, g, "Dazzling Theater")
	pass(t, g)
	pick(t, g, "nlock")
	pass(t, g)
}

func TestRing(t *testing.T) {
	g := board(t, side{field: cards(many(1, "Island"), []string{"Grizzly Bears"}), hand: []string{"Birthday Escape"}}, side{})
	do(t, g, "Birthday Escape")
	pass(t, g)
	if id := find(t, g, "Grizzly Bears"); !g.Chars(id).Is("Legendary") {
		t.Errorf("the ring-bearer is %v", g.Chars(id).Types)
	}
}

func TestBestow(t *testing.T) {
	g := board(t, side{field: cards(many(7, "Forest"), []string{"Grizzly Bears"}), hand: []string{"Boon Satyr"}}, side{field: []string{"Swamp"}, hand: []string{"Fatal Push"}})
	pick(t, g, "estow", "Grizzly Bears")
	for len(g.S.Stack) > 0 {
		do(t, g, "Pass")
	}
	pt(t, g, find(t, g, "Grizzly Bears"), 6, 4)
	for g.D.Player != 1 {
		do(t, g, map[bool]string{true: "Pass", false: "none"}[g.D.Kind == "priority"])
	}
	do(t, g, "Fatal Push", "Grizzly Bears")
	pass(t, g)
	if id := find(t, g, "Boon Satyr"); !g.Chars(id).Is("Creature") {
		t.Error("the Satyr did not become a creature")
	}
}

func TestCascade(t *testing.T) {
	g := board(t, side{field: cards(many(2, "Forest"), many(2, "Mountain")), hand: []string{"Bloodbraid Elf"}, lib: []string{"Grizzly Bears", "Colossal Dreadmaw"}}, side{})
	do(t, g, "Bloodbraid Elf")
	do(t, g, "Yes")
	pass(t, g)
	find(t, g, "Bloodbraid Elf")
	find(t, g, "Grizzly Bears")
}

func TestVehicle(t *testing.T) {
	g := board(t, side{field: []string{"Smuggler's Copter", "Grizzly Bears"}}, side{})
	pick(t, g, "rew", "Grizzly Bears")
	pass(t, g)
	if !g.Chars(find(t, g, "Smuggler's Copter")).Is("Creature") || !g.S.Cards[find(t, g, "Grizzly Bears")].Tapped {
		t.Error("the Copter was not crewed")
	}
}

func TestConvoke(t *testing.T) {
	g := board(t, side{field: []string{"Forest", "Llanowar Elves", "Grizzly Bears"}, hand: []string{"Siege Wurm"}}, side{})
	do(t, g, "!Siege Wurm")
	g = board(t, side{field: cards(many(5, "Forest"), []string{"Llanowar Elves", "Grizzly Bears"}), hand: []string{"Siege Wurm"}}, side{})
	do(t, g, "Siege Wurm")
	for g.D.Kind == "choose" {
		do(t, g, "none")
	}
	pass(t, g)
	find(t, g, "Siege Wurm")
}

func TestDayAndNight(t *testing.T) {
	g := board(t, side{field: cards(many(5, "Mountain")), hand: []string{"Village Watch"}}, side{})
	do(t, g, "Village Watch")
	pass(t, g)
	id := find(t, g, "Village Watch")
	until(t, g, 5, Main1)
	if g.Def(id).Name != "Village Reavers" {
		t.Errorf("nobody cast a spell, yet it is %s", g.Def(id).Name)
	}
}

func TestStation(t *testing.T) {
	g := board(t, side{field: []string{"Uthros Research Craft", "Serra Angel"}}, side{})
	pick(t, g, "tation")
	for g.D.Kind == "choose" {
		pick(t, g, "Serra Angel")
	}
	pass(t, g)
	want(t, "charge counters", g.S.Cards[find(t, g, "Uthros Research Craft")].Counters["CHARGE"], 4)
}

func TestAttackPlaneswalker(t *testing.T) {
	g := board(t, side{field: []string{"Serra Angel"}}, side{hand: []string{"Jace Beleren"}})
	for i := range g.S.Cards {
		if c := &g.S.Cards[i]; c.Def == "Jace Beleren" {
			c.Zone, c.Counters = Battlefield, map[string]int{"LOYALTY": 3}
			g.S.Field = append(g.S.Field, i)
		}
	}
	g.S.Players[1].Hand = nil
	g = Resume(g.DB, Saved{Base: g.S})
	attackWith(t, g, "Serra Angel")
	do(t, g, "Jace Beleren")
	for g.D.Kind == "priority" && g.S.Phase < Main2 {
		do(t, g, "Pass")
	}
	want(t, "dead walkers", count(g, Graveyard, "Jace Beleren"), 1)
	want(t, "Bob's life", g.S.Players[1].Life, 20)
}

// A crash in one card's rules drops that card's effect and nothing else.
func TestFault(t *testing.T) {
	g := board(t, side{field: []string{"Mountain"}, hand: []string{"Lightning Bolt"}}, side{field: []string{"Grizzly Bears"}})
	do(t, g, "Lightning Bolt", "Bob")
	db := NewDB()
	db.Cards = g.DB.Cards
	faults := 0
	db.Fault = func(any, []byte) { faults++ }
	s := g.S.Clone()
	s.Stack = []Item{{ID: 99, Kind: "ability", Def: "Grizzly Bears", Src: Ref{K: "c", I: 2}, Ctrl: 0, Text: "broken", Parts: []Part{{Key: "A:7", Targets: []Ref{PlayerRef(1)}}}}}
	s.Passes = 2
	g = Resume(db, Saved{Base: s})
	want(t, "faults", faults, 1)
	if g.D == nil || g.D.Kind != "priority" || len(g.S.Stack) != 0 {
		t.Errorf("the game did not go on: %+v", g.D)
	}
}

// Some filters are about the target, not about the card that has them.
func TestReferredFilter(t *testing.T) {
	g := board(t, side{field: many(4, "Tundra"), hand: []string{"Detention Sphere"}}, side{field: []string{"Grizzly Bears", "Grizzly Bears", "Hill Giant"}})
	do(t, g, "Detention Sphere")
	for i := 0; i < 20 && g.D != nil && (len(g.S.Stack) > 0 || g.D.Kind != "priority"); i++ {
		a := Answer{Picks: []int{0}}
		for k, o := range g.D.Options {
			if g.D.Kind == "target" && strings.Contains(o.Label, "Grizzly") {
				a.Picks = []int{k}
			}
		}
		if err := g.Submit(g.D.Player, a); err != nil {
			t.Fatal(err)
		}
	}
	find(t, g, "Detention Sphere")
	find(t, g, "Hill Giant")
	for _, id := range g.S.Field {
		if g.Def(id).Name == "Grizzly Bears" {
			t.Error("a Grizzly Bears was not exiled")
		}
	}
}

// Whoever plays somebody else's turn is asked as often as they want to be
// themselves, whatever the other player has set (Forge #13587).
func TestRuledStops(t *testing.T) {
	for _, everywhere := range []bool{true, false} {
		g := board(t, side{field: append(many(4, "Plains"), "Mindslaver")}, side{})
		g.SetFull(0, everywhere)
		g.SetFull(1, !everywhere)
		pick(t, g, "Mindslaver", "Bob")
		asked := 0
		for i := 0; i < 60 && g.D != nil && !(g.S.Active == 1 && g.S.Phase > Draw); i++ {
			if g.S.Active == 1 && g.S.Phase == Upkeep && g.S.Priority == 1 {
				want(t, "who is asked", g.D.Player, 0)
				asked++
			}
			a := Answer{}
			for k := range max(1, g.D.Min) {
				a.Picks = append(a.Picks, k)
			}
			if err := g.Submit(g.D.Player, a); err != nil {
				t.Fatalf("%s: %v", g.D.Prompt, err)
			}
		}
		want(t, "turn", g.S.Active, 1)
		want(t, "times asked in Bob's upkeep", asked, map[bool]int{true: 1, false: 0}[everywhere])
	}
}
