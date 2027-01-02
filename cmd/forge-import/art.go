package main

import (
	"log"
	"strings"

	"github.com/anthonybishopric/mtgweb/cmd/internal/scry"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// pictures says which of Scryfall's pictures shows a card, by name. Pages load
// them straight from Scryfall's file server; finding them through its API
// instead would be slow, and is limited to two cards a second. Those of tokens
// are by their key in the DB, as many different tokens have the same name.
type pictures map[string]string

func (p pictures) line(name string) string {
	if id := p[name]; id != "" {
		return "Art:" + id + "\n"
	}
	return ""
}

// readPictures reads Scryfall's "Oracle Cards" bulk file, and returns its tokens
// too, for tokenPictures. Without one, the pictures that the embedded data
// already has are kept.
func readPictures(file string) (pictures, *scry.Tokens) {
	out := pictures{}
	if file == "" {
		for key, d := range data.Load().DB.Cards {
			if id, ok := strings.CutPrefix(d.Raw, "Art:"); ok {
				id, _, _ = strings.Cut(id, "\n")
				if !strings.HasPrefix(key, "token:") {
					key = d.Name
				}
				out[key] = id
			}
		}
		return out, nil
	}
	tokens := &scry.Tokens{}
	err := scry.Read(file, func(c *scry.Card) {
		tokens.Add(c)
		switch c.Layout {
		case "art_series", "front_card", "vanguard", "scheme", "planar", "token", "double_faced_token", "emblem":
			return
		}
		if n := cardName(c.Name); n != "" && out[n] == "" {
			out[n] = c.ID
			rank[n] = c.Rank
		}
	})
	if err != nil {
		log.Fatal(err)
	}
	return out, tokens
}

// tokenPictures finds the pictures of all tokens in a DB. One that doesn't look
// like any that was printed has none, and is drawn with its text instead.
func tokenPictures(art pictures, tokens *scry.Tokens, db *engine.DB) {
	alone := scry.Alone(db)
	for k, d := range db.Cards {
		if strings.HasPrefix(k, "token:") && !d.Back {
			if l := tokens.Of(d, alone); len(l) > 0 {
				art[k] = l[0].ID
			}
		}
	}
}
