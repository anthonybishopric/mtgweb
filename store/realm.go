package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ---- worlds that several players share

// MaxDwellers is how many can be in one.
const MaxDwellers = 16

var (
	ErrFull  = errors.New("the world is full")
	ErrTwice = errors.New("the player is in this world already")
)

// Dwell is Bring for a world that is shared, which is made if it is new.
func (s *Store) Dwell(player, shelf string, adventure, from, world []byte, realm string, seed uint64, fresh bool, hero string) error {
	return s.tx(func(exec func(string, ...any) error, row func(string, ...any) *sql.Row) error {
		if fresh {
			if err := exec(`INSERT INTO realms (code, seed, world, common) VALUES (?, ?, ?, ?)`, realm, int64(seed), world, []byte("{}")); err != nil {
				return err
			}
		} else {
			// Changing the row keeps it locked, so that two cannot take the last place.
			if err := exec(`UPDATE realms SET rev = rev WHERE code = ?`, realm); err != nil {
				return err
			}
			var there int
			if err := row(`SELECT COUNT(*) FROM realms WHERE code = ?`, realm).Scan(&there); err != nil {
				return err
			} else if there == 0 {
				return ErrNotFound
			}
		}
		var mine, all, last int
		if err := row(`SELECT COUNT(*) FROM dwellers WHERE realm = ? AND player = ?`, realm, player).Scan(&mine); err != nil {
			return err
		}
		if err := row(`SELECT COUNT(*), COALESCE(MAX(n), 0) FROM dwellers WHERE realm = ?`, realm).Scan(&all, &last); err != nil {
			return err
		}
		if mine > 0 {
			return ErrTwice
		} else if all >= MaxDwellers {
			return ErrFull
		}
		if err := exec(`INSERT INTO dwellers (realm, player, n, hero) VALUES (?, ?, ?, ?)`, realm, player, last+1, hero); err != nil {
			return err
		}
		if err := shelve(exec, shelf, player); err != nil {
			return err
		}
		if err := exec(`INSERT INTO brought (player, data, world) VALUES (?, ?, ?)`, player, from, world); err != nil {
			return err
		}
		return exec(`UPDATE players SET adventure = ? WHERE id = ?`, adventure, player)
	})
}

// RealmLand is the land of a shared world, with its seed.
func (s *Store) RealmLand(code string) (b []byte, seed uint64, err error) {
	var n int64
	err = s.db.QueryRow(s.q(`SELECT world, seed FROM realms WHERE code = ?`), code).Scan(&b, &n)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return b, uint64(n), err
}

// Common is what the players of a world have in common, with its revision.
func (s *Store) Common(code string) (b []byte, rev int, err error) {
	err = s.db.QueryRow(s.q(`SELECT common, rev FROM realms WHERE code = ?`), code).Scan(&b, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// SaveCommon replaces revision rev of it, as SaveGame does.
func (s *Store) SaveCommon(code string, rev int, b []byte) error {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE realms SET common = ?, rev = rev + 1 WHERE code = ? AND rev = ?`), b, code, rev)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrStale
	}
	return nil
}

// Dweller is a player in a shared world.
type Dweller struct {
	Player, Name, Avatar, Hero string
	N, X, Y, Place             int
	Seen                       time.Time
}

// Dwellers lists them, those who came first first.
func (s *Store) Dwellers(code string) (out []Dweller, err error) {
	rows, err := s.db.Query(s.q(`SELECT d.player, p.name, p.avatar, d.hero, d.n, d.x, d.y, d.place, d.seen FROM dwellers d JOIN players p ON p.id = d.player WHERE d.realm = ? ORDER BY d.n`), code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x Dweller
		var seen int64
		if err := rows.Scan(&x.Player, &x.Name, &x.Avatar, &x.Hero, &x.N, &x.X, &x.Y, &x.Place, &seen); err != nil {
			return nil, err
		}
		if seen > 0 {
			x.Seen = time.Unix(seen, 0).UTC()
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Stand notes where somebody is in a shared world.
func (s *Store) Stand(code, player string, x, y, place int, now time.Time) error {
	return s.exec(`UPDATE dwellers SET x = ?, y = ?, place = ?, seen = ? WHERE realm = ? AND player = ?`, x, y, place, now.Unix(), code, player)
}
