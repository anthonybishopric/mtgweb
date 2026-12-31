package forge

import (
	"encoding/binary"
	"math"
	"math/bits"
	"strconv"
)

// World is the land of a saved game. Its rows go from north to south.
type World struct {
	W, H   int
	Tiles  []byte // see the constants below
	Places []Place
	Seed   int
	X, Y   float64 // where the player stands, in units from the north-west
	// What was done at each place, and the scenery, as in the file.
	Changes, Objects []byte
}

// A tile is the number of its land, which is that of the biome in world.json; the sea is 0.
const (
	Land  = 0x07
	Road  = 0x08
	Solid = 0x10 // nobody can walk there
	Built = 0x20 // part of a structure, such as a forest or a lake
)

// Unit is how many units a tile has.
const Unit = 16

// Place is a point of interest. Its position is that of its south-west corner.
type Place struct {
	Name, Label string // as in points_of_interest.json, and as the player sees it
	X, Y, W, H  float64
	Sprite      int
	Active      bool
}

// Kinds are what points of interest are, by name: town, capital, castle, cave, dungeon and others.
func (p *Plane) Kinds() (map[string]string, error) {
	var l []struct{ Name, Type string }
	err := p.JSON("world/points_of_interest.json", &l)
	out := map[string]string{}
	for _, x := range l {
		out[x.Name] = x.Type
	}
	return out, err
}

func (v values) floats(k string, n int) []float64 {
	b, out := v.bytes(k, 4*n), make([]float64, n)
	for i := range out {
		if f := float64(math.Float32frombits(binary.BigEndian.Uint32(b[4*i:]))); !math.IsNaN(f) && !math.IsInf(f, 0) {
			out[i] = f
		}
	}
	return out
}

// sub is a map of values within another.
func (v values) sub(k string) values {
	if l, err := readJava(v[k]); err == nil && len(l) > 0 {
		return saveData(l[0])
	}
	return nil
}

const maxSide, maxPlaces = 1000, 5000

// readWorld reads the land. A save without one that makes sense has none.
func readWorld(raw, changes []byte, player values) *World {
	l, err := readJava(raw)
	if err != nil || len(l) == 0 {
		return nil
	}
	v := saveData(l[0])
	w := &World{W: v.int("width"), H: v.int("height"), Changes: changes, Objects: v["mapObjectIds"]}
	if w.W < 10 || w.H < 10 || w.W > maxSide || w.H > maxSide {
		return nil
	}
	w.Seed = int(binary.BigEndian.Uint64(v.bytes("seed", 8)))
	w.Tiles = make([]byte, w.W*w.H)
	biomes, terrain := v.list("biomeMap"), v.list("terrainMap")
	if len(biomes) != w.W || len(terrain) != w.W {
		return nil
	}
	for x := range w.W {
		b, _ := biomes[x].([]any)
		t, _ := terrain[x].([]any)
		if len(b) != w.H || len(t) != w.H {
			return nil
		}
		for y := range w.H {
			lands, _ := b[y].(int)
			what, _ := t[y].(int)
			// Lands overlap, and the last one is seen. The bit after them is the road.
			o := byte(bits.Len8(uint8(lands)&0x7F)) - 1
			if lands&0x7F == 0 {
				o = 0
			}
			if lands&0x80 != 0 {
				o |= Road
			}
			if uint32(what)&(1<<31) != 0 {
				o |= Solid
			}
			if uint32(what)&(1<<30) != 0 {
				o |= Built
			}
			w.Tiles[y*w.W+x] = o
		}
	}
	south := float64(w.H * Unit)
	pois := v.sub("mapPoiIds")
	for x := range min(max(pois.int("numberOfChunksX"), 0), 200) {
		for y := range min(max(pois.int("numberOfChunksY"), 0), 200) {
			at := "mapObjects[" + strconv.Itoa(x) + "][" + strconv.Itoa(y) + "]"
			for i := range min(max(pois.int(at), 0), 100) {
				o := pois.sub(at + "[" + strconv.Itoa(i) + "]")
				if o == nil || len(w.Places) == maxPlaces {
					continue
				}
				r := o.floats("rectangle", 4)
				p := Place{Name: o.text("name"), Label: o.text("displayName"), X: r[0], Y: south - r[1], W: r[2], H: r[3], Sprite: o.int("spriteIndex"), Active: o["active"] == nil || o.bool("active")}
				if p.Label == "" {
					p.Label = p.Name
				}
				w.Places = append(w.Places, p)
			}
		}
	}
	w.X, w.Y = player.floats("worldPosX", 1)[0], south-player.floats("worldPosY", 1)[0]
	return w
}
