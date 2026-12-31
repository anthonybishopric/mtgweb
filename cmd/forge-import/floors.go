package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// dungeonFolk adds the enemies that live in dungeons, and the decks that some have only there.
func dungeonFolk(res, adv string, k *decks, w *adventure.Data, add func(string) bool) {
	p := forge.Open(os.DirFS(filepath.Join(res, "adventure")), "Shandalar")
	w.Decks = map[string][]string{}
	seen, none := map[string]bool{}, []string{}
	if err := filepath.WalkDir(filepath.Join(adv, "maps", "map"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".tmx" {
			return err
		}
		name, _ := filepath.Rel(adv, path)
		f, err := p.Floor(filepath.ToSlash(name), nil)
		if err != nil {
			return err
		}
		for _, s := range f.Wrong {
			fmt.Printf("not valid JSON, left out: %s, %s\n", name, s)
		}
		for _, t := range f.Things {
			if t.Enemy != "" && !seen[t.Enemy] {
				if seen[t.Enemy] = true; !add(t.Enemy) {
					none = append(none, t.Enemy)
				}
			}
			if t.Deck != "" && w.Decks[t.Deck] == nil {
				if l, _ := k.load(filepath.Join(adv, t.Deck)); l != nil {
					w.Decks[t.Deck] = l
				}
			}
		}
		return nil
	}); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("dungeons: %d kinds of enemies, not known: %q\n", len(seen), none)
}

// tints keeps the average colour of every tile that dungeons are made of, so that they
// can be shown without Forge's pictures.
func tints(out, adv string) {
	all := map[string][]byte{}
	if err := filepath.WalkDir(filepath.Join(adv, "maps"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".tsx" {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, src, ok := strings.Cut(string(b), `<image source="`)
		src, _, _ = strings.Cut(src, `"`)
		if !ok || all[filepath.Base(src)] != nil {
			return nil
		}
		file, err := os.Open(filepath.Join(filepath.Dir(path), src))
		if err != nil {
			fmt.Println("tints:", err)
			return nil
		}
		defer file.Close()
		img, _, err := image.Decode(file)
		if err != nil {
			return err
		}
		r := img.Bounds()
		var l []byte
		for y := r.Min.Y; y+16 <= r.Max.Y; y += 16 {
			for x := r.Min.X; x+16 <= r.Max.X; x += 16 {
				var sum [4]uint64
				for i := range 256 {
					cr, cg, cb, ca := img.At(x+i%16, y+i/16).RGBA() // times how much there is
					sum[0], sum[1], sum[2], sum[3] = sum[0]+uint64(cr), sum[1]+uint64(cg), sum[2]+uint64(cb), sum[3]+uint64(ca)
				}
				c := [4]byte{3: byte(sum[3] / 256 >> 8)}
				if sum[3] > 0 {
					for i := range 3 {
						c[i] = byte(sum[i] * 255 / sum[3])
					}
				}
				l = append(l, c[:]...)
			}
		}
		all[filepath.Base(src)] = l
		return nil
	}); err != nil {
		log.Fatal(err)
	}
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err := json.NewEncoder(z).Encode(all); err != nil {
		log.Fatal(err)
	}
	z.Close()
	write(filepath.Join(out, "data", "tints.json.gz"), b.Bytes())
	fmt.Printf("tints: %d pictures, %d kB\n", len(all), b.Len()/1000)
}
