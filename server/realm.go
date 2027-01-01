package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/store"
)

// A world can be shared: whoever has its link can set out in it with a new character.
// What its players have in common is in adventure/common.go. Nothing about it is kept in
// memory but its land, which never changes.

var errNoRealm = fail("there is no such world any more")

func newRealm() (code string) {
	for _, b := range newID(16)[:10] {
		code += string(codeLetters[int(b)%len(codeLetters)])
	}
	return
}

// realmLand is the land of a shared world, also as it is stored, with its seed.
func (s *Server) realmLand(code string) (*adventure.World, []byte, uint64, error) {
	land, seed, err := s.store.RealmLand(code)
	if errors.Is(err, store.ErrNotFound) {
		err = errNoRealm
	}
	if err != nil {
		return nil, nil, 0, err
	}
	b, err := unpack(land)
	w := &adventure.World{}
	if err == nil {
		err = json.Unmarshal(b, w)
	}
	return w, land, seed, err
}

// inCommon lets an adventure in a shared world find what that has in common.
func (s *Server) inCommon(a *acting) {
	if a.save.Realm == "" {
		return
	}
	a.save.On(a.world).Share(s.kit, func() *adventure.Common {
		if a.common == nil {
			if a.was, a.rev, a.err = s.commonOf(a.save.Realm); a.err != nil {
				a.was = &adventure.Common{} // and keep fails
			}
			a.common = a.was.Clone()
		}
		return a.common
	})
}

func (s *Server) commonOf(code string) (*adventure.Common, int, error) {
	b, rev, err := s.store.Common(code)
	c := &adventure.Common{}
	if err == nil {
		err = json.Unmarshal(b, c)
	}
	return c, rev, err
}

// keepRealm saves what a player has done for all, and where they are. Somebody else may
// have done something meanwhile: then both count.
func (s *Server) keepRealm(a *acting) error {
	if a.common != nil && !a.was.Same(a.common) {
		now, rev := a.was.Clone(), a.rev
		for try := 0; ; try++ {
			now.Take(a.was, a.common)
			b, err := json.Marshal(now)
			if err == nil {
				err = s.store.SaveCommon(a.save.Realm, rev, b)
			}
			if err == nil {
				break
			} else if !errors.Is(err, store.ErrStale) || try > 20 {
				return fmt.Errorf("world %s: %w", a.save.Realm, err)
			}
			if now, rev, err = s.commonOf(a.save.Realm); err != nil {
				return err
			}
		}
	}
	if a.shelf != "" {
		return nil
	}
	place := -1
	if a.save.Inside != nil {
		place = a.save.Inside.Place
	}
	return s.store.Stand(a.save.Realm, a.p.ID, int(a.save.X), int(a.save.Y), place, time.Now())
}

// fellow is somebody else on the map.
type fellow struct {
	N    int    `json:"n"`
	Name string `json:"name"`
	Hero string `json:"hero"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

// about is how long somebody is shown on the map after their page was last heard from,
// which is every few seconds.
const about = 20 * time.Second

// company is who else is about on the map of a shared world.
func (s *Server) company(player, realm string) (out []fellow, err error) {
	l, err := s.store.Dwellers(realm)
	for _, x := range l {
		if x.Player != player && x.Place < 0 && time.Since(x.Seen) < about {
			out = append(out, fellow{x.N, x.Name, x.Hero, x.X, x.Y})
		}
	}
	return out, err
}

// dweller is one line of the page about a shared world.
type dweller struct {
	Name   string     `json:"name"`
	Avatar string     `json:"avatar"`
	Hero   string     `json:"hero"`
	Mine   bool       `json:"mine,omitempty"`
	Where  string     `json:"where,omitempty"`
	Here   bool       `json:"here,omitempty"`
	Seen   *time.Time `json:"seen,omitempty"`
}

type realmView struct {
	Code   string      `json:"code"`
	Title  string      `json:"title"`
	People []dweller   `json:"people"`
	Mine   bool        `json:"mine,omitempty"`
	Full   bool        `json:"full,omitempty"`
	Events []gathering `json:"events,omitempty"`
}

// gathering is an event for which a player in the same world is looking for company.
type gathering struct {
	adventure.Tonight
	Lobby string `json:"lobby"`
	Host  string `json:"host"`
	Inn   string `json:"inn,omitempty"`
}

func realmTitle(l []store.Dweller) string {
	if len(l) == 0 {
		return "A shared world"
	}
	return "The world of " + l[0].Name
}

// viewRealm says who is in a shared world, and where if the reader is in it too.
func (s *Server) viewRealm(player, code string, w *adventure.World) (*realmView, error) {
	l, err := s.store.Dwellers(code)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, errNoRealm
	}
	v := &realmView{Code: code, Title: realmTitle(l), Full: len(l) >= store.MaxDwellers}
	for _, x := range l {
		d := dweller{Name: x.Name, Avatar: x.Avatar, Hero: x.Hero, Mine: x.Player == player}
		v.Mine = v.Mine || d.Mine
		if w != nil && !x.Seen.IsZero() {
			d.Seen, d.Here = &x.Seen, time.Since(x.Seen) < 2*time.Minute
			if i := slices.IndexFunc(w.Places, func(p adventure.Place) bool { return p.ID == x.Place }); i >= 0 {
				d.Where = w.Places[i].Name
			}
		}
		v.People = append(v.People, d)
	}
	return v, nil
}

// handleRealm is what the link to a shared world shows.
func (s *Server) handleRealm(w http.ResponseWriter, r *http.Request, p *store.Player) {
	v, err := s.viewRealm(p.ID, strings.ToUpper(r.PathValue("code")), nil)
	reply(w, v, err)
}

// gatherings are the open lobbies of events at inns for which ok holds.
func (s *Server) gatherings(ok func(*savedLobby) bool) (out []seated, err error) {
	all, err := s.store.Lobbies()
	for _, x := range all {
		l := seated{code: x.Code}
		if json.Unmarshal(x.Data, &l.savedLobby) == nil && l.Event != "" && l.Pod == "" && ok(&l.savedLobby) {
			out = append(out, l)
		}
	}
	return out, err
}

// doRealm looks at the shared world that the player is in, or enters an event of another
// player there.
func (s *Server) doRealm(a *acting, in json.RawMessage) (any, error) {
	var m struct{ Do, Lobby, With string }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	code := a.save.Realm
	if code == "" {
		return nil, fail("you have this world to yourself")
	}
	l, err := s.gatherings(func(x *savedLobby) bool { return x.Realm == code && x.Host != a.p.ID })
	if err != nil {
		return nil, err
	}
	kind := func(x *savedLobby) string {
		if x.Sealed {
			return "sealed"
		}
		return "draft"
	}
	switch m.Do {
	case "look":
		v, err := s.viewRealm(a.p.ID, code, a.world)
		if err != nil {
			return nil, err
		}
		for i := range l {
			x := &l[i]
			g := gathering{Tonight: a.save.Toll(kind(&x.savedLobby)), Lobby: x.code, Inn: x.Inn}
			g.Set, g.Name = x.Of, s.setName(x.Of)
			for _, y := range x.Seats {
				if y.Player == x.Host {
					g.Host = y.Name
				}
			}
			if g.Host == "" { // they have left the lobby for now
				h, err := s.store.Player(x.Host)
				if err != nil {
					return nil, err
				}
				g.Host = h.Name
			}
			v.Events = append(v.Events, g)
		}
		slices.SortFunc(v.Events, func(a, b gathering) int { return cmp.Compare(a.Lobby, b.Lobby) })
		return v, nil
	case "join":
		i := slices.IndexFunc(l, func(x seated) bool { return x.code == m.Lobby })
		if i < 0 {
			return nil, fail("this event has begun without you, or was called off")
		}
		x := &l[i]
		if err := a.save.Enroll(adventure.Contest{Kind: kind(&x.savedLobby), Set: x.Of, Inn: x.Inn, Pod: x.Event}, m.With); err != nil {
			return nil, userError{err}
		}
		return nil, nil
	}
	return nil, fail("bad request")
}

// welcome is the page as the link to a shared world gives it, see invitation.
func (s *Server) welcome(page []byte, code string) []byte {
	l, err := s.store.Dwellers(strings.ToUpper(code))
	if err != nil || len(l) == 0 {
		return page
	}
	return s.described(page, html.EscapeString(realmTitle(l)), "Open the link to set out in the same world with a character of your own.")
}
