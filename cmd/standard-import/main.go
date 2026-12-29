// Command standard-import writes data/standard.json.gz: a deck of each kind that
// did well in recent Standard tournaments. It reads the zip files of deck lists
// that Forge offers as "Net Decks"; forge-gui/res/lists/net-decks-archive-standard.txt
// in a Forge checkout says where they are.
//
//	go run ./cmd/standard-import some/folder/*.zip
package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/bits"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/limited"
)

// Decks with more than half of their spells in common are of one kind.
const alike = .5

// titles is what players call some kinds, by cards that all of those have. The
// others are named after their colors and the card that sets them apart.
var titles = []struct {
	name  string
	cards []string
}{
	{"Jund Biotech", []string{"Biotech Specialist", "Obsessive Pursuit"}},
	{"Selesnya Ouroboroid", []string{"Ouroboroid", "Llanowar Elves"}},
	{"Green Landfall", []string{"Mossborn Hydra", "Icetill Explorer", "Earthbender Ascension"}},
	{"Orzhov Lifegain", []string{"Amalia Benavides Aguirre", "Lunar Convocation"}},
	{"Izzet Spellementals", []string{"Sunderflock", "Eddymurk Crab"}},
	{"Boros Dragons", []string{"Sarkhan, Dragon Ascendant", "Nova Hellkite"}},
	{"Leyline Combo", []string{"Leyline of Resonance", "Slickshot Show-Off"}},
	{"Boros Dwarves", []string{"Thorin, Mountain-king"}},
	{"Dimir Midrange", []string{"Enduring Curiosity", "Floodpits Drowner"}},
	{"Dimir Control", []string{"Deadly Cover-Up", "Countersculpt"}},
	{"Dimir Reanimator", []string{"Superior Spider-Man", "Deceit"}},
	{"Azorius Control", []string{"Countersculpt", "Get Lost", "Day of Judgment"}},
	{"Four-Color Control", []string{"Jeskai Revelation", "Inevitable Defeat"}},
	{"Azorius Momo", []string{"Momo, Friendly Flier", "Quantum Riddler", "Steamcore Scholar"}},
	{"Boros Momo", []string{"Momo, Friendly Flier", "Voice of Victory", "Springleaf Drum"}},
	{"Red Aggro", []string{"Hired Claw", "Emberheart Challenger", "Burst Lightning"}},
	{"Izzet Prowess", []string{"Slickshot Show-Off", "Flow State"}},
}

var colors = map[uint8]string{0: "Colorless", 1: "White", 2: "Blue", 4: "Black", 8: "Red", 16: "Green", 3: "Azorius", 6: "Dimir", 12: "Rakdos", 24: "Gruul", 17: "Selesnya", 5: "Orzhov",
	10: "Izzet", 20: "Golgari", 9: "Boros", 18: "Simic", 7: "Esper", 14: "Grixis", 28: "Jund", 25: "Naya", 19: "Bant", 13: "Mardu", 26: "Temur", 21: "Abzan", 11: "Jeskai", 22: "Sultai"}

type list struct {
	limited.Listed
	n    map[string]int
	lost []string // names of cards that are not here
}

type kind struct {
	first *list
	all   []*list
}

func main() {
	least := flag.Int("least", 2, "how many players must have brought a kind of deck")
	out := flag.String("out", ".", "path to this repository")
	flag.Parse()
	cards := data.Load()
	names := limited.NewNames(cards.Names)
	made := map[string]*limited.Card{}
	card := func(n string) *limited.Card {
		if made[n] == nil {
			c := limited.CardOf(cards.DB.Get(n), 0)
			made[n] = &c
		}
		return made[n]
	}
	land := func(n string) bool { return card(n).Kind == "land" || card(n).Kind == "basic" }

	place := regexp.MustCompile(`(\d+)(?:st|nd|rd|th) Place`)
	file := regexp.MustCompile(`^(\d{4}-\d\d-\d\d)-\d+-(.*)\.zip$`)
	var lists []*list
	for _, f := range flag.Args() {
		m := file.FindStringSubmatch(filepath.Base(f))
		if m == nil {
			log.Fatal("no date and event in the name of ", f)
		}
		z, err := zip.OpenReader(f)
		check(err)
		for _, x := range z.File {
			r, err := x.Open()
			check(err)
			b, err := io.ReadAll(io.LimitReader(r, 1<<20))
			check(err)
			l := &list{n: map[string]int{}}
			l.Date, l.Event, l.Place = m[1], title(m[2]), 99
			if p := place.FindStringSubmatch(x.Name); p != nil {
				l.Place, _ = strconv.Atoi(p[1])
			}
			part := ""
			for _, s := range strings.Split(string(b), "\n") {
				if s = strings.TrimSpace(s); strings.HasPrefix(s, "[") {
					part = strings.ToLower(s)
					continue
				}
				n, rest, ok := strings.Cut(s, " ")
				k, err := strconv.Atoi(n)
				if !ok || err != nil || part != "[main]" {
					continue
				}
				name, _, _ := strings.Cut(rest, "|")
				if y := names.Find(name); y != "" {
					l.n[y] += k
				} else {
					for range k {
						l.lost = append(l.lost, name)
					}
				}
			}
			lists = append(lists, l)
		}
		z.Close()
	}
	slices.SortStableFunc(lists, func(a, b *list) int { return a.Place - b.Place })

	common := func(a, b *list) float64 {
		same, all := 0, 0
		for n, k := range a.n {
			if !land(n) {
				same += min(k, b.n[n])
				all += k
			}
		}
		return float64(same) / float64(max(all, 1))
	}
	var kinds []*kind
	for _, l := range lists {
		var k *kind
		top := alike
		for _, x := range kinds {
			if v := common(l, x.first); v > top {
				k, top = x, v
			}
		}
		if k == nil {
			k = &kind{first: l}
			kinds = append(kinds, k)
		}
		k.all = append(k.all, l)
	}
	slices.SortStableFunc(kinds, func(a, b *kind) int { return len(b.all) - len(a.all) })

	played := map[string]int{} // how many lists have a card
	for _, l := range lists {
		for n := range l.n {
			played[n]++
		}
	}
	var decks []limited.Listed
	for _, k := range kinds {
		if len(k.all) < *least {
			continue
		}
		// The one that lacks the fewest cards, and of those the one that did best.
		l := slices.MinFunc(k.all, func(a, b *list) int { return (len(a.lost)-len(b.lost))*1000 + a.Place - b.Place })
		fill(l, k, land)
		for n, c := range l.n {
			for range c {
				l.Deck = append(l.Deck, n)
			}
		}
		slices.Sort(l.Deck)
		if err := limited.CheckSixty(l.Deck, card); err != nil {
			fmt.Printf("left out: %v, %v\n", l.lost, err)
			continue
		}
		l.Name = nameOf(l, k, played, card, land)
		for i, base := 2, l.Name; slices.ContainsFunc(decks, func(x limited.Listed) bool { return x.Name == l.Name }); i++ {
			l.Name = fmt.Sprintf("%s %d", base, i)
		}
		fmt.Printf("%3d of %-40s %s %s, place %d, %d replaced %v\n", len(k.all), l.Name, l.Date, l.Event, l.Place, l.Other, l.lost)
		decks = append(decks, l.Listed)
	}

	var g bytes.Buffer
	w, _ := gzip.NewWriterLevel(&g, gzip.BestCompression)
	check(json.NewEncoder(w).Encode(decks))
	w.Close()
	check(os.WriteFile(filepath.Join(*out, "data", "standard.json.gz"), g.Bytes(), 0o644))
	fmt.Printf("%d kinds of deck from %d lists, %d KB\n", len(decks), len(lists), g.Len()/1024)
}

// fill replaces what is not here with what others play in such a deck.
func fill(l *list, k *kind, land func(string) bool) {
	for range l.lost {
		best, top := "", 0
		n := map[string]int{}
		for _, x := range k.all {
			for c, has := range x.n {
				if !land(c) && has > l.n[c] && l.n[c] < 4 {
					n[c] += has - l.n[c]
				}
			}
		}
		for c, v := range n {
			if v > top || v == top && c < best {
				best, top = c, v
			}
		}
		if best == "" {
			return
		}
		l.n[best]++
		l.Other++
	}
}

func nameOf(l *list, k *kind, played map[string]int, card func(string) *limited.Card, land func(string) bool) string {
	for _, t := range titles {
		if !slices.ContainsFunc(t.cards, func(n string) bool { return l.n[n] == 0 }) {
			return t.name
		}
	}
	var c uint8
	best, top := "", 0.0
	for n, has := range l.n {
		if land(n) {
			continue
		}
		c |= card(n).Colors
		if v := float64(has) / float64(played[n]+3); v > top || v == top && n < best {
			best, top = n, v
		}
	}
	name := colors[c]
	if bits.OnesCount8(c) == 4 {
		name = "Four-Color"
	} else if bits.OnesCount8(c) == 5 {
		name = "Five-Color"
	}
	short, _, _ := strings.Cut(best, ",")
	return name + " " + short
}

func title(s string) string {
	w := strings.Split(s, "-")
	for i := range w {
		if w[i] == "rc" {
			w[i] = "RC"
		} else if w[i] != "" {
			w[i] = strings.ToUpper(w[i][:1]) + w[i][1:]
		}
	}
	return strings.Join(w, " ")
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
