package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anthonybishopric/mtgweb/store"
)

// Players come in as guests, known only by a cookie, or with Google, which lets
// them back in from any device. A guest who signs up keeps everything.

const cookie = "mtgweb"

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Server) setCookie(w http.ResponseWriter, name, value, path string, life time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: path, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: int(life.Seconds())}
	if life == 0 {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// signIn gives the browser a new session, ending the one it had.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, player string) error {
	if c, err := r.Cookie(cookie); err == nil {
		if err := s.store.EndSession(hashToken(c.Value)); err != nil {
			return err
		}
	}
	token := newID(32)
	if err := s.store.AddSession(hashToken(token), player); err != nil {
		return err
	}
	s.setCookie(w, cookie, token, "/", store.SessionLife)
	return nil
}

// signedIn is the player behind a request, or nil.
func (s *Server) signedIn(r *http.Request) (*store.Player, error) {
	c, err := r.Cookie(cookie)
	if err != nil {
		return nil, nil
	}
	p, err := s.store.PlayerByToken(hashToken(c.Value))
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return p, err
}

// noteSession keeps in the store when somebody was last here, which memory
// forgets after a while and when the server stops.
func (s *Server) noteSession(r *http.Request) {
	if c, err := r.Cookie(cookie); err == nil {
		if err := s.store.Seen(hashToken(c.Value)); err != nil {
			log.Printf("error: noting a visit: %v", err)
		}
	}
}

type userHandler func(w http.ResponseWriter, r *http.Request, p *store.Player)

func (s *Server) user(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.signedIn(r)
		if err != nil {
			reply(w, nil, err)
			return
		}
		if p == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"sign in first"}`))
			return
		}
		began := time.Now()
		s.saw(p.ID)
		s.noteSession(r)
		defer func() {
			s.saw(p.ID)
			if time.Since(began) > time.Minute { // they were connected
				s.noteSession(r)
			}
		}()
		h(w, r, p)
	}
}

func cleanName(n string) (string, error) {
	n = strings.Join(strings.Fields(n), " ")
	if k := utf8.RuneCountInString(n); k < 1 || k > 24 {
		return "", fail("choose a name of up to 24 characters")
	}
	return n, nil
}

// handleConfig says which ways in there are.
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]bool{"google": s.google.ID != ""}, nil)
}

func (s *Server) handleGuest(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	err := read(w, r, &in)
	if err == nil {
		in.Name, err = cleanName(in.Name)
	}
	id := newID(9)
	if err == nil {
		err = s.store.AddPlayer(id, in.Name, s.randomAvatar())
	}
	if err == nil {
		err = s.signIn(w, r, id)
	}
	reply(w, map[string]string{"id": id, "name": in.Name}, err)
}

func (s *Server) handleSignOut(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	err := read(w, r, &in)
	if c, e := r.Cookie(cookie); err == nil && e == nil {
		err = s.store.EndSession(hashToken(c.Value))
	}
	if err == nil {
		s.setCookie(w, cookie, "", "/", 0)
	}
	reply(w, nil, err)
}

func (s *Server) handleName(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Name string }
	err := read(w, r, &in)
	if err == nil {
		in.Name, err = cleanName(in.Name)
	}
	if err == nil {
		err = s.store.Rename(p.ID, in.Name)
	}
	reply(w, map[string]string{"name": in.Name}, err)
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Name, Avatar string
		Speed        *string // a page from before there was a choice says nothing about it
	}
	err := read(w, r, &in)
	if err == nil {
		in.Name, err = cleanName(in.Name)
	}
	if err == nil && !goodAvatar.MatchString(in.Avatar) {
		err = fail("that is no picture")
	}
	if err == nil && in.Speed != nil && *in.Speed != "" && *in.Speed != "slow" {
		err = fail("that is no speed")
	}
	if err == nil {
		err = errors.Join(s.store.Rename(p.ID, in.Name), s.store.SetAvatar(p.ID, in.Avatar))
	}
	if err == nil && in.Speed != nil {
		err = s.store.SetSpeed(p.ID, *in.Speed)
	}
	reply(w, map[string]string{"name": in.Name, "avatar": in.Avatar}, err)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, p *store.Player) {
	games, err := s.store.OpenGames(p.ID)
	reply(w, map[string]any{"id": p.ID, "name": p.Name, "avatar": p.Avatar, "speed": p.Speed, "guest": p.Guest(), "email": p.Email, "adventure": p.Adventure != nil && s.mayAdventure(p), "adventurer": s.mayAdventure(p), "games": games}, err)
}

// ---- Google

// Google is the OAuth client that people sign in with, from the Google Cloud
// console. Without an ID there is no Google sign-in.
type Google struct {
	ID, Secret        string
	AuthURL, TokenURL string // only changed by tests
}

func (g Google) withDefaults() Google {
	if g.AuthURL == "" {
		g.AuthURL, g.TokenURL = "https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token"
	}
	return g
}

// flow is what has to survive the trip to Google and back. It waits in a cookie,
// so that only the browser that left can come back.
type flow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
}

const flowCookie = "mtgweb_google"

func (s *Server) callback(r *http.Request) string {
	base := s.base
	if base == "" {
		base = "http://" + r.Host
	}
	return base + "/auth/google/callback"
}

func (s *Server) handleGoogle(w http.ResponseWriter, r *http.Request) {
	if s.google.ID == "" {
		http.NotFound(w, r)
		return
	}
	f := flow{newID(24), newID(24), newID(48)}
	b, _ := json.Marshal(f)
	s.setCookie(w, flowCookie, base64.RawURLEncoding.EncodeToString(b), "/auth/google", 10*time.Minute)
	sum := sha256.Sum256([]byte(f.Verifier))
	http.Redirect(w, r, s.google.AuthURL+"?"+url.Values{
		"client_id": {s.google.ID}, "redirect_uri": {s.callback(r)}, "response_type": {"code"}, "scope": {"openid email profile"},
		"state": {f.State}, "nonce": {f.Nonce}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"prompt": {"select_account"},
	}.Encode(), http.StatusFound)
}

func (s *Server) handleGoogleBack(w http.ResponseWriter, r *http.Request) {
	to, err := s.googleBack(w, r)
	if err != nil {
		log.Printf("error: signing in with Google: %v", err)
		to = "/?signin=failed"
	}
	http.Redirect(w, r, to, http.StatusFound)
}

func (s *Server) googleBack(w http.ResponseWriter, r *http.Request) (string, error) {
	if s.google.ID == "" {
		return "/", nil
	}
	var f flow
	c, err := r.Cookie(flowCookie)
	if err != nil {
		return "", errors.New("the browser did not bring back its cookie")
	}
	s.setCookie(w, flowCookie, "", "/auth/google", 0)
	b, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || json.Unmarshal(b, &f) != nil || f.State == "" || r.FormValue("state") != f.State {
		return "", errors.New("the state does not match")
	}
	if e := r.FormValue("error"); e == "access_denied" {
		return "/", nil // they changed their mind
	} else if e != "" {
		return "", fmt.Errorf("Google says %q", e)
	}
	who, err := s.google.exchange(r.Context(), r.FormValue("code"), s.callback(r), f)
	if err != nil {
		return "", err
	}
	guest := ""
	if p, err := s.signedIn(r); err != nil {
		return "", err
	} else if p != nil {
		guest = p.ID
	}
	name, err := cleanName(who.name)
	if err != nil {
		name = "Planeswalker"
	}
	id, created, err := s.store.SignIn(store.Identity{Issuer: "google", Subject: who.Subject, Email: who.Email}, guest, newID(9), name, s.randomAvatar())
	if err != nil {
		return "", err
	}
	if err := s.signIn(w, r, id); err != nil {
		return "", err
	}
	if created {
		return "/?welcome=1", nil
	}
	return "/", nil
}

type googleUser struct {
	Subject, Email, name string
}

// exchange trades the code Google sent the browser back with for who they are.
func (g Google) exchange(ctx context.Context, code, callback string, f flow) (*googleUser, error) {
	ctx, done := context.WithTimeout(ctx, 15*time.Second)
	defer done()
	req, err := http.NewRequestWithContext(ctx, "POST", g.TokenURL, strings.NewReader(url.Values{
		"client_id": {g.ID}, "client_secret": {g.Secret}, "code": {code}, "code_verifier": {f.Verifier},
		"redirect_uri": {callback}, "grant_type": {"authorization_code"},
	}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("status %d: %w", res.StatusCode, err)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d: %s", res.StatusCode, out.Error)
	}
	// The token came straight from Google over TLS, which is what vouches for it:
	// OpenID Connect does not ask for its signature to be checked in that case.
	parts := strings.Split(out.IDToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("no ID token")
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var t struct {
		Iss, Aud, Sub, Nonce, Email, Name string
		GivenName                         string `json:"given_name"`
		Verified                          *bool  `json:"email_verified"`
		Exp                               int64
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	switch {
	case t.Iss != "https://accounts.google.com" && t.Iss != "accounts.google.com":
		return nil, fmt.Errorf("the token is from %q", t.Iss)
	case t.Aud != g.ID:
		return nil, errors.New("the token is for another application")
	case t.Nonce != f.Nonce:
		return nil, errors.New("the token is for another sign-in")
	case time.Now().Unix() > t.Exp+60:
		return nil, errors.New("the token has expired")
	case t.Sub == "" || t.Email == "":
		return nil, errors.New("the token does not say who it is")
	case t.Verified != nil && !*t.Verified:
		return nil, errors.New("the address is not known to be theirs")
	}
	if t.GivenName != "" {
		t.Name = t.GivenName
	}
	if r := []rune(t.Name); len(r) > 24 {
		t.Name = string(r[:24])
	}
	return &googleUser{t.Sub, t.Email, t.Name}, nil
}
