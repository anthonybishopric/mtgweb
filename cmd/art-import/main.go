// Command art-import finds the picture of each card in each set, and of the
// tokens it makes, and paintings of its lands, in Scryfall's "Default Cards" bulk file (JSON lines, gzipped;
// see https://scryfall.com/docs/api/bulk-data), and writes data/pictures.txt.gz and data/lands.json.
package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/anthonybishopric/mtgweb/cmd/internal/scry"
	"github.com/anthonybishopric/mtgweb/data"
)

// codes are the sets that Forge and Scryfall call differently.
var codes = map[string]string{"CFX": "CON", "NMS": "NEM", "PO2": "P02"}

// lands is how many pictures of a basic land are kept for a set.
const lands = 8

var digits = regexp.MustCompile(`\d+`)

// rank puts the ordinary version of a card first: a plain frame, and then the
// lowest number, as special versions come at the end of a set.
func rank(p *scry.Card) int {
	n, _ := strconv.Atoi(digits.FindString(p.Number))
	for i, odd := range []bool{
		p.Status == "missing" || p.Status == "placeholder", p.Lang != "en", p.Promo,
		slices.Contains(p.Effects, "showcase") || slices.Contains(p.Effects, "extendedart") || slices.Contains(p.Effects, "inverted"),
		p.Border == "borderless", p.Full, len(p.Promos) > 0,
	} {
		if odd {
			n += 1 << (20 - i) * 10
		}
	}
	return n
}

// plain is a name without its spaces, which "All Good Things . . ." has more of in Forge.
func plain(name string) string { return strings.ReplaceAll(name, " ", "") }

func main() {
	file := flag.String("scryfall", "", "Scryfall's default cards file (.jsonl.gz)")
	out := flag.String("out", ".", "path to this repository")
	flag.Parse()
	all := map[[2]string][]*scry.Card{}
	tokens := map[string]*scry.Tokens{} // by set
	places := map[string][]*scry.Card{} // lands by set
	err := scry.Read(*file, func(p *scry.Card) {
		set := strings.ToUpper(p.Set)
		if p.Token() != "" {
			if tokens[set] == nil {
				tokens[set] = &scry.Tokens{}
			}
			tokens[set].Add(p)
		} else if p.Layout != "art_series" {
			n, _, _ := strings.Cut(p.Name, " // ")
			k := [2]string{set, plain(n)}
			all[k] = append(all[k], p)
			if t, _, _ := strings.Cut(p.Type, " //"); strings.Contains(t, "Land") {
				places[set] = append(places[set], p)
			}
		}
	})
	if err != nil {
		log.Fatal(err)
	}
	painted, err := scenery(places, *out)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(painted, "sets have paintings of lands")
	db := data.Load().DB
	alone := scry.Alone(db)
	var b bytes.Buffer
	want, have, made := 0, 0, 0
	for _, s := range data.Sets() {
		fmt.Fprintf(&b, "#%s\n", s.Code)
		code := s.Code
		if c := codes[code]; c != "" {
			code = c
		}
		seen := map[string]bool{}
		for _, r := range []string{"C", "U", "R", "M", "S", "L"} {
			for _, n := range s.Cards[r] {
				if seen[n] {
					continue
				}
				seen[n] = true
				want++
				ps := all[[2]string{code, plain(n)}]
				if len(ps) == 0 {
					fmt.Println("no picture:", s.Code, n)
					continue
				}
				have++
				slices.SortStableFunc(ps, func(a, b *scry.Card) int { return rank(a) - rank(b) })
				k := 1
				if r == "L" {
					k = lands
				}
				b.WriteString(n)
				for _, p := range ps[:min(k, len(ps))] {
					b.WriteString("\t" + p.ID)
				}
				b.WriteByte('\n')
				if t := tokens["T"+code]; t != nil {
					for _, k := range slices.Sorted(slices.Values(db.Get(n).Tokens())) {
						if d := db.Cards[k]; d != nil && !seen[k] {
							seen[k] = true
							if ps := t.Of(d, alone); len(ps) > 0 {
								made++
								fmt.Fprintf(&b, "%s\t%s\n", k, slices.MinFunc(ps, func(a, b *scry.Card) int { return rank(a) - rank(b) }).ID)
							}
						}
					}
				}
			}
		}
	}
	var g bytes.Buffer
	w, _ := gzip.NewWriterLevel(&g, gzip.BestCompression)
	w.Write(b.Bytes())
	w.Close()
	if err := os.WriteFile(filepath.Join(*out, "data", "pictures.txt.gz"), g.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d of %d cards have a picture from their set, and %d tokens, %d KB\n", have, want, made, g.Len()/1024)
}
