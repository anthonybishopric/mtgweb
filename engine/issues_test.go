package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// tapped counts what a player has used.
func tapped(g *Game, p int) (n int) {
	for _, id := range g.S.Field {
		if c := g.S.Cards[id]; c.Tapped && c.Ctrl == p {
			n++
		}
	}
	return
}

// Effects that name who does something, and target a player besides.
func TestNamedAndTargeted(t *testing.T) {
	lib := many(9, "Island")
	lands := cards(many(3, "Plains"), many(5, "Island"), many(3, "Swamp"))
	for _, x := range []struct {
		name       string
		hand, foes int // cards afterwards
		life       int
	}{
		{"Secret Rendezvous", 3, 3, 20},
		{"Farsight Adept", 1, 1, 20},
		{"Borrowing 100,000 Arrows", 1, 0, 20},
		{"Kithkin Zealot", 0, 0, 21},
		{"Honorable Scout", 0, 0, 22},
	} {
		g := table(t, side{field: lands, hand: []string{x.name}, lib: lib}, side{field: []string{"Hill Giant"}, lib: lib})
		g = change(g, func(s *State) { cardIn(t, s, "Hill Giant").Tapped = true })
		pick(t, g, x.name)
		settle(t, g, "Bob", "Yes")
		want(t, x.name+": cards", len(g.S.Players[0].Hand), x.hand)
		want(t, x.name+": opponent's cards", len(g.S.Players[1].Hand), x.foes)
		want(t, x.name+": life", g.S.Players[0].Life, x.life)
		want(t, x.name+": opponent's life", g.S.Players[1].Life, 20)
	}
}

func TestIllegalRendezvous(t *testing.T) {
	g := table(t, side{field: many(3, "Plains"), hand: []string{"Secret Rendezvous"}, lib: many(5, "Island")},
		side{field: many(4, "Plains"), hand: []string{"Teferi's Protection"}, lib: many(5, "Island")})
	pick(t, g, "Secret Rendezvous")
	for g.D.Player == 0 {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g, "Bob")
		}
	}
	pick(t, g, "Teferi's Protection")
	settle(t, g)
	want(t, "cards of the caster", len(g.S.Players[0].Hand), 0)
	want(t, "cards of who has protection", len(g.S.Players[1].Hand), 0)
}

func TestGiveAway(t *testing.T) {
	g := table(t, side{field: []string{"Humble Defector"}, hand: []string{}, lib: many(5, "Island")}, side{})
	pick(t, g, "Humble Defector")
	settle(t, g, "Bob")
	want(t, "whose defector it is", g.S.Cards[find(t, g, "Humble Defector")].Ctrl, 1)
	want(t, "cards drawn", len(g.S.Players[0].Hand), 2)

	g = table(t, side{field: many(4, "Plains"), hand: []string{"Wedding Ring"}}, side{})
	pick(t, g, "Wedding Ring")
	settle(t, g, "Bob")
	want(t, "rings", count(g, Battlefield, "Wedding Ring"), 2)
}

// What the first or the second spell of a turn costs, whatever came before.
func TestNthSpellDiscounts(t *testing.T) {
	lands := cards(many(5, "Island"), many(5, "Mountain"), many(10, "Forest"))
	for _, x := range []struct {
		who, first string
		wurm       int // what Craw Wurm costs next
	}{
		{"Uthros Psionicist", "Lightning Bolt", 4},
		{"Uthros Psionicist", "Ornithopter", 4},
		{"Alisaie Leveilleur", "Ornithopter", 4},
		{"Highspire Bell-Ringer", "Grizzly Bears", 5},
		{"Radagast of Rhosgobel", "Lightning Bolt", 4}, // which was no creature spell
		{"Radagast of Rhosgobel", "Ornithopter", 6},
	} {
		g := table(t, side{field: cards(lands, []string{x.who}), hand: []string{x.first, "Craw Wurm", "Hill Giant"}}, side{field: []string{"Serra Angel"}})
		pick(t, g, x.first)
		settle(t, g, "Bob")
		n := tapped(g, 0)
		pick(t, g, "Craw Wurm")
		settle(t, g)
		want(t, x.who+" after "+x.first, tapped(g, 0)-n, x.wurm)
		n = tapped(g, 0)
		pick(t, g, "Hill Giant")
		settle(t, g)
		want(t, x.who+": the third spell", tapped(g, 0)-n, 4)
	}
}

func TestDiscountAfterCounter(t *testing.T) {
	g := table(t, side{field: cards(many(9, "Forest"), []string{"Uthros Psionicist"}), hand: []string{"Grizzly Bears", "Craw Wurm"}},
		side{field: many(2, "Island"), hand: []string{"Counterspell"}})
	pick(t, g, "Grizzly Bears")
	do(t, g, "Pass")
	pick(t, g, "Counterspell")
	settle(t, g, "Grizzly Bears")
	pick(t, g, "Craw Wurm")
	settle(t, g)
	want(t, "mana for both", tapped(g, 0), 2+4)
}

func TestDiscountOnX(t *testing.T) {
	g := table(t, side{field: cards(many(6, "Mountain"), []string{"Uthros Psionicist"}), hand: []string{"Ornithopter", "Blaze"}}, side{})
	pick(t, g, "Ornithopter")
	settle(t, g)
	pick(t, g, "Blaze", "7", "Bob") // {7}{R}, less {2}
	settle(t, g)
	lose(t, g, 1, 7)
	want(t, "mana", tapped(g, 0), 6)
}

// A spell that was kicked still was once it is gone.
func TestFirstKicked(t *testing.T) {
	g := table(t, side{field: cards(many(10, "Island"), []string{"Vine Gecko"}), hand: many(2, "Into the Roil"), lib: many(5, "Island")},
		side{field: many(2, "Hill Giant")})
	for i, total := range []int{3, 3 + 4} {
		pick(t, g, "Into the Roil")
		settle(t, g, "Hill Giant", "Yes")
		want(t, "mana after "+[]string{"one", "two"}[i], tapped(g, 0), total)
	}
}

func TestWarp(t *testing.T) {
	for _, n := range []string{"Bygone Colossus", "Nova Hellkite"} {
		g := table(t, side{field: cards(many(9, "Mountain")), hand: []string{n}, lib: many(9, "Mountain")}, side{lib: many(9, "Mountain")})
		pick(t, g, n+" (warp)")
		settle(t, g)
		want(t, "warped in", count(g, Battlefield, n), 1)
		to(t, g, 3, End)
		for g.S.Phase == End && g.S.Turn == 3 {
			if count(g, Exile, n) == 1 && options(g, n) > 0 {
				t.Errorf("%s can be cast in the turn it was exiled", n)
			}
			do(t, g, "Pass")
		}
		want(t, "exiled", count(g, Exile, n), 1)
		to(t, g, 5, Main1)
		want(t, "ways to cast it from exile", options(g, n), 1)
		pick(t, g, n)
		settle(t, g)
		to(t, g, 6, Main1)
		want(t, "there to stay", count(g, Battlefield, n), 1)
	}
}

// Those who watch are told what a planeswalker does, and to what.
func TestLoyaltyIsTold(t *testing.T) {
	g := board(t, side{field: cards(many(2, "Swamp"), many(2, "Forest")), hand: []string{"Vraska, Golgari Queen"}}, side{field: []string{"Grizzly Bears"}})
	pick(t, g, "Vraska")
	settle(t, g)
	pick(t, g, "Destroy target")
	for g.D.Kind != "priority" {
		pick(t, g, "Grizzly")
	}
	for _, e := range g.S.Events {
		if e.Mode == "Ability" {
			want(t, "targets", len(e.Cards), 1)
			if e.Text != "[−3] Destroy target nonland permanent with mana value 3 or less." {
				t.Errorf("told %q", e.Text)
			}
			return
		}
	}
	t.Error("nothing is told")
}

// The fourth counter counts, however many were there or come at once.
func TestFourthCounter(t *testing.T) {
	for doubled, casts := range map[string]int{"Mountain": 4, "Doubling Season": 2} {
		g := board(t, side{field: cards([]string{"Political Triumph", "Hill Giant", doubled}, many(8, "Forest")), hand: many(5, "Grizzly Bears"), lib: many(9, "Forest")}, side{})
		for n := 1; n <= casts; n++ {
			want(t, doubled+": still there", count(g, Battlefield, "Political Triumph"), 1)
			hand := len(g.S.Players[0].Hand)
			pick(t, g, "Grizzly Bears")
			settle(t, g)
			if n == casts {
				want(t, doubled+": drawn", len(g.S.Players[0].Hand), hand)
			}
		}
		want(t, doubled+": sacrificed", count(g, Graveyard, "Political Triumph"), 1)
		want(t, doubled+": +1/+1 counters", cardIn(t, g.S, "Hill Giant").Counters["P1P1"], map[string]int{"Mountain": 1, "Doubling Season": 2}[doubled])
	}
}

// "Whenever a counter is put on" is for each counter, "one or more" is not.
func TestEachCounter(t *testing.T) {
	for name, drawn := range map[string]int{"Fathom Mage": 2, "Lonis, Cryptozoologist": 0} {
		g := board(t, side{field: cards([]string{name, "Doubling Season"}, many(8, "Forest")), hand: []string{"Battlegrowth"}, lib: many(9, "Forest")}, side{})
		pick(t, g, "Battlegrowth")
		pick(t, g, name)
		settle(t, g)
		want(t, name+": counters", cardIn(t, g.S, name).Counters["P1P1"], 2)
		want(t, name+": drawn", len(g.S.Players[0].Hand), drawn)
	}
}

// Parameters of triggers that hardly any cards use, each of which was once misread.
func TestRareConditions(t *testing.T) {
	lands := cards(many(4, "Plains"), many(4, "Island"), many(4, "Mountain"), many(4, "Forest"), many(4, "Swamp"))
	lib := many(20, "Island")
	zone := func(g *Game, z Zone, name string) int { return count(g, z, name) }
	t.Run("The first enchantment spell, whatever was cast before it", func(t *testing.T) {
		g := board(t, side{field: cards([]string{"Tuvasa the Sunlit"}, lands, many(4, "Plains")), hand: []string{"Grizzly Bears", "Glorious Anthem", "Glorious Anthem"}, lib: lib}, side{})
		for i, name := range []string{"Grizzly Bears", "Glorious Anthem", "Glorious Anthem"} {
			pick(t, g, name)
			settle(t, g)
			want(t, "Tuvasa after "+name, len(g.S.Players[0].Hand), []int{2, 2, 1}[i])
		}
	})
	t.Run("Every card but the first of the draw step", func(t *testing.T) {
		for n, mine := range []string{"Island", "Howling Mine"} {
			g := board(t, side{field: []string{"Leela, Sevateem Warrior", mine}, lib: lib}, side{lib: lib})
			to(t, g, 4, Main1)
			want(t, "Leela and "+mine, cardIn(t, g.S, "Leela, Sevateem Warrior").Counters["P1P1"], n)
		}
	})
	t.Run("Only the first time each turn", func(t *testing.T) {
		g := board(t, side{field: cards([]string{"Erdwal Illuminator"}, lands), hand: many(2, "Thraben Inspector"), lib: lib}, side{})
		for i := range 2 {
			pick(t, g, "Thraben Inspector")
			settle(t, g)
			want(t, "clues", zone(g, Battlefield, "Clue Token"), 2+i)
		}
	})
	t.Run("Only what opponents play", func(t *testing.T) {
		for p, used := range []int{1, 0} {
			x := []side{{field: lands, hand: []string{"Grizzly Bears"}}, {}}
			x[p].field = cards(x[p].field, []string{"Uphill Battle"})
			g := board(t, x[0], x[1])
			pick(t, g, "Grizzly Bears")
			settle(t, g)
			want(t, "Uphill Battle", len(g.S.Field), 22)
			if c := cardIn(t, g.S, "Grizzly Bears"); c.Tapped != (used == 0) {
				t.Errorf("with Uphill Battle on side %d the bears are tapped: %v", p, c.Tapped)
			}
		}
	})
	t.Run("Only modular", func(t *testing.T) {
		g := board(t, side{field: cards([]string{"Zabaz, the Glimmerwasp", "Glorious Anthem", "Grizzly Bears"}, lands), hand: []string{"Battlegrowth", "Arcbound Worker", "Lightning Bolt"}}, side{})
		pick(t, g, "Battlegrowth", "Grizzly Bears")
		settle(t, g)
		want(t, "not modular", cardIn(t, g.S, "Grizzly Bears").Counters["P1P1"], 1)
		pick(t, g, "Arcbound Worker")
		settle(t, g)
		pick(t, g, "Lightning Bolt", "Arcbound Worker")
		settle(t, g, "Zabaz", "Yes")
		want(t, "modular", cardIn(t, g.S, "Zabaz, the Glimmerwasp").Counters["P1P1"], 2)
	})
	t.Run("Only an opponent's doing", func(t *testing.T) {
		g := board(t, side{field: cards([]string{"Merfolk Looter"}, lands), hand: []string{"Obstinate Baloth"}, lib: lib}, side{})
		pick(t, g, "Merfolk Looter")
		settle(t, g, "Obstinate Baloth")
		want(t, "own discard", zone(g, Graveyard, "Obstinate Baloth"), 1)
		g = board(t, side{field: lands, hand: []string{"Mind Rot"}}, side{hand: []string{"Obstinate Baloth", "Island"}})
		pick(t, g, "Mind Rot", "Bob")
		settle(t, g)
		want(t, "Bob's discard", zone(g, Battlefield, "Obstinate Baloth"), 1)
	})
	t.Run("The third die, not a die that shows three", func(t *testing.T) {
		g := board(t, side{field: cards([]string{"Resolute Veggiesaur"}, lands, many(4, "Island")), hand: many(4, "Contact Other Plane"), lib: lib}, side{})
		for i := range 4 {
			pick(t, g, "Contact Other Plane")
			settle(t, g)
			want(t, "dice", cardIn(t, g.S, "Resolute Veggiesaur").Counters["P1P1"], i/2)
		}
	})
	t.Run("Its own damage, not that of whatever attacks beside it", func(t *testing.T) {
		g := board(t, side{field: []string{"Spinneret and Spiderling", "Colossal Dreadmaw"}, lib: lib}, side{})
		attackAt(t, g, "Spinneret and Spiderling", "", "Colossal Dreadmaw", "")
		to(t, g, 4, Main1)
		want(t, "damage", g.S.Players[1].Life, 13)
		want(t, "Spinneret", zone(g, Exile, "Island"), 0)
	})
	t.Run("As it resolves, not when it is countered", func(t *testing.T) {
		for name, z := range map[string]Zone{"Island": Exile, "Counterspell": Graveyard} {
			g := board(t, side{field: cards([]string{"Goliath Daydreamer"}, lands), hand: []string{"Lightning Bolt", name}}, side{})
			g.SetFull(0, true)
			pick(t, g, "Lightning Bolt", "Bob")
			if name == "Counterspell" {
				for i := 0; i < 4 && len(g.S.Stack) > 0 && g.D.Player != 0; i++ {
					do(t, g, "Pass")
				}
				pick(t, g, "Counterspell")
				if g.D.Kind != "priority" {
					pick(t, g, "Lightning Bolt")
				}
			}
			settle(t, g)
			want(t, "Daydreamer and "+name, zone(g, z, "Lightning Bolt"), 1)
		}
	})
}

// What a creature was when it died counts, not the card in the graveyard.
func TestAsItDied(t *testing.T) {
	for _, x := range []struct {
		name string
		n    int
		got  func(g *Game) int
	}{
		{"Hangarback Walker", 3, func(g *Game) int { return count(g, Battlefield, "Thopter Token") }},
		{"Arcbound Ravager", 3, func(g *Game) int { return cardIn(t, g.S, "Ornithopter").Counters["P1P1"] }},
		{"Conclave Mentor", 6, func(g *Game) int { return g.S.Players[0].Life - 20 }}, // a 2/2, and the Anthem
	} {
		g := board(t, side{field: cards([]string{x.name, "Ornithopter", "Glorious Anthem"}, many(4, "Swamp")), hand: []string{"Murder"}}, side{})
		g = with(g, t, x.name, func(c *Card) { c.Counters = map[string]int{"P1P1": 3} })
		pick(t, g, "Murder", x.name)
		settle(t, g, "Yes")
		want(t, x.name, x.got(g), x.n)
	}
	// Modular creatures arrive with their counters.
	g := board(t, side{field: many(4, "Swamp"), hand: []string{"Arcbound Worker"}}, side{})
	pick(t, g, "Arcbound Worker")
	settle(t, g)
	want(t, "Arcbound Worker", count(g, Battlefield, "Arcbound Worker"), 1)
}

// "You" is whoever casts it, whatever and whoever it is aimed at.
func TestOpponentsLife(t *testing.T) {
	bob := side{full: true, field: cards(many(3, "Island"), many(3, "Mountain"), many(3, "Plains")), hand: []string{"Jeskai Revelation"}, lib: many(9, "Island")}
	g := board(t, side{field: many(3, "Mountain"), hand: []string{"Lightning Bolt"}, full: true}, bob)
	pick(t, g, "Lightning Bolt", "Bob")
	for g.D.Player != 1 {
		do(t, g, "Pass")
	}
	pick(t, g, "Jeskai Revelation", "Lightning Bolt", "Ann")
	settle(t, g)
	want(t, "Ann", g.S.Players[0].Life, 16)
	want(t, "Bob", g.S.Players[1].Life, 24)
}

// What dies with counters can hand them on, or not come back because of them.
func TestCountersOfTheDead(t *testing.T) {
	counters := func(g *Game, name string) int { return g.S.Cards[find(t, g, name)].Counters["P1P1"] }
	for _, x := range []struct{ card, land string }{{"Dockworker Drone", "Plains"}, {"Iron Apprentice", "Plains"}} {
		g := table(t, side{field: cards(many(5, "Swamp"), many(2, x.land), []string{"Hill Giant"}), hand: []string{x.card, "Murder"}}, side{})
		pick(t, g, x.card)
		settle(t, g)
		pick(t, g, "Murder", x.card)
		settle(t, g, "Hill Giant")
		want(t, x.card+" is dead", count(g, Graveyard, x.card), 1)
		want(t, "the counters of "+x.card, counters(g, "Hill Giant"), 1)
	}
	g := table(t, side{field: cards(many(5, "Swamp"), many(2, "Plains"), []string{"The Ozolith"}), hand: []string{"Dockworker Drone", "Murder"}}, side{})
	pick(t, g, "Dockworker Drone")
	settle(t, g)
	pick(t, g, "Murder", "Dockworker Drone")
	settle(t, g)
	want(t, "The Ozolith", counters(g, "The Ozolith"), 1)

	// Unstoppable Slasher comes back only without counters.
	for _, with := range []bool{false, true} {
		g := table(t, side{field: cards(many(6, "Swamp"), []string{"Forest", "Unstoppable Slasher"}), hand: []string{"Murder", "Battlegrowth"}}, side{})
		if with {
			pick(t, g, "Battlegrowth", "Unstoppable Slasher")
			settle(t, g)
			want(t, "the Slasher", counters(g, "Unstoppable Slasher"), 1)
		}
		pick(t, g, "Murder", "Unstoppable Slasher")
		settle(t, g)
		want(t, "Slashers that came back", count(g, Battlefield, "Unstoppable Slasher"), ternary(with, 0, 1))
	}
}

func ternary[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}

// Damage that can't be prevented goes through protection and prevention.
func TestSureDamage(t *testing.T) {
	g := rich(table(t, side{hand: []string{"Flames of the Blood Hand", "Lightning Bolt"}}, side{hand: []string{"Healing Salve"}, field: []string{"Grizzly Bears"}}))
	pick(t, g, "Flames of the Blood Hand", "Bob")
	do(t, g, "Pass")
	pick(t, g, "Healing Salve", "Prevent", "Bob")
	settle(t, g)
	want(t, "Bob, after the Flames", g.S.Players[1].Life, 16)
}

// A hand that is played revealed is seen by those who may look, as long as that lasts.
func TestRevealedHand(t *testing.T) {
	bob := side{hand: []string{"Shock"}}
	sees := func(g *Game, p int) bool { return g.ViewFor(p, nil).State.Cards[g.S.Players[1].Hand[0]].Def != "" }
	if g := board(t, side{}, bob); sees(g, 0) || !sees(g, 1) {
		t.Error("only Bob sees his own hand")
	}
	g := board(t, side{field: []string{"Telepathy"}, hand: []string{"Giant Growth"}}, bob)
	if !sees(g, 0) {
		t.Error("with Telepathy, his opponent sees it too")
	}
	if g.ViewFor(1, nil).State.Cards[g.S.Players[0].Hand[0]].Def != "" {
		t.Error("but Bob doesn't see the hand of whoever has it")
	}
}
