# Darksteel Forge

Magic in the browser, with a Go server that keeps every game. Draft any booster
set or a Commander cube against seven computer players, or
play with up to three friends, or draft with up to seven, in a lobby that you share by its link. It is a port of parts of
[Forge](https://github.com/Card-Forge/forge).

## Run it

Needs Go 1.26 or later. There is no JavaScript build step.

    make run        # then open http://localhost:8080

To play from a phone on the same network, listen on every address with
`./bin/mtgweb -addr :8080` and open `http://YOUR-COMPUTER:8080` there.

The build fetches the adventure's sprites from Forge, those of them that may be
used (see `NOTICE.md`). Where there is none, or no connection, plain shapes stand in.
The live site has a few more: with `ART_TOKEN`, a token that may read our private
repository of finished pictures, the build downloads those. If it can't, it fetches
from Forge after all, and it fails if that is impossible too.

| Flag | Environment | |
| --- | --- | --- |
| `-addr` | `PORT` | Where to listen; `localhost:8080` by default |
| `-db` | `DATABASE_URL` | A `postgres://` URL, or a SQLite file; `mtgweb.db` by default |
| `-url` | `PUBLIC_URL`, `RENDER_EXTERNAL_URL` | The address browsers use. Needed for Google sign-in; `https` makes cookies secure |
| | `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | Turns on Google sign-in |
| | `ADMIN_EMAIL` | Who may open `/admin`, which shows players, games, drafts and decks: the Google account with this address. Nobody by default |
| `-web` | | Serve page files from this folder, while editing them |

## Host it on Render

`render.yaml` describes the server and its Postgres database.

1. In Render, choose **New > Blueprint** and pick this repository. Leave the two
   Google values empty if you do not have them yet.
2. The web service and the database are both on small **paid** plans. A free web
   service works, but sleeps when idle; a free database is deleted after a while.
   Change either `plan` in `render.yaml` first if you prefer. Render follows that
   file, so a plan changed only in its dashboard may be changed back.

Run one instance only: the games being played live in its memory (and are saved
after every move, so a restart or deploy loses nothing).

Drafted decks and their results are kept for good, under **Past drafts**, marked as solo or with friends.
Finished games are deleted after 90 days unless one of their players keeps them, and unfinished ones after a day
without a move, or 90 days for longplay. Games, drafts and lobbies can also be canceled from the first page. If the game waits for a person who has not been connected for 10
minutes, the other player can claim the win, unless they
chose longplay in their lobby.

### Google sign-in

1. In the [Google Cloud console](https://console.cloud.google.com/auth/clients),
   create an OAuth client of type **Web application**.
2. Add the redirect URI `https://YOUR-ADDRESS/auth/google/callback`. For a local
   server, that is `http://localhost:8080/auth/google/callback` with
   `-url http://localhost:8080`.
3. Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`.

A guest who signs up keeps their games, drafts and adventures. A player can have up to ten adventures and go from one to another.
Inns hold drafts and sealed tournaments for gold, shards or a challenge coin, as in Forge.
They are played as every draft here is, alone or in a lobby with friends, and the prizes
go to the adventure of whoever entered.

## How it works

    browser                                  server
    page (web/js)      -- answers -->        rules engine  -->  Postgres or SQLite
                       <-- your view --
    AI worker (wasm)   -- answers -->
                       <-- AI's view --

- The **server** owns every game. It asks a player for a decision, checks the
  answer against the rules, saves, and sends each seat a view with hidden cards
  removed.
- **Searches among one's own cards**, drafted or from the adventure, run in the browser,
  with the server's own code for them (`find/`). The server checks every deck that is saved.
- The **computer opponent** runs in a Web Worker in the player's browser. It gets
  its seat's view and answers over the same socket as a person, so the server
  spends no time thinking.
- The **rules engine** is one Go package, compiled natively for the server and to
  WebAssembly for the AI, which plays moves out on it before choosing.
- The **drafting AI** is also one package used on both sides: on the server it
  picks for the other seats, in the browser it advises you.

| Path | What it is |
| --- | --- |
| `engine/` | Rules, card script parser, redacted views. Standard library only |
| `ai/` | The computer opponent |
| `limited/` | Boosters, drafts, sealed, the drafting and deck building AI |
| `adventure/` | World generation, travel, difficulty levels, Commander or constructed decks, shops, rewards, and characters brought over from Forge |
| `adventure/forge/` | Reads Forge's saved games, and its own data files, which are in `data/adventure.zip` as they are |
| `store/`, `server/` | Database, sign-in, HTTP and websockets |
| `web/` | The page: plain ES modules, canvas and Web Animations |
| `cmd/cube-import` | Adds a cube from CubeCobra to `data/cubes.json` |
| `cmd/replay` | Plays logged games again to see what a change to the rules does to them |
| `cmd/forge-import` | Turns a Forge checkout into `data/` (and `forge-art/`, all of its sprites) |
| `cmd/sprites` | Fetches the sprites that may be used from Forge, and finds out which ones those are |
| `e2e/` | Plays the game in a real browser |

### Logs and replays

Every game keeps a log beside its state (`engine/record.go`): how it stood once the cards were dealt, with the seed of
what is random, and every move since. A finished game can be watched again at `/replay/ID`, from **Past games** or the
end of the game; the server plays it from the log as far as the page asks. Since cards get corrected, the same moves can
lead elsewhere later. Each move has a checksum by which that is noticed, and about every 60 moves the whole state is
in the log, too, from which the replay goes on. Those who played see their own side, and all sides unless the tournament
that the game belongs to still goes on.

`go run ./cmd/replay DIR` plays logs again with the engine as it is, and says which games go another way, and from which
move. `-play 50 DIR` has the computer play some first. The admin page has the logs of the site's games.

## Constructed Commander

People can bring decks of 100 cards: a list pasted from Moxfield or anywhere else, a link to a public
Archidekt deck, a copy of a precon, or one built from nothing. (Moxfield refuses requests from servers.)
Unfinished decks can be kept, but only decks of the right size, colors and numbers can be played. Banned
cards are pointed out, not refused. The computer plays any of one's decks or a precon, one on one.

Two to four people can play together, each against all. `/friend` opens a lobby, and its link brings in the
others. They all see what is played, which anyone can change: Commander (their own decks or precons), drafted, adventure and
starter decks, or decks from a Commander cube. The first mulligan is free with three or more players, and for two if the lobby says so. The game starts when everybody there is ready. Lobbies are kept
in the database for a few hours, or two weeks for longplay. With several opponents, one board is in front, and dragging their row left or right
turns to the next. To try it alone, let the computer take the other seats of a lobby:

    go run ./cmd/soak -join CODE -deck "precon:Draconic Destruction" -think 1s,1s,1s

Others can watch a game through a link that a player makes in the game (`/watch/CODE`, `server/watch.go`). They see what that
player sees, their hand included, and can do nothing. A player who plays in the game cannot watch it from another seat.

A lobby can also draft together: a set or a cube, at a table of eight where the computer takes the seats that are
left. All choose at once, against a clock, and then the packs move. With longplay there is no clock: packs line up at each seat, everybody
picks when they have time, and the tournament's games are long ones too. People can say they are ready and leave, and somebody starts the draft
when all have come; the lobby's link then leads to it. After that
come three rounds between players who have done about as well (Swiss), best of three, or single games for a cube. The computer
plays its own matches on the server, one at a time. `limited/pod.go` has the rules and `server/pod.go` the rest. A
pod is kept in the database, and each person has an event of their own for their deck and record. Who leaves is
replaced by the computer, and who disappears for ten minutes can lose their match, but not if the clock is off.
The page is `/pod/ID`. A draft or sealed event against the computer is the same with one person in it,
and so has no clock; those from before that was so have no `Pod` and are played to their end by `limited/event.go` alone. `cmd/soak -join CODE` drafts and plays too.

`data/commander.json.gz` holds the precons and the ban list from Forge, and how popular cards are, from
Scryfall. A similar popular card stands in for each card of a precon that is not supported. To make it again:

    go run ./cmd/commander-import -forge /path/to/forge -scryfall oracle-cards.jsonl.gz

## 60-card constructed

Decks of at least 60 cards with up to four of each work the same way. The
computer has a deck of each kind that did well in recent Standard tournaments,
from the lists that Forge offers as "Net Decks". Their addresses are in Forge's
`forge-gui/res/lists/net-decks-archive-standard.txt`; with the zip files in a folder:

    go run ./cmd/standard-import -least 3 /path/to/*.zip

## Avatars

People choose one of 20 creatures and three colors on `/account`. `cmd/avatars` draws the creatures as PNGs with
a palette of three colors, which the page replaces. New
people start with a random one, and the computer has one that goes with its name.

    go run ./cmd/avatars       # after changing a drawing

## Commander cubes

A cube is drafted the way the
[Sunset Commander Cube](https://cubecobra.com/cube/list/SunsetEDH) asks for:

- Eight seats, three packs of 20 cards with at least two commanders in each, and
  two picks at a time. Everybody also gets Command Tower, Commander's Sphere and
  The Prismatic Piper.
- Decks are 60 cards beside the commander. Any card may go in, but basic lands
  have to be of the commander's color identity. Two commanders can lead together
  if each has one color or none, or if a card says so: partners, and a Doctor's
  companion with the Doctor.
- Games start at 40 life, with a command zone, commander tax, and a loss at 21
  combat damage from one commander. Matches are one game, for two players.

Companions are not supported. To add another cube, or bring one up to date:
`go run ./cmd/cube-import SunsetEDH`, with its name on CubeCobra.

## Limits

- **31,644 of 34,450 cards (92%) are playable**, and on average 93% of
  each booster set (all of Star Trek, the latest). The importer drops any card that uses a
  feature the engine lacks, rather than let it misbehave; boosters leave those
  cards out. To see why cards of a set are missing:
  `go run ./cmd/forge-import -forge ../forge -why BLB`
- Of EDHREC's thousand most played cards (December 2026), the 999 that were checked are
  all playable, and `engine/edhrec_test.go` plays those that needed new rules.
- Playable means that every feature a card uses is implemented, not that every
  card has been tested. If one crashes the rules, the server logs it and the game
  goes on without that effect.
- A few cards that Forge does not script have scripts here, in
  `cmd/forge-import/extra`.
- Outside Commander games, cards that ask for your commander's color identity use
  the colors of your whole deck.
- Games are for two players, and a player can have at most 250 tokens.
- Cards are shown as printed in the set they were drafted from; the ids of the pictures are in
  `data/pictures.txt.gz` and `data/lands.json`, which `go run ./cmd/art-import -scryfall default-cards.jsonl.gz` makes again after
  sets are added. Tokens are
  shown as printed in the set of the card that makes them, if they were, and are told apart by all that is
  printed on them (`cmd/internal/scry`). Cards of a cube have one picture each.
- Mana is paid for you, unless you click lands first; that mana is spent before the rest. Mana that is only for some things, and snow mana, is left to the automatic payment. The order of simultaneous triggers is mostly automatic.
- **The AI can be tampered with.** It runs on the player's machine, so a
  determined player can read its hand or make it play badly. The server only
  guarantees that its moves are legal. Do not rank results against it.
- A guest is a browser cookie, and cannot be recovered.
- Forge's quests are read from its own file, but the one without words (34) is never offered. Its dungeons are read from Forge's own maps; a text in one that is not valid JSON is left out, and `cmd/forge-import` names it.

## Test

    make test
    make check                             # everything, also in Chrome, as before a release; QUICK=quick without Chrome
    CARDS=FILE go test ./engine -run TestTry -v   # lines like those of engine/testdata/cards.txt, with every question
    go run ./cmd/card -forge ../forge "Shock"       # a card's script, and why it is left out if it is
    make missing FORGE=../forge            # why each card that is left out is
    make e2e                               # a draft in Chrome; ARGS=commander for a cube, constructed, sixty, adventure, world, people, combat, table, pod or pair
    GAMES=200 go test ./ai -run Self -v    # AI against itself with random decks; SET=TRK for one set, SET=commander, or SET=precon
    go run ./cmd/replay -play 30 cmd/replay/testdata   # after a change to the rules that is meant to change recorded games
    TEST_DATABASE_URL=postgres://... go test ./store   # as well as SQLite
