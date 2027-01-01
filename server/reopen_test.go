package server

import (
	"testing"
	"time"
)

func TestReopenLobby(t *testing.T) {
	h := newHost(t)
	ann, bob, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Eve")
	none := map[string]any{}
	shut := func(b *browser) (out []openTable) {
		var l []openTable
		b.must("GET", "/api/waiting", nil, &l)
		for _, x := range l {
			if x.T == "shut" {
				out = append(out, x)
			}
		}
		return
	}

	// Ann closes a lobby that Bob sits in, and Bob opens it again.
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
	code, at := v.Code, "/api/lobby/"+v.Code
	ann.must("POST", at, map[string]any{"long": true}, nil)
	bob.must("POST", at+"/enter", none, nil)
	bob.must("POST", at, ready("Red"), nil)
	if len(shut(ann)) != 0 {
		t.Error("an open lobby can be opened again")
	}
	ann.must("POST", at, map[string]any{"close": true}, nil)
	if c := ann.do("POST", at, map[string]any{"look": true}, nil); c != 422 {
		t.Errorf("looking at a closed lobby: %d", c)
	}
	if l := shut(ann); len(l) != 1 || l[0].ID != code || l[0].By != "" || len(l[0].With) != 1 || l[0].With[0] != "Bob" || l[0].What != "Longplay: Magic with Friends" {
		t.Errorf("what Ann can open again: %+v", l)
	}
	if l := shut(bob); len(l) != 1 || l[0].By != "Ann" {
		t.Errorf("what Bob can open again: %+v", l)
	}
	v = lobbyView{}
	if bob.must("POST", at+"/enter", none, &v); v.T != "gone" || !v.Again || v.By != "Ann" {
		t.Errorf("Bob at the closed lobby: %+v", v)
	}
	v = lobbyView{}
	if eve.must("POST", at+"/enter", none, &v); v.T != "gone" || v.Again || v.By != "" || v.Title != "" {
		t.Errorf("Eve at the closed lobby: %+v", v)
	}
	if c := eve.do("POST", at+"/reopen", none, nil); c != 422 || len(shut(eve)) != 0 {
		t.Errorf("Eve opens a lobby that she was not in: %d", c)
	}
	bob.must("POST", at+"/reopen", none, nil)
	ann.must("POST", at+"/reopen", none, nil) // which it is already
	v = lobbyView{}
	bob.must("POST", at+"/enter", none, &v)
	if v.T != "lobby" || v.Code != code || !v.Long || v.You != 1 || v.Seats[0] == nil || v.Seats[0].Name != "Ann" || v.Seats[1].Ready {
		t.Errorf("the lobby after that: %+v", v)
	}
	if len(shut(ann))+len(shut(bob)) != 0 {
		t.Error("it still counts as closed")
	}

	// Bob goes on to a lobby of Eve's, so that Ann gets this one back without him.
	ann.must("POST", at, map[string]any{"close": true}, nil)
	ev := lobbyView{}
	eve.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &ev)
	bob.must("POST", "/api/lobby/"+ev.Code+"/enter", none, nil)
	ann.must("POST", at+"/reopen", none, nil)
	v = lobbyView{}
	if ann.must("POST", at+"/enter", none, &v); v.You != 0 || v.Seats[1] != nil {
		t.Errorf("Bob is in two lobbies: %+v", v)
	}

	// One that is left because of another link can be opened again as well, which leaves the other.
	ann.must("POST", "/api/lobby/"+ev.Code+"/enter", none, nil)
	if l := shut(ann); len(l) != 1 || l[0].ID != code {
		t.Errorf("the lobby that Ann left for another: %+v", l)
	}
	ann.must("POST", at+"/reopen", none, nil)
	ann.must("POST", at+"/enter", none, nil)
	v = lobbyView{}
	if eve.must("POST", "/api/lobby/"+ev.Code, map[string]any{"look": true}, &v); v.Seats[2] != nil {
		t.Errorf("Ann is in two lobbies: %+v", v)
	}

	// After a day it is gone for good.
	ann.must("POST", at, map[string]any{"close": true}, nil)
	h.s.sweepLobbies()
	if len(shut(ann)) != 1 {
		t.Error("it was dropped too soon")
	}
	if err := h.s.withAnyLobby(code, func(l *lobby) error { l.shut.At = time.Now().Add(-holdShut - time.Minute); return nil }); err != nil {
		t.Fatal(err)
	}
	h.s.sweepLobbies()
	if c := ann.do("POST", at+"/reopen", none, nil); c != 422 || len(shut(ann)) != 0 {
		t.Errorf("a lobby closed for more than a day opens again: %d", c)
	}
}
