// Command sprites puts the pictures of the adventure into web/forge-art/, which the
// server contains when it is built. The pictures are not in this repository, because
// their licenses do not allow them to be passed on by themselves (see NOTICE.md).
//
//	sprites                            downloads the finished pictures, if ART_TOKEN may read our
//	                                   private repository, or else fetches from Forge what
//	                                   data/art.json clears
//	sprites -packs PACKS               puts the finished pictures together, with those of our own
//	                                   choice ("extra") from the packs
//	sprites -pin COMMIT                notes in data/art.json which commit of the private
//	                                   repository has the pictures that are in web/forge-art/
//	sprites -clear PACKS -forge FORGE  writes what data/art.json clears anew
//
// Forge does not say where each picture is from. To clear one, it has to be found in
// one of the packs that artists offer: PACKS holds a directory for each pack that
// data/art.json names under "packs", with what was downloaded from the artist's page.
// The rest is left out, and the page draws plain shapes instead.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type frames map[string][][4]int // x, y, width, height by animation

// A pack is a source of pictures whose license was read and asks for no more than credit.
type pack struct {
	Artist  string `json:"artist"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	License string `json:"license"`
}

type list struct {
	Forge  string             `json:"forge"` // the commit that the pictures are from
	Packs  map[string]pack    `json:"packs"`
	Sheets map[string]cleared `json:"sheets"`
	Tiles  map[string]cleared `json:"tiles"` // what floors are made of, by the name of the picture
	Extra  map[string]cleared `json:"extra"` // other pictures for sheets of Forge that are not cleared; the path is in the pack
	Like   map[string]string  `json:"like"`  // the sheet that stands in for one that is not cleared
	Art    store              `json:"art"`
}

type cleared struct {
	Path   string   `json:"path"` // in Forge
	Sum    string   `json:"sha256"`
	Packs  []string `json:"packs"`
	Frames frames   `json:"frames,omitempty"`
	Cells  []int    `json:"cells,omitempty"` // tiles, counted from the left and then downwards
}

// A sheet is an entry of atlas.json, which the page reads.
type sheet struct {
	Img    string `json:"img"`
	Path   string `json:"path,omitempty"`
	Frames frames `json:"f"`
}

func main() {
	log.SetFlags(0)
	packs := flag.String("clear", "", "folder with the artists' packs: find out which pictures are theirs")
	forge := flag.String("forge", "", "path to a Forge checkout, with -clear")
	least := flag.Float64("share", 0.8, "with -clear, how much of a picture has to be the artist's; the licenses allow changes")
	from := flag.String("packs", "", "folder with the artists' packs: put the finished pictures together")
	commit := flag.String("pin", "", "commit of the private repository that has the pictures in web/forge-art")
	flag.Parse()
	const file = "data/art.json"
	var l list
	b, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		log.Fatal(err)
	}
	dir := filepath.Join("web", "forge-art")
	if *packs != "" || *commit != "" {
		if *packs != "" {
			err = l.clear(*packs, *forge, *least)
		} else {
			err = l.Art.pin(*commit, dir)
		}
		if err != nil {
			log.Fatal(err)
		}
		b, err := json.Marshal(l)
		if err != nil {
			log.Fatal(err)
		}
		var o bytes.Buffer
		json.Indent(&o, b, "", " ")
		if err := os.WriteFile(file, compact(o.Bytes()), 0o644); err != nil {
			log.Fatal(err)
		}
		return
	}
	if token := os.Getenv("ART_TOKEN"); token != "" && *from == "" {
		err := l.Art.download("https://raw.githubusercontent.com", token, dir)
		if err == nil {
			log.Printf("sprites: %d files of %s", len(l.Art.Files), l.Art.Repo)
			return
		}
		log.Printf("ART_TOKEN did not get the finished pictures, so they are fetched from Forge, which has fewer: %v", err)
	}
	if err := l.fetch(dir, *from); err != nil {
		log.Fatal(err)
	}
}

// compact puts each picture's four numbers on one line, to keep changes readable.
func compact(b []byte) []byte {
	var o bytes.Buffer
	depth := 0
	for _, l := range bytes.Split(b, []byte("\n")) {
		t := bytes.TrimSpace(l)
		open, shut := bytes.HasSuffix(t, []byte("[")), bytes.HasPrefix(t, []byte("]"))
		if depth == 0 {
			o.Write(l)
		} else {
			o.Write(t)
		}
		if open {
			depth++
		}
		if shut {
			depth--
		}
		if depth == 0 {
			o.WriteByte('\n')
		}
	}
	return append(bytes.TrimRight(o.Bytes(), "\n"), '\n')
}

// used are the pictures that the page draws: people standing and walking, scenery and buildings.
func used(sheet, anim string) bool {
	return sheet == "decor" || strings.HasPrefix(sheet, "buildings") || strings.HasPrefix(anim, "Idle") || strings.HasPrefix(anim, "Walk")
}

func (l *list) clear(packs, forge string, least float64) error {
	head, err := exec.Command("git", "-C", forge, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("reading Forge's commit: %w", err)
	}
	l.Forge = strings.TrimSpace(string(head))
	b, err := os.ReadFile(filepath.Join("forge-art", "atlas.json"))
	if err != nil {
		return fmt.Errorf("run forge-import first: %w", err)
	}
	all := map[string]sheet{}
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	f := &finder{map[uint64][]want{}, map[uint64]bool{}}
	from := map[string]map[string][]*source{}
	l.Sheets = map[string]cleared{}
	for n, s := range all {
		b, err := os.ReadFile(filepath.Join(forge, filepath.FromSlash(s.Path)))
		if err != nil {
			return err
		}
		m, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			log.Printf("%s: %v", s.Path, err)
			continue
		}
		sum := sha256.Sum256(b)
		l.Sheets[n] = cleared{Path: s.Path, Sum: hex.EncodeToString(sum[:]), Frames: frames{}}
		o := flat(m)
		from[n] = map[string][]*source{}
		for a, fr := range s.Frames {
			if !used(n, a) {
				continue
			}
			for _, x := range fr {
				p := &source{}
				from[n][a] = append(from[n][a], p)
				f.look(o.cut(x), p)
			}
		}
	}
	floors, err := l.floors(forge, f)
	if err != nil {
		return err
	}
	if err := f.packs(packs, func(n string) bool { _, ok := l.Packs[n]; return ok }); err != nil {
		return err
	}
	pics, ours := 0, 0
	for n, as := range from {
		c := l.Sheets[n]
		for a, ps := range as {
			for i, p := range ps {
				pics++
				if p.share < least {
					continue
				}
				ours++
				c.Frames[a] = append(c.Frames[a], all[n].Frames[a][i])
				if !slices.Contains(c.Packs, p.pack) {
					c.Packs = append(c.Packs, p.pack)
				}
			}
		}
		slices.Sort(c.Packs)
		if l.Sheets[n] = c; len(c.Frames) == 0 {
			delete(l.Sheets, n)
		}
	}
	floors(least)
	log.Printf("cleared %d of %d pictures, in %d of %d sheets", ours, pics, len(l.Sheets), len(all))
	return nil
}

// fetch gets the sheets from Forge, and the extra ones from the packs if there are
// any, and puts the cleared pictures, and nothing else, onto one sheet.
func (l *list) fetch(dir, packs string) error {
	if err := os.RemoveAll(dir); err != nil { // nothing that is no longer cleared stays behind
		return err
	}
	type got struct {
		m   image.Image
		err error
	}
	sheets := maps.Clone(l.Sheets)
	if packs != "" {
		maps.Copy(sheets, l.Extra)
	}
	names := make([]string, 0, len(sheets))
	for n := range sheets {
		names = append(names, n)
	}
	slices.Sort(names)
	res := make([]got, len(names))
	next := make(chan int)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range next {
				if c, ok := l.Extra[names[i]]; ok && packs != "" {
					res[i].m, res[i].err = c.local(packs)
				} else {
					res[i].m, res[i].err = l.get(l.Sheets[names[i]])
				}
			}
		})
	}
	for i := range names {
		next <- i
	}
	close(next)
	wg.Wait()

	const width = 1024
	type place struct {
		m    image.Image
		from image.Rectangle
		to   image.Point
	}
	var places []place
	atlas := map[string]sheet{}
	x, y, row := 0, 0, 0
	var errs []error
	for i, n := range names {
		if res[i].err != nil {
			errs = append(errs, res[i].err)
			continue
		}
		s := sheet{Img: "sprites.png", Frames: frames{}}
		at := map[[4]int][4]int{} // the same picture may stand in several animations
		for _, a := range slices.Sorted(maps.Keys(sheets[n].Frames)) {
			for _, r := range sheets[n].Frames[a] {
				t, ok := at[r]
				if !ok {
					if x+r[2] > width {
						x, y, row = 0, y+row, 0
					}
					t = [4]int{x, y, r[2], r[3]}
					at[r] = t
					places = append(places, place{res[i].m, image.Rect(r[0], r[1], r[0]+r[2], r[1]+r[3]), image.Pt(x, y)})
					x, row = x+r[2], max(row, r[3])
				}
				s.Frames[a] = append(s.Frames[a], t)
			}
		}
		atlas[n] = s
	}
	for n, like := range l.Like {
		if s, ok := atlas[like]; ok && atlas[n].Img == "" {
			atlas[n] = s
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%d of %d sheets are missing: %w", len(errs), len(names), err)
	}
	o := image.NewNRGBA(image.Rect(0, 0, width, y+row))
	for _, p := range places {
		draw.Draw(o, image.Rectangle{Min: p.to, Max: p.to.Add(p.from.Size())}, p.m, p.from.Min, draw.Src)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, o); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "sprites.png"), b.Bytes(), 0o644); err != nil {
		return err
	}
	j, err := json.Marshal(atlas)
	if err != nil {
		return err
	}
	log.Printf("sprites: %d sheets, %d pictures, %d KB", len(atlas), len(places), b.Len()/1024)
	if err := os.WriteFile(filepath.Join(dir, "atlas.json"), j, 0o644); err != nil {
		return err
	}
	return l.fetchTiles(dir)
}

var client = &http.Client{Timeout: 30 * time.Second}

// get fetches a sheet at the commit it was cleared at, and makes sure that it is the same one.
func (l *list) get(c cleared) (image.Image, error) {
	if !fs.ValidPath(c.Path) || path.Ext(c.Path) != ".png" {
		return nil, fmt.Errorf("%q is no picture", c.Path)
	}
	var err error
	for try := range 3 {
		time.Sleep(time.Duration(try) * 2 * time.Second)
		var b []byte
		if b, err = load("https://raw.githubusercontent.com/Card-Forge/forge/"+l.Forge+"/"+strings.ReplaceAll(c.Path, " ", "%20"), ""); err != nil {
			continue
		}
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != c.Sum {
			return nil, fmt.Errorf("%s is not the picture that was cleared", c.Path)
		}
		return png.Decode(bytes.NewReader(b))
	}
	return nil, err
}

func fetchBody(req *http.Request) ([]byte, error) {
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", req.URL, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 16<<20))
}
