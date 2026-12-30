package server

import (
	"slices"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/limited"
)

// Marking commanders in packs is up to each cube.
func TestMark(t *testing.T) {
	h := newHost(t)
	ann := h.browser("Ann")
	var on, off eventView
	view := func(v *eventView) {
		ann.must("POST", "/api/events", map[string]any{"kind": "commander", "sets": []string{"SunsetEDH"}}, v)
	}
	view(&on)
	other := *h.s.cubes["SunsetEDH"]
	other.Mark = false
	h.s.cubes["SunsetEDH"] = &other
	view(&off)
	if !on.Mark || off.Mark || !off.Format.Leads {
		t.Errorf("marked: %v and %v", on.Mark, off.Mark)
	}
}

// The cards of a cube look as its owner chose, in packs and in games.
func TestCubePrintings(t *testing.T) {
	h := newHost(t)
	ann := h.browser("Ann")
	for _, c := range data.Cubes() {
		if len(c.Art) != len(c.Cards) {
			t.Fatalf("%s: %d cards, %d pictures", c.Code, len(c.Cards), len(c.Art))
		}
		var e eventView
		ann.must("POST", "/api/events", map[string]any{"kind": "commander", "sets": []string{c.Code}}, &e)
		for _, p := range e.Pack {
			want := c.Art[slices.Index(c.Cards, p.Name)]
			if got := e.Cards[p.Set+"|"+p.Name].Art; got != want || len(want) != 36 {
				t.Errorf("%s has the picture %q, not %q", p.Name, got, want)
			}
		}
		ev := limited.Event{Sets: []string{c.Code}, Seats: []limited.Seat{{Pool: e.Pack}}}
		if got := ev.Pictures(0, data.Pictures())[e.Pack[0].Name]; len(got) != 1 || got[0] != e.Cards[e.Pack[0].Set+"|"+e.Pack[0].Name].Art {
			t.Errorf("in a game: %v", got)
		}
	}
}
