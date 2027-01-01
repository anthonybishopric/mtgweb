package engine_test

import (
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// Games of three and four players.

func full(sides ...side) []side {
	for i := range sides {
		sides[i].full = true
		sides[i].lib = many(20, "Plains")
	}
	return sides
}

// passes passes for whoever is asked until there is another decision, or the
// stack is empty and it is some player's turn to act.
func aim(t *testing.T, g *Game, words ...string) {
	t.Helper()
	for i := 0; i < 60 && g.D != nil && g.D.Kind != "priority"; i++ {
		answer(t, g, words...)
	}
}

// attackAt has creatures attack, each the player or thing named after it.
func attackAt(t *testing.T, g *Game, at ...string) {
	t.Helper()
	for g.D.Kind == "priority" {
		do(t, g, "Pass")
	}
	want(t, "attack decision for", g.D.Player, g.S.Active)
	var a Answer
	for i := 0; i < len(at); i += 2 {
		for k, o := range g.D.Options {
			if o.Label == at[i] {
				a.Picks = append(a.Picks, k)
			}
		}
	}
	if err := g.Submit(g.D.Player, a); err != nil {
		t.Fatal(err)
	}
	for g.D.Why == "defender" {
		who, _, _ := strings.Cut(g.D.Prompt, " attacks")
		for i := 0; i < len(at); i += 2 {
			if at[i] == who {
				do(t, g, at[i+1])
				break
			}
		}
	}
}

func lives(t *testing.T, g *Game, x ...int) {
	t.Helper()
	for p, n := range x {
		want(t, g.S.Players[p].Name+"'s life", g.S.Players[p].Life, n)
	}
}

func TestTurnOrder(t *testing.T) {
	g := round(t, full(side{}, side{}, side{}, side{})...)
	for turn := 4; turn < 12; turn++ {
		to(t, g, turn, Main1)
		want(t, "active player", g.S.Active, (turn-3)%4)
	}
	g.Concede(1)
	for turn, p := range map[int]int{12: 2} {
		to(t, g, turn, Main1)
		want(t, "active player", g.S.Active, p)
	}
	to(t, g, 14, Main1)
	want(t, "Ann follows Dan", g.S.Active, 0)
	to(t, g, 15, Main1)
	want(t, "and Cat follows Ann", g.S.Active, 2)
}

func TestAttackSeveral(t *testing.T) {
	g := round(t, full(side{field: []string{"Hill Giant", "Grizzly Bears", "Serra Angel"}}, side{field: []string{"Goblin Piker"}}, side{field: []string{"Runeclaw Bear"}})...)
	attackAt(t, g, "Hill Giant", "Bob", "Grizzly Bears", "Cat", "Serra Angel", "Cat")
	for g.D.Kind == "priority" {
		do(t, g, "Pass")
	}
	want(t, "first to block", g.D.Player, 1)
	want(t, "Bob's blockers", len(g.D.Options), 1)
	want(t, "attackers Bob can block", len(g.D.Options[0].Can), 1)
	if err := g.Submit(1, Answer{}); err != nil {
		t.Fatal(err)
	}
	want(t, "then", g.D.Player, 2)
	want(t, "attackers Cat can block", len(g.D.Options[0].Can), 1) // not the one in the air
	if err := g.Submit(2, Answer{Pairs: [][2]int{{find(t, g, "Runeclaw Bear"), find(t, g, "Grizzly Bears")}}}); err != nil {
		t.Fatal(err)
	}
	to(t, g, 3, Main2)
	lives(t, g, 20, 17, 16)
	want(t, "the bears", count(g, Graveyard, "Grizzly Bears")+count(g, Graveyard, "Runeclaw Bear"), 2)
}

func TestLeaving(t *testing.T) {
	g := rich(round(t, full(side{hand: []string{"Control Magic", "Shock"}, field: []string{"Pacifism"}}, side{field: []string{"Hill Giant", "Serra Angel"}}, side{field: []string{"Grizzly Bears"}})...))
	g = change(g, func(s *State) {
		on := cardIn(t, s, "Grizzly Bears")
		cardIn(t, s, "Pacifism").Att = &Ref{K: "c", I: on.ID, Z: on.Z}
		s.Players[1].Life = 2
	})
	pick(t, g, "Control Magic", "Serra Angel")
	settle(t, g)
	want(t, "who controls Serra Angel", g.S.Cards[find(t, g, "Serra Angel")].Ctrl, 0)
	pick(t, g, "Shock", "Bob")
	settle(t, g)
	if g.S.Over || !g.S.Players[1].Out {
		t.Fatal("the game should go on without Bob")
	}
	want(t, "Bob's cards", count(g, Battlefield, "Hill Giant")+count(g, Battlefield, "Serra Angel"), 0)
	want(t, "Control Magic", count(g, Graveyard, "Control Magic"), 1)
	g.Concede(0)
	if !g.S.Over {
		t.Error("the game should be over")
	}
	want(t, "winner", g.S.Winner, 2)

	// What somebody else has borrowed of a player who stays goes back to them.
	g = rich(round(t, full(side{hand: []string{"Control Magic"}}, side{field: []string{"Serra Angel"}}, side{})...))
	pick(t, g, "Control Magic", "Serra Angel")
	settle(t, g)
	g.Concede(0)
	want(t, "who controls Serra Angel", g.S.Cards[find(t, g, "Serra Angel")].Ctrl, 1)
	want(t, "the turn goes on with", g.D.Player, 1)
	to(t, g, 4, Main1)
	want(t, "active player", g.S.Active, 1)
}

func TestBothOthersLose(t *testing.T) {
	g := rich(round(t, full(side{hand: []string{"Earthquake"}, field: []string{"Hill Giant"}}, side{}, side{})...))
	g = change(g, func(s *State) { s.Players[0].Life, s.Players[1].Life, s.Players[2].Life = 30, 1, 1 })
	pick(t, g, "Earthquake", "2")
	settle(t, g)
	if !g.S.Over {
		t.Error("the game should be over")
	}
	want(t, "winner", g.S.Winner, 0)
}

func TestEachOpponent(t *testing.T) {
	g := rich(round(t, full(side{hand: []string{"Gray Merchant of Asphodel"}}, side{}, side{}, side{})...))
	pick(t, g, "Gray Merchant of Asphodel")
	settle(t, g)
	lives(t, g, 26, 18, 18, 18)
}

func TestOneOpponentIsChosen(t *testing.T) {
	g := rich(round(t, full(side{hand: []string{"Fact or Fiction"}}, side{}, side{}, side{})...))
	pick(t, g, "Fact or Fiction")
	do(t, g, "Pass", "Pass", "Pass", "Pass")
	want(t, "Ann chooses who", g.D.Player, 0)
	want(t, "opponents to choose from", len(g.D.Options), 3)
	do(t, g, "Cat")
	want(t, "who makes the piles", g.D.Player, 2)
}

func TestGoad(t *testing.T) {
	g := rich(round(t, full(side{hand: []string{"Disrupt Decorum"}}, side{field: []string{"Hill Giant"}}, side{}, side{})...))
	pick(t, g, "Disrupt Decorum")
	settle(t, g)
	to(t, g, 4, BeginCombat)
	do(t, g, "Pass", "Pass", "Pass", "Pass")
	if err := g.Submit(1, Answer{}); err != nil {
		t.Fatal(err)
	}
	want(t, "it attacks all the same, though not Ann", len(g.D.Options), 2)
	do(t, g, "Dan")
	to(t, g, 4, Main2)
	lives(t, g, 20, 20, 20, 17)
}

func TestMyriadAndMelee(t *testing.T) {
	g := round(t, full(side{field: []string{"Herald of the Host"}}, side{}, side{}, side{})...)
	attackAt(t, g, "Herald of the Host", "Cat")
	to(t, g, 3, Main2, "Yes")
	lives(t, g, 20, 16, 16, 16)
	want(t, "tokens left", tokens(g), 0)
	g = round(t, full(side{field: []string{"Wings of the Guard", "Grizzly Bears"}}, side{}, side{})...)
	attackAt(t, g, "Wings of the Guard", "Bob", "Grizzly Bears", "Cat")
	to(t, g, 3, Main2)
	lives(t, g, 20, 17, 18)
}

func TestDefendingPlayer(t *testing.T) {
	g := round(t, full(side{field: []string{"Ulamog's Crusher"}}, side{field: []string{"Forest", "Island"}}, side{field: []string{"Swamp", "Mountain"}})...)
	attackAt(t, g, "Ulamog's Crusher", "Cat")
	to(t, g, 3, Main2)
	want(t, "Bob's lands", count(g, Battlefield, "Forest")+count(g, Battlefield, "Island"), 2)
	want(t, "Cat's lands", count(g, Battlefield, "Swamp")+count(g, Battlefield, "Mountain"), 0)
}

func TestVoting(t *testing.T) {
	g := rich(round(t, full(side{hand: []string{"Plea for Power"}}, side{}, side{})...))
	pick(t, g, "Plea for Power")
	do(t, g, "Pass", "Pass", "Pass")
	for _, p := range []int{0, 1, 2} {
		want(t, "who votes", g.D.Player, p)
		do(t, g, g.D.Options[1].Label)
	}
	want(t, "Ann's hand", hand(g, 0), 3)
}

func TestSecrets(t *testing.T) {
	g := round(t, full(side{hand: []string{"Shock"}}, side{hand: []string{"Murder"}}, side{hand: []string{"Giant Growth"}})...)
	for p := range 3 {
		for _, c := range g.ViewFor(p, nil).State.Cards {
			if c.Zone == Hand && (c.Def != "") != (c.Owner == p) || c.Zone == Library && c.Def != "" {
				t.Errorf("player %d sees %+v", p, c)
			}
		}
	}
}

func TestFriendlyMulligan(t *testing.T) {
	seats := []Seat{{Name: "Ann", Deck: many(40, "Forest")}, {Name: "Bob", Deck: many(40, "Forest")}}
	db := round(t, side{}).DB
	g := NewGame(db, 3, seats, Friendly)
	first := g.S.Active
	do(t, g, "Free mulligan")
	do(t, g, "Mulligan") // the second one costs a card
	do(t, g, "Keep")
	want(t, "cards to put back", g.D.Min, 1)
	do(t, g, "Forest")
	do(t, g, "Free mulligan")
	do(t, g, "Keep")
	want(t, "the first hand", hand(g, first), 6)
	want(t, "the second hand", hand(g, 1-first), 7)
	if l := NewGame(db, 3, seats).D.Options[1].Label; l != "Mulligan" {
		t.Errorf("without the option there is a %q", l)
	}
}

func TestLongTableStart(t *testing.T) {
	g := NewGame(round(t, side{}).DB, 3, []Seat{{Name: "Ann", Deck: many(40, "Forest")}, {Name: "Bob", Deck: many(40, "Forest")}, {Name: "Cat", Deck: many(40, "Forest")}})
	first := g.S.Active
	want(t, "who decides first", g.D.Player, first)
	do(t, g, "Free mulligan")
	do(t, g, "Keep")
	want(t, "next", g.D.Player, (first+1)%3)
	do(t, g, "Keep", "Keep")
	to(t, g, 1, Main1)
	want(t, "cards, with a draw on the first turn", hand(g, first), 8)
}

// TestEachOther has an effect that reaches every opponent but the one who was hit.
func TestEachOther(t *testing.T) {
	g := round(t, full(side{field: []string{"Hydra Omnivore"}}, side{}, side{}, side{})...)
	attackAt(t, g, "Hydra Omnivore", "Bob")
	to(t, g, g.S.Turn, Main2)
	lives(t, g, 20, 12, 12, 12)
}

// What is dug out of a library goes to the player whose library it is (issue 37).
func TestWhoseLibrary(t *testing.T) {
	deck := func(land string) []string { return many(20, land) }
	for _, x := range []struct {
		on   string
		land string
		who  int
	}{{"Serra Angel", "Plains", 1}, {"Air Elemental", "Island", 2}, {"Hill Giant", "Forest", 0}} {
		g := rich(round(t, side{hand: []string{"Chaos Warp", "Act of Treason"}, field: []string{"Hill Giant"}, lib: deck("Forest")},
			side{field: []string{"Serra Angel"}, lib: deck("Plains")}, side{field: []string{"Air Elemental"}, lib: deck("Island")}))
		if x.who == 2 { // somebody else controls it by then
			pick(t, g, "Act of Treason", x.on)
			settle(t, g)
		}
		pick(t, g, "Chaos Warp", x.on)
		settle(t, g)
		lands := 0
		for id := range g.S.Cards {
			c := &g.S.Cards[id]
			if c.Zone == Battlefield && (c.Def == x.land || c.Def == x.on) { // the card itself may be on top again
				lands++
				want(t, "who controls "+c.Def, c.Ctrl, x.who)
			}
		}
		want(t, "what was put onto the battlefield for "+x.on, lands, 1)
	}
}
