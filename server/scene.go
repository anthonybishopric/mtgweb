package server

import (
	"hash/fnv"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/anthonybishopric/mtgweb/data"
)

// A scene is the painting of a land that lies behind the board. The browser gets it
// from Scryfall, and tells whose it is.
type scene struct {
	Art  string `json:"art"` // Scryfall's id of the card
	Name string `json:"name"`
	By   string `json:"by"`
	Set  string `json:"set"`
	Link string `json:"link"` // the painter's own page, or their lands on Scryfall
	Own  bool   `json:"own,omitempty"`
}

// sceneOf picks a painting for a game: one of its set, or of the land that an adventure
// is in, or else any. It is the same whenever somebody looks at the game.
func sceneOf(id string, m meta) *scene {
	all := data.Lands()
	h := fnv.New32a()
	h.Write([]byte(id))
	n := int(h.Sum32() >> 1)
	pick := func(k int) int { // a number below k, and another one the next time
		x := n % k
		n = n/k + n*31&0xffff
		return x
	}
	code, kind := m.Place, ""
	if k, ok := strings.CutPrefix(code, "~"); ok || m.For == "adventure" {
		code, kind = "", k
	}
	if all.Sets[code] == nil {
		var l []string
		for _, c := range slices.Sorted(maps.Keys(all.Sets)) {
			if kind != "" && (len(all.Sets[c][kind]) == 0 || slices.Contains(all.Beyond, c)) {
				continue
			}
			l = append(l, c)
		}
		if len(l) == 0 {
			return nil
		}
		code = l[pick(len(l))]
	}
	var ps []data.Painting
	for _, k := range slices.Sorted(maps.Keys(all.Sets[code])) {
		if kind == "" || k == kind {
			ps = append(ps, all.Sets[code][k]...)
		}
	}
	if len(ps) == 0 {
		return nil
	}
	p := ps[pick(len(ps))]
	s := &scene{Art: p.ID, Name: p.Name, By: p.By, Link: all.Painters[p.By]}
	if s.Own = s.Link != ""; !s.Own {
		s.Link = "https://scryfall.com/search?unique=art&q=" + url.QueryEscape(`artist:"`+p.By+`" type:land`)
	}
	for _, x := range data.Sets() {
		if x.Code == code {
			s.Set = x.Name
		}
	}
	return s
}
