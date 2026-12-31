package main

import (
	"archive/zip"
	"bytes"
	"hash/fnv"
	"image"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// A pic is a picture with every pixel either solid or empty (0).
type pic struct {
	w, h int
	p    []uint32
}

func flat(m image.Image) pic {
	b := m.Bounds()
	o := pic{b.Dx(), b.Dy(), make([]uint32, b.Dx()*b.Dy())}
	for y := range o.h {
		for x := range o.w {
			r, g, bl, a := m.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a == 0xffff { // a shadow, half clear, says nothing
				o.p[y*o.w+x] = 0xff000000 | r>>8<<16 | g>>8<<8 | bl>>8
			}
		}
	}
	return o
}

func (o pic) cut(r [4]int) pic {
	n := pic{r[2], r[3], make([]uint32, r[2]*r[3])}
	for y := range r[3] {
		for x := range r[2] {
			if r[0]+x >= 0 && r[0]+x < o.w && r[1]+y >= 0 && r[1]+y < o.h {
				n.p[y*n.w+x] = o.p[(r[1]+y)*o.w+r[0]+x]
			}
		}
	}
	return n
}

func (o pic) flip() pic {
	n := pic{o.w, o.h, make([]uint32, len(o.p))}
	for i, c := range o.p {
		n.p[i/o.w*o.w+o.w-1-i%o.w] = c
	}
	return n
}

const probe = 6 // the side of the window by which a picture is looked up

// A want is a picture whose source is looked for: all of its pixels, together, in one picture of a pack.
type want struct {
	o     pic
	x, y  int // where its most telling window is
	found *source
}

type finder struct {
	by   map[uint64][]want
	seen map[uint64]bool // pictures of the packs, many of which come several times
}

// window reads a window as the pattern of its colors, so that a picture is also known with other colors.
func (o pic) window(x, y int) (h uint64, colors int, solid bool) {
	h = 1469598103934665603
	var cs [probe * probe]uint32
	for j := range probe {
	next:
		for i := range probe {
			c := o.p[(y+j)*o.w+x+i]
			if c == 0 {
				return 0, 0, false
			}
			for n, k := range cs[:colors] {
				if k == c {
					h = (h ^ uint64(n)) * 1099511628211
					continue next
				}
			}
			h = (h ^ uint64(colors)) * 1099511628211
			cs[colors] = c
			colors++
		}
	}
	return h, colors, true
}

// A source tells where a picture is from, and how much of it is found there.
type source struct {
	mu     sync.Mutex
	pack   string
	share  float64
	colors int // of the original
}

func (s *source) offer(pack string, share float64, colors int) {
	s.mu.Lock()
	if share > s.share {
		s.pack, s.share, s.colors = pack, share, colors
	}
	s.mu.Unlock()
}

// look asks for the source of a picture, by its most telling windows. Pictures without a window of
// four colors say too little to be told apart, and are never found.
func (f *finder) look(o pic, found *source) {
	type at struct {
		x, y, n int
		h       uint64
	}
	for _, v := range []pic{o, o.flip()} {
		var ws []at
		for y := 0; y+probe <= v.h; y++ {
			for x := 0; x+probe <= v.w; x++ {
				if h, n, ok := v.window(x, y); ok && n > 3 {
					ws = append(ws, at{x, y, n, h})
				}
			}
		}
		sort.SliceStable(ws, func(a, b int) bool { return ws[a].n > ws[b].n })
		var took []at
		for _, w := range ws {
			near := false
			for _, t := range took {
				near = near || max(t.x-w.x, w.x-t.x) < 3 && max(t.y-w.y, w.y-t.y) < 3
			}
			if !near && len(took) < 12 {
				took = append(took, w)
				f.by[w.h] = append(f.by[w.h], want{v, w.x, w.y, found})
			}
		}
	}
}

func (f *finder) search(o pic, from string) {
	h := fnv.New64a()
	for _, c := range o.p {
		h.Write([]byte{byte(c), byte(c >> 8), byte(c >> 16), byte(c >> 24)})
	}
	k := h.Sum64() ^ uint64(o.w)
	if f.seen[k] {
		return
	}
	f.seen[k] = true
	n := runtime.NumCPU()
	var wg sync.WaitGroup
	for part := range n {
		wg.Go(func() {
			for y := part; y+probe <= o.h; y += n {
				run := 0 // solid pixels in the top row so far; most of a picture is empty
				for x := range o.w {
					if o.p[y*o.w+x] == 0 {
						run = 0
						continue
					}
					if run++; run < probe {
						continue
					}
					h, colors, ok := o.window(x-probe+1, y)
					if !ok || colors < 4 {
						continue
					}
					for _, w := range f.by[h] {
						share, colors := o.share(w.o, x-probe+1-w.x, y-w.y)
						w.found.offer(from, share, colors)
					}
				}
			}
		})
	}
	wg.Wait()
}

// share tells how much of n is at that place in o, either as it is or with each color changed for
// another one throughout. There have to be enough pixels for each color to tell that from chance.
func (o pic) share(n pic, x, y int) (share float64, colors int) {
	to := map[[2]uint32]int{}
	solid := 0
	for i, c := range n.p {
		if c == 0 {
			continue
		}
		solid++
		a, b := x+i%n.w, y+i/n.w
		if a >= 0 && b >= 0 && a < o.w && b < o.h && o.p[b*o.w+a] != 0 {
			to[[2]uint32{o.p[b*o.w+a], c}]++
		}
	}
	best := map[uint32]int{}
	for k, n := range to {
		best[k[0]] = max(best[k[0]], n)
	}
	sum := 0
	for _, n := range best {
		sum += n
	}
	if solid < 6*len(best) {
		return 0, 0
	}
	return float64(sum) / float64(solid), len(best)
}

// each goes through the pictures in a file, also those inside of an archive.
func each(b []byte, f func(pic)) {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG")):
		if m, err := png.Decode(bytes.NewReader(b)); err == nil {
			f(flat(m))
		}
	case bytes.HasPrefix(b, []byte("GIF8")):
		if g, err := gif.DecodeAll(bytes.NewReader(b)); err == nil {
			for _, m := range g.Image {
				f(flat(m))
			}
		}
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return
		}
		for _, e := range z.File {
			if r, err := e.Open(); err == nil && !strings.Contains(e.Name, "__MACOSX") {
				c, _ := io.ReadAll(io.LimitReader(r, 64<<20))
				r.Close()
				each(c, f)
			}
		}
	}
}

// packs searches the packs, each a directory in dir, in the order of their names.
func (f *finder) packs(dir string, use func(string) bool) error {
	ds, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	sort.Slice(ds, func(a, b int) bool { return ds[a].Name() < ds[b].Name() })
	for _, d := range ds {
		if !use(d.Name()) {
			continue
		}
		fs, _ := filepath.Glob(filepath.Join(dir, d.Name(), "*"))
		for _, p := range fs {
			if b, err := os.ReadFile(p); err == nil {
				each(b, func(o pic) { f.search(o, d.Name()) })
			}
		}
	}
	return nil
}
