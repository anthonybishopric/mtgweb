package ai

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/engine"
)

// A Jace token can only spend its loyalty: on a card once it has enough, on a look
// at the library when no more loyalty is to be expected.
func TestSpendsLoyalty(t *testing.T) {
	jace := engine.TokenKey("u_empower_jace")
	for _, x := range []struct {
		n      int
		hand   []string
		theirs []string
		want   string
	}{
		{n: 1, want: "Surveil"},
		{n: 2, want: "Surveil"},
		{n: 2, hand: []string{"Hexhaven Battalion"}}, // which adds more
		{n: 3, want: "Draw"},
		{n: 3, hand: []string{"Hexhaven Battalion"}, want: "Draw"},
		{n: 3, theirs: []string{"Hill Giant"}, want: "Draw"},
		{n: 4, want: "Draw"},
		{n: 6, want: "Draw"},
		{n: 12, want: "Draw"},
		{n: 3, hand: []string{"Air Elemental"}, want: "Draw"}, // before the spell, which it might change
	} {
		t.Run(fmt.Sprint(x.n, x.hand, x.theirs), func(t *testing.T) {
			g := table([]string{"Island", "Island", "Island", "Island", "Island", jace + "=" + strconv.Itoa(x.n)}, x.theirs, x.hand, nil)
			p := &Player{Seat: 0, Budget: time.Second}
			sim, ok := g.ViewFor(0, nil).Open(g.DB)
			a := p.Decide(sim, ok)
			got := ""
			if o := sim.D.Options[a.Picks[0]]; o.Act == "ability" {
				got = o.Label
			}
			if !strings.Contains(got, x.want) || x.want == "" && got != "" {
				t.Errorf("it chooses %q, want %q", sim.D.Options[a.Picks[0]].Label, x.want)
			}
		})
	}
}

// The other player's token is attacked when it is about to draw a card, but not for
// a loyalty or two, nor when the player can be beaten instead.
func TestAttacksLoyalty(t *testing.T) {
	for _, x := range []struct {
		n, life int
		jace    bool
	}{{1, 20, false}, {3, 20, true}, {3, 3, false}} {
		g := table([]string{"Hill Giant"}, []string{engine.TokenKey("u_empower_jace") + "=" + strconv.Itoa(x.n)}, nil, nil)
		g.S.Players[1].Life = x.life
		did := finish(t, g)
		hit := g.S.Players[1].Life == x.life && !g.S.Over
		if hit != x.jace {
			t.Errorf("with %d loyalty and the player at %d life, attacking Jace is %v: %q", x.n, x.life, hit, did)
		}
	}
}
