package limited

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/anthonybishopric/mtgweb/engine"
)

// BrewSize is how many cards a constructed Commander deck has, commanders included.
const BrewSize = 100

// Sixty is the format of decks of at least 60 cards without a commander. Decks
// of no format are for Commander.
const Sixty = "sixty"

// SixtySize is how many cards such a deck has at least.
const SixtySize = 60

// Brew is a constructed deck. It may be unfinished.
type Brew struct {
	Format  string            `json:"format,omitempty"` // Sixty, or Commander if there is none
	Name    string            `json:"name"`
	Deck    []string          `json:"deck"` // beside the commanders
	Leads   []engine.Lead     `json:"leads"`
	Missing []string          `json:"missing,omitempty"` // what an imported list had that is not here
	Sets    map[string]string `json:"sets,omitempty"`    // the sets that cards are shown as printed in
	Games   []Played          `json:"games,omitempty"`   // the latest last
}

// Played is a game of a brew.
type Played struct {
	Game   string `json:"game"`
	Foe    string `json:"foe"`            // the name of the other deck
	Result string `json:"result"`         // won, lost, drawn, or "" while it lasts
	Seat   int    `json:"seat,omitempty"` // the one that this deck has
}

// Life is how much a player of the deck starts with.
func (b *Brew) Life() int {
	if b.Format == Sixty {
		return 20
	}
	return 40
}

// Check reports what keeps the deck from being played.
func (b *Brew) Check(card func(string) *Card) error {
	if b.Format == Sixty {
		return CheckSixty(b.Deck, card)
	}
	return CheckBrew(b.Deck, b.Leads, card)
}

// Listed is a deck of 60 cards that did well in a tournament.
type Listed struct {
	Name  string   `json:"name"`
	Event string   `json:"event"`
	Date  string   `json:"date"`
	Place int      `json:"place"`
	Deck  []string `json:"deck"`
	Other int      `json:"other,omitempty"` // cards that stand in for ones that are not here
}

// Precon is a deck that was sold ready to play.
type Precon struct {
	Name  string        `json:"name"`
	Set   string        `json:"set"`
	Year  int           `json:"year"`
	Leads []engine.Lead `json:"leads"`
	Deck  []string      `json:"deck"`
	Other int           `json:"other,omitempty"` // cards that stand in for ones that are not here
}

// Start notes a new game. Only so many are remembered.
func (b *Brew) Start(game, foe string, seat int) {
	b.Games = append(b.Games, Played{Game: game, Foe: foe, Seat: seat})
	b.Games = b.Games[max(0, len(b.Games)-300):]
}

// Forget takes out a game that was given up without a result. It reports whether there was one.
func (b *Brew) Forget(game string) bool {
	n := len(b.Games)
	b.Games = slices.DeleteFunc(b.Games, func(g Played) bool { return g.Game == game && g.Result == "" })
	return len(b.Games) < n
}

// Result notes how a game ended. It reports whether that was news.
func (b *Brew) Result(game string, winner int) bool {
	for i := range b.Games {
		if g := &b.Games[i]; g.Game == game && g.Result == "" {
			switch {
			case winner == g.Seat:
				g.Result = "won"
			case winner < 0:
				g.Result = "drawn"
			default:
				g.Result = "lost"
			}
			return true
		}
	}
	return false
}

// Record is how many games were won, lost and drawn.
func (b *Brew) Record() (out [3]int) {
	for _, g := range b.Games {
		if i := slices.Index([]string{"won", "lost", "drawn"}, g.Result); i >= 0 {
			out[i]++
		}
	}
	return
}

// partners reports whether two cards can lead a constructed deck together, for
// which the cube has easier rules.
func partners(a, b *Card) bool {
	switch {
	case a.Name == b.Name || a.Leads == 0 || b.Leads == 0:
		return false
	case a.Leads == 2 || b.Leads == 2:
		return a.Leads != b.Leads && strings.Contains(a.Keywords+b.Keywords, "Choose a Background")
	case a.Partner == engine.TheDoctor || b.Partner == engine.TheDoctor:
		return a.Partner == engine.TheDoctor && b.Doctor || b.Partner == engine.TheDoctor && a.Doctor
	}
	return a.Partner != "" && (a.Partner == b.Partner || a.Partner == b.Name)
}

// CheckBrewLeads is CheckLeads for a constructed deck.
func CheckBrewLeads(leads []engine.Lead, card func(string) *Card) (colors uint8, err error) {
	return checkLeads(leads, card, partners)
}

// CheckBrew reports what keeps a deck from being played.
func CheckBrew(deck []string, leads []engine.Lead, card func(string) *Card) error {
	colors, err := CheckBrewLeads(leads, card)
	if err != nil {
		return err
	}
	if n := len(deck) + len(leads); n != BrewSize {
		return fmt.Errorf("the deck has %d cards, and needs exactly %d with its commander", n, BrewSize)
	}
	n := map[string]int{}
	for _, l := range leads {
		n[l.Name]++
	}
	for _, x := range deck {
		c := card(x)
		if n[x]++; c.Most > 0 && n[x] > c.Most {
			return fmt.Errorf("the deck has more than %d of %s", c.Most, x)
		}
		if c.Identity&^colors != 0 {
			return errors.New(x + " is not of your commander's colors")
		}
	}
	return nil
}

// CheckSixty is CheckBrew for a deck of 60 cards. Any card may be in it.
func CheckSixty(deck []string, card func(string) *Card) error {
	if len(deck) < SixtySize {
		return fmt.Errorf("the deck has %d cards, and needs at least %d", len(deck), SixtySize)
	}
	n := map[string]int{}
	for _, x := range deck {
		if n[x]++; n[x] > fourOf(card(x)) {
			return fmt.Errorf("the deck has more than %d of %s", fourOf(card(x)), x)
		}
	}
	return nil
}

// fourOf is how many of a card a deck of 60 may have.
func fourOf(c *Card) int {
	switch c.Most {
	case 0:
		return 1000
	case 1:
		return 4
	}
	return c.Most
}

var anyNumber = regexp.MustCompile(`A deck can have (any number of|up to (\w+)) cards named`)

// most is how many of a card a Commander deck may have, or 0 for any number.
func most(d *engine.CardDef) int {
	if d.Is("Basic") && d.Is("Land") {
		return 0
	}
	if m := anyNumber.FindStringSubmatch(d.Oracle); m != nil {
		return max(0, slices.Index([]string{"", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}, m[2]))
	}
	return 1
}

// Names finds cards by names that are not written quite as they are here.
type Names struct{ by map[string]string }

func NewNames(all []string) *Names {
	n := &Names{map[string]string{}}
	for _, x := range all {
		n.by[plain(x)] = x
	}
	return n
}

var accents = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "î", "i", "ï", "i", "ó", "o", "ô", "o", "ö", "o", "ú", "u", "û", "u", "ü", "u", "ñ", "n", "ç", "c", "æ", "ae", "&", "and")

// Plain is a text without case, accents and punctuation, to compare it by.
func Plain(s string) string { return plain(s) }

func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, accents.Replace(strings.ToLower(s)))
}

// Find is the name of a card as it is here, or "". A card with two halves or
// sides is known by both or by the first.
func (n *Names) Find(s string) string {
	if x := n.by[plain(s)]; x != "" {
		return x
	}
	for _, by := range []string{"//", "/"} {
		if a, _, ok := strings.Cut(s, by); ok {
			if x := n.by[plain(a)]; x != "" {
				return x
			}
		}
	}
	return ""
}

var (
	listLine = regexp.MustCompile(`^(?:(\d{1,3})\s*[xX]?\s+)?(.+?)$`)
	printed  = regexp.MustCompile(`\s+[(\[](\w{2,6})[)\]](?:\s+[\w★†-]+)?$`)
	category = regexp.MustCompile(`\s+(?:\[[^\]]*\]|\^[^^]*\^|#.*|\*[A-Za-z]{1,2}\*)\s*$`)
	setOnly  = regexp.MustCompile(`^\w{2,6}$`)
)

// ReadList reads a deck list as Moxfield, Archidekt, Arena and the like write
// them: a number and a name on each line, perhaps with a set, under headings or
// not. Without a heading for them, it guesses the commanders: Moxfield puts
// them first, and other sites last, apart from the rest. A list for Sixty has
// none, but what follows its first 60 cards after an empty line is a sideboard.
func ReadList(text, format string, names *Names, card func(string) *Card) (b Brew) {
	b.Format, b.Sets = format, map[string]string{}
	total := 0
	part, headed := "deck", false
	type entry struct {
		name string
		n    int
	}
	var blocks [][]entry // of the deck, between empty lines
	fresh := true
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "\ufeff"))
		if l == "" {
			if fresh = true; format == Sixty && total >= SixtySize {
				part = "aside"
			}
			continue
		}
		if strings.HasPrefix(l, "//") || strings.HasPrefix(l, "#") {
			l = strings.TrimSpace(strings.TrimLeft(l, "/#"))
		}
		head := l
		if i := strings.IndexAny(head, "(:"); i > 0 {
			head = head[:i]
		}
		switch strings.ToLower(strings.TrimSpace(strings.Trim(head, "[]"))) {
		case "commander", "commanders", "command zone":
			part, headed = "commander", true
			if _, rest, ok := strings.Cut(l, ":"); !ok || strings.TrimSpace(rest) == "" {
				continue
			} else {
				l = strings.TrimSpace(rest)
			}
		case "deck", "main", "mainboard", "maindeck", "main deck", "creatures", "creature", "lands", "land", "instants", "instant", "sorceries", "sorcery", "artifacts", "artifact",
			"enchantments", "enchantment", "planeswalkers", "planeswalker", "battles", "battle", "spells":
			part = "deck"
			continue
		case "sideboard", "maybeboard", "considering", "tokens", "token", "attractions", "stickers", "companion", "about":
			part = "aside"
			continue
		}
		if part == "aside" || strings.HasPrefix(strings.ToLower(l), "name ") {
			continue
		}
		set, lead := "", strings.Contains(l, "*CMDR*")
		for {
			if m := category.FindStringIndex(l); m != nil {
				if tag := strings.ToLower(l[m[0]:]); strings.Contains(tag, "[commander") {
					lead = true
				} else if strings.Contains(tag, "[maybeboard") || strings.Contains(tag, "[sideboard") {
					l = ""
				}
				if l == "" {
					break
				}
				if x := strings.Trim(strings.TrimSpace(l[m[0]:]), "[]"); set == "" && l[m[1]-1] == ']' && setOnly.MatchString(x) && strings.ToUpper(x) == x {
					set = x
				}
				l = l[:m[0]]
			} else if m := printed.FindStringSubmatchIndex(l); m != nil {
				set, l = strings.ToUpper(l[m[2]:m[3]]), l[:m[0]]
			} else {
				break
			}
		}
		m := listLine.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(l, "*CMDR*", "")))
		if m == nil {
			continue
		}
		n := 1
		if m[1] != "" {
			n, _ = strconv.Atoi(m[1])
		}
		if n = min(n, BrewSize); n == 0 {
			continue
		}
		x := names.Find(m[2])
		if x == "" {
			b.Missing = append(b.Missing, m[2])
			continue
		}
		if set != "" {
			b.Sets[x] = set
		}
		total += n
		if format == Sixty {
			part, lead, headed = "deck", false, true
		}
		if part == "commander" || lead {
			headed = true
			b.Leads = append(b.Leads, engine.Lead{Name: x})
			continue
		}
		if fresh || len(blocks) == 0 {
			blocks = append(blocks, nil)
			fresh = false
		}
		blocks[len(blocks)-1] = append(blocks[len(blocks)-1], entry{x, n})
	}
	if !headed {
		// Those that stand apart lead, or else the first card, if it can.
		able := func(l []entry) bool {
			ok := len(l) == 1 || len(l) == 2 && partners(card(l[0].name), card(l[1].name))
			for _, e := range l {
				ok = ok && e.n == 1 && card(e.name).Leads > 0
			}
			return ok
		}
		take := func(i, k int) {
			for _, e := range blocks[i][:k] {
				b.Leads = append(b.Leads, engine.Lead{Name: e.name})
			}
			blocks[i] = blocks[i][k:]
		}
		if k := len(blocks); k > 0 {
			switch {
			case k > 1 && able(blocks[k-1]):
				take(k-1, len(blocks[k-1]))
			case able(blocks[0]):
				take(0, len(blocks[0]))
			case len(blocks[0]) > 1 && able(blocks[0][:2]):
				take(0, 2)
			case able(blocks[0][:1]):
				take(0, 1)
			}
		}
	}
	for _, l := range blocks {
		for _, e := range l {
			for range e.n {
				if len(b.Deck) < 250 {
					b.Deck = append(b.Deck, e.name)
				}
			}
		}
	}
	b.Leads = b.Leads[:min(2, len(b.Leads))]
	for i, l := range b.Leads {
		if card(l.Name).Chooses {
			b.Leads[i].Color = 1
		}
	}
	return
}
