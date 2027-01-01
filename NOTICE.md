# Where this comes from

mtgweb is a port of parts of [Forge](https://github.com/Card-Forge/forge) and is
licensed, like Forge, under the GNU General Public License v3 (see `LICENSE`).

- **Rules and AI** (`engine/`, `ai/`) are new Go code. They read Forge's card
  script language, and the AI's creature evaluation and attack and block
  heuristics follow Forge's.
- **Drafting** (`limited/`) is new Go code modelled on Forge's AI drafter and
  limited deck builder.
- **Card scripts and world data** (`data/cards.txt.gz`, `data/world.json`), and
  the **sets, boosters and draft rankings** (`data/sets.json`), are generated from Forge commit `3b6f7dec` by `cmd/forge-import`.
- **Sprites** are not in this repository, because their licenses do not allow
  passing them on by themselves. The finished pictures are in a private repository,
  from which the build of the live site downloads them. Without access to it, the build
  fetches from Forge only those that `data/art.json` clears, and puts them into the
  game (`cmd/sprites`). Where Forge's own picture is not cleared, another by the same
  artists stands in: `data/art.json` has them under `extra` and `like`. It lists
  where each one is from, with the terms: pixel art by Aleksandr Makarov
  (IKnowKingRabbit), https://iknowkingrabbit.itch.io/, by Elthen,
  https://elthen.itch.io/, and by artists of https://opengameart.org, foremost
  Kenney, https://kenney.nl. All of them allow use in any project and ask for no
  more than credit. Some pictures were recolored or edited for Forge; at least 80 %
  of each is as in the original. The credits are on the page `/credits` as well.
  Forge has more sprites: by wampastompah, DeepDiveGameStudio and Krishna Palacio,
  and those whose source is not known. They are not used here. `make import` copies
  all of them into `forge-art/`, which is never committed or published. Before
  clearing any, read its license, and add its source to `data/art.json`.
- **Card art** is loaded by the player's browser from [Scryfall](https://scryfall.com).
  Only the pictures' ids are stored here. Players can switch it off.
- **Paintings of lands** lie behind the board, chosen by the set or the terrain. They too
  come straight from Scryfall, with only their ids in `data/lands.json`, are not altered but
  for a dark layer over them, and belong to Wizards of the Coast. An icon on the board names
  the painter and links to their own page, where one is known to be theirs.

Magic: The Gathering, its card names and rules text belong to Wizards of the
Coast. This is an unofficial fan project, not affiliated with or endorsed by them.
