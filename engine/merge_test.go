package engine_test

import (
	"testing"

	. "github.com/anthonybishopric/mtgweb/engine"
)

// A browser is sent the cards that a mutated creature is made of, and can work
// out the creature from them.
func TestMergedInBrowser(t *testing.T) {
	g := rich(table(t, side{field: []string{"Grizzly Bears"}, hand: []string{"Cubwarden"}}, side{}))
	pick(t, g, "(mutate)")
	settle(t, g, "Grizzly", "top")
	v := g.ViewFor(1, map[string]bool{})
	db := NewDB()
	for k, src := range v.Defs {
		if d, err := ParseCard(src); err == nil {
			db.Add(k, d)
		}
	}
	for _, c := range v.State.Cards {
		if c.Def == "Grizzly Bears" {
			if d := db.Get(c.As); d.Name != "Cubwarden" || len(d.Triggers) != 1 {
				t.Errorf("%q is %q there", c.As, d.Name)
			}
			return
		}
	}
	t.Error("no creature")
}
