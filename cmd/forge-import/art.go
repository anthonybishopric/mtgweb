package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"log"
	"os"
	"strings"

	"github.com/anthonybishopric/mtgweb/data"
)

// pictures says which of Scryfall's pictures shows a card, by name. Pages load
// them straight from Scryfall's file server; finding them through its API
// instead would be slow, and is limited to two cards a second.
type pictures map[string]string

func (p pictures) line(name string) string {
	if id := p[name]; id != "" {
		return "Art:" + id + "\n"
	}
	return ""
}

// tokenPicture is a token's key: Forge says "Food Token" where Scryfall says "Food".
func tokenPicture(name string) string { return "token:" + strings.TrimSuffix(name, " Token") }

// readPictures reads Scryfall's "Oracle Cards" bulk file (JSON lines, gzipped;
// see https://scryfall.com/docs/api/bulk-data). Without one, the pictures that
// the embedded data already has are kept.
func readPictures(file string) pictures {
	out := pictures{}
	if file == "" {
		for key, d := range data.Load().DB.Cards {
			if id, ok := strings.CutPrefix(d.Raw, "Art:"); ok {
				id, _, _ = strings.Cut(id, "\n")
				if strings.HasPrefix(key, "token:") {
					out[tokenPicture(d.Name)] = id
				} else {
					out[d.Name] = id
				}
			}
		}
		return out
	}
	f, err := os.Open(file)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		log.Fatal(err)
	}
	r := bufio.NewReader(z)
	for {
		l, err := r.ReadBytes('\n')
		var c struct{ ID, Name, Layout string }
		if json.Unmarshal(l, &c) == nil && c.ID != "" {
			name := cardName(c.Name)
			switch c.Layout {
			case "art_series", "front_card", "vanguard", "scheme", "planar":
				name = ""
			case "token", "double_faced_token", "emblem":
				name = tokenPicture(name)
			}
			if name != "" && out[name] == "" {
				out[name] = c.ID
			}
		}
		if err != nil {
			return out
		}
	}
}
