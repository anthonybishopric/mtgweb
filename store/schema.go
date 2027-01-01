package store

// migrations are applied in order, each once. Only ever add to the end. They are
// written for SQLite; migrate translates the types for Postgres.
var migrations = []string{`
CREATE TABLE IF NOT EXISTS players (
	id        TEXT PRIMARY KEY,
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
CREATE INDEX IF NOT EXISTS seats_player ON seats(player);
ALTER TABLE games ADD COLUMN rev INTEGER NOT NULL DEFAULT 0;
CREATE TABLE sessions (
	token   TEXT PRIMARY KEY, -- SHA-256 of the cookie
	player  TEXT NOT NULL REFERENCES players(id),
	created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	seen    TIMESTAMP NOT NULL
);
CREATE INDEX sessions_player ON sessions(player);
CREATE TABLE identities (
	issuer  TEXT NOT NULL,
	subject TEXT NOT NULL,
	player  TEXT NOT NULL REFERENCES players(id),
	email   TEXT NOT NULL,
	created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (issuer, subject)
);
CREATE INDEX identities_player ON identities(player);
CREATE TABLE events (
	id      TEXT PRIMARY KEY,
	player  TEXT NOT NULL REFERENCES players(id),
	data    BLOB NOT NULL, -- limited.Event
	over    INTEGER NOT NULL DEFAULT 0,
	updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX events_player ON events(player);
`, `
CREATE TABLE brews (
	id      TEXT PRIMARY KEY,
	player  TEXT NOT NULL REFERENCES players(id),
	data    BLOB NOT NULL, -- limited.Brew
	updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX brews_player ON brews(player);
`, `
ALTER TABLE players ADD COLUMN avatar TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE pods (
	id      TEXT PRIMARY KEY,
	data    BLOB NOT NULL, -- limited.Pod
	rev     INTEGER NOT NULL DEFAULT 0,
	updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`, `
CREATE TABLE lobbies (
	code    TEXT PRIMARY KEY,
	data    BLOB NOT NULL, -- server.savedLobby
	rev     INTEGER NOT NULL DEFAULT 0,
	updated TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`, `
ALTER TABLE players ADD COLUMN speed TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE shares (
	code TEXT PRIMARY KEY, -- of the link with which others can watch
	game TEXT NOT NULL REFERENCES games(id),
	seat INTEGER NOT NULL,
	UNIQUE (game, seat)
);
`, `
ALTER TABLE games ADD COLUMN log BLOB; -- engine.Tape, or nothing if it began before there were any
`, `
CREATE TABLE brought (
	player  TEXT PRIMARY KEY REFERENCES players(id),
	data    BLOB NOT NULL, -- the player's part of a saved game of Forge as it was, compressed
	created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`, `
ALTER TABLE brought ADD COLUMN world BLOB; -- the adventure.World of it, compressed
ALTER TABLE brought ADD COLUMN extra BLOB; -- what was done there and the scenery, as it was, compressed
`, `
ALTER TABLE seats ADD COLUMN kept INTEGER NOT NULL DEFAULT 0; -- the player wants the finished game to stay
`, `
CREATE TABLE shelf ( -- the adventures of a player besides the one in players
	id        TEXT PRIMARY KEY,
	player    TEXT NOT NULL REFERENCES players(id),
	adventure BLOB NOT NULL,
	data      BLOB, -- these three as in brought
	world     BLOB,
	extra     BLOB
);
CREATE INDEX shelf_player ON shelf(player);
`, `
CREATE TABLE realms ( -- worlds that several players share
	code    TEXT PRIMARY KEY, -- of the link with which others join
	seed    BIGINT NOT NULL,
	world   BLOB NOT NULL, -- as in brought
	common  BLOB NOT NULL, -- adventure.Common
	rev     INTEGER NOT NULL DEFAULT 0,
	created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE dwellers ( -- who is in them
	realm  TEXT NOT NULL REFERENCES realms(code),
	player TEXT NOT NULL REFERENCES players(id),
	n      INTEGER NOT NULL, -- counts them, so that pages need not know who they are
	hero   TEXT NOT NULL,
	x      INTEGER NOT NULL DEFAULT 0,
	y      INTEGER NOT NULL DEFAULT 0,
	place  INTEGER NOT NULL DEFAULT -1, -- the number of the place they are inside
	seen   BIGINT NOT NULL DEFAULT 0, -- in seconds since 1970
	PRIMARY KEY (realm, player)
);
`}

// legacy moves the cookies that the first version kept with the players, which
// only ever ran on SQLite, into the sessions table.
var legacy = []string{
	`INSERT INTO sessions (token, player, seen) SELECT token, id, CURRENT_TIMESTAMP FROM players`,
	`CREATE TABLE players_new (id TEXT PRIMARY KEY, name TEXT NOT NULL, adventure BLOB, created TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
	`INSERT INTO players_new SELECT id, name, adventure, created FROM players`,
	`DROP TABLE players`,
	`ALTER TABLE players_new RENAME TO players`,
}
