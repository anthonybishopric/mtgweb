package forge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
)

// Plane is a world of the adventure mode: a folder of Forge's files, with one that
// all of them share for what it does not have itself.
type Plane struct {
	fs   fs.FS
	Name string
	// What many maps share: sets of tiles and templates, by name.
	shared sync.Map
}

func Open(files fs.FS, name string) *Plane { return &Plane{fs: files, Name: name} }

// File reads a file by the path that Forge's own files use for it.
func (p *Plane) File(name string) ([]byte, error) {
	name = path.Clean(strings.TrimPrefix(name, "../common/"))
	b, err := fs.ReadFile(p.fs, path.Join(p.Name, name))
	if err != nil {
		b, err = fs.ReadFile(p.fs, path.Join("common", name))
	}
	return b, err
}

// JSON reads a file of data.
func (p *Plane) JSON(name string, v any) error {
	b, err := p.File(name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// Hero is a kind of people that a player can be. Saves know them by their place in the list.
type Hero struct{ Name, Female, Male string }

func (p *Plane) Heroes() ([]Hero, error) {
	var f struct{ Heroes []Hero }
	return f.Heroes, p.JSON("world/heroes.json", &f)
}

// Sheet is the name of the sprites of a hero.
func (h Hero) Sheet(female bool) string {
	f := h.Male
	if female {
		f = h.Female
	}
	return strings.TrimSuffix(path.Base(f), ".atlas")
}

// ItemData is what something in the inventory does. The names are Forge's.
type ItemData struct {
	Name, Description, IconName string
	EquipmentSlot               string // Left, Right, Neck, Body, Boots, Ability1 or Ability2
	Cost                        int
	QuestItem, Unique           bool
	UsableOnWorldMap            bool
	UsableInPoi                 bool
	CommandOnUse                string // for Forge's console, such as "heal percent 0.5"
	ShardsNeeded                int
	Effect                      *Effect
	DialogOnUse                 *Dialog
}

// Effect is what an item, a blessing or a place does to a duel and on the way there.
type Effect struct {
	Name, Description                string
	LifeModifier                     int
	ChangeStartCards                 int
	StartBattleWithCard              []string
	StartBattleWithCardInCommandZone []string
	StartBattleScript                []string
	ColorView                        bool
	MoveSpeed, GoldModifier          float64 // factors, if above 0
	CardRewardBonus                  int
	ExtraManaShards                  int
	Opponent                         *Effect
}

// Items are all there are, by name.
func (p *Plane) Items() (map[string]*ItemData, error) {
	var l []*ItemData
	err := p.JSON("world/items.json", &l)
	out := map[string]*ItemData{}
	for _, x := range l {
		if x.Cost == 0 {
			x.Cost = 1000 // as Forge has it
		}
		out[x.Name] = x
	}
	return out, err
}

// Reward is something to win or to buy.
type Reward struct {
	Type               string
	Probability        float64
	Count, AddMaxCount int
	ItemName, CardName string
	ItemNames          []string
	Colors, Rarity     []string
	// Which cards, of a random one.
	Editions, SubTypes, SuperTypes, CardTypes []string
	CardUnion                                 []Reward // any of these
	CardText                                  string   // an expression that its text has to match
	ColorType                                 string   // MonoColor, MultiColor or Colorless
	MatchAllColors                            string   // "true": it has to have all of Colors
	// Of shops: the years that packs are from, and cards from a deck or with a hint of Forge's.
	StartDate, EndDate int
	SourceDeck         string
	DeckNeeds          []string
}

// Shop is a kind of shop.
type Shop struct {
	Name, Description string
	Unlimited         bool // nothing sells out
	Rewards           []Reward
}

// Title is what stands on its sign.
func (s *Shop) Title() string { return cmp.Or(s.Description, s.Name) }

// Shops are all kinds, by name.
func (p *Plane) Shops() (map[string]*Shop, error) {
	var l []*Shop
	err := p.JSON("world/shops.json", &l)
	out := map[string]*Shop{}
	for _, x := range l {
		out[x.Name] = x
	}
	return out, err
}

// Spoils are what can be won from each enemy.
func (p *Plane) Spoils() (map[string][]Reward, error) {
	var l []struct {
		Name    string
		Rewards []Reward
	}
	err := p.JSON("world/enemies.json", &l)
	out := map[string][]Reward{}
	for _, x := range l {
		out[x.Name] = x.Rewards
	}
	return out, err
}
