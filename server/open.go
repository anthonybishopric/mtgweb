package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// openGame is what somebody needs to tell their unfinished games apart.
type openGame struct {
	ID       string    `json:"id"`
	What     string    `json:"what"` // the format, or what was drafted
	For      string    `json:"for"`  // see meta
	Long     bool      `json:"long,omitempty"`
	Computer bool      `json:"computer,omitempty"` // which is the only opponent
	Foes     []foeLine `json:"foes"`
	Leads    []string  `json:"leads,omitempty"` // the player's own commanders
	Turn     int       `json:"turn"`
	Mine     bool      `json:"mine,omitempty"` // the game waits for the player
	Waits    string    `json:"waits,omitempty"`
	Out      bool      `json:"out,omitempty"` // the others play on
	Updated  time.Time `json:"updated"`
	Pod      string    `json:"pod,omitempty"`  // the draft that it belongs to
	With     []string  `json:"with,omitempty"` // the other people in that
	Solo     bool      `json:"solo,omitempty"` // of a draft against the computer
}

type foeLine struct {
	Name  string   `json:"name"`
	Leads []string `json:"leads,omitempty"`
	Out   bool     `json:"out,omitempty"`
}

// handleGames lists a player's unfinished games, the latest first.
func (s *Server) handleGames(w http.ResponseWriter, r *http.Request, p *store.Player) {
	l, err := s.store.LastGames(p.ID, 12)
	out := []openGame{}
	for _, x := range l {
		g, err := s.openGame(p, x)
		if errors.Is(err, engine.ErrVersion) {
			s.store.EndGame(x.ID) // it cannot be played on
		} else if err != nil {
			log.Printf("error: game %s: %v", x.ID, err)
		} else {
			out = append(out, g)
		}
	}
	reply(w, out, err)
}

func (s *Server) openGame(p *store.Player, x store.OpenGame) (v openGame, err error) {
	var m meta
	if err := json.Unmarshal(x.Meta, &m); err != nil {
		return v, err
	}
	g, err := engine.Load(s.cards.DB, x.State)
	if err != nil {
		return v, err
	}
	me := slices.Index(m.Player, p.ID)
	if me < 0 || len(m.Player) != len(g.S.Players) {
		return v, errors.New("it has no seat for " + p.ID)
	}
	v = openGame{ID: x.ID, For: m.For, Solo: m.For == "event", Long: m.Long, Computer: m.AI >= 0, Turn: g.S.Turn, Out: g.S.Players[me].Out, Updated: x.Updated}
	leads := make([][]string, len(g.S.Players))
	for _, c := range g.S.Commanders {
		if c.ID >= 0 {
			o := g.S.Cards[c.ID].Owner
			leads[o] = append(leads[o], g.S.Cards[c.ID].Def)
		}
	}
	v.Leads = leads[me]
	for i, q := range g.S.Players {
		if i != me {
			v.Foes = append(v.Foes, foeLine{q.Name, leads[i], q.Out})
		}
	}
	if g.D != nil {
		v.Mine = m.Player[g.D.Player] == p.ID // who also plays for the computer
		if !v.Mine {
			v.Waits = g.S.Players[g.D.Player].Name
		}
	}
	if m.For == "pod" {
		v.Pod = m.Ref
		s.withPod(m.Ref, func(x *pod) (bool, error) {
			v.Solo = x.p.Solo
			for i, who := range x.p.People {
				if who != "" && who != p.ID {
					v.With = append(v.With, x.p.Seats[i].Name)
				}
			}
			return false, nil
		})
	}
	v.What = s.whatIsPlayed(p, m, len(g.S.Commanders) > 0)
	return v, nil
}

// whatIsPlayed names the format of a game, or the sets or cube it was drafted from.
func (s *Server) whatIsPlayed(p *store.Player, m meta, leads bool) string {
	event := ""
	switch m.For {
	case "adventure":
		return "Adventure"
	case "event":
		event = m.Ref
	case "pod":
		s.withPod(m.Ref, func(x *pod) (bool, error) {
			if i := slices.Index(x.p.People, p.ID); i >= 0 {
				event = x.p.Events[i]
			}
			return false, nil
		})
	case "friends":
		var ref []string
		if json.Unmarshal([]byte(m.Ref), &ref) == nil && !leads && len(ref) > 0 {
			switch of, _, _ := strings.Cut(ref[0], ":"); of {
			case "event":
				return "Drafted decks"
			case "brew", "listed":
				return "60 cards"
			}
			return "Magic"
		}
	}
	if event != "" {
		if e, err := s.loadEvent(event, p.ID); err == nil {
			var l []string
			for _, c := range e.Sets {
				if n := s.setName(c); !slices.Contains(l, n) {
					l = append(l, n)
				}
			}
			return strings.Join(l, ", ")
		}
		return "Draft"
	}
	if leads {
		return "Commander"
	}
	return "60 cards"
}

// openTable is a lobby or a draft with others to go back to.
type openTable struct {
	T     string     `json:"t"`  // lobby, pod, done, or shut for a lobby that can be opened again
	ID    string     `json:"id"` // for the address
	What  string     `json:"what"`
	Long  bool       `json:"long,omitempty"`
	Solo  bool       `json:"solo,omitempty"` // a draft that began without other people
	Inn   bool       `json:"inn,omitempty"`  // a lobby for an event of an adventure
	With  []string   `json:"with"`
	Mine  bool       `json:"mine,omitempty"`  // there is something for the player to do
	Stage string     `json:"stage,omitempty"` // draft, build, play or wait, for the next round
	Ready int        `json:"ready,omitempty"` // how many are, in a lobby
	Packs int        `json:"packs,omitempty"` // to choose from
	Round int        `json:"round,omitempty"`
	Foe   string     `json:"foe,omitempty"`
	At    *time.Time `json:"at,omitempty"` // when it was shut
	By    string     `json:"by,omitempty"` // and who did, if it was somebody else
}

// shutLobbies are the last ones that were closed on a player, or by them, and can be opened again.
func (s *Server) shutLobbies(player string) (out []openTable, err error) {
	all, err := s.store.Lobbies()
	for _, x := range all {
		var l savedLobby
		if json.Unmarshal(x.Data, &l) != nil || l.Shut == nil || l.Shut.By == "" || !l.Shut.sat(player) || time.Since(l.Shut.At) > holdShut {
			continue
		}
		v := openTable{T: "shut", ID: x.Code, What: s.lobbyTitle(l.Kind, l.Of, l.Long, l.Sealed), Long: l.Long, With: []string{}, At: &l.Shut.At, By: l.Shut.by(player)}
		for _, y := range l.Shut.Seats {
			if y.Player != "" && y.Player != player {
				v.With = append(v.With, y.Name)
			}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b openTable) int { return b.At.Compare(*a.At) })
	return out[:min(len(out), 3)], err
}

// handleWaiting lists the lobbies and the drafts that a player is in.
// A match of a draft that has begun is among their games instead.
func (s *Server) handleWaiting(w http.ResponseWriter, r *http.Request, p *store.Player) {
	out := []openTable{}
	lobbies, err := s.lobbiesOf(p.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	for _, l := range lobbies {
		if l.Game != "" {
			continue
		}
		v := openTable{T: "lobby", ID: l.code, What: s.lobbyTitle(l.Kind, l.Of, l.Long, l.Sealed), Long: l.Long, Inn: l.Event != "", With: []string{}}
		for i, x := range l.Seats {
			if x.Player == "" {
				continue
			}
			ready := x.Deck != "" && (l.Long || x.Here || time.Since(x.Left) < holdReady)
			if ready {
				v.Ready++
			}
			if i != l.at {
				v.With = append(v.With, x.Name)
			} else {
				v.Mine = !ready
			}
		}
		v.Mine = v.Mine && (l.Long || len(v.With) > 0) // else they only wait for somebody to come
		out = append(out, v)
	}
	shut, err := s.shutLobbies(p.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	out = append(out, shut...)
	events, err := s.store.Events(p.ID, 12)
	if err != nil {
		reply(w, nil, err)
		return
	}
	events = slices.DeleteFunc(events, func(e store.Event) bool { return e.Over })
	ended, err := s.store.Ended(p.ID, 12) // which may not have been seen yet
	events = append(events, ended...)
	for _, y := range events {
		var e limited.Event
		if err := json.Unmarshal(y.Data, &e); err != nil || e.Pod == "" || e.Stage == "over" && !e.Fresh {
			continue
		}
		err := s.withPod(e.Pod, func(x *pod) (bool, error) {
			me := x.p.Seat(p.ID)
			if me < 0 {
				return false, nil
			}
			v := openTable{T: "pod", ID: x.id, What: s.setName(x.p.Sets[0]) + map[bool]string{true: " Sealed", false: " Draft"}[x.p.Kind == "sealed"], Long: x.p.Slow(), Solo: x.p.Solo, With: []string{}, Stage: x.p.Stage}
			for i, who := range x.p.People {
				if who != "" && i != me {
					v.With = append(v.With, x.p.Seats[i].Name)
				}
			}
			if v.Stage == "over" { // until they have seen how it went
				if v.T, v.ID, v.Mine = "done", y.ID, true; e.Fresh {
					out = append(out, v)
				}
				return false, nil
			}
			if v.Stage == "draft" {
				v.Mine = x.p.Choosing(me)
				if x.p.Lines != nil {
					v.Packs = len(x.p.Lines[me])
				}
				out = append(out, v)
				return false, nil
			}
			m := x.p.Pair(me)
			at := slices.Index(m.Seats[:], me)
			foe := m.Seats[1-at]
			v.Round, v.Foe = len(x.p.Pairs), x.p.Seats[foe].Name
			switch {
			case e.Stage == "build":
				v.Stage, v.Mine = "build", true
			case m.Over():
				v.Stage = "wait"
			case m.Game != "" && s.playable(m.Game):
				return false, nil
			default:
				v.Mine = !m.Ready[at]
			}
			out = append(out, v)
			return false, nil
		})
		if err != nil {
			log.Printf("error: draft %s: %v", e.Pod, err)
		}
	}
	reply(w, out, err)
}
