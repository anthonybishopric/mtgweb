// Command cube-import adds a cube from CubeCobra to data/cubes.json, or brings
// it up to date:
//
//	go run ./cmd/cube-import SunsetEDH
//
// The argument is a cube's name in its address, or a file that was downloaded
// from https://cubecobra.com/cube/api/cubeJSON/<name>.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/limited"
)

type cobra struct {
	Name    string
	ShortID string
	Cards   struct {
		Mainboard []struct {
			Details struct {
				Name string
				Elo  float64 // from everybody's drafts on CubeCobra
				Art  string  `json:"scryfall_id"` // the printing that the cube has
			}
		}
	}
}

func main() {
	out := flag.String("out", "data/cubes.json", "the file to change")
	mark := flag.Bool("mark", false, "mark the cards that can lead a deck in packs; a cube that is imported again stays as it is")
	flag.Parse()
	log.SetFlags(0)
	if flag.NArg() != 1 {
		log.Fatal("which cube?")
	}
	b, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		if b, err = fetch("https://cubecobra.com/cube/api/cubeJSON/" + url.PathEscape(flag.Arg(0))); err != nil {
			log.Fatal(err)
		}
	}
	var in cobra
	if err := json.Unmarshal(b, &in); err != nil {
		log.Fatal(err)
	}
	all := data.Load()
	known := map[string]bool{}
	for _, n := range all.Names {
		known[n] = true
	}
	// Everybody drafts with these at hand, whether they are in the cube or not.
	c := &limited.Cube{Code: in.ShortID, Name: in.Name, From: "https://cubecobra.com/cube/list/" + in.ShortID,
		Given: []string{"Command Tower", "Commander's Sphere", "The Prismatic Piper"}}
	missing := 0
	elo, art := map[string]float64{}, map[string]string{}
	for _, x := range in.Cards.Mainboard {
		n := x.Details.Name
		if !known[n] {
			n, _, _ = strings.Cut(n, " // ")
		}
		if !known[n] {
			fmt.Println("missing", x.Details.Name)
			missing++
			continue
		}
		if _, twice := elo[n]; twice {
			continue
		}
		elo[n], art[n] = x.Details.Elo, x.Details.Art
		c.Cards = append(c.Cards, n)
		if all.DB.Get(n).CanLead() == 1 && all.DB.Get(n).Is("Creature") { // a Background cannot lead alone
			c.Leads = append(c.Leads, n)
		}
	}
	slices.Sort(c.Cards)
	slices.Sort(c.Leads)
	// A card's score is its place among the others, from 20 to 95.
	order := slices.Clone(c.Cards)
	sort.SliceStable(order, func(i, j int) bool { return elo[order[i]] < elo[order[j]] })
	place := map[string]int{}
	for i, n := range order {
		place[n] = 20 + 75*i/max(1, len(order)-1)
	}
	for _, n := range c.Cards {
		c.Score, c.Art = append(c.Score, place[n]), append(c.Art, art[n])
	}

	c.Mark = *mark || slices.ContainsFunc(data.Cubes(), func(x *limited.Cube) bool { return x.Code == c.Code && x.Mark })
	cubes := slices.DeleteFunc(data.Cubes(), func(x *limited.Cube) bool { return x.Code == c.Code })
	cubes = append(cubes, c)
	slices.SortFunc(cubes, func(a, b *limited.Cube) int { return strings.Compare(a.Name, b.Name) })
	j, err := json.Marshal(cubes)
	if err == nil {
		err = os.WriteFile(*out, append(j, '\n'), 0o644)
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: %d cards, %d of them commanders, %d missing\n", c.Name, len(c.Cards), len(c.Leads), missing)
}

func fetch(u string) ([]byte, error) {
	r, err := http.Get(u)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, r.Status)
	}
	return io.ReadAll(r.Body)
}
