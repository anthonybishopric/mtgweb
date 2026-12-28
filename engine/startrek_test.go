package engine_test

import (
	"slices"
	"strings"
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// change edits a position before it is played from.
func change(g *Game, f func(s *State)) *Game {
	s := g.S.Clone()
	f(s)
	return Resume(g.DB, Saved{Base: s})
}

func cardIn(t *testing.T, s *State, name string) *Card {
	t.Helper()
	for i := range s.Cards {
		if s.Cards[i].Def == name {
			return &s.Cards[i]
		}
	}
	t.Fatalf("no %s", name)
	return nil
}

// settle answers questions until the stack is empty and a player has priority:
// with the first option that contains one of the words, or else the first ones.
func settle(t *testing.T, g *Game, words ...string) {
	t.Helper()
	for i := 0; i < 100 && g.D != nil; i++ {
		if g.D.Kind == "priority" {
			if len(g.S.Stack) == 0 {
				return
			}
			do(t, g, "Pass")
			continue
		}
		answer(t, g, words...)
	}
	if g.D != nil {
		t.Fatalf("stuck at %q", g.D.Prompt)
	}
}

func answer(t *testing.T, g *Game, words ...string) {
	t.Helper()
	a := Answer{}
	for _, w := range words {
		for k, o := range g.D.Options {
			if strings.Contains(o.Label, w) && len(a.Picks) < max(1, g.D.Min) && !slices.Contains(a.Picks, k) {
				a.Picks = append(a.Picks, k)
			}
		}
	}
	for k := 0; len(a.Picks) < g.D.Min; k++ {
		if !slices.Contains(a.Picks, k) {
			a.Picks = append(a.Picks, k)
		}
	}
	if err := g.Submit(g.D.Player, a); err != nil {
		t.Fatalf("%s: %v", g.D.Prompt, err)
	}
}

// to plays on to a turn and phase, preferring some answers.
func to(t *testing.T, g *Game, turn int, ph Phase, words ...string) {
	t.Helper()
	g.SetFull(0, true)
	g.SetFull(1, true)
	for i := 0; i < 600 && g.D != nil && (g.S.Turn < turn || g.S.Phase != ph || g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
		if g.D.Kind == "priority" {
			do(t, g, "Pass")
		} else {
			answer(t, g, words...)
		}
	}
	if g.S.Turn != turn || g.S.Phase != ph {
		t.Fatalf("stopped on turn %d in phase %d", g.S.Turn, g.S.Phase)
	}
}

func offered(g *Game, part string) bool {
	return g.D != nil && slices.ContainsFunc(g.D.Options, func(o Option) bool { return strings.Contains(o.Label, part) })
}

func hand(g *Game, p int) int { return len(g.S.Players[p].Hand) }

func TestBeamMeUp(t *testing.T) {
	g := board(t, side{field: many(3, "Island"), grave: []string{"Open Communications"}}, side{field: []string{"Hill Giant"}})
	if offered(g, "Open Communications") {
		t.Error("beaming up without a creature of one's own is offered")
	}
	g = board(t, side{field: cards(many(3, "Island"), []string{"Grizzly Bears"}), grave: []string{"Open Communications"}}, side{})
	pick(t, g, "Open Communications")
	settle(t, g)
	want(t, "Bears in hand", count(g, Hand, "Grizzly Bears"), 1)
	want(t, "exiled spells", count(g, Exile, "Open Communications"), 1)
	want(t, "hand", hand(g, 0), 2)
}

func TestMarooned(t *testing.T) {
	g := board(t, side{field: cards(many(7, "Island"), []string{"Grizzly Bears"}), hand: []string{"Marooned"}, grave: []string{"Open Communications"}}, side{})
	if !offered(g, "Open Communications") {
		t.Fatal("beaming up is not offered")
	}
	pick(t, g, "Marooned")
	settle(t, g, "Grizzly Bears", "Yes")
	bears := find(t, g, "Grizzly Bears")
	if !g.S.Cards[bears].Tapped {
		t.Error("paying {3} did not tap the Bears")
	}
	if offered(g, "Open Communications") {
		t.Error("a marooned creature can be beamed up")
	}
	to(t, g, 5, Main1)
	if !g.S.Cards[find(t, g, "Grizzly Bears")].Tapped {
		t.Error("the marooned Bears untapped")
	}
}

func TestScotty(t *testing.T) {
	g := board(t, side{field: []string{"Mountain", "Scotty, Miracle Worker"}, grave: []string{"Lightning Bolt"}}, side{})
	if offered(g, "Lightning Bolt") {
		t.Error("Scotty can be beamed up")
	}
	g = board(t, side{field: []string{"Mountain", "Scotty, Miracle Worker", "Grizzly Bears"}, grave: []string{"Lightning Bolt", "Grizzly Bears"}}, side{})
	n := 0
	for _, o := range g.D.Options {
		if strings.Contains(o.Label, "(") {
			n++
		}
	}
	want(t, "cards to beam up for", n, 1)
	h := change(g, func(*State) {})
	to(t, h, 3, BeginCombat)
	if offered(h, "Lightning Bolt") {
		t.Error("beaming up outside the main phase is offered")
	}
	pick(t, g, "Lightning Bolt")
	settle(t, g, "Bob")
	want(t, "Bob's life", g.S.Players[1].Life, 17)
	want(t, "Bears in hand", count(g, Hand, "Grizzly Bears"), 1)
	want(t, "exiled Bolts", count(g, Exile, "Lightning Bolt"), 1)
	find(t, g, "Scotty, Miracle Worker")
}

func TestBounty(t *testing.T) {
	const ship = "H.M.S. Bounty, Unlikely Timeship"
	g := board(t, side{field: []string{ship, "Great Whale"}, lib: many(5, "Plains")}, side{lib: many(5, "Plains")})
	g = change(g, func(s *State) { cardIn(t, s, ship).Counters = map[string]int{"CHARGE": 8} })
	pt(t, g, find(t, g, ship), 3, 4)
	attackWith(t, g, ship)
	to(t, g, 3, Main2)
	want(t, "Bob's life", g.S.Players[1].Life, 17)
	want(t, "hand", hand(g, 0), 1)
	to(t, g, 4, Main1)
	want(t, "the player of the extra turn", g.S.Active, 0)
	attackWith(t, g, ship)
	to(t, g, 5, Main1)
	want(t, "the next player", g.S.Active, 1)
	want(t, "Bob's life", g.S.Players[1].Life, 14)
}

func TestUhura(t *testing.T) {
	g := board(t, side{field: many(3, "Island"), hand: []string{"Nyota Uhura, Communications"}}, side{field: many(4, "Mountain"), hand: []string{"Lightning Bolt", "Hill Giant"}})
	pick(t, g, "Nyota")
	settle(t, g, "1")
	to(t, g, 4, Main1)
	was := hand(g, 0)
	pick(t, g, "Hill Giant")
	settle(t, g)
	want(t, "cards after a spell of cost 4", hand(g, 0), was)
	to(t, g, 6, Main1)
	was = hand(g, 0)
	pick(t, g, "Lightning Bolt")
	settle(t, g, "Ann")
	want(t, "cards after a spell of cost 1", hand(g, 0), was+1)
}

func TestFirstContact(t *testing.T) {
	g := board(t, side{field: many(4, "Forest"), hand: many(2, "First Contact"), lib: cards(many(5, "Lightning Bolt"), []string{"Grizzly Bears", "Shock", "Shock"})}, side{})
	pick(t, g, "First Contact")
	settle(t, g, "Grizzly Bears", "Yes")
	want(t, "life after the first spell", g.S.Players[0].Life, 22)
	want(t, "Bears in hand", count(g, Hand, "Grizzly Bears"), 1)
	want(t, "graveyard", len(g.S.Players[0].Grave), 4)
	pick(t, g, "First Contact")
	settle(t, g)
	want(t, "life after the second", g.S.Players[0].Life, 22)
}

func TestAllGoodThings(t *testing.T) {
	for _, c := range []struct {
		first string
		life  int
	}{{"Plains", 30}, {"Lightning Bolt", 20}} {
		g := board(t, side{field: cards(many(3, "Forest"), many(2, "Island")), hand: []string{"All Good Things . . .", "Lightning Bolt"}, lib: many(12, "Plains")}, side{lib: many(6, "Plains")})
		pick(t, g, "All Good Things")
		settle(t, g, c.first)
		want(t, "exiled cards", len(g.S.Players[0].Exile), 1)
		to(t, g, 9, Main1, "Plains")
		want(t, "exiled cards", len(g.S.Players[0].Exile), 3)
		want(t, "life", g.S.Players[0].Life, c.life)
		want(t, "finished sagas", count(g, Graveyard, "All Good Things . . ."), 1)
	}
}

func TestCityOnTheEdge(t *testing.T) {
	g := board(t, side{field: cards(many(3, "Plains"), many(2, "Swamp"), []string{"Grizzly Bears"}), hand: []string{"The City on the Edge of Forever"}, lib: many(9, "Plains")},
		side{field: []string{"Hill Giant"}, lib: many(9, "Plains")})
	pick(t, g, "The City")
	settle(t, g)
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 0)
	to(t, g, 5, Main1)
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 0)
	want(t, "Giants after Bob's turn", count(g, Battlefield, "Hill Giant"), 0)
	want(t, "Bob's life", g.S.Players[1].Life, 18)
	to(t, g, 7, Main1, "Yes")
	want(t, "Ann's life", g.S.Players[0].Life, 23) // -2, then +5 for the Human
	want(t, "Bears before the next untap step", count(g, Battlefield, "Grizzly Bears"), 0)
	to(t, g, 9, Main1)
	want(t, "Bears", count(g, Battlefield, "Grizzly Bears"), 1)
	want(t, "Giants", count(g, Battlefield, "Hill Giant"), 1)
}

func TestSaboteur(t *testing.T) {
	g := board(t, side{field: many(5, "Island"), hand: []string{"Dominion Saboteur"}}, side{field: []string{"Scotty, Miracle Worker"}})
	g = change(g, func(s *State) {
		cardIn(t, s, "Scotty, Miracle Worker").Counters = map[string]int{"P1P1": 2, "CHARGE": 1}
	})
	pick(t, g, "Dominion Saboteur")
	settle(t, g, "Yes", "Scotty")
	id := cardIn(t, g.S, "Dominion Saboteur").ID
	c := g.S.Cards[id]
	want(t, "+1/+1 counters", c.Counters["P1P1"], 2)
	want(t, "charge counters", c.Counters["CHARGE"], 1)
	want(t, "counters on the original", cardIn(t, g.S, "Scotty, Miracle Worker").Counters["P1P1"], 2)
	pt(t, g, id, 4, 5)
	if ch := g.Chars(id); ch.Is("Legendary") || !ch.Is("Artificer") {
		t.Errorf("the copy is %v", ch.Types)
	}
	if n := c.Notes; n != nil && len(n.Mem) > 0 {
		t.Error("it still remembers the original")
	}
}

func TestMindMeld(t *testing.T) {
	g := board(t, side{field: many(3, "Island"), hand: []string{"Vulcan Mind-Meld"}, lib: []string{"Lightning Bolt"}},
		side{field: []string{"Swamp"}, lib: []string{"Hill Giant", "Grizzly Bears", "Forest"}})
	pick(t, g, "Vulcan Mind-Meld")
	settle(t, g, "Bob")
	want(t, "Ann's exiled cards", len(g.S.Players[0].Exile), 1)
	want(t, "Bob's exiled cards", len(g.S.Players[1].Exile), 2)
	bolt, bears := cardIn(t, g.S, "Lightning Bolt").ID, cardIn(t, g.S, "Grizzly Bears").ID
	for p, sees := range [2][2]string{{"", "Grizzly Bears"}, {"Lightning Bolt", ""}} {
		v := g.ViewFor(p, nil).State
		if v.Cards[bolt].Def != sees[0] || v.Cards[bears].Def != sees[1] {
			t.Errorf("player %d sees %q and %q", p, v.Cards[bolt].Def, v.Cards[bears].Def)
		}
	}
	if offered(g, "Lightning Bolt") {
		t.Error("Ann may play the card that Bob exiled")
	}
	pick(t, g, "Forest")
	settle(t, g)
	pick(t, g, "Grizzly Bears") // with two Islands
	settle(t, g)
	want(t, "who has the Bears", g.S.Cards[find(t, g, "Grizzly Bears")].Ctrl, 0)
	to(t, g, 4, Main1)
	pick(t, g, "Lightning Bolt") // with a Swamp
	settle(t, g, "Ann")
	want(t, "Ann's life", g.S.Players[0].Life, 17)
}

func borg(t *testing.T, g *Game, name string, p, x int) {
	t.Helper()
	id := find(t, g, name)
	c := g.Chars(id)
	pt(t, g, id, p, x)
	want(t, "its controller", g.S.Cards[id].Ctrl, 0)
	want(t, "its counters", g.S.Cards[id].Counters["P1P1"], 1)
	if !c.Is("Borg") || !c.Is("Artifact") || !c.Is("Creature") || c.Is("Angel") || c.Is("Bear") {
		t.Errorf("it is %v", c.Types)
	}
}

func TestAssimilate(t *testing.T) {
	g := board(t, side{field: []string{"Death Is Irrelevant"}}, side{grave: []string{"Serra Angel"}})
	to(t, g, 4, Main1, "Serra Angel")
	borg(t, g, "Serra Angel", 5, 5)
	if !g.Chars(find(t, g, "Serra Angel")).Has(Indestructible) {
		t.Error("it is not indestructible")
	}
}

func TestBorgCube(t *testing.T) {
	g := board(t, side{field: cards(many(3, "Plains"), many(3, "Swamp"), []string{"Ornithopter"}), hand: []string{"Borg Cube"}, lib: many(5, "Plains")},
		side{field: []string{"Grizzly Bears", "Hill Giant"}, lib: many(5, "Plains")})
	pick(t, g, "Borg Cube") // affinity makes it cost 6
	settle(t, g, "Grizzly Bears")
	want(t, "exiled Bears", count(g, Exile, "Grizzly Bears"), 1)
	g = change(g, func(s *State) { cardIn(t, s, "Borg Cube").Counters = map[string]int{"CHARGE": 12} })
	to(t, g, 5, Main1)
	attackWith(t, g, "Borg Cube")
	settle(t, g, "Hill Giant", "Grizzly Bears")
	borg(t, g, "Grizzly Bears", 3, 3)
	want(t, "exiled Giants", count(g, Exile, "Hill Giant"), 0)
	if !g.Chars(find(t, g, "Grizzly Bears")).Has(Flying) {
		t.Error("the assimilated Bears do not fly")
	}
}

func TestMBenga(t *testing.T) {
	const doc = "Dr. Joseph M'Benga"
	g := board(t, side{field: cards(many(4, "Plains"), []string{doc, "Hill Giant"}), hand: []string{"Pure Energy"}}, side{field: []string{"Sickle Ripper"}})
	attackWith(t, g, "Hill Giant")
	for g.D.Kind == "priority" {
		do(t, g, "Pass")
	}
	if err := block(g, [2]int{find(t, g, "Sickle Ripper"), find(t, g, "Hill Giant")}); err != nil {
		t.Fatal(err)
	}
	to(t, g, 3, Main2)
	giant := find(t, g, "Hill Giant")
	want(t, "-1/-1 counters that Bob put", g.S.Cards[giant].Counters["M1M1"], 2)
	if !g.Chars(giant).Has(Hexproof) || g.Chars(find(t, g, doc)).Has(Hexproof) {
		t.Error("only the Giant should have hexproof")
	}
	pick(t, g, "Pure Energy")
	settle(t, g, "M'Benga")
	want(t, "+1/+1 counters that Ann put", g.S.Cards[find(t, g, doc)].Counters["P1P1"], 4)
}

func TestDathon(t *testing.T) {
	const saga = "All Good Things . . ."
	g := board(t, side{field: cards(many(5, "Tropical Island"), many(2, "Forest"), []string{"Dathon, His Heart Open"}), hand: []string{saga, "Plains"}, lib: many(9, "Plains")}, side{})
	pick(t, g, "All Good Things")
	settle(t, g)
	want(t, "Bob's life", g.S.Players[1].Life, 18)
	want(t, "hand", hand(g, 0), 3) // the Plains, one from Dathon, two from the Saga, less one exiled
	id := find(t, g, saga)
	want(t, "lore", g.S.Cards[id].Counters["LORE"], 1)
	pick(t, g, "Dathon, His Heart Open:")
	settle(t, g, "All Good Things")
	want(t, "lore", g.S.Cards[id].Counters["LORE"], 2)
	want(t, "hand after chapter II", hand(g, 0), 4)
}

// Vorinclex doubles what its controller puts and halves what the other puts.
func TestWhoPutsCounters(t *testing.T) {
	g := board(t, side{field: cards(many(3, "Plains"), []string{"Vorinclex, Monstrous Raider"}), hand: []string{"Pure Energy"}}, side{field: many(6, "Forest"), hand: []string{"Triskelion"}})
	pick(t, g, "Pure Energy")
	settle(t, g, "Vorinclex")
	want(t, "Ann's", g.S.Cards[find(t, g, "Vorinclex, Monstrous Raider")].Counters["P1P1"], 4)
	to(t, g, 4, Main1)
	pick(t, g, "Triskelion")
	settle(t, g)
	want(t, "Bob's, of three", g.S.Cards[find(t, g, "Triskelion")].Counters["P1P1"], 1)
}
