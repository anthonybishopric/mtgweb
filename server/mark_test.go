package server

import "testing"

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
