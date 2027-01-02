package server

import (
	"slices"
	"testing"
	"time"
)

func TestReopenLobby(t *testing.T) {
	h := newHost(t)
	ann, bob, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Eve")
	none := map[string]any{}
	var code string
	listed := func(b *browser) bool {
		var l []openTable
		b.must("GET", "/api/waiting", nil, &l)
		return slices.ContainsFunc(l, func(x openTable) bool { return x.ID == code })
	}

	// Ann closes a lobby that Bob sits in, and Bob opens it again.
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
	code = v.Code
	at := "/api/lobby/" + code
	ann.must("POST", at, map[string]any{"long": true}, nil)
	bob.must("POST", at+"/enter", none, nil)
	bob.must("POST", at, ready("Red"), nil)
	if !listed(ann) || !listed(bob) {
		t.Error("an open lobby is not on the start page")
	}
	ann.must("POST", at, map[string]any{"close": true}, nil)
	if c := ann.do("POST", at, map[string]any{"look": true}, nil); c != 422 {
		t.Errorf("looking at a closed lobby: %d", c)
	}
	if listed(ann) || listed(bob) {
		t.Error("a closed lobby is on the start page")
	}
	v = lobbyView{}
	if bob.must("POST", at+"/enter", none, &v); v.T != "gone" || !v.Again || v.By != "Ann" {
		t.Errorf("Bob at the closed lobby: %+v", v)
	}
	v = lobbyView{}
	if eve.must("POST", at+"/enter", none, &v); v.T != "gone" || !v.Again || v.Mine || v.By != "Ann" {
		t.Errorf("Eve at the closed lobby: %+v", v)
	}
	bob.must("POST", at+"/reopen", none, nil)
	ann.must("POST", at+"/reopen", none, nil) // which it is already
	v = lobbyView{}
	bob.must("POST", at+"/enter", none, &v)
	if v.T != "lobby" || v.Code != code || !v.Long || v.You != 1 || v.Seats[0] == nil || v.Seats[0].Name != "Ann" || v.Seats[1].Ready {
		t.Errorf("the lobby after that: %+v", v)
	}
	if !listed(ann) || !listed(bob) {
		t.Error("it is not back on the start page")
	}

	// Ann joins Eve too, and opens a draft. None of that closes a lobby or takes her out of one, but
	// she is not ready any more where a game could start without her.
	ev := lobbyView{}
	eve.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &ev)
	eve.must("POST", "/api/lobby/"+ev.Code, ready("Red"), nil)
	ann.must("POST", at, map[string]any{"long": false}, nil)
	ann.must("POST", at, ready("Red"), nil)
	ann.must("POST", "/api/lobby/"+ev.Code+"/enter", none, nil)
	dr, again := lobbyView{}, lobbyView{}
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindDraft, "set": true}, &dr)
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindDraft, "set": true}, &again)
	if dr.Code == code || dr.Code != again.Code || dr.Kind != kindDraft {
		t.Errorf("the lobbies to draft in are %+v and %+v", dr, again)
	}
	v = lobbyView{}
	if bob.must("POST", at, map[string]any{"look": true}, &v); v.Kind != kindRegular || v.Seats[0] == nil || v.Seats[0].Ready {
		t.Errorf("the first lobby: %+v", v)
	}
	var l []openTable
	ann.must("GET", "/api/waiting", nil, &l)
	if len(l) != 3 || slices.ContainsFunc(l, func(x openTable) bool { return x.T != "lobby" || x.Mine != (x.ID != dr.Code) }) {
		t.Errorf("Ann is in %+v", l)
	}
	ann.must("POST", "/api/lobby/"+dr.Code+"/leave", none, nil)
	ann.must("POST", "/api/lobby/"+ev.Code+"/leave", none, nil)
	ann.must("POST", at, map[string]any{"long": true}, nil)
	bob.must("POST", at+"/leave", none, nil)

	// One who only has the link opens it for themselves.
	ann.must("POST", at, map[string]any{"close": true}, nil)
	eve.must("POST", at+"/reopen", none, nil)
	v = lobbyView{}
	if eve.must("POST", at+"/enter", none, &v); v.T != "lobby" || v.You != 0 || v.Seats[1] != nil || !v.Long {
		t.Errorf("Eve opens it with the link: %+v", v)
	}

	// Nobody comes back, so that it closes by itself, and the link still opens it.
	old := func(f func(l *lobby)) {
		t.Helper()
		if err := h.s.withAnyLobby(code, func(l *lobby) error { f(l); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	old(func(l *lobby) { l.used = time.Now().Add(-holdLong - time.Minute) })
	h.s.started = time.Now().Add(-2 * holdLong)
	h.s.sweepLobbies()
	v = lobbyView{}
	if ann.must("POST", at+"/enter", none, &v); v.T != "gone" || !v.Again || v.Mine || v.By != "" {
		t.Errorf("the lobby that nobody came back to: %+v", v)
	}
	ann.must("POST", at+"/reopen", none, nil)
	h.s.sweepLobbies()
	v = lobbyView{}
	if ann.must("POST", at+"/enter", none, &v); v.T != "lobby" {
		t.Errorf("it closes again at once: %+v", v)
	}

	// The link opens it for two weeks, and then it is gone for good, whether or not it has been cleared away.
	ann.must("POST", at, map[string]any{"close": true}, nil)
	old(func(l *lobby) { l.shut.At = time.Now().Add(-holdLong + time.Hour) })
	h.s.sweepLobbies()
	v = lobbyView{}
	if ann.must("POST", at+"/enter", none, &v); v.T != "gone" || !v.Again || !v.Mine {
		t.Errorf("the link after almost two weeks: %+v", v)
	}
	old(func(l *lobby) { l.shut.At = time.Now().Add(-holdLong - time.Minute) })
	for range 2 {
		v = lobbyView{}
		if ann.must("POST", at+"/enter", none, &v); v.T != "gone" || v.Again {
			t.Errorf("the link after two weeks: %+v", v)
		}
		if c := ann.do("POST", at+"/reopen", none, nil); c != 422 {
			t.Errorf("a lobby closed for more than two weeks opens again: %d", c)
		}
		h.s.sweepLobbies()
	}
}
