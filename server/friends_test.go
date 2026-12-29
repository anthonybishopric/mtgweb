package server

import (
	"encoding/json"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
)

// Two people play Commander, one with a deck of their own that keeps the score.
func TestFriendsCommander(t *testing.T) {
	h := newHost(t)
	ann, bob := h.browser("Ann"), h.browser("Bob")
	name := data.Commander().Precons[0].Name
	var a, b brewView
	ann.must("POST", "/api/brews", map[string]any{"precon": name}, &a)
	bob.must("POST", "/api/brews", map[string]any{"precon": name}, &b)
	var inv struct{ Code string }
	if c := bob.do("POST", "/api/lobby", map[string]string{"deck": "brew:" + a.ID}, nil); c != 422 {
		t.Errorf("Bob can play Ann's deck: %d", c)
	}
	ann.must("POST", "/api/lobby", map[string]string{"deck": "brew:" + a.ID}, &inv)
	var who struct{ Name, Kind string }
	if bob.must("GET", "/api/lobby/"+inv.Code+"/host", nil, &who); who.Name != "Ann" || who.Kind != kindCommander {
		t.Errorf("behind the code is %+v", who)
	}
	join := func(deck string) int {
		return bob.do("POST", "/api/lobby/join", map[string]string{"code": inv.Code, "deck": deck}, nil)
	}
	if c := join("Red"); c != 422 {
		t.Errorf("a starter can play against a Commander deck: %d", c)
	}
	if c := ann.do("POST", "/api/lobby/join", map[string]string{"code": inv.Code, "deck": "precon:" + name}, nil); c != 422 {
		t.Errorf("Ann can join herself: %d", c)
	}
	var g struct{ Game string }
	bob.must("POST", "/api/lobby/join", map[string]string{"code": inv.Code, "deck": "brew:" + b.ID}, &g)
	if c := join("brew:" + b.ID); c != 422 {
		t.Errorf("a code works twice: %d", c)
	}
	rm, err := h.s.room(g.Game)
	if err != nil {
		t.Fatal(err)
	}
	rm.mu.Lock()
	for _, p := range rm.g.S.Players {
		if p.Life != 40 || len(p.Command) == 0 {
			t.Errorf("%s starts at %d life with %d commanders", p.Name, p.Life, len(p.Command))
		}
	}
	rm.g.Concede(0)
	h.s.settle(rm)
	h.s.settle(rm)
	rm.mu.Unlock()
	ann.must("GET", "/api/brew/"+a.ID, nil, &a)
	bob.must("GET", "/api/brew/"+b.ID, nil, &b)
	if a.Record != [3]int{0, 1, 0} || b.Record != [3]int{1, 0, 0} || a.Games[0].Foe != "Bob" || b.Games[0].Foe != "Ann" {
		x, _ := json.Marshal([]any{a.Games, b.Games})
		t.Errorf("the records are %s", x)
	}

	// Nor can one whose owner thought better of it.
	ann.must("POST", "/api/lobby", map[string]string{"deck": "brew:" + a.ID}, &inv)
	bob.must("POST", "/api/lobby/"+inv.Code+"/withdraw", map[string]any{}, nil) // which is not his to do
	bob.must("GET", "/api/lobby/"+inv.Code+"/host", nil, nil)
	ann.must("POST", "/api/lobby/"+inv.Code+"/withdraw", map[string]any{}, nil)
	if c := join("precon:" + name); c != 422 {
		t.Errorf("a withdrawn code can be joined: %d", c)
	}

	// A deck that is taken apart after the invitation cannot be joined.
	ann.must("POST", "/api/lobby", map[string]string{"deck": "brew:" + a.ID}, &inv)
	ann.must("POST", "/api/brew/"+a.ID, map[string]any{"deck": []string{}, "leads": a.Leads}, nil)
	if c := join("precon:" + name); c != 422 {
		t.Errorf("a broken deck can be joined: %d", c)
	}
}
