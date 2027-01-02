// Package scry reads Scryfall's bulk files (JSON lines, gzipped; see
// https://scryfall.com/docs/api/bulk-data), and tells its tokens apart.
package scry

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/anthonybishopric/mtgweb/engine"
)

// Face is what is printed on one side of a card.
type Face struct {
	Name      string
	Type      string `json:"type_line"`
	Text      string `json:"oracle_text"`
	Power     string
	Toughness string
	Colors    []string
}

// Card is a printing of a card, or in the file of oracle cards the card itself.
type Card struct {
	Rank int `json:"edhrec_rank"` // how much it is played in Commander, where 1 is the most
	Face
	ID      string
	Set     string
	Lang    string
	Artist  string
	Painted string `json:"illustration_id"`
	Layout  string
	Number  string `json:"collector_number"`
	Border  string `json:"border_color"`
	Status  string `json:"image_status"`
	Full    bool   `json:"full_art"`
	Promo   bool
	Digital bool
	Effects []string `json:"frame_effects"`
	Promos  []string `json:"promo_types"`
	Faces   []Face   `json:"card_faces"`
}

// Read calls f with everything in a bulk file.
func Read(file string, f func(*Card)) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	z, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	for r := bufio.NewReader(z); ; {
		l, err := r.ReadBytes('\n')
		c := &Card{}
		if json.Unmarshal([]byte(strings.TrimRight(string(l), ",\r\n")), c) == nil && c.ID != "" {
			f(c)
		}
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// Token is a key that tokens share when they are the same in all but the
// picture. It is empty for what isn't a token.
func (c *Card) Token() string {
	if c.Layout != "token" && c.Layout != "double_faced_token" && c.Layout != "emblem" {
		return ""
	}
	f := c.Face
	if len(c.Faces) > 0 { // the picture is that of the front
		f = c.Faces[0]
	}
	var colors uint8
	for _, x := range f.Colors {
		colors |= 1 << strings.Index("WUBRG", x)
	}
	return key(f.Name, colors, strings.Fields(f.Type), f.Power, f.Toughness, f.Text)
}

// TokenOf is the same for a token of ours.
func TokenOf(d *engine.CardDef) string {
	return key(strings.TrimSuffix(d.Name, " Token"), d.Colors, d.Types, d.P, d.T, strings.ReplaceAll(d.Oracle, `\n`, "\n"))
}

// Tokens finds the printings of tokens.
type Tokens struct {
	same  map[string][]*Card
	named map[string][]string // the different ones that share a name
}

// Add takes in a card, if it is a token.
func (x *Tokens) Add(c *Card) {
	k := c.Token()
	if k == "" {
		return
	}
	if x.same == nil {
		x.same, x.named = map[string][]*Card{}, map[string][]string{}
	}
	if n := nameIn(k); x.same[k] == nil {
		x.named[n] = append(x.named[n], k)
	}
	x.same[k] = append(x.same[k], c)
}

// Of returns the printings of a token of ours. When no other of ours has its
// name, and there is only one token of that name and size, then that is it,
// whatever else seems to differ. alone says which names those are.
func (x *Tokens) Of(d *engine.CardDef, alone map[string]bool) []*Card {
	k := TokenOf(d)
	if l := x.same[k]; l != nil || !alone[nameIn(k)] {
		return l
	}
	if l := x.named[nameIn(k)]; len(l) == 1 && strings.Split(l[0], "|")[3] == strings.Split(k, "|")[3] {
		return x.same[l[0]]
	}
	return nil
}

// Alone returns the names that only one token of ours has.
func Alone(db *engine.DB) map[string]bool {
	n := map[string]int{}
	for k, d := range db.Cards {
		if strings.HasPrefix(k, "token:") && !d.Back {
			n[nameIn(TokenOf(d))]++
		}
	}
	out := map[string]bool{}
	for k, x := range n {
		out[k] = x == 1
	}
	return out
}

func nameIn(key string) string { return key[:strings.Index(key, "|")] }

var (
	reminder = regexp.MustCompile(`\([^)]*\)`)
	itself   = regexp.MustCompile(`\bthis (token|creature|artifact|enchantment|land|vehicle|permanent|equipment|aura|role)\b`)
	word     = regexp.MustCompile(`[\p{L}\d/+'*-]+`)
)

// key leaves out how the text is worded, which has changed over the years.
func key(name string, colors uint8, types []string, p, t, text string) string {
	name = strings.ToLower(name)
	types = strings.Fields(strings.ToLower(strings.Join(types, " ")))
	types = slices.DeleteFunc(types, func(t string) bool { return t == "token" || t == "—" || t == "book" })
	slices.Sort(types)
	text = strings.ToLower(reminder.ReplaceAllString(text, ""))
	text = strings.NewReplacer("’", "'", "−", "-", "enters the battlefield", "enters", "totem armor", "umbra armor", name, "it").Replace(text)
	text = itself.ReplaceAllString(text, "it")
	if strings.Contains(text, "it is all colors") {
		colors = 31
	}
	words := word.FindAllString(text, -1)
	slices.Sort(words) // "flying, haste" is "haste, flying"
	words = slices.DeleteFunc(slices.Compact(words), func(w string) bool { return w == "itself" || w == "it" || w == "and" || w == "t" })
	return fmt.Sprintf("%s|%05b|%s|%s/%s|%s", name, colors, strings.Join(types, " "), p, t, strings.Join(words, " "))
}
