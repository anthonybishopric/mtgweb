package engine_test

import (
	"slices"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// These cards are among the thousand that Commander players use most.

// rich gives both players plenty of every kind of mana for the rest of the turn.
func rich(g *Game) *Game {
	return change(g, func(s *State) {
		for p := range s.Players {
			s.Players[p].Pool = [6]int{30, 30, 30, 30, 30, 30}
			s.Players[p].Keep = s.Players[p].Pool
		}
	})
}

// turnOf makes it a player's main phase.
func turnOf(g *Game, p int) *Game {
	return change(g, func(s *State) { s.Active, s.Priority = p, p })
}

func with(g *Game, t *testing.T, name string, f func(c *Card)) *Game {
	return change(g, func(s *State) { f(cardIn(t, s, name)) })
}

// charge plays on to a phase of this turn, attacking with everything each time.
func charge(t *testing.T, g *Game, ph Phase, words ...string) (combats int) {
	t.Helper()
	for i := 0; i < 600 && g.D != nil && (g.S.Phase != ph || g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
		switch g.D.Kind {
		case "priority":
			do(t, g, "Pass")
		case "attack":
			combats++
			a := Answer{}
			for k := range g.D.Options {
				a.Picks = append(a.Picks, k)
			}
			if err := g.Submit(g.D.Player, a); err != nil {
				t.Fatal(err)
			}
		default:
			answer(t, g, words...)
		}
	}
	return
}

func tokens(g *Game) (n int) {
	for _, id := range g.S.Field {
		if g.S.Cards[id].Token {
			n++
		}
	}
	return
}

func counters(t *testing.T, g *Game, name, kind string) int {
	t.Helper()
	return g.S.Cards[find(t, g, name)].Counters[kind]
}

func TestCannotBeCountered(t *testing.T) {
	for _, x := range []struct {
		mine, spell string
		safe        bool
	}{
		{"Rhythm of the Wild", "Grizzly Bears", true}, {"Rhythm of the Wild", "Honor of the Pure", false},
		{"Surrak Dragonclaw", "Grizzly Bears", true}, {"Surrak Dragonclaw", "Honor of the Pure", false},
		{"Destiny Spinner", "Grizzly Bears", true}, {"Destiny Spinner", "Honor of the Pure", true}, {"Destiny Spinner", "Sol Ring", false},
		{"Hexing Squelcher", "Sol Ring", true}, {"Mountain", "Grizzly Bears", false},
	} {
		g := rich(table(t, side{field: []string{x.mine}, hand: []string{x.spell}}, side{hand: []string{"Counterspell"}}))
		pick(t, g, x.spell)
		do(t, g, "Pass")
		pick(t, g, "Counterspell", x.spell)
		settle(t, g)
		if got := count(g, Battlefield, x.spell) == 1; got != x.safe {
			t.Errorf("%s beside %s: resolved is %v", x.spell, x.mine, got)
		}
	}
}

func TestVeilOfSummer(t *testing.T) {
	g := rich(table(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Divination", "Veil of Summer"}, lib: many(5, "Plains")}, side{hand: []string{"Counterspell", "Thought Scour", "Unsummon", "Lightning Bolt"}}))
	pick(t, g, "Divination")
	do(t, g, "Pass")
	pick(t, g, "Counterspell", "Divination")
	do(t, g, "Pass")
	pick(t, g, "Veil of Summer")
	settle(t, g)
	want(t, "hand", hand(g, 0), 3)
	do(t, g, "Pass")
	pick(t, g, "Thought Scour")
	do(t, g, "!Ann")
	pick(t, g, "Bob")
	settle(t, g)
	do(t, g, "Pass")
	if offered(g, "Unsummon") {
		t.Error("a blue spell can target the Bears")
	}
	pick(t, g, "Lightning Bolt", "Ann")
	settle(t, g)
	lose(t, g, 0, 3)
}

func TestManaDrain(t *testing.T) {
	for _, mine := range []string{"Mountain", "Rhythm of the Wild"} { // that it cannot be countered does not matter
		g := rich(table(t, side{field: []string{mine}, hand: []string{"Hill Giant"}}, side{hand: []string{"Mana Drain"}}))
		pick(t, g, "Hill Giant")
		do(t, g, "Pass")
		pick(t, g, "Mana Drain", "Hill Giant")
		settle(t, g)
		to(t, g, 4, Main1)
		want(t, "colourless mana", g.S.Players[1].Pool[5], 4)
	}
}

func TestOneOfEachColour(t *testing.T) {
	g := table(t, side{field: []string{"Bloom Tender", "Serra Angel", "Hill Giant"}, hand: []string{"Naya Charm", "Sol Ring"}}, side{field: []string{"Air Elemental"}})
	pick(t, g, "Bloom Tender: Add {W}{R}{G}")
	for i, n := range [6]int{1, 0, 0, 1, 1, 0} {
		want(t, "mana "+"WUBRGC"[i:i+1], g.S.Players[0].Pool[i], n)
	}
	g = table(t, side{field: []string{"Faeburrow Elder", "Hill Giant"}, hand: []string{"Naya Charm"}}, side{})
	pt(t, g, find(t, g, "Faeburrow Elder"), 3, 3)
	pick(t, g, "Naya Charm", "Tap all") // paid by the Elder alone
}

func TestJegantha(t *testing.T) {
	g := table(t, side{field: []string{"Jegantha, the Wellspring", "Forest"}, hand: []string{"Child of Alara", "Grizzly Bears", "Cultivate", "Sol Ring"}}, side{})
	for n, ok := range map[string]bool{"Child of Alara": true, "Grizzly Bears": true, "Cultivate": false, "Sol Ring": true} {
		if offered(g, n) != ok {
			t.Errorf("%s: offered is %v", n, !ok)
		}
	}
	pick(t, g, "Grizzly Bears") // the Forest has to pay for the generic part
	if g.S.Cards[find(t, g, "Forest")].Tapped != true {
		t.Error("the Forest is not tapped")
	}
	want(t, "mana left over", g.S.Players[0].Pool[0]+g.S.Players[0].Pool[1], 0)
}

func TestReaperKing(t *testing.T) {
	const reaper = "The Reaper, King No More"
	for _, x := range []struct {
		lands []string
		ok    bool
	}{{[]string{"Swamp", "Mountain", "Forest"}, true}, {many(6, "Plains"), true}, {many(5, "Plains"), false}, {cards(many(2, "Plains"), []string{"Swamp", "Mountain"}), true}} {
		if g := table(t, side{field: x.lands, hand: []string{reaper}}, side{}); offered(g, reaper) != x.ok {
			t.Errorf("with %q: offered is %v", x.lands, !x.ok)
		}
	}
	g := rich(table(t, side{hand: []string{reaper}}, side{field: []string{"Llanowar Elves", "Elvish Mystic"}}))
	want(t, "mana value", g.CMC(g.S.Players[0].Hand[0]), 6)
	pick(t, g, reaper)
	for i := 0; i < 40 && g.D != nil && (g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
		if g.D.Why == "target" {
			if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
				t.Fatal(err)
			}
		} else {
			answer(t, g, "Yes", "Pass")
		}
	}
	want(t, "elves brought back", len(g.S.Field), 2) // only once each turn
	want(t, "elves in the graveyard", len(g.S.Players[1].Grave), 1)
}

func TestDranaAndLinvala(t *testing.T) {
	g := table(t, side{field: []string{"Drana and Linvala", "Plains"}}, side{field: []string{"Prodigal Sorcerer", "Shivan Dragon"}})
	pick(t, g, "Drana and Linvala: {R}") // any mana will do for it
	settle(t, g)
	pt(t, g, find(t, g, "Drana and Linvala"), 4, 4)
	pick(t, g, "Drana and Linvala: {T}", "Bob")
	settle(t, g)
	lose(t, g, 1, 1)
	do(t, g, "Pass")
	if offered(g, "Prodigal Sorcerer") {
		t.Error("Bob can use his creature's ability")
	}
}

// planeswalkers is a table where Ann also has these, with so much loyalty.
func planeswalkers(t *testing.T, a, b side, loyalty map[string]int) *Game {
	grave := side{hand: a.hand, lib: a.lib, field: a.field, grave: a.grave, full: true}
	for n := range loyalty {
		grave.grave = append(slices.Clone(grave.grave), n)
	}
	return change(table(t, grave, b), func(s *State) {
		for n, k := range loyalty {
			c := cardIn(t, s, n)
			c.Zone, c.Counters = Battlefield, map[string]int{"LOYALTY": k}
			s.Field = append(s.Field, c.ID)
			i := slices.Index(s.Players[0].Grave, c.ID)
			s.Players[0].Grave = slices.Delete(s.Players[0].Grave, i, i+1)
		}
	})
}

func TestNicolBolas(t *testing.T) {
	const bolas = "Nicol Bolas, Dragon-God"
	g := planeswalkers(t, side{field: []string{"Prodigal Sorcerer"}, hand: []string{"Plains"}}, side{hand: []string{"Forest"}}, map[string]int{bolas: 4, "Liliana of the Veil": 3})
	if offered(g, bolas+": {T}") {
		t.Error("it has the ability of a creature")
	}
	pick(t, g, bolas+": [+1] Each player discards")
	settle(t, g)
	want(t, "Bolas", counters(t, g, bolas, "LOYALTY"), 5)
	want(t, "Liliana", counters(t, g, "Liliana of the Veil", "LOYALTY"), 3)
	want(t, "hands", hand(g, 0)+hand(g, 1), 0)
	if offered(g, bolas+": [") {
		t.Error("a second loyalty ability is offered")
	}
}

func TestDevotionToTwoColours(t *testing.T) {
	const emissary = "Burning-Tree Emissary" // {R/G}{R/G}, which counts for two and not four
	for n, is := range map[int]bool{2: false, 3: true} {
		g := table(t, side{field: cards(many(n, emissary), []string{"Xenagos, God of Revels"})}, side{})
		if g.Chars(find(t, g, "Xenagos, God of Revels")).Is("Creature") != is {
			t.Errorf("with %d: a creature is %v", n, !is)
		}
	}
	g := table(t, side{field: []string{"Hill Giant", "Xenagos, God of Revels"}}, side{})
	to(t, g, 3, Attackers, "Hill Giant")
	pt(t, g, find(t, g, "Hill Giant"), 6, 6)

	g = table(t, side{field: []string{"Grizzly Bears", "Iroas, God of Victory"}}, side{field: many(2, "Hill Giant")})
	to(t, g, 3, Attackers, "Grizzly Bears")
	has(t, g, "Grizzly Bears", Menace)
	do(t, g, "Pass")
	do(t, g, "Pass")
	bear := find(t, g, "Grizzly Bears")
	if err := block(g, [2]int{g.D.Options[0].Ref.I, bear}, [2]int{g.D.Options[1].Ref.I, bear}); err != nil {
		t.Fatal(err)
	}
	to(t, g, 3, Main2)
	want(t, "bears", count(g, Battlefield, "Grizzly Bears"), 1)
}

func TestMindbreakTrap(t *testing.T) {
	free := []string{"Ornithopter", "Memnite", "Phyrexian Walker"}
	g := table(t, side{hand: free}, side{hand: []string{"Mindbreak Trap"}})
	for i, n := range free {
		pick(t, g, n)
		do(t, g, "Pass")
		if offered(g, "Mindbreak Trap") != (i == 2) {
			t.Errorf("after %d spells: offered is %v", i+1, i != 2)
		}
		if i < 2 {
			settle(t, g)
		}
	}
	pick(t, g, "Mindbreak Trap", "Phyrexian Walker")
	settle(t, g)
	want(t, "exiled", count(g, Exile, "Phyrexian Walker"), 1)
}

func TestBreena(t *testing.T) { // with one opponent, there is never another who has less life
	g := table(t, side{field: []string{"Breena, the Demagogue"}}, side{})
	charge(t, g, Main2)
	want(t, "hand", hand(g, 0), 0)
	pt(t, g, find(t, g, "Breena, the Demagogue"), 1, 3)
}

func TestCutADeal(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Cut a Deal"}}, side{}))
	pick(t, g, "Cut a Deal")
	settle(t, g)
	want(t, "Ann's hand", hand(g, 0), 1)
	want(t, "Bob's hand", hand(g, 1), 1)
}

func TestPadeem(t *testing.T) {
	for theirs, n := range map[string]int{"Sol Ring": 2, "Darksteel Forge": 1} {
		g := table(t, side{field: []string{"Padeem, Consul of Innovation", "Gilded Lotus"}, lib: many(5, "Plains")}, side{field: []string{theirs}})
		has(t, g, "Gilded Lotus", Hexproof)
		to(t, g, 5, Main1)
		want(t, "hand against "+theirs, hand(g, 0), n)
	}
}

func TestGuardianProject(t *testing.T) {
	g := rich(table(t, side{field: []string{"Guardian Project"}, hand: []string{"Grizzly Bears", "Grizzly Bears", "Hill Giant"}, grave: []string{"Hill Giant"}}, side{field: []string{"Grizzly Bears"}}))
	for i, n := range []string{"Grizzly Bears", "Grizzly Bears", "Hill Giant"} {
		pick(t, g, n)
		settle(t, g)
		want(t, "hand", hand(g, 0), 3-i) // only the first one is new
	}
}

func TestThousandYearStorm(t *testing.T) {
	g := rich(table(t, side{field: []string{"Thousand-Year Storm"}, hand: cards(many(3, "Shock"), []string{"Grizzly Bears"})}, side{}))
	pick(t, g, "Grizzly Bears")
	settle(t, g)
	for i, n := range []int{2, 6, 12} { // one, two, then three of them
		pick(t, g, "Shock", "Bob")
		settle(t, g, "Bob")
		if lose(t, g, 1, n); t.Failed() {
			t.Fatalf("after %d", i+1)
		}
	}
}

func TestMechanizedProduction(t *testing.T) {
	for n, win := range map[int]bool{6: false, 7: true} {
		g := rich(table(t, side{field: many(n, "Ornithopter"), hand: []string{"Mechanized Production"}, lib: many(5, "Plains")}, side{field: many(3, "Ornithopter")}))
		pick(t, g, "Mechanized Production", "Ornithopter")
		for i := 0; i < 200 && g.D != nil && g.S.Turn < 5; i++ {
			answer(t, g, "Pass")
		}
		for i := 0; i < 20 && g.D != nil && g.S.Phase < Draw; i++ {
			answer(t, g, "Pass")
		}
		if g.S.Over != win || win && g.S.Winner != 0 {
			t.Errorf("with %d: over is %v", n, g.S.Over)
		}
	}
}

func TestArchaeomancersMap(t *testing.T) {
	for n, more := range map[int]int{1: 1, 2: 0} {
		g := turnOf(table(t, side{field: cards(many(n, "Island"), []string{"Archaeomancer's Map"}), hand: []string{"Swamp"}}, side{field: []string{"Forest"}, hand: []string{"Forest"}}), 1)
		pick(t, g, "Forest")
		settle(t, g, "Yes", "Swamp")
		want(t, "Swamps", count(g, Battlefield, "Swamp"), more)
	}
}

func TestDrownInTheLoch(t *testing.T) {
	g := rich(table(t, side{hand: many(2, "Drown in the Loch"), grave: many(9, "Plains")}, side{field: []string{"Grizzly Bears", "Hill Giant"}, hand: []string{"Hill Giant", "Runeclaw Bear"}, grave: many(2, "Plains")}))
	pick(t, g, "Drown in the Loch", "Destroy")
	do(t, g, "!Hill Giant", "Grizzly Bears")
	settle(t, g)
	want(t, "bears", count(g, Graveyard, "Grizzly Bears"), 1)
	g = rich(turnOf(g, 1))
	pick(t, g, "Runeclaw Bear")
	do(t, g, "Pass")
	pick(t, g, "Drown in the Loch", "Counter", "Runeclaw Bear")
	settle(t, g)
	want(t, "countered", count(g, Graveyard, "Runeclaw Bear"), 1)
}

func TestSenseisDiviningTop(t *testing.T) {
	const top = "Sensei's Divining Top"
	g := table(t, side{field: []string{top, "Island"}, lib: []string{"Shock", "Forest", "Swamp"}}, side{})
	pick(t, g, top+": {1}")
	settle(t, g, "Shock")
	pick(t, g, top+": {T}")
	settle(t, g)
	want(t, "Shock in hand", count(g, Hand, "Shock"), 1)
	l := g.S.Players[0].Library
	if n := g.S.Cards[l[len(l)-1]].Def; n != top {
		t.Errorf("%s is on top of the library", n)
	}
}

func TestBraidsArisen(t *testing.T) {
	for theirs, n := range map[string]int{"Sol Ring": 0, "Forest": 1} {
		g := table(t, side{field: []string{"Braids, Arisen Nightmare", "Ornithopter"}}, side{field: []string{theirs, "Island", "Island"}})
		to(t, g, 3, End, "Ornithopter", "Sol Ring")
		want(t, "Ann's hand", hand(g, 0), n)
		lose(t, g, 1, 2*n)
		want(t, "Bob's permanents", count(g, Battlefield, theirs), n)
	}
}

func TestForgottenAncient(t *testing.T) {
	g := with(table(t, side{field: []string{"Forgotten Ancient", "Grizzly Bears", "Hill Giant"}, lib: many(3, "Plains")}, side{}), t, "Forgotten Ancient", func(c *Card) { c.Counters = map[string]int{"P1P1": 4} })
	for i := 0; i < 300 && g.D.Why != "counter"; i++ {
		answer(t, g, "Pass", "Yes")
	}
	want(t, "turn", g.S.Turn, 5)
	want(t, "creatures to choose from", len(g.D.Options), 2)
	if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	do(t, g, "2") // of the three that leave one for the other
	do(t, g, "1")
	want(t, "left", counters(t, g, "Forgotten Ancient", "P1P1"), 1)
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 4)
	pt(t, g, find(t, g, "Hill Giant"), 4, 4)
}

func TestKess(t *testing.T) {
	g := rich(table(t, side{field: []string{"Kess, Dissident Mage"}, grave: []string{"Shock", "Lightning Bolt"}}, side{}))
	pick(t, g, "Shock", "Bob")
	settle(t, g)
	lose(t, g, 1, 2)
	want(t, "exiled", count(g, Exile, "Shock"), 1)
	if offered(g, "Lightning Bolt") {
		t.Error("a second spell is offered")
	}
}

func TestWhipOfErebos(t *testing.T) {
	g := rich(table(t, side{field: []string{"Whip of Erebos"}, grave: []string{"Hill Giant"}}, side{hand: []string{"Murder"}}))
	pick(t, g, "Whip of Erebos", "Hill Giant")
	settle(t, g)
	has(t, g, "Hill Giant", Haste|Lifelink)
	saved := change(g, func(*State) {})
	do(t, g, "Pass")
	pick(t, g, "Murder", "Hill Giant")
	settle(t, g)
	want(t, "exiled as it dies", count(g, Exile, "Hill Giant"), 1)
	to(t, saved, 4, Upkeep)
	want(t, "exiled at the end", count(saved, Exile, "Hill Giant"), 1)
}

func TestBeseechTheMirror(t *testing.T) {
	for _, x := range []struct {
		bargain, find string
		to            Zone
	}{{"Yes", "Hill Giant", Battlefield}, {"No", "Hill Giant", Hand}, {"Yes", "Serra Angel", Hand}, {"Yes", "Forest", Hand}} {
		g := rich(table(t, side{field: []string{"Sol Ring"}, hand: []string{"Beseech the Mirror"}, lib: []string{"Hill Giant", "Serra Angel", "Forest"}}, side{}))
		pick(t, g, "Beseech the Mirror", x.bargain)
		settle(t, g, x.find)
		want(t, x.bargain+" "+x.find, count(g, x.to, x.find), 1)
	}
}

func TestTaintedPact(t *testing.T) {
	lib := []string{"Hill Giant", "Forest", "Island", "Forest", "Swamp"} // the last one is on top
	g := rich(table(t, side{hand: []string{"Tainted Pact"}, lib: lib}, side{}))
	pick(t, g, "Tainted Pact")
	settle(t, g, "No")
	want(t, "exiled", len(g.S.Players[0].Exile), 4) // up to the second Forest
	want(t, "hand", hand(g, 0), 0)

	g = rich(table(t, side{hand: []string{"Tainted Pact"}, lib: lib}, side{}))
	pick(t, g, "Tainted Pact")
	for i := 0; i < 20 && len(g.S.Stack)+hand(g, 0) == 0 || g.D.Kind != "priority" || len(g.S.Stack) > 0; i++ {
		answer(t, g, "Pass", ternaryWord(len(g.S.Players[0].Exile) == 3, "Yes", "No"))
	}
	want(t, "Island in hand", count(g, Hand, "Island"), 1)
	want(t, "exiled before it", len(g.S.Players[0].Exile), 2)
}

func ternaryWord(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

func TestMoraug(t *testing.T) {
	g := change(table(t, side{field: []string{"Moraug, Fury of Akoum", "Grizzly Bears"}, hand: many(2, "Forest")}, side{}), func(s *State) {
		s.Players[0].LandsLeft = 2
		cardIn(t, s, "Moraug, Fury of Akoum").Sick = true
		cardIn(t, s, "Grizzly Bears").Tapped = true
	})
	for range 2 {
		pick(t, g, "Forest")
		settle(t, g)
	}
	n := charge(t, g, Main2)
	want(t, "combats", g.S.Combats, 3)
	want(t, "attacks", n, 2) // nothing untaps for the turn's own combat
	lose(t, g, 1, 3+4)       // it is stronger each time
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 2)
	pt(t, g, find(t, g, "Moraug, Fury of Akoum"), 6, 6)
}

func TestBumi(t *testing.T) {
	g := rich(table(t, side{field: []string{"Serra Angel", "Forest"}, hand: []string{"Bumi, Unleashed"}}, side{}))
	pick(t, g, "Bumi, Unleashed")
	settle(t, g, "Forest")
	pt(t, g, find(t, g, "Forest"), 4, 4)
	g = with(g, t, "Bumi, Unleashed", func(c *Card) { c.Sick = false })
	want(t, "attacks", charge(t, g, Main2), 2)
	lose(t, g, 1, 5+4+4+4) // Bumi, the Angel and the Forest, and then the Forest alone
}

func TestCombatCelebrant(t *testing.T) {
	g := table(t, side{field: []string{"Combat Celebrant", "Grizzly Bears", "Serra's Blessing"}}, side{})
	want(t, "attacks", charge(t, g, Main2, "Yes"), 2) // it can be exerted only once
	lose(t, g, 1, 2*(4+2))
}

func TestReanimatingAuras(t *testing.T) {
	for _, aura := range []string{"Animate Dead", "Necromancy", "Dance of the Dead"} {
		size := map[string]int{"Animate Dead": -1, "Dance of the Dead": 1}[aura]
		g := rich(table(t, side{hand: []string{aura}, field: []string{"Hill Giant"}}, side{grave: []string{"Serra Angel", "Shock"}, hand: []string{"Disenchant"}}))
		pick(t, g, aura)
		settle(t, g, "Serra Angel")
		id := find(t, g, "Serra Angel")
		want(t, aura+": controller", g.S.Cards[id].Ctrl, 0)
		pt(t, g, id, 4+size, 4+max(size, 0))
		if a := g.S.Cards[find(t, g, aura)].Att; a == nil || a.I != id {
			t.Errorf("%s is attached to %v", aura, a)
		}
		do(t, g, "Pass")
		pick(t, g, "Disenchant", aura)
		settle(t, g)
		want(t, aura+": angel sacrificed", count(g, Graveyard, "Serra Angel"), 1)
		want(t, "giant", count(g, Battlefield, "Hill Giant"), 1)
	}
	// What has protection from black does not keep it.
	g := rich(table(t, side{hand: []string{"Animate Dead"}, grave: []string{"White Knight"}}, side{}))
	pick(t, g, "Animate Dead", "White Knight")
	settle(t, g)
	want(t, "in the graveyard", len(g.S.Players[0].Grave), 2)
	// The card may be gone by then.
	g = rich(table(t, side{hand: []string{"Animate Dead"}, grave: []string{"Serra Angel"}}, side{hand: []string{"Coffin Purge"}}))
	pick(t, g, "Animate Dead", "Serra Angel")
	do(t, g, "Pass")
	pick(t, g, "Coffin Purge", "Serra Angel")
	settle(t, g)
	want(t, "Animate Dead", count(g, Graveyard, "Animate Dead"), 1)
	// Necromancy can be cast at any time, but then not for long.
	g = rich(table(t, side{}, side{hand: []string{"Necromancy"}, grave: []string{"Serra Angel"}}))
	do(t, g, "Pass")
	pick(t, g, "Necromancy")
	settle(t, g)
	want(t, "angel", count(g, Battlefield, "Serra Angel"), 1)
	to(t, g, 4, Upkeep)
	want(t, "angel later", count(g, Battlefield, "Serra Angel"), 0)
}

func TestSylvanLibrary(t *testing.T) {
	for _, x := range []struct {
		word       string
		hand, life int
	}{{"Yes", 4, 8}, {"No", 2, 0}} {
		g := table(t, side{field: []string{"Sylvan Library"}, hand: []string{"Shock"}, lib: []string{"Forest", "Island", "Swamp", "Mountain"}}, side{})
		first := true
		for i := 0; i < 400 && (g.S.Turn < 5 || g.S.Phase != Main1 || g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
			if g.D.Why == "pay" && first {
				first = false
				do(t, g, "Yes")
			} else if g.D.Why == "card" {
				if offered(g, "Shock") {
					t.Error("a card that was not drawn this turn is offered")
				}
				answer(t, g)
			} else {
				answer(t, g, "Pass", x.word)
			}
		}
		want(t, "hand after "+x.word, hand(g, 0), x.hand)
		lose(t, g, 0, x.life)
	}
}

func TestOppositionAgent(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Demonic Tutor"}, lib: []string{"Serra Angel"}}, side{field: cards(many(5, "Swamp"), []string{"Opposition Agent"})}))
	pick(t, g, "Demonic Tutor")
	want(t, "who searches", settleTo(t, g, "search"), 1)
	if v := g.ViewFor(1, nil); v.Decision == nil {
		t.Error("Bob is not shown the choice")
	}
	pick(t, g, "Serra Angel")
	settle(t, g)
	want(t, "hand", hand(g, 0), 0)
	want(t, "exiled", count(g, Exile, "Serra Angel"), 1)
	if offered(g, "Serra Angel") {
		t.Error("Ann can cast it")
	}
	to(t, g, 4, Main1)
	pick(t, g, "Serra Angel") // with black mana
	settle(t, g)
	want(t, "controller", g.S.Cards[find(t, g, "Serra Angel")].Ctrl, 1)

	g = rich(table(t, side{hand: []string{"Rampant Growth"}, lib: []string{"Forest"}}, side{field: []string{"Opposition Agent"}}))
	pick(t, g, "Rampant Growth")
	settle(t, g, "Forest")
	want(t, "Forests exiled", count(g, Exile, "Forest"), 1)
	want(t, "Forests in play", count(g, Battlefield, "Forest"), 0)

	g = rich(turnOf(table(t, side{}, side{field: []string{"Opposition Agent"}, hand: []string{"Demonic Tutor"}, lib: []string{"Serra Angel"}}), 1))
	pick(t, g, "Demonic Tutor") // its own controller is not hindered
	settle(t, g, "Serra Angel")
	want(t, "Bob's hand", count(g, Hand, "Serra Angel"), 1)
}

func TestGrist(t *testing.T) {
	const grist = "Grist, the Hunger Tide"
	g := rich(table(t, side{hand: []string{grist, "Raise Dead"}}, side{hand: []string{"Essence Scatter"}}))
	pick(t, g, grist)
	do(t, g, "Pass")
	pick(t, g, "Essence Scatter", grist) // it is a creature spell
	settle(t, g)
	pick(t, g, "Raise Dead", grist) // and a creature card
	settle(t, g)
	want(t, "in hand", count(g, Hand, grist), 1)
	if g.DB.Get(grist).CanLead() != 1 {
		t.Error("it cannot be a commander")
	}

	g = planeswalkers(t, side{lib: []string{"Hill Giant", "Scute Swarm"}}, side{field: []string{"Serra Angel"}}, map[string]int{grist: 3})
	if g.Chars(find(t, g, grist)).Is("Creature") {
		t.Error("it is a creature on the battlefield")
	}
	pick(t, g, grist+": [+1]")
	settle(t, g)
	want(t, "Insects", tokens(g), 2)
	want(t, "loyalty", counters(t, g, grist, "LOYALTY"), 5)
	to(t, g, 5, Main1)
	pick(t, g, grist+": [−2]")
	settle(t, g, "Yes", "Serra Angel")
	want(t, "angel destroyed", count(g, Graveyard, "Serra Angel"), 1)
}

func TestRedirecting(t *testing.T) {
	g := rich(table(t, side{field: []string{"Spellskite", "Grizzly Bears"}}, side{hand: []string{"Lightning Bolt", "Duress"}}))
	do(t, g, "Pass")
	pick(t, g, "Lightning Bolt", "Grizzly Bears")
	do(t, g, "Pass")
	pick(t, g, "Spellskite", "Lightning Bolt")
	settle(t, g, "Pay with mana")
	want(t, "damage", g.S.Cards[find(t, g, "Spellskite")].Dmg, 3)
	want(t, "bears", count(g, Battlefield, "Grizzly Bears"), 1)

	g = rich(turnOf(table(t, side{field: []string{"Spellskite"}}, side{hand: []string{"Duress"}}), 1))
	pick(t, g, "Duress", "Ann")
	do(t, g, "Pass")
	pick(t, g, "Spellskite", "Duress")
	settle(t, g, "Pay with mana") // which cannot target a creature, so nothing changes
	want(t, "Duress", count(g, Graveyard, "Duress"), 1)

	g = rich(table(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Hydroelectric Specimen"}}, side{hand: []string{"Lightning Bolt"}}))
	do(t, g, "Pass")
	pick(t, g, "Lightning Bolt", "Grizzly Bears")
	do(t, g, "Pass")
	pick(t, g, "Hydroelectric Specimen")
	settle(t, g, "Lightning Bolt", "Yes")
	want(t, "damage", g.S.Cards[find(t, g, "Hydroelectric Specimen")].Dmg, 3)

	g = rich(table(t, side{field: many(2, "Grizzly Bears"), hand: []string{"Muck Drubb"}}, side{hand: []string{"Lightning Bolt"}}))
	do(t, g, "Pass")
	pick(t, g, "Lightning Bolt", "Grizzly Bears")
	do(t, g, "Pass")
	pick(t, g, "Muck Drubb")
	settle(t, g, "Lightning Bolt")
	want(t, "Muck Drubb", count(g, Graveyard, "Muck Drubb"), 1)
}

func TestInvertPolarity(t *testing.T) {
	seen := map[bool]bool{}
	for seed := uint64(1); seed < 40 && len(seen) < 2; seed++ {
		g := rich(turnOf(table(t, side{hand: []string{"Invert Polarity"}}, side{hand: []string{"Hill Giant"}}), 1))
		g = change(g, func(s *State) { s.Rng = seed })
		pick(t, g, "Hill Giant")
		do(t, g, "Pass")
		pick(t, g, "Invert Polarity", "Hill Giant")
		settle(t, g)
		if count(g, Battlefield, "Hill Giant") == 1 {
			seen[true] = true
			want(t, "controller", g.S.Cards[find(t, g, "Hill Giant")].Ctrl, 0)
		} else {
			seen[false] = true
			want(t, "countered", count(g, Graveyard, "Hill Giant"), 1)
		}
	}
	want(t, "outcomes", len(seen), 2)

	g := rich(turnOf(table(t, side{hand: []string{"Commandeer"}}, side{hand: []string{"Divination"}}), 1))
	pick(t, g, "Divination")
	do(t, g, "Pass")
	pick(t, g, "Commandeer", "Divination")
	settle(t, g)
	want(t, "Ann's hand", hand(g, 0), 2)
	want(t, "it goes to Bob's graveyard", len(g.S.Players[1].Grave), 1)
}

func TestSplice(t *testing.T) {
	g := table(t, side{field: many(4, "Mountain"), hand: []string{"Glacial Ray", "Desperate Ritual", "Grizzly Bears"}}, side{})
	pick(t, g, "Glacial Ray", "Bob")
	want(t, "choice", len(g.D.Options), 1)
	pick(t, g, "Desperate Ritual")
	saved, err := g.Save()
	if err != nil {
		t.Fatal(err)
	}
	if g, err = Load(g.DB, saved); err != nil { // the spell's definition is made again
		t.Fatal(err)
	}
	if v := g.ViewFor(1, nil); v.Defs["Desperate Ritual"] == "" || v.Defs["Glacial Ray"] == "" {
		t.Error("the other player is not told what the cards do")
	}
	settle(t, g)
	lose(t, g, 1, 2)
	want(t, "red mana", g.S.Players[0].Pool[3], 3)
	want(t, "still in hand", count(g, Hand, "Desperate Ritual"), 1)

	// Two at once, one of them with a target and one for something other than mana.
	g = table(t, side{field: cards(many(4, "Mountain"), many(4, "Forest")), hand: []string{"Desperate Ritual", "Kodama's Might", "Torrent of Stone"}}, side{field: []string{"Hill Giant", "Grizzly Bears"}})
	pick(t, g, "Desperate Ritual", "Kodama's Might", "Hill Giant", "Torrent of Stone", "Grizzly Bears")
	settle(t, g, "Mountain")
	want(t, "Mountains", count(g, Battlefield, "Mountain"), 2)
	want(t, "bears", count(g, Graveyard, "Grizzly Bears"), 1)
	pt(t, g, find(t, g, "Hill Giant"), 5, 5)

	g = rich(table(t, side{hand: []string{"Shock", "Desperate Ritual", "Into the Fray", "Glacial Ray"}}, side{field: []string{"Hill Giant"}}))
	pick(t, g, "Shock", "Bob") // which is not Arcane
	want(t, "asked to splice", ternaryInt(g.D.Why == "splice"), 0)
	settle(t, g)
	pick(t, g, "Glacial Ray", "Bob", "Into the Fray", "Hill Giant")
	settle(t, g)
	to(t, g, 4, Attackers)
	want(t, "the giant has to attack", len(g.S.Attacks), 0) // only on the turn it was cast
}

func ternaryInt(c bool) int {
	if c {
		return 1
	}
	return 0
}

func TestTibaltsTrickery(t *testing.T) {
	lib := cards([]string{"Hill Giant", "Memnite"}, many(6, "Plains")) // the end is the top
	g := rich(table(t, side{hand: []string{"Memnite", "Tibalt's Trickery"}, lib: lib}, side{}))
	pick(t, g, "Memnite")
	pick(t, g, "Tibalt's Trickery", "Memnite")
	settle(t, g, "Hill Giant")
	want(t, "giant cast by the spell's controller", count(g, Battlefield, "Hill Giant"), 1)
	want(t, "exiled", len(g.S.Players[0].Exile), 0)
	want(t, "Memnites in the library", count(g, Library, "Memnite"), 1)
	if n := len(g.S.Players[0].Grave) - 2; n < 1 || n > 3 {
		t.Errorf("%d cards were milled", n)
	}
}

func TestCallTheSpiritDragons(t *testing.T) {
	five := []string{"Sunscorch Regent", "Keiga, the Tide Star", "Kokusho, the Evening Star", "Shivan Dragon", "Jugan, the Rising Star"}
	for _, x := range []struct {
		dragons []string
		win     bool
	}{{five, true}, {[]string{"Scion of the Ur-Dragon"}, false}, {five[:4], false}} {
		g := table(t, side{field: cards(x.dragons, []string{"Call the Spirit Dragons"}), lib: many(5, "Plains")}, side{})
		for i := 0; i < 400 && g.D != nil && (g.S.Turn < 5 || g.S.Phase < Draw); i++ {
			answer(t, g, "Pass")
		}
		if g.S.Over != x.win {
			t.Errorf("%q: over is %v", x.dragons, !x.win)
		}
		if len(x.dragons) == 1 { // one of all colours gets them all, but it is one Dragon
			want(t, "counters", counters(t, g, x.dragons[0], "P1P1"), 5)
		}
	}
}

func TestSparkDouble(t *testing.T) {
	g := rich(table(t, side{field: []string{"Serra Angel"}, hand: []string{"Spark Double"}}, side{}))
	pick(t, g, "Spark Double")
	settle(t, g)
	pt(t, g, find(t, g, "Spark Double"), 5, 5)
	want(t, "lasting effects", len(g.S.Lasting), 0)

	g = rich(planeswalkers(t, side{hand: []string{"Spark Double"}}, side{}, map[string]int{"Liliana of the Veil": 1}))
	pick(t, g, "Spark Double")
	settle(t, g)
	want(t, "loyalty", counters(t, g, "Spark Double", "LOYALTY"), 4)
	want(t, "Lilianas", len(g.S.Field), 2) // the copy is not legendary

	g = rich(table(t, side{hand: []string{"Spark Double"}}, side{field: []string{"Serra Angel"}}))
	pick(t, g, "Spark Double")
	settle(t, g)
	want(t, "with nothing to copy", count(g, Graveyard, "Spark Double"), 1)
}

func TestBirgi(t *testing.T) {
	const berserker = "Dragonkin Berserker"
	for birgi, n := range map[string]int{"Birgi, God of Storytelling": 2, "Mountain": 1} {
		g := rich(with(table(t, side{field: []string{birgi, berserker}}, side{}), t, berserker, func(c *Card) { c.Did = DidAttack }))
		k := 0
		for ; k < 4 && offered(g, berserker); k++ {
			pick(t, g, berserker)
			settle(t, g)
		}
		want(t, "boasts beside "+birgi, k, n)
	}
	g := table(t, side{field: []string{"Birgi, God of Storytelling"}, hand: []string{"Ornithopter"}}, side{})
	pick(t, g, "Ornithopter")
	settle(t, g)
	want(t, "red mana", g.S.Players[0].Pool[3], 1)
	to(t, g, 3, End)
	want(t, "red mana at the end", g.S.Players[0].Pool[3], 1)
}

func TestMangara(t *testing.T) {
	for n, drawn := range map[int]int{1: 0, 2: 1} {
		g := turnOf(table(t, side{field: []string{"Mangara, the Diplomat"}}, side{field: many(n, "Hill Giant")}), 1)
		charge(t, g, Main2)
		want(t, "drawn", hand(g, 0), drawn)
	}
	// Those that are gone by the time it resolves still attacked.
	g := rich(turnOf(table(t, side{field: []string{"Mangara, the Diplomat"}}, side{field: many(2, "Hill Giant"), hand: []string{"Shock"}}), 1))
	for i := 0; i < 50 && g.D.Kind != "attack"; i++ {
		answer(t, g, "Pass")
	}
	if err := g.Submit(1, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	g = rich(g)
	pick(t, g, "Shock", "Hill Giant")
	settle(t, g)
	want(t, "drawn", hand(g, 0), 1)
	g = rich(turnOf(table(t, side{field: []string{"Mangara, the Diplomat"}}, side{hand: []string{"Ornithopter", "Memnite", "Sol Ring"}}), 1))
	for i, n := range []string{"Ornithopter", "Memnite", "Sol Ring"} {
		pick(t, g, n)
		settle(t, g)
		want(t, "drawn", hand(g, 0), min(i, 1))
	}
}

func TestTroubleInPairs(t *testing.T) {
	for mine, second := range map[string]int{"Trouble in Pairs": 1, "Plains": 0} {
		g := change(table(t, side{field: []string{mine}, lib: many(5, "Plains")}, side{lib: many(5, "Plains")}), func(s *State) { s.Players[1].Extra = 1 })
		// Bob's extra turn would come after this one. Without it, his ordinary one does.
		to(t, g, 4, Main1)
		want(t, "active", g.S.Active, 1)
		want(t, "extra turns begun", g.S.Players[1].Extras, 1-second)
	}
	g := turnOf(table(t, side{field: []string{"Trouble in Pairs"}}, side{field: many(2, "Hill Giant")}), 1)
	charge(t, g, Main2)
	want(t, "drawn", hand(g, 0), 1)
}

func TestMarduSiegebreaker(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Mardu Siegebreaker"}}, side{}))
	pick(t, g, "Mardu Siegebreaker")
	settle(t, g, "Hill Giant")
	want(t, "giants exiled", count(g, Exile, "Hill Giant"), 1)
	charge(t, g, Main2)
	lose(t, g, 1, 4+3)
	want(t, "tokens", tokens(g), 1)
	to(t, g, 4, Upkeep)
	want(t, "tokens later", tokens(g), 0)
}

func TestKindredDominance(t *testing.T) {
	g := rich(table(t, side{field: []string{"Elvish Mystic", "Woodland Changeling"}, hand: []string{"Kindred Dominance"}}, side{field: []string{"Hill Giant", "Llanowar Elves"}}))
	pick(t, g, "Kindred Dominance")
	settle(t, g, "Elf")
	want(t, "creatures", len(g.S.Field), 3)
	want(t, "giants", count(g, Battlefield, "Hill Giant"), 0)
}

func TestAtraxa(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Atraxa, Grand Unifier"}, lib: cards(many(3, "Hill Giant"), []string{"Shock", "Divination", "Sol Ring", "Honor of the Pure", "Ornithopter", "Forest", "Liliana of the Veil"})}, side{}))
	pick(t, g, "Atraxa, Grand Unifier")
	asked := 0
	for i := 0; i < 100 && (g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
		if g.D.Why == "card" {
			asked++
			if err := g.Submit(0, Answer{Picks: []int{0}}); err != nil {
				t.Fatal(err)
			}
		} else {
			answer(t, g, "Pass")
		}
	}
	want(t, "kinds asked about", asked, 7)
	if n := hand(g, 0); n < 6 || n > 7 { // an artifact creature may be taken for either
		t.Errorf("hand is %d", n)
	}
	want(t, "library", len(g.S.Players[0].Library)+hand(g, 0), 13)
	if d := g.S.Cards[g.S.Players[0].Library[len(g.S.Players[0].Library)-1]].Def; d != "Plains" {
		t.Errorf("%s is on top", d)
	}
}

func TestWindingConstrictor(t *testing.T) {
	g := rich(table(t, side{field: []string{"Winding Constrictor"}, hand: []string{"Travel Preparations", "Attune with Aether"}}, side{}))
	pick(t, g, "Travel Preparations", "Winding Constrictor")
	settle(t, g)
	want(t, "+1/+1 counters", counters(t, g, "Winding Constrictor", "P1P1"), 2)
	pick(t, g, "Attune with Aether")
	settle(t, g)
	want(t, "energy", g.S.Players[0].Counters["ENERGY"], 3)
	g = rich(table(t, side{hand: []string{"Attune with Aether"}}, side{field: []string{"Winding Constrictor"}}))
	pick(t, g, "Attune with Aether")
	settle(t, g)
	want(t, "energy beside Bob's", g.S.Players[0].Counters["ENERGY"], 2)
}

func TestRipplesOfPotential(t *testing.T) {
	g := rich(with(table(t, side{field: []string{"Grizzly Bears", "Hill Giant"}, hand: []string{"Ripples of Potential"}}, side{}), t, "Grizzly Bears", func(c *Card) { c.Counters = map[string]int{"P1P1": 1} }))
	pick(t, g, "Ripples of Potential")
	settle(t, g, "Grizzly Bears")
	want(t, "phased out", count(g, Phased, "Grizzly Bears"), 1)
	want(t, "giant", count(g, Battlefield, "Hill Giant"), 1)
	to(t, g, 5, Main1)
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 4)
}

func TestTemptWithDiscovery(t *testing.T) {
	for word, n := range map[string]int{"Yes": 2, "No": 1} {
		g := rich(table(t, side{hand: []string{"Tempt with Discovery"}, lib: []string{"Forest", "Island"}}, side{lib: []string{"Swamp"}}))
		pick(t, g, "Tempt with Discovery")
		settle(t, g, word, "Forest", "Island", "Swamp")
		want(t, "Ann's lands when Bob says "+word, count(g, Battlefield, "Forest")+count(g, Battlefield, "Island"), n)
		want(t, "Bob's lands", count(g, Battlefield, "Swamp"), n-1)
	}
}

func TestSunforger(t *testing.T) {
	g := rich(table(t, side{field: []string{"Sunforger", "Grizzly Bears"}, lib: []string{"Lightning Helix", "Counterspell"}}, side{}))
	if offered(g, "Sunforger: {R}{W}") {
		t.Error("it can be used while it is not attached")
	}
	pick(t, g, "Sunforger: Equip", "Grizzly Bears")
	settle(t, g)
	pt(t, g, find(t, g, "Grizzly Bears"), 6, 2)
	pick(t, g, "Sunforger: {R}{W}")
	settle(t, g, "Lightning Helix", "Bob")
	lose(t, g, 1, 3)
	pt(t, g, find(t, g, "Grizzly Bears"), 2, 2)
}

func TestExcessDamage(t *testing.T) {
	for mine, n := range map[string]int{"Colossal Dreadmaw": 4, "Serra Angel": 0} { // trample or not
		g := rich(table(t, side{field: []string{mine}, hand: []string{"Ram Through"}}, side{field: []string{"Grizzly Bears"}}))
		pick(t, g, "Ram Through", mine, "Grizzly Bears")
		settle(t, g)
		lose(t, g, 1, n)
		want(t, "bears", count(g, Graveyard, "Grizzly Bears"), 1)
	}
	g := rich(table(t, side{hand: []string{"Flame Spill"}}, side{field: []string{"Grizzly Bears"}}))
	pick(t, g, "Flame Spill", "Grizzly Bears")
	settle(t, g)
	lose(t, g, 1, 2)
}

func TestTinderWall(t *testing.T) {
	g := rich(turnOf(table(t, side{field: []string{"Tinder Wall"}}, side{field: []string{"Grizzly Bears", "Hill Giant"}}), 1))
	for i := 0; i < 50 && g.D.Kind != "attack"; i++ {
		answer(t, g, "Pass")
	}
	if err := g.Submit(1, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	for g.D.Kind != "block" {
		do(t, g, "Pass")
	}
	if err := g.Submit(0, Answer{Pairs: [][2]int{{find(t, g, "Tinder Wall"), find(t, g, "Grizzly Bears")}}}); err != nil {
		t.Fatal(err)
	}
	do(t, g, "Pass")
	pick(t, g, "Tinder Wall: {R}")
	do(t, g, "!Hill Giant")
	settle(t, g, "Grizzly Bears")
	want(t, "bears", count(g, Graveyard, "Grizzly Bears"), 1)
}

func TestKodamaOfTheEastTree(t *testing.T) {
	g := rich(table(t, side{field: []string{"Kodama of the East Tree"}, hand: []string{"Hill Giant", "Selesnya Guildgate", "Grizzly Bears", "Shivan Dragon"}}, side{}))
	pick(t, g, "Hill Giant")
	settleTo(t, g, "search")
	do(t, g, "!Shivan Dragon")
	pick(t, g, "Selesnya Guildgate")
	settle(t, g, "Grizzly Bears") // that land came from the ability itself, enters tapped and all
	want(t, "hand", hand(g, 0), 2)
	want(t, "gates", count(g, Battlefield, "Selesnya Guildgate"), 1)
}

func TestNarset(t *testing.T) {
	const narset = "Narset, Parter of Veils"
	g := planeswalkers(t, side{lib: []string{"Forest", "Hill Giant", "Shock", "Sol Ring"}}, side{hand: []string{"Divination"}}, map[string]int{narset: 5})
	pick(t, g, narset)
	settleTo(t, g, "search")
	do(t, g, "!Forest", "!Hill Giant", "Shock")
	settle(t, g)
	want(t, "Shock", count(g, Hand, "Shock"), 1)
	g = rich(turnOf(g, 1))
	pick(t, g, "Divination")
	settle(t, g)
	want(t, "Bob's hand", hand(g, 1), 1)
}

func TestFighterClass(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Fighter Class"}, lib: []string{"Loxodon Warhammer", "Shock"}}, side{field: []string{"Grizzly Bears", "Ornithopter"}}))
	pick(t, g, "Fighter Class")
	settle(t, g, "Loxodon Warhammer")
	want(t, "found", count(g, Hand, "Loxodon Warhammer"), 1)
	pick(t, g, "Fighter Class: ")
	settle(t, g)
	pick(t, g, "Fighter Class: ")
	settle(t, g)
	for i := 0; i < 60 && g.D.Kind != "block"; i++ {
		answer(t, g, "Pass", ternaryWord(g.D.Kind == "attack", "Hill Giant", "Grizzly Bears"))
	}
	if err := g.Submit(1, Answer{}); err != nil {
		t.Fatal(err)
	}
	want(t, "blockers", len(g.S.Attacks[0].Blockers), 1)

	g = change(table(t, side{field: []string{"Fighter Class", "Loxodon Warhammer", "Hill Giant", "Plains"}}, side{}), func(s *State) { cardIn(t, s, "Fighter Class").Notes = &Notes{Vars: map[string]int{"class": 1}} })
	pick(t, g, "Loxodon Warhammer", "Hill Giant") // for {1} rather than {3}
}

func TestKoglaAndYidaro(t *testing.T) {
	const both = "Kogla and Yidaro"
	g := rich(table(t, side{hand: many(2, both)}, side{field: []string{"Sol Ring", "Hill Giant"}}))
	pick(t, g, both+": ", "Sol Ring")
	settle(t, g)
	want(t, "Sol Ring", count(g, Graveyard, "Sol Ring"), 1)
	want(t, "in the library", count(g, Library, both)+count(g, Hand, both), 2)
	want(t, "hand", hand(g, 0), 2)
	pick(t, g, both)
	settle(t, g, "ight", "Hill Giant")
	want(t, "giant", count(g, Graveyard, "Hill Giant"), 1)
	want(t, "damage", g.S.Cards[find(t, g, both)].Dmg, 3)
}

// The rest are other cards that need the same rules.

func TestReturnsAsAnAura(t *testing.T) {
	const lion = "Bronzehide Lion"
	g := rich(table(t, side{field: []string{lion, "Grizzly Bears"}, hand: many(2, "Shock")}, side{field: []string{"Hill Giant"}}))
	pick(t, g, "Shock", lion)
	settle(t, g)
	pick(t, g, "Shock", lion)
	settle(t, g)
	id := find(t, g, lion)
	if c := g.Chars(id); c.Is("Creature") || !c.Is("Aura") {
		t.Errorf("types: %v", c)
	}
	if a := g.S.Cards[id].Att; a == nil || a.I != find(t, g, "Grizzly Bears") { // not Bob's creature
		t.Errorf("attached to %v", a)
	}
	pick(t, g, lion)
	settle(t, g)
	has(t, g, "Grizzly Bears", Indestructible)

	g = rich(table(t, side{field: []string{lion}, hand: []string{"Murder"}}, side{}))
	pick(t, g, "Murder", lion)
	settle(t, g)
	want(t, "with nothing to enchant", count(g, Graveyard, lion), 1)

	g = rich(table(t, side{field: []string{"Old-Growth Troll", "Forest"}, hand: []string{"Murder"}}, side{}))
	pick(t, g, "Murder", "Old-Growth Troll")
	settle(t, g)
	before := g.S.Players[0].Pool[4]
	pick(t, g, "Forest: Add {G}{G}")
	want(t, "mana", g.S.Players[0].Pool[4]-before, 2)
	g = with(g, t, "Forest", func(c *Card) { c.Tapped = false })
	pick(t, g, "Forest: {1}")
	settle(t, g)
	want(t, "tokens", tokens(g), 1)
	want(t, "Troll", count(g, Graveyard, "Old-Growth Troll"), 1)

	const harold = "Harold and Bob, First Numens"
	g = rich(table(t, side{field: []string{harold, "Forest"}, hand: []string{"Murder"}}, side{}))
	pick(t, g, "Murder", harold)
	settle(t, g)
	pick(t, g, "Forest: {T}: Add three")
	settle(t, g)
	want(t, "rad counters", g.S.Players[0].Counters["RAD"], 2)
}

func TestHaktos(t *testing.T) {
	for seed := uint64(1); seed < 8; seed++ {
		g := rich(table(t, side{hand: []string{"Haktos the Unscarred"}}, side{hand: []string{"Shock", "Grizzly Bears", "Doom Blade", "Murder", "Hill Giant", "Vendetta", "Skred", "Flame Slash"}}))
		g = change(g, func(s *State) { s.Rng = seed })
		pick(t, g, "Haktos the Unscarred")
		settle(t, g)
		do(t, g, "Pass")
		if offered(g, "Shock") { // it can always be aimed at a player
			pick(t, g, "Shock")
			do(t, g, "!Haktos the Unscarred", "Ann")
			settle(t, g)
		}
		if two, three := offered(g, "Doom Blade"), offered(g, "Murder"); two && three {
			t.Error("it can be the target of spells of two different mana values")
		}
	}
}

func TestPrimalSurge(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Primal Surge"}, lib: []string{"Hill Giant", "Shock", "Forest", "Sol Ring", "Grizzly Bears"}}, side{}))
	pick(t, g, "Primal Surge")
	settle(t, g, "Yes")
	want(t, "put onto the battlefield", len(g.S.Field), 3)
	want(t, "Shock", count(g, Exile, "Shock"), 1)
	want(t, "giant", count(g, Library, "Hill Giant"), 1)
	g = rich(table(t, side{hand: []string{"Primal Surge"}, lib: []string{"Forest", "Sol Ring"}}, side{}))
	pick(t, g, "Primal Surge")
	settle(t, g, "No")
	want(t, "Sol Ring", count(g, Exile, "Sol Ring"), 1)
	want(t, "Forest", count(g, Library, "Forest"), 1)
}

func TestAddedCombats(t *testing.T) {
	// World at War's combat comes after the second main phase.
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"World at War"}}, side{}))
	pick(t, g, "World at War")
	settle(t, g)
	want(t, "attacks", charge(t, g, End), 2)
	lose(t, g, 1, 6)

	// One that is added after this phase comes first, and only its own trigger applies there.
	g = rich(table(t, side{field: []string{"Hill Giant", "Grizzly Bears", "Air Elemental"}, hand: []string{"Last Night Together"}}, side{}))
	pick(t, g, "Last Night Together")
	if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	settle(t, g)
	want(t, "attacks", charge(t, g, End), 2)
	lose(t, g, 1, 5+4+5+4+4) // the chosen two, and then all three as vigilance lets those attack again
}

func TestDrawnThisTurn(t *testing.T) {
	const captain = "Captain Eberhart"
	g := table(t, side{field: []string{captain, "Island", "Island", "Island", "Island"}, hand: []string{"Coral Merfolk", "Divination"}, lib: many(2, "Storm Crow")}, side{})
	pick(t, g, "Divination")
	settle(t, g)
	if !offered(g, "Storm Crow") { // one Island is left
		t.Error("what was drawn does not cost less")
	}
	if offered(g, "Coral Merfolk") {
		t.Error("what was in hand costs less")
	}
	to(t, g, 5, Main1)
	g = change(g, func(s *State) {
		for _, id := range s.Field[:len(s.Field)-1] {
			s.Cards[id].Tapped = true
		}
	})
	if offered(g, "Storm Crow") {
		t.Error("it still costs less two turns later")
	}
}

func TestGuile(t *testing.T) {
	g := rich(table(t, side{field: []string{"Guile"}, hand: []string{"Counterspell"}}, side{hand: []string{"Hill Giant"}}))
	g = turnOf(g, 1)
	pick(t, g, "Hill Giant")
	do(t, g, "Pass")
	pick(t, g, "Counterspell", "Hill Giant")
	settle(t, g, "Hill Giant")
	want(t, "Ann's giant", g.S.Cards[find(t, g, "Hill Giant")].Ctrl, 0)
}

func TestGreatUncleanOne(t *testing.T) {
	for life, n := range map[int]int{22: 0, 21: 1} { // compared after the loss
		g := change(table(t, side{field: []string{"Great Unclean One"}}, side{}), func(s *State) { s.Players[1].Life = s.Players[0].Life + life - 20 })
		to(t, g, 3, End)
		settle(t, g)
		want(t, "tokens", tokens(g), n)
	}
}

func TestIntoTheFray(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Into the Fray", "Glacial Ray"}}, side{}))
	pick(t, g, "Glacial Ray", "Bob", "Into the Fray", "Hill Giant")
	settle(t, g)
	lose(t, g, 1, 2)
	for i := 0; i < 50 && g.D.Kind != "attack"; i++ {
		answer(t, g, "Pass")
	}
	if err := g.Submit(0, Answer{}); err != nil {
		t.Fatal(err)
	}
	want(t, "attackers", len(g.S.Attacks), 1)
}

func TestAutumnsVeil(t *testing.T) {
	g := rich(table(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Autumn's Veil", "Hill Giant"}}, side{hand: []string{"Murder", "Counterspell", "Shock"}}))
	pick(t, g, "Autumn's Veil")
	settle(t, g)
	pick(t, g, "Hill Giant")
	do(t, g, "Pass")
	if offered(g, "Murder") {
		t.Error("a black spell can target the Bears")
	}
	pick(t, g, "Counterspell", "Hill Giant")
	settle(t, g)
	want(t, "giant", count(g, Battlefield, "Hill Giant"), 1)
	do(t, g, "Pass")
	pick(t, g, "Shock", "Grizzly Bears")
	settle(t, g)
	want(t, "bears", count(g, Graveyard, "Grizzly Bears"), 1)
}

func TestMurgishCemetery(t *testing.T) {
	for seed := uint64(1); seed < 6; seed++ {
		g := rich(table(t, side{field: []string{"Murgish Cemetery"}, hand: []string{"Forest"}}, side{}))
		g = change(g, func(s *State) { s.Rng = seed })
		pick(t, g, "Murgish Cemetery")
		settle(t, g)
		for _, id := range g.S.Field {
			if c := g.Chars(id); g.S.Cards[id].Token && (c.P != c.T || c.P < 2 || c.P > 6) {
				t.Errorf("a %d/%d", c.P, c.T)
			}
		}
		want(t, "tokens", tokens(g), 1)
	}
}

func TestShuriken(t *testing.T) {
	for mine, ctrl := range map[string]int{"Grizzly Bears": 1, "Ninja of the Deep Hours": 0} {
		g := rich(table(t, side{field: []string{mine, "Shuriken"}}, side{field: []string{"Hill Giant"}}))
		pick(t, g, "Shuriken: Equip", mine)
		settle(t, g)
		pick(t, g, mine+": {T}", "Hill Giant")
		settle(t, g)
		want(t, "damage", g.S.Cards[find(t, g, "Hill Giant")].Dmg, 2)
		c := g.S.Cards[find(t, g, "Shuriken")]
		want(t, "controller after "+mine, c.Ctrl, ctrl)
		if c.Att != nil {
			t.Error("it is still attached")
		}
	}
}

func TestSacrificedEquipment(t *testing.T) {
	g := rich(table(t, side{field: []string{"Child of Night", "Blazing Torch"}}, side{})) // which has lifelink
	pick(t, g, "Blazing Torch: Equip", "Child of Night")
	settle(t, g)
	pick(t, g, "Child of Night: {T}", "Bob")
	settle(t, g)
	lose(t, g, 1, 2)
	lose(t, g, 0, 0) // the Torch deals the damage

	g = rich(table(t, side{field: []string{"Grizzly Bears", "Razor Boomerang"}}, side{}))
	pick(t, g, "Razor Boomerang: Equip", "Grizzly Bears")
	settle(t, g)
	pick(t, g, "Grizzly Bears: {T}", "Bob")
	settle(t, g)
	lose(t, g, 1, 1)
	want(t, "in hand", count(g, Hand, "Razor Boomerang"), 1)
}

func TestCloudform(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Cloudform"}, lib: []string{"Hill Giant"}}, side{}))
	pick(t, g, "Cloudform")
	settle(t, g)
	a := g.S.Cards[find(t, g, "Cloudform")].Att
	if a == nil {
		t.Fatal("it is not attached")
	}
	pt(t, g, a.I, 2, 2)
	if !g.Chars(a.I).Has(Flying) || !g.Chars(a.I).Has(Hexproof) {
		t.Error("the creature lacks flying or hexproof")
	}
}

func TestAmountForEachCard(t *testing.T) {
	g := table(t, side{field: []string{"March of the Machines", "Gilded Lotus", "Sol Ring", "Ornithopter"}}, side{field: []string{"Darksteel Forge"}})
	pt(t, g, find(t, g, "Gilded Lotus"), 5, 5)
	pt(t, g, find(t, g, "Sol Ring"), 1, 1)
	pt(t, g, find(t, g, "Ornithopter"), 0, 2)
	pt(t, g, find(t, g, "Darksteel Forge"), 9, 9)
}

func TestDrainingWhelk(t *testing.T) {
	g := rich(turnOf(table(t, side{hand: []string{"Draining Whelk"}}, side{hand: []string{"Serra Angel"}}), 1))
	pick(t, g, "Serra Angel")
	do(t, g, "Pass")
	pick(t, g, "Draining Whelk")
	settle(t, g, "Serra Angel")
	pt(t, g, find(t, g, "Draining Whelk"), 6, 6)
}

func TestPlayerHexproof(t *testing.T) {
	g := rich(table(t, side{field: []string{"Leyline of Sanctity"}, hand: []string{"Shock"}}, side{hand: []string{"Lightning Bolt", "Duress"}}))
	pick(t, g, "Shock")
	do(t, g, "Ann") // her own spells can
	settle(t, g)
	do(t, g, "Pass")
	pick(t, g, "Lightning Bolt")
	do(t, g, "!Ann", "Bob")
	settle(t, g)
	g = rich(turnOf(g, 1))
	if offered(g, "Duress") {
		t.Error("Duress has a target")
	}
}

func TestChooserBesideCardTargets(t *testing.T) { // the targets are not who chooses
	g := rich(table(t, side{field: []string{"Vhati il-Dal"}}, side{field: []string{"Serra Angel"}}))
	pick(t, g, "Vhati il-Dal", "Serra Angel")
	settle(t, g, "toughness")
	pt(t, g, find(t, g, "Serra Angel"), 4, 1)

	g = rich(table(t, side{field: []string{"Thrull Wizard"}}, side{hand: []string{"Hypnotic Specter"}}))
	g = turnOf(g, 1)
	pick(t, g, "Hypnotic Specter")
	do(t, g, "Pass")
	pick(t, g, "Thrull Wizard", "Hypnotic Specter")
	g = change(g, func(s *State) { s.Players[1].Pool, s.Players[1].Keep = [6]int{}, [6]int{} })
	settle(t, g)
	want(t, "countered", count(g, Graveyard, "Hypnotic Specter"), 1)

	for vote, dead := range map[string]int{"Denial": 1, "Duplication": 0} {
		g = rich(table(t, side{hand: []string{"Split Decision", "Shock"}}, side{}))
		pick(t, g, "Shock", "Bob")
		pick(t, g, "Split Decision", "Shock")
		settle(t, g, vote, "Bob")
		lose(t, g, 1, 4*(1-dead))
	}
}
