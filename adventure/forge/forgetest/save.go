// Package forgetest writes small saved games as Forge does, for tests: real ones
// belong to somebody.
package forgetest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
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
func Save(title string, player map[string]any) []byte {
	p := map[string][]byte{}
	for k, v := range player {
		p[k] = value(v)
	}
	o := stream().put(byte(0x73)).class("forge.adventure.world.WorldSaveHeader", 3, "Lname", "Lpreview", "LsaveDate").put(none)
	o.put(byte(0x77), byte(len(title)+2), title, none, end) // which leaves its fields out
	o.saveData(map[string][]byte{"player": stream().saveData(p).Bytes()})
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	z.Write(o.Bytes())
	z.Close()
	return b.Bytes()
}
