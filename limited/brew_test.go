package limited_test

import (
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/limited"
)

func brewCard(n string) *Card { c := CardOf(data.Load().DB.Get(n), 0); return &c }

func TestReadList(t *testing.T) {
	names := NewNames(data.Load().Names)
	for name, x := range map[string]struct{ list, leads, deck, missing string }{
		"Moxfield": {"1 Atraxa, Praetors' Voice (2X2) 190 *F*\n1 Sol Ring (C21) 263\n2 Forest (M21) 274\n1 Fire // Ice (MH2) 290\n\nSIDEBOARD:\n1 Shock (M21) 159\n",
			"Atraxa, Praetors' Voice", "Sol Ring,Forest,Forest,Fire", ""},
		"plain, partners first": {"1 Thrasios, Triton Hero\n1 Tymna the Weaver\n1 Sol Ring\n1 Llanowar Elves", "Thrasios, Triton Hero,Tymna the Weaver", "Sol Ring,Llanowar Elves", ""},
		"Arena":                 {"About\nName My deck\n\nCommander\n1 Krenko, Mob Boss (DDT) 52\n\nDeck\n1 Goblin Guide\n10 Mountain (M21) 271", "Krenko, Mob Boss", "Goblin Guide" + strings.Repeat(",Mountain", 10), ""},
		"commander last":        {"1x Goblin Guide\n1x Shock\n\n1x Krenko, Mob Boss", "Krenko, Mob Boss", "Goblin Guide,Shock", ""},
		"Archidekt":             {"1x Krenko, Mob Boss (ddt) 52 [Commander{top}]\n1x Shock (m21) 159 [Burn] ^Have,#37d67a^\n1x Opt (xln) 65 [Maybeboard{noDeck}{noPrice},Draw]", "Krenko, Mob Boss", "Shock", ""},
		"headings":              {"COMMANDER: Krenko, Mob Boss\r\n// Creatures (1)\r\ngoblin guide\r\nInstants (1)\r\n1 SHOCK", "Krenko, Mob Boss", "Goblin Guide,Shock", ""},
		"what is not here":      {"1 Krenko, Mob Boss\n1 No Such Card (ABC) 1\n1 Lim-Dul's Vault", "Krenko, Mob Boss", "Lim-Dûl's Vault", "No Such Card"},
		"no commander":          {"1 Shock\n1 Krenko, Mob Boss", "", "Shock,Krenko, Mob Boss", ""},
	} {
		b := ReadList(x.list, "", names, brewCard)
		var leads []string
		for _, l := range b.Leads {
			leads = append(leads, l.Name)
		}
		if g := strings.Join(leads, ","); g != x.leads {
			t.Errorf("%s: led by %q", name, g)
		}
		if g := strings.Join(b.Deck, ","); g != x.deck {
			t.Errorf("%s: the deck is %q", name, g)
		}
		if g := strings.Join(b.Missing, ","); g != x.missing {
			t.Errorf("%s: missing %q", name, g)
		}
	}
	if b := ReadList("1 Forest (TRK) 312", "", names, brewCard); b.Sets["Forest"] != "TRK" {
		t.Errorf("the sets are %v", b.Sets)
	}
}

func TestPrecons(t *testing.T) {
	all := data.Commander().Precons
	if len(all) < 150 {
		t.Errorf("only %d precons", len(all))
	}
	for _, p := range all {
		if err := CheckBrew(p.Deck, p.Leads, brewCard); err != nil {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
}

func TestCheckBrew(t *testing.T) {
	p := data.Commander().Precons[0]
	check := func(want string, deck []string) {
		t.Helper()
		err := CheckBrew(deck, p.Leads, brewCard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, not %q", err, want)
		}
	}
	check("needs exactly 100", p.Deck[1:])
	check("more than 1 of Sol Ring", append([]string{"Sol Ring", "Sol Ring"}, p.Deck[2:]...))
	for n, k := range map[string]int{"Relentless Rats": 0, "Seven Dwarves": 7, "Nazgûl": 9, "Forest": 0, "Snow-Covered Forest": 0, "Sol Ring": 1} {
		if got := brewCard(n).Most; got != k {
			t.Errorf("a deck may have %d of %s, not %d", got, n, k)
		}
	}
}
