package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
)

// looker follows a lobby like a page does.
type looker struct {
	t    *testing.T
	got  chan lobbyView
	stop func()
}

func (b *browser) look(code string) *looker {
	b.t.Helper()
	ws, err := b.dialAt("/ws/lobby/" + code)
	if err != nil {
		b.t.Fatal(err)
	}
	l := &looker{b.t, make(chan lobbyView, 50), func() { ws.CloseNow() }}
	go func() {
		defer close(l.got)
		for {
			_, raw, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			var v lobbyView
			json.Unmarshal(raw, &v)
			l.got <- v
		}
	}()
	return l
}

func (l *looker) until(what string, ok func(lobbyView) bool) (v lobbyView) {
	l.t.Helper()
	late := time.After(5 * time.Second)
	for {
		select {
		case x, open := <-l.got:
			if !open {
				l.t.Fatalf("the connection closed before %s", what)
			}
			if v = x; ok(v) {
				return v
			}
		case <-late:
			l.t.Fatalf("waited in vain for %s; the last was %+v", what, v)
		}
	}
}

func ready(deck string) map[string]any {
	return map[string]any{"ready": map[string]string{"deck": deck}}
}

func TestLobby(t *testing.T) {
	h := newHost(t)
	defer h.ts.CloseClientConnections()
	ann, bob, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Eve")
	name := data.Commander().Precons[0].Name
	var a, b brewView
	ann.must("POST", "/api/brews", map[string]any{"precon": name}, &a)
	bob.must("POST", "/api/brews", map[string]any{"precon": name}, &b)

	var v, again lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindCube}, &again)
	if v.Code == "" || again.Code != v.Code || again.Kind != kindRegular {
		t.Fatalf("got %+v, then %+v", v, again)
	}
	at := "/api/lobby/" + v.Code
	la := ann.look(v.Code)
	la.until("Ann", func(v lobbyView) bool { return v.Seats[0] != nil && v.Seats[0].Here && v.Seats[1] == nil })
	lb := bob.look(v.Code)
	la.until("Bob", func(v lobbyView) bool { return v.Seats[1] != nil && v.Seats[1].Here && v.Seats[1].Name == "Bob" })
	eve.look(v.Code).until("a full lobby", func(v lobbyView) bool { return v.T == "full" })
	eve.look("NOSUCH").until("no lobby", func(v lobbyView) bool { return v.T == "gone" })
	if c := eve.do("POST", at, map[string]any{"kind": kindCube}, nil); c != 422 {
		t.Errorf("Eve can change the lobby: %d", c)
	}

	// Either can change the kind, which the other sees, and nobody is ready then.
	ann.must("POST", at, ready("Red"), nil)
	lb.until("Ann being ready", func(v lobbyView) bool { return v.Seats[0].Ready })
	bob.must("POST", at, map[string]any{"kind": kindCommander}, nil)
	la.until("the new kind", func(v lobbyView) bool { return v.Kind == kindCommander && !v.Seats[0].Ready })
	if c := ann.do("POST", at, ready("Red"), nil); c != 422 {
		t.Errorf("a starter can play Commander: %d", c)
	}
	if c := bob.do("POST", at, ready("brew:"+a.ID), nil); c != 422 {
		t.Errorf("Bob can play Ann's deck: %d", c)
	}

	// So it is with a long game.
	ann.must("POST", at, ready("brew:"+a.ID), nil)
	bob.must("POST", at, map[string]any{"long": true}, nil)
	la.until("a long game", func(v lobbyView) bool { return v.Long && v.Kind == kindCommander && !v.Seats[0].Ready })

	// Somebody who thinks again is not ready.
	ann.must("POST", at, ready("brew:"+a.ID), nil)
	ann.must("POST", at, ready(""), nil)
	bob.must("POST", at, ready("brew:"+b.ID), &v)
	if v.Game != "" || v.Seats[0].Ready || !v.Seats[1].Ready {
		t.Fatalf("got %+v", v)
	}
	ann.must("POST", at, ready("brew:"+a.ID), nil)
	game := la.until("the game", func(v lobbyView) bool { return v.Game != "" }).Game
	if g := lb.until("the game", func(v lobbyView) bool { return v.Game != "" }).Game; g != game {
		t.Fatalf("they are in games %s and %s", game, g)
	}
	if c := ann.do("POST", at, ready("brew:"+a.ID), nil); c != 422 {
		t.Errorf("a second game can start during the first: %d", c)
	}
	rm, err := h.s.room(game)
	if err != nil {
		t.Fatal(err)
	}
	rm.mu.Lock()
	waits := 1 - rm.g.D.Player // with nobody here, for the other one
	rm.asked, rm.left = time.Time{}, [2]time.Time{}
	if _, ok := rm.claim(waits); ok || !rm.meta.Long || !rm.deserted(waits) {
		t.Error("the win of a long game can be claimed")
	}
	for _, p := range rm.g.S.Players {
		if p.Life != 40 || len(p.Command) == 0 {
			t.Errorf("%s starts at %d life with %d commanders", p.Name, p.Life, len(p.Command))
		}
	}
	rm.g.Concede(0)
	h.s.settle(rm)
	h.s.settle(rm)
	rm.mu.Unlock()
	la.until("the end of the game", func(v lobbyView) bool { return v.Game == "" && !v.Seats[0].Ready && !v.Seats[1].Ready })
	ann.must("GET", "/api/brew/"+a.ID, nil, &a)
	bob.must("GET", "/api/brew/"+b.ID, nil, &b)
	if a.Record != [3]int{0, 1, 0} || b.Record != [3]int{1, 0, 0} || a.Games[0].Foe != "Bob" || b.Games[0].Foe != "Ann" {
		x, _ := json.Marshal([]any{a.Games, b.Games})
		t.Errorf("the records are %s", x)
	}

	// A deck that is taken apart after its owner was ready cannot be played.
	ann.must("POST", at, ready("brew:"+a.ID), nil)
	ann.must("POST", "/api/brew/"+a.ID, map[string]any{"deck": []string{}, "leads": a.Leads}, nil)
	if c := bob.do("POST", at, ready("precon:"+name), nil); c != 422 {
		t.Errorf("a broken deck can be played: %d", c)
	}

	// Bob's seat is kept for a while after he is gone, and then Eve may have it.
	lb.stop()
	la.until("Bob being away", func(v lobbyView) bool { return v.Seats[1] != nil && !v.Seats[1].Here })
	eve.look(v.Code).until("a full lobby", func(v lobbyView) bool { return v.T == "full" })
	l := h.s.lobby(v.Code)
	l.mu.Lock()
	l.seats[1].left = time.Now().Add(-2 * holdSeat)
	l.mu.Unlock()
	le := eve.look(v.Code)
	le.until("a seat", func(v lobbyView) bool { return v.T == "lobby" && v.You == 1 })
	bob.look(v.Code).until("a full lobby", func(v lobbyView) bool { return v.T == "full" })

	// One who leaves makes room at once, and the last closes the lobby.
	ann.must("POST", at+"/leave", map[string]any{}, nil)
	la.until("leaving", func(v lobbyView) bool { return v.T == "gone" })
	le.until("an empty seat", func(v lobbyView) bool { return v.Seats[0] == nil })
	eve.must("POST", at+"/leave", map[string]any{}, nil)
	if bob.must("POST", at+"/enter", map[string]any{}, &v); v.T != "gone" || len(h.s.lobbies) != 0 {
		t.Errorf("the empty lobby is still there: %+v", v)
	}
}

func TestAvatar(t *testing.T) {
	h := newHost(t)
	defer h.ts.CloseClientConnections()
	ann, bob := h.browser("Ann"), h.browser("Bob")
	var me struct{ Name, Avatar string }
	if ann.must("GET", "/api/me", nil, &me); !goodAvatar.MatchString(me.Avatar) || !strings.HasPrefix(me.Avatar, "ooze-") {
		t.Errorf("a new guest looks like %q", me.Avatar)
	}
	const look = "dragon-1e2050-2864d2-facd50"
	for _, bad := range []string{"", "dragon", "dragon-1e2050-2864d2", "<b>-1e2050-2864d2-facd50", look + "-000000", "dragon-1e2050-2864d2-xxxxxx"} {
		if c := ann.do("POST", "/api/account", map[string]string{"name": "Ann", "avatar": bad}, nil); c != 422 {
			t.Errorf("%q is taken for a picture: %d", bad, c)
		}
	}
	ann.must("POST", "/api/account", map[string]string{"name": "Anna", "avatar": look}, nil)
	if ann.must("GET", "/api/me", nil, &me); me.Name != "Anna" || me.Avatar != look {
		t.Errorf("got %+v", me)
	}
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &v)
	if bob.must("POST", "/api/lobby/"+v.Code+"/enter", map[string]any{}, &v); v.Seats[0].Avatar != look || !goodAvatar.MatchString(v.Seats[1].Avatar) {
		t.Errorf("the lobby shows %+v and %+v", v.Seats[0], v.Seats[1])
	}
	ws, err := bob.dial(meet(ann, bob, "Red", "Blue"))
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := ws.Read(t.Context())
	var m toBrowser
	if json.Unmarshal(raw, &m); err != nil || m.T != "faces" || len(m.Faces) != 2 || m.Faces[0] != look || !goodAvatar.MatchString(m.Faces[1]) {
		t.Errorf("the game begins with %s, %v", raw, err)
	}
}
