// Package forgetest writes small saved games as Forge does, for tests: real ones
// belong to somebody.
package forgetest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"math"
	"strconv"
)

type out struct{ bytes.Buffer }

func (o *out) put(v ...any) *out {
	for _, x := range v {
		if s, ok := x.(string); ok { // as Java writes them
			binary.Write(o, binary.BigEndian, uint16(len(s)))
			o.WriteString(s)
		} else {
			binary.Write(o, binary.BigEndian, x)
		}
	}
	return o
}

func stream() *out { return new(out).put(uint32(0xACED0005)) }

// block is a stream of plain data.
func block(b []byte) []byte {
	return stream().put(byte(0x77), byte(len(b)), b).Bytes()
}

const none, end = byte(0x70), byte(0x78)

// class begins an object of a class with fields, given as a kind and a name each.
func (o *out) class(name string, flags byte, fields ...string) *out {
	o.put(byte(0x72), name, uint64(1), flags, uint16(len(fields)))
	for _, f := range fields {
		o.put(f[0], f[1:])
		if f[0] == 'L' || f[0] == '[' {
			o.put(byte(0x74), "Ljava/lang/Object;")
		}
	}
	return o.put(end)
}

// Item is an item of the inventory, made of what the tests need.
type Item struct {
	ID         int64
	Name, Slot string
}

// value writes one value into a stream of its own.
func value(v any) []byte {
	switch v := v.(type) {
	case int:
		return block(binary.BigEndian.AppendUint32(nil, uint32(v)))
	case bool:
		return block([]byte{map[bool]byte{true: 1}[v]})
	case string:
		return block(new(out).put(v).Bytes())
	case []byte: // a stream that is ready
		return v
	case [][]int64: // as Forge has its maps, of long or, with the first number -1, of int
		return grid(v, 'J')
	case [][]int32:
		w := make([][]int64, len(v))
		for i := range v {
			for _, n := range v[i] {
				w[i] = append(w[i], int64(n))
			}
		}
		return grid(w, 'I')
	case []float32:
		var b []byte
		for _, f := range v {
			b = binary.BigEndian.AppendUint32(b, math.Float32bits(f))
		}
		return block(b)
	case int64:
		return block(binary.BigEndian.AppendUint64(nil, uint64(v)))
	case []string:
		o := stream().put(byte(0x75)).class("[Ljava.lang.String;", 2).put(none, uint32(len(v)))
		for _, s := range v {
			o.put(byte(0x74), s)
		}
		return o.Bytes()
	case []int64:
		o := stream().put(byte(0x75)).class("[Ljava.lang.Long;", 2).put(none, uint32(len(v)))
		for _, n := range v {
			o.put(byte(0x73)).class("java.lang.Long", 2, "Jvalue").class2("java.lang.Number").put(uint64(n))
		}
		return o.Bytes()
	case []Item:
		o := stream().put(byte(0x75)).class("[Lforge.adventure.data.ItemData;", 2).put(none, uint32(len(v)))
		for _, x := range v {
			o.put(byte(0x73)).class("forge.adventure.data.ItemData", 2, "ZisCracked", "LequipmentSlot", "LlongID", "Lname").put(none)
			o.put(false, byte(0x74), x.Slot)
			o.put(byte(0x73)).class("java.lang.Long", 2, "Jvalue").class2("java.lang.Number").put(uint64(x.ID))
			o.put(byte(0x74), x.Name)
		}
		return o.Bytes()
	}
	panic("no such value")
}

func grid(v [][]int64, kind byte) []byte {
	o := stream().put(byte(0x75)).class("[["+string(kind), 2).put(none, uint32(len(v)))
	for _, row := range v {
		o.put(byte(0x75)).class("["+string(kind), 2).put(none, uint32(len(row)))
		for _, n := range row {
			if kind == 'J' {
				o.put(uint64(n))
			} else {
				o.put(uint32(n))
			}
		}
	}
	return o.Bytes()
}

// Values is a map of values, to be one of another.
func Values(m map[string]any) []byte {
	p := map[string][]byte{}
	for k, v := range m {
		p[k] = value(v)
	}
	return stream().saveData(p).Bytes()
}

// Place is a point of interest for World.
type Place struct {
	Name, Label string
	X, Y        float32 // from the south-west, in units
}

// World is a small square world: the sea around, plains to the north and forest to the
// south, with a road between them and a mountain nobody can climb at 5, 5.
func World(size int, places ...Place) []byte {
	lands, terrain := make([][]int64, size), make([][]int32, size)
	for x := range size {
		lands[x], terrain[x] = make([]int64, size), make([]int32, size)
		for y := range size {
			switch {
			case x < 3 || y < 3 || x >= size-3 || y >= size-3:
				lands[x][y], terrain[x][y] = 1, math.MinInt32
			case y == size/2:
				lands[x][y] = 1 | 4 | 64 | 128
			case y < size/2:
				lands[x][y] = 1 | 4
			default:
				lands[x][y] = 1 | 64
			}
		}
	}
	terrain[5][5] = math.MinInt32 | 1<<30 | 3
	pois := map[string]any{"numberOfChunksX": 1, "numberOfChunksY": 1, "mapObjects[0][0]": len(places)}
	for i, p := range places {
		pois["mapObjects[0][0]["+strconv.Itoa(i)+"]"] = Values(map[string]any{"name": p.Name, "displayName": p.Label, "rectangle": []float32{p.X, p.Y, 48, 48}, "spriteIndex": 0, "active": true})
	}
	return Values(map[string]any{"width": size, "height": size, "seed": int64(77), "biomeMap": lands, "terrainMap": terrain, "mapPoiIds": Values(pois)})
}

// class2 is a class above the last one, with nothing in it and nothing above.
func (o *out) class2(name string) *out { return o.class(name, 2).put(none) }

// saveData is a map of names to values in streams of their own.
func (o *out) saveData(m map[string][]byte) *out {
	o.put(byte(0x73)).class("forge.adventure.util.SaveFileData", 2)
	o.class("java.util.HashMap", 3, "FloadFactor", "Ithreshold").put(none)
	o.put(float32(.75), uint32(12), byte(0x77), byte(8), uint32(16), uint32(len(m)))
	for k, v := range m {
		o.put(byte(0x74), k, byte(0x75)).class("[B", 2).put(none, uint32(len(v)), v)
	}
	return o.put(end)
}

// Save is a file with the player's values by the names that Forge uses.
func Save(title string, player map[string]any, world ...[]byte) []byte {
	p := map[string][]byte{}
	for k, v := range player {
		p[k] = value(v)
	}
	o := stream().put(byte(0x73)).class("forge.adventure.world.WorldSaveHeader", 3, "Lname", "Lpreview", "LsaveDate").put(none)
	o.put(byte(0x77), byte(len(title)+2), title, none, end) // which leaves its fields out
	all := map[string][]byte{"player": stream().saveData(p).Bytes()}
	if len(world) > 0 {
		all["world"] = world[0]
	}
	o.saveData(all)
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write(o.Bytes())
	z.Close()
	return b.Bytes()
}
