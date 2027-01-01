package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// These cards of the preconstructed and tournament decks came last.

func TestStrategicBetrayal(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Strategic Betrayal"}}, side{field: []string{"Hill Giant"}, grave: []string{"Shock", "Grizzly Bears"}}))
	pick(t, g, "Strategic Betrayal", "Bob")
	settle(t, g, "Hill Giant")
	for _, n := range []string{"Hill Giant", "Shock", "Grizzly Bears"} {
		want(t, n+" in exile", count(g, Exile, n), 1)
	}
}

func TestGhostVacuum(t *testing.T) {
	g := rich(table(t, side{field: []string{"Ghost Vacuum"}}, side{grave: []string{"Serra Angel"}}))
	pick(t, g, "Ghost Vacuum", "Serra Angel")
	settle(t, g)
	want(t, "in exile", count(g, Exile, "Serra Angel"), 1)
	g = rich(with(g, t, "Ghost Vacuum", func(c *Card) { c.Tapped = false }))
	pick(t, g, "Put each creature card")
	settle(t, g)
	id := find(t, g, "Serra Angel")
	pt(t, g, id, 1, 1)
	if !g.Chars(id).Is("Spirit") || !g.Chars(id).Is("Angel") || g.S.Cards[id].Ctrl != 0 || g.S.Cards[id].Counters["Flying"] != 1 {
		t.Errorf("it is %v with %v", g.Chars(id).Types, g.S.Cards[id].Counters)
	}
}

func TestDayOfBlackSun(t *testing.T) {
	g := table(t, side{field: many(5, "Swamp"), hand: []string{"Day of Black Sun"}}, side{field: []string{"Darksteel Myr", "Hill Giant"}})
	pick(t, g, "Day of Black Sun")
	settle(t, g, "3")
	want(t, "Hill Giant", count(g, Battlefield, "Hill Giant"), 1)
	want(t, "the indestructible one", count(g, Battlefield, "Darksteel Myr"), 0)
}

func TestMyriadLandscape(t *testing.T) {
	g := table(t, side{field: []string{"Myriad Landscape", "Forest", "Forest"}, lib: []string{"Island", "Swamp", "Island"}}, side{})
	pick(t, g, "Search your library")
	settleTo(t, g, "search")
	do(t, g, "Island", "!Swamp", "Island")
	settle(t, g)
	want(t, "Islands", count(g, Battlefield, "Island"), 2)
}

func TestPathOfAncestry(t *testing.T) {
	for spell, x := range map[string]int{"Savannah Lions": 1, "Grizzly Bears": 0} { // the commander is a Cat
		g := led(t, "Jazal Goldmane", side{field: []string{"Path of Ancestry", "Forest"}, hand: []string{spell}}, side{})
		if spell == "Savannah Lions" {
			g = change(g, func(s *State) { cardIn(t, s, "Forest").Tapped = true })
		}
		g = change(g, func(s *State) { s.Players[0].Identity = White | Green })
		pick(t, g, spell)
		want(t, "triggers with "+spell, len(g.S.Stack)-1, x)
	}
}

func TestOpalPalace(t *testing.T) {
	g := led(t, "Isamaru, Hound of Konda", side{field: []string{"Opal Palace", "Wastes"}}, side{})
	g = change(g, func(s *State) { s.Players[0].Identity, s.Commanders[0].Casts = White, 0 })
	pick(t, g, "Isamaru")
	settle(t, g)
	want(t, "counters", counters(t, g, "Isamaru, Hound of Konda", "P1P1"), 1)
}

func TestStudyHall(t *testing.T) {
	g := led(t, "Isamaru, Hound of Konda", side{field: []string{"Study Hall", "Wastes"}}, side{})
	pick(t, g, "Isamaru")
	want(t, "on the stack", len(g.S.Stack), 2)
	settle(t, g)
}

func TestPawpatchRecruit(t *testing.T) {
	g := turnOf(rich(table(t, side{field: []string{"Pawpatch Recruit", "Hill Giant", "Grizzly Bears"}}, side{hand: []string{"Shock"}})), 1)
	pick(t, g, "Shock", "Hill Giant")
	want(t, "who aims", settleTo(t, g, "target"), 0)
	do(t, g, "!Hill Giant", "Grizzly Bears")
	settle(t, g)
	want(t, "counters", counters(t, g, "Grizzly Bears", "P1P1"), 1)
}

func TestNowhereToRun(t *testing.T) {
	for _, x := range []struct {
		field []string
		dies  int
	}{{[]string{"Nowhere to Run"}, 1}, {nil, 0}} {
		g := rich(table(t, side{field: x.field, hand: []string{"Swords to Plowshares"}}, side{field: []string{"Purple Worm"}}))
		g = change(g, func(s *State) {
			s.Players[0].Pool, s.Players[0].Keep = [6]int{1}, [6]int{1}
		})
		pick(t, g, "Swords to Plowshares", "Purple Worm")
		settle(t, g)
		want(t, "exiled", count(g, Exile, "Purple Worm"), x.dies)
	}
	g := rich(table(t, side{field: []string{"Nowhere to Run"}, hand: []string{"Murder"}}, side{field: []string{"Slippery Bogle"}}))
	pick(t, g, "Murder", "Slippery Bogle")
	settle(t, g)
	want(t, "the hexproof one", count(g, Graveyard, "Slippery Bogle"), 1)
}

func TestSteelHellkite(t *testing.T) {
	g := rich(table(t, side{field: []string{"Steel Hellkite", "Hill Giant"}}, side{field: []string{"Craw Wurm", "Oblivion Ring", "Sol Ring"}}))
	charge(t, g, Main2, "none")
	g = rich(g)
	pick(t, g, "Destroy each nonland")
	settle(t, g, "3")
	want(t, "Oblivion Ring", count(g, Graveyard, "Oblivion Ring"), 1)
	want(t, "Sol Ring", count(g, Battlefield, "Sol Ring"), 1)
}

func TestWarRoom(t *testing.T) {
	g := rich(table(t, side{field: []string{"War Room"}}, side{}))
	want(t, "offered without a commander", options(g, "Draw a card"), 0)
	g = change(rich(led(t, "Isamaru, Hound of Konda", side{field: []string{"War Room"}}, side{})), func(s *State) { s.Players[0].Identity = White | Blue })
	pick(t, g, "Draw a card")
	settle(t, g)
	want(t, "life", g.S.Players[0].Life, 38)
	want(t, "hand", hand(g, 0), 1)
}

func TestCovetedJewel(t *testing.T) {
	g := table(t, side{field: []string{"Hill Giant", "Craw Wurm"}}, side{field: []string{"Coveted Jewel"}})
	charge(t, g, Main2)
	want(t, "drawn", hand(g, 0), 3) // once, not for each
	want(t, "who has it", g.S.Cards[find(t, g, "Coveted Jewel")].Ctrl, 0)
}

func TestTerastodon(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Terastodon"}}, side{field: []string{"Forest", "Darksteel Citadel"}}))
	pick(t, g, "Terastodon")
	settleTo(t, g, "target")
	var a Answer
	for i, o := range g.D.Options {
		if o.Label == "Forest" || o.Label == "Darksteel Citadel" {
			a.Picks = append(a.Picks, i)
		}
	}
	if err := g.Submit(0, a); err != nil {
		t.Fatal(err)
	}
	settle(t, g)
	want(t, "Elephants", tokens(g), 1)
}

func TestFoggySwampVisions(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Foggy Swamp Visions"}, grave: []string{"Hill Giant"}}, side{grave: []string{"Serra Angel", "Grizzly Bears"}}))
	pick(t, g, "Foggy Swamp Visions", "2")
	var a Answer
	for i, o := range g.D.Options {
		if o.Label != "Grizzly Bears" {
			a.Picks = append(a.Picks, i)
		}
	}
	if err := g.Submit(0, a); err != nil {
		t.Fatal(err)
	}
	settle(t, g)
	want(t, "tokens", tokens(g), 2)
	want(t, "left", count(g, Graveyard, "Grizzly Bears"), 1)
}

func TestLivelyDirge(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Lively Dirge"}, grave: []string{"Hill Giant", "Grizzly Bears", "Savannah Lions"}}, side{}))
	pick(t, g, "Lively Dirge")
	settleTo(t, g, "mode")
	for i, o := range g.D.Options {
		if strings.HasPrefix(o.Label, "{2}: Return up") {
			if err := g.Submit(0, Answer{Picks: []int{i}}); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	settleTo(t, g, "search")
	do(t, g, "Hill Giant") // of mana value 4
	settle(t, g)
	want(t, "Lions", count(g, Battlefield, "Savannah Lions"), 0)
	want(t, "Giant", count(g, Battlefield, "Hill Giant"), 1)
}

func TestHomewardPath(t *testing.T) {
	g := change(table(t, side{field: []string{"Homeward Path"}}, side{field: []string{"Hill Giant", "Grizzly Bears"}}), func(s *State) {
		cardIn(t, s, "Hill Giant").Owner = 0
	})
	pick(t, g, "Each player gains control")
	settle(t, g)
	want(t, "the Giant's controller", g.S.Cards[find(t, g, "Hill Giant")].Ctrl, 0)
	want(t, "the Bears' controller", g.S.Cards[find(t, g, "Grizzly Bears")].Ctrl, 1)
}

func TestStranglehold(t *testing.T) {
	g := table(t, side{field: []string{"Evolving Wilds"}, lib: []string{"Forest"}}, side{field: []string{"Stranglehold"}})
	pick(t, g, "Search your library")
	settle(t, g)
	want(t, "Forests", count(g, Battlefield, "Forest"), 0)
}

func TestColorlessMana(t *testing.T) {
	g := table(t, side{field: []string{"Forsaken Monument", "Wastes", "Forest"}, hand: []string{"Mind Stone", "Sol Ring"}}, side{})
	pick(t, g, "Mind Stone") // Wastes makes two
	settle(t, g)
	want(t, "Mind Stone", count(g, Battlefield, "Mind Stone"), 1)
	want(t, "life", g.S.Players[0].Life, 22)
	pick(t, g, "Sol Ring") // Forest does not
	settle(t, g)
}

func TestCagedSun(t *testing.T) {
	g := table(t, side{field: []string{"Caged Sun", "Forest", "Island"}, hand: []string{"Grizzly Bears"}}, side{})
	g = with(g, t, "Caged Sun", func(c *Card) { c.Notes = &Notes{Color: Green} })
	g = with(g, t, "Island", func(c *Card) { c.Tapped = true })
	pick(t, g, "Grizzly Bears")
	settle(t, g)
	pt(t, g, find(t, g, "Grizzly Bears"), 3, 3)
}

func TestPastInFlames(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Past in Flames"}, grave: []string{"Shock"}}, side{}))
	pick(t, g, "Past in Flames")
	settle(t, g)
	pick(t, g, "Shock", "Bob")
	settle(t, g)
	want(t, "Bob's life", g.S.Players[1].Life, 18)
	want(t, "Shock", count(g, Exile, "Shock"), 1)
}

func TestNestingGrounds(t *testing.T) {
	g := rich(table(t, side{field: []string{"Nesting Grounds", "Hill Giant", "Grizzly Bears"}}, side{}))
	g = with(g, t, "Hill Giant", func(c *Card) { c.Counters = map[string]int{"P1P1": 2, "CHARGE": 1} })
	pick(t, g, "Move a counter", "Hill Giant", "Grizzly Bears")
	settle(t, g, "+1/+1")
	want(t, "moved", counters(t, g, "Grizzly Bears", "P1P1"), 1)
	want(t, "left", counters(t, g, "Hill Giant", "P1P1"), 1)
}

func TestKraven(t *testing.T) {
	for dies, x := range map[string]int{"Hill Giant": 1, "Grizzly Bears": 0} {
		g := rich(table(t, side{field: []string{"Kraven the Hunter"}, hand: []string{"Murder"}}, side{field: []string{"Hill Giant", "Grizzly Bears"}}))
		pick(t, g, "Murder", dies)
		settle(t, g)
		want(t, "cards for "+dies, hand(g, 0), x)
	}
}

func TestBraidedNet(t *testing.T) {
	g := table(t, side{field: []string{"Braided Net"}}, side{field: []string{"Prodigal Sorcerer"}})
	g = with(g, t, "Braided Net", func(c *Card) { c.Counters = map[string]int{"NET": 1} })
	pick(t, g, "Tap another", "Prodigal Sorcerer")
	settle(t, g)
	want(t, "effects", len(g.S.Lasting), 1)
	g = with(g, t, "Prodigal Sorcerer", func(c *Card) { c.Tapped = false })
	do(t, g, "Pass")
	want(t, "effects once it is untapped", len(g.S.Lasting), 0)
}

func TestRiddlesInTheDark(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Riddles in the Dark"}, lib: []string{"Shock", "Forest", "Hill Giant", "Island"}}, side{}))
	pick(t, g, "Riddles in the Dark")
	settleTo(t, g, "pile")
	pick(t, g, "Shock")
	want(t, "who chooses", settleTo(t, g, "pick pile"), 1)
	do(t, g, "The face-down pile (1)")
	settle(t, g)
	want(t, "in hand", hand(g, 0), 1)
	want(t, "in the graveyard", count(g, Graveyard, "Hill Giant"), 1)
}

func TestIllTimedExplosion(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Ill-Timed Explosion", "Hill Giant", "Shock"}}, side{field: []string{"Serra Angel", "Colossal Dreadmaw"}}))
	pick(t, g, "Ill-Timed Explosion")
	settle(t, g, "Yes", "Hill Giant", "Shock")
	want(t, "Serra Angel", count(g, Graveyard, "Serra Angel"), 1)
	want(t, "Colossal Dreadmaw", count(g, Graveyard, "Colossal Dreadmaw"), 0)
}

func TestUrgentNecropsy(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Urgent Necropsy"}, grave: []string{"Craw Wurm", "Shock"}}, side{field: []string{"Hill Giant", "Sol Ring"}}))
	pick(t, g, "Urgent Necropsy", "Sol Ring", "Hill Giant")
	settle(t, g, "Craw Wurm")
	want(t, "Sol Ring", count(g, Graveyard, "Sol Ring"), 1)
	want(t, "Hill Giant", count(g, Graveyard, "Hill Giant"), 1)
	want(t, "evidence", count(g, Exile, "Craw Wurm"), 1)
}

func TestUldarosTheorix(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Uldaros Theorix"}, grave: []string{"Hill Giant", "Shock", "Divination"}}, side{}))
	pick(t, g, "Uldaros Theorix")
	for _, n := range []string{"Hill Giant", "Shock", "Divination"} {
		settleTo(t, g, "target")
		do(t, g, n)
	}
	settleTo(t, g, "play")
	do(t, g, "Hill Giant")
	settleTo(t, g, "play")
	do(t, g, "!Divination", "Shock") // which would make 7
	settle(t, g, "Bob")
	want(t, "the copy", tokens(g), 1)
	want(t, "Bob's life", g.S.Players[1].Life, 18)
}

func TestDuplicant(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Duplicant"}}, side{field: []string{"Craw Wurm"}}))
	pick(t, g, "Duplicant")
	settle(t, g, "Craw Wurm", "Yes")
	pt(t, g, find(t, g, "Duplicant"), 6, 4)
}
