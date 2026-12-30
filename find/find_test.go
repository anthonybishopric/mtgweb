package find_test

import (
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/find"
)

func sets(n string) string {
	if n == "one" || n == "two" {
		return strings.ToUpper(n)
	}
	return ""
}

func card(t *testing.T, name string) *Card {
	t.Helper()
	c := data.Load()
	d := c.DB.Get(name)
	if c.Rarity[name] == "" {
		t.Fatalf("no card %q", name)
	}
	return New(d, c.Rarity[name])
}

func TestQueries(t *testing.T) {
	for _, x := range []struct{ q, yes, no string }{
		{"", "Forest|Fire", ""},
		{"llanowar elv", "Llanowar Elves", "Elvish Mystic"},
		{"instant draw", "Brainstorm", "Divination"},
		{`"destroy target creature"`, "Murder", "Shock"},
		{"-1/-1", "Black Sun's Zenith", "Shock"},
		{"t:elf", "Llanowar Elves", "Shock"},
		{`t:"legendary creature"`, "Krenko, Mob Boss", "Jace, the Mind Sculptor|Llanowar Elves"},
		{"t:elf or t:goblin", "Llanowar Elves|Krenko, Mob Boss", "Shock"},
		{"t:creature -t:elf", "Krenko, Mob Boss", "Llanowar Elves|Shock"},
		{"(t:elf or t:goblin) c:r", "Krenko, Mob Boss", "Llanowar Elves"},
		{"t:creature -(t:elf or t:goblin)", "Tarmogoyf", "Llanowar Elves|Krenko, Mob Boss"},
		{`o:"draw a card"`, "Think Twice", "Shock"},
		{"o:warp", "Nova Hellkite", "Shock"},
		{`o:"for its warp cost"`, "", "Nova Hellkite"}, // that is reminder text
		{`fo:"for its warp cost"`, "Nova Hellkite", ""},
		{`o:"~ deals 3 damage"`, "Lightning Bolt", "Shock"},
		{`o:"when ~ enters"`, "Nova Hellkite", "Shock"},
		{"c:r", "Shock|Boros Charm", "Murder|Sol Ring"},
		{"c=r", "Shock", "Boros Charm"},
		{"c:rw", "Boros Charm", "Shock"},
		{"c<=rw", "Boros Charm|Shock|Sol Ring", "Murder"},
		{"c:c", "Sol Ring|Forest", "Shock"},
		{"c:m", "Boros Charm", "Shock"},
		{"c>=2", "Boros Charm", "Shock"},
		{"c:ur", "Fire", "Shock"},
		{"c:white", "Boros Charm", "Shock"},
		{"id:boros", "Boros Charm|Shock|Sol Ring|Mountain", "Murder|Forest"},
		{"id<=wub", "Murder|Sol Ring", "Shock"},
		{"id=g", "Forest|Llanowar Elves", "Sol Ring"},
		{"produces:g", "Llanowar Elves|Forest|Birds of Paradise", "Sol Ring"},
		{"mv<=3", "Shock|Tarmogoyf", "Nova Hellkite"},
		{"mv=5", "Nova Hellkite", "Shock"},
		{"mv=4", "Fire", "Shock"},
		{"cmc:even", "Tarmogoyf", "Shock"},
		{"m:rr", "Nova Hellkite", "Shock|Boros Charm"},
		{"m:{3}{r}{r}", "Nova Hellkite", "Shock"},
		{"m=2u", "Divination", "Brainstorm"},
		{"m:{2/w}", "Spectral Procession", "Divination"},
		{"m:{g/p}", "Birthing Pod", "Llanowar Elves"},
		{"m:{x}", "Blaze", "Shock"},
		{"pow>=4", "Nova Hellkite", "Llanowar Elves|Shock"},
		{"pow<tou", "Nova Hellkite|Tarmogoyf", "Llanowar Elves"},
		{"pt=2", "Llanowar Elves", "Shock"},
		{"loy=3", "Jace, the Mind Sculptor", "Shock"},
		{"kw:flying", "Nova Hellkite", "Shock|Spectral Procession"},
		{"kw:landfall", "Lotus Cobra", "Shock"},
		{"kw:suspend", "Ancestral Vision", "Shock"},
		{"r:mythic", "Jace, the Mind Sculptor", "Shock"},
		{"r>=rare", "Jace, the Mind Sculptor|Nova Hellkite", "Shock"},
		{"is:commander", "Krenko, Mob Boss", "Llanowar Elves"},
		{"not:commander", "Llanowar Elves", "Krenko, Mob Boss"},
		{"is:hybrid", "Spectral Procession", "Birthing Pod|Nova Hellkite"},
		{"is:phyrexian", "Birthing Pod", "Spectral Procession"},
		{"is:vanilla", "Grizzly Bears", "Llanowar Elves"},
		{"is:split", "Fire", "Shock"},
		{"stomp", "Bonecrusher Giant", "Shock"},
		{"name:ice", "Fire", "Shock"},
		{`!"lightning bolt"`, "Lightning Bolt", "Shock"},
		{"!shock", "Shock", "Aftershock"},
		{"circle of protection: red", "Circle of Protection: Red", "Shock"},
		{"C:R T:Instant", "Shock", "Nova Hellkite"},
		// What somebody is still typing.
		{"t:elf or", "Llanowar Elves", "Shock"},
		{"(t:elf", "Llanowar Elves", "Shock"},
		{"t:elf o:", "Llanowar Elves", "Shock"},
		{`o:"add {g}`, "Llanowar Elves", "Shock"},
		{"t:elf -", "", "Shock"},
		{"t:elf )", "Llanowar Elves", "Shock"},
		{"t:", "Shock", ""},
	} {
		q, err := Parse(x.q, sets)
		if err != nil {
			t.Errorf("%s: %v", x.q, err)
			continue
		}
		for _, l := range []struct {
			names string
			want  bool
		}{{x.yes, true}, {x.no, false}} {
			for _, n := range strings.Split(l.names, "|") {
				if n != "" && q.Match(card(t, n)) != l.want {
					t.Errorf("%s finds %s: %v", x.q, n, !l.want)
				}
			}
		}
	}
}

func TestSets(t *testing.T) {
	a := card(t, "Shock")
	a.Sets = map[string]string{"ONE": "C", "TWO": "M"}
	for q, want := range map[string]bool{"s:one": true, "s:one r:c": true, "s:one r:m": false, "r:m e:two": true, "r:m": true, "r:u": false, "s:one -r:c": false, "(r:m) s:one": false, "-s:one": false,
		"(s:one or s:two) r:m": true} {
		if p, err := Parse(q, sets); err != nil || p.Match(a) != want {
			t.Errorf("%s: not %v, or %v", q, want, err)
		}
	}
}

func TestErrors(t *testing.T) {
	for q, want := range map[string]string{"usd<5": "prices", "wibble:x": "nothing that can be searched", "mv:lots": "wants a number", "c:q": "no color", "s:xyz": "not known", "is:cheap": "does not work",
		"o:/x/": "patterns", "t>elf": "does not go with", "m:{q}": "no mana cost", "f:modern": "allowed", strings.Repeat("(", 60) + "a": "brackets"} {
		if _, err := Parse(q, sets); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", q, err)
		}
	}
}

func TestNamed(t *testing.T) {
	c := card(t, "Llanowar Elves")
	for q, want := range map[string]bool{"llanowar elv": true, "llanowar t:elf": true, "elves": false, "t:elf": false, "llanowar or shock": false, "-llanowar": false} {
		if p, err := Parse(q, sets); err != nil || p.Named(c) != want {
			t.Errorf("%s: not %v, or %v", q, want, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{`(t:elf or -"x) c>=rg !a`, "-(-(", `o:"~`, "mv>pow", "m:{2/w}2x", "é:ß"} {
		f.Add(s)
	}
	db := data.Load().DB
	var l []*Card
	for _, n := range []string{"Fire", "Tarmogoyf", "Forest", "Delver of Secrets"} {
		l = append(l, New(db.Get(n), "C"))
	}
	f.Fuzz(func(t *testing.T, s string) {
		if q, err := Parse(s, sets); err == nil {
			for _, c := range l {
				q.Match(c)
			}
		}
	})
}
