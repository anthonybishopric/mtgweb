# mtgweb

A browser version of [Forge](https://github.com/Card-Forge/forge)'s adventure and
duels, with a Go server that keeps every game. Walk the overworld, duel what you
meet, build a deck from what you win, or play a friend with a code.

## Run it

Needs Go 1.26 or later. There is no JavaScript build step.

    make run        # then open http://localhost:8080

The map uses plain shapes until you import Forge's sprites, which are not
included (see `NOTICE.md`):

    git clone --depth 1 https://github.com/Card-Forge/forge ../forge
    make import FORGE=../forge && make run

Server flags: `-addr`, `-db` (the SQLite file), `-secure` (cookies over HTTPS
only), and `-web web` (serve page files from disk while editing them).

## How it works

    browser                                  server
    page (web/js)      -- answers -->        rules engine  -->  SQLite
                       <-- your view --
    AI worker (wasm)   -- answers -->
                       <-- AI's view --

- The **server** owns every game. It asks a player for a decision, checks the
  answer against the rules, saves, and sends each seat a view with hidden cards
  removed. Games survive a restart.
- The **computer opponent** runs in a Web Worker in the player's browser. It gets
  its seat's view and answers over the same socket as a person, so the server
  spends no time thinking.
- The **rules engine** is one Go package, compiled natively for the server and to
  WebAssembly for the AI, which plays moves out on it before choosing.

| Path | What it is |
| --- | --- |
| `engine/` | Rules, card script parser, redacted views. Standard library only |
| `ai/` | The computer opponent |
| `adventure/` | World generation, travel, shops, rewards |
| `store/`, `server/` | SQLite, HTTP and websockets |
| `web/` | The page: plain ES modules, canvas and Web Animations |
| `cmd/forge-import` | Turns a Forge checkout into `data/` and `web/forge-art/` |

## Limits

- **13,831 of Forge's 34,261 cards (40%) are playable.** The importer drops any
  card that uses a feature the engine lacks, rather than let it misbehave.
  Missing: planeswalkers, sagas, vehicles, double-faced and split cards, copy
  effects, and mana abilities with a mana cost, among others.
- Adventure decks replace unsupported cards with similar ones.
- Mana payment, combat damage assignment and trigger order are automatic.
- **The AI can be tampered with.** It runs on the player's machine, so a
  determined player can read its hand or make it play badly. The server only
  guarantees that its moves are legal. Do not rank results against it.
- An account is a browser cookie. There is no password or recovery.
- Forge's dungeons, quests, items and drafts are not ported.

## Test

    make test
    GAMES=200 go test ./ai -run Self -v    # AI against itself with random decks
