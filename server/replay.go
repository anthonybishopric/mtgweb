package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
)

// Replays: a finished game can be watched again by those who played it. The server
// plays it from its log, as far as the page asks for, and shows what one side saw.

// pastGame is a finished game to watch again.
type pastGame struct {
	openGame
	Result string `json:"result"` // won, lost or drawn
	Kept   bool   `json:"kept,omitempty"`
}

// areas are the parts of the site that games belong to, for the filter of past games.
var areas = []string{"drafts", "friends", "solo", "decks", "adventure"}

// area says which of them a game is of. solo remembers which drafts were against the computer.
func (s *Server) area(m meta, solo map[string]bool) string {
	switch m.For {
	case "adventure", "friends":
		return m.For
	case "brew":
		return "decks"
	case "pod":
		alone, ok := solo[m.Ref]
		if !ok {
			s.withPod(m.Ref, func(x *pod) (bool, error) {
				alone = x.p.Solo
				return false, nil
			})
			solo[m.Ref] = alone
		}
		if !alone {
			return "drafts"
		}
	}
	return "solo"
}

// handleReplays lists a player's finished games, the latest first: all, those of one
// area, or those that the player keeps. It also says how many there are of each.
func (s *Server) handleReplays(w http.ResponseWriter, r *http.Request, p *store.Player) {
	only := r.URL.Query().Get("of")
	if only != "" && only != "kept" && !slices.Contains(areas, only) {
		reply(w, nil, fail("no such games"))
		return
	}
	l, err := s.store.PastGames(p.ID)
	out := struct {
		Games []pastGame     `json:"games"`
		Count map[string]int `json:"count"`
	}{[]pastGame{}, map[string]int{}}
	solo := map[string]bool{}
	for _, x := range l {
		var m meta
		if err := json.Unmarshal(x.Meta, &m); err != nil {
			log.Printf("error: past game %s: %v", x.ID, err)
			continue
		}
		of := s.area(m, solo)
		if x.Kept {
			out.Count["kept"]++
		}
		if out.Count[of]++; only == "kept" && !x.Kept || only != "" && only != "kept" && of != only || len(out.Games) >= 40 {
			continue
		}
		_, x.State, _, _, err = s.store.Game(x.ID)
		var g openGame
		if err == nil {
			g, err = s.openGame(p, x)
		}
		if err != nil {
			if !errors.Is(err, engine.ErrVersion) {
				log.Printf("error: past game %s: %v", x.ID, err)
			}
			err = nil
			continue
		}
		var sv engine.Saved
		json.Unmarshal(x.State, &sv)
		v := pastGame{g, "lost", x.Kept}
		if w := sv.Base.Winner; w < 0 {
			v.Result = "drawn"
		} else if w == slices.Index(m.Player, p.ID) {
			v.Result = "won"
		}
		out.Games = append(out.Games, v)
	}
	reply(w, out, err)
}

// handleKeep has a finished game stay for good, or go in time as the others do.
func (s *Server) handleKeep(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ On bool }
	err := read(w, r, &in)
	if err == nil {
		err = s.store.Keep(r.PathValue("id"), p.ID, in.On)
	}
	if errors.Is(err, store.ErrNotFound) {
		err = fail("this is not a finished game of yours")
	}
	reply(w, nil, err)
}

// open reports whether somebody may see a finished game from every side. In a
// tournament that still goes on, others may have to play against those decks.
func (s *Server) open(m meta) bool {
	if m.For != "pod" || m.AI >= 0 {
		return true
	}
	over := false
	s.withPod(m.Ref, func(x *pod) (bool, error) {
		over = x.p.Stage == "over"
		return false, nil
	})
	return over
}

// adminLog is the log of a finished game as a file, for cmd/replay.
func (s *Server) adminLog(w http.ResponseWriter, r *http.Request, p *store.Player) {
	id := r.PathValue("id")
	_, _, tape, _, err := s.store.Game(id)
	if over, e := s.store.GameOver(id); !s.isAdmin(p) || err != nil || e != nil || !over || tape == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+id+`.mtglog"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(tape)
}

// replayMove is what the page needs to know of a move to find its way.
type replayMove struct {
	Turn  int  `json:"t,omitempty"` // which begins with it
	Quiet bool `json:"q,omitempty"`
}

func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request, p *store.Player) {
	mb, _, tape, _, err := s.store.Game(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		refuse(w, r, errGone)
		return
	}
	var m meta
	if err == nil {
		err = json.Unmarshal(mb, &m)
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	me := slices.Index(m.Player, p.ID)
	over, err := s.store.GameOver(r.PathValue("id"))
	if err != nil || me < 0 {
		http.NotFound(w, r)
		return
	}
	var l *engine.Log
	switch {
	case !over:
		err = errors.New("this game is not over yet")
	case tape == nil:
		err = errors.New("this game was not recorded")
	default:
		l, err = engine.ReadLog(tape)
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(4 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := newConn(p.ID, len(m.Player), cancel)
	c.idle = true
	go s.tell(ctx, ws, c)

	open := s.open(m)
	moves := make([]replayMove, len(l.Moves))
	for i, x := range l.Moves {
		moves[i] = replayMove{x.Turn, x.Quiet}
	}
	c.push(toBrowser{T: "faces", Faces: s.faces(m), Scene: sceneOf(r.PathValue("id"), m), Slow: p.Speed == "slow"})
	kept, err := s.store.Kept(r.PathValue("id"), p.ID)
	if err != nil {
		log.Printf("error: replay %s: %v", r.PathValue("id"), err)
	}
	c.push(toBrowser{T: "replay", Seat: me, Moves: moves, Open: open, Kept: kept})
	g := engine.NewReplay(s.cards.DB, l)
	seat, all := me, false
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var q fromBrowser
		if json.Unmarshal(b, &q) != nil || q.Seat < 0 || q.Seat >= len(m.Player) {
			return
		}
		switch q.T {
		case "here":
			c.push(toBrowser{T: "here"})
		case "go":
			if !open {
				q.Seat, q.On = me, false
			}
			// What comes next is shown as it happens, and anything else as it is then.
			next := q.Seat == seat && q.On == all && q.Seq > g.At && !slices.ContainsFunc(l.Moves[min(g.At, len(l.Moves)):max(0, min(q.Seq-1, len(l.Moves)))], func(x engine.Move) bool { return !x.Quiet })
			seat, all = q.Seat, q.On
			g.Go(q.Seq)
			view := g.ViewFor
			if all {
				view = g.ViewOpen
			}
			v := view(seat, c.known[seat])
			v.Base, v.Ans, v.Beside = nil, nil, nil
			if d := v.Decision; d != nil {
				v.Decision = &engine.Decision{Player: d.Player, Seq: d.Seq, Kind: d.Kind, Prompt: d.Prompt, Text: d.Text, Source: d.Source}
			}
			c.push(toBrowser{T: "view", Seat: seat, View: v, At: &g.At, Jump: !next, Stray: g.Stray})
		}
	}
}
