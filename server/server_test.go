package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
	"github.com/anthonybishopric/mtgweb/web"
)

type browser struct {
	t    *testing.T
	http *http.Client
	url  *string
}

func (b *browser) do(method, path string, in, out any) int {
	b.t.Helper()
	body, _ := json.Marshal(in)
	r, _ := http.NewRequest(method, *b.url+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	res, err := b.http.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode == 200 {
		if err := json.Unmarshal(raw, out); err != nil {
			b.t.Fatalf("%s: %v: %s", path, err, raw)
		}
	}
	return res.StatusCode
}

func (b *browser) must(method, path string, in, out any) {
	b.t.Helper()
	if c := b.do(method, path, in, out); c != 200 {
		b.t.Fatalf("%s %s: status %d", method, path, c)
	}
}

func (b *browser) dial(game string) (*websocket.Conn, error) { return b.dialAt("/ws/game/" + game) }

func (b *browser) dialAt(path string) (*websocket.Conn, error) {
	ws, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(*b.url, "http")+path, &websocket.DialOptions{HTTPClient: b.http})
	if err == nil {
		ws.SetReadLimit(1 << 22)
	}
	return ws, err
}

type host struct {
	t      *testing.T
	db     string
	st     *store.Store
	s      *Server
	ts     *httptest.Server
	url    string
	google Google
	admin  string
}

func (h *host) start() {
	st, err := store.Open(h.db)
	if err != nil {
		h.t.Fatal(err)
	}
	page, err := web.Files.ReadFile("index.html")
	if err != nil {
		h.t.Fatal(err)
	}
	s, err := New(Options{Google: h.google, Admin: h.admin, Store: st, Pages: fstest.MapFS{"index.html": {Data: page}, "avatars/ooze.png": {}}})
	if err != nil {
		h.t.Fatal(err)
	}
	h.s, h.st, h.ts = s, st, httptest.NewServer(s.Handler())
	h.url = h.ts.URL
}

func (h *host) stop() { h.ts.CloseClientConnections(); h.ts.Close(); h.st.Close() }

func (h *host) browser(name string) *browser {
	jar, _ := cookiejar.New(nil)
	b := &browser{h.t, &http.Client{Jar: jar}, &h.url}
	b.must("POST", "/api/session", map[string]string{"name": name}, nil)
	return b
}

// adventurer is somebody who may see the adventure, which is only the admin.
func (h *host) adventurer(name string) *browser {
	h.t.Helper()
	b := h.browser(name)
	var me struct{ ID string }
	b.must("GET", "/api/me", nil, &me)
	h.admin, h.s.admin = "boss@example.com", "boss@example.com"
	if _, _, err := h.st.SignIn(store.Identity{Issuer: "test", Subject: "boss", Email: h.admin}, me.ID, "", name, ""); err != nil {
		h.t.Fatal(err)
	}
	return b
}

// meet has two people start a game with their decks, which are not for Commander.
func meet(a, b *browser, deckA, deckB string) string {
	a.t.Helper()
	var l lobbyView
	a.must("POST", "/api/lobby", map[string]any{"kind": kindRegular}, &l)
	at := "/api/lobby/" + l.Code
	b.must("POST", at+"/enter", map[string]any{}, nil)
	a.must("POST", at, map[string]any{"ready": map[string]string{"deck": deckA}}, nil)
	b.must("POST", at, map[string]any{"ready": map[string]string{"deck": deckB}}, &l)
	if l.Game == "" {
		a.t.Fatal("no game starts when both are ready")
	}
	return l.Game
}

type client struct {
	b    *browser
	ws   *websocket.Conn
	db   *engine.DB
	ais  map[int]*ai.Player
	last map[int]*engine.View
}

// next reads one message and, if it asks for a decision, answers it.
func (c *client) next() (over bool, err error) {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	_, raw, err := c.ws.Read(ctx)
	if err != nil {
		return false, err
	}
	var m toBrowser
	if err := json.Unmarshal(raw, &m); err != nil {
		return false, err
	}
	if m.T != "view" {
		return false, nil
	}
	c.last[m.Seat] = m.View
	if m.View.State.Over {
		return true, nil
	}
	if d := m.View.Decision; d != nil {
		p := c.ais[m.Seat]
		if p == nil {
			p = &ai.Player{Seat: m.Seat, Budget: 40 * time.Millisecond}
			c.ais[m.Seat] = p
		}
		g, ok := m.View.Open(c.db)
		b, _ := json.Marshal(fromBrowser{T: "answer", Seat: m.Seat, Seq: d.Seq, Answer: p.Decide(g, ok)})
		return false, c.ws.Write(ctx, websocket.MessageText, b)
	}
	return false, nil
}

func newHost(t *testing.T) *host {
	h := &host{t: t, db: filepath.Join(t.TempDir(), "test.db")}
	h.start()
	t.Cleanup(func() { h.stop() })
	return h
}

func TestDuelSurvivesRestart(t *testing.T) {
	h := newHost(t)
	b := h.adventurer("Ann")
	b.must("POST", "/api/adventure/new", map[string]string{"level": "Easy", "mode": "Constructed", "color": "G", "hero": "human_m"}, nil)
	b.must("POST", "/api/adventure/dungeon", map[string]string{"do": "leave"}, nil)
	var adv struct{ Save adventure.Save }
	b.must("GET", "/api/adventure", nil, &adv)
	if len(adv.Save.Roam) == 0 {
		t.Fatal("no enemies on the map")
	}
	var duel struct{ Out struct{ Game string } }
	b.must("POST", "/api/adventure/duel", map[string]any{"roam": adv.Save.Roam[0].ID, "x": adv.Save.X, "y": adv.Save.Y}, &duel)

	other := h.browser("Eve")
	if _, err := other.dial(duel.Out.Game); err == nil {
		t.Fatal("a stranger could open the game")
	}

	c := &client{b: b, db: data.Load().DB, ais: map[int]*ai.Player{}, last: map[int]*engine.View{}}
	var err error
	if c.ws, err = b.dial(duel.Out.Game); err != nil {
		t.Fatal(err)
	}
	over, restarts := false, 0
	for n := 1; !over; n++ {
		if n > 5000 {
			t.Fatal("the duel does not end")
		}
		if n%60 == 0 {
			turn := c.last[0].State.Turn
			h.stop()
			h.start()
			restarts++
			if c.ws, err = b.dial(duel.Out.Game); err != nil {
				t.Fatal(err)
			}
			if over, err = c.next(); err != nil {
				t.Fatal(err)
			}
			if got := c.last[0].State.Turn; got < turn {
				t.Fatalf("the restart lost turns: %d, was %d", got, turn)
			}
			continue
		}
		if over, err = c.next(); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range c.last[0].State.Cards {
		if x.Zone == engine.Library && x.Def != "" && x.Seen&1 == 0 { // but what they looked at they know
			t.Fatal("the library is visible")
		}
	}
	b.must("GET", "/api/adventure", nil, &adv)
	if r := adv.Save.Reward; r == nil || r.Won != (c.last[0].State.Winner == 0) {
		t.Fatalf("reward %+v does not match the winner %d", r, c.last[0].State.Winner)
	}
	t.Logf("won: %v, %d restarts, reward %+v", adv.Save.Reward.Won, restarts, *adv.Save.Reward)
}

func TestTwoPeople(t *testing.T) {
	h := newHost(t)
	a, b := h.browser("Ann"), h.browser("Bob")
	g := meet(a, b, "Red", "Blue")
	db := data.Load().DB
	done := make(chan *client, 2)
	for _, x := range []*browser{a, b} {
		c := &client{b: x, db: db, ais: map[int]*ai.Player{}, last: map[int]*engine.View{}}
		var err error
		if c.ws, err = x.dial(g); err != nil {
			t.Fatal(err)
		}
		go func() {
			defer func() { done <- c }()
			for {
				if over, err := c.next(); over || err != nil {
					return
				}
			}
		}()
	}
	for range 2 {
		c := <-done
		if len(c.last) != 1 {
			t.Fatalf("a browser saw %d seats", len(c.last))
		}
		for _, v := range c.last {
			if !v.State.Over {
				t.Fatal("the game did not finish")
			}
		}
	}
}

// Somebody who waits for a person who left can claim the win, but not too early,
// and not from somebody who is there.
func TestClaim(t *testing.T) {
	h := newHost(t)
	who := []*browser{h.browser("Ann"), h.browser("Bob")}
	g := meet(who[0], who[1], "Red", "Blue")
	rm, err := h.s.room(g)
	if err != nil {
		t.Fatal(err)
	}
	rm.mu.Lock()
	gone := rm.g.D.Player // the game waits for this one
	rm.mu.Unlock()
	me := 1 - gone
	ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	dial := func(seat int) *websocket.Conn {
		ws, err := who[seat].dial(g)
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	next := func(ws *websocket.Conn, kind string) (m toBrowser) {
		t.Helper()
		for m.T != kind {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %q: %v", kind, err)
			}
			m = toBrowser{}
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
		}
		return m
	}
	claim := func(ws *websocket.Conn, seat int) {
		b, _ := json.Marshal(fromBrowser{T: "claim", Seat: seat})
		if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
			t.Fatal(err)
		}
	}
	late := func() { // as if a long time had passed
		rm.mu.Lock()
		defer rm.mu.Unlock()
		rm.asked = rm.asked.Add(-time.Hour)
		for i := range rm.left {
			rm.left[i] = rm.left[i].Add(-time.Hour)
		}
	}

	ws := dial(me)
	defer ws.CloseNow()
	if m := next(ws, "away"); m.Left == nil || *m.Left <= 0 || *m.Left > grace.Milliseconds() {
		t.Fatalf("waiting for somebody who never came: %v", m.Left)
	}
	claim(ws, me)
	next(ws, "error")
	next(ws, "away")

	late()
	other := dial(gone)
	defer other.CloseNow()
	if m := next(ws, "away"); m.Left != nil {
		t.Error("somebody who came back still counts as gone")
	}
	claim(ws, me)
	next(ws, "error")
	next(ws, "away")
	other.CloseNow()
	if m := next(ws, "away"); m.Left == nil || *m.Left <= 0 {
		t.Error("the time did not start again when they left")
	}

	late()
	claim(ws, me)
	if v := next(ws, "view").View; !v.State.Over || v.State.Winner != me {
		t.Errorf("over: %v, winner %d", v.State.Over, v.State.Winner)
	}
}

// hush answers whatever quests have to say.
func (b *browser) hush() {
	for range 30 {
		var r struct {
			Out struct{ Talk *adventure.Speech }
		}
		b.must("POST", "/api/adventure/dungeon", map[string]any{"do": "look"}, &r)
		if r.Out.Talk == nil {
			return
		}
		for _, o := range r.Out.Talk.Options {
			if !o.Off {
				b.must("POST", "/api/adventure/dungeon", map[string]any{"do": "answer", "answer": o.N}, nil)
				break
			}
		}
	}
	b.t.Fatal("the talk does not end")
}

func TestCheating(t *testing.T) {
	h := newHost(t)
	b := h.adventurer("Mal")
	if c := (&browser{t, &http.Client{}, &h.url}).do("GET", "/api/me", nil, nil); c != 401 {
		t.Errorf("no session: %d", c)
	}
	b.must("POST", "/api/adventure/new", map[string]string{"level": "Easy", "mode": "Constructed", "color": "R", "hero": "human_f"}, nil)
	b.must("POST", "/api/adventure/dungeon", map[string]string{"do": "leave"}, nil)
	b.hush()
	var before, after struct{ Save adventure.Save }
	b.must("GET", "/api/adventure", nil, &before)
	b.must("POST", "/api/adventure/move", map[string]float64{"x": 5000, "y": 5000}, &after)
	if len(after.Save.Cards) > 0 {
		t.Error("walking sends the whole save")
	}
	b.must("POST", "/api/adventure/move", map[string]any{"x": 5000, "y": 5000, "all": true}, &after)
	if len(after.Save.Cards) == 0 {
		t.Error("the whole save was asked for")
	}
	if dx := after.Save.X - before.Save.X; dx > 600 {
		t.Errorf("teleported %f units", dx)
	}
	deck := append([]string{"Serra Angel"}, before.Save.Deck...)
	if c := b.do("POST", "/api/adventure/deck", map[string]any{"deck": deck}, nil); c != 422 {
		t.Errorf("playing an unowned card: %d", c)
	}
	if c := b.do("POST", "/api/adventure/duel", map[string]any{"roam": -1}, nil); c != 422 {
		t.Errorf("fighting a boss from afar: %d", c)
	}
	if c := b.do("POST", "/api/adventure/stall", map[string]any{"do": "rest"}, nil); c != 422 {
		t.Errorf("resting in the wild: %d", c)
	}
}

// A connection outlives somebody who thinks for longer than a message may take.
func TestThinking(t *testing.T) {
	was := [2]time.Duration{pingEvery, patience}
	defer func() { pingEvery, patience = was[0], was[1] }()
	pingEvery, patience = 300*time.Millisecond, 100*time.Millisecond
	h := newHost(t)
	defer h.ts.CloseClientConnections()
	ann, bob := h.browser("Ann"), h.browser("Bob")
	g := meet(ann, bob, "Red", "Blue")
	ws, err := ann.dial(g)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	got := make(chan string, 20)
	go func() {
		defer close(got)
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			var m toBrowser
			json.Unmarshal(b, &m)
			got <- m.T
		}
	}()
	for _, idle := range []time.Duration{0, 200 * time.Millisecond, time.Second} { // before a ping, and after some
		time.Sleep(idle)
		if err := ws.Write(context.Background(), websocket.MessageText, []byte(`{"t":"here"}`)); err != nil {
			t.Fatal(idle, err)
		}
		for m := range got {
			if m == "here" {
				idle = -1
				break
			}
		}
		if idle >= 0 {
			t.Fatalf("the connection broke after %v", idle)
		}
	}
}

// A page that asks for a game that was deleted is told so, or it would ask for ever.
func TestGameGone(t *testing.T) {
	ws, err := newHost(t).browser("Ann").dial("nothing")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if _, b, err := ws.Read(context.Background()); err != nil || !strings.Contains(string(b), `"gone"`) {
		t.Errorf("got %s, %v", b, err)
	}
}

// Every screen has an address, which gives the page; what is missing is still missing.
func TestAddresses(t *testing.T) {
	b := newHost(t).browser("Ann")
	for path, want := range map[string]int{"/": 200, "/decks": 200, "/event/ab-_1/deck": 200, "/adventure": 200, "/js/none.js": 404, "/api/none": 404, "/auth/none": 404} {
		if c := b.do("GET", path, nil, nil); c != want {
			t.Errorf("%s: status %d, not %d", path, c, want)
		}
	}
}
