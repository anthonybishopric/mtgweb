package store

import "time"

// What the person who runs the server looks at. None of this changes anything.

// Totals counts what the database holds.
type Totals struct {
	Players  int `json:"players"`
	Accounts int `json:"accounts"` // those of them who can sign in
	Open     int `json:"open"`     // games that are not over
	Over     int `json:"over"`     // and those that are, which are deleted after a while
	Events   int `json:"events"`
	Brews    int `json:"brews"`
}

func (s *Store) Totals() (t Totals, err error) {
	err = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM players), (SELECT COUNT(DISTINCT player) FROM identities),
		(SELECT COUNT(*) FROM games WHERE over = 0), (SELECT COUNT(*) FROM games WHERE over = 1),
		(SELECT COUNT(*) FROM events), (SELECT COUNT(*) FROM brews)`).Scan(&t.Players, &t.Accounts, &t.Open, &t.Over, &t.Events, &t.Brews)
	return
}

// Since counts the players who joined after a time, and those who were here.
func (s *Store) Since(at time.Time) (joined, came int, err error) {
	at = at.UTC()
	err = s.db.QueryRow(s.q(`SELECT (SELECT COUNT(*) FROM players WHERE created > ?),
		(SELECT COUNT(DISTINCT player) FROM sessions WHERE seen > ?)`), at, at).Scan(&joined, &came)
	return
}

// each runs a query and calls f for every row.
func (s *Store) each(f func(scan func(...any) error) error, query string, args ...any) error {
	rows, err := s.db.Query(s.q(query), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// PlayerLine is a player in a list.
type PlayerLine struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Email   string    `json:"email,omitempty"`
	Avatar  string    `json:"avatar"`
	Created time.Time `json:"created"`
	Seen    time.Time `json:"seen"` // to a few minutes, as sessions are
	Events  int       `json:"events"`
	Brews   int       `json:"brews"`
	Games   int       `json:"games"` // that have not been deleted yet
}

// Players lists the newest players, or only the one with an id.
func (s *Store) Players(id string, limit int) ([]*PlayerLine, error) {
	where, args := "", []any{limit}
	if id != "" {
		where, args = ` WHERE p.id = ?`, []any{id, limit}
	}
	out, by := []*PlayerLine{}, map[string]*PlayerLine{}
	err := s.each(func(scan func(...any) error) error {
		p := &PlayerLine{}
		err := scan(&p.ID, &p.Name, &p.Email, &p.Avatar, &p.Created, &p.Events, &p.Brews, &p.Games)
		p.Seen = p.Created
		out, by[p.ID] = append(out, p), p
		return err
	}, `SELECT p.id, p.name, COALESCE((SELECT MAX(i.email) FROM identities i WHERE i.player = p.id), ''), p.avatar, p.created,
		(SELECT COUNT(*) FROM events e WHERE e.player = p.id), (SELECT COUNT(*) FROM brews b WHERE b.player = p.id),
		(SELECT COUNT(*) FROM seats x WHERE x.player = p.id) FROM players p`+where+` ORDER BY p.created DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	// SQLite forgets that the latest of several times is a time, so that is found here.
	return out, s.each(func(scan func(...any) error) error {
		var id string
		var at time.Time
		err := scan(&id, &at)
		if p := by[id]; p != nil && at.After(p.Seen) {
			p.Seen = at
		}
		return err
	}, `SELECT player, seen FROM sessions`)
}

// GameLine is a game in a list.
type GameLine struct {
	ID      string
	Meta    []byte
	Over    bool
	Taped   bool // there is a log of it
	Updated time.Time
	Names   map[string]string // of the people in it, by id
}

// Games lists the games played last, of everybody or of one player.
func (s *Store) Games(player string, limit int) ([]*GameLine, error) {
	which, args := `SELECT id FROM games ORDER BY updated DESC LIMIT ?`, []any{limit}
	if player != "" {
		which, args = `SELECT g.id FROM games g JOIN seats x ON x.game = g.id WHERE x.player = ? ORDER BY g.updated DESC LIMIT ?`, []any{player, limit}
	}
	out, by := []*GameLine{}, map[string]*GameLine{}
	err := s.each(func(scan func(...any) error) error {
		g, over := &GameLine{Names: map[string]string{}}, 0
		err := scan(&g.ID, &g.Meta, &over, &g.Taped, &g.Updated)
		g.Over = over != 0
		out, by[g.ID] = append(out, g), g
		return err
	}, `SELECT id, meta, over, log IS NOT NULL, updated FROM games WHERE id IN (`+which+`) ORDER BY updated DESC`, args...)
	if err != nil {
		return nil, err
	}
	return out, s.each(func(scan func(...any) error) error {
		var game, id, name string
		err := scan(&game, &id, &name)
		if g := by[game]; g != nil {
			g.Names[id] = name
		}
		return err
	}, `SELECT x.game, p.id, p.name FROM seats x JOIN players p ON p.id = x.player WHERE x.game IN (`+which+`)`, args...)
}

// Owned is something that belongs to a player, whose name comes with it.
type Owned struct {
	ID, Player, Name string
	Data             []byte
	Updated          time.Time
}

// LastEvents gives f the drafts that something happened in last, of everybody or
// of one player. They come one at a time because they are large.
func (s *Store) LastEvents(player string, limit int, f func(Owned)) error {
	return s.owned("events", player, limit, f)
}

// LastBrews does the same for constructed decks.
func (s *Store) LastBrews(player string, limit int, f func(Owned)) error {
	return s.owned("brews", player, limit, f)
}

func (s *Store) owned(table, player string, limit int, f func(Owned)) error {
	where, args := "", []any{limit}
	if player != "" {
		where, args = ` WHERE x.player = ?`, []any{player, limit}
	}
	return s.each(func(scan func(...any) error) error {
		var o Owned
		if err := scan(&o.ID, &o.Player, &o.Name, &o.Data, &o.Updated); err != nil {
			return err
		}
		f(o)
		return nil
	}, `SELECT x.id, x.player, p.name, x.data, x.updated FROM `+table+` x JOIN players p ON p.id = x.player`+where+` ORDER BY x.updated DESC LIMIT ?`, args...)
}

// Activity gives f what every game was played for and when it last changed.
func (s *Store) Activity(f func(meta []byte, updated time.Time)) error {
	return s.each(func(scan func(...any) error) error {
		var meta []byte
		var at time.Time
		if err := scan(&meta, &at); err != nil {
			return err
		}
		f(meta, at)
		return nil
	}, `SELECT meta, updated FROM games`)
}
