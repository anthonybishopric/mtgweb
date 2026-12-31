package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// The page for the person who runs the server: who plays, and what. It only
// looks. Everybody else is told that there is no such page.

const (
	day          = 24 * time.Hour
	adminPlayers = 500
	adminLines   = 100
	adminDecks   = 1000 // what the statistics are of
	adminTop     = 10
)

// isAdmin reports whether a player signed in with the address that the server was given.
func (s *Server) isAdmin(p *store.Player) bool {
	return s.admin != "" && !p.Guest() && strings.EqualFold(p.Email, s.admin)
}

// mayAdventure reports whether a player is shown the adventure, which is only for the admin until it is ready.
func (s *Server) mayAdventure(p *store.Player) bool { return s.isAdmin(p) }

// adventurer keeps everybody else out of a page of the adventure, as if there were none.
func (s *Server) adventurer(f func(w http.ResponseWriter, r *http.Request, p *store.Player)) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if !s.mayAdventure(p) {
			noPage(w)
			return
		}
		f(w, r, p)
	})
}

func noPage(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte(`{"error":"there is no such page"}`))
}

func (s *Server) onlyAdmin(f func(r *http.Request) (any, error)) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		missing := !s.isAdmin(p)
		var out any
		var err error
		if !missing {
			out, err = f(r)
			missing = errors.Is(err, store.ErrNotFound)
		}
		if missing {
			noPage(w)
			return
		}
		reply(w, out, err)
	})
}

type adminPlayer struct {
	*store.PlayerLine
	Online bool       `json:"online"`
	Last   *time.Time `json:"last,omitempty"` // when a game of theirs last changed, if there is one
}

type adminGame struct {
	ID      string    `json:"id"`
	For     string    `json:"for"`
	Players []string  `json:"players"` // names by seat, empty for the computer
	Over    bool      `json:"over"`
	Taped   bool      `json:"taped"` // it is over and there is a log of it
	Live    bool      `json:"live"`  // somebody is connected
	Updated time.Time `json:"updated"`
}

type adminEvent struct {
	ID      string        `json:"id"`
	Player  string        `json:"player"`
	Name    string        `json:"name"`
	Kind    string        `json:"kind"`
	Sets    []string      `json:"sets"`
	Stage   string        `json:"stage"`
	Friends bool          `json:"friends"` // others drafted along
	Leads   []engine.Lead `json:"leads,omitempty"`
	Won     int           `json:"won"`
	Lost    int           `json:"lost"`
	Games   [3]int        `json:"games"`
	Updated time.Time     `json:"updated"`
}

type adminBrew struct {
	ID      string        `json:"id"`
	Player  string        `json:"player"`
	Owner   string        `json:"owner"`
	Name    string        `json:"name"`
	Format  string        `json:"format"`
	Leads   []engine.Lead `json:"leads,omitempty"`
	Size    int           `json:"size"`
	Record  [3]int        `json:"record"`
	Updated time.Time     `json:"updated"`
}

// adminTally is how often something was chosen.
type adminTally struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func ranked(m map[string]int) []adminTally {
	out := []adminTally{}
	for k, n := range m {
		out = append(out, adminTally{k, n})
	}
	slices.SortFunc(out, func(a, b adminTally) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Name, b.Name)) })
	return out[:min(len(out), adminTop)]
}

// adminStats are of everybody. Games are only kept for a while, see Prune.
type adminStats struct {
	NewWeek    int          `json:"newWeek"`    // players who joined in the last seven days
	ActiveWeek int          `json:"activeWeek"` // and those who came
	GamesDay   int          `json:"gamesDay"`   // games with a move in the last day
	GamesWeek  int          `json:"gamesWeek"`
	Solo       [3]int       `json:"solo"`       // games won, lost and drawn in drafts against the computer only
	Kinds      []adminTally `json:"kinds"`      // what games are played for
	Sets       []adminTally `json:"sets"`       // what is drafted
	Commanders []adminTally `json:"commanders"` // in decks of all kinds
}

type adminView struct {
	Stats   *adminStats   `json:"stats,omitempty"`
	Totals  *store.Totals `json:"totals,omitempty"`
	Online  int           `json:"online"`
	Lobbies int           `json:"lobbies"`
	Players []adminPlayer `json:"players"`
	Games   []adminGame   `json:"games"`
	Events  []adminEvent  `json:"events"`
	Brews   []adminBrew   `json:"brews"`
}

// adminLook is everything, or what there is of one player.
func (s *Server) adminLook(r *http.Request) (any, error) {
	id := r.PathValue("id")
	v := adminView{Players: []adminPlayer{}, Games: []adminGame{}, Events: []adminEvent{}, Brews: []adminBrew{}}
	players, err := s.store.Players(id, adminPlayers)
	if err != nil {
		return nil, err
	}
	if id != "" && len(players) == 0 {
		return nil, store.ErrNotFound
	}
	games, err := s.store.Games(id, adminLines)
	if err != nil {
		return nil, err
	}
	stats, most := adminStats{}, adminLines
	kinds, sets, leads := map[string]int{}, map[string]int{}, map[string]int{}
	if id == "" {
		most = adminDecks
		v.Stats = &stats
		t, err := s.store.Totals()
		if err != nil {
			return nil, err
		}
		v.Totals = &t
	}
	last := map[string]time.Time{}
	err = s.store.Activity(func(b []byte, at time.Time) {
		var m meta
		if json.Unmarshal(b, &m) != nil {
			return // one that cannot be read is no reason to hide the others
		}
		kinds[m.For]++
		if time.Since(at) < day {
			stats.GamesDay++
		}
		if time.Since(at) < 7*day {
			stats.GamesWeek++
		}
		for _, p := range m.Player {
			if at.After(last[p]) {
				last[p] = at
			}
		}
	})
	if err != nil {
		return nil, err
	}
	err = s.store.LastEvents(id, most, func(x store.Owned) {
		var e limited.Event
		if json.Unmarshal(x.Data, &e) != nil || len(e.Seats) == 0 {
			return
		}
		l := s.adminEvent(x.ID, x.Player, x.Name, x.Updated, &e)
		if len(v.Events) < adminLines {
			v.Events = append(v.Events, l)
		}
		for i, n := range l.Sets {
			if !slices.Contains(l.Sets[:i], n) {
				sets[n]++
			}
		}
		for _, c := range l.Leads {
			leads[c.Name]++
		}
		if !l.Friends {
			for i, n := range l.Games {
				stats.Solo[i] += n
			}
		}
	})
	if err != nil {
		return nil, err
	}
	err = s.store.LastBrews(id, most, func(x store.Owned) {
		var b limited.Brew
		if json.Unmarshal(x.Data, &b) != nil {
			return
		}
		if len(v.Brews) < adminLines {
			v.Brews = append(v.Brews, adminBrew{ID: x.ID, Player: x.Player, Owner: x.Name, Name: b.Name, Format: b.Format, Leads: b.Leads,
				Size: len(b.Deck) + len(b.Leads), Record: b.Record(), Updated: x.Updated})
		}
		for _, c := range b.Leads {
			leads[c.Name]++
		}
	})
	if err != nil {
		return nil, err
	}
	if id == "" {
		if stats.NewWeek, stats.ActiveWeek, err = s.store.Since(time.Now().Add(-7 * day)); err != nil {
			return nil, err
		}
	}
	stats.Kinds, stats.Sets, stats.Commanders = ranked(kinds), ranked(sets), ranked(leads)

	s.mu.Lock()
	seen, rooms := map[string]time.Time{}, map[string]*room{}
	for p, at := range s.seen {
		seen[p] = at
		if time.Since(at) < 2*time.Minute {
			v.Online++
		}
	}
	for _, g := range games {
		if rm := s.rooms[g.ID]; rm != nil {
			rooms[g.ID] = rm
		}
	}
	s.mu.Unlock()
	lobbies, err := s.store.Lobbies()
	if err != nil {
		return nil, err
	}
	v.Lobbies = len(lobbies)

	for _, p := range players {
		at := seen[p.ID]
		if at.After(p.Seen) {
			p.Seen = at
		}
		l := adminPlayer{PlayerLine: p, Online: time.Since(at) < 2*time.Minute}
		if t, ok := last[p.ID]; ok {
			l.Last = &t
		}
		v.Players = append(v.Players, l)
	}
	for _, g := range games {
		var m meta
		if err := json.Unmarshal(g.Meta, &m); err != nil {
			continue
		}
		l := adminGame{ID: g.ID, For: m.For, Over: g.Over, Taped: g.Over && g.Taped, Updated: g.Updated}
		for i, p := range m.Player {
			name := g.Names[p]
			if i == m.AI {
				name = ""
			}
			l.Players = append(l.Players, name)
		}
		if rm := rooms[g.ID]; rm != nil {
			rm.mu.Lock()
			l.Live = len(rm.conns) > 0
			rm.mu.Unlock()
		}
		v.Games = append(v.Games, l)
	}
	return v, nil
}

func (s *Server) adminEvent(id, player, name string, at time.Time, e *limited.Event) adminEvent {
	l := adminEvent{ID: id, Player: player, Name: name, Kind: e.Kind, Stage: e.Stage, Friends: !e.Alone(), Leads: e.Seats[0].Leads, Games: e.Games(), Updated: at}
	l.Won, l.Lost = e.Record()
	for i, c := range e.Sets {
		if i == 0 || c != e.Sets[i-1] {
			l.Sets = append(l.Sets, s.setName(c))
		}
	}
	return l
}

// adminDeck is a deck to read, with who played it.
type adminDeck struct {
	Name     string        `json:"name"`
	Computer bool          `json:"computer"`
	Leads    []engine.Lead `json:"leads,omitempty"`
	Deck     []string      `json:"deck"`
	Rest     []string      `json:"rest,omitempty"` // what was drafted and not played
}

// adminDraft shows everybody's deck in a draft.
func (s *Server) adminDraft(r *http.Request) (any, error) {
	id := r.PathValue("id")
	x, err := s.store.Event(id)
	if err != nil {
		return nil, err
	}
	var e limited.Event
	if err := json.Unmarshal(x.Data, &e); err != nil {
		return nil, err
	}
	if len(e.Seats) == 0 {
		return nil, store.ErrNotFound
	}
	owner, err := s.store.Player(x.Player)
	if err != nil {
		return nil, err
	}
	decks := []adminDeck{}
	for i, seat := range e.Seats {
		d := adminDeck{Name: seat.Name, Computer: i > 0 && !seat.Person, Leads: seat.Leads, Deck: seat.Deck}
		played := map[string]int{}
		for _, n := range seat.Deck {
			played[n]++
		}
		for _, l := range seat.Leads {
			played[l.Name]++
		}
		for _, p := range seat.Pool {
			if played[p.Name] > 0 {
				played[p.Name]--
			} else {
				d.Rest = append(d.Rest, p.Name)
			}
		}
		decks = append(decks, d)
	}
	return map[string]any{"event": s.adminEvent(id, x.Player, owner.Name, x.Updated, &e), "decks": decks}, nil
}

func (s *Server) adminBrew(r *http.Request) (any, error) {
	x, err := s.store.Brew(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var b limited.Brew
	if err := json.Unmarshal(x.Data, &b); err != nil {
		return nil, err
	}
	owner, err := s.store.Player(x.Player)
	if err != nil {
		return nil, err
	}
	return map[string]any{"player": x.Player, "owner": owner.Name, "name": b.Name, "record": b.Record(), "missing": b.Missing,
		"decks": []adminDeck{{Name: b.Name, Leads: b.Leads, Deck: b.Deck}}}, nil
}
