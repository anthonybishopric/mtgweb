package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// look reads what a page is told about its lobby until ok, and returns that.
func look(t *testing.T, ws *websocket.Conn, ok func(lobbyView) bool) (v lobbyView) {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("the lobby does not get there: %v; last %+v", err, v)
		}
		v = lobbyView{}
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		if ok(v) {
			return v
		}
	}
}

func both(v lobbyView) bool {
	return v.T == "lobby" && v.Seats[0] != nil && v.Seats[1] != nil && v.Seats[0].Here && v.Seats[1].Here
}

func TestLobbySurvivesRestart(t *testing.T) {
	for _, how := range []string{"deploy", "crash"} {
		t.Run(how, func(t *testing.T) {
			h := newHost(t)
			ann, bob, cat := h.browser("Ann"), h.browser("Bob"), h.browser("Cat")
			var v lobbyView
			ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
			at, ws := "/api/lobby/"+v.Code, "/ws/lobby/"+v.Code
			ann.must("POST", at, map[string]any{"long": true}, nil)
			open := func() (a, b *websocket.Conn) {
				t.Helper()
				a, err := ann.dialAt(ws)
				if err != nil {
					t.Fatal(err)
				}
				if b, err = bob.dialAt(ws); err != nil {
					t.Fatal(err)
				}
				look(t, a, both)
				look(t, b, both)
				return
			}
			a, _ := open()
			ann.must("POST", at, ready("Green"), nil)
			look(t, a, func(v lobbyView) bool { return v.Seats[0].Ready })
			restart := func() {
				if how == "deploy" {
					h.s.Close()
				}
				h.stop()
				h.start()
			}
			restart()

			// Nobody loses their seat or their deck.
			v = lobbyView{}
			cat.must("POST", at+"/enter", map[string]any{}, &v)
			if v.T != "lobby" || v.You != 2 {
				t.Fatalf("Cat has the seat of somebody else: %+v", v)
			}
			cat.must("POST", at+"/leave", map[string]any{}, nil)
			a, b := open()
			v = lobbyView{}
			ann.must("POST", at, map[string]any{"look": true}, &v)
			if !v.Long || !v.Seats[0].Ready || v.Seats[1].Ready {
				t.Fatalf("the lobby has changed: %+v", v)
			}
			var again lobbyView
			bob.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &again)
			if again.Code != v.Code {
				t.Error("Bob gets another lobby")
			}
			bob.must("POST", at, ready("Red"), nil)
			game := look(t, a, func(v lobbyView) bool { return v.Game != "" }).Game
			look(t, b, func(v lobbyView) bool { return v.Game == game })
			restart()

			v = lobbyView{}
			ann.must("POST", at, map[string]any{"look": true}, &v)
			if v.Game != game {
				t.Fatalf("the game is lost: %+v", v)
			}
			// It ends, but the server stops before the lobby hears of that.
			if err := h.st.EndGame(game); err != nil {
				t.Fatal(err)
			}
			restart()
			open()
			v = lobbyView{}
			if ann.must("POST", at, map[string]any{"look": true}, &v); v.Game != "" || v.Busy {
				t.Errorf("the lobby waits for a game that is over: %+v", v)
			}
			ann.must("POST", at+"/leave", map[string]any{}, nil)
			bob.must("POST", at+"/leave", map[string]any{}, nil)
			l, err := h.st.Lobbies() // it only waits to be opened again
			var x savedLobby
			if err != nil || len(l) != 1 || json.Unmarshal(l[0].Data, &x) != nil || x.Shut == nil {
				t.Errorf("an empty lobby stays: %v %v", l, err)
			}
		})
	}
}

// For a moment during a deploy there are two servers.
func TestLobbyAtTwoServers(t *testing.T) {
	h := newHost(t)
	ann, bob := h.browser("Ann"), h.browser("Bob")
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
	at := "/api/lobby/" + v.Code
	if _, err := ann.dialAt("/ws/lobby/" + v.Code); err != nil {
		t.Fatal(err)
	}
	old := *h
	h.start()
	defer old.stop()
	bob.must("POST", at+"/enter", map[string]any{}, nil)
	bob.must("POST", at, ready("Red"), nil)
	old.s.Close()
	v = lobbyView{}
	ann.must("POST", at, ready("Green"), &v)
	if v.Game == "" {
		t.Fatalf("no game: %+v", v)
	}
}

func TestOldLobbiesClose(t *testing.T) {
	h := newHost(t)
	ann, bob := h.browser("Ann"), h.browser("Bob")
	var v, w lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
	bob.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &w)
	if err := h.s.withLobby(v.Code, func(l *lobby) error { l.used = time.Now().Add(-holdLobby - time.Minute); return nil }); err != nil {
		t.Fatal(err)
	}
	h.stop()
	h.start()
	h.s.sweepLobbies()
	ann.must("POST", "/api/lobby/"+v.Code+"/enter", map[string]any{}, &v)
	if v.T != "gone" {
		t.Errorf("the old lobby is still there: %+v", v)
	}
	bob.must("POST", "/api/lobby/"+w.Code+"/enter", map[string]any{}, &w)
	if w.T != "lobby" {
		t.Errorf("the other lobby closed too: %+v", w)
	}
}
