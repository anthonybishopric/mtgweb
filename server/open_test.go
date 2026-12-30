package server

import (
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
)

// Unfinished games can be told apart.
func TestOpenGames(t *testing.T) {
	h := newHost(t)
	ann, bob := h.browser("Ann"), h.browser("Jason")
	pre := data.Commander().Precons[0]
	var l lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindCommander}, &l)
	at := "/api/lobby/" + l.Code
	bob.must("POST", at+"/enter", map[string]any{}, nil)
	ann.must("POST", at, map[string]any{"long": true}, nil)
	ann.must("POST", at, ready("precon:"+pre.Name), nil)
	bob.must("POST", at, ready("precon:"+pre.Name), &l)
	list := func(b *browser) (out []openGame) { b.must("GET", "/api/games", nil, &out); return }
	a, b := list(ann), list(bob)
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("Ann has %d games, Jason %d", len(a), len(b))
	}
	g := a[0]
	if g.ID != l.Game || g.What != "Commander" || !g.Long || g.Computer || len(g.Foes) != 1 || g.Foes[0].Name != "Jason" || len(g.Leads) == 0 || g.Leads[0] != pre.Leads[0].Name || g.Foes[0].Leads[0] != pre.Leads[0].Name {
		t.Errorf("Ann sees %+v", g)
	}
	if g.Mine == b[0].Mine || g.Mine != (g.Waits == "") {
		t.Errorf("whose move it is: %+v and %+v", g, b[0])
	}
	if x := list(h.browser("Eve")); len(x) != 0 {
		t.Errorf("Eve sees %+v", x)
	}
	if err := h.st.EndGame(l.Game); err != nil {
		t.Fatal(err)
	}
	if x := list(ann); len(x) != 0 {
		t.Errorf("a finished game is there: %+v", x)
	}
	cat := h.browser("Cat")
	meet(cat, h.browser("Dan"), "Green", "Red")
	if x := list(cat); len(x) != 1 || x[0].What != "Magic" || x[0].Long || x[0].Leads != nil {
		t.Errorf("Cat sees %+v", x)
	}
}
