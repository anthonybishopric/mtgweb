package server

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

// oldEvent begins a draft as those against the computer were before they had
// tournaments. Those that are still going on are played to the end like that.
func (h *host) oldEvent(b *browser, kind string, sets ...string) (v eventView) {
	h.t.Helper()
	var me struct{ ID, Name string }
	b.must("GET", "/api/me", nil, &me)
	r := rand.New(rand.NewPCG(1, 2))
	var e *limited.Event
	var err error
	if kind == limited.Commander {
		e, err = limited.NewCube(me.Name, h.s.cubes[sets[0]], r)
	} else {
		var l []*limited.Set
		for _, c := range sets {
			l = append(l, h.s.sets[c])
		}
		e, err = limited.NewEvent(kind, me.Name, l, r, h.s.limitedCard)
	}
	if err != nil {
		h.t.Fatal(err)
	}
	d, _ := json.Marshal(e)
	id := newID(9)
	if err := h.st.AddEvent(id, me.ID, d); err != nil {
		h.t.Fatal(err)
	}
	b.must("GET", "/api/event/"+id, nil, &v)
	return v
}

// A draft against the computer is a tournament of eight like one with friends:
// everybody meets, all matches are played, and past drafts show how it went.
func TestSolo(t *testing.T) {
	for _, kind := range []string{"draft", "sealed", limited.Commander} {
		t.Run(kind, func(t *testing.T) {
			h := newHost(t)
			b := h.browser("Ann")
			sets := map[string][]string{"draft": {draftable(), draftable(), draftable()}, "sealed": six(), limited.Commander: {data.Cubes()[0].Code}}[kind]
			var e eventView
			b.must("POST", "/api/events", map[string]any{"kind": kind, "sets": sets}, &e)
			if e.Pod == "" || !e.Solo || kind != "sealed" && len(e.Pack) == 0 || kind == "sealed" && e.Stage != "build" {
				t.Fatalf("it begins with %+v", e)
			}
			at := "/api/pod/" + e.Pod
			look := func() (v podView) { b.must("POST", at, map[string]any{}, &v); return }
			if c := h.browser("Eve").do("POST", at, map[string]any{}, nil); c != 422 {
				t.Errorf("a stranger sees it: %d", c)
			}
			v := look()
			for n := 0; v.Stage == "draft"; n++ {
				if n > 60 || v.Draft == nil || len(v.Draft.Pack) == 0 || v.Left != nil || v.Long || !v.Solo {
					t.Fatalf("after %d picks: %+v", n, v)
				}
				had := len(v.Draft.Pool)
				take := map[string]any{"take": []int{0}, "have": had}
				if kind == limited.Commander {
					take["take"] = []int{0, 1}
				}
				var x podView
				b.must("POST", at, take, &x) // the next pack is there at once
				b.must("POST", at, take, &v) // the same click again
				if x.Stage == "draft" && len(v.Draft.Pool) != len(x.Draft.Pool) {
					t.Fatalf("one click took %d cards, and then %d", len(x.Draft.Pool)-had, len(v.Draft.Pool)-had)
				}
			}
			var ev eventView
			b.must("GET", "/api/event/"+e.ID, nil, &ev)
			b.must("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": ev.Deck, "leads": ev.Leads0()}, nil)
			for round := 1; round <= 3; round++ {
				for end := time.Now().Add(4 * time.Minute); ; time.Sleep(100 * time.Millisecond) {
					if v = look(); v.Stage == "over" || len(v.Rounds) == round {
						break
					} else if time.Now().After(end) {
						t.Fatalf("round %d does not begin", round)
					}
				}
				for v.Stage == "play" && len(v.Rounds) == round {
					var m podPair
					for _, x := range v.Rounds[round-1] {
						if slices.Contains(x.Seats[:], v.You) {
							m = x
						}
					}
					if m.Over {
						break
					}
					b.must("POST", at, map[string]any{"ready": true}, &v)
					for _, x := range v.Rounds[round-1] {
						if slices.Contains(x.Seats[:], v.You) {
							m = x
						}
					}
					if m.Game == "" {
						t.Fatal("no game begins")
					}
					var me struct{ ID string }
					b.must("GET", "/api/me", nil, &me)
					h.s.concede(m.Game, me.ID, 0)
					v = look()
				}
				if testing.Short() {
					return
				}
			}
			for end := time.Now().Add(4 * time.Minute); v.Stage != "over"; time.Sleep(100 * time.Millisecond) {
				if v = look(); time.Now().After(end) {
					t.Fatal("it does not end")
				}
			}
			met := map[int]bool{}
			for _, l := range v.Rounds {
				for _, m := range l {
					if !m.Over {
						t.Errorf("a match is not over: %+v", m)
					}
					if k := slices.Index(m.Seats[:], v.You); k >= 0 {
						met[m.Seats[1-k]] = true
					}
				}
			}
			if len(v.Rounds) != 3 || len(met) != 3 || len(v.Standings) != 8 {
				t.Errorf("%d rounds against %v", len(v.Rounds), met)
			}
			// It waits to be looked at, and then is among the past drafts with everybody's results.
			var l []openTable
			if b.must("GET", "/api/waiting", nil, &l); len(l) != 1 || l[0].T != "done" || !l[0].Solo {
				t.Errorf("in progress are %+v", l)
			}
			var past []deckLine
			b.must("GET", "/api/decks", nil, &past)
			if len(past) != 1 || !past[0].Solo || !past[0].Over || past[0].Lost != 3 || past[0].Table == nil || !past[0].Table.Final || len(past[0].Table.Rows) != 8 {
				t.Fatalf("past drafts are %+v", past)
			}
			var r struct{ Out struct{ Game string } }
			if b.must("POST", "/api/event/"+e.ID+"/rival", map[string]any{"seat": 3}, &r); r.Out.Game == "" {
				t.Error("no game against the table")
			}
		})
	}
}

// Leads0 are one's own commanders.
func (v *eventView) Leads0() []engine.Lead {
	if len(v.Leads) == 0 {
		return nil
	}
	return v.Leads[0]
}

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
	e := h.oldEvent(b, "draft", sets[0].Code, sets[0].Code, sets[1].Code)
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
	e := h.oldEvent(b, "commander", cubes[0].Code)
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
