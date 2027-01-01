package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"github.com/anthonybishopric/mtgweb/limited"
	"io"
	"maps"
	"math/bits"
	"math/rand/v2"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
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
	var in struct {
		adventure.Choice
		Share bool   // others can join the world
		Realm string // the code of a shared world to join
	}
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	defer s.lockUser(p.ID)()
	s.bringing.Lock()
	defer s.bringing.Unlock()
	seed := newSeed() >> 12
	var wd *adventure.World
	var land []byte
	var err error
	if in.Realm = strings.ToUpper(in.Realm); in.Realm != "" {
		wd, land, seed, err = s.realmLand(in.Realm)
	} else if wd, err = s.newWorld(seed); err == nil {
		land, err = json.Marshal(wd)
		land = pack(land)
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	sv, err := adventure.New(s.world, s.kit, wd, seed, in.Choice)
	if err != nil {
		reply(w, nil, userError{err})
		return
	}
	sv.On(wd).Begin(s.kit)
	if sv.Realm = in.Realm; in.Share && in.Realm == "" {
		sv.Realm = newRealm()
	}
	b, err := json.Marshal(sv)
	if err == nil {
		err = s.space(p.ID)
	}
	if err == nil {
		// The world is kept as it is now, since Forge's files change.
		if sv.Realm == "" {
			err = s.store.Bring(p.ID, newID(12), b, pack(nil), land, nil)
		} else {
			err = s.store.Dwell(p.ID, newID(12), b, pack(nil), land, sv.Realm, seed, in.Realm == "", sv.Hero)
		}
	}
	switch err {
	case store.ErrNotFound:
		err = errNoRealm
	case store.ErrTwice:
		err = fail("you have a character in this world already")
	case store.ErrFull:
		err = fail("this world is full")
	}
	reply(w, nil, err)
}

// newWorld makes a world of Forge's size.
func (s *Server) newWorld(seed uint64) (*adventure.World, error) {
	f, err := s.newLand(seed)
	if err != nil {
		return nil, err
	}
	kinds, err := s.plane.Kinds()
	if err != nil {
		return nil, err
	}
	return adventure.FromForge(s.world, f, kinds), nil
}

// newLand is the same as Forge would have it in a saved game.
func (s *Server) newLand(seed uint64) (*forge.World, error) {
	f, err := s.plane.Make(seed)
	if err == nil {
		adventure.Name(s.world, f, rand.New(rand.NewPCG(seed, 21)))
		for _, x := range f.Places {
			if x.Name == "Spawn" {
				f.X, f.Y = x.X, x.Y+8 // just below it
			}
		}
	}
	return f, err
}

// maxSave is how large a saved game of Forge may be. Real ones have 3 MB.
const maxSave = 8 << 20

// handleBring makes an adventure of a saved game of Forge. Without ?keep=1 it only says
// what would come of it. The file is read in a moment and never kept whole.
func (s *Server) handleBring(w http.ResponseWriter, r *http.Request, p *store.Player) {
	// This type makes a cross-site form post impossible.
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		reply(w, nil, fail("expected a file"))
		return
	}
	late := http.NewResponseController(w)
	late.SetReadDeadline(time.Now().Add(time.Minute))
	body := http.MaxBytesReader(w, r.Body, maxSave)
	select { // each file is in memory while it waits for its turn
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		io.Copy(io.Discard, body) // or the browser would not read the answer
		reply(w, nil, fail("many saved games are being imported right now, so try again in a minute"))
		return
	}
	b, err := io.ReadAll(body)
	late.SetReadDeadline(time.Time{})
	if errors.Is(err, os.ErrDeadlineExceeded) {
		reply(w, nil, fail("the file took too long to arrive, so try again"))
		return
	}
	if err != nil {
		reply(w, nil, fail("that file is too large"))
		return
	}
	defer s.lockUser(p.ID)()
	s.bringing.Lock() // each needs a lot of memory for a moment
	defer s.bringing.Unlock()
	f, err := forge.ReadSave(b)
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
	// Whoever has no world that can be read sets out in a new one.
	seed, fresh := newSeed()>>12, f.World == nil && r.URL.Query().Get("keep") != ""
	if fresh {
		if f.World, err = s.newLand(seed); err != nil {
			reply(w, nil, err)
			return
		}
	}
	sv, land, out := adventure.Bring(s.world, seed, f, heroes, kinds, s.kit.Levels, s.forgeCard)
	if fresh {
		out.Places = 0 // none of theirs
	} else if f.World != nil {
		sv.CatchUp(s.world, s.kit, f.World.Done(s.plane, s.kit.Sites))
		sv.On(land).Tasks(s.kit, f)
	}
	if r.URL.Query().Get("keep") == "" {
		reply(w, out, nil)
		return
	}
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
		err = s.space(p.ID)
	}
	if err == nil {
		err = s.store.Bring(p.ID, newID(12), b, pack(f.Raw), world, extra)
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

// handleAdventure sends everything the map page needs, the map included unless the page has it.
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
	wd, err := s.worldOf(p.ID, "", &sv)
	if err != nil {
		reply(w, nil, err)
		return
	}
	s.inCommon(&acting{p: p, save: &sv, world: wd})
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
	places := slices.Clone(wd.Places)
	for i := range places {
		places[i].Look = s.kit.Look(&places[i])
		places[i].Hidden = sv.Hidden(s.kit, &places[i])
	}
	out := map[string]any{"save": sv, "quests": sv.On(wd).Log(s.kit), "size": wd.Size, "tile": adventure.Tile, "speed": adventure.Speed, "places": places, "biomes": bs,
		"pace": sv.Pace(s.kit), "sight": sv.Sight(s.kit), "knacks": sv.Knacks(s.kit)}
	if sv.Realm != "" {
		with, err := s.company(p.ID, sv.Realm)
		if err != nil {
			reply(w, nil, err)
			return
		}
		out["with"], out["cleared"] = with, sv.Cleared()
	}
	// The land never changes, so a page that has it does not get it again.
	if r.URL.Query().Get("have") != strconv.FormatUint(sv.Seed, 10) {
		out["map"] = wd.Map()
	}
	large(w, r, out) // a world from Forge is
}

// large answers with something that is worth packing.
func large(w http.ResponseWriter, r *http.Request, out any) {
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
	w.Write(pack(b))
}

// acting is one player's adventure, locked while a request changes it.
type acting struct {
	p     *store.Player
	save  *adventure.Save
	world *adventure.World
	shelf string // where it is, if it is not the one that the player is in

	// Of a shared world: what it had in common when it was read, and what that is now.
	was, common *adventure.Common
	rev         int
	err         error // of reading it
}

// adventure wraps a handler that changes the adventure. The reply always holds
// the new save next to whatever the handler returns, but for steps.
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
		// A page that was open when the player went on with another adventure.
		if on := r.Header.Get("X-Adventure"); on != "" && on != strconv.FormatUint(a.save.Seed, 10) {
			reply(w, nil, fail("you have switched to another adventure, so reload this page"))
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
		if b, ok := out.(steps); ok {
			reply(w, b, nil)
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
	return s.resume(p, "", p.Adventure)
}

func (s *Server) resume(p *store.Player, shelf string, b []byte) (a *acting, err error) {
	a = &acting{p: p, save: &adventure.Save{}, shelf: shelf}
	if err := json.Unmarshal(b, a.save); err != nil {
		return nil, err
	}
	if a.world, err = s.worldOf(p.ID, shelf, a.save); err != nil {
		return nil, err
	}
	a.save.Settle(s.forgeCard) // it is saved with whatever is done next
	a.save.Tidy()
	a.save.On(a.world)
	s.inCommon(a)
	return a, nil
}

func (s *Server) keep(a *acting) error {
	if a.err != nil {
		return a.err
	}
	b, err := json.Marshal(a.save)
	if err != nil {
		return err
	}
	if a.shelf != "" {
		err = s.store.SaveShelved(a.p.ID, a.shelf, b)
	} else {
		err = s.store.SaveAdventure(a.p.ID, b)
	}
	if err == nil && a.save.Realm != "" {
		err = s.keepRealm(a)
	}
	return err
}

// steps is what walking has changed: who came and who went. It is sent in place of the
// whole save, as people walk every second.
type steps struct {
	Came []adventure.Roamer `json:"came,omitempty"`
	Gone []int              `json:"gone,omitempty"`
	With []fellow           `json:"with,omitempty"` // others in a shared world
}

func (s *Server) doMove(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		X, Y float64
		All  bool // the page may have missed something
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad position")
	}
	old := map[int]bool{}
	for _, r := range a.save.Roam {
		old[r.ID] = true
	}
	a.save.Move(s.world, a.world, s.kit, m.X, m.Y, time.Now())
	if len(a.save.Says) > 0 {
		return s.told(a, &adventure.Turn{}), nil
	}
	if m.All {
		return nil, nil
	}
	var out steps
	for _, r := range a.save.Roam {
		if !old[r.ID] {
			out.Came = append(out.Came, r)
		}
		delete(old, r.ID)
	}
	out.Gone = slices.Sorted(maps.Keys(old))
	if a.save.Realm != "" {
		var err error
		if out.With, err = s.company(a.p.ID, a.save.Realm); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// told is what quests have to say, for somebody on the world map.
func (s *Server) told(a *acting, turn *adventure.Turn) map[string]any {
	a.save.Present(s.kit, cardInfo{s}, turn)
	hidden := []int{}
	for i := range a.world.Places {
		if a.save.Hidden(s.kit, &a.world.Places[i]) {
			hidden = append(hidden, a.world.Places[i].ID)
		}
	}
	return map[string]any{"turn": turn, "talk": a.save.Speech(s.world, a.world, s.kit), "quests": a.save.Log(s.kit), "hidden": hidden}
}

// doQuests is the log of quests.
func (s *Server) doQuests(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		Do string
		N  int
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	var err error
	switch m.Do {
	case "look":
	case "track":
		err = a.save.Follow(m.N)
	case "abandon":
		err = a.save.Abandon(s.kit, m.N)
	default:
		err = fail("bad request")
	}
	if err != nil {
		return nil, userError{err}
	}
	return a.save.Log(s.kit), nil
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
			who, m.Roam = &adventure.Foe{Thing: m.Thing, Name: e.Name, Arena: a.save.Inside.Bout != nil}, -1
		}
	} else {
		a.save.Move(s.world, a.world, s.kit, m.X, m.Y, time.Now())
		name, e, err = a.save.Challenge(s.world, s.kit, m.Roam)
		me, foe = a.save.Sides(s.kit)
	}
	if err != nil {
		return nil, userError{err}
	}
	id, err := s.newGame(meta{Player: []string{a.p.ID, a.p.ID}, AI: 1, For: "adventure", Place: "~" + s.world.Biomes[a.save.Ground(a.world)].Letter()},
		[]engine.Seat{{Name: cmp.Or(a.save.Name, a.p.Name), Deck: a.save.Deck, Leads: a.save.Leads, Life: max(1, a.save.Life+me.Life), Field: me.Field, Command: me.Command, More: me.More, Shards: me.Shards},
			{Name: e.Name, Deck: e.Deck, Life: max(1, a.save.Against(e)+foe.Life), Field: foe.Field, Command: foe.Command, More: foe.More, Shards: foe.Shards}})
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
		// The player may have gone on with another adventure in the meantime.
		if a, err = s.dueling(a.p, rm.id); a == nil {
			return err
		}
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

// doCards is the collection: what may be sold, and for how much. Everybody in a town buys cards.
func (s *Server) doCards(a *acting, in json.RawMessage) (any, error) {
	var m struct{ Sell map[string]int }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	_, far := a.save.Town(a.world)
	if len(m.Sell) > 0 {
		err := far
		if err == nil {
			err = a.save.Sell(cardInfo{s}, m.Sell)
		}
		if err != nil {
			return nil, userError{err}
		}
	}
	prices := map[string]int{}
	for _, r := range []string{"C", "U", "R", "M"} {
		prices[r] = a.save.Worth(r)
	}
	return map[string]any{"used": a.save.Used(), "prices": prices, "town": far == nil}, nil
}

// doStall is everything at a shop, an inn, a spell smith, a shard trader or an arena.
func (s *Server) doStall(a *acting, in json.RawMessage) (any, error) {
	var m struct {
		ID     int
		Do     string
		Slot   int
		Shards bool
		With   string
		Wish   adventure.Wish
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	k, cards := s.kit, cardInfo{s}
	f, t, err := a.save.At(a.world, k, m.ID)
	if err != nil {
		return nil, userError{err}
	}
	var got *adventure.Reward
	kind := map[string]string{"buy": "shop", "restock": "shop", "trade": "shardtrader", "pull": "spellsmith", "take": "spellsmith", "decline": "spellsmith", "join": "arena", "quit": "arena", "compete": "inn"}[m.Do]
	if m.Do != "look" && kind != t.Kind && !(kind == "shop" && t.Kind == "Rotating") {
		return nil, fail("bad request")
	}
	switch m.Do {
	case "buy", "restock":
		x, ok := a.save.Trades(k, f)[t.ID]
		if !ok {
			return nil, fail("this shop is closed")
		}
		if m.Do == "buy" {
			got, err = a.save.Buy(k, cards, t, x, m.Slot)
		} else {
			err = a.save.Restock(t, x)
		}
	case "compete":
		err = a.save.Compete(a.world, k, m.With, newID(9), time.Now())
	case "trade":
		err = a.save.TradeShards(!m.Shards)
	case "pull":
		err = a.save.Pull(k, cards, m.Wish, m.Shards)
	case "take", "decline":
		err = a.save.Decide(m.Do == "take")
	case "join":
		err = a.save.Join(s.world, s.kit, t)
	case "quit":
		got = &adventure.Reward{Won: true}
		a.save.Quit(k, cards, t, got)
	}
	if err != nil {
		return nil, userError{err}
	}
	return map[string]any{"stall": a.save.Stall(s.world, a.world, k, cards, f, t, m.Wish), "got": got}, nil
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
	// Cards that Forge keeps out of rewards and shops.
	var cfg struct{ RestrictedCards, RestrictedEditions, RestrictedEvents []string }
	if err = s.plane.JSON("config.json", &cfg); err != nil {
		return
	}
	if k.Levels, err = s.plane.Levels(); err != nil {
		return
	}
	if k.Starts, err = adventure.Starts(s.plane, k.Levels, s.forgeCard, func(n string) bool { return slices.Contains(limited.Basics[:], n) }); err != nil {
		return
	}
	k.Commander = func(deck []string, leads []engine.Lead) error { return limited.CheckBrew(deck, leads, s.brewCard) }
	if k.Quests, err = s.plane.Quests(); err != nil {
		return
	}
	if k.Tags, err = s.plane.Tags(); err != nil {
		return
	}
	k.Names = map[string]string{}
	for n, e := range s.world.Enemies {
		if k.Names[n] = e.Name; len(e.Deck) > 0 {
			k.Folk = append(k.Folk, n)
		}
	}
	slices.Sort(k.Folk)
	k.Sets = s.contestSets(slices.Concat(cfg.RestrictedEditions, cfg.RestrictedEvents))
	s.barred = map[string]bool{}
	for _, n := range cfg.RestrictedCards {
		s.barred[n] = true
	}
	s.world.Sites, s.world.Story = nil, nil
	for _, b := range s.world.Biomes {
		names, err := s.plane.SitesOf(b.Name)
		if err != nil {
			return err
		}
		var l, story []adventure.Site
		for _, n := range names {
			if x := k.Sites[n]; slices.ContainsFunc(x.QuestTags, func(t string) bool {
				return strings.HasPrefix(t, "Quest_") || t == "Spawn" || t == "Arzakon" || t == "Emrakul"
			}) {
				story = append(story, adventure.Site{Type: n, Name: cmp.Or(x.DisplayName, n)})
			}
			switch x := k.Sites[n]; x.Type {
			case "", "town", "capital", "castle":
			default:
				if _, err := s.plane.File(x.Map); err == nil {
					l = append(l, adventure.Site{Type: n, Name: cmp.Or(x.DisplayName, n)})
				}
			}
		}
		s.world.Sites, s.world.Story = append(s.world.Sites, l), append(s.world.Story, story)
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
	all, life := false, a.save.Life
	switch m.Do {
	case "walk":
		return nil, nil
	case "look":
		if all = true; a.save.Heal(a.world) {
			turn.Text = "You are back to full life."
		}
	case "enter":
		if err, all = a.save.Enter(a.world, k), true; a.save.Life > life {
			turn.Text = "You are back to full life."
		}
	case "touch":
		turn, err = a.save.Touch(k, cardInfo{s}, m.ID)
	case "answer":
		turn, err = a.save.Answer(k, cardInfo{s}, m.Answer)
	case "leave":
		if a.save.Inside != nil && a.save.Inside.Bout != nil {
			return nil, fail("you are in the arena")
		}
		if a.save.Inside != nil {
			a.save.Leave(k)
		}
		turn.Left = true
	default:
		err = fail("bad request")
	}
	if err != nil {
		return nil, userError{err}
	}
	a.save.Present(k, cardInfo{s}, turn)
	if a.save.Inside == nil {
		return s.told(a, turn), nil
	}
	if turn.Fight == 0 {
		turn.Fight = a.save.Inside.Fight
	}
	out := map[string]any{"turn": turn, "quests": a.save.Log(k), "pace": a.save.Pace(k), "sight": a.save.Sight(k), "knacks": a.save.Knacks(k), "speed": adventure.Speed}
	c, err := a.save.Scene(s.world, a.world, k, all || turn.Floor)
	if err != nil {
		return nil, err
	}
	out["scene"] = c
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
		Deck  []string
		Leads []engine.Lead // of Deck
		Look  bool          // only look at it, with what the cards are
		Pick  *int          // another deck to turn to
		Name  *string       // for the one in use
		New   bool          // turn to a new one without cards
		Drop  *int          // throw this one away
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	var err error
	if m.Deck != nil {
		err = a.save.SetDeck(cardInfo{s}, m.Deck, m.Leads)
	}
	if m.Name != nil && err == nil {
		err = a.save.NameDeck(*m.Name)
	}
	if m.Pick != nil && err == nil {
		err = a.save.PickDeck(*m.Pick)
	}
	if m.New && err == nil {
		err = a.save.EmptyDeck()
	}
	if m.Drop != nil && err == nil {
		err = a.save.DropDeck(*m.Drop)
	}
	if err != nil {
		return nil, userError{err}
	}
	out := map[string]any{}
	if err := a.save.Ready(s.kit); err != nil {
		out["lacks"] = err.Error()
	}
	if m.Look && a.save.Commander() {
		cards := map[string]*limited.Card{}
		for n := range a.save.Cards {
			cards[n] = s.brewCard(n)
		}
		for _, n := range append(limited.Basics[:], "Wastes") {
			cards[n] = s.brewCard(n)
		}
		out["cards"] = cards
	}
	return out, nil
}

// Find lists the cards that a reward of Forge can be. One that asks for a set that is
// not here can be from any. The answers are kept, as Forge has only so many questions.
func (c cardInfo) Find(r forge.Reward) []string {
	key, _ := json.Marshal([]any{r.Rarity, r.Colors, r.Editions, r.SubTypes, r.CardTypes, r.SuperTypes, r.CardText, r.ColorType, r.MatchAllColors})
	if l, ok := c.s.finds.Load(string(key)); ok {
		return l.([]string)
	}
	l := c.find(r)
	c.s.finds.Store(string(key), l)
	return l
}

var wubrg = []string{"white", "blue", "black", "red", "green"}

func (c cardInfo) find(r forge.Reward) (out []string) {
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
		if i := slices.Index(wubrg, x); i >= 0 {
			cols |= 1 << i
		}
	}
	var text *regexp.Regexp
	if r.CardText != "" {
		var err error
		if text, err = regexp.Compile("(?i)" + r.CardText); err != nil {
			return nil
		}
	}
	db := c.s.cards.DB
	fits := func(n, rarity string) bool {
		if rarity == "L" || want != "" && !strings.Contains(want, rarity) || c.s.barred[n] {
			return false
		}
		d := db.Get(n)
		many := bits.OnesCount8(d.Colors)
		// As in Forge: no other colours than these, but at least one.
		if cols != 0 && (d.Colors&^cols != 0 || many == 0 && !none) || cols == 0 && none && many > 0 || r.MatchAllColors == "true" && d.Colors&cols != cols {
			return false
		}
		switch r.ColorType {
		case "Colorless":
			if many != 0 {
				return false
			}
		case "MonoColor":
			if many != 1 {
				return false
			}
		case "MultiColor":
			if many < 2 {
				return false
			}
		}
		for _, l := range [][]string{r.SubTypes, r.CardTypes, r.SuperTypes} {
			if len(l) > 0 && !slices.ContainsFunc(l, d.Is) {
				return false
			}
		}
		return text == nil || text.MatchString(d.Oracle)
	}
	for _, code := range r.Editions {
		if x := c.s.sets[strings.ToUpper(code)]; x != nil {
			for _, rarity := range []string{"C", "U", "R", "M", "S"} {
				for _, n := range x.Cards[rarity] {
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

// Fits lists what a spell smith can make.
func (c cardInfo) Fits(w adventure.Wish) (out []string) {
	var cols uint8
	for i, l := range "WUBRG" {
		if strings.ContainsRune(w.Colors, l) {
			cols |= 1 << i
		}
	}
	lo, hi := 0, 1<<30
	switch w.Cost {
	case "0-2":
		hi = 2
	case "3-5":
		lo, hi = 3, 5
	case "6-8":
		lo, hi = 6, 8
	case "9+":
		lo = 9
	}
	try := func(n, rarity string) {
		d := c.s.cards.DB.Get(n)
		if v := d.Cost.CMC(); rarity != "L" && !c.s.barred[n] && (w.Rarity == "" || w.Rarity == rarity) && (w.Colors == "" || d.Colors == cols) && v >= lo && v <= hi {
			out = append(out, n)
		}
	}
	if w.Set != "" {
		if x := c.s.sets[w.Set]; x != nil {
			for _, rarity := range []string{"C", "U", "R", "M"} {
				for _, n := range x.Cards[rarity] {
					try(n, rarity)
				}
			}
		}
		return
	}
	for _, n := range c.s.cards.Names {
		try(n, c.s.cards.Rarity[n])
	}
	return
}

// Packs lists the sets that come in packs, the newest first.
func (c cardInfo) Packs(from, to int) (out []adventure.Pack) {
	var l []*limited.Set
	for _, x := range c.s.sets {
		year, _ := strconv.Atoi(x.Date[:min(4, len(x.Date))])
		if x.Draftable() && (from == 0 || year >= from) && (to == 0 || year <= to) {
			l = append(l, x)
		}
	}
	slices.SortFunc(l, func(a, b *limited.Set) int { return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(a.Code, b.Code)) })
	for _, x := range l {
		out = append(out, adventure.Pack{Code: x.Code, Name: x.Name})
	}
	return
}
