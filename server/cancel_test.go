package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestCancel(t *testing.T) {
	h := newHost(t)
	defer func() { h.ts.CloseClientConnections() }()
	ann, bob, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Eve")
	none := map[string]any{}
	games := func(b *browser) (l []openGame) { b.must("GET", "/api/games", nil, &l); return }
	waiting := func(b *browser) (l []openTable) { b.must("GET", "/api/waiting", nil, &l); return }

	// A game of a lobby, which can start another afterwards.
	begin := func(long bool) (at, game string) {
		var v lobbyView
		ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
		at = "/api/lobby/" + v.Code
		ann.must("POST", at, map[string]any{"long": long}, nil)
		bob.must("POST", at+"/enter", none, nil)
		ann.must("POST", at, ready("Green"), nil)
		v = lobbyView{}
		if bob.must("POST", at, ready("Red"), &v); v.Game == "" {
			t.Fatalf("no game: %+v", v)
		}
		return at, v.Game
	}
	at, game := begin(true)
	if c := eve.do("POST", "/api/game/"+game+"/cancel", none, nil); c != 422 {
		t.Errorf("Eve cancels a game of others: %d", c)
	}
	ws, err := ann.dial(game)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if _, err := next(ws); err != nil { // she is in it now
		t.Fatal(err)
	}
	bob.must("POST", "/api/game/"+game+"/cancel", none, nil)
	told := false
	for !told {
		var m toBrowser
		if m, err = next(ws); err != nil {
			t.Fatalf("Ann is not told: %v", err)
		}
		told = m.T == "gone" && m.Error == "Bob canceled this game"
	}
	if len(games(ann)) != 0 || len(games(bob)) != 0 {
		t.Error("the game is still there")
	}
	var v lobbyView
	if ann.must("POST", at, map[string]any{"look": true}, &v); v.Game != "" || v.Busy {
		t.Errorf("the lobby waits for a canceled game: %+v", v)
	}
	ann.must("POST", at, map[string]any{"close": true}, nil)
	v = lobbyView{}
	if bob.must("POST", at+"/enter", none, &v); v.T != "gone" {
		t.Errorf("the lobby is still open: %+v", v)
	}

	// Games that nobody plays go away after a day, but not long ones or those looked at.
	at, long := begin(true)
	h.oldEvent(eve, "sealed", six()...)
	var evs []struct{ ID string }
	eve.must("GET", "/api/events", nil, &evs)
	var e eventView
	eve.must("GET", "/api/event/"+evs[0].ID, nil, &e)
	eve.must("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": slices.Repeat([]string{"Forest"}, 40)}, nil)
	play := func() string {
		var r struct{ Out struct{ Game string } }
		eve.must("POST", "/api/event/"+e.ID+"/play", none, &r)
		return r.Out.Game
	}
	first := play()
	h.s.sweepGames()
	if play() != first {
		t.Fatal("a new game is gone")
	}
	back := func() {
		db, err := sql.Open("sqlite", h.db)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`UPDATE games SET updated = ?`, time.Now().UTC().Add(-holdGame-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	back()
	seen, err := eve.dial(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next(seen); err != nil {
		t.Fatal(err)
	}
	h.s.sweepGames()
	if len(games(eve)) != 1 {
		t.Error("a game that somebody looks at is gone")
	}
	seen.CloseNow()
	for end := time.Now().Add(5 * time.Second); len(games(eve)) > 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h.s.sweepGames()
	}
	if len(games(eve)) != 0 || len(games(ann)) != 1 || games(ann)[0].ID != long {
		t.Errorf("left are %+v and %+v", games(eve), games(ann))
	}
	if second := play(); second == first || second == "" {
		t.Error("the match cannot go on")
	}
	eve.must("POST", "/api/event/"+e.ID+"/drop", none, nil)
	for end := time.Now().Add(5 * time.Second); len(games(eve)) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the game of a dropped event stays")
		}
	}
	bob.must("POST", "/api/game/"+long+"/cancel", none, nil)
	ann.must("POST", at, map[string]any{"close": true}, nil)

	// A draft ends for all.
	id := gather(t, draftable(), true, ann, bob)
	if c := eve.do("POST", "/api/pod/"+id, map[string]any{"cancel": true}, nil); c != 422 {
		t.Errorf("Eve cancels a draft of others: %d", c)
	}
	ann.must("POST", "/api/pod/"+id, map[string]any{"cancel": true}, nil)
	h.stop()
	h.start()
	var p podView
	if bob.must("POST", "/api/pod/"+id, none, &p); p.T != "gone" || p.By != "Ann" {
		t.Errorf("Bob sees %+v", p)
	}
	for _, x := range waiting(bob) {
		if x.ID == id {
			t.Errorf("Bob waits for %+v", x)
		}
	}
	// And so does its tournament, with the games in it.
	id = gather(t, draftable(), true, ann, bob)
	if err := h.s.withPod(id, func(x *pod) (bool, error) {
		for x.p.Stage == "draft" {
			for i := range x.p.People {
				if x.p.Choosing(i) {
					if err := x.p.Take(i, []int{0}, h.s.limitedCard); err != nil {
						return false, err
					}
				}
			}
		}
		return true, h.s.handOut(x)
	}); err != nil {
		t.Fatal(err)
	}
	p = podView{}
	ann.must("POST", "/api/pod/"+id, none, &p)
	if p.Stage != "play" {
		t.Fatalf("the draft is at %s", p.Stage)
	}
	ann.must("GET", "/api/event/"+p.Event, nil, &e)
	ann.must("POST", "/api/event/"+p.Event+"/deck", map[string]any{"deck": e.Deck}, nil)
	var q podView
	bob.must("POST", "/api/pod/"+id, none, &q)
	bob.must("GET", "/api/event/"+q.Event, nil, &e)
	bob.must("POST", "/api/event/"+q.Event+"/deck", map[string]any{"deck": e.Deck}, nil)
	ann.must("POST", "/api/pod/"+id, map[string]any{"ready": true}, nil)
	l := games(ann)
	if len(l) != 1 || l[0].Pod != id || len(l[0].With) != 1 || l[0].With[0] != "Bob" {
		t.Fatalf("Ann plays %+v", l)
	}
	if c := ann.do("POST", "/api/game/"+l[0].ID+"/cancel", none, nil); c != 422 {
		t.Errorf("a single game of a tournament is canceled: %d", c)
	}
	bob.must("POST", "/api/pod/"+id, map[string]any{"cancel": true}, nil)
	if l := games(ann); len(l) != 0 {
		t.Errorf("the game stays: %+v", l)
	}
	e = eventView{}
	if ann.must("GET", "/api/event/"+p.Event, nil, &e); e.Stage != "over" || len(e.Deck) == 0 {
		t.Errorf("Ann's event is at %s with a deck of %d", e.Stage, len(e.Deck))
	}
}

func next(ws *websocket.Conn) (m toBrowser, err error) {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	_, b, err := ws.Read(ctx)
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

func six() (l []string) {
	for range 6 {
		l = append(l, draftable())
	}
	return
}
