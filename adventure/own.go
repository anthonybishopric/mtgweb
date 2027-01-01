package adventure

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// lands are the names that Forge's places begin with, in the order of the biomes.
var lands = []string{"Waste", "Plains", "Island", "Swamp", "Mountain", "Forest"}
var colorNames = []string{"", "White", "Blue", "Black", "Red", "Green"}

// FromForge makes a world of the one in a saved game: the same land, roads and places.
func FromForge(d *Data, f *forge.World, kinds map[string]string) *World {
	w := &World{Size: max(f.W, f.H), Forge: f.Seed}
	w.Tiles = make([]byte, w.Size*w.Size)
	for y := range f.H {
		copy(w.Tiles[y*w.Size:], f.Tiles[y*f.W:(y+1)*f.W])
	}
	for i, t := range w.Tiles {
		if int(t&forge.Land) > len(d.Biomes) {
			w.Tiles[i] = t&^forge.Land | 1
		}
	}
	for i, x := range f.Places {
		p := Place{ID: i, Name: x.Label, Type: x.Name, X: int((x.X + x.W/2) / Tile), Y: int((x.Y - 12) / Tile), Sprite: x.Sprite, Hidden: !x.Active}
		switch k := kinds[x.Name]; k {
		case "town", "capital":
			p.Kind = k
		default:
			p.Kind = "dungeon"
		}
		if n := w.Land(p.X, p.Y); n > 0 {
			p.Biome = n - 1
		}
		first, _, _ := strings.Cut(x.Name, " ")
		for b := range d.Biomes {
			if first == lands[b] && p.Kind != "dungeon" {
				p.Biome = b
			}
			if b > 0 && x.Name == colorNames[b]+" Castle" && d.Biomes[b].Boss != "" {
				p.Kind, p.Biome, p.Boss = "castle", b, d.Biomes[b].Boss
			}
		}
		if x.Name == "Spawn" {
			w.StartX, w.StartY = w.near((float64(p.X)+.5)*Tile, (float64(p.Y)+1.5)*Tile)
		}
		w.Places = append(w.Places, p)
	}
	if w.StartX == 0 {
		w.StartX, w.StartY = w.near(float64(w.Size*Tile)/2, float64(w.Size*Tile)/2)
	}
	return w
}

// Name gives the towns of a new world names, each only once as long as there are enough.
func Name(d *Data, f *forge.World, r *rand.Rand) {
	left := make([][]string, len(d.Biomes))
	for i := range f.Places {
		p := &f.Places[i]
		if p.Label != "" {
			continue
		}
		b := int(f.Tiles[int((p.Y-12)/Tile)*f.W+int((p.X+p.W/2)/Tile)]&forge.Land) - 1
		if b < 0 || b >= len(d.Biomes) || len(d.Biomes[b].Towns) == 0 {
			p.Label = p.Name
			continue
		}
		if len(left[b]) == 0 {
			left[b] = slices.Clone(d.Biomes[b].Towns)
			r.Shuffle(len(left[b]), func(i, j int) { left[b][i], left[b][j] = left[b][j], left[b][i] })
		}
		p.Label, left[b] = left[b][0], left[b][1:]
	}
}

// near is the closest position to x, y where somebody can stand.
func (w *World) near(x, y float64) (float64, float64) {
	if w.Walkable(x, y) {
		return x, y
	}
	tx, ty := int(x)/Tile, int(y)/Tile
	best, bx, by := math.Inf(1), x, y
	for r := 1; r < w.Size && math.IsInf(best, 1); r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if max(dx, -dx, dy, -dy) != r {
					continue
				}
				px, py := (float64(tx+dx)+.5)*Tile, (float64(ty+dy)+.5)*Tile
				if h := math.Hypot(px-x, py-y); h < best && w.Walkable(px, py) {
					best, bx, by = h, px, py
				}
			}
		}
	}
	return bx, by
}
