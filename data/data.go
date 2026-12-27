// Package data embeds the card scripts and adventure data that cmd/forge-import
// takes from Forge.
package data

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/anthonybishopric/mtgweb/engine"
)

//go:embed cards.txt.gz
var cards []byte

//go:embed world.json
var World []byte

type Cards struct {
	DB     *engine.DB
	Rarity map[string]string // C, U, R, M, or L for basic lands
	Names  []string          // every card, sorted as in the file
}

// Load parses the embedded cards once.
var Load = sync.OnceValue(func() *Cards {
	z, err := gzip.NewReader(bytes.NewReader(cards))
	if err != nil {
		panic(err)
	}
	b, err := io.ReadAll(z)
	if err != nil {
		panic(err)
	}
	c := &Cards{DB: engine.NewDB(), Rarity: map[string]string{}}
	for _, s := range strings.Split("\n"+string(b), "\n#")[1:] {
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
	return c
})
