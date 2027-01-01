package engine_test

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/engine"
)

var (
	reminder = regexp.MustCompile(` ?\([^()]*\)`)
	worked   = regexp.MustCompile(`\[[^\]]*\]`)
	basics   = map[string]string{"W": "Plains", "U": "Island", "B": "Swamp", "R": "Mountain", "G": "Forest"}
	colors   = map[string]string{"W": "white", "U": "blue", "B": "black", "R": "red", "G": "green", "C": "colorless"}
)

// ruleLines are the lines of a card's text as TestLines matches them.
func ruleLines(d *CardDef) (out []string) {
	text := reminder.ReplaceAllString(d.Oracle, "")
	names := []string{d.Name}
	if a, _, ok := strings.Cut(d.Name, ","); ok {
		names = append(names, a)
	}
	for _, n := range append(names, "This land", "This creature", "This artifact", "This enchantment") {
		text = strings.ReplaceAll(text, n, "~")
	}
	for _, n := range []string{"this land", "this creature", "this artifact"} {
		text = strings.ReplaceAll(text, n, "~")
	}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return
}

type lineTest struct {
	kinds []string
	re    *regexp.Regexp
	then  string
}

func lineTests(t *testing.T) (out []lineTest, odd map[string]bool) {
	odd = map[string]bool{}
	b, err := os.ReadFile("testdata/lines.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || l[0] == '#' {
			continue
		}
		if n, ok := strings.CutPrefix(l, "! "); ok {
			odd[n] = true
			continue
		}
		kinds, rest, _ := strings.Cut(l, "/ ")
		re, then, ok := strings.Cut(rest, " => ")
		if !ok {
			t.Fatalf("cannot read %q", l)
		}
		x := lineTest{re: regexp.MustCompile("^" + re + "$"), then: then}
		if kinds != "" {
			x.kinds = strings.Split(kinds, ",")
		}
		out = append(out, x)
	}
	return
}

// fill puts a card and what a line of it says in the text of a test.
func (x lineTest) fill(d *CardDef, line string) string {
	s := x.then
	for i, g := range x.re.FindStringSubmatch(line) {
		s = strings.ReplaceAll(s, "$"+strconv.Itoa(i), g)
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "$P", d.P), "$T", d.T)
	s = worked.ReplaceAllStringFunc(s, func(e string) string {
		w := strings.Fields(e[1 : len(e)-1])
		switch w[0] {
		case "color":
			return colors[w[1]]
		case "basic":
			return w[1]
		case "other": // a basic land that is neither
			for _, c := range []string{"W", "U", "B", "R", "G"} {
				if !slices.Contains(w[1:], basics[c]) {
					return basics[c]
				}
			}
		case "mana":
			l := strings.Split(w[1], "")
			slices.SortFunc(l, func(a, b string) int { return strings.Index("WUBRGC", a) - strings.Index("WUBRGC", b) })
			return strings.Join(l, "")
		case "adds": // how the label of a source of several colours puts them
			l := strings.Split(w[1], "")
			slices.SortFunc(l, func(a, b string) int { return strings.Index("WUBRGC", a) - strings.Index("WUBRGC", b) })
			return "{" + strings.Join(l, "}/{") + "}"
		case "land":
			return basics[w[1]]
		case "letter":
			for l, c := range colors {
				if c == w[1] {
					return l
				}
			}
		case "unlike": // the word for a colour that isn't this one
			return ternaryWord(w[1] == "U", "green", "blue")
		case "not": // another colour
			return ternaryWord(w[1] == "blue", "green", "blue")
		case "title":
			for i := range w {
				w[i] = strings.ToUpper(w[i][:1]) + w[i][1:]
			}
			return strings.Join(w[1:], " ")
		case "zap":
			return map[string]string{"white": "Swords to Plowshares", "blue": "Unsummon", "black": "Murder", "red": "Flame Slash", "green": "Giant Growth"}[w[1]]
		}
		n, op := 0, 1
		for _, p := range regexp.MustCompile(`\d+|[+-]`).FindAllString(w[0], -1) {
			switch p {
			case "+":
				op = 1
			case "-":
				op = -1
			default:
				v, _ := strconv.Atoi(p)
				n += op * v
			}
		}
		return strconv.Itoa(n)
	})
	// "~" by itself is the card, and between spaces it is still what divides words.
	s = regexp.MustCompile(`(^|do |push |me field |foe field |me hand |foe hand |to |; |can |cannot |grave |exile |\+ )~`).ReplaceAllString(s, "${1}"+strings.ReplaceAll(d.Name, "$", "$$"))
	return strings.ReplaceAll(strings.ReplaceAll(s, d.Name+"~", "~"), " ~~ ", " ~ ")
}

// TestLines tries the lines that cards share on every card that has them.
func TestLines(t *testing.T) {
	db := data.Load().DB
	tests, odd := lineTests(t)
	only := os.Getenv("LINES") // a part of a card's name, or of a test
	full, some, runs := 0, 0, 0
	var names, left []string
	for n := range db.Cards {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		d := db.Get(n)
		if d.Token || d.Back || d.Oracle == "" || strings.Contains(n, "//+") || strings.HasSuffix(n, "//&") || strings.HasSuffix(n, "//p") || len(db.Validate(d)) > 0 {
			continue
		}
		lines, hits := ruleLines(d), 0
		for _, l := range lines {
			hit := false
			for k, x := range tests {
				if !x.re.MatchString(l) || len(x.kinds) > 0 && !slices.ContainsFunc(x.kinds, d.Is) {
					continue
				}
				if strings.Contains(x.then, "$P") && (!number(d.P) || !number(d.T)) || odd[n] || awkward(d, x.then) {
					continue
				}
				hit = true
				runs++
				s := x.fill(d, l)
				if only != "" && !strings.Contains(n+" "+s, only) {
					continue
				}
				t.Run(fmt.Sprint(n, " ", k), func(t *testing.T) {
					play(t, n, strings.Split(s, "; "))
					if t.Failed() {
						t.Logf("%s\n%s", l, s)
					}
				})
			}
			if hit {
				hits++
			}
		}
		if hits < len(lines) {
			left = append(left, n)
		}
		if hits == len(lines) {
			full++
		} else if hits > 0 {
			some++
		}
	}
	if f := os.Getenv("LEFT"); f != "" { // where to list the cards that need a test of their own
		os.WriteFile(f, []byte(strings.Join(left, "\n")), 0o644)
	}
	t.Logf("%d tests: all of the text of %d cards, and some of that of %d", runs, full, some)
}

func number(s string) bool { _, err := strconv.Atoi(s); return err == nil }

// awkward cards have something else on them that gets in the way of a test, such
// as more to pay. They need one of their own in cards.txt.
func awkward(d *CardDef, then string) bool {
	cast := strings.HasPrefix(then, "do") || strings.Contains(then, "; do; ") || strings.Contains(then, "; do >") || strings.Contains(then, "foe do ~") || strings.Contains(then, "push ~")
	if d.T == "0" || d.T == "*" && strings.Contains(d.Oracle, "pay any amount") || strings.Contains(d.Oracle, "LEVEL ") || strings.Contains(d.Oracle, "STATION") {
		return true
	}
	if cast && strings.Contains(then, "Hill Giant") && (d.Is("Creature") && d.Is("Enchantment") || !d.Is("Creature") && d.Is("Artifact") && !strings.Contains(d.Oracle, "\\nEquip {")) {
		return true
	}
	if cast && d.Is("Aura") && !d.Is("Creature") && !strings.Contains(then, "do >") {
		return true
	}
	for _, w := range []string{"s an additional cost", "Buyback", "Replicate", "Kicker", "Strive", "Spree", "Entwine", "Offspring", "Conspire"} {
		if cast && strings.Contains(d.Oracle, w) {
			return true
		}
	}
	return false
}
