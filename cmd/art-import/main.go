// Command art-import finds the picture of each card in each set, in Scryfall's
// "Default Cards" bulk file (JSON lines, gzipped; see
// https://scryfall.com/docs/api/bulk-data), and writes data/pictures.txt.gz.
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
)

// codes are the sets that Forge and Scryfall call differently.
var codes = map[string]string{"CFX": "CON", "NMS": "NEM", "PO2": "P02"}

// lands is how many pictures of a basic land are kept for a set.
const lands = 8

type printing struct {
	ID      string
	Name    string
	Set     string
	Lang    string
	Layout  string
	Number  string `json:"collector_number"`
	Border  string `json:"border_color"`
	Status  string `json:"image_status"`
	Full    bool   `json:"full_art"`
	Promo   bool
	Digital bool
	Effects []string `json:"frame_effects"`
	Promos  []string `json:"promo_types"`
}

var digits = regexp.MustCompile(`\d+`)

// rank puts the ordinary version of a card first: a plain frame, and then the
// lowest number, as special versions come at the end of a set.
func (p *printing) rank() int {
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
	f, err := os.Open(*file)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		log.Fatal(err)
	}
	all := map[[2]string][]*printing{}
	for r := bufio.NewReader(z); ; {
		l, err := r.ReadBytes('\n')
		p := &printing{}
		if json.Unmarshal(bytes.TrimRight(l, ",\r\n"), p) == nil && p.ID != "" && p.Layout != "art_series" && !strings.Contains(p.Layout, "token") {
			n, _, _ := strings.Cut(p.Name, " // ")
			k := [2]string{strings.ToUpper(p.Set), plain(n)}
			all[k] = append(all[k], p)
		}
		if err == io.EOF {
			break
		} else if err != nil {
			log.Fatal(err)
		}
	}
	var b bytes.Buffer
	want, have := 0, 0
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
				slices.SortStableFunc(ps, func(a, b *printing) int { return a.rank() - b.rank() })
				k := 1
				if r == "L" {
					k = lands
				}
				b.WriteString(n)
				for _, p := range ps[:min(k, len(ps))] {
					b.WriteString("\t" + p.ID)
				}
				b.WriteByte('\n')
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
	fmt.Printf("%d of %d cards have a picture from their set, %d KB\n", have, want, g.Len()/1024)
}
