package server

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

// gather has people meet in a lobby and start a draft, whose id it returns.
func gather(t *testing.T, of string, long bool, all ...*browser) string {
	t.Helper()
	var v lobbyView
	all[0].must("POST", "/api/lobby", map[string]any{"kind": kindDraft, "of": of}, &v)
	at := "/api/lobby/" + v.Code
	if long {
		all[0].must("POST", at, map[string]any{"long": true}, nil)
	}
	for _, b := range all[1:] {
		b.must("POST", at+"/enter", map[string]any{}, nil)
	}
	for _, b := range all {
		v = lobbyView{}
		b.must("POST", at, ready("draft"), &v)
	}
	if long {
		v = lobbyView{}
		all[0].must("POST", at, map[string]any{"start": true}, &v)
	}
	if v.Pod == "" {
		t.Fatalf("no draft starts: %+v", v)
	}
	if late := all[0]; len(all) > 1 { // the link leads there from now on
		var w lobbyView
		if late.must("POST", at+"/enter", map[string]any{}, &w); w.T != "draft" || w.Pod != v.Pod {
			t.Errorf("the link of the lobby shows %+v", w)
		}
	}
	return v.Pod
}

func draftable() string {
	for _, s := range data.Sets() {
		if s.Draftable() {
			return s.Code
		}
	}
	return ""
}

func TestPodTournament(t *testing.T) {
	h := newHost(t)
	defer func() { h.ts.CloseClientConnections() }()
	ann, bob, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Eve")
	id := gather(t, draftable(), false, ann, bob)
	for { // until they sit opposite and so play each other first
		x, err := h.s.pod(id)
		if err != nil {
			t.Fatal(err)
		}
		var at []int
		for i, p := range x.p.People {
			if p != "" {
				at = append(at, i)
			}
		}
		if at[1]-at[0] == 4 {
			break
		}
		id = gather(t, draftable(), false, ann, bob)
	}
	at := "/api/pod/" + id
	look := func(b *browser) (v podView) {
		b.must("POST", at, map[string]any{}, &v)
		return
	}
	if c := eve.do("POST", at, map[string]any{}, nil); c != 422 {
		t.Errorf("Eve can look: %d", c)
	}
	for n := 0; ; n++ {
		a, b := look(ann), look(bob)
		if a.Stage != "draft" {
			break
		}
		if n > 60 {
			t.Fatal("the draft does not end")
		}
		if a.Draft.Pack[0] == b.Draft.Pack[0] && a.Draft.Pack[1] == b.Draft.Pack[1] || a.Left == nil {
			t.Fatal("both have the same pack, or there is no clock")
		}
		have := len(a.Draft.Pool)
		var after podView
		ann.must("POST", at, map[string]any{"take": []int{0}, "have": have}, &after)
		if len(after.Draft.Pool) != have || len(after.Took) != 1 || after.Seats[after.You].Busy || !after.Seats[b.You].Busy {
			t.Fatalf("after Ann chose, she sees %+v", after)
		}
		ann.must("POST", at, map[string]any{"take": []int{1}, "have": have}, nil) // she thinks again
		if n == 5 {
			h.stop()
			h.start()
		}
		after = podView{}
		bob.must("POST", at, map[string]any{"take": []int{0}, "have": have}, &after)
		if after.Stage == "draft" && (len(after.Draft.Pool) <= have || after.Took != nil) {
			t.Fatalf("after both chose, Bob has %d cards", len(after.Draft.Pool))
		}
		bob.must("POST", at, map[string]any{"take": []int{0}, "have": have}, &after) // a click too many
		if after.Took != nil {
			t.Fatal("a late click takes from the next pack")
		}
		if got := look(ann); got.Stage == "draft" && got.Draft.Pool[have] != a.Draft.Pack[1] {
			t.Fatalf("Ann took %v and got %v", a.Draft.Pack[1], got.Draft.Pool[have])
		}
	}

	yes := map[string]any{"ready": true}
	if c := ann.do("POST", at, yes, nil); c != 422 {
		t.Errorf("one can play before one's deck is ready: %d", c)
	}
	for _, b := range []*browser{ann, bob} {
		var e eventView
		b.must("GET", "/api/event/"+look(b).Event, nil, &e)
		if e.Pod != id || e.Stage != "build" || len(e.Deck) == 0 || len(e.People) != 1 {
			t.Fatalf("the event is %s with a deck of %d, and people in %v", e.Stage, len(e.Deck), e.People)
		}
		b.must("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": e.Deck}, nil)
		if c := b.do("POST", "/api/event/"+e.ID+"/rival", map[string]any{"seat": e.People[0]}, nil); c != 422 {
			t.Errorf("the computer plays the deck of a person: %d", c)
		}
	}
	// Whoever changes their deck is not ready any more, and so no game starts with the old one.
	match := func(v podView) *podPair {
		for i, m := range v.Rounds[0] {
			if slices.Contains(m.Seats[:], v.You) {
				return &v.Rounds[0][i]
			}
		}
		return nil
	}
	ann.must("POST", at, yes, nil)
	v := look(ann)
	if m := match(v); !m.Ready[slices.Index(m.Seats[:], v.You)] {
		t.Fatalf("Ann is not ready: %+v", m)
	}
	var mine eventView
	ann.must("GET", "/api/event/"+v.Event, nil, &mine)
	ann.must("POST", "/api/event/"+v.Event+"/deck", map[string]any{"deck": mine.Deck}, nil)
	if m := match(look(ann)); m.Ready[0] || m.Ready[1] {
		t.Errorf("Ann changed her deck and is still ready: %+v", m)
	}
	bob.must("POST", at, yes, nil)
	if m := match(look(bob)); m.Game != "" {
		t.Error("a game starts while Ann changes her deck")
	}
	db := data.Load().DB
	met := false
	end := time.Now().Add(4 * time.Minute)
	for time.Now().Before(end) {
		a := look(ann)
		if a.Stage == "over" {
			break
		}
		round := len(a.Rounds)
		games := map[string][]*browser{}
		for _, b := range []*browser{ann, bob} {
			v := podView{}
			b.do("POST", at, yes, &v) // which fails if they are done with this round
			if v.Stage != "play" || len(v.Rounds) != round {
				continue
			}
			for _, m := range v.Rounds[round-1] {
				if m.Game != "" {
					games[m.Game] = append(games[m.Game], b)
				}
			}
		}
		if len(games) == 0 {
			// If they play each other, Ann saw no game yet when she was ready.
			v := look(ann)
			for _, m := range v.Rounds[len(v.Rounds)-1] {
				if rm, err := h.s.room(m.Game); err == nil && rm.meta.AI < 0 { // and not one against the computer since
					games[m.Game] = []*browser{ann, bob}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		for g, who := range games {
			if rm, err := h.s.room(g); err == nil && rm.meta.AI < 0 {
				who, met = []*browser{ann, bob}, true
			}
			done := make(chan error, 2)
			for _, b := range who {
				go func() {
					c := &client{b: b, db: db, ais: map[int]*ai.Player{0: {Seat: 0, Budget: time.Millisecond}, 1: {Seat: 1, Budget: time.Millisecond}}, last: map[int]*engine.View{}}
					ws, err := b.dial(g)
					if err != nil {
						done <- err
						return
					}
					defer ws.CloseNow()
					c.ws = ws
					for over := false; !over && err == nil; {
						over, err = c.next()
					}
					done <- err
				}()
			}
			for range who {
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	a, b := look(ann), look(bob)
	if a.Stage != "over" || len(a.Rounds) != 3 || a.Standings[0].Won != 3 || a.Standings[7].Lost != 3 || a.Seats[0].Colors == "" {
		t.Fatalf("stage %s after %d rounds: %+v", a.Stage, len(a.Rounds), a.Standings)
	}
	if !met {
		t.Error("Ann and Bob did not play each other")
	}
	for _, x := range []struct {
		b *browser
		v podView
	}{{ann, a}, {bob, b}} {
		var e eventView
		x.b.must("GET", "/api/event/"+x.v.Event, nil, &e)
		for _, s := range a.Standings {
			if s.Seat == x.v.You && (e.Won != s.Won || e.Lost != s.Lost || e.Stage != "over") {
				t.Errorf("the event says %d to %d, and the pod %+v", e.Won, e.Lost, s)
			}
		}
		// It is under way until they have looked at how it went.
		waiting := func() (l []openTable) {
			x.b.must("GET", "/api/waiting", nil, &l)
			return slices.DeleteFunc(l, func(y openTable) bool { return y.T != "done" }) // others were begun
		}
		if l := waiting(); !e.Fresh || len(l) != 1 || l[0].ID != x.v.Event || !l[0].Mine || len(l[0].With) != 1 {
			t.Errorf("under way: %+v", l)
		}
		x.b.must("POST", "/api/event/"+x.v.Event+"/seen", map[string]any{}, nil)
		if l := waiting(); len(l) != 0 {
			t.Errorf("still under way: %+v", l)
		}
		// Past drafts say how everybody did.
		var past []deckLine
		x.b.must("GET", "/api/decks", nil, &past)
		if len(past) != 1 || past[0].Solo {
			t.Fatalf("past drafts: %+v", past)
		}
		for i, l := range []*podTable{past[0].Table, e.Table} {
			if l == nil || !l.Final || len(l.Rows) != 8 {
				t.Fatalf("the standings are %+v", l)
			}
			if len(l.Rounds) != 3 || len(l.Rounds[0]) != 4 || !l.Rounds[2][3].Over {
				t.Errorf("the rounds are %+v", l.Rounds)
			}
			if full := i == 1; (l.Rows[0].Colors != "") != full {
				t.Errorf("the winner's colors are %q", l.Rows[0].Colors)
			}
			people := 0
			for i, r := range l.Rows {
				s := a.Standings[i]
				if r.You != (s.Seat == x.v.You) || r.Name != a.Seats[s.Seat].Name || r.Person != a.Seats[s.Seat].Person || r.Won != s.Won || r.Lost != s.Lost || r.Games != s.Games {
					t.Errorf("place %d is %+v and not %+v", i+1, r, s)
				}
				if r.Person {
					people++
				}
			}
			if people != 2 {
				t.Errorf("%d people played", people)
			}
		}
	}
}

func TestPodClock(t *testing.T) {
	was := settleIn
	settleIn = 200 * time.Millisecond
	defer func() { settleIn = was }()
	h := newHost(t)
	defer h.ts.CloseClientConnections()
	ann, bob := h.browser("Ann"), h.browser("Bob")
	id := gather(t, data.Cubes()[0].Code, false, ann, bob)
	at := "/api/pod/" + id
	ws, err := ann.dialAt("/ws/pod/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 22)
	next := func(what string, ok func(podView) bool) (v podView) {
		t.Helper()
		ctx, done := context.WithTimeout(context.Background(), 8*time.Second)
		defer done()
		for {
			_, raw, err := ws.Read(ctx)
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			v = podView{}
			json.Unmarshal(raw, &v)
			if ok(v) {
				return
			}
		}
	}
	v := next("the first pack", func(v podView) bool { return v.Stage == "draft" })
	if v.Left == nil || *v.Left < 60e3 || len(v.Draft.Pack) != 20 {
		t.Fatalf("got %+v", v)
	}
	hurry := func() {
		err := h.s.withPod(id, func(x *pod) (bool, error) {
			x.p.Due = time.Now().Add(100 * time.Millisecond)
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	have := len(v.Draft.Pool)
	hurry()
	v = next("the clock", func(v podView) bool { return len(v.Draft.Pool) == have+2 })
	// Neither chose. Bob is not here, so from now on nobody waits for him.
	take := map[string]any{"take": []int{0, 1}, "have": have + 2}
	ann.must("POST", at, take, nil)
	next("going on without Bob", func(v podView) bool { return len(v.Draft.Pool) == have+4 })
	// Ann leaves, and the computer has the table for itself.
	ann.must("POST", at, map[string]any{"leave": true}, nil)
	next("leaving", func(v podView) bool { return v.T == "gone" })
	var e eventView
	if ann.must("GET", "/api/event/"+v.Event, nil, &e); e.Stage != "over" {
		t.Errorf("the event of one who left is at %s", e.Stage)
	}
	if bob.must("POST", at, map[string]any{}, &v); v.Seats[v.You].Name != "Bob" {
		t.Errorf("Bob sees %+v", v)
	}
}

// One who does not come back holds up the round only for so long.
func TestPodGoesOn(t *testing.T) {
	h := newHost(t)
	defer func() { h.ts.CloseClientConnections() }()
	ann, bob := h.browser("Ann"), h.browser("Bob")
	id := gather(t, draftable(), false, ann, bob)
	at := "/api/pod/" + id
	in := func(f func(x *pod) error) {
		t.Helper()
		if err := h.s.withPod(id, func(x *pod) (bool, error) { return true, f(x) }); err != nil {
			t.Fatal(err)
		}
	}
	in(func(x *pod) error {
		for x.p.Stage == "draft" {
			if err := h.s.pass(x); err != nil {
				return err
			}
		}
		return nil
	})
	var a, b podView
	ann.must("POST", at, map[string]any{}, &a)
	bob.must("POST", at, map[string]any{}, &b)
	for _, x := range []struct {
		b *browser
		v podView
	}{{ann, a}, {bob, b}} {
		var e eventView
		x.b.must("GET", "/api/event/"+x.v.Event, nil, &e)
		x.b.must("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": e.Deck}, nil)
	}
	in(func(x *pod) error { // Ann has won, whoever it was against, and so have all but Bob
		for i := range x.p.Pairs[0] {
			m := &x.p.Pairs[0][i]
			switch {
			case slices.Contains(m.Seats[:], a.You):
				if slices.Contains(m.Seats[:], b.You) {
					t.Skip("they play each other") // as TestPodTournament has them do
				}
				x.p.Won(m, 0, true)
			case !slices.Contains(m.Seats[:], b.You):
				x.p.Won(m, 0, true)
			}
		}
		return nil
	})
	bob.must("POST", at, map[string]any{"ready": true}, nil) // and leaves this game
	a = podView{}
	ann.must("POST", at, map[string]any{}, &a)
	if a.Stuck == nil || *a.Stuck < 9*60e3 {
		t.Fatalf("Ann has to wait for %v", a.Stuck)
	}
	if c := ann.do("POST", at, map[string]any{"goOn": true}, nil); c != 422 {
		t.Errorf("Ann need not wait: %d", c)
	}
	in(func(x *pod) error { x.from = time.Now().Add(-time.Hour); return nil })
	h.s.mu.Lock()
	h.s.seen = map[string]time.Time{}
	h.s.mu.Unlock()
	a = podView{}
	ann.must("POST", at, map[string]any{"goOn": true}, &a)
	if len(a.Rounds) != 2 || a.Stuck != nil {
		t.Fatalf("after going on there are %d rounds", len(a.Rounds))
	}
	for _, m := range a.Rounds[0] {
		if m.Seats[0] == b.You && m.Wins != [2]int{0, 2} {
			t.Errorf("Bob's match ended %v", m.Wins)
		}
	}
}

// People get ready for a long draft and leave, choose when they have time, and play long games.
func TestLongDraft(t *testing.T) {
	h := newHost(t)
	defer func() { h.ts.CloseClientConnections() }()
	ann, bob, cat, eve := h.browser("Ann"), h.browser("Bob"), h.browser("Cat"), h.browser("Eve")
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindDraft, "of": draftable()}, &v)
	at := "/api/lobby/" + v.Code
	ann.must("POST", at, map[string]any{"long": true}, nil)
	ann.must("POST", at, map[string]any{"friendly": true}, nil)
	for _, b := range []*browser{bob, cat} {
		b.must("POST", at+"/enter", map[string]any{}, nil)
		v = lobbyView{}
		if b.must("POST", at, ready("draft"), &v); v.Pod != "" || !v.Seats[v.You].Ready {
			t.Fatalf("not everybody is ready: %+v", v)
		}
	}
	if c := bob.do("POST", at, map[string]any{"start": true}, nil); c != 422 {
		t.Errorf("Bob starts without Ann, who is not ready: %d", c)
	}
	// Days later, after a deploy, and after Bob was in another lobby.
	if err := h.s.withLobby(v.Code, func(l *lobby) error {
		for i := range l.seats {
			l.seats[i].left = time.Now().Add(-100 * time.Hour)
		}
		l.used = time.Now().Add(-100 * time.Hour)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.stop()
	h.start()
	h.s.sweepLobbies()
	var other lobbyView
	bob.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &other)
	if other.Code == v.Code {
		t.Error("Bob cannot open another lobby while he waits")
	}
	var wait []openTable
	if bob.must("GET", "/api/waiting", nil, &wait); len(wait) != 2 { // with the other lobby
		t.Errorf("Bob waits for %+v", wait)
	}
	wait = slices.DeleteFunc(wait, func(x openTable) bool { return x.ID == other.Code })
	if len(wait) != 1 || wait[0].T != "lobby" || wait[0].Mine || wait[0].Ready != 2 || len(wait[0].With) != 2 {
		t.Errorf("Bob waits for %+v", wait)
	}
	v = lobbyView{}
	if ann.must("POST", at, ready("draft"), &v); v.Pod != "" || !v.Seats[1].Ready || !v.Seats[2].Ready {
		t.Fatalf("the others are not ready any more, or it starts by itself: %+v", v)
	}
	v = lobbyView{}
	if ann.must("POST", at, map[string]any{"start": true}, &v); v.T != "draft" || v.Pod == "" {
		t.Fatalf("Ann cannot start: %+v", v)
	}
	id := v.Pod
	for _, x := range []struct {
		b    *browser
		want string
	}{{bob, "draft"}, {eve, "started"}} { // who open the link of the lobby
		v = lobbyView{}
		if x.b.must("POST", at+"/enter", map[string]any{}, &v); v.T != x.want || v.Pod != "" != (x.b == bob) || x.b == eve && !slices.Equal(v.In, []string{"Ann", "Bob", "Cat"}) {
			t.Errorf("the lobby shows %+v, not %s", v, x.want)
		}
	}
	var again lobbyView
	if ann.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &again); again.Code == "" || at == "/api/lobby/"+again.Code {
		t.Errorf("Ann cannot open another lobby: %+v", again)
	}

	at = "/api/pod/" + id
	look := func(b *browser) (v podView) {
		b.must("POST", at, map[string]any{}, &v)
		return
	}
	all := []*browser{ann, bob, cat}
	visits, most := 0, 0
	for look(ann).Stage == "draft" {
		if visits++; visits > 200 {
			t.Fatal("the draft does not end")
		}
		b, n := all[visits%3], 0
		for v := look(b); v.Stage == "draft" && len(v.Draft.Pack) > 0; n++ { // all that wait for them
			have, first := len(v.Draft.Pool), v.Draft.Pack[0]
			if v.Left != nil || v.Seats[v.You].Packs == 0 || !v.Seats[v.You].Busy {
				t.Fatalf("there is a clock, or no pack: %+v", v.Seats[v.You])
			}
			take := map[string]any{"take": []int{0}, "have": have}
			b.must("POST", at, take, nil)
			b.must("POST", at, take, nil) // a click too many
			if v = look(b); v.Stage == "draft" && (len(v.Draft.Pool) < have+1 || v.Draft.Pool[have] != first) {
				t.Fatalf("took %v and has %v", first, v.Draft.Pool[have:])
			}
		}
		most = max(most, n)
		if visits == 5 {
			h.stop()
			h.start()
		}
	}
	if most < 3 {
		t.Errorf("nobody could choose more than %d times in a row", most)
	}
	t.Logf("%d visits, at most %d picks in one", visits, most)

	size := 0
	for _, b := range all {
		var e eventView
		b.must("GET", "/api/event/"+look(b).Event, nil, &e)
		if size == 0 {
			size = len(e.Pool)
		}
		if e.Stage != "build" || len(e.Pool) != size {
			t.Fatalf("at %s with %d cards, not %d", e.Stage, len(e.Pool), size)
		}
		wait = nil
		if b.must("GET", "/api/waiting", nil, &wait); !slices.ContainsFunc(wait, func(x openTable) bool { return x.ID == id && x.Stage == "build" && x.Mine }) {
			t.Errorf("no deck to build: %+v", wait)
		}
	}
	// Two people play each other in the first round, or are made to.
	a, b := look(ann).You, look(bob).You
	if err := h.s.withPod(id, func(x *pod) (bool, error) {
		round := x.p.Pairs[0]
		if m := x.p.Pair(a); !slices.Contains(m.Seats[:], b) {
			m.Seats = [2]int{a, b}
			var rest []int
			for i := range 8 {
				if i != a && i != b {
					rest = append(rest, i)
				}
			}
			for i := range round {
				if &round[i] != m {
					round[i].Seats, rest = [2]int(rest[:2]), rest[2:]
				}
			}
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	game := func(b *browser) string {
		v := look(b)
		for _, m := range v.Rounds[0] {
			if slices.Contains(m.Seats[:], v.You) {
				return m.Game
			}
		}
		return ""
	}
	build := func(b *browser) {
		var e eventView
		b.must("GET", "/api/event/"+look(b).Event, nil, &e)
		b.must("POST", "/api/event/"+e.ID+"/deck", map[string]any{"deck": e.Deck}, nil)
	}
	yes := map[string]any{"ready": true}
	build(ann)
	if ann.must("POST", at, yes, nil); game(ann) != "" {
		t.Fatal("a game starts against somebody without a deck")
	}
	build(bob)
	if ann.must("POST", at, yes, nil); game(ann) == "" || game(ann) != game(bob) {
		t.Fatal("no game starts while Bob is away")
	}
	if rm, err := h.s.room(game(ann)); err != nil || !rm.meta.Long || rm.meta.AI >= 0 || !rm.g.S.Friendly {
		t.Errorf("not a long, friendly game between people: %+v %v", rm.meta, err)
	}
}

// Drafts from when all packs still moved at once go on.
func TestOldLongDraft(t *testing.T) {
	h := newHost(t)
	ann, bob := h.browser("Ann"), h.browser("Bob")
	id := gather(t, draftable(), false, ann, bob)
	var a, b podView
	ann.must("POST", "/api/pod/"+id, map[string]any{}, &a)
	bob.must("POST", "/api/pod/"+id, map[string]any{}, &b)
	first := a.Draft.Pack[0]
	ann.must("POST", "/api/pod/"+id, map[string]any{"take": []int{0}, "have": 0}, nil)
	if err := h.s.withPod(id, func(x *pod) (bool, error) { x.p.Long = true; return true, nil }); err != nil {
		t.Fatal(err)
	}
	h.stop()
	h.start()
	a, b2 := podView{}, podView{}
	ann.must("POST", "/api/pod/"+id, map[string]any{}, &a)
	bob.must("POST", "/api/pod/"+id, map[string]any{}, &b2)
	if len(a.Draft.Pool) != 1 || a.Draft.Pool[0] != first || len(b2.Draft.Pool) != 0 || !slices.Equal(b.Draft.Pack, b2.Draft.Pack) || b2.Seats[b2.You].Packs == 0 {
		t.Fatalf("Ann has %v, and Bob %+v", a.Draft.Pool, b2.Draft)
	}
	// Bob leaves, and Ann drafts with the computer.
	bob.must("POST", "/api/pod/"+id, map[string]any{"leave": true}, nil)
	for n := 0; ; n++ {
		a = podView{}
		if ann.must("POST", "/api/pod/"+id, map[string]any{}, &a); a.Stage != "draft" {
			break
		}
		if n > 60 || len(a.Draft.Pack) == 0 {
			t.Fatalf("Ann has no pack after %d", n)
		}
		ann.must("POST", "/api/pod/"+id, map[string]any{"take": []int{0}, "have": len(a.Draft.Pool)}, nil)
	}
}

// Apps that show what a link is about are told what the lobby plays.
func TestInvitation(t *testing.T) {
	h := newHost(t)
	ann := h.browser("Ann")
	var v lobbyView
	ann.must("POST", "/api/lobby", map[string]any{"kind": kindDraft, "of": draftable()}, &v)
	ann.must("POST", "/api/lobby/"+v.Code, map[string]any{"long": true}, &v)
	want := "Longplay: " + h.s.setName(draftable()) + " Draft with Friends"
	if v.Title != want {
		t.Errorf("the lobby is called %q", v.Title)
	}
	for path, there := range map[string]bool{"/friend/" + v.Code: true, "/friend/nowhere": false, "/": false} {
		r, err := http.Get(h.url + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if strings.Contains(string(b), `og:title" content="`+html.EscapeString(want)+`"`) != there || r.StatusCode != 200 {
			t.Errorf("%s: %d %s", path, r.StatusCode, b)
		}
	}
}
