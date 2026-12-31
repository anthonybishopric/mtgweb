package server

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/store"
)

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

// maxSave is how large a saved game of Forge may be. Real ones have 3 MB.
const maxSave = 16 << 20

// handleBring makes an adventure of a saved game of Forge. Without ?keep=1 it only says
// what would come of it. The file is read in a moment and never kept whole.
func (s *Server) handleBring(w http.ResponseWriter, r *http.Request, p *store.Player) {
	// This type makes a cross-site form post impossible.
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		reply(w, nil, fail("expected a file"))
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSave))
	if err != nil {
		reply(w, nil, fail("that file is too large"))
		return
	}
	s.bringing.Lock() // each needs a lot of memory for a moment
	f, err := forge.ReadSave(b)
	s.bringing.Unlock()
	if err != nil {
		reply(w, nil, userError{err})
		return
	}
	heroes, err := s.plane.Heroes()
	if err != nil {
		reply(w, nil, err)
		return
	}
	kinds, err := s.plane.Kinds()
	if err != nil {
		reply(w, nil, err)
		return
	}
	sv, land, out := adventure.Bring(s.world, newSeed()>>12, f, heroes, kinds, s.forgeCard)
	if f.World != nil {
		sv.CatchUp(s.world, s.kit, f.World.Done(s.plane, s.kit.Sites))
	}
	if r.URL.Query().Get("keep") == "" {
		reply(w, out, nil)
		return
	}
	defer s.lockUser(p.ID)()
	var world, extra []byte
	if sv.Own {
		if b, err = json.Marshal(land); err == nil {
			world = pack(b)
			b, err = json.Marshal(map[string][]byte{"changes": f.World.Changes, "objects": f.World.Objects})
			extra = pack(b)
		}
	}
	if err == nil {
		b, err = json.Marshal(sv)
	}
	if err == nil {
		err = s.store.Bring(p.ID, b, pack(f.Raw), world, extra)
	}
	reply(w, out, err)
}

// forgeCard is the name here of a card in Forge, or "". Forge has the cards that were
// changed for Arena under names of their own, which stand for the printed ones here.
func (s *Server) forgeCard(name string) string {
	if n := s.names.Find(name); n != "" {
		return n
	}
	if n, ok := strings.CutPrefix(name, "A-"); ok {
		return s.names.Find(n)
	}
	return ""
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
	sv.Settle(s.forgeCard)
	sv.Tidy()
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
	wd, err := s.worldOf(p.ID, &sv)
	if err != nil {
		reply(w, nil, err)
		return
	}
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
	out := map[string]any{"save": sv, "size": wd.Size, "tile": adventure.Tile, "speed": adventure.Speed, "map": wd.Map(), "places": wd.Places, "biomes": bs, "inn": adventure.InnPrice,
		"pace": sv.Pace(s.kit), "sight": sv.Sight(s.kit), "knacks": sv.Knacks(s.kit)}
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		reply(w, out, nil)
		return
	}
	b, err := json.Marshal(out)
	if err != nil {
		reply(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pack(b)) // a world from Forge is large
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
	return s.adventurer(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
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
	if a.world, err = s.worldOf(id, a.save); err != nil {
		return nil, err
	}
	a.save.Settle(s.forgeCard) // it is saved with whatever is done next
	a.save.Tidy()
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
	a.save.Move(s.world, a.world, s.kit, m.X, m.Y, time.Now())
	return nil, nil
}

func (s *Server) doDuel(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Roam  int
		Thing int // somebody in a dungeon
		X, Y  float64
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if a.save.Duel != nil {
		return map[string]string{"game": a.save.Duel.Game}, nil
	}
	var name string
	var e adventure.Enemy
	var me, foe adventure.Side
	var err error
	var who *adventure.Foe
	if a.save.Inside != nil {
		if name, e, me, foe, err = a.save.Opponent(s.world, a.world, s.kit, m.Thing); err == nil {
			who, m.Roam = &adventure.Foe{Thing: m.Thing, Name: e.Name}, -1
		}
	} else {
		a.save.Move(s.world, a.world, s.kit, m.X, m.Y, time.Now())
		name, e, err = a.save.Challenge(s.world, m.Roam)
		me, foe = a.save.Sides(s.kit)
	}
	if err != nil {
		return nil, userError{err}
	}
	id, err := s.newGame(meta{Player: []string{a.p.ID, a.p.ID}, AI: 1, For: "adventure"},
		[]engine.Seat{{Name: cmp.Or(a.save.Name, a.p.Name), Deck: a.save.Deck, Life: max(1, a.save.Life+me.Life), Field: me.Field, Command: me.Command, More: me.More, Shards: me.Shards},
			{Name: e.Name, Deck: e.Deck, Life: max(1, e.Life+foe.Life), Field: foe.Field, Command: foe.Command, More: foe.More, Shards: foe.Shards}})
	if err != nil {
		return nil, err
	}
	a.save.Duel = &adventure.Duel{Game: id, Enemy: name, Roam: m.Roam, Foe: who}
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
	me := rm.g.S.Players[0]
	a.save.Finish(s.world, a.world, s.kit, cardInfo{s}, rm.g.S.Winner == 0, me.Life, me.Shards)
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
		err = a.save.Buy(s.kit, cardInfo{s}, p, m.Slot)
	case "item":
		err = a.save.BuyItem(s.kit, p, m.Card)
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
	type good struct {
		adventure.Good
		About adventure.About `json:"about"`
	}
	goods := []good{}
	for _, g := range a.save.Goods(s.kit, p) {
		goods = append(goods, good{g, s.kit.About(g.Name)})
	}
	return map[string]any{"place": p, "shop": a.save.Shop(s.kit, cardInfo{s}, p), "goods": goods}, nil
}

// outfit reads Forge's items, their shops and who has them.
func (s *Server) outfit() (err error) {
	k := &adventure.Kit{Card: s.thing}
	if k.Sites, err = s.plane.Sites(); err != nil {
		return
	}
	// Floors are read when somebody comes to them, and kept.
	var floors sync.Map
	tints := sync.OnceValue(data.Tints)
	k.Floor = func(name string) (*forge.Floor, error) {
		name = s.plane.MapName(name)
		if f, ok := floors.Load(name); ok {
			return f.(*forge.Floor), nil
		}
		f, err := s.plane.Floor(name, tints())
		if err != nil {
			return nil, err
		}
		floors.Store(name, f)
		return f, nil
	}
	s.world.Sites = nil
	for _, b := range s.world.Biomes {
		names, err := s.plane.SitesOf(b.Name)
		if err != nil {
			return err
		}
		var l []adventure.Site
		for _, n := range names {
			switch x := k.Sites[n]; x.Type {
			case "", "town", "capital", "castle":
			default:
				if _, err := s.plane.File(x.Map); err == nil {
					l = append(l, adventure.Site{Type: n, Name: cmp.Or(x.DisplayName, n)})
				}
			}
		}
		s.world.Sites = append(s.world.Sites, l)
	}
	if k.Items, err = s.plane.Items(); err != nil {
		return
	}
	if k.Shops, err = s.plane.Shops(); err != nil {
		return
	}
	if k.Spoils, err = s.plane.Spoils(); err != nil {
		return
	}
	s.kit, s.things = k, map[string]bool{}
	for n := range k.Items {
		for _, c := range k.About(n).Cards {
			s.things[c] = true
		}
	}
	return
}

// thing is the key of what an item puts into a duel: a card, one that only the
// adventure has, or a token by the name of its script. It is "" if that is not here.
func (s *Server) thing(name string) string {
	name, _, _ = strings.Cut(name, "|") // the set it is from
	for _, k := range []string{name, engine.ExtraKey(name), engine.TokenKey(name)} {
		if s.cards.DB.Has(k) {
			return k
		}
	}
	return s.forgeCard(name)
}

// doDungeon is everything that happens in a dungeon but duels. It answers with what came
// of it and what is on the floor now; whoever comes to a floor asks for all of it.
func (s *Server) doDungeon(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Do     string
		ID     int
		Answer int
		X, Y   *float64
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if a.save.Duel != nil {
		return nil, fail("you are in a duel")
	}
	k := s.kit
	if m.X != nil && m.Y != nil {
		if a.save.Inside != nil {
			a.save.Walk(k, *m.X, *m.Y, time.Now())
		} else {
			a.save.Move(s.world, a.world, k, *m.X, *m.Y, time.Now())
		}
	}
	turn, err := &adventure.Turn{}, error(nil)
	all := false
	switch m.Do {
	case "walk":
		return nil, nil
	case "look":
		all = true
	case "enter":
		err, all = a.save.Enter(a.world, k), true
	case "touch":
		turn, err = a.save.Touch(k, cardInfo{s}, m.ID)
	case "answer":
		turn, err = a.save.Answer(k, cardInfo{s}, m.Answer)
	case "leave":
		if a.save.Inside != nil {
			a.save.Leave()
		}
		turn.Left = true
	default:
		err = fail("bad request")
	}
	if err != nil {
		return nil, userError{err}
	}
	out := map[string]any{"turn": turn, "pace": a.save.Pace(k), "sight": a.save.Sight(k), "knacks": a.save.Knacks(k), "speed": adventure.Speed}
	if a.save.Inside != nil {
		c, err := a.save.Scene(s.world, a.world, k, all || turn.Floor)
		if err != nil {
			return nil, err
		}
		out["scene"] = c
	}
	return out, nil
}

func (s *Server) doItems(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Do, ID string
		X, Y   *float64 // where the player is, for what is used on the map
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if a.save.Duel != nil && m.Do != "look" {
		return nil, fail("you are in a duel")
	}
	var err error
	var used *adventure.Used
	switch m.Do {
	case "look":
	case "wear":
		err = a.save.Wear(s.kit, m.ID)
	case "repair":
		err = a.save.Repair(s.kit, m.ID)
	case "use":
		if m.X != nil && m.Y != nil {
			if a.save.Inside != nil {
				a.save.Walk(s.kit, *m.X, *m.Y, time.Now())
			} else {
				a.save.Move(s.world, a.world, s.kit, *m.X, *m.Y, time.Now())
			}
		}
		used, err = a.save.Use(s.world, a.world, s.kit, m.ID, time.Now())
	default:
		err = fail("bad request")
	}
	if err != nil {
		return nil, userError{err}
	}
	return map[string]any{"items": a.save.Inventory(s.kit), "used": used}, nil
}

func (s *Server) doDeck(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Deck []string
		Pick *int    // another deck to turn to
		Name *string // for the one in use
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	var err error
	if m.Deck != nil {
		err = a.save.SetDeck(cardInfo{s}, m.Deck)
	}
	if m.Name != nil && err == nil {
		err = a.save.NameDeck(*m.Name)
	}
	if m.Pick != nil && err == nil {
		err = a.save.PickDeck(*m.Pick)
	}
	if err != nil {
		return nil, userError{err}
	}
	return nil, nil
}

// Find lists the cards that a reward of Forge can be. One that asks for a set that is
// not here can be from any.
func (c cardInfo) Find(r forge.Reward) (out []string) {
	want := ""
	for _, x := range r.Rarity {
		switch strings.ToLower(strings.ReplaceAll(x, " ", "")) {
		case "common":
			want += "C"
		case "uncommon":
			want += "U"
		case "rare":
			want += "R"
		case "mythic", "mythicrare":
			want += "M"
		}
	}
	var cols uint8
	none := false
	for _, x := range r.Colors {
		if x = strings.ToLower(x); x == "colorless" {
			none = true
		}
		if i := slices.Index([]string{"white", "blue", "black", "red", "green"}, x); i >= 0 {
			cols |= 1 << i
		}
	}
	db := c.s.cards.DB
	fits := func(n, rarity string) bool {
		if rarity == "L" || want != "" && !strings.Contains(want, rarity) {
			return false
		}
		d := db.Get(n)
		if (cols != 0 || none) && d.Colors&cols == 0 && !(none && d.Colors == 0) {
			return false
		}
		for _, l := range [][]string{r.SubTypes, r.CardTypes, r.SuperTypes} {
			if len(l) > 0 && !slices.ContainsFunc(l, d.Is) {
				return false
			}
		}
		return true
	}
	for _, code := range r.Editions {
		if x := c.s.sets[strings.ToUpper(code)]; x != nil {
			for rarity, l := range x.Cards {
				for _, n := range l {
					if fits(n, rarity) {
						out = append(out, n)
					}
				}
			}
		}
	}
	if len(out) > 0 {
		return
	}
	for _, n := range c.s.cards.Names {
		if fits(n, c.s.cards.Rarity[n]) {
			out = append(out, n)
		}
	}
	return
}
