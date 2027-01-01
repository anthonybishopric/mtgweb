package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

func readJSON(path string, v any) {
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		log.Fatalf("%s: %v", path, err)
	}
}

type forgeEnemy struct {
	Name, NameOverride, Sprite, Colors string
	Deck                               []string
	Life, SpawnRate, Difficulty, Speed float64
	Boss, Flying                       bool
	Rewards                            []struct {
		Type               string
		Probability        float64
		Count, AddMaxCount int
	}
}

// decks turns Forge deck lists into ones the engine can play.
type decks struct {
	res   string
	all   map[string]*engine.CardDef // every Forge card, playable or not
	cards *data.Cards
}

func hash(s string) uint32 { h := fnv.New32a(); h.Write([]byte(s)); return h.Sum32() }

func kind(d *engine.CardDef) string {
	for _, t := range []string{"Creature", "Instant", "Sorcery", "Artifact"} {
		if d.Is(t) {
			return t
		}
	}
	return "Enchantment"
}

// substitute finds a playable card of the same colours, kind and mana value.
// The choice depends only on the names, so importing twice gives the same decks.
func (k *decks) substitute(want *engine.CardDef, salt string) string {
	best, top := "", -1
	for _, n := range k.cards.Names {
		d := k.cards.DB.Get(n)
		if d.Is("Land") || d.Colors != want.Colors || kind(d) != kind(want) {
			continue
		}
		s := 1000 - 100*abs(d.Cost.CMC()-want.Cost.CMC())
		for _, t := range want.Types {
			if d.Is(t) {
				s += 40
			}
		}
		if k.cards.Rarity[n] == "R" || k.cards.Rarity[n] == "M" {
			s -= 10
		}
		s = s*1000 + int(hash(n+salt)%1000)
		if s > top {
			best, top = n, s
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

var deckLine = regexp.MustCompile(`^(\d+) ([^|]+)`)

// load reads a .dck file. kept is the share of its spells that needed no substitute.
func (k *decks) load(file string) (deck []string, kept float64) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, 0
	}
	in, spells, same, lost := false, 0, 0, 0
	basics := map[string]int{}
	var cols uint8
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = strings.EqualFold(l, "[main]")
			continue
		}
		m := deckLine.FindStringSubmatch(l)
		if !in || m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		name := strings.TrimSpace(m[2])
		d := k.all[name]
		if d == nil {
			lost += n
			continue
		}
		if d.Is("Land") {
			if _, ok := k.cards.Rarity[name]; !ok {
				lost += n
				continue
			}
			if d.Is("Basic") {
				basics[name] += n
			}
		} else {
			cols |= d.Colors
			spells += n
			if _, ok := k.cards.Rarity[name]; ok {
				same += n
			} else if name = k.substitute(d, file); name == "" {
				lost += n
				continue
			}
		}
		for range n {
			deck = append(deck, name)
		}
	}
	// Lands the engine lacks become basics of the deck's own colours.
	lands := sortedKeys(basics)
	if len(lands) == 0 {
		lands = basicsFor(cols)
	}
	for i := range lost {
		deck = append(deck, lands[i%len(lands)])
	}
	if spells == 0 || len(deck) < 30 {
		return nil, 0
	}
	slices.Sort(deck)
	return deck, float64(same) / float64(spells)
}

func basicsFor(c uint8) (out []string) {
	for i, n := range []string{"Plains", "Island", "Swamp", "Mountain", "Forest"} {
		if c&(1<<i) != 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = []string{"Plains", "Island", "Swamp", "Mountain", "Forest"}
	}
	return
}

// themed builds a deck of a creature type for enemies that Forge describes only by a template.
func (k *decks) themed(tribe string, colors string) (deck []string) {
	var c uint8
	for i, l := range "WUBRG" {
		if strings.ContainsRune(strings.ToUpper(colors), l) {
			c |= 1 << i
		}
	}
	type pick struct {
		n string
		s int
	}
	var ps []pick
	for _, n := range k.cards.Names {
		d := k.cards.DB.Get(n)
		if d.Is("Land") || d.Colors&^c != 0 || d.Colors == 0 && c != 0 || d.Cost.CMC() == 0 || d.Cost.CMC() > 6 {
			continue
		}
		s := int(hash(n+tribe+colors) % 100)
		if tribe != "" && d.Is(tribe) {
			s += 200
		}
		if d.Is("Creature") {
			s += 15
		}
		ps = append(ps, pick{n, s})
	}
	sort.SliceStable(ps, func(a, b int) bool { return ps[a].s > ps[b].s })
	curve := map[int]int{1: 3, 2: 7, 3: 6, 4: 4, 5: 2, 6: 1}
	for _, p := range ps {
		if m := k.cards.DB.Get(p.n).Cost.CMC(); curve[m] > 0 && len(deck) < 23 {
			curve[m]--
			deck = append(deck, p.n)
		}
	}
	b := basicsFor(c)
	for i := range 17 {
		deck = append(deck, b[i%len(b)])
	}
	return
}

func importWorld(res, out string, names map[string]bool) {
	adv := filepath.Join(res, "adventure", "common")
	k := &decks{res: res, all: map[string]*engine.CardDef{}, cards: data.Load()}
	if len(k.cards.Names) != len(names) {
		fmt.Println("the embedded cards have changed: run this command again to rebuild the decks from them")
	}
	for _, s := range scripts(filepath.Join(res, "cardsfolder")) {
		if d, err := engine.ParseCard(strings.ReplaceAll(s, "\r", "")); err == nil {
			k.all[d.Name] = d
		}
	}
	art := newArt(res, filepath.Join(out, "forge-art"))
	w := adventure.Data{Enemies: map[string]adventure.Enemy{}, Starters: map[string][]string{}}

	var fe []forgeEnemy
	readJSON(filepath.Join(adv, "world", "enemies.json"), &fe)
	byName := map[string]forgeEnemy{}
	for _, e := range fe {
		byName[e.Name] = e
	}
	add := func(name string) bool {
		if _, ok := w.Enemies[name]; ok {
			return true
		}
		e, ok := byName[name]
		if !ok || len(e.Deck) == 0 {
			return false
		}
		x := adventure.Enemy{Name: name, Life: int(e.Life), Colors: strings.ToUpper(e.Colors), Speed: e.Speed, Rate: e.SpawnRate, Difficulty: e.Difficulty, Flying: e.Flying}
		if e.NameOverride != "" {
			x.Name = e.NameOverride
		}
		top := 0.0
		for _, f := range e.Deck {
			if strings.HasSuffix(f, ".dck") {
				if d, kept := k.load(filepath.Join(adv, f)); kept > top {
					x.Deck, top = d, kept
				}
			}
		}
		if x.Deck == nil {
			tribe := ""
			if strings.HasSuffix(e.Deck[0], ".json") {
				var t struct{ Template struct{ Tribe string } }
				readJSON(filepath.Join(adv, e.Deck[0]), &t)
				tribe = t.Template.Tribe
			}
			x.Deck = k.themed(tribe, x.Colors)
		}
		for _, r := range e.Rewards {
			if r.Type == "gold" {
				x.Gold, x.GoldMore = r.Count, r.AddMaxCount
			}
		}
		x.Sprite = art.add(filepath.Join(adv, strings.TrimPrefix(e.Sprite, "../common/")))
		w.Enemies[name] = x
		return true
	}
	dungeonFolk(res, adv, k, &w, add)
	tints(out, adv)
	for i, c := range []string{"colorless", "white", "blue", "black", "red", "green"} {
		var b struct {
			StartPointX, StartPointY, NoiseWeight, DistWeight, Width, Height float64
			Color, TilesetName                                               string
			SpriteNames, Enemies                                             []string
		}
		readJSON(filepath.Join(adv, "world", "biomes", c+".json"), &b)
		x := adventure.Biome{Name: c, X: b.StartPointX, Y: b.StartPointY, Noise: b.NoiseWeight, Dist: b.DistWeight, W: b.Width, H: b.Height, Color: b.Color, Tileset: b.TilesetName, Decor: b.SpriteNames}
		for _, n := range b.Enemies {
			if add(n) {
				x.Enemies = append(x.Enemies, n)
			}
		}
		towns, err := os.ReadFile(filepath.Join(res, "adventure", "Shandalar", "world", "town_names_"+[]string{"waste", "white", "blue", "black", "red", "green"}[i]+".txt"))
		if err != nil {
			log.Fatal(err)
		}
		for _, t := range strings.Split(string(towns), "\n") {
			if t = strings.TrimSpace(t); t != "" {
				x.Towns = append(x.Towns, t)
			}
		}
		x.Boss = []string{"", "Akroma", "Lorthos", "Griselbrand", "Lathliss", "Ghalta"}[i]
		if x.Boss != "" && !add(x.Boss) {
			log.Printf("no boss %s", x.Boss)
			x.Boss = ""
		}
		w.Biomes = append(w.Biomes, x)
	}
	for _, c := range []string{"White", "Blue", "Black", "Red", "Green"} {
		d, kept := k.load(filepath.Join(adv, "decks", "starter", "Adventure - Low "+c+".dck"))
		fmt.Printf("starter %-6s %d cards, %.0f%% as printed\n", c, len(d), kept*100)
		w.Starters[c] = d
	}
	heroes, _ := filepath.Glob(filepath.Join(adv, "sprites", "heroes", "*_*.atlas"))
	for _, h := range heroes {
		if n := art.add(h); strings.HasSuffix(n, "_f") || strings.HasSuffix(n, "_m") { // the others can only be brought along
			w.Heroes = append(w.Heroes, n)
		}
	}
	art.addNamed("terrain", filepath.Join(adv, "world", "tilesets", "terrain.atlas"))
	art.addNamed("decor", filepath.Join(adv, "world", "sprites", "map_sprites.atlas"))
	art.addNamed("buildings", filepath.Join(adv, "maps", "tileset", "buildings.atlas"))
	art.addNamed("buildingsbosses", filepath.Join(adv, "maps", "tileset", "buildingsbosses.atlas"))
	art.save()
	b, err := json.Marshal(w)
	if err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(out, "data", "world.json"), b)
	fmt.Printf("world: %d enemies, %d sprites\n", len(w.Enemies), len(art.Sheets))
}

// art copies sprite sheets and rewrites their libGDX atlases as one JSON file.
type art struct {
	res    string // Forge's forge-gui/res
	dir    string
	Sheets map[string]*sheet
}

type sheet struct {
	Img    string              `json:"img"`
	Path   string              `json:"path"` // in Forge
	Frames map[string][][4]int `json:"f"`
}

func newArt(res, dir string) *art { return &art{res, dir, map[string]*sheet{}} }

func (a *art) add(atlas string) string {
	n := strings.TrimSuffix(filepath.Base(atlas), ".atlas")
	a.addNamed(n, atlas)
	return n
}

func (a *art) addNamed(n, atlas string) {
	if a.Sheets[n] != nil {
		return
	}
	b, err := os.ReadFile(atlas)
	if err != nil {
		log.Printf("no sprite: %v", err)
		return
	}
	s := &sheet{Img: n + ".png", Frames: map[string][][4]int{}}
	png, name, xy := "", "", [2]int{}
	nums := func(v string) (r [2]int) {
		x, y, _ := strings.Cut(v, ",")
		r[0], _ = strconv.Atoi(strings.TrimSpace(x))
		r[1], _ = strconv.Atoi(strings.TrimSpace(y))
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		key, v, kv := strings.Cut(l, ":")
		switch {
		case l == "":
		case strings.HasSuffix(l, ".png"):
			png = l
		case kv && key == "xy":
			xy = nums(v)
		case kv && key == "size" && name != "":
			wh := nums(v)
			s.Frames[name] = append(s.Frames[name], [4]int{xy[0], xy[1], wh[0], wh[1]})
		case !kv || strings.TrimSpace(v) == "":
			name = strings.TrimSuffix(l, ":")
		}
	}
	img, err := os.ReadFile(filepath.Join(filepath.Dir(atlas), png))
	if err != nil {
		log.Printf("no sheet: %v", err)
		return
	}
	rel, err := filepath.Rel(filepath.Dir(filepath.Dir(a.res)), filepath.Join(filepath.Dir(atlas), png))
	if err != nil {
		log.Fatal(err)
	}
	s.Path = filepath.ToSlash(rel)
	write(filepath.Join(a.dir, s.Img), img)
	a.Sheets[n] = s
}

func (a *art) save() {
	b, err := json.Marshal(a.Sheets)
	if err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(a.dir, "atlas.json"), b)
}
