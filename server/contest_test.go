package server

import (
	"slices"
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
	"github.com/anthonybishopric/mtgweb/limited"
)

// Somebody enters a draft or a sealed tournament at an inn, plays it alone or with
// friends, and has what they won in their adventure.
func TestContest(t *testing.T) {
	h := newHost(t)
	defer func() { h.ts.CloseClientConnections() }()
	ann, bob := h.adventurer("Ann"), h.browser("Bob")
	file := forgetest.Save("s", map[string]any{"name": "Robin", "life": 9, "maxLife": 12, "gold": 50000, "worldPosX": []float32{160}, "worldPosY": []float32{16 * 30}, "shards": 7, "cards": []string{"40 Shock|FDN|[12]"}},
		forgetest.World(40, forgetest.Place{Name: "Plains Capital", Label: "Ox", X: 160, Y: 16 * 30}))
	ann.upload("/api/adventure/bring?keep=1", file, nil)
	ann.must("POST", "/api/adventure/dungeon", map[string]any{"do": "enter"}, nil)
	var me struct{ ID string }
	ann.must("GET", "/api/me", nil, &me)
	change := func(f func(*adventure.Save)) {
		t.Helper()
		a, err := h.s.load(me.ID)
		if err != nil {
			t.Fatal(err)
		}
		f(a.save)
		if err := h.s.keep(a); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := h.s.kit.Floor("maps/map/main_story/plains_capital.tmx")
	inn := f.Things[slices.IndexFunc(f.Things, func(x *forge.Thing) bool { return x.Kind == "inn" })]
	change(func(s *adventure.Save) { s.Inside.X, s.Inside.Y = inn.X+8, inn.Y+20 })
	type reply struct {
		Save adventure.Save
		Out  struct {
			Stall      adventure.Stall
			Stage, Pod string
			Event      string
			Lobby      string
			Won        int
			Got        *adventure.Reward
		}
	}
	stall := func(in map[string]any) (r reply) {
		t.Helper()
		in["id"] = inn.ID
		ann.must("POST", "/api/adventure/stall", in, &r)
		return
	}
	event := func(do string) (r reply) {
		t.Helper()
		ann.must("POST", "/api/adventure/event", map[string]any{"do": do}, &r)
		return
	}
	no := func(do string) {
		t.Helper()
		if c := ann.do("POST", "/api/adventure/event", map[string]any{"do": do}, nil); c != 422 {
			t.Errorf("%s: status %d", do, c)
		}
	}
	no("look")
	x := stall(map[string]any{"do": "look"}).Out.Stall.Event
	if x == nil || h.s.sets[x.Set] == nil || x.Gold < 3000 || x.Have {
		t.Fatalf("the inn offers %+v", x)
	}
	for _, with := range []string{"shards", "coin", ""} {
		if c := ann.do("POST", "/api/adventure/stall", map[string]any{"id": inn.ID, "do": "compete", "with": with}, nil); c != 422 {
			t.Errorf("entered with %q", with)
		}
	}
	r := stall(map[string]any{"do": "compete", "with": "gold"})
	if r.Save.Gold != 50000-x.Gold || r.Save.Contest == nil || r.Out.Stall.Event != nil {
		t.Errorf("entered for %d: %+v", r.Save.Gold, r.Save.Contest)
	}
	if c := ann.do("POST", "/api/adventure/stall", map[string]any{"id": inn.ID, "do": "compete", "with": "gold"}, nil); c != 422 {
		t.Error("entered twice")
	}
	no("prizes")

	// finish has Ann win so many matches, and the draft end.
	finish := func(id string, won int) {
		t.Helper()
		if err := h.s.withPod(id, func(x *pod) (bool, error) {
			at := x.p.Seat(me.ID)
			x.p.Pairs = nil
			for i := range 3 {
				foe := (at + 1 + i) % 8
				m := limited.Pair{Seats: [2]int{at, foe}, Need: 2, Wins: [2]int{2, 0}}
				if i >= won {
					m.Wins = [2]int{0, 2}
				}
				x.p.Pairs = append(x.p.Pairs, []limited.Pair{m})
			}
			x.p.Stage = "over"
			return true, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// own gives Ann's part a deck.
	own := func(pod string) (deck, pool []string) {
		x, err := h.s.pod(pod)
		if err != nil {
			t.Fatal(err)
		}
		id := x.p.Events[x.p.Seat(me.ID)]
		e, err := h.s.loadEvent(id, me.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range e.Seats[0].Pool {
			pool = append(pool, c.Name)
		}
		if len(pool) == 0 {
			pool = []string{"Shock", "Opt"}
		}
		e.Seats[0].Deck = append([]string{"Island", "Mountain"}, pool[:2]...)
		if err := h.s.keepEvent(id, e); err != nil {
			t.Fatal(err)
		}
		return pool[:2], pool
	}
	for _, c := range []struct {
		kind    string
		friends bool
		won     int
	}{{"draft", false, 3}, {"sealed", false, 3}, {"draft", true, 2}, {"sealed", true, 1}, {"sealed", false, 0}} {
		change(func(s *adventure.Save) {
			s.Contest, s.Items = &adventure.Contest{Kind: c.kind, Set: x.Set, Inn: "Ox", Pod: newID(9)}, nil
		})
		pod := event("look").Save.Contest.Pod
		if c.friends {
			code := event("friends").Out.Lobby
			if v := event("look").Out; v.Stage != "lobby" || v.Lobby != code {
				t.Errorf("the lobby: %+v", v)
			}
			no("alone")
			at := "/api/lobby/" + code
			var v lobbyView
			bob.must("POST", at+"/enter", map[string]any{}, &v)
			if !v.Inn || v.Sealed != (c.kind == "sealed") {
				t.Errorf("Bob sees %+v", v)
			}
			if ann.do("POST", at, map[string]any{"kind": kindSixty}, nil) != 422 || bob.do("POST", at, map[string]any{"of": "FDN", "kind": ""}, nil) != 422 && x.Set != "FDN" {
				t.Error("the lobby of an inn can be changed")
			}
			ann.must("POST", at, ready("draft"), nil)
			v = lobbyView{}
			if bob.must("POST", at, ready("draft"), &v); v.Pod != pod {
				t.Fatalf("the draft is %+v", v)
			}
		} else if e := event("alone").Out; e.Pod != pod || e.Event == "" {
			t.Fatalf("begun %+v", e)
		}
		if v := event("look").Out; v.Stage != "on" {
			t.Errorf("begun: %+v", v)
		}
		no("alone")
		no("prizes")
		deck, pool := own(pod)
		if c.kind == "sealed" && len(pool) < 60 {
			t.Errorf("a pool of %d", len(pool))
		}
		finish(pod, c.won)
		if v := event("look").Out; v.Stage != "over" || v.Won != c.won {
			t.Errorf("over: %+v", v)
		}
		got := event("prizes")
		want, coins := 28, 0
		if c.won == 0 {
			want = 14
		}
		if c.won >= 2 {
			coins = 1
		}
		if c.won == 3 && c.kind == "draft" {
			want += len(deck)
		} else if c.won == 3 {
			want += len(slices.DeleteFunc(slices.Clone(pool), func(n string) bool { return slices.Contains(limited.Basics[:], n) }))
		}
		if g := got.Out.Got; g == nil || len(g.Cards) != want || len(got.Save.Items) != coins || got.Save.Contest != nil {
			t.Errorf("%+v: %d cards and not %d, %+v", c, len(g.Cards), want, got.Save.Items)
		}
		no("prizes")
	}
}
