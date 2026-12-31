// Package forge reads the files of Forge's adventure mode as Forge writes them.
package forge

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf16"
)

// Forge saves with Java's object serialization. This reads any such stream without
// knowing the classes, which describe themselves: an object is its fields by name.
// Nothing in it is ever run, so a file from anybody is only data.

// Object is an instance of a Java class.
type Object struct {
	Class  string
	Fields map[string]any
	Extra  []any // what the class has written itself, bytes as []byte
}

// Enum is a constant of a Java enum.
type Enum struct{ Class, Name string }

type class struct {
	name   string
	flags  byte
	fields []field
	super  *class
}

type field struct {
	kind byte
	name string
}

// bare are classes that write everything themselves and leave out their fields,
// which the stream does not say.
var bare = map[string]bool{"forge.adventure.world.WorldSaveHeader": true}

const maxDepth = 400

type javaReader struct {
	b     []byte
	at    int
	refs  []any
	depth int
}

type endOfBlock struct{}

var errJava = errors.New("this is not a file that Java has written")

// readJava reads all objects of a stream. Bytes between them come as []byte.
func readJava(b []byte) (out []any, err error) {
	r := &javaReader{b: b}
	defer func() {
		if e := recover(); e != nil {
			var ok bool
			if err, ok = e.(error); !ok {
				panic(e)
			}
			err = fmt.Errorf("at byte %d: %w", r.at, err)
		}
	}()
	if r.u32() != 0xACED0005 {
		return nil, errJava
	}
	for r.at < len(b) {
		out = append(out, r.item())
	}
	return out, nil
}

func (r *javaReader) take(n int) []byte {
	if n < 0 || n > len(r.b)-r.at {
		panic(errors.New("the file ends too early"))
	}
	r.at += n
	return r.b[r.at-n : r.at]
}

func (r *javaReader) u8() byte    { return r.take(1)[0] }
func (r *javaReader) u16() int    { return int(binary.BigEndian.Uint16(r.take(2))) }
func (r *javaReader) u32() uint32 { return binary.BigEndian.Uint32(r.take(4)) }
func (r *javaReader) u64() uint64 { return binary.BigEndian.Uint64(r.take(8)) }
func (r *javaReader) utf() string { return javaText(r.take(r.u16())) }

// javaText reads Java's own kind of UTF-8, which has each half of a surrogate pair by itself.
func javaText(b []byte) string {
	plain := true
	for _, c := range b {
		plain = plain && c < 0x80
	}
	if plain {
		return string(b)
	}
	var u []uint16
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c < 0x80:
			u = append(u, uint16(c))
			i++
		case c>>5 == 6 && i+1 < len(b):
			u = append(u, uint16(c&31)<<6|uint16(b[i+1]&63))
			i += 2
		case c>>4 == 14 && i+2 < len(b):
			u = append(u, uint16(c&15)<<12|uint16(b[i+1]&63)<<6|uint16(b[i+2]&63))
			i += 3
		default:
			panic(errJava)
		}
	}
	return string(utf16.Decode(u))
}

func (r *javaReader) ref(v any) int {
	r.refs = append(r.refs, v)
	return len(r.refs) - 1
}

func (r *javaReader) back() any {
	i := int(r.u32()) - 0x7E0000
	if i < 0 || i >= len(r.refs) {
		panic(errJava)
	}
	return r.refs[i]
}

// item reads the next thing, whatever it is.
func (r *javaReader) item() any {
	if r.depth++; r.depth > maxDepth {
		panic(errors.New("it is nested too deeply"))
	}
	defer func() { r.depth-- }()
	switch t := r.u8(); t {
	case 0x70:
		return nil
	case 0x71:
		return r.back()
	case 0x72, 0x7D:
		r.at--
		return r.class()
	case 0x73:
		return r.object()
	case 0x74:
		i := r.ref(nil)
		s := r.utf()
		r.refs[i] = s
		return s
	case 0x7C:
		i := r.ref(nil)
		n := r.u64()
		if n > uint64(len(r.b)) {
			panic(errJava)
		}
		s := javaText(r.take(int(n)))
		r.refs[i] = s
		return s
	case 0x75:
		return r.array()
	case 0x76:
		c := r.class()
		r.ref(c)
		return c
	case 0x77:
		return r.take(int(r.u8()))
	case 0x7A:
		return r.take(int(r.u32()))
	case 0x78:
		return endOfBlock{}
	case 0x7E:
		c := r.class()
		i := r.ref(nil)
		name, _ := r.item().(string)
		e := Enum{Name: name}
		if c != nil {
			e.Class = c.name
		}
		r.refs[i] = e
		return e
	default:
		panic(fmt.Errorf("%w (%#x)", errJava, t))
	}
}

func (r *javaReader) class() *class {
	switch t := r.u8(); t {
	case 0x70:
		return nil
	case 0x71:
		c, ok := r.back().(*class)
		if !ok {
			panic(errJava)
		}
		return c
	case 0x72:
		c := &class{name: r.utf()}
		r.u64() // its version
		r.ref(c)
		c.flags = r.u8()
		for range r.u16() {
			f := field{kind: r.u8(), name: r.utf()}
			if f.kind == 'L' || f.kind == '[' {
				r.item() // the name of its type
			}
			c.fields = append(c.fields, f)
		}
		r.rest()
		c.super = r.class()
		for s, n := c.super, 0; s != nil; s = s.super {
			if n++; n > 100 || s == c {
				panic(errJava)
			}
		}
		return c
	default:
		panic(fmt.Errorf("%w (%#x for a class)", errJava, t))
	}
}

// rest reads what a class has added, up to the mark that ends it.
func (r *javaReader) rest() (out []any) {
	for {
		v := r.item()
		if _, ok := v.(endOfBlock); ok {
			return out
		}
		out = append(out, v)
	}
}

func (r *javaReader) object() any {
	c := r.class()
	if c == nil {
		panic(errJava)
	}
	o := &Object{Class: c.name, Fields: map[string]any{}}
	r.ref(o)
	var line []*class // the topmost first
	for x := c; x != nil; x = x.super {
		line = append([]*class{x}, line...)
	}
	for _, x := range line {
		if x.flags&4 != 0 { // it writes itself, and only newer streams say where that ends
			if x.flags&8 == 0 {
				panic(errJava)
			}
			o.Extra = append(o.Extra, r.rest()...)
			continue
		}
		if !bare[x.name] {
			for _, f := range x.fields {
				o.Fields[f.name] = r.value(f.kind)
			}
		}
		if x.flags&1 != 0 {
			o.Extra = append(o.Extra, r.rest()...)
		}
	}
	return o
}

func (r *javaReader) value(kind byte) any {
	switch kind {
	case 'B':
		return int(int8(r.u8()))
	case 'C':
		return r.u16()
	case 'S':
		return int(int16(r.u16()))
	case 'I':
		return int(int32(r.u32()))
	case 'J':
		return int(r.u64())
	case 'F':
		return float64(math.Float32frombits(r.u32()))
	case 'D':
		return math.Float64frombits(r.u64())
	case 'Z':
		return r.u8() != 0
	case 'L', '[':
		return r.item()
	}
	panic(errJava)
}

// array reads one as []byte or []any.
func (r *javaReader) array() any {
	c := r.class()
	if c == nil || len(c.name) < 2 {
		panic(errJava)
	}
	i := r.ref(nil)
	n := int(int32(r.u32()))
	if n < 0 || n > len(r.b)-r.at { // everything takes a byte at least
		panic(errJava)
	}
	if c.name[1] == 'B' {
		b := r.take(n)
		r.refs[i] = b
		return b
	}
	out := make([]any, n)
	r.refs[i] = out
	for k := range out {
		out[k] = r.value(c.name[1])
	}
	return out
}

// plain unwraps what is a value of its own in Java: numbers in boxes, lists and maps.
func plain(v any) any {
	o, ok := v.(*Object)
	if !ok {
		return v
	}
	switch o.Class {
	case "java.lang.Integer", "java.lang.Long", "java.lang.Byte", "java.lang.Short", "java.lang.Float", "java.lang.Double", "java.lang.Boolean":
		return o.Fields["value"]
	case "java.util.ArrayList":
		if len(o.Extra) > 0 {
			return o.Extra[1:]
		}
	}
	return v
}
