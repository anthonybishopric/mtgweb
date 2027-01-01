package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
)

// Watching: a player can make a link with which others see the game as that player
// does, their hand included. Those who watch are kept apart from the players, so
// they do not count as somebody who is here, and nothing they send does anything.

var errUnwatched = errors.New("this game is no longer shared")

// share makes the link of a seat, or takes it back. The room is locked.
func (s *Server) share(rm *room, seat int, on bool) error {
	if rm.meta.AI == seat || on == (rm.shared[seat] != "") {
		return nil
	}
	if !on {
		if err := s.store.Unshare(rm.id, seat); err != nil {
			return err
		}
		rm.shared[seat] = ""
		for c, at := range rm.watchers {
			if at == seat {
				delete(rm.watchers, c)
				c.push(toBrowser{T: "gone", Error: errUnwatched.Error()})
				time.AfterFunc(patience, c.cancel) // the page leaves by itself
			}
		}
		return nil
	}
	code := newID(16)
	if err := s.store.Share(code, rm.id, seat); err != nil {
		return err
	}
	rm.shared[seat] = code
	return nil
}

// watched is how many watch through the link of each seat.
func (rm *room) watched() []int {
	n := make([]int, len(rm.meta.Player))
	for _, seat := range rm.watchers {
		n[seat]++
	}
	return n
}

// tellShared tells the players their own links, and how many watch.
func (rm *room) tellShared(only *conn) {
	n := rm.watched()
	for c := range rm.conns {
		for seat, p := range rm.meta.Player {
			if p == c.player && seat != rm.meta.AI && (only == nil || only == c) {
				c.push(toBrowser{T: "shared", Seat: seat, Code: rm.shared[seat], Watch: n})
			}
		}
	}
}

// showWatcher sends somebody who watches what the player sees. Of a question only
// the words are sent, not what the answer could be.
func (rm *room) showWatcher(c *conn, seat int) {
	v := rm.g.ViewFor(seat, c.known[seat])
	if d := v.Decision; d != nil {
		v.Decision = &engine.Decision{Player: d.Player, Seq: d.Seq, Kind: d.Kind, Prompt: d.Prompt, Text: d.Text, Source: d.Source}
	}
	v.Base, v.Ans = nil, nil
	c.push(toBrowser{T: "view", Seat: seat, View: v})
}

func (s *Server) handleWatch(w http.ResponseWriter, r *http.Request, p *store.Player) {
	code := r.PathValue("code")
	id, seat, err := s.store.Shared(code)
	var rm *room
	if err == nil {
		rm, err = s.room(id)
	}
	if errors.Is(err, store.ErrNotFound) {
		err = errUnwatched
	} else if err == nil && slices.Contains(rm.meta.Player, p.ID) {
		err = errors.New("you play in this game yourself") // and must not see what another player has
	} else if err != nil && !errors.Is(err, engine.ErrVersion) {
		reply(w, nil, err)
		return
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
	faces := s.faces(rm.meta)
	c := newConn(p.ID, len(rm.meta.Player), cancel)
	if rm = s.lockRoom(rm); rm == nil {
		return
	}
	if rm.shared[seat] != code { // taken back just now
		rm.mu.Unlock()
		return // it will try again, and hear so
	}
	rm.watchers[c] = seat
	c.push(toBrowser{T: "faces", Faces: faces, Scene: sceneOf(rm.id, rm.meta), Slow: p.Speed == "slow"})
	rm.showWatcher(c, seat)
	rm.tellShared(nil)
	rm.mu.Unlock()
	defer func() {
		rm.mu.Lock()
		if _, ok := rm.watchers[c]; ok {
			delete(rm.watchers, c)
			rm.tellShared(nil)
		}
		rm.mu.Unlock()
	}()
	c.idle = true
	go s.tell(ctx, ws, c)
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m fromBrowser
		if json.Unmarshal(b, &m) != nil {
			return
		}
		if m.T == "here" {
			c.push(toBrowser{T: "here"})
		} else {
			c.push(toBrowser{T: "error", Seat: seat, Error: "you are only watching"})
		}
	}
}
