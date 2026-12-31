package server

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAdmin(t *testing.T) {
	f := &fakeGoogle{sub: "boss", name: "Boss", aud: "client"}
	g := httptest.NewServer(f)
	defer g.Close()
	h := &host{t: t, db: t.TempDir() + "/test.db", admin: "Boss@example.com", google: Google{ID: "client", Secret: "secret", AuthURL: g.URL + "/auth", TokenURL: g.URL + "/token"}}
	h.start()
	t.Cleanup(func() { h.stop() })
	signIn := func(sub string) *browser {
		f.sub = sub
		jar, _ := cookiejar.New(nil)
		b := &browser{t, &http.Client{Jar: jar}, &h.url}
		res, err := b.http.Get(h.url + "/auth/google")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return b
	}
	boss, other, guest := signIn("boss"), signIn("other"), h.browser("boss@example.com")

	var e struct{ ID string }
	guest.must("POST", "/api/events", map[string]any{"kind": "sealed", "sets": []string{"FRA", "FRA", "FRA", "FRA", "FRA", "FRA"}}, &e)
	var me struct{ ID string }
	guest.must("GET", "/api/me", nil, &me)
	if e.ID == "" {
		t.Fatal("no event")
	}
	if err := errors.Join(h.st.AddBrew("brew1", me.ID, []byte(`{"name":"Bolts","format":"sixty","deck":["Mountain"]}`)),
		h.st.AddGame("game1", []byte(`{"player":["`+me.ID+`","`+me.ID+`"],"ai":1,"for":"brew"}`), []byte("x"), nil, []string{me.ID, me.ID})); err != nil {
		t.Fatal(err)
	}

	paths := []string{"/api/admin", "/api/admin/player/" + me.ID, "/api/admin/event/" + e.ID, "/api/admin/brew/brew1"}
	jar, _ := cookiejar.New(nil)
	stranger := &browser{t, &http.Client{Jar: jar}, &h.url}
	for _, p := range paths {
		if c := boss.do("GET", p, nil, nil); c != 200 {
			t.Errorf("%s: the admin gets %d", p, c)
		}
		for who, b := range map[string]*browser{"another account": other, "a guest with the name": guest} {
			if c := b.do("GET", p, nil, nil); c != 404 {
				t.Errorf("%s: %s gets %d", p, who, c)
			}
		}
		if c := stranger.do("GET", p, nil, nil); c != 401 {
			t.Errorf("%s: a stranger gets %d", p, c)
		}
	}
	for _, p := range []string{"player", "event", "brew"} {
		if c := boss.do("GET", "/api/admin/"+p+"/none", nil, nil); c != 404 {
			t.Errorf("no %s, but %d", p, c)
		}
	}

	var v adminView
	boss.must("GET", "/api/admin", nil, &v)
	if v.Totals.Players != 3 || v.Totals.Accounts != 2 || v.Totals.Events != 1 || v.Online != 3 || len(v.Players) != 3 || len(v.Events) != 1 || len(v.Brews) != 1 {
		t.Errorf("got %+v", v)
	}
	if len(v.Games) != 1 || len(v.Games[0].Players) != 2 || v.Games[0].Players[0] != "boss@example.com" || v.Games[0].Players[1] != "" {
		t.Errorf("games: %+v", v.Games)
	}

	if x := v.Stats; x.NewWeek != 3 || x.ActiveWeek != 3 || x.GamesDay != 1 || len(x.Kinds) != 1 || len(x.Sets) != 1 || x.Sets[0].Count != 1 {
		t.Errorf("stats: %+v", x)
	}
	// A visit today counts, whatever was asked for, also after the server has forgotten it.
	db, err := sql.Open("sqlite", h.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`UPDATE sessions SET seen = ?`, `UPDATE players SET created = ?`} {
		if _, err := db.Exec(q, time.Now().UTC().Add(-20*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	guest.must("GET", "/api/brews", nil, nil)
	time.Sleep(200 * time.Millisecond) // for the request to end, after its reply
	h.s.mu.Lock()
	clear(h.s.seen)
	h.s.mu.Unlock()
	var later adminView
	boss.must("GET", "/api/admin", nil, &later)
	for _, p := range later.Players {
		if p.ID == me.ID && time.Since(p.Seen) > time.Minute {
			t.Errorf("a visit just now was seen %v ago", time.Since(p.Seen))
		}
	}

	for _, p := range v.Players {
		if (p.Last != nil) != (p.ID == me.ID) {
			t.Errorf("the last game of %s: %v", p.Name, p.Last)
		}
	}

	h.s.admin = "" // as when nobody was chosen
	for _, b := range []*browser{boss, guest} {
		if c := b.do("GET", "/api/admin", nil, nil); c != 404 {
			t.Errorf("without an admin, somebody gets %d", c)
		}
	}
}
