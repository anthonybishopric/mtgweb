// Package adventure is the overworld game: a generated map with towns, roaming
// enemies and a boss in each coloured land. It is modelled on Forge's
// Adventure mode and uses its enemies and decks. Like the engine it does no
// I/O; the server stores a Save as JSON.
package adventure

import (
	"encoding/base64"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Data is what cmd/forge-import extracts from Forge.
type Data struct {
	Biomes   []Biome
	Enemies  map[string]Enemy
	Starters map[string][]string
	Heroes   []string
	Decks    map[string][]string // of enemies in dungeons that have another one there, by Forge's file
	Sites    [][]Site            `json:"-"` // the dungeons that each biome can have
	Story    [][]Site            `json:"-"` // what the story needs of each
}

// Site is a kind of dungeon.
type Site struct{ Type, Name string }

type Biome struct {
	Name, Color, Tileset, Boss string
	X, Y, W, H, Noise, Dist    float64
	Decor, Enemies, Towns      []string
}

type Enemy struct {
	Name, Sprite, Colors    string
	Life, Gold, GoldMore    int
	Speed, Rate, Difficulty float64
	Flying                  bool
	Deck                    []string
}

const (
	Size  = 160 // tiles along each side of a generated world
	Tile  = 16  // units per tile; positions are in units
	ocean = 0
)

// Place is somewhere to go on the map.
type Place struct {
	ID    int    `json:"id"`
	Kind  string `json:"kind"` // town, capital, castle or dungeon
	Name  string `json:"name"`
	Biome int    `json:"biome"`
	X     int    `json:"x"` // tile
	Y     int    `json:"y"`
	Boss  string `json:"boss,omitempty"`
	// In a world from Forge: what the place is in its files, which picture it has, and
	// whether it is still to be found.
	Type   string `json:"type,omitempty"`
	Sprite int    `json:"sprite,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
	Look   string `json:"look,omitempty"` // the name of its picture in Forge, for the page
}

// World is generated from a seed and never stored, or brought from Forge and stored once.
type World struct {
	Size   int    // tiles along each side
	Tiles  []byte // 0 is ocean, otherwise the biome's index plus one, with the marks of package forge
	Forge  int    `json:",omitempty"` // its seed there
	Places []Place
	StartX float64
	StartY float64
}

func (w *World) Map() string { return base64.StdEncoding.EncodeToString(w.Tiles) }

func (w *World) At(x, y int) byte {
	if x < 0 || y < 0 || x >= w.Size || y >= w.Size {
		return ocean
	}
	return w.Tiles[y*w.Size+x]
}

// Land is the biome's index plus one, or 0 for the ocean.
func (w *World) Land(x, y int) int { return int(w.At(x, y) & forge.Land) }

// Walkable tests a position in units.
func (w *World) Walkable(x, y float64) bool {
	t := w.At(int(math.Floor(x/Tile)), int(math.Floor(y/Tile)))
	return forge.Passable(t)
}

// noise is smooth value noise in 0..1 with a few octaves.
type noise struct{ seed uint64 }

func (n noise) lattice(x, y int) float64 {
	h := n.seed ^ uint64(uint32(x))*0x9e3779b97f4a7c15 ^ uint64(uint32(y))*0xc2b2ae3d27d4eb4f
	h = (h ^ h>>31) * 0xbf58476d1ce4e5b9
	h = (h ^ h>>29) * 0x94d049bb133111eb
	return float64(h>>40) / (1 << 24)
}

func (n noise) at(x, y float64) float64 {
	sum, amp, tot := 0.0, 1.0, 0.0
	for o := 0; o < 4; o++ {
		x0, y0 := math.Floor(x), math.Floor(y)
		fx, fy := x-x0, y-y0
		fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
		i, j := int(x0)+o*1000, int(y0)
		a := n.lattice(i, j) + fx*(n.lattice(i+1, j)-n.lattice(i, j))
		b := n.lattice(i, j+1) + fx*(n.lattice(i+1, j+1)-n.lattice(i, j+1))
		sum += amp * (a + fy*(b-a))
		tot += amp
		amp /= 2
		x, y = x*2, y*2
	}
	return sum / tot
}

// Generate makes the small world of a seed that adventures had before there were those of
// forge.Plane.Make. As in Forge, each land is strongest near
// its own centre and noise bends the borders.
func Generate(d *Data, seed uint64) *World {
	w := &World{Size: Size, Tiles: make([]byte, Size*Size)}
	r := rand.New(rand.NewPCG(seed, 1))
	coast := noise{r.Uint64()}
	ns := make([]noise, len(d.Biomes))
	for i := range ns {
		ns[i] = noise{r.Uint64()}
	}
	for y := range Size {
		for x := range Size {
			fx, fy := (float64(x)+.5)/Size, (float64(y)+.5)/Size
			edge := math.Hypot(fx-.5, fy-.5) * 2
			if edge+(coast.at(fx*7, fy*7)-.5)*.9 > .92 || x < 2 || y < 2 || x >= Size-2 || y >= Size-2 {
				continue
			}
			best, top := 0, -1e9
			for i, b := range d.Biomes {
				dist := math.Hypot((fx-b.X)/b.W, (fy-b.Y)/b.H)
				v := b.Noise*ns[i].at(fx*12, fy*12) + b.Dist*(1-2*dist)
				if v > top {
					best, top = i, v
				}
			}
			w.Tiles[y*Size+x] = byte(best + 1)
		}
	}
	// Keep only the land that can be walked to from the middle.
	c := Size / 2
	for w.At(c, c) == ocean {
		w.Tiles[c*Size+c] = 1
	}
	seen := make([]bool, Size*Size)
	todo := []int{c*Size + c}
	seen[todo[0]] = true
	for len(todo) > 0 {
		t := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, n := range []int{t - 1, t + 1, t - Size, t + Size} {
			if n >= 0 && n < len(seen) && !seen[n] && w.Tiles[n] != ocean {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	for i := range w.Tiles {
		if !seen[i] {
			w.Tiles[i] = ocean
		}
	}
	w.StartX, w.StartY = (float64(c)+.5)*Tile, (float64(c)+.5)*Tile

	inland := func(x, y int) bool {
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				if w.At(x+dx, y+dy) == ocean {
					return false
				}
			}
		}
		return true
	}
	place := func(kind string, biome int, gap float64, far bool) {
		b := d.Biomes[biome]
		for try := 0; try < 4000; try++ {
			x, y := r.IntN(Size), r.IntN(Size)
			if w.At(x, y) != byte(biome+1) || !inland(x, y) || math.Hypot(float64(x-c), float64(y-c)) < 5 {
				continue
			}
			if far && try < 3000 && math.Hypot(float64(x-c), float64(y-c)) < Size*.27 {
				continue
			}
			ok := true
			for _, p := range w.Places {
				ok = ok && math.Hypot(float64(x-p.X), float64(y-p.Y)) >= gap
			}
			if !ok {
				continue
			}
			p := Place{ID: len(w.Places), Kind: kind, Biome: biome, X: x, Y: y}
			if kind == "castle" {
				p.Boss = b.Boss
				p.Name = b.Boss + "'s castle"
			} else {
				p.Name = b.Towns[r.IntN(len(b.Towns))]
			}
			w.Places = append(w.Places, p)
			return
		}
	}
	for i, b := range d.Biomes {
		if b.Boss != "" {
			place("castle", i, 12, true)
			place("capital", i, 12, false)
		}
		for range 5 {
			place("town", i, 9, false)
		}
	}
	// Dungeons come last, with luck of their own: worlds that were made before there were any keep the rest.
	r = rand.New(rand.NewPCG(seed, 8))
	for i, sites := range d.Sites {
		for n, k := range r.Perm(len(sites)) {
			if n == 7 {
				break
			}
			had := len(w.Places)
			if place("dungeon", i, 6, false); len(w.Places) > had {
				p := &w.Places[had]
				p.Type, p.Name = sites[k].Type, sites[k].Name
			}
		}
	}
	r = rand.New(rand.NewPCG(seed, 10))
	for i, sites := range d.Story {
		for _, x := range sites {
			if slices.ContainsFunc(w.Places, func(p Place) bool { return p.Type == x.Type }) {
				continue
			}
			had := len(w.Places)
			if x.Type == "Spawn" { // where one sets out
				w.Places = append(w.Places, Place{ID: had, Kind: "dungeon", Biome: i, X: c, Y: c})
			} else {
				place("dungeon", i, 4, false)
			}
			if len(w.Places) > had {
				w.Places[had].Type, w.Places[had].Name = x.Type, x.Name
			}
		}
	}
	return w
}
