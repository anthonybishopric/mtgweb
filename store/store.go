// Package store keeps players and what they play in a database: Postgres where
// the server is hosted, a SQLite file everywhere else.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
	pg bool
}

var ErrNotFound = errors.New("not found")

// Open connects to a database: a postgres:// URL, or the path of a SQLite file.
func Open(where string) (*Store, error) {
	s := &Store{pg: strings.HasPrefix(where, "postgres://") || strings.HasPrefix(where, "postgresql://")}
	var err error
	if s.pg {
		if s.db, err = sql.Open("pgx", where); err != nil {
			return nil, err
		}
		s.db.SetMaxOpenConns(10) // small hosted databases allow few connections
		s.db.SetMaxIdleConns(4)
		s.db.SetConnMaxIdleTime(5 * time.Minute)
	} else {
		if s.db, err = sql.Open("sqlite", where+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"); err != nil {
			return nil, err
		}
		s.db.SetMaxOpenConns(1) // SQLite has one writer; queueing here beats retrying
	}
	if err := s.migrate(); err != nil {
		s.db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// q turns ? placeholders into the $1, $2 that Postgres wants.
func (s *Store) q(query string) string {
	if !s.pg {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			b.WriteString("$" + strconv.Itoa(n))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Store) exec(query string, args ...any) error {
	_, err := s.db.Exec(s.q(query), args...)
	return err
}

// tx runs f in a transaction.
func (s *Store) tx(f func(exec func(query string, args ...any) error, row func(query string, args ...any) *sql.Row) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	err = f(func(query string, args ...any) error {
		_, err := tx.Exec(s.q(query), args...)
		return err
	}, func(query string, args ...any) *sql.Row { return tx.QueryRow(s.q(query), args...) })
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) migrate() error {
	ctx, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	c, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if s.pg {
		// Two servers may start at once, as in a rolling deploy.
		if _, err := c.ExecContext(ctx, `SELECT pg_advisory_lock(7277)`); err != nil {
			return err
		}
		defer c.ExecContext(context.Background(), `SELECT pg_advisory_unlock(7277)`)
	} else {
		// A migration may rebuild a table that others refer to.
		if _, err := c.ExecContext(ctx, `PRAGMA foreign_keys = 0`); err != nil {
			return err
		}
		defer c.ExecContext(context.Background(), `PRAGMA foreign_keys = 1`)
	}
	if _, err := c.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	var at int
	if err := c.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM migrations`).Scan(&at); err != nil {
		return err
	}
	old := 0
	if !s.pg {
		if err := c.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('players') WHERE name = 'token'`).Scan(&old); err != nil {
			return err
		}
	}
	for ; at < len(migrations); at++ {
		tx, err := c.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		text := migrations[at]
		if s.pg {
			text = strings.ReplaceAll(strings.ReplaceAll(text, " BLOB", " BYTEA"), " TIMESTAMP", " TIMESTAMPTZ")
		}
		steps := strings.Split(text, ";\n")
		if at == 0 && old > 0 {
			steps = append(steps, legacy...)
		}
		for _, x := range steps {
			if x = strings.TrimSpace(x); x == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, x); err != nil {
				tx.Rollback()
				return fmt.Errorf("migration %d: %w", at+1, err)
			}
		}
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO migrations (version) VALUES (?)`), at+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- players

type Player struct {
	ID, Name  string
	Email     string // from the identity they signed up with, empty for guests
	Adventure []byte
	Avatar    string // such as dragon-1e2050-2864d2-facd50, or empty
	Speed     string // of the animations in games: slow, or empty for normal
}

// Guest reports whether the player has no way to sign in on another device.
func (p *Player) Guest() bool { return p.Email == "" }

func (s *Store) AddPlayer(id, name, avatar string) error {
	return s.exec(`INSERT INTO players (id, name, avatar) VALUES (?, ?, ?)`, id, name, avatar)
}

const playerColumns = `p.id, p.name, COALESCE((SELECT MAX(i.email) FROM identities i WHERE i.player = p.id), ''), p.adventure, p.avatar, p.speed`

func scanPlayer(r *sql.Row) (*Player, error) {
	p := &Player{}
	err := r.Scan(&p.ID, &p.Name, &p.Email, &p.Adventure, &p.Avatar, &p.Speed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) Player(id string) (*Player, error) {
	return scanPlayer(s.db.QueryRow(s.q(`SELECT `+playerColumns+` FROM players p WHERE p.id = ?`), id))
}

func (s *Store) Rename(player, name string) error {
	return s.exec(`UPDATE players SET name = ? WHERE id = ?`, name, player)
}

func (s *Store) SetAvatar(player, avatar string) error {
	return s.exec(`UPDATE players SET avatar = ? WHERE id = ?`, avatar, player)
}

func (s *Store) SetSpeed(player, speed string) error {
	return s.exec(`UPDATE players SET speed = ? WHERE id = ?`, speed, player)
}

func (s *Store) SaveAdventure(player string, b []byte) error {
	return s.exec(`UPDATE players SET adventure = ? WHERE id = ?`, b, player)
}

// shelve puts the adventure that a player is in, if any, on the shelf.
func shelve(exec func(string, ...any) error, id, player string) error {
	if err := exec(`INSERT INTO shelf (id, player, adventure, data, world, extra) SELECT CAST(? AS TEXT), p.id, p.adventure, b.data, b.world, b.extra FROM players p LEFT JOIN brought b ON b.player = p.id WHERE p.id = ? AND p.adventure IS NOT NULL`, id, player); err != nil {
		return err
	}
	return exec(`DELETE FROM brought WHERE player = ?`, player)
}

// Begin gives a player a new adventure. The one they are in goes on the shelf with the given id.
func (s *Store) Begin(player, shelf string, adventure []byte) error {
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		if err := shelve(exec, shelf, player); err != nil {
			return err
		}
		return exec(`UPDATE players SET adventure = ? WHERE id = ?`, adventure, player)
	})
}

// Bring is Begin with an adventure from Forge, and keeps what it was made of.
func (s *Store) Bring(player, shelf string, adventure, from, world, extra []byte) error {
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		if err := shelve(exec, shelf, player); err != nil {
			return err
		}
		if err := exec(`INSERT INTO brought (player, data, world, extra) VALUES (?, ?, ?, ?)`, player, from, world, extra); err != nil {
			return err
		}
		return exec(`UPDATE players SET adventure = ? WHERE id = ?`, adventure, player)
	})
}

// Shelved is an adventure that a player is not in at the moment.
type Shelved struct {
	ID        string
	Adventure []byte
}

// Shelf lists them.
func (s *Store) Shelf(player string) (out []Shelved, err error) {
	rows, err := s.db.Query(s.q(`SELECT id, adventure FROM shelf WHERE player = ? ORDER BY id`), player)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x Shelved
		if err := rows.Scan(&x.ID, &x.Adventure); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Take has a player go on with an adventure from the shelf. The one they are in takes its place, as shelf.
func (s *Store) Take(player, id, shelf string) error {
	return s.tx(func(exec func(string, ...any) error, row func(string, ...any) *sql.Row) error {
		var adventure, data, world, extra []byte
		err := row(`SELECT adventure, data, world, extra FROM shelf WHERE id = ? AND player = ?`, id, player).Scan(&adventure, &data, &world, &extra)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err == nil {
			err = shelve(exec, shelf, player)
		}
		if err == nil && data != nil {
			err = exec(`INSERT INTO brought (player, data, world, extra) VALUES (?, ?, ?, ?)`, player, data, world, extra)
		}
		if err == nil {
			err = exec(`UPDATE players SET adventure = ? WHERE id = ?`, adventure, player)
		}
		if err == nil {
			err = exec(`DELETE FROM shelf WHERE id = ?`, id)
		}
		return err
	})
}

// SaveShelved changes an adventure on the shelf.
func (s *Store) SaveShelved(player, id string, b []byte) error {
	return s.exec(`UPDATE shelf SET adventure = ? WHERE id = ? AND player = ?`, b, id, player)
}

// DropShelved deletes one. realm is the shared world that it is in, if any.
func (s *Store) DropShelved(player, id, realm string) error {
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		err := exec(`DELETE FROM shelf WHERE id = ? AND player = ?`, id, player)
		if err == nil && realm != "" {
			if err = exec(`DELETE FROM dwellers WHERE realm = ? AND player = ?`, realm, player); err == nil {
				err = exec(`DELETE FROM realms WHERE code = ? AND NOT EXISTS (SELECT 1 FROM dwellers WHERE realm = ?)`, realm, realm)
			}
		}
		return err
	})
}

// ShelvedLand is Land for an adventure on the shelf.
func (s *Store) ShelvedLand(player, id string) (b []byte, err error) {
	err = s.db.QueryRow(s.q(`SELECT world FROM shelf WHERE id = ? AND player = ?`), id, player).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) || err == nil && b == nil {
		err = ErrNotFound
	}
	return
}

// Land is the world that a player has brought from Forge.
func (s *Store) Land(player string) (b []byte, err error) {
	err = s.db.QueryRow(s.q(`SELECT world FROM brought WHERE player = ?`), player).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) || err == nil && b == nil {
		err = ErrNotFound
	}
	return
}

// Brought is what a player has brought from Forge, as it was.
func (s *Store) Brought(player string) (b []byte, err error) {
	err = s.db.QueryRow(s.q(`SELECT data FROM brought WHERE player = ?`), player).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// ---- signing in

// SessionLife is how long a browser stays signed in without coming back.
const SessionLife = 180 * 24 * time.Hour

// AddSession signs a browser in. Only the hash of its cookie is kept, so the
// database alone lets nobody in.
func (s *Store) AddSession(tokenHash, player string) error {
	return s.exec(`INSERT INTO sessions (token, player, seen) VALUES (?, ?, ?)`, tokenHash, player, time.Now().UTC())
}

func (s *Store) PlayerByToken(hash string) (*Player, error) {
	return scanPlayer(s.db.QueryRow(s.q(`SELECT `+playerColumns+` FROM sessions x JOIN players p ON p.id = x.player WHERE x.token = ? AND x.seen > ?`),
		hash, time.Now().UTC().Add(-SessionLife)))
}

// Seen notes that a session is in use, at most every few minutes.
func (s *Store) Seen(hash string) error {
	now := time.Now().UTC()
	return s.exec(`UPDATE sessions SET seen = ? WHERE token = ? AND seen < ?`, now, hash, now.Add(-3*time.Minute))
}

func (s *Store) EndSession(hash string) error {
	return s.exec(`DELETE FROM sessions WHERE token = ?`, hash)
}

// Forget removes sessions that have run out.
func (s *Store) Forget() error {
	return s.exec(`DELETE FROM sessions WHERE seen < ?`, time.Now().UTC().Add(-SessionLife))
}

// Identity is who somebody is according to a sign-in service.
type Identity struct{ Issuer, Subject, Email string }

// SignIn finds the player an identity belongs to. If it is new, it is given to
// guest, so that a guest keeps what they have when they sign up; without a guest,
// a new player is made with the given id, name and avatar.
func (s *Store) SignIn(who Identity, guest, id, name, avatar string) (player string, created bool, err error) {
	err = s.tx(func(exec func(string, ...any) error, row func(string, ...any) *sql.Row) error {
		find := func() error {
			return row(`SELECT player FROM identities WHERE issuer = ? AND subject = ?`, who.Issuer, who.Subject).Scan(&player)
		}
		if err := find(); err == nil {
			return exec(`UPDATE identities SET email = ? WHERE issuer = ? AND subject = ?`, who.Email, who.Issuer, who.Subject)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var taken int
		if guest != "" {
			if err := row(`SELECT COUNT(*) FROM identities WHERE player = ?`, guest).Scan(&taken); err != nil {
				return err
			}
		}
		if player = guest; guest == "" || taken > 0 {
			player, created = id, true
			if err := exec(`INSERT INTO players (id, name, avatar) VALUES (?, ?, ?)`, id, name, avatar); err != nil {
				return err
			}
		}
		return exec(`INSERT INTO identities (issuer, subject, player, email) VALUES (?, ?, ?, ?)`, who.Issuer, who.Subject, player, who.Email)
	})
	return
}

// ---- games

// AddGame begins a game. Its log may be nil.
func (s *Store) AddGame(id string, meta, state, log []byte, players []string) error {
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		if err := exec(`INSERT INTO games (id, meta, state, log) VALUES (?, ?, ?, ?)`, id, meta, state, log); err != nil {
			return err
		}
		for _, p := range players {
			if err := exec(`INSERT INTO seats (game, player) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// ErrStale means that somebody else has saved the game since it was read.
var ErrStale = errors.New("the game has moved on")

// SaveGame replaces revision rev of a game, making it rev+1. While one server
// takes over from another, both may hold the same game; only one can win.
func (s *Store) SaveGame(id string, rev int, state, log []byte, over bool) error {
	n := 0
	if over {
		n = 1
	}
	// Somebody waits for this, so a database that does not answer is an error.
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE games SET state = ?, log = ?, over = ?, rev = rev + 1, updated = CURRENT_TIMESTAMP WHERE id = ? AND rev = ?`), state, log, n, id, rev)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrStale
	}
	return nil
}

// EndGame closes a game that cannot be played on.
func (s *Store) EndGame(id string) error {
	return s.exec(`UPDATE games SET over = 1 WHERE id = ?`, id)
}

func (s *Store) Game(id string) (meta, state, log []byte, rev int, err error) {
	err = s.db.QueryRow(s.q(`SELECT meta, state, log, rev FROM games WHERE id = ?`), id).Scan(&meta, &state, &log, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// GameOver reports whether a game is over, or gone.
func (s *Store) GameOver(id string) (bool, error) {
	over := 0
	err := s.db.QueryRow(s.q(`SELECT over FROM games WHERE id = ?`), id).Scan(&over)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return over != 0, err
}

// OpenGames lists a player's unfinished games, the latest first.
func (s *Store) OpenGames(player string) (ids []string, err error) {
	rows, err := s.db.Query(s.q(`SELECT g.id FROM games g JOIN seats s ON s.game = g.id WHERE s.player = ? AND g.over = 0 ORDER BY g.updated DESC LIMIT 20`), player)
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

// OpenGame is an unfinished game as it was saved.
type OpenGame struct {
	ID          string
	Meta, State []byte
	Updated     time.Time
	Kept        bool // by the player, for good
}

// LastGames is OpenGames with the games themselves.
func (s *Store) LastGames(player string, limit int) (out []OpenGame, err error) {
	rows, err := s.db.Query(s.q(`SELECT g.id, g.meta, g.state, g.updated FROM games g JOIN seats s ON s.game = g.id WHERE s.player = ? AND g.over = 0 ORDER BY g.updated DESC LIMIT ?`), player, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g OpenGame
		if err := rows.Scan(&g.ID, &g.Meta, &g.State, &g.Updated); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// PastGames lists a player's finished games that have a log, the latest first, without their state.
func (s *Store) PastGames(player string) (out []OpenGame, err error) {
	rows, err := s.db.Query(s.q(`SELECT g.id, g.meta, g.updated, s.kept FROM games g JOIN seats s ON s.game = g.id WHERE s.player = ? AND g.over = 1 AND g.log IS NOT NULL ORDER BY g.updated DESC`), player)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g OpenGame
		kept := 0
		if err := rows.Scan(&g.ID, &g.Meta, &g.Updated, &kept); err != nil {
			return nil, err
		}
		g.Kept = kept != 0
		out = append(out, g)
	}
	return out, rows.Err()
}

// Keep has a finished game stay for good, or no longer. It stays while any of its players wants it to.
func (s *Store) Keep(game, player string, on bool) error {
	n := 0
	if on {
		n = 1
	}
	res, err := s.db.Exec(s.q(`UPDATE seats SET kept = ? WHERE game = ? AND player = ? AND game IN (SELECT id FROM games WHERE over = 1)`), n, game, player)
	if err != nil {
		return err
	}
	if k, err := res.RowsAffected(); err == nil && k == 0 {
		return ErrNotFound
	}
	return nil
}

// Kept tells whether a player keeps a game.
func (s *Store) Kept(game, player string) (bool, error) {
	n := 0
	err := s.db.QueryRow(s.q(`SELECT kept FROM seats WHERE game = ? AND player = ?`), game, player).Scan(&n)
	return n != 0, err
}

// IdleGames lists the unfinished games that nobody has played on for a while, without their state.
func (s *Store) IdleGames(idle time.Duration) (out []OpenGame, err error) {
	rows, err := s.db.Query(s.q(`SELECT id, meta, updated FROM games WHERE over = 0 AND updated < ?`), time.Now().UTC().Add(-idle))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g OpenGame
		if err := rows.Scan(&g.ID, &g.Meta, &g.Updated); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// DropGame deletes an unfinished game.
func (s *Store) DropGame(id string) error {
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		for _, t := range []string{"seats", "shares"} {
			if err := exec(`DELETE FROM `+t+` WHERE game IN (SELECT id FROM games WHERE id = ? AND over = 0)`, id); err != nil {
				return err
			}
		}
		return exec(`DELETE FROM games WHERE id = ? AND over = 0`, id)
	})
}

// Prune deletes the games that nobody has touched for a while: finished ones that
// nobody keeps after one time, and unfinished ones after another.
func (s *Store) Prune(over, open time.Duration) error {
	const which = `(over = 1 AND updated < ? AND NOT EXISTS (SELECT 1 FROM seats k WHERE k.game = games.id AND k.kept = 1) OR over = 0 AND updated < ?)`
	now := time.Now().UTC()
	a, b := now.Add(-over), now.Add(-open)
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		for _, t := range []string{"seats", "shares"} {
			if err := exec(`DELETE FROM `+t+` WHERE game IN (SELECT id FROM games WHERE `+which+`)`, a, b); err != nil {
				return err
			}
		}
		return exec(`DELETE FROM games WHERE `+which, a, b)
	})
}

// Share makes a link with which others can watch a game from a seat.
func (s *Store) Share(code, game string, seat int) error {
	return s.exec(`INSERT INTO shares (code, game, seat) VALUES (?, ?, ?)`, code, game, seat)
}

// Unshare takes it back.
func (s *Store) Unshare(game string, seat int) error {
	return s.exec(`DELETE FROM shares WHERE game = ? AND seat = ?`, game, seat)
}

// Shared finds what a link shows.
func (s *Store) Shared(code string) (game string, seat int, err error) {
	err = s.db.QueryRow(s.q(`SELECT game, seat FROM shares WHERE code = ?`), code).Scan(&game, &seat)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// Shares lists the codes of a game's links by seat, empty where there is none.
func (s *Store) Shares(game string, seats int) ([]string, error) {
	out := make([]string, seats)
	rows, err := s.db.Query(s.q(`SELECT code, seat FROM shares WHERE game = ?`), game)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var seat int
		if err := rows.Scan(&code, &seat); err != nil {
			return nil, err
		}
		if seat >= 0 && seat < seats {
			out[seat] = code
		}
	}
	return out, rows.Err()
}

// ---- events: drafts and the matches that follow

type Event struct {
	ID, Player string
	Data       []byte
	Over       bool
	Updated    time.Time
}

func (s *Store) AddEvent(id, player string, data []byte) error {
	return s.exec(`INSERT INTO events (id, player, data) VALUES (?, ?, ?)`, id, player, data)
}

func (s *Store) SaveEvent(id string, data []byte, over bool) error {
	n := 0
	if over {
		n = 1
	}
	return s.exec(`UPDATE events SET data = ?, over = ?, updated = CURRENT_TIMESTAMP WHERE id = ?`, data, n, id)
}

func (s *Store) Event(id string) (*Event, error) {
	e := &Event{ID: id}
	n := 0
	err := s.db.QueryRow(s.q(`SELECT player, data, over, updated FROM events WHERE id = ?`), id).Scan(&e.Player, &e.Data, &n, &e.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	e.Over = n != 0
	return e, err
}

// Events lists a player's events, those that go on before the others and the latest first.
func (s *Store) Events(player string, limit int) ([]Event, error) {
	return s.events(`player = ? ORDER BY over, updated DESC LIMIT ?`, player, limit)
}

// Ended lists the events of a player that are over, the latest first.
func (s *Store) Ended(player string, limit int) ([]Event, error) {
	return s.events(`player = ? AND over = 1 ORDER BY updated DESC LIMIT ?`, player, limit)
}

func (s *Store) events(which string, args ...any) (out []Event, err error) {
	rows, err := s.db.Query(s.q(`SELECT id, player, data, over, updated FROM events WHERE `+which), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		n := 0
		if err := rows.Scan(&e.ID, &e.Player, &e.Data, &n, &e.Updated); err != nil {
			return nil, err
		}
		e.Over = n != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- pods: drafts of several people

// AddPod keeps a pod and the event that each person has of it, by id and player.
func (s *Store) AddPod(id string, data []byte, events []Event) error {
	return s.tx(func(exec func(string, ...any) error, _ func(string, ...any) *sql.Row) error {
		for _, e := range events {
			if err := exec(`INSERT INTO events (id, player, data) VALUES (?, ?, ?)`, e.ID, e.Player, e.Data); err != nil {
				return err
			}
		}
		return exec(`INSERT INTO pods (id, data) VALUES (?, ?)`, id, data)
	})
}

// SavePod replaces revision rev of a pod, making it rev+1, as SaveGame does.
func (s *Store) SavePod(id string, rev int, data []byte) error {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE pods SET data = ?, rev = rev + 1, updated = CURRENT_TIMESTAMP WHERE id = ? AND rev = ?`), data, id, rev)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrStale
	}
	return nil
}

func (s *Store) Pod(id string) (data []byte, rev int, err error) {
	err = s.db.QueryRow(s.q(`SELECT data, rev FROM pods WHERE id = ?`), id).Scan(&data, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// ---- lobbies, where people meet

type Lobby struct {
	Code string
	Data []byte
	Rev  int
}

func (s *Store) AddLobby(code string, data []byte) error {
	return s.exec(`INSERT INTO lobbies (code, data) VALUES (?, ?)`, code, data)
}

// SaveLobby replaces revision rev of a lobby, making it rev+1, as SaveGame does.
func (s *Store) SaveLobby(code string, rev int, data []byte) error {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE lobbies SET data = ?, rev = rev + 1, updated = CURRENT_TIMESTAMP WHERE code = ? AND rev = ?`), data, code, rev)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrStale
	}
	return nil
}

func (s *Store) DropLobby(code string) error {
	return s.exec(`DELETE FROM lobbies WHERE code = ?`, code)
}

func (s *Store) Lobby(code string) (*Lobby, error) {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	l := &Lobby{Code: code}
	err := s.db.QueryRowContext(ctx, s.q(`SELECT data, rev FROM lobbies WHERE code = ?`), code).Scan(&l.Data, &l.Rev)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return l, err
}

// Lobbies lists all of them, which are never many.
func (s *Store) Lobbies() (out []Lobby, err error) {
	rows, err := s.db.Query(`SELECT code, data, rev FROM lobbies ORDER BY updated DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Lobby
		if err := rows.Scan(&l.Code, &l.Data, &l.Rev); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---- brews: constructed decks

type Brew struct {
	ID, Player string
	Data       []byte
	Updated    time.Time
}

func (s *Store) AddBrew(id, player string, data []byte) error {
	return s.exec(`INSERT INTO brews (id, player, data) VALUES (?, ?, ?)`, id, player, data)
}

func (s *Store) SaveBrew(id string, data []byte) error {
	return s.exec(`UPDATE brews SET data = ?, updated = CURRENT_TIMESTAMP WHERE id = ?`, data, id)
}

func (s *Store) DropBrew(id string) error { return s.exec(`DELETE FROM brews WHERE id = ?`, id) }

func (s *Store) Brew(id string) (*Brew, error) {
	b := &Brew{ID: id}
	err := s.db.QueryRow(s.q(`SELECT player, data, updated FROM brews WHERE id = ?`), id).Scan(&b.Player, &b.Data, &b.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// Brews lists a player's constructed decks, the latest first.
func (s *Store) Brews(player string) (out []Brew, err error) {
	rows, err := s.db.Query(s.q(`SELECT id, player, data, updated FROM brews WHERE player = ? ORDER BY updated DESC`), player)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b Brew
		if err := rows.Scan(&b.ID, &b.Player, &b.Data, &b.Updated); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
