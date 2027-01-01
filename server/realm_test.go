package server

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Two players set out in the same world. What one does in a dungeon holds for both, and
// everything else is their own.
func TestSharedWorld(t *testing.T) {
	h := newHost(t)
	defer func() { h.ts.CloseClientConnections() }()
	ann, bob, cem := h.browser("Ann"), h.browser("Bob"), h.browser("Cem")
	who := func(b *browser) string {
		var me struct{ ID string }
		b.must("GET", "/api/me", nil, &me)
		return me.ID
	}
	choice := func(more map[string]any) map[string]any {
		out := map[string]any{"level": "Easy", "mode": "Constructed", "color": "G", "hero": "elf_f"}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	type page struct {
		Save    adventure.Save
		With    []fellow
		Cleared []string
		Out     realmView
	}
	look := func(b *browser) (p page) {
		t.Helper()
		b.must("GET", "/api/adventure", nil, &p)
		return
	}
	world := func(b *browser) *realmView {
		t.Helper()
		var p page
		b.must("POST", "/api/adventure/realm", map[string]any{"do": "look"}, &p)
		return &p.Out
	}
	ann.must("POST", "/api/adventure/new", choice(map[string]any{"share": true}), nil)
	code := look(ann).Save.Realm
	if len(code) != 10 {
		t.Fatalf("the world is %q", code)
	}
	var v realmView
	bob.must("GET", "/api/realm/"+strings.ToLower(code), nil, &v)
	if v.Title != "The world of Ann" || v.Mine || len(v.People) != 1 || v.People[0].Seen != nil {
		t.Errorf("the link shows %+v", v)
	}
	if bob.do("GET", "/api/realm/NOPE", nil, nil) != 422 || bob.do("POST", "/api/adventure/new", choice(map[string]any{"realm": "NOPE"}), nil) != 422 {
		t.Error("there is a world that nobody made")
	}
	res, err := bob.http.Get(h.url + "/world/" + code)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), "<title>The world of Ann · Darksteel Forge</title>") {
		t.Error("the link has no title")
	}
	bob.must("POST", "/api/adventure/new", choice(map[string]any{"realm": strings.ToLower(code), "hero": "dwarf_m"}), nil)
	if bob.do("POST", "/api/adventure/new", choice(map[string]any{"realm": code}), nil) != 422 {
		t.Error("Bob is there twice")
	}
	a, c := look(ann), look(bob)
	if a.Save.Seed != c.Save.Seed || c.Save.Realm != code || c.Save.Hero != "dwarf_m" {
		t.Errorf("Bob is in %+v", c.Save)
	}
	// Both are in the cave where everybody begins, which is their own.
	act := func(b *browser, f func(*acting)) {
		t.Helper()
		x, err := h.s.load(who(b))
		if err != nil {
			t.Fatal(err)
		}
		f(x)
		if err := h.s.keep(x); err != nil {
			t.Fatal(err)
		}
	}
	// A dungeon with something to take.
	var place *adventure.Place
	var chest *forge.Thing
	act(ann, func(x *acting) {
		for i := range x.world.Places {
			p := &x.world.Places[i]
			if p.Kind != "dungeon" {
				continue
			}
			s := *x.save
			s.Inside, s.Quests = nil, nil
			s.X, s.Y = (float64(p.X)+.5)*adventure.Tile, (float64(p.Y)+.5)*adventure.Tile
			if s.Hidden(h.s.kit, p) || s.Enter(x.world, h.s.kit) != nil || s.Inside.Place != p.ID {
				continue
			}
			f, err := h.s.kit.Floor(s.Inside.Map)
			if err != nil {
				continue
			}
			if i := slices.IndexFunc(f.Things, func(t *forge.Thing) bool { return t.Kind == "reward" && !t.Not[1] && !t.Not[0] }); i >= 0 {
				place, chest = p, f.Things[i]
				return
			}
		}
	})
	if place == nil {
		t.Fatal("no dungeon has a chest")
	}
	enter := func(x *acting) {
		t.Helper()
		x.save.Inside, x.save.Says = nil, nil
		x.save.X, x.save.Y = (float64(place.X)+.5)*adventure.Tile, (float64(place.Y)+.5)*adventure.Tile
		if err := x.save.Enter(x.world, h.s.kit); err != nil {
			t.Fatal(err)
		}
		x.save.Inside.X, x.save.Inside.Y = chest.X+chest.W/2, chest.Y+chest.H/2
	}
	take := func(x *acting) bool {
		t.Helper()
		out, err := x.save.Touch(h.s.kit, cardInfo{h.s}, chest.ID)
		if err != nil {
			t.Fatal(err)
		}
		return out.Reward != nil
	}
	act(ann, enter)
	act(bob, enter)
	// Two at once: Bob has read the world before Ann has opened the chest.
	late, err := h.s.load(who(bob))
	if err != nil {
		t.Fatal(err)
	}
	late.save.Cleared() // reads what they have in common
	act(ann, func(x *acting) {
		if !take(x) {
			t.Error("Ann finds nothing")
		}
	})
	late.common.Beaten = append(late.common.Beaten, "Somebody")
	if err := h.s.keep(late); err != nil {
		t.Fatal(err)
	}
	act(bob, func(x *acting) {
		if take(x) {
			t.Error("Bob takes what Ann has taken")
		}
	})
	if p := look(ann); !slices.Equal(p.Cleared, []string{"Somebody"}) {
		t.Errorf("cleared %v", p.Cleared)
	}
	// Whoever has a quest there finds everything as it was.
	act(bob, func(x *acting) {
		x.save.Quests = append(x.save.Quests, &adventure.Quest{N: 99, Stages: []adventure.Step{{Place: place.ID}}})
		if !take(x) || take(x) {
			t.Error("the quest's dungeon is not Bob's own")
		}
		x.save.Quests = nil
	})
	// They see where the other is, but only on the map.
	l := world(bob).People
	if len(l) != 2 || l[0].Name != "Ann" || l[0].Where != place.Name || !l[0].Here || !l[1].Mine {
		t.Errorf("they are %+v", l)
	}
	out := func(x *acting) {
		x.save.Inside, x.save.Says, x.save.Quests = nil, nil, nil
		x.save.X, x.save.Y = x.world.StartX, x.world.StartY
	}
	act(bob, out)
	if p := look(bob); len(p.With) != 0 {
		t.Errorf("Ann is in a dungeon: %+v", p.With)
	}
	act(ann, out)
	p := look(bob)
	var st steps
	bob.must("POST", "/api/adventure/move", map[string]any{"x": p.Save.X, "y": p.Save.Y}, &st)
	for _, l := range [][]fellow{p.With, st.With} {
		if len(l) != 1 || l[0].Name != "Ann" || l[0].Hero != "elf_f" || l[0].X != int(p.Save.X) {
			t.Errorf("Bob sees %+v", l)
		}
	}

	// Ann enters an event, and Bob joins it.
	set := ""
	for _, x := range h.s.kit.Sets[0] {
		set = x.Code
	}
	give := func(x *acting) { x.save.Gold = 10000 }
	host := func() (lobby string) {
		act(ann, func(x *acting) {
			x.save.Contest = &adventure.Contest{Kind: "draft", Set: set, Inn: "Ox", Pod: newID(9)}
		})
		var r struct{ Out struct{ Lobby string } }
		ann.must("POST", "/api/adventure/event", map[string]any{"do": "friends"}, &r)
		return r.Out.Lobby
	}
	act(ann, give)
	act(bob, give)
	lobby := host()
	if e := world(ann).Events; len(e) != 0 {
		t.Errorf("Ann can join her own event: %+v", e)
	}
	e := world(bob).Events
	if len(e) != 1 || e[0].Lobby != lobby || e[0].Host != "Ann" || e[0].Inn != "Ox" || e[0].Gold != 3000 || e[0].Set != set || e[0].Kind != "draft" {
		t.Fatalf("Bob can join %+v", e)
	}
	cem.must("POST", "/api/adventure/new", choice(nil), nil)
	join := map[string]any{"do": "join", "lobby": lobby, "with": "gold"}
	if cem.do("POST", "/api/adventure/realm", join, nil) != 422 {
		t.Error("Cem joins from another world")
	}
	event := func(b *browser, do string) (c contestView, s adventure.Save) {
		t.Helper()
		var r struct {
			Save adventure.Save
			Out  json.RawMessage
		}
		b.must("POST", "/api/adventure/event", map[string]any{"do": do}, &r)
		json.Unmarshal(r.Out, &c)
		return c, r.Save
	}
	bob.must("POST", "/api/adventure/realm", join, nil)
	if bob.do("POST", "/api/adventure/realm", join, nil) != 422 {
		t.Error("Bob joins twice")
	}
	if c, s := event(bob, "look"); c.Stage != "lobby" || c.Lobby != lobby || s.Gold != 7000 {
		t.Errorf("Bob has joined: %+v with %d gold", c, s.Gold)
	}
	if _, s := event(bob, "refund"); s.Gold != 10000 || s.Contest != nil {
		t.Errorf("withdrawn: %d gold, %+v", s.Gold, s.Contest)
	}
	bob.must("POST", "/api/adventure/realm", join, nil)
	at := "/api/lobby/" + lobby
	bob.must("POST", at+"/enter", map[string]any{}, nil)
	ann.must("POST", at, ready("draft"), nil)
	var lv lobbyView
	if bob.must("POST", at, ready("draft"), &lv); lv.Pod == "" {
		t.Fatalf("the draft is %+v", lv)
	}
	for _, b := range []*browser{ann, bob} {
		if c, _ := event(b, "look"); c.Stage != "on" {
			t.Errorf("begun: %+v", c)
		}
	}
	if bob.do("POST", "/api/adventure/event", map[string]any{"do": "refund"}, nil) != 422 {
		t.Error("Bob has their money back and plays on")
	}
	if err := h.s.withPod(lv.Pod, func(x *pod) (bool, error) { x.p.Stage = "over"; return true, nil }); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*browser{ann, bob} {
		if _, s := event(b, "prizes"); s.Contest != nil || len(s.Cards) == 0 {
			t.Errorf("after the prizes: %+v", s.Contest)
		}
	}
	// One that begins without Bob gives the fee back.
	lobby = host()
	bob.must("POST", "/api/adventure/realm", map[string]any{"do": "join", "lobby": lobby, "with": "gold"}, nil)
	ann.must("POST", "/api/lobby/"+lobby, ready("draft"), nil)
	if err := h.st.DropLobby(lobby); err != nil {
		t.Fatal(err)
	}
	if c, _ := event(bob, "look"); c.Stage != "gone" {
		t.Errorf("the lobby is closed: %+v", c)
	}
	if _, s := event(bob, "refund"); s.Gold != 7000 || s.Contest != nil {
		t.Errorf("given back: %d gold", s.Gold)
	}

	// Bob leaves for good, and then the world goes with Ann.
	var shelf []shelfLine
	for _, b := range []*browser{bob, ann} {
		b.must("POST", "/api/adventure/new", choice(nil), nil)
		b.must("GET", "/api/adventures", nil, &shelf)
		i := slices.IndexFunc(shelf, func(x shelfLine) bool { return x.Realm == code })
		if i < 0 || b == bob && !slices.Equal(shelf[i].With, []string{"Ann"}) || b == ann && len(shelf[i].With) != 0 {
			t.Fatalf("the shelf has %+v", shelf)
		}
		b.must("POST", "/api/adventures", map[string]any{"drop": shelf[i].ID}, nil)
		shelf = nil
	}
	if cem.do("GET", "/api/realm/"+code, nil, nil) != 422 {
		t.Error("the world is still there")
	}
}
