// Package data embeds the card scripts and adventure data that cmd/forge-import
// takes from Forge, and the cubes that cmd/cube-import takes from CubeCobra.
package data

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

//go:embed cards.txt.gz
var cards []byte

//go:embed world.json
var World []byte

//go:embed tints.json.gz
var tints []byte

// Tints are the average colours of the tiles of Forge's dungeons, by picture: red, green,
// blue and how much there is of each.
func Tints() (out map[string][]byte) {
	z, err := gzip.NewReader(bytes.NewReader(tints))
	if err == nil {
		err = json.NewDecoder(z).Decode(&out)
	}
	if err != nil {
		panic(err)
	}
	return
}

//go:embed adventure.zip
var adventure []byte

// Adventure is Forge's own files for its adventure mode; see package adventure/forge.
var Adventure = sync.OnceValue(func() fs.FS {
	z, err := zip.NewReader(bytes.NewReader(adventure), int64(len(adventure)))
	if err != nil {
		panic(err)
	}
	return z
})

//go:embed sets.json
var sets []byte

// Sets are the editions that came in booster packs, the latest first.
var Sets = sync.OnceValue(func() (out []*limited.Set) {
	if err := json.Unmarshal(sets, &out); err != nil {
		panic(err)
	}
	return
})

//go:embed lands.json
var lands []byte

// A Painting is the picture on a land, which lies behind the board.
type Painting struct {
	ID   string `json:"id"` // Scryfall's, of the card
	Name string `json:"n"`
	By   string `json:"by"`
}

// Scenery are paintings of lands; see cmd/art-import.
type Scenery struct {
	Painters map[string]string                `json:"painters"` // the painters' own pages, as far as they are known
	Beyond   []string                         `json:"beyond"`   // sets that are about other worlds than Magic's
	Sets     map[string]map[string][]Painting `json:"sets"`     // by the color of the basic land, or "" if a set has none
}

var Lands = sync.OnceValue(func() (out Scenery) {
	if err := json.Unmarshal(lands, &out); err != nil {
		panic(err)
	}
	return
})

//go:embed cubes.json
var cubes []byte

// Cubes are the lists of cards that can be drafted; see cmd/cube-import.
var Cubes = sync.OnceValue(func() (out []*limited.Cube) {
	if err := json.Unmarshal(cubes, &out); err != nil {
		panic(err)
	}
	return
})

//go:embed pictures.txt.gz
var pictures []byte

// Pictures are Scryfall's ids of the pictures of each card, by set and name; see
// cmd/art-import. Those of a cube are under its code. Only basic lands have more than one. A card or set that is not
// here is shown with the picture that its script names.
var Pictures = sync.OnceValue(func() map[string]map[string][]string {
	out := map[string]map[string][]string{}
	var in map[string][]string
	for _, l := range strings.Split(unzip(pictures), "\n") {
		if code, ok := strings.CutPrefix(l, "#"); ok {
			in = map[string][]string{}
			out[code] = in
		} else if f := strings.Split(l, "\t"); len(f) > 1 {
			in[f[0]] = f[1:]
		}
	}
	for _, c := range Cubes() { // which are lists of certain printings
		in := map[string][]string{}
		for i, id := range c.Art {
			in[c.Cards[i]] = []string{id}
		}
		out[c.Code] = in
	}
	return out
})

func unzip(b []byte) string {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	if b, err = io.ReadAll(z); err != nil {
		panic(err)
	}
	return string(b)
}

//go:embed commander.json.gz
var commander []byte

// CommanderData is what constructed Commander needs beside the cards; see
// cmd/commander-import.
type CommanderData struct {
	Precons []limited.Precon `json:"precons"` // the latest first
	Banned  []string         `json:"banned"`
	Popular []string         `json:"popular"` // the legal cards, the most played first
}

var Commander = sync.OnceValue(func() (c CommanderData) {
	if err := json.Unmarshal([]byte(unzip(commander)), &c); err != nil {
		panic(err)
	}
	return
})

//go:embed standard.json.gz
var standard []byte

// Standard is decks from tournaments of that format, the most played kinds
// first; see cmd/standard-import.
var Standard = sync.OnceValue(func() (l []limited.Listed) {
	if err := json.Unmarshal([]byte(unzip(standard)), &l); err != nil {
		panic(err)
	}
	return
})

type Cards struct {
	DB     *engine.DB
	Rarity map[string]string // C, U, R, M, or L for basic lands
	Names  []string          // every card, sorted as in the file
	Lacks  map[string]string // cards of the adventure that cannot be played yet, and why
}

// notes are lines of a script that only help Forge itself.
var notes = regexp.MustCompile(`(?m)^(#.*|AI:.*|SVar:(PlayMain1|RemAIDeck|RemRandomDeck|AIEvaluationModifier|NonStackingEffect):.*)\n?`)

// addExtras adds the cards that Forge made for its adventure, straight from its files.
func addExtras(db *engine.DB) map[string]string {
	lacks := map[string]string{}
	files, err := fs.Glob(Adventure(), "*/custom_cards/*.txt")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		b, err := fs.ReadFile(Adventure(), f)
		if err != nil {
			panic(err)
		}
		d, err := engine.ParseCard(strings.TrimSpace(notes.ReplaceAllString(strings.ReplaceAll(string(b), "\r", ""), "")))
		if err != nil {
			lacks[path.Base(f)] = err.Error()
			continue
		}
		why := db.Validate(d)
		for _, l := range d.Books() {
			if !slices.ContainsFunc(l, db.Has) {
				why = append(why, "makes "+l[0])
			}
		}
		if len(why) > 0 {
			lacks[d.Name] = strings.Join(why, "; ")
			continue
		}
		db.Add(engine.ExtraKey(d.Name), d)
	}
	return lacks
}

// Load parses the embedded cards once.
var Load = sync.OnceValue(func() *Cards {
	c := &Cards{DB: engine.NewDB(), Rarity: map[string]string{}}
	for _, s := range strings.Split("\n"+unzip(cards), "\n#")[1:] {
		head, body, _ := strings.Cut(s, "\n")
		kind, arg, _ := strings.Cut(head, " ")
		d, err := engine.ParseCard(strings.TrimSpace(body))
		if err != nil {
			panic(fmt.Sprintf("embedded card %q: %v", head, err))
		}
		engine.RegisterSubtypes(d.Types)
		if kind == "token" {
			c.DB.Add(engine.TokenKey(arg), d)
			continue
		}
		c.DB.Add(d.Name, d)
		c.Rarity[d.Name] = arg
		c.Names = append(c.Names, d.Name)
	}
	c.Lacks = addExtras(c.DB)
	return c
})
