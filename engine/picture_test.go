package engine_test

import (
	"fmt"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	. "github.com/anthonybishopric/mtgweb/engine"
)

// Every copy keeps its own picture, which must not give a hidden card away.
func TestPictures(t *testing.T) {
	deck := append(many(20, "Forest"), many(20, "Grizzly Bears")...)
	art := map[string][]string{"Forest": {"forest-1", "forest-2"}, "Grizzly Bears": {"bears"}, "Fertilid": {"lead"}}
	seat := Seat{Name: "Ann", Deck: deck, Leads: []Lead{{Name: "Fertilid"}}, Art: art}
	g := NewGame(data.Load().DB, 7, [2]Seat{seat, {Name: "Bob", Deck: deck}})
	n := map[string]int{}
	for i := range g.S.Cards {
		c := &g.S.Cards[i]
		n[fmt.Sprint(c.Owner, c.Def, c.Art)]++
	}
	for k, x := range map[string]int{"0Forestforest-1": 10, "0Forestforest-2": 10, "0Grizzly Bearsbears": 20, "0Fertilidlead": 1, "1Forest": 20, "1Grizzly Bears": 20} {
		want(t, k, n[k], x)
	}
	for p := range 2 {
		for _, c := range g.ViewFor(p, nil).State.Cards {
			if c.Def == "" && c.Art != "" {
				t.Fatalf("player %d is told the picture of a hidden card", p)
			}
		}
	}
}

func TestEverySetHasPictures(t *testing.T) {
	for _, s := range data.Sets() {
		in := data.Pictures()[s.Code]
		for r, l := range s.Cards {
			for _, n := range l {
				if len(in[n]) == 0 {
					t.Errorf("%s %s (%s) has no picture; see cmd/art-import", s.Code, n, r)
				}
			}
		}
	}
}
