package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/data"
)

const unit = 16 // the side of a tile

// floors looks for the tiles that Forge's floors are made of. What it returns is called
// when the packs were searched.
func (l *list) floors(dir string, f *finder) (func(least float64), error) {
	plane := forge.Open(data.Adventure(), "Shandalar")
	names, err := fs.Glob(data.Adventure(), "common/maps/map/*.tmx")
	if err != nil {
		return nil, err
	}
	more, err := fs.Glob(data.Adventure(), "common/maps/map/*/*.tmx")
	if err != nil {
		return nil, err
	}
	uses := map[string]map[int]int{}
	tints := data.Tints()
	for _, n := range append(names, more...) {
		fl, err := plane.Floor(strings.TrimPrefix(n, "common/"), tints)
		if err != nil {
			continue
		}
		for _, la := range fl.Layers {
			for _, c := range la {
				if c &^= forge.Flipped; c > 0 {
					t := fl.Tiles[c-1]
					if uses[t.Picture] == nil {
						uses[t.Picture] = map[int]int{}
					}
					uses[t.Picture][t.N]++
				}
			}
		}
	}
	where := map[string]string{}
	filepath.WalkDir(filepath.Join(dir, "forge-gui/res/adventure/common/maps"), func(p string, _ fs.DirEntry, _ error) error {
		where[filepath.Base(p)] = p
		return nil
	})
	l.Tiles = map[string]cleared{}
	found := map[string]map[int]*source{}
	flat1 := map[string]map[int]bool{}
	for n, cells := range uses {
		b, err := os.ReadFile(where[n])
		if err != nil {
			log.Printf("no picture %s", n)
			continue
		}
		m, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(dir, where[n])
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		l.Tiles[n] = cleared{Path: filepath.ToSlash(rel), Sum: hex.EncodeToString(sum[:])}
		o := flat(m)
		found[n], flat1[n] = map[int]*source{}, map[int]bool{}
		for c := range cells {
			s := &source{}
			found[n][c] = s
			t := o.cut(cell(m.Bounds(), c))
			f.look(t, s)
			flat1[n][c] = t.plain()
		}
	}
	return func(least float64) {
		for n, cells := range found {
			c := l.Tiles[n]
			all, ours, plain := 0, 0, 0
			for i, s := range cells {
				all += uses[n][i]
				switch {
				case s.share == 1 || s.share >= max(least, 0.9) && s.colors >= 5: // a tile says less than a figure
					ours += uses[n][i]
					c.Cells = append(c.Cells, i)
					if !slices.Contains(c.Packs, s.pack) {
						c.Packs = append(c.Packs, s.pack)
					}
				case flat1[n][i]:
					plain += uses[n][i]
				}
			}
			slices.Sort(c.Cells)
			slices.Sort(c.Packs)
			if l.Tiles[n] = c; len(c.Cells) == 0 {
				delete(l.Tiles, n)
			}
			log.Printf("%s: %d of %d tiles; of what is laid, %d%% cleared and %d%% of one color", n, len(c.Cells), len(cells), ours*100/all, plain*100/all)
		}
	}, nil
}

// plain tells that there is only one color, which needs no picture.
func (o pic) plain() bool {
	for _, c := range o.p {
		if c != o.p[0] {
			return false
		}
	}
	return true
}

func cell(b image.Rectangle, n int) [4]int {
	w := b.Dx() / unit
	return [4]int{n % w * unit, n / w * unit, unit, unit}
}

// fetchTiles puts the cleared tiles onto one picture, in rows of 64, and tells which are where.
func (l *list) fetchTiles(dir string) error {
	const row = 64
	out := struct {
		Img   string           `json:"img"`
		Row   int              `json:"row"`
		Cells map[string][]int `json:"cells"` // the place of the first one, then their numbers
	}{"tiles.png", row, map[string][]int{}}
	names := slices.Sorted(maps.Keys(l.Tiles))
	n := 0
	for _, k := range names {
		out.Cells[k] = append([]int{n}, l.Tiles[k].Cells...)
		n += len(l.Tiles[k].Cells)
	}
	o := image.NewNRGBA(image.Rect(0, 0, row*unit, (n+row-1)/row*unit))
	for _, k := range names {
		m, err := l.get(l.Tiles[k])
		if err != nil {
			return err
		}
		for i, c := range l.Tiles[k].Cells {
			at, r := out.Cells[k][0]+i, cell(m.Bounds(), c)
			to := image.Pt(at%row*unit, at/row*unit)
			draw.Draw(o, image.Rect(to.X, to.Y, to.X+unit, to.Y+unit), m, m.Bounds().Min.Add(image.Pt(r[0], r[1])), draw.Src)
		}
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, o); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, out.Img), b.Bytes(), 0o644); err != nil {
		return err
	}
	j, err := json.Marshal(out)
	if err != nil {
		return err
	}
	log.Printf("tiles: %d, %d KB", n, b.Len()/1024)
	return os.WriteFile(filepath.Join(dir, "tiles.json"), j, 0o644)
}
