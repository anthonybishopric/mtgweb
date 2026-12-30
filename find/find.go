// Package find looks for cards in the language of Scryfall's search, see
// https://scryfall.com/docs/syntax, as far as the cards here have what it asks for.
package find

import (
	"errors"
	"fmt"
	"math/bits"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

// Card is what can be asked about a card.
type Card struct {
	Def      *engine.CardDef
	Plain    string // its name, see limited.Plain
	Identity uint8
	Rarity   string            // C, U, R, M, S or L, if it is in none of the sets
	Sets     map[string]string // the rarity in each set that it is in, by code
	Banned   bool              // in Commander
	text     string            // all that can be read on it, in lower case
}

// New reads a card, so that it is found quickly.
func New(d *engine.CardDef, rarity string) *Card {
	c := &Card{Def: d, Plain: limited.Plain(d.Name), Identity: d.Identity(), Rarity: rarity, Sets: map[string]string{}, text: textOf(d)}
	if d.Alt != nil {
		c.text += " " + textOf(d.Alt)
	}
	return c
}

// Query is what somebody looks for.
type Query struct {
	test  func(*Card) bool
	name  string // the plain words, as in Card.Plain; cards whose names start so come first
	Empty bool
}

func (q *Query) Match(c *Card) bool { return q.test(c) }

// Named reports whether a card's name starts with the words of the query.
func (q *Query) Named(c *Card) bool { return q.name != "" && strings.HasPrefix(c.Plain, q.name) }

// Sets finds the code of a set by its code or name, or "".
type Sets func(name string) string

// node is a part of a query. One of a set lends it to the rarities beside it.
type node struct {
	test   func(*Card) bool
	set    string
	rarity func(set string) func(*Card) bool
	words  []string // these are only words, and those beside each other belong together
}

type token struct {
	kind   byte // ( ) or, - for not, or w for a word
	key    string
	op     string
	value  string
	quoted bool
}

var term = regexp.MustCompile(`^([a-z]+)(:|!=|<=|>=|=|<|>)`)

// scan splits a query up. A quotation that does not end does so at the end.
func scan(s string) (out []token) {
	quoted := func() (string, bool) {
		if s == "" || s[0] != '"' {
			return "", false
		}
		v, rest, _ := strings.Cut(s[1:], `"`)
		s = rest
		return v, true
	}
	word := func(stop string) string {
		n := strings.IndexAny(s, stop)
		if n < 0 {
			n = len(s)
		}
		w := s[:n]
		s = s[n:]
		return w
	}
	depth := 0
	for {
		s = strings.TrimLeftFunc(s, unicode.IsSpace)
		if s == "" {
			return
		}
		switch {
		case s[0] == '(':
			out, s = append(out, token{kind: '('}), s[1:]
			depth++
			continue
		case s[0] == ')':
			s = s[1:]
			if depth > 0 {
				out = append(out, token{kind: ')'})
				depth--
			}
			continue
		case s[0] == '-' && len(s) > 1 && !strings.ContainsRune("0123456789x -", rune(s[1])): // -1/-1 is a word
			out, s = append(out, token{kind: '-'}), s[1:]
			continue
		}
		if v, ok := quoted(); ok {
			out = append(out, token{kind: 'w', value: v, quoted: true})
			continue
		}
		if s[0] == '!' && len(s) > 1 {
			s = s[1:]
			v, ok := quoted()
			if !ok {
				v = word(" )")
			}
			out = append(out, token{kind: 'w', key: "name", op: "=", value: v})
			continue
		}
		if m := term.FindStringSubmatch(s); m != nil {
			rest := s[len(m[0]):]
			if rest != "" && !unicode.IsSpace(rune(rest[0])) || keys[m[1]] != nil { // or else it is a word that ends in a colon
				s = rest
				t := token{kind: 'w', key: m[1], op: m[2]}
				if t.value, t.quoted = quoted(); !t.quoted {
					t.value = word(" )\n\t")
				}
				out = append(out, t)
				continue
			}
		}
		w := word(" )\n\t")
		switch w {
		case "or":
			out = append(out, token{kind: '|'})
		case "and":
			out = append(out, token{kind: 'w', key: "and"})
		default:
			out = append(out, token{kind: 'w', value: w})
		}
	}
}

// Parse reads a query. What is not finished yet is left out, as somebody may
// still be typing it.
func Parse(s string, sets Sets) (*Query, error) {
	p := parser{in: scan(strings.ToLower(strings.NewReplacer("“", `"`, "”", `"`, "’", "'", "−", "-").Replace(s))), sets: sets}
	n, err := p.any()
	if err != nil {
		return nil, err
	}
	q := &Query{test: func(*Card) bool { return true }, Empty: n == nil}
	if n != nil {
		q.test = n.test
	}
	q.name = limited.Plain(strings.Join(p.words, " "))
	return q, nil
}

type parser struct {
	in    []token
	sets  Sets
	words []string // that are not in brackets, nor denied
	depth int
}

func (p *parser) next() byte {
	if len(p.in) == 0 {
		return 0
	}
	return p.in[0].kind
}

// any reads alternatives. It returns nil if there is nothing.
func (p *parser) any() (*node, error) {
	var l []*node
	for {
		n, err := p.all()
		if err != nil {
			return nil, err
		}
		if n != nil {
			l = append(l, n)
		}
		if p.next() != '|' {
			break
		}
		p.in, p.words = p.in[1:], nil // there is no one name to look for
		p.depth++
		defer func() { p.depth-- }()
	}
	switch len(l) {
	case 0:
		return nil, nil
	case 1:
		return l[0], nil
	}
	return &node{test: func(c *Card) bool { return slices.ContainsFunc(l, func(n *node) bool { return n.test(c) }) }}, nil
}

// all reads what has to be true together.
func (p *parser) all() (*node, error) {
	var l []*node
	for k := p.next(); k != 0 && k != '|' && k != ')'; k = p.next() {
		n, err := p.one()
		if err != nil {
			return nil, err
		}
		if n == nil {
			continue
		}
		if len(l) > 0 && n.words != nil && l[len(l)-1].words != nil {
			n = wordsNode(append(l[len(l)-1].words, n.words...))
			l = l[:len(l)-1]
		}
		l = append(l, n)
	}
	if len(l) == 0 {
		return nil, nil
	}
	set := ""
	for _, n := range l {
		if n.set != "" {
			set = n.set
		}
	}
	var tests []func(*Card) bool
	for _, n := range l {
		if n.rarity != nil && set != "" {
			tests = append(tests, n.rarity(set))
		} else {
			tests = append(tests, n.test)
		}
	}
	n := &node{set: set, test: func(c *Card) bool {
		return !slices.ContainsFunc(tests, func(f func(*Card) bool) bool { return !f(c) })
	}}
	if len(l) == 1 {
		n.rarity = l[0].rarity
	}
	return n, nil
}

func (p *parser) one() (*node, error) {
	t := p.in[0]
	p.in = p.in[1:]
	switch t.kind {
	case '-':
		if k := p.next(); k == 0 || k == '|' || k == ')' {
			return nil, nil
		}
		p.depth++
		n, err := p.one()
		p.depth--
		if n == nil || err != nil {
			return nil, err
		}
		out := &node{test: func(c *Card) bool { return !n.test(c) }}
		if n.rarity != nil {
			out.rarity = func(set string) func(*Card) bool {
				f := n.rarity(set)
				return func(c *Card) bool { return !f(c) }
			}
		}
		return out, nil
	case '(':
		if p.depth++; p.depth > 40 {
			return nil, errors.New("that is too many brackets")
		}
		n, err := p.any()
		p.depth--
		if p.next() == ')' {
			p.in = p.in[1:]
		}
		if n != nil {
			n = &node{test: n.test, set: n.set, rarity: n.rarity}
		}
		return n, err
	}
	if t.key == "and" && t.op == "" || t.value == "" {
		return nil, nil
	}
	if t.key == "" {
		if p.depth == 0 {
			p.words = append(p.words, t.value)
		}
		if t.quoted {
			return &node{test: func(c *Card) bool { return strings.Contains(c.text, t.value) }}, nil
		}
		return wordsNode([]string{t.value}), nil
	}
	f := keys[t.key]
	if f == nil {
		if why, ok := missing[t.key]; ok {
			return nil, fmt.Errorf("“%s” does not work here: %s", t.key+t.op, why)
		}
		return nil, fmt.Errorf("“%s” is nothing that can be searched for", t.key+t.op)
	}
	return f(p, t)
}

// textOf is all that can be read on a face.
func textOf(d *engine.CardDef) string {
	return strings.ToLower(d.Name + " " + strings.Join(d.Types, " ") + " " + d.Oracle)
}

// wordsNode finds cards that are named so, or that have all the words somewhere.
func wordsNode(words []string) *node {
	name := limited.Plain(strings.Join(words, " "))
	return &node{words: words, test: func(c *Card) bool {
		if name != "" && strings.Contains(c.Plain, name) {
			return true
		}
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(c.text, w) })
	}}
}

func eachFace(c *Card, f func(*engine.CardDef) bool) bool {
	return f(c.Def) || c.Def.Alt != nil && f(c.Def.Alt)
}

// ---- what can be asked

type ask func(p *parser, t token) (*node, error)

var keys map[string]ask

// missing is what Scryfall knows and this does not.
var missing = map[string]string{}

func init() {
	keys = map[string]ask{}
	add := func(names string, f ask) {
		for _, n := range strings.Fields(names) {
			keys[n] = f
		}
	}
	add("name n", askName)
	add("type t", askText(func(d *engine.CardDef) string { return strings.Join(d.Types, " ") }))
	add("oracle o", askText(func(d *engine.CardDef) string { return reminder.ReplaceAllString(d.Oracle, "") }))
	add("fulloracle fo", askText(func(d *engine.CardDef) string { return d.Oracle }))
	add("keyword kw", askKeyword)
	add("color colors c", askColor)
	add("identity id ci commander", askIdentity)
	add("produces", askProduces)
	add("mana m", askMana)
	for n := range numbers {
		add(n, askNumber)
	}
	add("rarity r", askRarity)
	add("set s edition e", askSet)
	add("is", askIs)
	add("not", func(p *parser, t token) (*node, error) {
		n, err := askIs(p, t)
		if err != nil {
			return nil, err
		}
		return &node{test: func(c *Card) bool { return !n.test(c) }}, nil
	})
	for names, why := range map[string]string{
		"format f legal banned restricted":                       "every card here is allowed in the kind of deck you are building",
		"usd eur tix cheapest":                                   "prices are not known",
		"artist a flavor ft watermark wm border frame stamp new": "only one printing of each card is known",
		"year date cn number block b st game in lang language":   "only one printing of each card is known",
		"order direction dir unique display prefer sort":         "the cards most played always come first",
		"function otag oracletag art atag arttag cube":           "Scryfall's own tags and lists are not known",
	} {
		for _, n := range strings.Fields(names) {
			missing[n] = why
		}
	}
}

var reminder = regexp.MustCompile(`\([^)]*\)`)

func only(t token, ops string) error {
	if !slices.Contains(strings.Fields(ops), t.op) {
		return fmt.Errorf("“%s” does not go with “%s”; try “%s:”", t.op, t.key, t.key)
	}
	if strings.HasPrefix(t.value, "/") && len(t.value) > 1 && !t.quoted {
		return errors.New("patterns between slashes do not work here")
	}
	return nil
}

func bad(t token) error { return fmt.Errorf("“%s” does not go with “%s”", t.value, t.key+t.op) }

func askName(_ *parser, t token) (*node, error) {
	if err := only(t, ": = !="); err != nil {
		return nil, err
	}
	n := limited.Plain(t.value)
	is := func(c *Card) bool {
		return c.Plain == n || c.Def.Alt != nil && (limited.Plain(c.Def.Alt.Name) == n || c.Plain+limited.Plain(c.Def.Alt.Name) == n)
	}
	switch t.op {
	case "=":
		return &node{test: is}, nil
	case "!=":
		return &node{test: func(c *Card) bool { return !is(c) }}, nil
	}
	return &node{test: func(c *Card) bool {
		return strings.Contains(c.Plain, n) || c.Def.Alt != nil && strings.Contains(limited.Plain(c.Def.Alt.Name), n)
	}}, nil
}

func askText(of func(*engine.CardDef) string) ask {
	return func(_ *parser, t token) (*node, error) {
		if err := only(t, ": ="); err != nil {
			return nil, err
		}
		own := strings.Contains(t.value, "~")
		return &node{test: func(c *Card) bool {
			return (own || strings.Contains(c.text, t.value)) && eachFace(c, func(d *engine.CardDef) bool {
				v := t.value
				if own {
					v = strings.ReplaceAll(v, "~", strings.ToLower(d.Name))
				}
				text := strings.ToLower(of(d))
				return strings.Contains(text, v) || own && strings.Contains(text, strings.ReplaceAll(t.value, "~", "this creature"))
			})
		}}, nil
	}
}

func askKeyword(_ *parser, t token) (*node, error) {
	if err := only(t, ": ="); err != nil {
		return nil, err
	}
	// Words such as landfall are only in the text.
	in, err := regexp.Compile(`(?m)(?:^|[,;] |• )` + regexp.QuoteMeta(t.value) + `(?:$|[,;]| ?—| [{0-9]| \()`)
	if err != nil {
		return nil, bad(t)
	}
	return &node{test: func(c *Card) bool {
		return eachFace(c, func(d *engine.CardDef) bool {
			return slices.ContainsFunc(d.Keywords, func(k string) bool {
				k, _, _ = strings.Cut(k, ":")
				return strings.EqualFold(k, t.value)
			}) || strings.Contains(c.text, t.value) && in.MatchString(strings.ToLower(d.Oracle))
		})
	}}, nil
}

// ---- numbers

func compare(a int, op string, b int) bool {
	switch op {
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	case "!=":
		return a != b
	}
	return a == b
}

func stat(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	s, _, _ = strings.Cut(s, "+") // 1+* is at least 1
	n, _ := strconv.Atoi(s)       // and * is 0
	return n, true
}

func manaValue(d *engine.CardDef) int {
	n := d.Cost.CMC()
	if d.AltMode == "Split" && d.Alt != nil {
		n += d.Alt.Cost.CMC()
	}
	return n
}

var numbers = func() map[string]func(d *engine.CardDef) (int, bool) {
	out := map[string]func(d *engine.CardDef) (int, bool){}
	for names, f := range map[string]func(d *engine.CardDef) (int, bool){
		"mv cmc manavalue": func(d *engine.CardDef) (int, bool) { return manaValue(d), !d.Back },
		"power pow":        func(d *engine.CardDef) (int, bool) { return stat(d.P) },
		"toughness tou":    func(d *engine.CardDef) (int, bool) { return stat(d.T) },
		"powtou pt": func(d *engine.CardDef) (int, bool) {
			p, ok := stat(d.P)
			t, _ := stat(d.T)
			return p + t, ok
		},
		"loyalty loy": func(d *engine.CardDef) (int, bool) { return stat(d.Loyalty) },
	} {
		for _, n := range strings.Fields(names) {
			out[n] = f
		}
	}
	return out
}()

func askNumber(_ *parser, t token) (*node, error) {
	f := numbers[t.key]
	if t.value == "even" || t.value == "odd" {
		if err := only(t, ": ="); err != nil {
			return nil, err
		}
		odd := t.value == "odd"
		return &node{test: func(c *Card) bool {
			return eachFace(c, func(d *engine.CardDef) bool { n, ok := f(d); return ok && n%2 != 0 == odd })
		}}, nil
	}
	g := numbers[t.value]
	if g == nil {
		n, err := strconv.Atoi(t.value)
		if err != nil {
			return nil, fmt.Errorf("“%s” wants a number, not “%s”", t.key+t.op, t.value)
		}
		g = func(*engine.CardDef) (int, bool) { return n, true }
	}
	return &node{test: func(c *Card) bool {
		return eachFace(c, func(d *engine.CardDef) bool {
			a, ok := f(d)
			b, too := g(d)
			return ok && too && compare(a, t.op, b)
		})
	}}, nil
}

// ---- colors

const letters = "wubrg"

var colorNames = func() map[string]uint8 {
	out := map[string]uint8{"white": 1, "blue": 2, "black": 4, "red": 8, "green": 16, "colorless": 0, "c": 0}
	for n, l := range map[string]string{
		"azorius": "wu", "dimir": "ub", "rakdos": "br", "gruul": "rg", "selesnya": "gw", "orzhov": "wb", "izzet": "ur", "golgari": "bg", "boros": "rw", "simic": "gu",
		"bant": "gwu", "esper": "wub", "grixis": "ubr", "jund": "brg", "naya": "rgw", "abzan": "wbg", "jeskai": "urw", "sultai": "bgu", "mardu": "rwb", "temur": "gur",
		"silverquill": "wb", "prismari": "ur", "witherbloom": "bg", "lorehold": "rw", "quandrix": "gu", "chaos": "ubrg", "aggression": "wbrg", "altruism": "wurg", "growth": "wubg", "artifice": "wubr",
		"wubrg": "wubrg", "rainbow": "wubrg", "fivecolor": "wubrg",
	} {
		out[n], _ = lettersOf(l)
	}
	return out
}()

func lettersOf(s string) (c uint8, ok bool) {
	for _, r := range s {
		i := strings.IndexRune(letters, r)
		if i < 0 {
			return 0, false
		}
		c |= 1 << i
	}
	return c, s != ""
}

// colorTest compares colours with those of the query. A colon stands for op.
func colorTest(t token, op string) (func(uint8) bool, error) {
	if t.op != ":" {
		op = t.op
	}
	if t.value == "m" || t.value == "multicolor" || t.value == "multicolored" {
		if err := only(t, ": ="); err != nil {
			return nil, err
		}
		return func(c uint8) bool { return bits.OnesCount8(c) > 1 }, nil
	}
	if n, err := strconv.Atoi(t.value); err == nil {
		if t.op == ":" {
			op = "="
		}
		return func(c uint8) bool { return compare(bits.OnesCount8(c), op, n) }, nil
	}
	want, ok := colorNames[t.value]
	if !ok {
		if want, ok = lettersOf(t.value); !ok {
			return nil, fmt.Errorf("“%s” is no color; use w, u, b, r and g, or c for colorless", t.value)
		}
	}
	if want == 0 && t.op == ":" {
		op = "="
	}
	return func(c uint8) bool {
		switch op {
		case ">=":
			return c&want == want
		case ">":
			return c&want == want && c != want
		case "<=":
			return c&^want == 0
		case "<":
			return c&^want == 0 && c != want
		case "!=":
			return c != want
		}
		return c == want
	}, nil
}

func askColor(_ *parser, t token) (*node, error) {
	f, err := colorTest(t, ">=")
	if err != nil {
		return nil, err
	}
	return &node{test: func(c *Card) bool {
		if c.Def.AltMode == "Split" && c.Def.Alt != nil {
			return f(c.Def.Colors | c.Def.Alt.Colors)
		}
		return f(c.Def.Colors) || c.Def.Alt != nil && c.Def.AltMode != "Adventure" && c.Def.AltMode != "Omen" && c.Def.AltMode != "Flip" && f(c.Def.Alt.Colors)
	}}, nil
}

func askIdentity(_ *parser, t token) (*node, error) {
	f, err := colorTest(t, "<=")
	if err != nil {
		return nil, err
	}
	return &node{test: func(c *Card) bool { return f(c.Identity) }}, nil
}

func askProduces(_ *parser, t token) (*node, error) {
	if t.value == "c" || t.value == "colorless" {
		if err := only(t, ": ="); err != nil {
			return nil, err
		}
		return &node{test: func(c *Card) bool {
			return eachFace(c, func(d *engine.CardDef) bool { return d.ManaColors()&^engine.AnyColor != 0 })
		}}, nil
	}
	f, err := colorTest(t, ">=")
	if err != nil {
		return nil, err
	}
	return &node{test: func(c *Card) bool {
		return eachFace(c, func(d *engine.CardDef) bool { m := d.ManaColors(); return m != 0 && f(m&engine.AnyColor) })
	}}, nil
}

// ---- mana costs

// symbols counts what a cost is made of. Hybrid symbols are sorted by letter.
func symbols(l []string) (map[string]int, bool) {
	out := map[string]int{}
	for _, x := range l {
		if n, err := strconv.Atoi(x); err == nil {
			out["#"] += n
			continue
		}
		b := []byte(strings.ReplaceAll(x, "/", ""))
		if len(b) == 0 || strings.Trim(string(b), "wubrgcxyzsp2") != "" {
			return nil, false
		}
		slices.Sort(b)
		out[string(b)]++
	}
	return out, true
}

var symbol = regexp.MustCompile(`\{([^}]*)\}|(\d+)|(\S)`)

func askMana(_ *parser, t token) (*node, error) {
	var l []string
	for _, m := range symbol.FindAllStringSubmatch(t.value, -1) {
		l = append(l, m[1]+m[2]+m[3])
	}
	want, ok := symbols(l)
	if !ok {
		return nil, fmt.Errorf("“%s” is no mana cost; write it like {2}{W}{W} or 2ww", t.value)
	}
	op := t.op
	if op == ":" {
		op = ">="
	}
	return &node{test: func(c *Card) bool {
		return eachFace(c, func(d *engine.CardDef) bool {
			if d.CostStr == "no cost" || d.CostStr == "" {
				return false
			}
			has, _ := symbols(strings.Fields(strings.ToLower(d.CostStr)))
			more, less := false, false
			for k := range want {
				less = less || has[k] < want[k]
			}
			for k := range has {
				more = more || has[k] > want[k]
			}
			switch op {
			case ">=":
				return !less
			case ">":
				return !less && more
			case "<=":
				return !more
			case "<":
				return !more && less
			case "!=":
				return more || less
			}
			return !more && !less
		})
	}}, nil
}

// ---- printings

var ranks = map[string]int{"C": 0, "L": 0, "U": 1, "R": 2, "S": 3, "M": 4}

func askRarity(_ *parser, t token) (*node, error) {
	want, ok := map[string]int{"common": 0, "c": 0, "uncommon": 1, "u": 1, "rare": 2, "r": 2, "special": 3, "s": 3, "bonus": 3, "mythic": 4, "m": 4}[t.value]
	if !ok {
		return nil, bad(t)
	}
	is := func(r string) bool { n, ok := ranks[r]; return ok && compare(n, t.op, want) }
	return &node{test: func(c *Card) bool {
		if len(c.Sets) == 0 {
			return is(c.Rarity)
		}
		for _, r := range c.Sets {
			if is(r) {
				return true
			}
		}
		return false
	}, rarity: func(set string) func(*Card) bool {
		return func(c *Card) bool { return is(c.Sets[set]) }
	}}, nil
}

func askSet(p *parser, t token) (*node, error) {
	if err := only(t, ": ="); err != nil {
		return nil, err
	}
	code := p.sets(t.value)
	if code == "" {
		return nil, fmt.Errorf("the set “%s” is not known; only sets that can be drafted here are", t.value)
	}
	return &node{set: code, test: func(c *Card) bool { _, ok := c.Sets[code]; return ok }}, nil
}

// ---- sorts of cards

var sorts = map[string]func(c *Card) bool{
	"commander": func(c *Card) bool { return c.Def.CanLead() > 0 },
	"permanent": func(c *Card) bool { return c.Def.IsPermanent() },
	"spell":     func(c *Card) bool { return !c.Def.Is("Land") },
	"historic": func(c *Card) bool {
		return c.Def.Is("Artifact") || c.Def.Is("Legendary") || c.Def.Is("Saga")
	},
	"vanilla": func(c *Card) bool {
		return c.Def.Is("Creature") && c.Def.Alt == nil && strings.TrimSpace(reminder.ReplaceAllString(c.Def.Oracle, "")) == ""
	},
	"party": func(c *Card) bool {
		return c.Def.Is("Cleric") || c.Def.Is("Rogue") || c.Def.Is("Warrior") || c.Def.Is("Wizard")
	},
	"outlaw": func(c *Card) bool {
		return c.Def.Is("Assassin") || c.Def.Is("Mercenary") || c.Def.Is("Pirate") || c.Def.Is("Rogue") || c.Def.Is("Warlock")
	},
	"split": mode("Split"), "adventure": mode("Adventure"), "omen": mode("Omen"), "flip": mode("Flip"), "meld": mode("Meld"),
	"transform": mode("DoubleFaced"), "mdfc": mode("Modal"), "dfc": mode("DoubleFaced", "Modal"),
	"hybrid":    cost(func(s string) bool { return len(strings.Trim(s, "P")) > 1 && strings.Trim(s, "0123456789") != "" }),
	"phyrexian": cost(func(s string) bool { return strings.HasSuffix(s, "P") }),
	"banned":    func(c *Card) bool { return c.Banned },
}

func mode(l ...string) func(*Card) bool {
	return func(c *Card) bool { return slices.Contains(l, c.Def.AltMode) }
}

func cost(f func(string) bool) func(*Card) bool {
	return func(c *Card) bool {
		return eachFace(c, func(d *engine.CardDef) bool {
			return d.CostStr != "no cost" && slices.ContainsFunc(strings.Fields(d.CostStr), f)
		})
	}
}

func askIs(_ *parser, t token) (*node, error) {
	if err := only(t, ": ="); err != nil {
		return nil, err
	}
	f := sorts[t.value]
	if f == nil {
		return nil, fmt.Errorf("“%s:%s” does not work here", t.key, t.value)
	}
	return &node{test: f}, nil
}
