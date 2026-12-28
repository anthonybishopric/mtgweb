package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
)

// deckFor finds a deck by name: a starter, or "adventure" for the player's own.
func (s *Server) deckFor(p *store.Player, name string) ([]string, error) {
	if name == "adventure" {
		if p.Adventure == nil {
			return nil, fail("start an adventure first, or choose a starter deck")
		}
		var sv adventure.Save
		err := json.Unmarshal(p.Adventure, &sv)
		return sv.Deck, err
	}
	if d, ok := s.world.Starters[name]; ok {
		return d, nil
	}
	return nil, fail("no such deck")
}

func (s *Server) handleNew(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Starter, Hero string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	defer s.lockUser(p.ID)()
	sv, err := adventure.New(s.world, newSeed()>>12, in.Starter, in.Hero)
	if err != nil {
		reply(w, nil, userError{err})
		return
	}
	b, err := json.Marshal(sv)
	if err == nil {
		err = s.store.SaveAdventure(p.ID, b)
	}
	reply(w, nil, err)
}

// handleAdventure sends everything the map page needs, the map included.
func (s *Server) handleAdventure(w http.ResponseWriter, r *http.Request, p *store.Player) {
	if p.Adventure == nil {
		reply(w, nil, fail("you have not started an adventure"))
		return
	}
	var sv adventure.Save
	if err := json.Unmarshal(p.Adventure, &sv); err != nil {
		reply(w, nil, err)
		return
	}
	if sv.Duel != nil && !s.playable(sv.Duel.Game) {
		defer s.lockUser(p.ID)()
		a, err := s.load(p.ID)
		if err != nil {
			reply(w, nil, err)
			return
		}
		a.save.Duel, sv.Duel = nil, nil
		if err := s.keep(a); err != nil {
			reply(w, nil, err)
			return
		}
	}
	wd := s.worldFor(sv.Seed)
	type biome struct {
		Name    string   `json:"name"`
		Color   string   `json:"color"`
		Tileset string   `json:"tileset"`
		Decor   []string `json:"decor"`
	}
	var bs []biome
	for _, b := range s.world.Biomes {
		bs = append(bs, biome{b.Name, b.Color, b.Tileset, b.Decor})
	}
	reply(w, map[string]any{"save": sv, "size": adventure.Size, "tile": adventure.Tile, "speed": adventure.Speed, "map": wd.Map(), "places": wd.Places, "biomes": bs, "inn": adventure.InnPrice}, nil)
}

// acting is one player's adventure, locked while a request changes it.
type acting struct {
	p     *store.Player
	save  *adventure.Save
	world *adventure.World
}

// adventure wraps a handler that changes the adventure. The reply always holds
// the new save next to whatever the handler returns.
func (s *Server) adventure(f func(*acting, json.RawMessage) (any, error)) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var in json.RawMessage
		if err := read(w, r, &in); err != nil {
			reply(w, nil, err)
			return
		}
		defer s.lockUser(p.ID)()
		a, err := s.load(p.ID)
		if err != nil {
			reply(w, nil, err)
			return
		}
		out, err := f(a, in)
		if err != nil {
			reply(w, nil, err)
			return
		}
		if err := s.keep(a); err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]any{"save": a.save, "out": out}, nil)
	})
}

// load reads a player again now that they are locked.
func (s *Server) load(id string) (*acting, error) {
	p, err := s.store.Player(id)
	if err != nil {
		return nil, err
	}
	if p.Adventure == nil {
		return nil, fail("you have not started an adventure")
	}
	a := &acting{p: p, save: &adventure.Save{}}
	if err := json.Unmarshal(p.Adventure, a.save); err != nil {
		return nil, err
	}
	a.world = s.worldFor(a.save.Seed)
	return a, nil
}

func (s *Server) keep(a *acting) error {
	b, err := json.Marshal(a.save)
	if err != nil {
		return err
	}
	return s.store.SaveAdventure(a.p.ID, b)
}

func (s *Server) doMove(a *acting, in json.RawMessage) (any, error) {
	var m struct{ X, Y float64 }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad position")
	}
	a.save.Move(s.world, a.world, m.X, m.Y, time.Now())
	return nil, nil
}

func (s *Server) doDuel(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Roam int
		X, Y float64
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if a.save.Duel != nil {
		return map[string]string{"game": a.save.Duel.Game}, nil
	}
	a.save.Move(s.world, a.world, m.X, m.Y, time.Now())
	name, e, err := a.save.Challenge(s.world, a.world, m.Roam, m.X, m.Y)
	if err != nil {
		return nil, userError{err}
	}
	id, err := s.newGame(meta{Player: [2]string{a.p.ID, a.p.ID}, AI: 1, For: "adventure"},
		[2]engine.Seat{{Name: a.p.Name, Deck: a.save.Deck, Life: a.save.Life}, {Name: e.Name, Deck: e.Deck, Life: e.Life}})
	if err != nil {
		return nil, err
	}
	a.save.Duel = &adventure.Duel{Game: id, Enemy: name, Roam: m.Roam}
	return map[string]string{"game": id}, nil
}

// settleDuel pays out a finished duel. It is safe to call more than once.
func (s *Server) settleDuel(rm *room) error {
	id := rm.meta.Player[0]
	defer s.lockUser(id)()
	a, err := s.load(id)
	if err != nil {
		return err
	}
	if a.save.Duel == nil || a.save.Duel.Game != rm.id {
		return nil
	}
	a.save.Finish(s.world, a.world, cardInfo{s}, rm.g.S.Winner == 0, rm.g.S.Players[0].Life)
	return s.keep(a)
}

// playable reports whether a game can still be loaded: a new version of the
// rules cannot go on with games of an older one.
func (s *Server) playable(id string) bool {
	_, err := s.room(id)
	return err == nil
}

func (s *Server) doTown(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Do   string
		Slot int
		Card string
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	p, err := a.save.Town(a.world)
	if err != nil {
		return nil, userError{err}
	}
	switch m.Do {
	case "look":
	case "buy":
		err = a.save.Buy(s.world, cardInfo{s}, p, m.Slot)
	case "sell":
		err = a.save.Sell(cardInfo{s}, m.Card)
	case "rest":
		err = a.save.Rest()
	default:
		err = fail("bad request")
	}
	if err != nil {
		return nil, userError{err}
	}
	return map[string]any{"place": p, "shop": a.save.Shop(s.world, cardInfo{s}, p)}, nil
}

func (s *Server) doDeck(a *acting, in json.RawMessage) (any, error) {
	var m struct{ Deck []string }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if err := a.save.SetDeck(cardInfo{s}, m.Deck); err != nil {
		return nil, userError{err}
	}
	return nil, nil
}
