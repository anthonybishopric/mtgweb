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
	cat, dan := h.browser("Cat"), h.browser("Dan")
	fill := func(at string) {
		cat.must("POST", at+"/enter", map[string]any{}, nil)
		dan.must("POST", at+"/enter", map[string]any{}, nil)
	}
	thin := func(at string) {
		cat.must("POST", at+"/leave", map[string]any{}, nil)
		dan.must("POST", at+"/leave", map[string]any{}, nil)
	}
	fill(at)
	eve.look(v.Code).until("a full lobby", func(v lobbyView) bool { return v.T == "full" })
	thin(at)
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

	bob.must("POST", at, map[string]any{"friendly": true}, nil)
	la.until("free mulligans", func(v lobbyView) bool { return v.Long && v.Friendly })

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
	rm.asked, rm.left = time.Time{}, make([]time.Time, 2)
	if _, ok := rm.claim(waits); ok || !rm.meta.Long || !rm.deserted(waits) {
		t.Error("the win of a long game can be claimed")
	}
	if l := rm.g.D.Options[1].Label; l != "Free mulligan" {
		t.Errorf("the first hand can go back with %q", l)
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

	// In a full lobby, Bob's seat is kept for a while after he is gone, and then Eve may have it.
	fill(at)
	lb.stop()
	la.until("Bob being away", func(v lobbyView) bool { return v.Seats[1] != nil && !v.Seats[1].Here })
	eve.look(v.Code).until("a full lobby", func(v lobbyView) bool { return v.T == "full" })
	if err := h.s.withLobby(v.Code, func(l *lobby) error { l.long, l.seats[1].left = false, time.Now().Add(-2*holdSeat); return nil }); err != nil {
		t.Fatal(err)
	}
	le := eve.look(v.Code)
	le.until("a seat", func(v lobbyView) bool { return v.T == "lobby" && v.You == 1 })
	bob.look(v.Code).until("a full lobby", func(v lobbyView) bool { return v.T == "full" })

	// One who leaves makes room at once, and the last closes the lobby.
	thin(at)
	ann.must("POST", at+"/leave", map[string]any{}, nil)
	la.until("leaving", func(v lobbyView) bool { return v.T == "gone" })
	le.until("an empty seat", func(v lobbyView) bool { return v.Seats[0] == nil })
	eve.must("POST", at+"/leave", map[string]any{}, nil)
	if bob.must("POST", at+"/enter", map[string]any{}, &v); v.T != "gone" {
		t.Errorf("the empty lobby is still there: %+v", v)
	}
	// The connections that end may look it up once more before it is forgotten.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		h.s.mu.Lock()
		n := len(h.s.lobbies)
		h.s.mu.Unlock()
		if n == 0 {
			break
		} else if time.Now().After(end) {
			t.Fatalf("%d lobbies stay in memory", n)
		}
	}
}

func TestTableOfThree(t *testing.T) {
	h := newHost(t)
	defer h.ts.CloseClientConnections()
	ann, bob, cat, dan := h.browser("Ann"), h.browser("Bob"), h.browser("Cat"), h.browser("Dan")
	name := data.Commander().Precons[0].Name
	var b brewView
	bob.must("POST", "/api/brews", map[string]any{"precon": name}, &b)
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindCommander}, &v)
	at := "/api/lobby/" + v.Code
	for _, x := range []*browser{dan, bob, cat} {
		x.must("POST", at+"/enter", map[string]any{}, nil)
	}
	ann.must("POST", at, ready("precon:"+name), nil)
	bob.must("POST", at, ready("brew:"+b.ID), nil)
	if cat.must("POST", at, ready("precon:"+name), &v); v.Game != "" {
		t.Fatal("a game starts before Dan is ready")
	}

	// Dan has never looked, so the seat can be given to others. Bob's cannot while he is there.
	lb := bob.look(v.Code)
	lb.until("Bob", func(v lobbyView) bool { return v.Seats[2].Here })
	if c := ann.do("POST", at, map[string]any{"free": 2}, nil); c != 422 {
		t.Errorf("Ann can take Bob's seat while he is there: %d", c)
	}
	ann.must("POST", at, map[string]any{"free": 1}, nil)
	if ann.must("POST", at, ready("precon:"+name), &v); v.Game == "" || v.Seats[1] != nil {
		t.Fatalf("three play, but got %+v", v)
	}
	v = lobbyView{}
	if dan.must("POST", at+"/enter", map[string]any{}, &v); v.Game != "" || !v.Busy {
		t.Errorf("Dan sees %+v", v)
	}
	game := lb.until("the game", func(v lobbyView) bool { return v.Game != "" }).Game
	if _, err := dan.dial(game); err == nil {
		t.Error("Dan can look at the game of the others")
	}

	// The game waits for somebody who is away. After a while anybody can go on without them.
	rm, err := h.s.room(game)
	if err != nil {
		t.Fatal(err)
	}
	rm.mu.Lock()
	away := rm.g.D.Player
	left := (away + 1) % 3
	rm.asked, rm.left = time.Time{}, make([]time.Time, 3)
	if d, ok := rm.claim(left); !ok || d != 0 {
		t.Errorf("claim: %v, %v", d, ok)
	}
	if _, ok := rm.claim(away); ok {
		t.Error("one can claim to be away oneself")
	}
	c := &conn{player: rm.meta.Player[left], send: make(chan []byte, 100), cancel: func() {}}
	for range 3 {
		c.known = append(c.known, map[string]bool{})
	}
	rm.conns[c] = true
	rm.mu.Unlock()
	h.s.handleMove(rm, c, fromBrowser{T: "claim", Seat: left})
	rm.mu.Lock()
	if s := rm.g.S; s.Over || !s.Players[away].Out || rm.g.D == nil || rm.g.D.Player == away {
		t.Fatalf("over: %v, out: %v", s.Over, s.Players[away].Out)
	}
	if d, ok := rm.claim(left); ok && d == 0 {
		t.Error("the next one has no time to come back")
	}
	delete(rm.conns, c)
	rm.g.Concede(left)
	last := 3 - away - left
	if !rm.g.S.Over || rm.g.S.Winner != last {
		t.Fatalf("over: %v, winner %d", rm.g.S.Over, rm.g.S.Winner)
	}
	h.s.settle(rm)
	rm.mu.Unlock()
	bob.must("GET", "/api/brew/"+b.ID, nil, &b)
	want := "lost"
	if last == 1 {
		want = "won"
	}
	if g := b.Games[0]; g.Result != want || g.Foe != "Ann, Cat" {
		t.Errorf("got %+v, want %s", g, want)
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

func TestSpeed(t *testing.T) {
	h := newHost(t)
	defer h.ts.CloseClientConnections()
	ann, bob := h.browser("Ann"), h.browser("Bob")
	const look = "dragon-1e2050-2864d2-facd50"
	game := meet(ann, bob, "Red", "Blue")
	is := func(b *browser, want string) {
		t.Helper()
		var me struct{ Speed string }
		if b.must("GET", "/api/me", nil, &me); me.Speed != want {
			t.Errorf("the speed is %q, want %q", me.Speed, want)
		}
		ws, err := b.dial(game)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		_, raw, err := ws.Read(t.Context())
		var m toBrowser
		if json.Unmarshal(raw, &m); err != nil || m.T != "faces" || m.Slow != (want == "slow") {
			t.Errorf("the game begins with %s, %v", raw, err)
		}
	}
	is(ann, "")
	ann.must("POST", "/api/account", map[string]string{"name": "Ann", "avatar": look, "speed": "slow"}, nil)
	is(ann, "slow")
	is(bob, "") // it is only for the one who asked
	ann.must("POST", "/api/account", map[string]string{"name": "Ann", "avatar": look}, nil)
	is(ann, "slow") // an old page does not know of it
	if c := ann.do("POST", "/api/account", map[string]string{"name": "Ann", "avatar": look, "speed": "warp"}, nil); c != 422 {
		t.Errorf("warp is taken for a speed: %d", c)
	}
	ann.must("POST", "/api/account", map[string]string{"name": "Ann", "avatar": look, "speed": ""}, nil)
	is(ann, "")
}
