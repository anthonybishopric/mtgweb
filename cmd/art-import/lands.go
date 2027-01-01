package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anthonybishopric/mtgweb/cmd/internal/scry"
	"github.com/anthonybishopric/mtgweb/data"
)

// Of each kind of land, this many paintings are kept for a set, and of those of its
// other lands, if it has no basic ones.
const paintings, others = 5, 12

// kinds are the basic lands by what is under one's feet, as data.Scenery has them.
var kinds = map[string]string{"Plains": "W", "Island": "U", "Swamp": "B", "Mountain": "R", "Forest": "G", "Wastes": "C"}

// akin are sets without any land of their own, and one of the same world that has some.
var akin = map[string]string{"ARB": "ALA", "CFX": "ALA", "5DN": "MRD", "LGN": "ONS", "NMS": "MMQ", "PO2": "POR"}

// sites are the painters' own pages, each of which was seen to show their work for
// Magic. Who has none here is linked to on Scryfall.
var sites = map[string]string{
	"John Avon": "https://johnavonart.com/", "Jonas De Ro": "https://www.jonasdero.com/", "Sam Burley": "https://www.samburley.com/",
	"Titus Lunter": "https://tituslunter.com/", "Mark Poole": "https://markpoole.com/", "Noah Bradley": "https://noahbradley.com/",
	"Andreas Rocha": "https://www.andreasrocha.com/", "Douglas Shuler": "https://douglasshuler.com/", "Brian Snõddy": "https://www.briansnoddyart.com/",
	"Lars Grant-West": "https://www.larsgrantwest.com/", "Sarah Finnigan": "https://www.sarahfinnigan.com/", "Tom Wänerstrand": "https://tomwanerstrand.com/",
	"Dan Frazier": "https://danfrazier.com/", "Deven Rue": "https://devenrue.com/", "Jorge Jacinto": "https://www.jorgejacinto.com/",
	"Jim Nelson": "https://jimnelsonart.com/", "Howard Lyon": "https://www.howardlyon.com/", "Franz Vohwinkel": "https://www.franz-vohwinkel.com/",
	"Jason Felix": "https://www.jasonfelix.com/", "Raymond Swanland": "https://raymondswanland.com/", "Josu Solano": "https://www.josusolanoart.com/",
	"Jesper Ejsing": "https://jesperejsing.com/", "Alan Pollack": "https://www.alanpollack.com/", "Bruce Brenneise": "https://www.brucebrenneise.com/",
	"Liz Danforth": "https://www.lizdanforth.com/", "Anson Maddocks": "https://ansonmaddocks.com/", "Larry Elmore": "https://larryelmore.com/",
	"Samuele Bandini": "https://www.samuelebandini.com/", "Rebecca Guay": "https://www.rebeccaguay.com/", "Bastien Grivet": "https://www.grivetart.com/",
	"Dan Mumford": "https://www.dan-mumford.com/",
}

// scenery picks paintings of lands for each set and writes data/lands.json.
func scenery(all map[string][]*scry.Card, dir string) (sets int, err error) {
	out := data.Scenery{Painters: map[string]string{}, Sets: map[string]map[string][]data.Painting{}}
	pick := func(code string) map[string][]data.Painting {
		ps := slices.Clone(all[code])
		slices.SortStableFunc(ps, func(a, b *scry.Card) int { return cmp.Or(rank(a)-rank(b), strings.Compare(a.ID, b.ID)) })
		seen, by := map[string]bool{}, map[string][]data.Painting{}
		for _, p := range ps {
			if p.Artist == "" || p.Painted == "" || seen[p.Painted] || p.Lang != "en" || p.Status == "missing" || p.Status == "placeholder" || len(p.Faces) > 0 {
				continue
			}
			k, most := kinds[strings.TrimPrefix(p.Name, "Snow-Covered ")], paintings
			if k == "" {
				k, most = "", others
			}
			if seen[p.Painted] = true; len(by[k]) < most {
				by[k] = append(by[k], data.Painting{ID: p.ID, Name: p.Name, By: p.Artist})
			}
		}
		if len(by) > 1 {
			delete(by, "") // a basic land is a landscape for sure
		}
		return by
	}
	beyond := map[string]bool{}
	for code, ps := range all {
		n := 0
		for _, p := range ps {
			if slices.Contains(p.Promos, "universesbeyond") {
				n++
			}
		}
		beyond[code] = n*2 > len(ps)
	}
	for _, s := range data.Sets() {
		code := cmp.Or(codes[s.Code], s.Code)
		by := pick(code)
		if len(by) == 0 {
			by = pick(akin[s.Code])
		}
		if len(by) == 0 {
			continue
		}
		out.Sets[s.Code] = by
		if beyond[code] {
			out.Beyond = append(out.Beyond, s.Code)
		}
		for _, l := range by {
			for _, p := range l {
				if u := sites[p.By]; u != "" {
					out.Painters[p.By] = u
				}
			}
		}
	}
	slices.Sort(out.Beyond)
	b, err := json.Marshal(out)
	if err != nil {
		return 0, err
	}
	// one set on each line, to keep changes readable
	b = bytes.ReplaceAll(b, []byte(`]},"`), []byte("]},\n\""))
	return len(out.Sets), os.WriteFile(filepath.Join(dir, "data", "lands.json"), append(b, '\n'), 0o644)
}
