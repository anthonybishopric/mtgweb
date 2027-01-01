package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// each runs a test on SQLite, and on Postgres too if TEST_DATABASE_URL names a
// database whose public schema may be wiped.
func each(t *testing.T, f func(t *testing.T, where string)) {
	t.Run("sqlite", func(t *testing.T) { f(t, filepath.Join(t.TempDir(), "test.db")) })
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL is not set")
		}
		db, err := sql.Open("pgx", url)
		if err == nil {
			_, err = db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
			db.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		f(t, url)
	})
}

func open(t *testing.T, where string) *Store {
	t.Helper()
	s, err := Open(where)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestStore(t *testing.T) {
	each(t, func(t *testing.T, where string) {
		s := open(t, where)
		ok(t, s.AddPlayer("a", "Ann", ""))
		ok(t, s.AddPlayer("b", "Bob", ""))
		ok(t, s.AddSession("hash", "a"))
		p, err := s.PlayerByToken("hash")
		ok(t, err)
		if p.ID != "a" || p.Name != "Ann" || !p.Guest() || p.Adventure != nil {
			t.Errorf("got %+v", p)
		}
		ok(t, s.Seen("hash"))
		if _, err := s.PlayerByToken("other"); !errors.Is(err, ErrNotFound) {
			t.Errorf("a wrong cookie gave %v", err)
		}
		if _, err := s.Brought("a"); err != ErrNotFound {
			t.Errorf("before anything was brought: %v", err)
		}
		ok(t, s.Bring("a", "s1", []byte("x"), []byte("old"), nil, nil))
		ok(t, s.Bring("a", "s2", []byte("y"), []byte{9, 0, 255}, []byte("land"), nil))
		if b, err := s.Land("a"); err != nil || string(b) != "land" {
			t.Errorf("land %q, %v", b, err)
		}
		if b, err := s.Brought("a"); err != nil || string(b) != "\x09\x00\xff" {
			t.Errorf("brought %v, %v", b, err)
		}
		// x is on the shelf now; y goes there and comes back with its world.
		ok(t, s.Begin("a", "s3", []byte("z")))
		if _, err := s.Land("a"); err != ErrNotFound {
			t.Errorf("a new adventure has the world of another: %v", err)
		}
		if b, err := s.ShelvedLand("a", "s3"); err != nil || string(b) != "land" {
			t.Errorf("land on the shelf %q, %v", b, err)
		}
		if err := s.Take("b", "s3", "s4"); err != ErrNotFound {
			t.Errorf("somebody else took it: %v", err)
		}
		ok(t, s.SaveShelved("a", "s3", []byte("yy")))
		ok(t, s.Take("a", "s3", "s4"))
		if p, err := s.Player("a"); err != nil || string(p.Adventure) != "yy" {
			t.Errorf("took %q, %v", p.Adventure, err)
		}
		if b, err := s.Land("a"); err != nil || string(b) != "land" {
			t.Errorf("land after that %q, %v", b, err)
		}
		if l, err := s.Shelf("a"); err != nil || len(l) != 2 || string(l[0].Adventure) != "x" || string(l[1].Adventure) != "z" {
			t.Errorf("the shelf has %v, %v", l, err)
		}
		ok(t, s.DropShelved("b", "s2", ""))
		ok(t, s.DropShelved("a", "s4", ""))
		if l, err := s.Shelf("a"); err != nil || len(l) != 1 || l[0].ID != "s2" {
			t.Errorf("the shelf has %v, %v", l, err)
		}
		ok(t, s.SaveAdventure("a", []byte{0, 1, 255}))
		ok(t, s.AddGame("g", []byte("meta"), []byte("one"), nil, []string{"a", "a"}))
		ok(t, s.AddGame("h", []byte("meta"), []byte("one"), nil, []string{"a", "b"}))
		ok(t, s.SaveGame("g", 0, []byte{0, 200}, []byte("log"), false))
		if err := s.SaveGame("g", 0, []byte("late"), []byte("log"), false); err != ErrStale {
			t.Errorf("a stale save gave %v", err)
		}
		ok(t, s.SaveGame("h", 0, []byte("two"), []byte("log"), true))
		s.Close()

		s = open(t, where) // everything is still there
		p, err = s.Player("a")
		ok(t, err)
		if string(p.Adventure) != "\x00\x01\xff" {
			t.Errorf("the adventure is %v", p.Adventure)
		}
		_, state, tape, rev, err := s.Game("g")
		ok(t, err)
		if string(state) != "\x00\xc8" || string(tape) != "log" || rev != 1 {
			t.Errorf("the state is %v", state)
		}
		if last, err := s.LastGames("a", 5); err != nil || len(last) == 0 || len(last[0].State) == 0 || last[0].Updated.IsZero() {
			t.Errorf("last games: %+v %v", last, err)
		}
		games, err := s.OpenGames("a")
		ok(t, err)
		if len(games) != 1 || games[0] != "g" {
			t.Errorf("open games are %v", games)
		}
		if l, err := s.PastGames("b"); err != nil || len(l) != 1 || l[0].ID != "h" || len(l[0].Meta) == 0 {
			t.Errorf("past games: %+v %v", l, err)
		}
		if l, err := s.PastGames("a"); err != nil || len(l) != 1 {
			t.Errorf("past games: %+v %v", l, err)
		}
		if err := s.Keep("g", "a", true); !errors.Is(err, ErrNotFound) {
			t.Errorf("a game that goes on can be kept: %v", err)
		}
		if err := s.Keep("h", "nobody", true); !errors.Is(err, ErrNotFound) {
			t.Errorf("anybody can keep a game: %v", err)
		}
		ok(t, s.Keep("h", "b", true))
		ok(t, s.Keep("h", "a", false)) // what one player wants is not undone by another
		ok(t, s.Prune(-time.Hour, time.Hour))
		if l, err := s.PastGames("b"); err != nil || len(l) != 1 || !l[0].Kept {
			t.Errorf("a game that somebody keeps: %+v %v", l, err)
		}
		if l, err := s.PastGames("a"); err != nil || len(l) != 1 || l[0].Kept {
			t.Errorf("the same for the other: %+v %v", l, err)
		}
		ok(t, s.Keep("h", "b", false))
		ok(t, s.Prune(-time.Hour, time.Hour))
		if _, _, _, _, err := s.Game("h"); !errors.Is(err, ErrNotFound) {
			t.Errorf("a finished game was kept: %v", err)
		}
		if _, _, _, _, err := s.Game("g"); err != nil {
			t.Errorf("an open game was lost: %v", err)
		}
		if l, err := s.IdleGames(time.Hour); err != nil || len(l) != 0 {
			t.Errorf("idle for an hour are %v %v", l, err)
		}
		if l, err := s.IdleGames(-time.Hour); err != nil || len(l) != 1 || l[0].ID != "g" || len(l[0].Meta) == 0 {
			t.Errorf("idle are %v %v", l, err)
		}
		ok(t, s.AddGame("x", []byte("{}"), []byte("x"), nil, []string{"a"}))
		ok(t, s.Share("code", "x", 1))
		if g, seat, err := s.Shared("code"); err != nil || g != "x" || seat != 1 {
			t.Errorf("the link shows seat %d of %q: %v", seat, g, err)
		}
		if l, err := s.Shares("x", 2); err != nil || len(l) != 2 || l[0] != "" || l[1] != "code" {
			t.Errorf("the links are %q: %v", l, err)
		}
		if err := s.Share("other", "x", 1); err == nil {
			t.Error("a seat has two links")
		}
		ok(t, s.Unshare("x", 1))
		if _, _, err := s.Shared("code"); !errors.Is(err, ErrNotFound) {
			t.Errorf("the link still works: %v", err)
		}
		ok(t, s.Share("code", "x", 0))
		ok(t, s.DropGame("x"))
		if _, _, err := s.Shared("code"); !errors.Is(err, ErrNotFound) {
			t.Errorf("the link outlives the game: %v", err)
		}
		if over, err := s.GameOver("x"); err != nil || !over {
			t.Errorf("a dropped game is still there: %v", err)
		}
		ok(t, s.Share("code", "g", 0))
		ok(t, s.Prune(-time.Hour, -time.Hour))
		if _, _, _, _, err := s.Game("g"); !errors.Is(err, ErrNotFound) {
			t.Errorf("an abandoned game was kept: %v", err)
		}

		ok(t, s.AddEvent("e", "a", []byte("x")))
		ok(t, s.SaveEvent("e", []byte("y"), true))
		es, err := s.Events("a", 5)
		ok(t, err)
		if len(es) != 1 || string(es[0].Data) != "y" || !es[0].Over || time.Since(es[0].Updated).Abs() > 24*time.Hour {
			t.Errorf("events are %+v", es)
		}
		ok(t, s.AddEvent("on", "a", []byte("z")))
		if es, err = s.Ended("a", 5); err != nil || len(es) != 1 || es[0].ID != "e" {
			t.Errorf("those that ended are %+v, %v", es, err)
		}
		ok(t, s.EndSession("hash"))
		if _, err := s.PlayerByToken("hash"); !errors.Is(err, ErrNotFound) {
			t.Errorf("signing out left %v", err)
		}
		ok(t, s.Forget())
	})
}

func TestSignIn(t *testing.T) {
	each(t, func(t *testing.T, where string) {
		s := open(t, where)
		ok(t, s.AddPlayer("guest", "Ann", ""))
		who := Identity{"google", "1", "ann@example.com"}
		id, made, err := s.SignIn(who, "guest", "new", "Ann", "")
		ok(t, err)
		if id != "guest" || made {
			t.Errorf("a guest signing up became %q", id)
		}
		// Another device, where they play as a different guest.
		ok(t, s.AddPlayer("guest2", "Ann", ""))
		if id, _, err = s.SignIn(who, "guest2", "new", "Ann", ""); err != nil || id != "guest" {
			t.Errorf("signing in again gave %q, %v", id, err)
		}
		// Somebody else in a browser that is signed in as Ann gets their own player.
		if id, made, err = s.SignIn(Identity{"google", "2", "bob@example.com"}, "guest", "bob", "Bob", ""); err != nil || id != "bob" || !made {
			t.Errorf("Bob is %q, %v", id, err)
		}
		p, err := s.Player("guest")
		ok(t, err)
		if p.Guest() || p.Email != "ann@example.com" {
			t.Errorf("got %+v", p)
		}
	})
}

// The first version kept one cookie with each player.
func TestLegacy(t *testing.T) {
	where := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", where)
	ok(t, err)
	_, err = db.Exec(`CREATE TABLE players (id TEXT PRIMARY KEY, token TEXT NOT NULL UNIQUE, name TEXT NOT NULL, adventure BLOB, created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE games (id TEXT PRIMARY KEY, meta BLOB NOT NULL, state BLOB NOT NULL, over INTEGER NOT NULL DEFAULT 0, updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE seats (game TEXT NOT NULL REFERENCES games(id), player TEXT NOT NULL REFERENCES players(id), PRIMARY KEY (game, player));
		INSERT INTO players (id, token, name, adventure) VALUES ('a', 'hash', 'Ann', 'save');
		INSERT INTO games (id, meta, state) VALUES ('g', 'm', 's'); INSERT INTO seats VALUES ('g', 'a')`)
	ok(t, err)
	db.Close()
	s := open(t, where)
	p, err := s.PlayerByToken("hash")
	ok(t, err)
	if p.Name != "Ann" || string(p.Adventure) != "save" {
		t.Errorf("got %+v", p)
	}
	ok(t, s.AddPlayer("b", "Bob", ""))
}

func TestBrews(t *testing.T) {
	each(t, func(t *testing.T, where string) {
		s := open(t, where)
		ok(t, s.AddPlayer("a", "Ann", ""))
		ok(t, s.AddBrew("x", "a", []byte("one")))
		ok(t, s.AddBrew("y", "a", []byte("two")))
		ok(t, s.SaveBrew("x", []byte("three")))
		b, err := s.Brew("x")
		ok(t, err)
		if b.Player != "a" || string(b.Data) != "three" || b.Updated.IsZero() {
			t.Errorf("got %+v", b)
		}
		ok(t, s.DropBrew("x"))
		if _, err := s.Brew("x"); err != ErrNotFound {
			t.Errorf("a dropped brew gives %v", err)
		}
		all, err := s.Brews("a")
		ok(t, err)
		if len(all) != 1 || all[0].ID != "y" || string(all[0].Data) != "two" {
			t.Errorf("got %+v", all)
		}
	})
}

func TestAvatar(t *testing.T) {
	each(t, func(t *testing.T, where string) {
		s := open(t, where)
		ok(t, s.AddPlayer("a", "Ann", ""))
		ok(t, s.SetAvatar("a", "dragon-1e2050-2864d2-facd50"))
		ok(t, s.SetSpeed("a", "slow"))
		p, err := s.Player("a")
		ok(t, err)
		if p.Speed != "slow" {
			t.Errorf("the speed is %q", p.Speed)
		}
		if p.Avatar != "dragon-1e2050-2864d2-facd50" {
			t.Errorf("got %+v", p)
		}
	})
}

func TestLists(t *testing.T) {
	each(t, func(t *testing.T, where string) {
		s := open(t, where)
		ok(t, s.AddPlayer("a", "Ann", ""))
		ok(t, s.AddPlayer("b", "Bob", ""))
		_, _, err := s.SignIn(Identity{"google", "1", "ann@example.com"}, "a", "", "", "")
		ok(t, err)
		ok(t, s.AddSession("hash", "a"))
		ok(t, s.AddGame("g", []byte("meta"), []byte("one"), nil, []string{"a", "b"}))
		ok(t, s.AddGame("h", []byte("meta"), []byte("one"), nil, []string{"b"}))
		ok(t, s.SaveGame("h", 0, []byte("two"), []byte("log"), true))
		ok(t, s.AddEvent("e", "a", []byte("event")))
		ok(t, s.AddBrew("x", "b", []byte("brew")))

		n, err := s.Totals()
		ok(t, err)
		if n != (Totals{Players: 2, Accounts: 1, Open: 1, Over: 1, Events: 1, Brews: 1}) {
			t.Errorf("totals: %+v", n)
		}
		for ago, want := range map[time.Duration][2]int{time.Hour: {2, 1}, -time.Hour: {0, 0}} {
			joined, came, err := s.Since(time.Now().Add(-ago))
			ok(t, err)
			if joined != want[0] || came != want[1] {
				t.Errorf("since %v ago: %d joined, %d came", ago, joined, came)
			}
		}
		games := 0
		ok(t, s.Activity(func(meta []byte, at time.Time) {
			if games++; string(meta) != "meta" || time.Since(at) > time.Minute {
				t.Errorf("a game of %q at %v", meta, at)
			}
		}))
		if games != 2 {
			t.Errorf("%d games", games)
		}
		all, err := s.Players("", 10)
		ok(t, err)
		ann, err := s.Players("a", 10)
		ok(t, err)
		if len(all) != 2 || len(ann) != 1 || ann[0].Email != "ann@example.com" || ann[0].Events != 1 || ann[0].Games != 1 || time.Since(ann[0].Seen) > time.Minute {
			t.Errorf("players: %d, %+v", len(all), ann)
		}
		for player, want := range map[string][3]int{"": {2, 1, 1}, "a": {1, 1, 0}, "b": {2, 0, 1}} {
			g, err := s.Games(player, 10)
			ok(t, err)
			got := [3]int{len(g)}
			ok(t, s.LastEvents(player, 10, func(Owned) { got[1]++ }))
			ok(t, s.LastBrews(player, 10, func(Owned) { got[2]++ }))
			if got != want {
				t.Errorf("%q has %v, not %v", player, got, want)
			}
			for _, x := range g {
				if x.Names["b"] != "Bob" || x.Over != (x.ID == "h") {
					t.Errorf("game %+v", x)
				}
			}
		}
	})
}

func TestRealms(t *testing.T) {
	each(t, func(t *testing.T, where string) {
		s := open(t, where)
		for i := range MaxDwellers + 1 {
			ok(t, s.AddPlayer(string(rune('a'+i)), "P"+string(rune('A'+i)), ""))
		}
		const seed = 1<<52 - 3
		if err := s.Dwell("b", "sb", []byte("B"), nil, []byte("land"), "W", seed, false, "elf_f"); err != ErrNotFound {
			t.Errorf("a world that is not there: %v", err)
		}
		ok(t, s.Dwell("a", "sa", []byte("A"), []byte{}, []byte("land"), "W", seed, true, "elf_f"))
		if b, n, err := s.RealmLand("W"); err != nil || n != seed || string(b) != "land" {
			t.Errorf("land %q, %d, %v", b, n, err)
		}
		if b, err := s.Land("a"); err != nil || string(b) != "land" {
			t.Errorf("the player's land %q, %v", b, err)
		}
		if err := s.Dwell("a", "s2", []byte("A2"), []byte{}, []byte("land"), "W", seed, false, "elf_f"); err != ErrTwice {
			t.Errorf("the same player again: %v", err)
		}
		for i := range MaxDwellers {
			p := string(rune('b' + i))
			if err := s.Dwell(p, "s"+p, []byte("B"), []byte{}, []byte("land"), "W", seed, false, "dwarf_m"); err != map[bool]error{true: ErrFull}[i == MaxDwellers-1] {
				t.Errorf("player %d: %v", i+2, err)
			}
		}
		now := time.Unix(1800000000, 0)
		ok(t, s.Stand("W", "b", 30, 40, 5, now))
		l, err := s.Dwellers("W")
		if err != nil || len(l) != MaxDwellers || l[0].Name != "PA" || l[0].Place != -1 || !l[0].Seen.IsZero() {
			t.Fatalf("%+v, %v", l, err)
		}
		if x := l[1]; x.Player != "b" || x.N != 2 || x.X != 30 || x.Y != 40 || x.Place != 5 || !x.Seen.Equal(now) || x.Hero != "dwarf_m" {
			t.Errorf("%+v", x)
		}
		b, rev, err := s.Common("W")
		if err != nil || string(b) != "{}" || rev != 0 {
			t.Errorf("%q, %d, %v", b, rev, err)
		}
		ok(t, s.SaveCommon("W", 0, []byte("one")))
		if err := s.SaveCommon("W", 0, []byte("late")); err != ErrStale {
			t.Errorf("a stale save gave %v", err)
		}
		// The world goes with the last who is in it.
		for i := range MaxDwellers {
			if _, _, err := s.Common("W"); err != nil {
				t.Errorf("with %d left: %v", MaxDwellers-i, err)
			}
			p := string(rune('a' + i))
			ok(t, s.Begin(p, "x"+p, []byte("new")))
			ok(t, s.DropShelved(p, "x"+p, "W"))
		}
		if _, _, err := s.Common("W"); err != ErrNotFound {
			t.Errorf("with nobody left: %v", err)
		}
	})
}
