package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

// A person drafts the latest set with the AI's advice, builds the deck it
// suggests, and plays every match.
func TestEvent(t *testing.T) {
	h := newHost(t)
	b := h.browser("Ann")
	var sets []setInfo
	b.must("GET", "/api/sets", nil, &sets)
	if len(sets) < 150 {
		t.Fatalf("only %d sets", len(sets))
	}
	var e eventView
	b.must("POST", "/api/events", map[string]any{"kind": "draft", "sets": []string{sets[0].Code, sets[0].Code, sets[1].Code}}, &e)
	cards := func(l []limited.Picked) (out []*limited.Card) {
		for _, p := range l {
			if e.Cards[p.Set+"|"+p.Name] == nil {
				t.Fatalf("nothing is said about %v", p)
			}
			out = append(out, e.Cards[p.Set+"|"+p.Name])
		}
		return
	}
	var r struct {
		Event eventView
		Out   struct{ Game string }
	}
	for e.Stage == "draft" {
		pick := map[string]any{"cards": []int{limited.Pick(cards(e.Pack), cards(e.Pool))}, "have": len(e.Pool)}
		r.Event = eventView{}
		b.must("POST", "/api/event/"+e.ID+"/pick", pick, &r)
		was := len(e.Pool)
		e = r.Event
		r.Event = eventView{}
		b.must("POST", "/api/event/"+e.ID+"/pick", pick, &r) // the same click again
		if len(e.Pool) != was+1 || len(r.Event.Pool) != len(e.Pool) {
			t.Fatalf("had %d cards, then %d, then %d", was, len(e.Pool), len(r.Event.Pool))
		}
	}
	if c := h.browser("Eve").do("GET", "/api/event/"+e.ID, nil, nil); c != 422 {
		t.Errorf("a stranger sees the event: %d", c)
	}
	deck := limited.Build(cards(e.Pool))
	b.must("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": deck}, &r)
	games := 0
	for e = r.Event; e.Stage != "over"; games++ {
		if games > 12 {
			t.Fatal("the event does not end")
		}
		b.must("POST", "/api/event/"+e.ID+"/play", map[string]any{}, &r)
		game := r.Out.Game
		b.must("POST", "/api/event/"+e.ID+"/play", map[string]any{}, &r)
		if r.Out.Game != game {
			t.Fatal("a second game was started")
		}
		c := &client{b: b, db: data.Load().DB, ais: map[int]*ai.Player{}, last: map[int]*engine.View{}}
		var err error
		if c.ws, err = b.dial(game); err != nil {
			t.Fatal(err)
		}
		if games == 0 { // one game is played out, the others are given up
			for over := false; !over; {
				if over, err = c.next(); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			m, _ := json.Marshal(fromBrowser{T: "concede", Seat: 0})
			if err := c.ws.Write(t.Context(), websocket.MessageText, m); err != nil {
				t.Fatal(err)
			}
			for v := c.last[0]; v == nil || !v.State.Over; v = c.last[0] {
				if _, err := c.next(); err != nil {
					t.Fatal(err)
				}
			}
		}
		c.ws.CloseNow()
		e = eventView{}
		b.must("GET", "/api/event/"+r.Event.ID, nil, &e)
	}
	if len(e.Matches) != 3 || e.Won+e.Lost != 3 {
		t.Errorf("%d games gave %+v", games, e.Matches)
	}
	// A game against one of the others counts there and nowhere else.
	won, lost, played := e.Won, e.Lost, e.Games
	if c := b.do("POST", "/api/event/"+e.ID+"/rival", map[string]any{"seat": 0}, nil); c != 422 {
		t.Errorf("a game against oneself: %d", c)
	}
	b.must("POST", "/api/event/"+e.ID+"/rival", map[string]any{"seat": 6}, &r)
	rival := r.Out.Game
	b.must("POST", "/api/event/"+e.ID+"/rival", map[string]any{"seat": 6}, &r)
	if r.Out.Game != rival || rival == "" {
		t.Fatal("a second game was started")
	}
	ws, err := b.dial(rival)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{b: b, db: data.Load().DB, ais: map[int]*ai.Player{}, last: map[int]*engine.View{}, ws: ws}
	giveUp, _ := json.Marshal(fromBrowser{T: "concede", Seat: 0})
	if err := ws.Write(t.Context(), websocket.MessageText, giveUp); err != nil {
		t.Fatal(err)
	}
	for v := c.last[0]; v == nil || !v.State.Over; v = c.last[0] {
		if _, err := c.next(); err != nil {
			t.Fatal(err)
		}
	}
	ws.CloseNow()
	e = eventView{}
	b.must("GET", "/api/event/"+r.Event.ID, nil, &e)
	if len(e.Rivals) != 1 || e.Rivals[0] != (limited.Rival{Seat: 6, Games: [3]int{0, 1, 0}}) || e.Won != won || e.Lost != lost || e.Games != played || e.Stage != "over" {
		t.Errorf("after a game with a rival: %+v, %s", e.Rivals, e.Stage)
	}
	var all []struct{ Stage string }
	b.must("GET", "/api/events", nil, &all)
	if len(all) != 1 || all[0].Stage != "over" {
		t.Errorf("events are %+v", all)
	}
	var decks []deckLine
	b.must("GET", "/api/decks", nil, &decks)
	if len(decks) != 1 || !decks[0].Over || decks[0].Won != e.Won || decks[0].Lost != e.Lost || decks[0].Colors == "" || time.Since(decks[0].Date).Abs() > time.Hour {
		t.Fatalf("decks are %+v", decks)
	}
	if n := decks[0].Games; n != e.Games || n[0]+n[1]+n[2] != games {
		t.Errorf("%d games are counted as %v", games, n)
	}
	h.browser("Eve").must("GET", "/api/decks", nil, &decks)
	if len(decks) != 0 {
		t.Errorf("a stranger has %+v", decks)
	}
}

// A person drafts a cube, chooses a commander, and starts a Commander game.
func TestCommanderEvent(t *testing.T) {
	h := newHost(t)
	b := h.browser("Ann")
	var cubes []cubeInfo
	b.must("GET", "/api/cubes", nil, &cubes)
	if len(cubes) == 0 {
		t.Fatal("no cubes")
	}
	if c := b.do("POST", "/api/events", map[string]any{"kind": "commander", "sets": []string{"nothing"}}, nil); c != 422 {
		t.Errorf("a cube that is not there: %d", c)
	}
	var e eventView
	b.must("POST", "/api/events", map[string]any{"kind": "commander", "sets": []string{cubes[0].Code}}, &e)
	cards := func(l []limited.Picked) (out []*limited.Card) {
		for _, p := range l {
			out = append(out, e.Cards[p.Set+"|"+p.Name])
		}
		return
	}
	type result struct {
		Event eventView
		Out   struct{ Game string }
	}
	if e.Given != 3 || len(e.Pool) != 3 || len(e.Pack) != 20 {
		t.Fatalf("began with %d cards and a pack of %d", len(e.Pool), len(e.Pack))
	}
	for e.Stage == "draft" {
		best := limited.RankCommander(cards(e.Pack), cards(e.Pool))
		var r result
		b.must("POST", "/api/event/"+e.ID+"/pick", map[string]any{"cards": []int{best[0].Card, best[1].Card}, "have": len(e.Pool)}, &r)
		e = r.Event
	}
	d := limited.BuildCommander(cards(e.Pool))
	if c := b.do("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": d.Deck}, nil); c != 422 {
		t.Errorf("a deck without a commander: %d", c)
	}
	var r result
	b.must("POST", "/api/event/"+e.ID+"/deck", d, &r)
	for i, l := range r.Event.Leads {
		if (i == 0) != (len(l) > 0) {
			t.Errorf("seat %d shows its commanders as %v", i, l)
		}
	}
	b.must("POST", "/api/event/"+e.ID+"/play", map[string]any{}, &r)
	c := &client{b: b, db: data.Load().DB, ais: map[int]*ai.Player{}, last: map[int]*engine.View{}}
	var err error
	if c.ws, err = b.dial(r.Out.Game); err != nil {
		t.Fatal(err)
	}
	defer c.ws.CloseNow()
	for over := false; !over; {
		if over, err = c.next(); err != nil {
			t.Fatal(err)
		}
		if v := c.last[0]; v != nil && v.State.Turn == 1 {
			for p, x := range v.State.Players {
				if x.Start != 40 || len(v.State.Commanders) < 2 {
					t.Fatalf("player %d began with %d life, and there are %d commanders", p, x.Start, len(v.State.Commanders))
				}
			}
		}
	}
	e = eventView{}
	b.must("GET", "/api/event/"+r.Event.ID, nil, &e)
	if e.Won+e.Lost != 1 { // one game decides it
		t.Errorf("after a game, %d matches were won and %d lost", e.Won, e.Lost)
	}
}
