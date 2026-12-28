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
- **Sprites** are not in this repository. `make import` copies them from your own
  Forge checkout into `web/forge-art/`. Forge credits wampastompah, Aleksandr
  Makarov, Elthen, DeepDiveGameStudio, Krishna Palacio and artists from
  opengameart.org; see `docs/Credit-and-Thanks.md` there. Check their terms
  before you host the sprites publicly.
- **Card art** is loaded by the player's browser from [Scryfall](https://scryfall.com).
  Only the pictures' ids are stored here. Players can switch it off.

Magic: The Gathering, its card names and rules text belong to Wizards of the
Coast. This is an unofficial fan project, not affiliated with or endorsed by them.
