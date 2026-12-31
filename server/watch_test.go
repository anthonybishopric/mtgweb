package server

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/engine"
)

// until reads messages until one passes.
func until(t *testing.T, ws *websocket.Conn, what string, ok func(toBrowser) bool) toBrowser {
	t.Helper()
	for {
		m, err := next(ws)
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if ok(m) {
			return m
		}
	}
}

func say(t *testing.T, ws *websocket.Conn, m fromBrowser) {
	t.Helper()
	b, _ := json.Marshal(m)
	if err := ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func hands(v *engine.View, p int) (known int) {
	for _, id := range v.State.Players[p].Hand {
		if v.State.Cards[id].Def != "" {
			known++
		}
	}
	return
}

func TestWatch(t *testing.T) {
	h := newHost(t)
	ann, bob, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Eve")
	id := meet(ann, bob, "Red", "Blue")
	dial := func(b *browser, path string) *websocket.Conn {
		t.Helper()
		ws, err := b.dialAt(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		return ws
	}
	gone := func(m toBrowser) bool { return m.T == "gone" }
	view := func(m toBrowser) bool { return m.T == "view" }
	shared := func(m toBrowser) bool { return m.T == "shared" }

	// Nobody can watch before a player has made a link.
	a := dial(ann, "/ws/game/"+id)
	first := until(t, a, "Ann's side", view)
	seat := first.Seat
	if m := until(t, a, "no link", shared); m.Code != "" || slices.Max(m.Watch) != 0 {
		t.Fatalf("got %+v", m)
	}
	if _, err := eve.dial(id); err == nil {
		t.Fatal("Eve can open the game")
	}
	until(t, dial(eve, "/ws/watch/"+id), "no such link", gone)
	if _, err := eve.dialAt("/ws/watch/"); err == nil {
		t.Fatal("there is a link without a code")
	}
	say(t, a, fromBrowser{T: "share", Seat: seat, On: true})
	code := until(t, a, "a link", func(m toBrowser) bool { return shared(m) && m.Code != "" }).Code
	if len(code) < 20 || code == id {
		t.Fatalf("the code is %q", code)
	}

	// Bob has no link of his own, is not told Ann's, and cannot watch with it.
	b := dial(bob, "/ws/game/"+id)
	until(t, b, "Bob's side", view)
	if m := until(t, b, "his link", shared); m.Code != "" || m.Seat == seat {
		t.Fatalf("Bob is told %+v", m)
	}
	until(t, dial(bob, "/ws/watch/"+code), "being refused", gone)

	// Eve sees Ann's hand and not Bob's, and not how a question can be answered.
	e := dial(eve, "/ws/watch/"+code)
	check := func(m toBrowser) {
		t.Helper()
		v := m.View
		if m.Seat != seat || v.You != seat || hands(v, seat) != len(v.State.Players[seat].Hand) || len(v.State.Players[seat].Hand) == 0 {
			t.Fatalf("Eve sees seat %d and %d cards of its hand", v.You, hands(v, seat))
		}
		if n := hands(v, 1-seat); n != 0 {
			t.Fatalf("Eve sees %d cards in the hand of the other", n)
		}
		if v.Base != nil || v.Ans != nil || v.Beside != nil || v.Decision != nil && len(v.Decision.Options) > 0 {
			t.Fatalf("Eve is asked %+v", v.Decision)
		}
	}
	check(until(t, e, "the game", view))
	for _, ws := range []*websocket.Conn{a, b} {
		if m := until(t, ws, "somebody watching", func(m toBrowser) bool { return shared(m) && slices.Max(m.Watch) > 0 }); m.Watch[seat] != 1 || m.Watch[1-seat] != 0 {
			t.Fatalf("they are told %v", m.Watch)
		}
	}

	// She can do nothing, for either side.
	rm, err := h.s.room(id)
	if err != nil {
		t.Fatal(err)
	}
	now := func() (seq, rev, who int, over bool) {
		rm.mu.Lock()
		defer rm.mu.Unlock()
		return rm.g.D.Seq, rm.rev, rm.g.D.Player, rm.g.S.Over
	}
	seq, rev, who, _ := now()
	for s := range 2 {
		for _, m := range []fromBrowser{{T: "answer", Seq: seq, Answer: engine.Answer{Picks: []int{0}}}, {T: "concede"}, {T: "claim"}, {T: "full", On: true}, {T: "share"}} {
			m.Seat = s
			say(t, e, m)
			until(t, e, "being refused", func(m toBrowser) bool { return m.T == "error" })
		}
	}
	if s, r, w, over := now(); s != seq || r != rev || w != who || over {
		t.Fatal("somebody who watches changed the game")
	}

	// She does not count as somebody who is here.
	rm.mu.Lock()
	if len(rm.conns) != 2 || len(rm.watchers) != 1 {
		t.Errorf("%d play and %d watch", len(rm.conns), len(rm.watchers))
	}
	rm.mu.Unlock()

	// She sees what happens, also after the server has been replaced.
	seats := map[int]*websocket.Conn{seat: a, 1 - seat: b}
	say(t, seats[who], fromBrowser{T: "answer", Seat: who, Seq: seq, Answer: engine.Answer{Picks: []int{0}}})
	check(until(t, e, "the next view", view))
	h.stop()
	h.start()
	e = dial(eve, "/ws/watch/"+code)
	check(until(t, e, "the game after a restart", view))
	a = dial(ann, "/ws/game/"+id)
	if m := until(t, a, "the same link", shared); m.Code != code {
		t.Fatalf("the link is now %q", m.Code)
	}

	// Taking the link back ends it, and a new one is another.
	say(t, a, fromBrowser{T: "share", Seat: seat})
	until(t, a, "no link", func(m toBrowser) bool { return shared(m) && m.Code == "" && slices.Max(m.Watch) == 0 })
	until(t, e, "the end", gone)
	until(t, dial(eve, "/ws/watch/"+code), "no such link", gone)
	say(t, a, fromBrowser{T: "share", Seat: seat, On: true})
	again := until(t, a, "a new link", func(m toBrowser) bool { return shared(m) && m.Code != "" }).Code
	if again == code {
		t.Fatal("the old link works again")
	}

	// A game that nobody plays goes, whoever watches.
	e = dial(eve, "/ws/watch/"+again)
	until(t, e, "the game", view)
	a.CloseNow()
	for late := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		rm, err = h.s.room(id)
		if err != nil {
			t.Fatal(err)
		}
		rm.mu.Lock()
		n := len(rm.conns)
		rm.mu.Unlock()
		if n == 0 {
			break
		} else if time.Now().After(late) {
			t.Fatal("Ann is still here")
		}
	}
	h.s.Sweep(0)
	for {
		if _, err := next(e); err != nil {
			break
		}
	}
	if rm.mu.Lock(); !rm.gone {
		t.Error("the game stays in memory for those who watch")
	}
	rm.mu.Unlock()
}
