package engine_test

import (
	"slices"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

func has(t *testing.T, g *Game, name string, k KW) {
	t.Helper()
	if !g.Chars(find(t, g, name)).Has(k) {
		t.Errorf("%s has %v", name, g.Chars(find(t, g, name)).KW.Names())
	}
}

func lose(t *testing.T, g *Game, p, n int) {
	t.Helper()
	want(t, g.S.Players[p].Name+"'s life", g.S.Players[p].Life, 20-n)
}

// table is a board where both players stop at every priority.
func table(t *testing.T, a, b side) *Game {
	t.Helper()
	a.full, b.full = true, true
	return board(t, a, b)
}

func TestInchbladeCopies(t *testing.T) {
	g := table(t, side{field: cards(many(2, "Plains"), []string{"Inchblade Companion", "Grizzly Bears"})}, side{})
	pick(t, g, "Inchblade")
	settle(t, g, "Grizzly Bears")
	want(t, "companions", count(g, Battlefield, "Inchblade Companion"), 2)
	pt(t, g, find(t, g, "Grizzly Bears"), 3, 3)
	to(t, g, 5, Main1)
	id := 0
	for _, x := range g.S.Field {
		if g.S.Cards[x].Token {
			id = x
		}
	}
	for i, o := range g.D.Options {
		if o.Ref != nil && o.Ref.I == id {
			if err := g.Submit(0, Answer{Picks: []int{i}}); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	settle(t, g, "Grizzly Bears")
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 4)
	want(t, "companions after the copy was attached", count(g, Battlefield, "Inchblade Companion"), 2)
}

func TestConjure(t *testing.T) {
	g := table(t, side{field: []string{"Ruby Collector", "Grizzly Bears", "Hill Giant"}}, side{})
	for turn := 3; turn <= 5; turn += 2 {
		to(t, g, turn, BeginCombat)
		for g.D.Kind == "priority" {
			do(t, g, "Pass")
		}
		if err := g.Submit(0, Answer{Picks: []int{0, 1, 2}}); err != nil {
			t.Fatal(err)
		}
		settle(t, g)
		want(t, "Moxes", count(g, Hand, "Mox Ruby"), 1)
	}
	if cardIn(t, g.S, "Mox Ruby").Token {
		t.Error("a conjured card is a token")
	}
	g = table(t, side{field: cards(many(3, "Plains"), many(3, "Mountain")), hand: []string{"Hexgold Sledge"}}, side{})
	pick(t, g, "Hexgold Sledge")
	settle(t, g)
	want(t, "Gaveleers", count(g, Battlefield, "Goblin Gaveleer"), 1)
}

func TestCosmicSovereign(t *testing.T) {
	g := table(t, side{field: []string{"Cosmic Sovereign"}}, side{})
	n := len(g.S.Cards)
	to(t, g, 3, BeginCombat)
	settle(t, g)
	if len(g.S.Cards) <= n {
		t.Fatal("nothing was conjured")
	}
	c := g.S.Cards[n]
	d := g.DB.Get(c.Def)
	if !d.Is("Creature") || d.Cost.CMC() != 3 { // the Sovereign itself may be gone, as it is any creature
		t.Errorf("conjured %s", d.Name)
	}
}

func TestHeroOfBretagard(t *testing.T) {
	g := table(t, side{field: cards([]string{"Plains", "Hero of Bretagard"}), hand: []string{"Swords to Plowshares"}}, side{field: []string{"Hill Giant"}})
	pick(t, g, "Swords", "Hill Giant")
	settle(t, g)
	pt(t, g, find(t, g, "Hero of Bretagard"), 2, 2)
}

func TestAdiposeOffspring(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Plains"), []string{"Hill Giant"}), hand: []string{"Adipose Offspring"}}, side{})
	pick(t, g, "emerge")
	settle(t, g, "Hill Giant")
	want(t, "Aliens", count(g, Battlefield, "Alien Token"), 3)
	g = table(t, side{field: many(4, "Plains"), hand: []string{"Adipose Offspring"}}, side{})
	pick(t, g, "Adipose")
	settle(t, g)
	want(t, "Aliens", count(g, Battlefield, "Alien Token"), 1)
}

func TestPracticedOffense(t *testing.T) {
	g := table(t, side{field: cards(many(3, "Plains"), []string{"Hill Giant"}), hand: []string{"Practiced Offense"}}, side{})
	pick(t, g, "Practiced Offense")
	settle(t, g, "Ann", "Hill Giant", "Lifelink")
	has(t, g, "Hill Giant", Lifelink)
	pt(t, g, find(t, g, "Hill Giant"), 4, 4)
}

func TestPromiseOfLoyalty(t *testing.T) {
	g := table(t, side{field: cards(many(5, "Plains"), []string{"Hill Giant"}), hand: []string{"Promise of Loyalty"}}, side{field: []string{"Grizzly Bears", "Serra Angel", "Craw Wurm"}})
	pick(t, g, "Promise")
	for g.D.Kind != "priority" || len(g.S.Stack) > 0 {
		if g.D.Kind == "choose" && g.D.Player != 1 {
			t.Fatalf("%s is asked of player %d", g.D.Prompt, g.D.Player)
		}
		answer(t, g, "Serra Angel", "Pass")
	}
	angel := find(t, g, "Serra Angel")
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 0)
	want(t, "vows", g.S.Cards[angel].Counters["VOW"], 1)
	to(t, g, 4, Main1)
	if g.CanAttack(angel) {
		t.Error("the Angel can attack")
	}
}

func TestFlavourEquip(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Plains"), []string{"Machinist's Arsenal", "Hill Giant"})}, side{})
	pick(t, g, "Machinist's Arsenal")
	settle(t, g, "Hill Giant")
	pt(t, g, find(t, g, "Hill Giant"), 5, 5)
}

func TestVolo(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Island"), many(3, "Forest"), []string{}), hand: []string{"Volo, Itinerant Scholar", "Elvish Mystic", "Llanowar Elves"}}, side{})
	pick(t, g, "Volo")
	settle(t, g)
	pick(t, g, "Elvish Mystic")
	settle(t, g, "Elf")
	pick(t, g, "Llanowar Elves")
	settle(t, g, "Elf", "Druid")
	journal := find(t, g, "Volo's Journal")
	want(t, "types noted", len(g.S.Cards[journal].Notes.Vars), 2)
	to(t, g, 5, Main1)
	n := hand(g, 0)
	pick(t, g, "Volo")
	settle(t, g)
	want(t, "cards drawn", hand(g, 0)-n, 2)
}

func TestQuantumRiddler(t *testing.T) {
	g := table(t, side{field: cards(many(5, "Island")), hand: []string{"Quantum Riddler"}}, side{})
	pick(t, g, "Quantum Riddler")
	settle(t, g)
	want(t, "hand", hand(g, 0), 2)
}

func TestBenthicAnomaly(t *testing.T) {
	g := table(t, side{field: many(7, "Island"), hand: []string{"Benthic Anomaly"}}, side{field: []string{"Serra Angel"}})
	pick(t, g, "Benthic Anomaly")
	settle(t, g)
	for _, id := range g.S.Field {
		if g.S.Cards[id].Token {
			c := g.Chars(id)
			if c.Is("Angel") || !c.Is("Eldrazi") || c.Colors != 0 || c.P != 4 || !c.Has(Flying) {
				t.Errorf("the token is %+v", c)
			}
			return
		}
	}
	t.Error("no token")
}

func TestStarwinder(t *testing.T) {
	g := table(t, side{field: []string{"Starwinder", "Grizzly Bears"}, lib: many(9, "Island")}, side{})
	attackWith(t, g, "Grizzly Bears")
	settle(t, g, "Yes")
	to(t, g, 3, Main2, "Yes")
	want(t, "hand", hand(g, 0), 2)
}

func TestManaSculpt(t *testing.T) {
	g := table(t, side{field: cards(many(2, "Forest")), hand: []string{"Grizzly Bears"}}, side{field: cards(many(3, "Island"), []string{"Prodigal Sorcerer"}), hand: []string{"Mana Sculpt"}})
	pick(t, g, "Grizzly Bears", "Pass", "Mana Sculpt")
	settle(t, g, "Grizzly Bears")
	want(t, "Bears", count(g, Graveyard, "Grizzly Bears"), 1)
	to(t, g, 4, Main1)
	want(t, "colourless mana", g.S.Players[1].Pool[5], 2)
}

func TestChangeCombatants(t *testing.T) {
	pw := "Jace Beleren"
	g := table(t, side{field: []string{"Hill Giant"}}, side{field: cards(many(3, "Island"), []string{pw}), hand: []string{"Misleading Signpost"}})
	g = change(g, func(s *State) {
		c := cardIn(t, s, pw) // it had no loyalty, so it is dead
		c.Counters, c.Zone, s.Players[1].Grave = map[string]int{"LOYALTY": 4}, Battlefield, nil
		s.Field = append(s.Field, c.ID)
	})
	attackWith(t, g, "Hill Giant")
	for g.D.Kind != "priority" || g.D.Player != 1 {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g, "Bob")
		}
	}
	pick(t, g, "Misleading Signpost")
	settle(t, g, "Yes", "Hill Giant", "Jace")
	want(t, "attacks", len(g.S.Attacks), 1)
	if r := g.S.Attacks[0].Target; r.K != "c" {
		t.Errorf("it attacks %v", r)
	}
	g = table(t, side{field: []string{"Hill Giant"}}, side{field: cards(many(6, "Island"), []string{pw}), hand: []string{"Portal Manipulator"}})
	g = change(g, func(s *State) {
		c := cardIn(t, s, pw) // it had no loyalty, so it is dead
		c.Counters, c.Zone, s.Players[1].Grave = map[string]int{"LOYALTY": 4}, Battlefield, nil
		s.Field = append(s.Field, c.ID)
	})
	attackWith(t, g, "Hill Giant")
	for g.D.Kind != "priority" || g.D.Player != 1 {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g, "Jace")
		}
	}
	pick(t, g, "Portal Manipulator")
	settle(t, g, "Bob", "Hill Giant")
	if r := g.S.Attacks[0].Target; r != PlayerRef(1) {
		t.Errorf("it attacks %v", r)
	}
}

func TestMirrodinBesieged(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Island")), hand: []string{"Mirrodin Besieged", "Ornithopter"}}, side{})
	pick(t, g, "Mirrodin Besieged")
	settle(t, g, "Mirran")
	pick(t, g, "Ornithopter")
	settle(t, g)
	want(t, "Myr", count(g, Battlefield, "Myr Token"), 1)
	g = table(t, side{field: cards(many(3, "Island")), hand: []string{"Mirrodin Besieged"}, grave: many(15, "Ornithopter")}, side{})
	pick(t, g, "Mirrodin Besieged")
	settle(t, g, "Phyrexian")
	for g.D != nil && g.S.Turn == 3 {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g)
		}
	}
	if !g.S.Over || g.S.Winner != 0 {
		t.Error("Bob did not lose")
	}
}

func TestRakshasa(t *testing.T) {
	g := table(t, side{field: many(4, "Swamp"), grave: []string{"Rot-Curse Rakshasa"}}, side{field: []string{"Serra Angel", "Hill Giant"}})
	pick(t, g, "Rot-Curse Rakshasa", "2")
	settle(t, g, "Serra Angel", "Hill Giant")
	want(t, "decayed", g.S.Cards[find(t, g, "Serra Angel")].Counters["Decayed"], 1)
	if g.CanBlock(find(t, g, "Hill Giant"), find(t, g, "Serra Angel")) {
		t.Error("a decayed creature can block")
	}
}

func TestBlitzFromGraveyard(t *testing.T) {
	g := table(t, side{field: many(4, "Swamp"), grave: []string{"Tenacious Underdog"}}, side{})
	do(t, g, "!Tenacious Underdog")
	pick(t, g, "blitz")
	settle(t, g)
	has(t, g, "Tenacious Underdog", Haste)
	lose(t, g, 0, 2)
}

func TestNinjaTeen(t *testing.T) {
	g := table(t, side{field: cards(many(7, "Swamp"), []string{"Ninja Teen", "Hill Giant"}), grave: []string{"Grizzly Bears"}}, side{})
	for range 2 {
		pick(t, g, "Ninja Teen")
		settle(t, g)
	}
	pt(t, g, find(t, g, "Hill Giant"), 4, 3)
	do(t, g, "!Grizzly Bears")
	attackWith(t, g, "Hill Giant")
	for g.S.Phase < Main2 && !offered(g, "sneak") {
		do(t, g, "Pass")
	}
	pick(t, g, "sneak")
	settle(t, g, "Hill Giant")
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 1)
	want(t, "Giants in hand", count(g, Hand, "Hill Giant"), 1)
}

func TestPerpetual(t *testing.T) {
	g := table(t, side{field: cards(many(6, "Forest"), []string{"Mutable Pupa", "Island"}), hand: []string{"Giant Spider", "Unsummon", "Mutable Pupa"}}, side{})
	pick(t, g, "Giant Spider")
	settle(t, g)
	has(t, g, "Mutable Pupa", Reach)
	pick(t, g, "Unsummon", "Mutable Pupa")
	settle(t, g)
	n := 0
	for i := range g.S.Cards {
		if c := &g.S.Cards[i]; c.Def == "Mutable Pupa" && c.Zone == Hand && g.Chars(i).Has(Reach) {
			n++
		}
	}
	want(t, "Pupas that kept reach in hand", n, 1)
}

func TestSharedKeywords(t *testing.T) {
	g := table(t, side{field: []string{"Cairn Wanderer"}, grave: []string{"Serra Angel", "White Knight"}}, side{})
	has(t, g, "Cairn Wanderer", Flying)
	has(t, g, "Cairn Wanderer", FirstStrike)
	if !slices.Contains(g.Chars(find(t, g, "Cairn Wanderer")).Text, "Protection from black") {
		t.Errorf("no protection: %v", g.Chars(find(t, g, "Cairn Wanderer")).Text)
	}
	g = table(t, side{field: many(3, "Swamp"), hand: []string{"Urborg Scavengers"}}, side{grave: []string{"Serra Angel"}})
	pick(t, g, "Urborg Scavengers")
	settle(t, g, "Serra Angel")
	has(t, g, "Urborg Scavengers", Flying)
	has(t, g, "Urborg Scavengers", Vigilance)
}

func TestSarevok(t *testing.T) {
	g := table(t, side{field: []string{"Sarevok, Deathbringer"}}, side{})
	to(t, g, 4, Upkeep)
	lose(t, g, 0, 3)
	g = table(t, side{field: []string{"Sarevok, Deathbringer", "Mountain"}, hand: []string{"Lightning Bolt"}}, side{field: []string{"Grizzly Bears"}})
	pick(t, g, "Lightning Bolt", "Grizzly Bears")
	settle(t, g)
	to(t, g, 4, Upkeep)
	lose(t, g, 0, 0)
}

func TestStarvingRevenant(t *testing.T) {
	g := table(t, side{field: many(4, "Swamp"), hand: []string{"Starving Revenant"}, lib: []string{"Island", "Forest"}}, side{})
	pick(t, g, "Starving Revenant")
	settle(t, g, "Forest")
	want(t, "hand", hand(g, 0), 1)
	lose(t, g, 0, 3)
}

func TestWillOfTheAbzan(t *testing.T) {
	g := table(t, side{field: many(4, "Swamp"), hand: []string{"Will of the Abzan"}}, side{field: []string{"Grizzly Bears", "Hill Giant"}})
	pick(t, g, "Will of the Abzan", "sacrifice", "Bob")
	settle(t, g)
	want(t, "Giants", count(g, Graveyard, "Hill Giant"), 1)
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 1)
	lose(t, g, 1, 3)
}

func TestSpeedbroodStalker(t *testing.T) {
	g := table(t, side{field: many(5, "Swamp"), hand: []string{"Speedbrood Stalker"}}, side{field: []string{"Grizzly Bears", "Hill Giant", "Serra Angel"}})
	pick(t, g, "Speedbrood Stalker")
	for g.D.Kind != "priority" || len(g.S.Stack) > 0 {
		if g.D.Player == 1 {
			answer(t, g, "Grizzly Bears", "Pass")
		} else {
			answer(t, g, "Serra Angel", "Bob", "Pass")
		}
	}
	want(t, "Giants", count(g, Battlefield, "Hill Giant"), 1)
	want(t, "creatures sacrificed", len(g.S.Players[1].Grave), 2)
}

func TestFirion(t *testing.T) {
	g := table(t, side{field: cards(many(3, "Mountain"), []string{"Firion, Wild Rose Warrior"}), hand: []string{"Bonesplitter"}}, side{})
	pick(t, g, "Bonesplitter")
	settle(t, g)
	want(t, "Bonesplitters", count(g, Battlefield, "Bonesplitter"), 2)
	to(t, g, 4, Draw)
	want(t, "Bonesplitters", count(g, Battlefield, "Bonesplitter"), 1)
}

func TestOffering(t *testing.T) {
	g := table(t, side{field: cards(many(6, "Mountain"), []string{"Icy Manipulator"}), hand: []string{"Blast-Furnace Hellkite"}}, side{})
	do(t, g, "!Blast-Furnace Hellkite")
	pick(t, g, "offering")
	settle(t, g)
	find(t, g, "Blast-Furnace Hellkite")
	want(t, "Icies", count(g, Graveyard, "Icy Manipulator"), 1)
	attackWith(t, g, "none")
}

func TestMjolnir(t *testing.T) {
	g := table(t, side{field: cards(many(5, "Mountain"), []string{"Hill Giant"}), hand: []string{"Mjölnir, Hammer of Thor"}}, side{field: []string{"Hill Giant"}})
	if offered(g, "equip") {
		t.Error("equip is offered")
	}
}

func TestGilanra(t *testing.T) {
	g := table(t, side{field: cards(many(5, "Forest"), []string{"Gilanra, Caller of Wirewood"}), hand: []string{"Craw Wurm", "Grizzly Bears"}}, side{})
	pick(t, g, "Craw Wurm")
	settle(t, g)
	want(t, "hand", hand(g, 0), 2)
}

func TestFrogantua(t *testing.T) {
	g := table(t, side{field: []string{"Rampant Frogantua"}, lib: many(5, "Forest")}, side{})
	attackWith(t, g, "Rampant Frogantua")
	settle(t, g, "Yes")
	for g.S.Phase < Main2 {
		answer(t, g, "Yes", "Pass", "Forest")
	}
	settle(t, g, "Yes")
	if n := count(g, Battlefield, "Forest"); n < 1 || !g.S.Cards[find(t, g, "Forest")].Tapped {
		t.Errorf("%d Forests entered", n)
	}
}

func TestBogbonder(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Forest"), []string{"Grizzly Bears", "Hill Giant"}), hand: []string{"Slippery Bogbonder"}}, side{})
	g = change(g, func(s *State) { cardIn(t, s, "Hill Giant").Counters = map[string]int{"P1P1": 3} })
	pick(t, g, "Slippery Bogbonder")
	for g.D.Kind != "priority" || len(g.S.Stack) > 0 {
		answer(t, g, "2", "Grizzly Bears", "Pass")
	}
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 4)
	pt(t, g, find(t, g, "Hill Giant"), 4, 4)
	has(t, g, "Grizzly Bears", Hexproof)
}

func TestSigardianZealot(t *testing.T) {
	g := table(t, side{field: []string{"Sigardian Zealot", "Grizzly Bears", "Hill Giant", "Craw Wurm"}}, side{})
	to(t, g, 3, BeginCombat, "Grizzly Bears", "Hill Giant", "Craw Wurm")
	p := g.Chars(find(t, g, "Sigardian Zealot")).P
	pt(t, g, find(t, g, "Hill Giant"), 3+p, 3+p)
	has(t, g, "Craw Wurm", Vigilance)
}

func TestPerDefined(t *testing.T) {
	g := table(t, side{field: []string{"Canopy Gargantuan", "Grizzly Bears", "Craw Wurm"}}, side{})
	to(t, g, 5, Main1)
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 4)
	pt(t, g, find(t, g, "Craw Wurm"), 10, 8)
	g = table(t, side{field: []string{"Sovereign Okinec Ahau", "Grizzly Bears", "Glorious Anthem"}}, side{})
	attackWith(t, g, "Sovereign Okinec Ahau")
	settle(t, g)
	pt(t, g, find(t, g, "Grizzly Bears"), 4, 4)
}

func TestMsMarvel(t *testing.T) {
	g := table(t, side{field: []string{"Ms. Marvel, Elastic Ally", "Grizzly Bears", "Glorious Anthem"}}, side{})
	n := hand(g, 0)
	attackWith(t, g, "Grizzly Bears")
	to(t, g, 3, Main2)
	want(t, "cards drawn", hand(g, 0)-n, 1)
}

func TestZinnia(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Forest"), []string{"Zinnia, Valley's Voice"}), hand: []string{"Grizzly Bears"}}, side{})
	pick(t, g, "Grizzly Bears")
	settle(t, g, "Yes")
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 2)
	pt(t, g, find(t, g, "Zinnia, Valley's Voice"), g.Chars(find(t, g, "Zinnia, Valley's Voice")).P, 3)
}

func TestAraumi(t *testing.T) {
	g := table(t, side{field: cards(many(2, "Forest"), []string{"Araumi of the Dead Tide"}), grave: []string{"Grizzly Bears", "Island"}}, side{})
	pick(t, g, "Araumi")
	settle(t, g, "Island", "Grizzly Bears")
	pick(t, g, "Grizzly Bears")
	settle(t, g)
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 1)
}

func TestSpentColours(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Island"), many(2, "Swamp")), hand: []string{"Deceit"}}, side{field: []string{"Hill Giant"}, hand: []string{"Grizzly Bears"}})
	pick(t, g, "Deceit")
	settle(t, g, "Hill Giant", "Bob", "Grizzly Bears")
	want(t, "Giants in hand", count(g, Hand, "Hill Giant"), 1)
	want(t, "Bears discarded", count(g, Graveyard, "Grizzly Bears"), 1)
	g = table(t, side{field: cards(many(6, "Island")), hand: []string{"Deceit"}}, side{hand: []string{"Grizzly Bears"}})
	if offered(g, "Deceit") {
		pick(t, g, "Deceit")
		settle(t, g, "Bob", "Grizzly Bears")
		want(t, "Bears discarded", count(g, Graveyard, "Grizzly Bears"), 0)
	}
}

func TestNeyith(t *testing.T) {
	g := table(t, side{field: []string{"Neyith of the Dire Hunt", "Grizzly Bears", "Hill Giant"}}, side{field: []string{"Craw Wurm", "Serra Angel"}})
	to(t, g, 3, BeginCombat)
	attackWith(t, g, "Grizzly Bears")
	n := hand(g, 0)
	for g.D.Kind != "block" {
		do(t, g, "Pass")
	}
	if err := block(g, [2]int{find(t, g, "Craw Wurm"), find(t, g, "Grizzly Bears")}); err != nil {
		if err = block(g, [2]int{0, 0}); err != nil {
			t.Fatal(err)
		}
	}
	to(t, g, 3, Main2)
	want(t, "cards drawn", hand(g, 0)-n, 1)
}

func TestZilortha(t *testing.T) {
	g := table(t, side{field: cards(many(2, "Mountain"), []string{"Zilortha, Strength Incarnate", "Craw Wurm", "Prodigal Sorcerer"}), hand: many(2, "Flame Slash")}, side{})
	pick(t, g, "Flame Slash", "Craw Wurm")
	settle(t, g)
	want(t, "Wurms after 4 damage to a 6/4", count(g, Battlefield, "Craw Wurm"), 1)
	pick(t, g, "Flame Slash", "Zilortha")
	settle(t, g)
	want(t, "Zilorthas after 4 damage to a 7/3", count(g, Battlefield, "Zilortha, Strength Incarnate"), 1)
}

func TestFuse(t *testing.T) {
	g := table(t, side{field: cards(many(6, "Island"), many(6, "Mountain"), many(3, "Forest"), []string{"Grizzly Bears"}), hand: []string{"Double Jump"}}, side{field: []string{"Hill Giant"}})
	pick(t, g, "(fuse)")
	settle(t, g, "Grizzly Bears", "Hill Giant")
	pt(t, g, find(t, g, "Grizzly Bears"), 5, 5)
	has(t, g, "Grizzly Bears", Flying)
	want(t, "Giants killed", count(g, Graveyard, "Hill Giant"), 1)
	want(t, "the card", count(g, Graveyard, "Double Jump"), 1)
}

func TestBrudiclad(t *testing.T) {
	g := table(t, side{field: cards(many(3, "Mountain"), []string{"Brudiclad, Telchor Engineer"}), hand: []string{"Krenko's Command"}}, side{})
	pick(t, g, "Krenko's Command")
	settle(t, g)
	to(t, g, 3, BeginCombat, "Myr")
	want(t, "Myr", count(g, Battlefield, "Goblin Token"), 2)
	n := 0
	for _, id := range g.S.Field {
		if g.S.Cards[id].Token && g.Chars(id).Is("Myr") {
			n++
		}
	}
	want(t, "tokens that are Myr", n, 3)
}

func TestMycotyrant(t *testing.T) {
	g := table(t, side{field: cards([]string{"The Mycotyrant", "Grizzly Bears", "Hill Giant", "Mountain"}), hand: []string{"Lightning Bolt"}}, side{})
	pick(t, g, "Lightning Bolt", "Grizzly Bears")
	settle(t, g)
	to(t, g, 4, Upkeep)
	want(t, "Fungi", count(g, Battlefield, "Fungus Token"), 1)
}

func TestIndominus(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Island"), many(4, "Swamp"), many(4, "Forest")), hand: []string{"Indominus Rex, Alpha", "Serra Angel", "Hill Giant"}}, side{})
	pick(t, g, "Indominus")
	settle(t, g, "Yes", "Serra Angel")
	has(t, g, "Indominus Rex, Alpha", Flying)
	has(t, g, "Indominus Rex, Alpha", Vigilance)
	want(t, "counters", len(g.S.Cards[find(t, g, "Indominus Rex, Alpha")].Counters), 2)
	want(t, "hand", hand(g, 0), 3)
}

func TestMimeoplasm(t *testing.T) {
	g := table(t, side{field: cards(many(4, "Island"), many(4, "Swamp"), many(4, "Forest")), hand: []string{"The Mimeoplasm"}, grave: []string{"Serra Angel", "Craw Wurm"}}, side{})
	pick(t, g, "The Mimeoplasm")
	for g.D.Kind != "priority" || len(g.S.Stack) > 0 {
		switch {
		case g.D.Kind == "priority":
			do(t, g, "Pass")
		case g.D.Max == 2:
			if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
				t.Fatal(err)
			}
		default:
			answer(t, g, "Yes", "Serra Angel")
		}
	}
	want(t, "exiled cards", len(g.S.Players[0].Exile), 2)
	id := cardIn(t, g.S, "The Mimeoplasm").ID
	pt(t, g, id, 10, 10)
	if !g.Chars(id).Has(Flying) {
		t.Error("it does not fly")
	}
}

func TestEmrakul(t *testing.T) {
	g := table(t, side{field: many(13, "Island"), hand: []string{"Emrakul, the Promised End"}}, side{field: many(4, "Mountain"), hand: []string{"Lightning Bolt", "Hill Giant"}})
	pick(t, g, "Emrakul")
	settle(t, g)
	for g.S.Turn == 3 {
		answer(t, g, "Pass")
	}
	for g.S.Turn == 4 && g.S.Phase < Main1 {
		answer(t, g, "Pass")
	}
	want(t, "who decides Bob's turn", g.D.Player, 0)
	v := g.ViewFor(0, nil)
	seen := 0
	for _, id := range v.State.Players[1].Hand {
		if v.State.Cards[id].Def != "" {
			seen++
		}
	}
	want(t, "cards of Bob's that Ann sees", seen, len(v.State.Players[1].Hand))
	pick(t, g, "Lightning Bolt", "Bob")
	settle(t, g)
	lose(t, g, 1, 3)
	for g.S.Turn == 4 {
		answer(t, g, "Pass")
	}
	want(t, "the active player of Bob's extra turn", g.S.Active, 1)
	for g.S.Phase < Main1 {
		answer(t, g, "Pass")
	}
	if !offered(g, "Hill Giant") || g.D.Player != 1 {
		t.Errorf("Bob does not play the extra turn: %+v", g.D)
	}
	for g.S.Turn == 5 {
		answer(t, g, "Pass")
	}
	want(t, "the active player", g.S.Active, 0)
}

func TestPickAxe(t *testing.T) {
	g := table(t, side{field: cards(many(9, "Island"), []string{"Paleontologist's Pick-Axe", "Hill Giant"}), grave: []string{"Serra Angel", "Craw Wurm"}}, side{})
	pick(t, g, "Craft", "1", "Serra Angel")
	settle(t, g, "Hill Giant")
	want(t, "Angels", len(g.S.Players[0].Exile), 1)
	giant := cardIn(t, g.S, "Hill Giant")
	if !g.Chars(giant.ID).Is("Angel") {
		t.Errorf("the Giant is %v", g.Chars(giant.ID).Types)
	}
}

func TestIrencrag(t *testing.T) {
	g := table(t, side{field: cards(many(5, "Plains"), []string{"The Irencrag"}), hand: []string{"Isamaru, Hound of Konda"}}, side{})
	pick(t, g, "Isamaru")
	settle(t, g, "Yes")
	id := find(t, g, "The Irencrag")
	if !g.Chars(id).Is("Equipment") {
		t.Fatal("it is no Equipment")
	}
	pick(t, g, "Everflame")
	settle(t, g)
	pt(t, g, find(t, g, "Isamaru, Hound of Konda"), 5, 5)
}

func TestMimicVat(t *testing.T) {
	g := table(t, side{field: cards(many(5, "Mountain"), []string{"Mimic Vat"}), hand: []string{"Lightning Bolt", "Lightning Bolt"}}, side{field: []string{"Grizzly Bears", "Hill Giant"}})
	pick(t, g, "Lightning Bolt", "Grizzly Bears")
	settle(t, g, "Yes")
	want(t, "exiled Bears", count(g, Exile, "Grizzly Bears"), 1)
	h := change(g, func(*State) {})
	pick(t, h, "Mimic Vat")
	settle(t, h)
	has(t, h, "Grizzly Bears", Haste)
	pick(t, g, "Lightning Bolt", "Hill Giant")
	settle(t, g, "Yes")
	want(t, "exiled Bears", count(g, Exile, "Grizzly Bears"), 0)
	want(t, "exiled Giants", count(g, Exile, "Hill Giant"), 1)
}

func TestCoinOfMastery(t *testing.T) {
	g := table(t, side{field: []string{"Forest", "Sol Ring", "Coin of Mastery"}, hand: []string{"Ironroot Treefolk", "Centaur Courser"}}, side{})
	pick(t, g, "Centaur Courser")
	settle(t, g)
	pt(t, g, find(t, g, "Centaur Courser"), 5, 5)
}

func TestSoulStone(t *testing.T) {
	g := table(t, side{field: cards(many(7, "Swamp"), []string{"The Soul Stone", "Hill Giant"}), grave: []string{"Serra Angel"}}, side{})
	h := change(g, func(*State) {})
	pick(t, h, "The Soul Stone")
	settle(t, h)
	to(t, h, 5, Draw, "Serra Angel")
	want(t, "Angels", count(h, Battlefield, "Serra Angel"), 1)
	to(t, g, 5, Draw, "Serra Angel")
	want(t, "Angels without harnessing", count(g, Battlefield, "Serra Angel"), 0)
}

func TestTalent(t *testing.T) {
	g := table(t, side{field: cards(many(9, "Mountain")), hand: []string{"Alchemist's Talent", "Hill Giant"}}, side{})
	pick(t, g, "Alchemist's Talent")
	settle(t, g)
	want(t, "Treasures", count(g, Battlefield, "Treasure Token"), 2)
	pick(t, g, "Alchemist's Talent")
	settle(t, g)
	to(t, g, 5, Main1)
	pick(t, g, "Alchemist's Talent")
	settle(t, g)
	pick(t, g, "Hill Giant")
	settle(t, g)
	if n := count(g, Battlefield, "Treasure Token"); n < 2 {
		lose(t, g, 1, 4)
	}
}

func TestPreparedReanimateAndChannel(t *testing.T) {
	g := table(t, side{field: many(4, "Swamp"), hand: []string{"Grave Researcher"}, grave: many(3, "Grizzly Bears")}, side{})
	pick(t, g, "Grave Researcher")
	settle(t, g)
	to(t, g, 5, Main1)
	pick(t, g, "Reanimate")
	settle(t, g, "Grizzly Bears")
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 1)
	lose(t, g, 0, 2)
	g = table(t, side{field: many(2, "Forest"), hand: []string{"Channel"}}, side{})
	pick(t, g, "Channel")
	settle(t, g)
	pick(t, g, "Channel")
	want(t, "colourless mana", g.S.Players[0].Pool[5], 1)
	lose(t, g, 0, 1)
	to(t, g, 4, Main1)
	if offered(g, "Channel") {
		t.Error("Channel did not end")
	}
}

func TestJeskaiBaller(t *testing.T) {
	g := table(t, side{field: many(3, "Plains"), hand: []string{"Jeskai Baller"}}, side{})
	pick(t, g, "Jeskai Baller")
	settle(t, g)
	want(t, "Athletes", count(g, Battlefield, "Athlete Token"), 1)
	want(t, "exiled Ballers", count(g, Exile, "Jeskai Baller"), 1)
	to(t, g, 5, Draw, "Yes", "Jeskai Baller")
	want(t, "Athletes", count(g, Battlefield, "Athlete Token"), 2)
	want(t, "Ballers", count(g, Battlefield, "Jeskai Baller"), 1)
}

func TestProcessingPlant(t *testing.T) {
	g := table(t, side{hand: []string{"Processing Plant"}}, side{lib: []string{"Hill Giant"}})
	pick(t, g, "Processing Plant")
	settle(t, g)
	want(t, "exiled Giants", count(g, Exile, "Hill Giant"), 1)
	if !g.S.Cards[find(t, g, "Processing Plant")].Tapped {
		t.Error("it is untapped")
	}
	g = change(g, func(s *State) { // another one, next turn
		c := cardIn(t, s, "Plains")
		c.Def, c.Zone = "Processing Plant", Hand
		s.Players[0].Hand = append(s.Players[0].Hand, c.ID)
		s.Players[0].Library = slices.DeleteFunc(s.Players[0].Library, func(id int) bool { return id == c.ID })
		s.Players[0].LandsLeft = 1
	})
	pick(t, g, "Processing Plant")
	settle(t, g, "Yes")
	want(t, "Giants in the graveyard", count(g, Graveyard, "Hill Giant"), 1)
	untapped := 0
	for _, id := range g.S.Field {
		if !g.S.Cards[id].Tapped {
			untapped++
		}
	}
	want(t, "untapped Plants", untapped, 1)
}

func TestSafeHideout(t *testing.T) {
	g := table(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Maestros' Totally Safe Hideout"}}, side{})
	h := change(g, func(*State) {})
	pick(t, g, "Hideout")
	settle(t, g, "Yes")
	want(t, "Hideouts", count(g, Battlefield, "Maestros' Totally Safe Hideout"), 2)
	want(t, "Bears", count(g, Graveyard, "Grizzly Bears"), 1)
	pick(t, h, "Hideout")
	settle(t, h, "No")
	want(t, "Hideouts", count(h, Battlefield, "Maestros' Totally Safe Hideout"), 1)
}

func TestMagicalCity(t *testing.T) {
	city := "The Magical City, New"
	g := table(t, side{field: cards([]string{city}, many(4, "Forest")), hand: []string{"Isamaru, Hound of Konda"}}, side{})
	pick(t, g, "Isamaru")
	settle(t, g)
	want(t, "counters", g.S.Cards[find(t, g, city)].Counters["P1P1"], 1)
	pick(t, g, city)
	settle(t, g)
	pt(t, g, find(t, g, city), 2, 2)
	if !g.Chars(find(t, g, city)).Is("Land") {
		t.Error("it is no longer a land")
	}
}

func TestCommandLands(t *testing.T) {
	lands := []string{"Command Tower", "Command Mine", "Command Power Plant"}
	g := table(t, side{field: lands, hand: []string{"Craw Wurm", "Shivan Dragon"}}, side{})
	g = change(g, func(s *State) { s.Players[0].Identity = Green })
	do(t, g, "!Shivan Dragon")
	pick(t, g, "Craw Wurm") // seven mana from three lands
	settle(t, g)
	find(t, g, "Craw Wurm")
	g = table(t, side{field: lands[:2], hand: []string{"Craw Wurm", "Centaur Courser", "Grizzly Bears"}}, side{})
	g = change(g, func(s *State) { s.Players[0].Identity = Green })
	do(t, g, "!Craw Wurm", "!Centaur Courser", "Grizzly Bears")
}

func TestSecondCity(t *testing.T) {
	g := table(t, side{field: cards([]string{"Second City", "Second City"}), hand: []string{"Ornithopter", "Llanowar Elves", "Elvish Mystic"}}, side{})
	do(t, g, "!Llanowar Elves", "Ornithopter")
	settle(t, g)
	pick(t, g, "Llanowar Elves")
	settle(t, g)
	do(t, g, "!Elvish Mystic")
	want(t, "Pizzas", count(g, Battlefield, "Deep Dish Pizza Token"), 1)
}

// These need little more than to be cast.
func TestCubeCast(t *testing.T) {
	for name, land := range map[string]string{"Battle Angels of Tyr": "Plains", "Emporium Thopterist": "Island", "Fall from Favor": "Island", "Brave Meadowguard": "Mountain",
		"The Mightstone and Weakstone": "Island", "Emptiness": "Swamp", "Obosh, the Preypiercer": "Swamp", "Treat Trolley": "Plains", "Goben, Gene-Splice Savant": "Island",
		"A Trail of Teacups": "Forest", "Stitcher's Wings": "Island", "Emeritus of Ideation": "Island", "Yavimaya Bloomsage": "Forest"} {
		db := table(t, side{}, side{}).DB
		if db.Get(name).Name != name {
			t.Errorf("no %s", name)
			continue
		}
		g := table(t, side{field: cards(many(10, land), []string{"Grizzly Bears"}), hand: []string{name}, lib: many(20, "Hill Giant")}, side{field: []string{"Hill Giant"}})
		if !offered(g, name) {
			t.Errorf("%s is not offered", name)
			continue
		}
		pick(t, g, name)
		settle(t, g, "Yes")
		to(t, g, 6, Main1, "Yes")
	}
}
