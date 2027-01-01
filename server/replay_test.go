package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/coder/websocket"
)

// Those who played a game can watch it again once it is over, and nobody else.
func TestReplay(t *testing.T) {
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

	until(t, dial(ann, "/ws/replay/"+id), "a replay of a game that goes on", gone)
	seats := [2]*websocket.Conn{dial(ann, "/ws/game/"+id), dial(bob, "/ws/game/"+id)}
	var life [2][]int // after each move, as the players saw it
	moves, turn := 0, 0
	for n := range 60 {
		var v [2]toBrowser
		for i, ws := range seats {
			v[i] = until(t, ws, "the game", view)
		}
		turn = v[0].View.State.Turn
		for i := range life {
			life[i] = append(life[i], v[0].View.State.Players[i].Life+100*len(v[0].View.State.Players[i].Hand))
		}
		if n == 30 { // the server starts anew
			for _, ws := range seats {
				ws.CloseNow()
			}
			h.s.Close()
			seats = [2]*websocket.Conn{dial(ann, "/ws/game/"+id), dial(bob, "/ws/game/"+id)}
			for i, ws := range seats {
				v[i] = until(t, ws, "the game", view)
			}
		}
		who := v[0].View.Waiting
		d := v[who].View.Decision
		m := fromBrowser{T: "answer", Seat: who, Seq: d.Seq}
		if d.Kind != "attack" && d.Kind != "block" {
			for i := range max(1, d.Min) {
				m.Answer.Picks = append(m.Answer.Picks, i)
			}
		}
		say(t, seats[who], m)
		moves++
	}
	for _, ws := range seats {
		turn = until(t, ws, "the game", view).View.State.Turn // the last move may have begun another one
	}
	say(t, seats[1], fromBrowser{T: "concede", Seat: 1})
	moves++
	until(t, seats[0], "the end", func(m toBrowser) bool { return m.T == "view" && m.View.State.Over })

	until(t, dial(eve, "/ws/game/nothing"), "a game that is none", gone)
	if _, err := eve.dialAt("/ws/replay/" + id); err == nil {
		t.Error("a stranger sees the replay")
	}
	ws := dial(ann, "/ws/replay/"+id)
	r := until(t, ws, "the moves", func(m toBrowser) bool { return m.T == "replay" })
	if len(r.Moves) != moves || !r.Open || r.Seat != 0 {
		t.Fatalf("%d moves, not %d; seat %d", len(r.Moves), moves, r.Seat)
	}
	turns := 0
	for _, m := range r.Moves {
		turns = max(turns, m.Turn)
	}
	if turns != turn {
		t.Errorf("there are %d turns, not %d", turns, turn)
	}
	at := func(n, seat int, open bool) toBrowser {
		t.Helper()
		say(t, ws, fromBrowser{T: "go", Seq: n, Seat: seat, On: open})
		m := until(t, ws, "the replay", view)
		if *m.At != n || m.Stray || m.View.You != seat || m.View.Base != nil || m.View.Decision != nil && m.View.Decision.Options != nil {
			t.Errorf("asked for %d, got %d: %+v", n, *m.At, m)
		}
		return m
	}
	for _, n := range []int{0, 1, 2, 59, 20, 40} {
		m := at(n, 0, false)
		for i := range life {
			if p := m.View.State.Players[i]; p.Life+100*len(p.Hand) != life[i][n] {
				t.Errorf("after %d moves, player %d has %d life and %d cards", n, i, p.Life, len(p.Hand))
			}
		}
		if hands(m.View, 0) != len(m.View.State.Players[0].Hand) || hands(m.View, 1) != 0 {
			t.Error("Ann does not see her side of it")
		}
	}
	if m := at(40, 1, false); hands(m.View, 1) == 0 || hands(m.View, 0) != 0 || !m.Jump {
		t.Error("Bob's side is not to be seen")
	}
	if m := at(40, 1, true); hands(m.View, 0) == 0 || hands(m.View, 1) == 0 {
		t.Error("the hands are not open")
	}
	if m := at(41, 1, true); m.Jump {
		t.Error("the next move is a jump")
	}
	if m := at(moves, 1, true); !m.View.State.Over || m.View.State.Winner != 0 {
		t.Error("it does not end as it did")
	}
	for b, want := range map[*browser]string{ann: "won", bob: "lost"} {
		var l pastGames
		if b.must("GET", "/api/replays", nil, &l); len(l.Games) != 1 || l.Games[0].Result != want || l.Games[0].ID != id {
			t.Errorf("past games are %+v", l)
		}
	}
	if c := ann.do("GET", "/api/admin/log/"+id, nil, nil); c != 404 {
		t.Errorf("anybody can have the log: %d", c)
	}
	var none pastGames
	if eve.must("GET", "/api/replays", nil, &none); len(none.Games) != 0 {
		t.Errorf("a stranger has %+v", none)
	}
}

type pastGames struct {
	Games []pastGame
	Count map[string]int
}

// However many duels somebody had in the adventure, their games with friends can be found.
func TestPastGamesOf(t *testing.T) {
	h := newHost(t)
	ann := h.browser("Ann")
	id := meet(ann, h.browser("Bob"), "Red", "Blue")
	mb, state, tape, _, err := h.s.store.Game(id)
	if err != nil {
		t.Fatal(err)
	}
	var m meta
	json.Unmarshal(mb, &m)
	add := func(id, of string) {
		m.For = of
		mb, _ := json.Marshal(m)
		if err := errors.Join(h.s.store.AddGame(id, mb, state, tape, m.Player), h.s.store.EndGame(id)); err != nil {
			t.Fatal(err)
		}
	}
	add("f", "friends")
	add("b", "brew")
	for i := range 45 {
		add(fmt.Sprint("a", i), "adventure")
	}
	var l pastGames
	ann.must("GET", "/api/replays", nil, &l)
	if len(l.Games) != 40 || l.Count["adventure"] != 45 || l.Count["friends"] != 1 || l.Count["decks"] != 1 {
		t.Errorf("%d games of %v", len(l.Games), l.Count)
	}
	l = pastGames{}
	if ann.must("GET", "/api/replays?of=friends", nil, &l); len(l.Games) != 1 || l.Games[0].ID != "f" || l.Count["adventure"] != 45 {
		t.Errorf("with friends: %+v", l)
	}
	ann.must("POST", "/api/replays/a3/keep", map[string]bool{"on": true}, nil)
	l = pastGames{}
	if ann.must("GET", "/api/replays?of=kept", nil, &l); len(l.Games) != 1 || l.Games[0].ID != "a3" || !l.Games[0].Kept || l.Count["kept"] != 1 {
		t.Errorf("kept: %+v", l)
	}
	if c := h.browser("Eve").do("POST", "/api/replays/a3/keep", map[string]bool{"on": true}, nil); c != 422 {
		t.Errorf("a stranger keeps a game: %d", c)
	}
	if c := ann.do("GET", "/api/replays?of=else", nil, nil); c != 422 {
		t.Errorf("games of nothing: %d", c)
	}
}
