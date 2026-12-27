// Package store keeps players and games in SQLite.
package store

import (
	"database/sql"
	"errors"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

var ErrNotFound = errors.New("not found")

const schema = `
CREATE TABLE IF NOT EXISTS players (
	id        TEXT PRIMARY KEY,
	token     TEXT NOT NULL UNIQUE, -- SHA-256 of the session cookie
	name      TEXT NOT NULL,
	adventure BLOB,
	created   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS games (
	id      TEXT PRIMARY KEY,
	meta    BLOB NOT NULL, -- seats and purpose
	state   BLOB NOT NULL, -- engine.Saved
	over    INTEGER NOT NULL DEFAULT 0,
	updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS seats (
	game   TEXT NOT NULL REFERENCES games(id),
	player TEXT NOT NULL REFERENCES players(id),
	PRIMARY KEY (game, player)
);
CREATE INDEX IF NOT EXISTS seats_player ON seats(player);`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite has one writer; queueing here beats retrying
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

type Player struct {
	ID, Name  string
	Adventure []byte
}

func (s *Store) AddPlayer(id, tokenHash, name string) error {
	_, err := s.db.Exec(`INSERT INTO players (id, token, name) VALUES (?, ?, ?)`, id, tokenHash, name)
	return err
}

func (s *Store) player(where, arg string) (*Player, error) {
	p := &Player{}
	err := s.db.QueryRow(`SELECT id, name, adventure FROM players WHERE `+where+` = ?`, arg).Scan(&p.ID, &p.Name, &p.Adventure)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) PlayerByToken(hash string) (*Player, error) { return s.player("token", hash) }
func (s *Store) Player(id string) (*Player, error)          { return s.player("id", id) }

func (s *Store) SaveAdventure(player string, b []byte) error {
	_, err := s.db.Exec(`UPDATE players SET adventure = ? WHERE id = ?`, b, player)
	return err
}

func (s *Store) AddGame(id string, meta, state []byte, players []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO games (id, meta, state) VALUES (?, ?, ?)`, id, meta, state); err != nil {
		return err
	}
	for _, p := range players {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO seats (game, player) VALUES (?, ?)`, id, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) SaveGame(id string, state []byte, over bool) error {
	_, err := s.db.Exec(`UPDATE games SET state = ?, over = ?, updated = CURRENT_TIMESTAMP WHERE id = ?`, state, over, id)
	return err
}

func (s *Store) Game(id string) (meta, state []byte, err error) {
	err = s.db.QueryRow(`SELECT meta, state FROM games WHERE id = ?`, id).Scan(&meta, &state)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// OpenGames lists a player's unfinished games, the latest first.
func (s *Store) OpenGames(player string) (ids []string, err error) {
	rows, err := s.db.Query(`SELECT g.id FROM games g JOIN seats s ON s.game = g.id WHERE s.player = ? AND g.over = 0 ORDER BY g.updated DESC LIMIT 20`, player)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
