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
	v = openGame{ID: x.ID, For: m.For, Long: m.Long, Computer: m.AI >= 0, Turn: g.S.Turn, Out: g.S.Players[me].Out, Updated: x.Updated}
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
