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
  passing them on by themselves. The build fetches from Forge only those that
  `data/art.json` clears, and puts them into the game (`cmd/sprites`). It lists
  where each one is from. All of them are pixel art by Aleksandr Makarov
  (IKnowKingRabbit), https://iknowkingrabbit.itch.io/, whose licenses allow use in
  any project, and changes, with credit. Some were recolored or edited for Forge;
  at least 80 % of each picture is as in the original. The credit is on the
  page `/credits` as well.
  Forge has more sprites: by Makarov with other changes, by wampastompah, Elthen,
  DeepDiveGameStudio, Krishna Palacio and artists from opengameart.org. Those are
  not used here. `make import` copies all of them into `forge-art/`, which is never
  committed or published. Before clearing any, read its license, and add its source
  to `data/art.json`.
- **Card art** is loaded by the player's browser from [Scryfall](https://scryfall.com).
  Only the pictures' ids are stored here. Players can switch it off.

Magic: The Gathering, its card names and rules text belong to Wizards of the
Coast. This is an unofficial fan project, not affiliated with or endorsed by them.
