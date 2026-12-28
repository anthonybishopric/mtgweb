package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// fakeGoogle signs in whoever it is told to.
type fakeGoogle struct {
	sub, name, aud string
	asked          url.Values
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/auth":
		f.asked = r.URL.Query()
		http.Redirect(w, r, f.asked.Get("redirect_uri")+"?"+url.Values{"code": {"the-code"}, "state": {f.asked.Get("state")}}.Encode(), http.StatusFound)
	case "/token":
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if r.FormValue("code") != "the-code" || r.FormValue("client_secret") != "secret" || r.FormValue("redirect_uri") != f.asked.Get("redirect_uri") ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != f.asked.Get("code_challenge") {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		b, _ := json.Marshal(map[string]any{"iss": "https://accounts.google.com", "aud": f.aud, "sub": f.sub, "nonce": f.asked.Get("nonce"),
			"email": f.sub + "@example.com", "given_name": f.name, "exp": time.Now().Add(time.Hour).Unix()})
		fmt.Fprintf(w, `{"id_token":"e30.%s.sig"}`, base64.RawURLEncoding.EncodeToString(b))
	}
}

func TestGoogle(t *testing.T) {
	f := &fakeGoogle{sub: "1", name: "Ann", aud: "client"}
	g := httptest.NewServer(f)
	defer g.Close()
	h := &host{t: t, db: t.TempDir() + "/test.db", google: Google{ID: "client", Secret: "secret", AuthURL: g.URL + "/auth", TokenURL: g.URL + "/token"}}
	h.start()
	t.Cleanup(func() { h.stop() })
	fresh := func() *browser {
		jar, _ := cookiejar.New(nil)
		return &browser{t, &http.Client{Jar: jar}, &h.url}
	}
	signIn := func(b *browser) string {
		t.Helper()
		res, err := b.http.Get(h.url + "/auth/google")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Request.URL.RequestURI()
	}
	type me struct {
		ID, Name, Email string
		Guest           bool
	}
	who := func(b *browser) (m me) {
		t.Helper()
		b.must("GET", "/api/me", nil, &m)
		return
	}

	guest := h.browser("Guest Ann")
	before := who(guest)
	if !before.Guest {
		t.Errorf("%+v is not a guest", before)
	}
	if at := signIn(guest); at != "/" {
		t.Errorf("a guest lands on %s", at)
	}
	after := who(guest)
	if after.ID != before.ID || after.Guest || after.Email != "1@example.com" || after.Name != "Guest Ann" {
		t.Errorf("signing up made %+v of %+v", after, before)
	}

	second := fresh()
	if at := signIn(second); at != "/" || who(second).ID != before.ID {
		t.Errorf("another browser lands on %s as %+v", at, who(second))
	}
	f.sub, f.name = "2", "Bob"
	third := fresh()
	if at := signIn(third); at != "/?welcome=1" || who(third).Name != "Bob" {
		t.Errorf("somebody new lands on %s as %+v", at, who(third))
	}
	third.must("POST", "/api/name", map[string]string{"name": " Bobby  B "}, nil)
	if n := who(third).Name; n != "Bobby B" {
		t.Errorf("renamed to %q", n)
	}
	third.must("POST", "/api/signout", map[string]string{}, nil)
	if c := third.do("GET", "/api/me", nil, nil); c != 401 {
		t.Errorf("signed out, but %d", c)
	}

	f.aud = "another app"
	if at := signIn(fresh()); at != "/?signin=failed" {
		t.Errorf("a token for another application leads to %s", at)
	}
	f.aud = "client"
	victim := fresh() // a link with somebody else's code
	res, err := victim.http.Get(h.url + "/auth/google/callback?code=the-code&state=x")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if at := res.Request.URL.RequestURI(); at != "/?signin=failed" || victim.do("GET", "/api/me", nil, nil) != 401 {
		t.Errorf("a forged callback leads to %s", at)
	}
}
