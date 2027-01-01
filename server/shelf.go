package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/store"
)

// A player can have several adventures. They are in one of them, and the others are on
// the shelf until they go on with them.

// maxAdventures is how many somebody can have at once.
const maxAdventures = 10

// space says whether there is room for another adventure.
func (s *Server) space(player string) error {
	l, err := s.store.Shelf(player)
	if err == nil && len(l) >= maxAdventures-1 {
		err = fail("you have ten adventures, so delete one first")
	}
	return err
}

// dueling finds the adventure on the shelf that a duel belongs to, or nil.
func (s *Server) dueling(p *store.Player, game string) (*acting, error) {
	l, err := s.store.Shelf(p.ID)
	if err != nil {
		return nil, err
	}
	for _, x := range l {
		var sv struct{ Duel *adventure.Duel }
		if err := json.Unmarshal(x.Adventure, &sv); err != nil {
			return nil, err
		}
		if sv.Duel != nil && sv.Duel.Game == game {
			return s.resume(p, x.ID, x.Adventure)
		}
	}
	return nil, nil
}

// shelfLine is what the list of adventures says of one.
type shelfLine struct {
	ID     string    `json:"id"` // empty for the one that the player is in
	Name   string    `json:"name,omitempty"`
	Hero   string    `json:"hero"`
	Mode   string    `json:"mode,omitempty"`
	Level  string    `json:"level,omitempty"`
	Life   int       `json:"life"`
	Max    int       `json:"max"`
	Gold   int       `json:"gold"`
	Wins   int       `json:"wins"`
	Forge  bool      `json:"forge,omitempty"` // it was brought from there, with its world
	Duel   string    `json:"duel,omitempty"`
	Played time.Time `json:"played"`
	Realm  string    `json:"realm,omitempty"` // the code of a shared world
	With   []string  `json:"with,omitempty"`  // and who else is in it
}

// handleShelf lists a player's adventures: the one that they are in, and then the
// others, the last played first.
func (s *Server) handleShelf(w http.ResponseWriter, r *http.Request, p *store.Player) {
	l, err := s.store.Shelf(p.ID)
	if p.Adventure != nil {
		l = append([]store.Shelved{{Adventure: p.Adventure}}, l...)
	}
	out := []shelfLine{}
	for _, x := range l {
		var v adventure.Save
		if e := json.Unmarshal(x.Adventure, &v); e != nil {
			err = errors.Join(err, e)
			continue
		}
		y := shelfLine{ID: x.ID, Name: v.Name, Hero: v.Hero, Mode: v.Mode, Life: v.Life, Max: v.Max, Gold: v.Gold, Wins: v.Wins, Forge: v.Name != "", Played: v.Moved}
		if v.Level != nil {
			y.Level = v.Level.Name
		}
		if v.Duel != nil {
			y.Duel = v.Duel.Game
		}
		if y.Realm = v.Realm; y.Realm != "" {
			d, e := s.store.Dwellers(y.Realm)
			err = errors.Join(err, e)
			for _, z := range d {
				if z.Player != p.ID {
					y.With = append(y.With, z.Name)
				}
			}
		}
		out = append(out, y)
	}
	slices.SortStableFunc(out, func(a, b shelfLine) int {
		if (a.ID == "") != (b.ID == "") {
			if a.ID == "" {
				return -1
			}
			return 1
		}
		return b.Played.Compare(a.Played)
	})
	reply(w, out, err)
}

// handleTake goes on with an adventure from the shelf, or deletes one.
func (s *Server) handleTake(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Take, Drop string }
	err := read(w, r, &in)
	defer s.lockUser(p.ID)()
	switch {
	case err != nil:
	case in.Take != "":
		err = s.store.Take(p.ID, in.Take, newID(12))
	case in.Drop != "":
		var l []store.Shelved
		if l, err = s.store.Shelf(p.ID); err != nil {
			break
		}
		if i := slices.IndexFunc(l, func(x store.Shelved) bool { return x.ID == in.Drop }); i >= 0 {
			var v struct{ Realm string }
			if err = json.Unmarshal(l[i].Adventure, &v); err != nil {
				break
			}
			err = s.store.DropShelved(p.ID, in.Drop, v.Realm)
		}
	default:
		err = fail("bad request")
	}
	if errors.Is(err, store.ErrNotFound) {
		err = fail("this adventure is not there any more")
	}
	reply(w, nil, err)
}
