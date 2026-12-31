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
	g := NewGame(data.Load().DB, 7, []Seat{seat, {Name: "Bob", Deck: deck}})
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

// A token has the picture from the set of the card that makes it, whoever gets it.
func TestTokenPictures(t *testing.T) {
	deck := many(40, "Plains")
	art := map[string][]string{"token:w_1_1_soldier": {"mine"}}
	g := NewGame(data.Load().DB, 7, []Seat{{Name: "Ann", Deck: append(many(20, "Plains"), many(20, "Raise the Alarm")...), Art: art}, {Name: "Bob", Deck: deck}})
	if got := g.S.Players[0].Tokens["token:w_1_1_soldier"]; got != "mine" {
		t.Errorf("the picture is %q", got)
	}
	for p := range 2 {
		if g.ViewFor(p, nil).State.Players[0].Tokens != nil {
			t.Errorf("player %d is told which tokens a deck makes", p)
		}
	}
	for _, p := range []int{0, 1} {
		if id := g.NewToken("token:w_1_1_soldier", p); g.S.Cards[id].Art != "mine" {
			t.Errorf("player %d's token has the picture %q", p, g.S.Cards[id].Art)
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
