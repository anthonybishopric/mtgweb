// Command commander-import writes data/commander.json.gz: the Commander decks
// that Wizards sold and the cards that are banned, both from Forge, and how
// popular each card is in the format, from Scryfall's "Oracle Cards" bulk file
// (JSON lines, gzipped; see https://scryfall.com/docs/api/bulk-data).
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

var title = regexp.MustCompile(`^(.*?) \[(\w+)\] \[(\d+)\]$`)

func main() {
	forge := flag.String("forge", "", "path to a Forge checkout")
	file := flag.String("scryfall", "", "Scryfall's oracle cards file (.jsonl.gz)")
	out := flag.String("out", ".", "path to this repository")
	flag.Parse()
	cards := data.Load()
	names := limited.NewNames(cards.Names)
	var c data.CommanderData

	b, err := os.ReadFile(filepath.Join(*forge, "forge-gui/res/formats/Casual/Commander.txt"))
	check(err)
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "Banned:"); ok {
			for _, n := range strings.Split(v, ";") {
				if x := names.Find(n); x != "" {
					c.Banned = append(c.Banned, x)
				}
			}
		}
	}

	bulk, err := os.Open(*file)
	check(err)
	defer bulk.Close()
	z, err := gzip.NewReader(bulk)
	check(err)
	rank := map[string]int{}
	kinds := map[string]kind{} // of every card there is
	for r := bufio.NewReader(z); ; {
		l, err := r.ReadBytes('\n')
		var x struct {
			Name       string
			Rank       int `json:"edhrec_rank"`
			Legalities map[string]string
			CMC        float64
			Type       string `json:"type_line"`
		}
		if json.Unmarshal(bytes.TrimRight(l, ",\r\n"), &x) == nil {
			kinds[limited.Plain(x.Name)] = kindOf(x.Type, int(x.CMC))
			if a, _, ok := strings.Cut(x.Name, " // "); ok {
				kinds[limited.Plain(a)] = kindOf(x.Type, int(x.CMC))
			}
			if n := names.Find(x.Name); n != "" && x.Rank > 0 && x.Legalities["commander"] == "legal" && (rank[n] == 0 || x.Rank < rank[n]) {
				rank[n] = x.Rank
			}
		}
		if err == io.EOF {
			break
		}
		check(err)
	}
	for n := range rank {
		c.Popular = append(c.Popular, n)
	}
	slices.SortFunc(c.Popular, func(a, b string) int { return (rank[a]-rank[b])*2 + strings.Compare(a, b) })

	files, err := filepath.Glob(filepath.Join(*forge, "forge-gui/res/quest/commanderprecons/*.dck"))
	check(err)
	gone := map[string]int{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		check(err)
		m := title.FindStringSubmatch(strings.TrimSuffix(filepath.Base(f), ".dck"))
		if m == nil {
			fmt.Println("no title:", f)
			continue
		}
		p := limited.Precon{Name: m[1], Set: m[2]}
		p.Year, _ = strconv.Atoi(m[3])
		part := ""
		var lost []string
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "[") {
				part = strings.ToLower(l)
				continue
			}
			n, rest, ok := strings.Cut(l, " ")
			k, err := strconv.Atoi(n)
			if !ok || err != nil || part != "[commander]" && part != "[main]" {
				continue
			}
			name, _, _ := strings.Cut(rest, "|")
			x := names.Find(name)
			if x == "" {
				gone[name]++
				if part == "[main]" {
					lost = append(lost, name)
				}
				continue
			}
			for range k {
				if part == "[commander]" {
					p.Leads = append(p.Leads, engine.Lead{Name: x})
				} else {
					p.Deck = append(p.Deck, x)
				}
			}
		}
		look := func(n string) *limited.Card { x := limited.CardOf(cards.DB.Get(n), 0); return &x }
		if _, err := limited.CheckBrewLeads(p.Leads, look); err != nil { // another card of the deck may do
			p.Leads = nil
			var all uint8
			for _, n := range p.Deck {
				all |= look(n).Identity
			}
			for i, n := range p.Deck {
				if x := look(n); x.Leads == 1 && x.Identity == all && !x.Chooses {
					p.Leads, p.Deck = []engine.Lead{{Name: n}}, slices.Delete(p.Deck, i, i+1)
					p.Other++
					break
				}
			}
		}
		colors, err := limited.CheckBrewLeads(p.Leads, look)
		if err != nil {
			fmt.Printf("left out: %s, %v\n", p.Name, err)
			continue
		}
		for len(p.Deck)+len(p.Leads)+len(lost) < limited.BrewSize { // the commander itself
			lost = append(lost, "")
		}
		for _, n := range lost {
			want, best, least := kinds[limited.Plain(n)], "", 1000
			for i, x := range c.Popular[:4000] {
				y := look(x)
				if y.Identity&^colors != 0 || y.Avoid > 0 || slices.Contains(p.Deck, x) || p.Leads[0].Name == x || y.Kind == "basic" || slices.Contains(c.Banned, x) {
					continue
				}
				k := kindOf(y.Types, y.Cost)
				if k.is != want.is && want.is != "" {
					continue
				}
				if off := max(k.cost-want.cost, want.cost-k.cost)*400 + i; off < least || best == "" {
					best, least = x, off
				}
			}
			p.Deck = append(p.Deck, best)
			p.Other++
		}
		if err := limited.CheckBrew(p.Deck, p.Leads, look); err != nil || p.Other > 12 {
			fmt.Printf("left out: %s, %d others, %v\n", p.Name, p.Other, err)
			continue
		}
		if slices.ContainsFunc(c.Precons, func(x limited.Precon) bool { return x.Name == p.Name }) {
			continue // an anthology has it again
		}
		c.Precons = append(c.Precons, p)
	}
	slices.SortStableFunc(c.Precons, func(a, b limited.Precon) int { return b.Year - a.Year })
	fmt.Println(len(gone), "cards of these decks are not here")

	var g bytes.Buffer
	w, _ := gzip.NewWriterLevel(&g, gzip.BestCompression)
	check(json.NewEncoder(w).Encode(c))
	w.Close()
	check(os.WriteFile(filepath.Join(*out, "data", "commander.json.gz"), g.Bytes(), 0o644))
	fmt.Printf("%d of %d precons, %d banned, %d ranked, %d KB\n", len(c.Precons), len(files), len(c.Banned), len(c.Popular), g.Len()/1024)
}

// kind is what a card has in common with one that can stand in for it.
type kind struct {
	is   string
	cost int
}

func kindOf(types string, cost int) kind {
	for _, t := range []string{"Land", "Creature", "Instant", "Sorcery", "Artifact", "Enchantment", "Planeswalker"} {
		if strings.Contains(types, t) {
			return kind{t, cost}
		}
	}
	return kind{"", cost}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
