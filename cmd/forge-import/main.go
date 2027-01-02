// Command forge-import reads a checkout of Card-Forge/forge and writes the game
// data this project uses:
//
//	data/cards.txt.gz  every card and token script the engine fully implements
//	data/world.json    adventure enemies, biomes and town names
//	data/adventure.zip Forge's own files for the adventure, unchanged
//	forge-art/         all sprites, for cmd/sprites to tell which may be used (not committed: see NOTICE.md)
//
// Cards that use anything the engine lacks are left out, and the reasons are
// counted so it is clear what to implement next.
package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/anthonybishopric/mtgweb/cmd/internal/scry"
	"github.com/anthonybishopric/mtgweb/engine"
)

func main() {
	forge := flag.String("forge", "", "path to a Forge checkout")
	out := flag.String("out", ".", "path to this repository")
	top := flag.Int("top", 40, "how many missing features to list")
	sets := flag.Bool("sets", false, "list how much of each set is playable")
	flag.StringVar(&whyNot, "why", "", "say why each missing card of this set, of this file of names, or of all, is missing; with -out elsewhere nothing here changes")
	world := flag.Bool("world", true, "import the adventure as well")
	scryfall := flag.String("scryfall", "", "Scryfall's oracle cards file (.jsonl.gz), to find card pictures; without it the known ones are kept")
	flag.Parse()
	if *forge == "" {
		log.Fatal("-forge is required")
	}
	res := filepath.Join(*forge, "forge-gui", "res")
	list, _ := os.ReadFile(whyNot)
	art, printed := readPictures(*scryfall)
	names, why := importCards(res, *out, art, printed, *top)
	if whyNot == "all" {
		list = []byte(strings.Join(byUse(slices.DeleteFunc(sortedKeys(why), func(n string) bool { return len(why[n]) == 0 })), "\n"))
	}
	for _, l := range strings.Split(string(list), "\n") {
		if n := cardName(l); n != "" && n[0] != '#' && !names[n] {
			r := strings.Join(why[n], "; ")
			if r == "" {
				r = "not in Forge"
			}
			fmt.Printf("missing %s: %s\n", n, r)
		}
	}
	importSets(res, *out, names, why, *top, *sets)
	if *world {
		importWorld(res, *out, names)
		packAdventure(res, *out)
	}
}

// rank is how much cards are played in Commander, where 1 is the most, if Scryfall's file was read.
var rank = map[string]int{}

// byUse sorts names by that. Those that nobody plays, such as the cards of other ways to play, are left out.
func byUse(names []string) []string {
	if len(rank) == 0 {
		return names
	}
	names = slices.DeleteFunc(names, func(n string) bool { return rank[n] == 0 })
	slices.SortStableFunc(names, func(a, b string) int { return rank[a] - rank[b] })
	return names
}

func scripts(dir string) (out map[string]string) {
	out = map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".txt") {
			return err
		}
		b, err := os.ReadFile(p)
		out[strings.TrimSuffix(filepath.Base(p), ".txt")] = string(b)
		return err
	})
	if err != nil {
		log.Fatal(err)
	}
	return
}

func sortedKeys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	slices.Sort(k)
	return k
}

var editionLine = regexp.MustCompile(`^\S+ ([CURMLS]) ([^@$|]+)`)

// rarities reads the lowest rarity each card was printed at.
func rarities(dir string) map[string]string {
	rank := "LCURMS"
	out := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			log.Fatal(err)
		}
		for _, l := range strings.Split(string(b), "\n") {
			if m := editionLine.FindStringSubmatch(l); m != nil {
				n := cardName(m[2])
				if old, ok := out[n]; !ok || strings.Index(rank, m[1]) < strings.Index(rank, old) {
					out[n] = m[1]
				}
			}
		}
	}
	return out
}

// Lines that only help Forge's own AI, deck builder or display.
var noise = regexp.MustCompile(`(?m)^(#.*|(AI:RemoveDeck:NonCommander|SVar:(PlayMain1|RemAIDeck|RemRandomDeck|AIEvaluationModifier|BuffedBy|HasAttackEffect|HasCombatEffect|NonStackingAttachEffect|AntiBuffedBy)):.*)\n?`)

// whyNot is the set whose missing cards are explained.
var whyNot string

func importCards(res, out string, art pictures, printed *scry.Tokens, top int) (map[string]bool, map[string][]string) {
	db := engine.NewDB()
	parse := func(src string) *engine.CardDef {
		d, err := engine.ParseCard(strings.TrimSpace(noise.ReplaceAllString(strings.ReplaceAll(src, "\r", ""), "")))
		if err != nil {
			return nil
		}
		engine.RegisterSubtypes(d.Types)
		return d
	}
	tokens, cards := map[string]*engine.CardDef{}, map[string]*engine.CardDef{}
	tokenScripts, cardScripts := scripts(filepath.Join(res, "tokenscripts")), scripts(filepath.Join(res, "cardsfolder"))
	maps.Copy(tokenScripts, extraScripts("tokens"))
	maps.Copy(cardScripts, extraScripts("cards"))
	correct(cardScripts)
	within := expand(cardScripts)
	for n, s := range tokenScripts {
		if d := parse(s); d != nil {
			tokens[n] = d
		}
	}
	for n, s := range cardScripts {
		if d := parse(s); d != nil && !strings.HasPrefix(d.Name, "A-") {
			cards[n] = d
		}
	}
	// Some tokens make others, so keep going until no more become playable.
	for again := true; again; {
		again = false
		for _, n := range sortedKeys(tokens) {
			if db.Has(engine.TokenKey(n)) {
				continue
			}
			tokens[n].Token = true
			if r := db.Validate(tokens[n]); len(r) == 0 {
				db.Add(engine.TokenKey(n), tokens[n])
				again = true
			}
		}
	}
	if whyNot == "tokens" {
		for _, n := range sortedKeys(tokens) {
			if !db.Has(engine.TokenKey(n)) {
				fmt.Printf("tokens %s: %s\n", n, strings.Join(db.Validate(tokens[n]), "; "))
			}
		}
	}
	rar := rarities(filepath.Join(res, "editions"))
	extraFacts(art, rar)
	for n, old := range within {
		if rar[n] == "" {
			rar[n] = rar[old]
		}
		if art[n] == "" {
			art[n] = art[old]
		}
	}
	count := 0
	why, only := map[string]int{}, map[string]int{}
	names := map[string]bool{}
	reasons := map[string][]string{}
	var buf bytes.Buffer
	if printed != nil {
		tokenPictures(art, printed, db)
	}
	for _, n := range sortedKeys(db.Cards) {
		if t, ok := strings.CutPrefix(n, "token:"); ok && !strings.HasSuffix(n, "//2") {
			count++
			fmt.Fprintf(&buf, "#token %s\n%s%s\n", t, art.line(n), db.Cards[n].Raw)
		}
	}
	bad := map[string][]string{}
	known := map[string]bool{}
	for n, d := range cards {
		if bad[n] = db.Validate(d); len(bad[n]) == 0 {
			known[d.Name] = true
		}
	}
	for _, n := range sortedKeys(cards) {
		d := cards[n]
		r := bad[n]
		for _, x := range d.Conjures() {
			if !known[x] {
				r = append(r, "makes "+x)
			}
		}
		if len(r) == 0 && rar[d.Name] == "" {
			r = []string{"not in any edition"}
			if whyNot == "editions" {
				fmt.Println("no edition:", d.Name)
			}
		}
		for _, x := range r {
			why[x]++
		}
		if len(r) == 1 {
			only[r[0]]++
		}
		if len(r) > 0 {
			reasons[d.Name] = r
			continue
		}
		names[d.Name] = true
		fmt.Fprintf(&buf, "#card %s\n%s%s\n", rar[d.Name], art.line(d.Name), d.Raw)
	}
	fmt.Printf("cards: %d of %d playable (%.1f%%), tokens: %d of %d\n", len(names), len(cards), 100*float64(len(names))/float64(len(cards)), count, len(tokens))
	keys := sortedKeys(only)
	sort.SliceStable(keys, func(a, b int) bool { return only[keys[a]] > only[keys[b]] })
	fmt.Println("cards blocked only by (and in total):")
	for _, k := range keys[:min(top, len(keys))] {
		fmt.Printf("  %5d %6d  %s\n", only[k], why[k], k)
	}
	var z bytes.Buffer
	w, _ := gzip.NewWriterLevel(&z, 9)
	w.Write(buf.Bytes())
	w.Close()
	write(filepath.Join(out, "data", "cards.txt.gz"), z.Bytes())
	return names, reasons
}

func write(path string, b []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		log.Fatal(err)
	}
}
