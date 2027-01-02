package engine_test

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/engine"
)

// TestCards plays the cards of testdata/cards.txt. Each line is a card and what
// happens with it, written from what is printed on the card and not from its
// script, with parts divided by semicolons. A card may have several lines.
//
// First comes the table, on which Ann ("me") has the first main phase, with more
// than enough mana of every kind:
//
//	me field|hand|lib|grave A + B*3    lib is the library, its top card last,
//	                                   on 15 artifacts that do nothing
//	foe field|hand|lib|grave ...       the same for Bob
//	poor                               no mana but what the cards make
//	me|foe commander A                 a commander in the command zone
//
// The card itself is in Ann's hand unless it is named there. Then what is done:
//
//	do LABEL > CHOICE > A & B ~ WORD ~ WORD
//	         choose the options that contain those words, in turn, & for two
//	         of them together, and let
//	         everything resolve, with options that contain WORD where there are
//	         some. "do" by itself casts the card.
//	push ... the same, but leave it on the stack
//	foe do|push   as Bob, who gets priority first
//	pass     let the stack resolve, or with it empty, a step go by
//	wait     pass once, so that the other player has priority
//	rich     have plenty of mana again
//	attack   with everything, on to the second main phase
//	clash    the same, but the first block there can be is made
//	to PHASE [~ WORD]    go on to the next upkeep, draw, main, combat, end,
//	         or foe upkeep and so on for one in a turn of Bob's
//
// And what is true then, where the checks and the steps can take turns:
//
//	me|foe life|hand|lib|energy N      me|foe field|grave|exile CARD [N]
//	CARD is P/T    CARD has KEYWORD    CARD lacks KEYWORD
//	CARD counters KIND N               CARD tapped|untapped     CARD damage N
//	can LABEL      cannot LABEL        me|foe tokens N      me|foe pool WU2
//	can LABEL > TARGET, and cannot, which goes that far on a copy of the game
//	me|foe won
func TestCards(t *testing.T) { playAll(t, "testdata/cards.txt") }

// TestTry plays the lines of a file that is not part of the tests yet, and with
// -v says everything that is asked, which is how to find out what to answer:
//
//	CARDS=/path/to/lines.txt go test ./engine -run TestTry -v
func TestTry(t *testing.T) {
	f := os.Getenv("CARDS")
	if f == "" {
		t.Skip("CARDS is not set")
	}
	tell = testing.Verbose()
	playAll(t, f)
}

var tell bool // the questions, as they are answered

// TestRulings does the same for the official rulings on the cards. Above each
// line stands what the ruling says, shortened.
func TestRulings(t *testing.T) { playAll(t, "testdata/rulings.txt") }

func playAll(t *testing.T, file string) {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rank := map[string]int{}
	for i, n := range data.Commander().Popular {
		rank[n] = i + 1
	}
	seen := map[string]bool{}
	for i, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l == "" || l[0] == '#' {
			continue
		}
		parts := strings.Split(l, "; ")
		name := parts[0]
		seen[name] = true
		t.Run(strconv.Itoa(i+1)+" "+name, func(t *testing.T) { play(t, name, parts[1:]) })
	}
	top := 0
	for _, n := range data.Commander().Popular[:500] {
		if seen[n] {
			top++
		}
	}
	t.Logf("%d cards, %d of them among the 500 most popular", len(seen), top)
}

// filler is a card at the bottom of the libraries that nothing much looks for.
const filler = "Darksteel Relic"

func list(s string) (out []string) {
	for _, x := range strings.Split(s, " + ") {
		n := 1
		if a, b, ok := strings.Cut(x, "*"); ok {
			x = a
			n, _ = strconv.Atoi(b)
		}
		out = append(out, many(n, x)...)
	}
	return
}

func play(t *testing.T, name string, parts []string) {
	var sides [2]side
	poor, placed := false, false
	type lead struct {
		name string
		foe  bool
	}
	var leads []lead
	k := 0
	for ; k < len(parts); k++ {
		w := strings.SplitN(parts[k], " ", 3)
		if w[0] == "poor" {
			poor = true
			continue
		}
		if w[0] != "me" && w[0] != "foe" || len(w) < 3 || !slices.Contains([]string{"field", "hand", "lib", "grave", "commander"}, w[1]) {
			break
		}
		s := &sides[0]
		if w[0] == "foe" {
			s = &sides[1]
		}
		l := list(w[2])
		placed = placed || slices.Contains(l, name)
		switch w[1] {
		case "field":
			s.field = append(s.field, l...)
		case "hand":
			s.hand = append(s.hand, l...)
		case "lib":
			s.lib = l
		case "grave":
			s.grave = l
		case "commander":
			leads = append(leads, lead{w[2], w[0] == "foe"})
		}
	}
	if !placed {
		sides[0].hand = append([]string{name}, sides[0].hand...)
	}
	for i := range sides { // so that nobody runs out of cards
		sides[i].lib = append(many(12, filler), sides[i].lib...)
	}
	g := change(table(t, sides[0], sides[1]), func(s *State) {
		for p := range s.Players {
			for _, id := range s.Players[p].Library[:3] { // which table puts there
				s.Cards[id].Def = filler
			}
		}
	})
	if !poor {
		g = rich(g)
	}
	for _, l := range leads {
		g = change(g, func(s *State) {
			p := 0
			if l.foe {
				p = 1
			}
			id := len(s.Cards)
			s.Cards = append(s.Cards, Card{ID: id, Def: l.name, Owner: p, Ctrl: p, Base: p, Zone: CommandZone})
			s.Commanders = append(s.Commanders, Commander{ID: id})
			s.Players[p].Command = append(s.Players[p].Command, id)
			s.Players[p].Identity |= g.DB.Get(l.name).Identity()
		})
	}
	for ; k < len(parts); k++ {
		p := strings.TrimSpace(parts[k])
		if p == "rich" {
			g = rich(g)
		} else if !act(t, g, name, p) {
			look(t, g, name, p)
		}
		if t.Failed() {
			t.Logf("at %q", p)
			return
		}
	}
}

// act does what a part says, if it is something to do.
func act(t *testing.T, g *Game, name, p string) bool {
	t.Helper()
	if x, ok := strings.CutPrefix(p, "foe "); ok && (strings.HasPrefix(x, "do") || strings.HasPrefix(x, "push")) {
		for g.D != nil && g.D.Player != 1 {
			do(t, g, "Pass")
		}
		p = x
	}
	p, words, _ := strings.Cut(p, " ~ ")
	var say []string
	if words != "" {
		say = strings.Split(words, " ~ ")
	}
	verb, rest, _ := strings.Cut(p, " ")
	switch verb {
	case "do", "push":
		if rest == "" {
			rest = name
		} else if x, ok := strings.CutPrefix(rest, "> "); ok {
			rest = name + " > " + x
		}
		for _, x := range strings.Split(rest, " > ") {
			if !strings.Contains(x, " & ") {
				pick(t, g, x)
				continue
			}
			a := Answer{}
			for _, w := range strings.Split(x, " & ") {
				i := slices.IndexFunc(g.D.Options, func(o Option) bool { return strings.Contains(o.Label, w) })
				for j, o := range g.D.Options { // another of the same
					if slices.Contains(a.Picks, i) && strings.Contains(o.Label, w) && !slices.Contains(a.Picks, j) {
						i = j
					}
				}
				a.Picks = append(a.Picks, i)
			}
			if err := g.Submit(g.D.Player, a); err != nil {
				t.Fatalf("%s: %v", x, err)
			}
		}
		if verb == "do" {
			calm(t, g, say...)
		}
	case "pass":
		if len(g.S.Stack) == 0 {
			do(t, g, "Pass")
		}
		calm(t, g, say...)
	case "wait":
		do(t, g, "Pass")
	case "attack", "clash":
		for i := 0; i < 600 && g.D != nil && (g.S.Phase != Main2 || g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
			a := Answer{}
			switch g.D.Kind {
			case "priority":
				do(t, g, "Pass")
				continue
			case "attack":
				for k := range g.D.Options {
					a.Picks = append(a.Picks, k)
				}
			case "block":
				for _, o := range g.D.Options {
					if verb == "clash" && len(o.Can) > 0 && len(a.Pairs) == 0 {
						a.Pairs = [][2]int{{o.Ref.I, o.Can[0]}}
					}
				}
			default:
				reply(t, g, say...)
				continue
			}
			if err := g.Submit(g.D.Player, a); err != nil {
				t.Fatal(err)
			}
		}
	case "to":
		who := 0
		if x, ok := strings.CutPrefix(rest, "foe "); ok {
			rest, who = x, 1
		}
		ph, ok := map[string]Phase{"upkeep": Upkeep, "draw": Draw, "main": Main1, "combat": BeginCombat, "main2": Main2, "end": End}[rest]
		if !ok {
			t.Fatalf("no phase %q", rest)
		}
		turn := g.S.Turn
		if g.S.Active != who || g.S.Phase >= ph {
			turn += 1 + (g.S.Active+1+who)%2
		}
		g.SetFull(0, true)
		g.SetFull(1, true)
		for i := 0; i < 900 && g.D != nil && (g.S.Turn < turn || g.S.Phase != ph || g.D.Kind != "priority" || len(g.S.Stack) > 0); i++ {
			if g.D.Kind == "priority" {
				do(t, g, "Pass")
			} else {
				reply(t, g, say...)
			}
		}
		if g.S.Turn != turn || g.S.Phase != ph {
			t.Fatalf("stopped on turn %d in phase %d", g.S.Turn, g.S.Phase)
		}
	default:
		return false
	}
	return true
}

// calm answers questions until the stack is empty and a player has priority.
func calm(t *testing.T, g *Game, words ...string) {
	t.Helper()
	for i := 0; i < 200 && g.D != nil; i++ {
		if g.D.Kind != "priority" {
			reply(t, g, words...)
		} else if len(g.S.Stack) == 0 {
			return
		} else {
			do(t, g, "Pass")
		}
	}
	if g.D != nil {
		t.Fatalf("stuck at %q", g.D.Prompt)
	}
}

// reply answers a question: with an option for each of the words, as far as
// there is one, and otherwise with the first options. A search finds something.
func reply(t *testing.T, g *Game, words ...string) {
	t.Helper()
	d, a := g.D, Answer{}
	if tell {
		t.Logf("player %d is asked to %s: %q", d.Player, d.Kind, d.Prompt)
		for _, o := range d.Options {
			t.Log("   ", o.Label)
		}
	}
	if d.Kind != "attack" && d.Kind != "block" {
		for _, w := range words {
			if len(a.Picks) >= max(1, d.Max) {
				break
			}
			for k, o := range d.Options {
				if strings.Contains(o.Label, w) && !slices.Contains(a.Picks, k) {
					a.Picks = append(a.Picks, k)
					break
				}
			}
		}
	}
	if d.Any && len(a.Picks) == 0 && len(words) > 0 { // a card that is nowhere to be seen
		a.Name = words[0]
	}
	said := d.Prompt + " " + d.Text
	for _, o := range d.Options {
		said += " " + o.Label
	}
	if strings.Contains(said, "CARDNAME") || strings.Contains(said, "NICKNAME") || strings.Contains(said, "EFFECTSOURCE") || strings.Contains(said, "ORIGINALHOST") || strings.Contains(said, "ABILITY") {
		t.Fatalf("asked with a word that stands for something: %s", said)
	}
	lo := d.Min
	if d.Why == "search" && len(d.Options) > 0 && len(words) == 0 {
		lo = max(1, lo)
	}
	for k := 0; a.Name == "" && len(a.Picks) < lo && k < len(d.Options); k++ {
		if !slices.Contains(a.Picks, k) {
			a.Picks = append(a.Picks, k)
		}
	}
	if err := g.Submit(d.Player, a); err != nil {
		t.Fatalf("%s: %v (%v)", d.Prompt, err, a)
	}
}

// look checks what a part says is true.
func look(t *testing.T, g *Game, name, p string) {
	t.Helper()
	num := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatalf("cannot read %q", p)
		}
		return n
	}
	w := strings.Split(p, " ")
	who := slices.Index([]string{"me", "foe"}, w[0])
	switch {
	case w[0] == "can" || w[0] == "cannot":
		steps := strings.Split(strings.Join(w[1:], " "), " > ")
		if len(steps) > 1 { // tried on a copy: is the last thing among the choices?
			g = g.Fork()
		}
		n := options(g, steps[0])
		for i, x := range steps[:len(steps)-1] {
			if n == 0 {
				break
			}
			at := slices.IndexFunc(g.D.Options, func(o Option) bool { return strings.Contains(o.Label, x) })
			n = 0
			if err := g.Submit(g.D.Player, Answer{Picks: []int{at}}); err == nil && g.D != nil {
				n = options(g, steps[i+1])
			}
		}
		if (n > 0) != (w[0] == "can") {
			var have []string
			for _, o := range g.D.Options {
				have = append(have, o.Label)
			}
			t.Errorf("not so, with %q", have)
		}
	case who >= 0 && w[1] == "won":
		if !g.S.Over || g.S.Winner != who {
			t.Errorf("over %v, won by %d", g.S.Over, g.S.Winner)
		}
	case who >= 0 && len(w) >= 3:
		pl := &g.S.Players[who]
		switch w[1] {
		case "life":
			want(t, "life", pl.Life, num(w[2]))
		case "hand", "lib":
			if n, err := strconv.Atoi(w[2]); err == nil {
				want(t, w[1], len(map[string][]int{"hand": pl.Hand, "lib": pl.Library}[w[1]]), n)
				return
			}
			fallthrough
		case "field", "grave", "exile":
			n := 1
			if x, err := strconv.Atoi(w[len(w)-1]); err == nil {
				n, w = x, w[:len(w)-1]
			}
			card, got := strings.Join(w[2:], " "), 0
			z := map[string]Zone{"field": Battlefield, "grave": Graveyard, "exile": Exile, "hand": Hand, "lib": Library}[w[1]]
			for i := range g.S.Cards {
				c := &g.S.Cards[i]
				if c.Zone == z && g.DB.Get(c.Def).Name == card && (z == Battlefield && c.Ctrl == who || z != Battlefield && c.Owner == who) {
					got++
				}
			}
			want(t, p, got, n)
		case "tokens":
			n := 0
			for _, id := range g.S.Field {
				if c := g.S.Cards[id]; c.Token && c.Ctrl == who {
					n++
				}
			}
			want(t, "tokens", n, num(w[2]))
		case "pool":
			got := ""
			for i, c := range "WUBRGC" {
				got += strings.Repeat(string(c), pl.Pool[i])
			}
			for _, h := range pl.Held {
				got += "+" + strings.Repeat("WUBRGC"[h.C:h.C+1], h.N)
			}
			if got != w[2] && (got != "" || w[2] != "none") {
				t.Errorf("there is %q", got)
			}
		case "energy":
			want(t, "energy", pl.Counters["ENERGY"], num(w[2]))
		case "poison":
			want(t, "poison", pl.Poison, num(w[2]))
		default:
			t.Fatalf("cannot read %q", p)
		}
	default:
		i := slices.IndexFunc(w, func(x string) bool {
			return slices.Contains([]string{"is", "has", "lacks", "counters", "damage", "tapped", "untapped"}, x)
		})
		if i < 1 {
			t.Fatalf("cannot read %q", p)
		}
		id := find(t, g, strings.Join(w[:i], " "))
		c, x := g.Chars(id), strings.Join(w[i+1:], " ")
		switch w[i] {
		case "is":
			if a, b, ok := strings.Cut(x, "/"); ok {
				pt(t, g, id, num(a), num(b))
			} else if i := slices.Index([]string{"white", "blue", "black", "red", "green"}, x); i >= 0 {
				if c.Colors&(1<<i) == 0 {
					t.Errorf("it isn't %s", x)
				}
			} else if !c.Is(x) {
				t.Errorf("it is %v", c.Types)
			}
		case "has", "lacks":
			if got := slices.Contains(c.KW.Names(), x) || slices.Contains(c.Text, x); got != (w[i] == "has") {
				t.Errorf("it has %q", append(c.KW.Names(), c.Text...))
			}
		case "damage":
			want(t, p, g.S.Cards[id].Dmg, num(x))
		case "counters":
			if len(w) != i+3 {
				t.Fatalf("cannot read %q", p)
			}
			want(t, p, g.S.Cards[id].Counters[w[i+1]], num(w[i+2]))
		default:
			if g.S.Cards[id].Tapped != (w[i] == "tapped") {
				t.Errorf("it is not")
			}
		}
	}
}
