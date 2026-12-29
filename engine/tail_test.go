package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// More cards of the preconstructed decks, each with a rule that only few have.

func TestSkullbriar(t *testing.T) {
	for spell, x := range map[string]int{"Murder": 3, "Unsummon": 0} {
		g := rich(table(t, side{field: []string{"Skullbriar, the Walking Grave"}, hand: []string{spell}}, side{}))
		g = with(g, t, "Skullbriar, the Walking Grave", func(c *Card) { c.Counters = map[string]int{"P1P1": 3} })
		pick(t, g, spell)
		settle(t, g, "Skullbriar, the Walking Grave")
		for i := range g.S.Cards {
			if c := &g.S.Cards[i]; c.Def == g.DB.Get("Skullbriar, the Walking Grave").Key {
				want(t, "counters after "+spell, c.Counters["P1P1"], x)
			}
		}
	}
}

func TestEpochrasite(t *testing.T) {
	g := rich(table(t, side{field: []string{"Epochrasite"}, hand: []string{"Murder"}}, side{}))
	pick(t, g, "Murder")
	settle(t, g, "Epochrasite")
	want(t, "in exile", count(g, Exile, "Epochrasite"), 1)
	to(t, g, 5, Main1)
	want(t, "still there on the first upkeep", count(g, Exile, "Epochrasite"), 1)
	to(t, g, 9, Main1, "Epochrasite")
	id := find(t, g, "Epochrasite")
	pt(t, g, id, 4, 4)
	if !g.Chars(id).Has(Haste) {
		t.Error("it has no haste")
	}
}

func TestZada(t *testing.T) {
	g := rich(table(t, side{field: []string{"Zada, Hedron Grinder", "Grizzly Bears", "Hill Giant"}, hand: []string{"Giant Growth"}}, side{field: []string{"Serra Angel"}}))
	pick(t, g, "Giant Growth", "Zada, Hedron Grinder")
	settle(t, g)
	pt(t, g, find(t, g, "Zada, Hedron Grinder"), 6, 6)
	pt(t, g, find(t, g, "Grizzly Bears"), 5, 5)
	pt(t, g, find(t, g, "Hill Giant"), 6, 6)
	pt(t, g, find(t, g, "Serra Angel"), 4, 4)
}

func TestCleansingBeam(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Cleansing Beam"}}, side{field: []string{"Goblin Piker", "Grizzly Bears"}}))
	pick(t, g, "Cleansing Beam", "Goblin Piker")
	settle(t, g)
	want(t, "Goblin Piker", count(g, Graveyard, "Goblin Piker"), 1)
	want(t, "Grizzly Bears", count(g, Battlefield, "Grizzly Bears"), 1)
	want(t, "damage on Hill Giant", g.S.Cards[find(t, g, "Hill Giant")].Dmg, 2)
}

func TestSehtsTiger(t *testing.T) {
	g := rich(table(t, side{field: []string{"Prodigal Sorcerer"}}, side{hand: []string{"Seht's Tiger"}}))
	do(t, g, "Pass")
	pick(t, g, "Seht's Tiger")
	settle(t, g, "blue", "Blue")
	pick(t, g, "1 damage")
	for _, o := range g.D.Options {
		if o.Label == "Bob" {
			t.Error("a player with protection from blue can be the target")
		}
	}
}

func TestSelflessSquire(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}}, side{hand: []string{"Selfless Squire"}}))
	do(t, g, "Pass")
	pick(t, g, "Selfless Squire")
	settle(t, g)
	if g.S.Phase < Attackers {
		attackWith(t, g, "Hill Giant")
	}
	to(t, g, 3, End)
	want(t, "Bob's life", g.S.Players[1].Life, 20)
	want(t, "counters", counters(t, g, "Selfless Squire", "P1P1"), 3)
}

func TestBrimaz(t *testing.T) {
	g := table(t, side{field: []string{"Hill Giant"}}, side{field: []string{"Brimaz, King of Oreskos"}})
	attackWith(t, g, "Hill Giant")
	for g.D.Kind != "block" {
		do(t, g, "Pass")
	}
	if err := block(g, [2]int{find(t, g, "Brimaz, King of Oreskos"), find(t, g, "Hill Giant")}); err != nil {
		t.Fatal(err)
	}
	settle(t, g)
	want(t, "tokens", tokens(g), 1)
	want(t, "blockers", len(g.S.Attacks[0].Blockers), 2)
	to(t, g, 3, End)
	want(t, "Hill Giant", count(g, Graveyard, "Hill Giant"), 1)
}

func TestTreeOfPerdition(t *testing.T) {
	g := table(t, side{field: []string{"Tree of Perdition"}}, side{})
	pick(t, g, "Exchange", "Bob")
	settle(t, g)
	want(t, "Bob's life", g.S.Players[1].Life, 13)
	pt(t, g, find(t, g, "Tree of Perdition"), 0, 20)
}

func TestMagusOfTheBalance(t *testing.T) {
	g := rich(table(t, side{field: []string{"Magus of the Balance", "Forest"}, hand: []string{"Shock"}}, side{field: []string{"Island", "Island", "Hill Giant", "Serra Angel"}, hand: []string{"Shock", "Shock", "Shock"}}))
	pick(t, g, "Each player")
	settle(t, g)
	want(t, "Islands", count(g, Battlefield, "Island"), 1)
	want(t, "Bob's hand", hand(g, 1), 1)
	want(t, "creatures", count(g, Battlefield, "Hill Giant")+count(g, Battlefield, "Serra Angel"), 0)
}

func TestTragicArrogance(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Tragic Arrogance"}}, side{field: []string{"Serra Angel", "Grizzly Bears", "Sol Ring", "Forest"}}))
	pick(t, g, "Tragic Arrogance")
	settle(t, g, "Grizzly Bears", "Hill Giant", "Sol Ring")
	for n, x := range map[string]int{"Hill Giant": 1, "Serra Angel": 0, "Grizzly Bears": 1, "Sol Ring": 1, "Forest": 1} {
		want(t, n, count(g, Battlefield, n), x)
	}
}

func TestSlaughterTheStrong(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Slaughter the Strong"}}, side{field: []string{"Serra Angel", "Grizzly Bears", "Goblin Piker"}}))
	pick(t, g, "Slaughter the Strong")
	settle(t, g, "Hill Giant", "Grizzly Bears", "Goblin Piker")
	for n, x := range map[string]int{"Hill Giant": 1, "Serra Angel": 0, "Grizzly Bears": 1, "Goblin Piker": 1} {
		want(t, n, count(g, Battlefield, n), x)
	}
}

func TestOversimplify(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Oversimplify"}}, side{field: []string{"Serra Angel", "Grizzly Bears"}}))
	pick(t, g, "Oversimplify")
	settle(t, g)
	want(t, "tokens", tokens(g), 2)
	for _, id := range g.S.Field {
		if c := &g.S.Cards[id]; c.Token {
			want(t, "power", g.Chars(id).P, []int{3, 6}[c.Ctrl])
		}
	}
}

func TestFuriousRise(t *testing.T) {
	g := table(t, side{field: []string{"Furious Rise", "Serra Angel"}, lib: []string{"Forest", "Forest", "Forest", "Forest"}}, side{lib: []string{"Island", "Island", "Island"}})
	to(t, g, 4, Main1)
	want(t, "effects", len(g.S.Lasting), 1)
	to(t, g, 6, Main1)
	want(t, "effects after another turn", len(g.S.Lasting), 1)
	want(t, "in exile", count(g, Exile, "Forest"), 2)
}

func TestSemestersEnd(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Semester's End"}}, side{}))
	pick(t, g, "Semester's End", "Hill Giant")
	if g.D.Kind != "priority" {
		answer(t, g)
	}
	settle(t, g)
	want(t, "in exile", count(g, Exile, "Hill Giant"), 1)
	to(t, g, 4, Main1)
	pt(t, g, find(t, g, "Hill Giant"), 4, 4)
	want(t, "effects", len(g.S.Lasting), 0)
}

func TestGoblinWelder(t *testing.T) {
	g := table(t, side{field: []string{"Goblin Welder"}}, side{field: []string{"Sol Ring"}, grave: []string{"Darksteel Myr"}})
	pick(t, g, "Choose target artifact", "Sol Ring", "Darksteel Myr")
	settle(t, g)
	want(t, "Sol Ring", count(g, Graveyard, "Sol Ring"), 1)
	want(t, "Darksteel Myr", count(g, Battlefield, "Darksteel Myr"), 1)
}

func TestAvenMindcensor(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Rampant Growth"}, lib: []string{"Forest", "Shock", "Shock", "Shock", "Island"}}, side{field: []string{"Aven Mindcensor"}}))
	pick(t, g, "Rampant Growth")
	settleTo(t, g, "search")
	want(t, "cards to find", len(g.D.Options), 1)
}

func TestKaaliaOfTheVast(t *testing.T) {
	g := table(t, side{field: []string{"Kaalia of the Vast"}, hand: []string{"Serra Angel", "Hill Giant"}}, side{})
	attackWith(t, g, "Kaalia of the Vast")
	to(t, g, 3, End, "Serra Angel")
	want(t, "Bob's life", g.S.Players[1].Life, 14)
}

func TestGideonJura(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Gideon Jura"}, lib: []string{"Forest", "Forest"}}, side{field: []string{"Hill Giant"}, lib: []string{"Island", "Island"}}))
	pick(t, g, "Gideon Jura")
	settle(t, g)
	pick(t, g, "During target opponent", "Bob")
	settle(t, g)
	to(t, g, 4, End)
	want(t, "loyalty", counters(t, g, "Gideon Jura", "LOYALTY"), 5)
	want(t, "effects", len(g.S.Lasting), 1)
	to(t, g, 5, Main1)
	want(t, "effects on the next turn", len(g.S.Lasting), 0)
}

func TestDragonWhelp(t *testing.T) {
	for n, x := range map[int]int{3: 1, 4: 0} {
		g := rich(table(t, side{field: []string{"Dragon Whelp"}, lib: []string{"Forest"}}, side{lib: []string{"Island"}}))
		for range n {
			pick(t, g, "+1/+0")
			settle(t, g)
		}
		to(t, g, 4, Main1)
		want(t, "Dragon Whelp", count(g, Battlefield, "Dragon Whelp"), x)
	}
}

func TestRhoda(t *testing.T) {
	g := table(t, side{field: []string{"Rhoda, Geist Avenger", "Icy Manipulator", "Forest"}, lib: []string{"Forest"}}, side{field: []string{"Hill Giant", "Serra Angel"}, lib: []string{"Island"}})
	pick(t, g, "Tap target", "Serra Angel")
	settle(t, g)
	want(t, "counters", counters(t, g, "Rhoda, Geist Avenger", "P1P1"), 1)
}

func TestAshcloudPhoenix(t *testing.T) {
	g := rich(table(t, side{field: []string{"Ashcloud Phoenix"}, hand: []string{"Murder"}}, side{}))
	pick(t, g, "Murder")
	settle(t, g, "Ashcloud Phoenix")
	id := find(t, g, "Ashcloud Phoenix")
	pt(t, g, id, 2, 2)
	pick(t, g, "face up")
	settle(t, g)
	pt(t, g, id, 4, 1)
	want(t, "Bob's life", g.S.Players[1].Life, 18)
}

func TestHatefulEidolon(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hateful Eidolon", "Hill Giant"}, hand: []string{"Pacifism", "Holy Strength", "Murder"}, lib: []string{"Forest", "Forest", "Forest"}}, side{}))
	pick(t, g, "Pacifism", "Hill Giant")
	settle(t, g)
	pick(t, g, "Holy Strength", "Hill Giant")
	settle(t, g)
	pick(t, g, "Murder", "Hill Giant")
	settle(t, g)
	want(t, "cards", hand(g, 0), 2)
}

func TestIsolatedWatchtower(t *testing.T) {
	g := table(t, side{field: []string{"Isolated Watchtower", "Swamp", "Swamp"}, lib: []string{"Forest"}}, side{field: many(5, "Island")})
	pick(t, g, "Scry 1")
	settle(t, g, "Yes")
	want(t, "Forest", count(g, Battlefield, "Forest"), 1)
}

func TestAetherSnap(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}, hand: []string{"Aether Snap"}}, side{}))
	g = with(g, t, "Hill Giant", func(c *Card) { c.Counters = map[string]int{"P1P1": 2, "CHARGE": 1} })
	pick(t, g, "Aether Snap")
	settle(t, g)
	pt(t, g, find(t, g, "Hill Giant"), 3, 3)
	want(t, "charge counters", counters(t, g, "Hill Giant", "CHARGE"), 0)
}

func TestEverlastingTorment(t *testing.T) {
	g := rich(table(t, side{field: []string{"Everlasting Torment"}, hand: []string{"Shock"}}, side{field: []string{"Serra Angel"}}))
	pick(t, g, "Shock", "Serra Angel")
	settle(t, g)
	pt(t, g, find(t, g, "Serra Angel"), 2, 2)
}

func TestScytheSpecter(t *testing.T) {
	g := table(t, side{field: []string{"Scythe Specter"}}, side{hand: []string{"Hill Giant"}})
	attackWith(t, g, "Scythe Specter")
	to(t, g, 3, End)
	want(t, "Bob's life", g.S.Players[1].Life, 12)
}

func TestTimeLords(t *testing.T) {
	g := table(t, side{field: []string{"Gallifrey Council Chamber", "The Tenth Doctor", "Hill Giant"}}, side{})
	if !g.Chars(find(t, g, "The Tenth Doctor")).Is("Lord") {
		t.Error("the Tenth Doctor is no Time Lord")
	}
}

func TestPortRazer(t *testing.T) {
	g := table(t, side{field: []string{"Port Razer"}}, side{})
	attackWith(t, g, "Port Razer")
	to(t, g, 3, End)
	want(t, "Bob's life", g.S.Players[1].Life, 16) // there is another combat, but he has been attacked
}

func TestOKagachi(t *testing.T) {
	g := table(t, side{field: []string{"O-Kagachi, Vengeful Kami"}, lib: many(4, "Forest")}, side{field: []string{"Hill Giant", "Sol Ring"}, lib: many(4, "Island")})
	to(t, g, 4, BeginCombat)
	attackWith(t, g, "Hill Giant")
	to(t, g, 5, BeginCombat)
	attackWith(t, g, "O-Kagachi, Vengeful Kami")
	to(t, g, 5, End, "Sol Ring")
	want(t, "Sol Ring", count(g, Exile, "Sol Ring"), 1)
}

func TestMirrorMatch(t *testing.T) {
	g := rich(table(t, side{field: []string{"Hill Giant"}}, side{hand: []string{"Mirror Match"}}))
	attackWith(t, g, "Hill Giant")
	for g.S.Phase != Blockers || g.D.Player != 1 {
		do(t, g, "Pass")
	}
	pick(t, g, "Mirror Match")
	settle(t, g)
	want(t, "tokens", tokens(g), 1)
	want(t, "blockers", len(g.S.Attacks[0].Blockers), 1)
	to(t, g, 3, Main2)
	want(t, "Bob's life", g.S.Players[1].Life, 20)
	want(t, "Hill Giant", count(g, Graveyard, "Hill Giant"), 1)
	want(t, "tokens afterwards", tokens(g), 0)
}

func TestMantleOfTheAncients(t *testing.T) {
	g := rich(table(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Mantle of the Ancients"}, grave: []string{"Holy Strength", "Bonesplitter", "Overgrowth"}}, side{}))
	pick(t, g, "Mantle of the Ancients", "Grizzly Bears")
	settleTo(t, g, "target")
	want(t, "candidates", len(g.D.Options), 2)
	if err := g.Submit(0, Answer{Picks: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	settle(t, g)
	want(t, "Overgrowth", count(g, Graveyard, "Overgrowth"), 1)
	want(t, "back", count(g, Battlefield, "Holy Strength")+count(g, Battlefield, "Bonesplitter"), 2)
	pt(t, g, find(t, g, "Grizzly Bears"), 2+3+1+2, 2+3+2)
}

func TestMartyrsBond(t *testing.T) {
	g := rich(table(t, side{field: []string{"Martyr's Bond", "Grizzly Bears"}, hand: []string{"Murder"}}, side{field: []string{"Hill Giant", "Forest"}}))
	pick(t, g, "Murder", "Grizzly Bears")
	settle(t, g)
	want(t, "Hill Giant", count(g, Graveyard, "Hill Giant"), 1)
	want(t, "Forest", count(g, Battlefield, "Forest"), 1)
}

func TestSkullStorm(t *testing.T) {
	for n, x := range map[int]int{0: 10, 1: 20} { // half of twenty, or a creature
		b := side{}
		if n == 1 {
			b.field = []string{"Hill Giant"}
		}
		g := rich(table(t, side{hand: []string{"Skull Storm"}}, b))
		pick(t, g, "Skull Storm")
		settle(t, g)
		want(t, "Bob's life", g.S.Players[1].Life, x)
		want(t, "Ann's life", g.S.Players[0].Life, 20)
	}
}

func TestMirrorwingDragon(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Shock"}, field: []string{"Serra Angel"}}, side{field: []string{"Mirrorwing Dragon", "Goblin Piker"}}))
	pick(t, g, "Shock", "Mirrorwing Dragon")
	settle(t, g)
	want(t, "damage on Serra Angel", g.S.Cards[find(t, g, "Serra Angel")].Dmg, 2)
	want(t, "damage on Mirrorwing Dragon", g.S.Cards[find(t, g, "Mirrorwing Dragon")].Dmg, 2)
	want(t, "Goblin Piker", count(g, Battlefield, "Goblin Piker"), 1)
}

func TestGlowingOne(t *testing.T) {
	g := rich(table(t, side{field: []string{"Glowing One"}, hand: []string{"Tome Scour"}}, side{lib: []string{"Forest", "Shock", "Shock", "Forest", "Shock"}}))
	pick(t, g, "Tome Scour", "Bob")
	settle(t, g)
	want(t, "Ann's life", g.S.Players[0].Life, 23)
}

func TestKrarksThumb(t *testing.T) {
	won := 0
	for seed := range 40 {
		g := change(rich(table(t, side{field: []string{"Krark's Thumb", "Goblin Archaeologist"}}, side{field: []string{"Sol Ring"}})), func(s *State) { s.Rng = uint64(seed)*7919 + 1 })
		pick(t, g, "Flip a coin", "Sol Ring")
		settle(t, g)
		won += count(g, Graveyard, "Sol Ring")
	}
	if won < 24 || won > 36 {
		t.Errorf("won %d of 40 flips, want about 30", won)
	}
}

func TestOathOfDruids(t *testing.T) {
	g := table(t, side{field: []string{"Oath of Druids"}, lib: many(4, "Forest")}, side{field: []string{"Hill Giant"}, lib: []string{"Island", "Island", "Island"}})
	g = change(g, func(s *State) {
		id := len(s.Cards)
		s.Cards = append(s.Cards, Card{ID: id, Def: "Serra Angel", Zone: Library})
		l := s.Players[0].Library
		s.Players[0].Library = append(append([]int{}, l[:2]...), id, l[2], l[3])
	})
	to(t, g, 5, Main1, "Yes", "Bob")
	want(t, "Serra Angel", count(g, Battlefield, "Serra Angel"), 1)
}
