package main

import (
	"encoding/json"
	"image"
	"image/color"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Nothing is cleared without a source whose license was read.
func TestList(t *testing.T) {
	b, err := os.ReadFile("../../data/art.json")
	if err != nil {
		t.Fatal(err)
	}
	var l list
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	if len(l.Sheets) < 100 || len(l.Forge) != 40 {
		t.Fatalf("%d sheets of Forge %q", len(l.Sheets), l.Forge)
	}
	if len(l.Tiles) < 5 {
		t.Errorf("tiles of %d pictures", len(l.Tiles))
	}
	all := maps.Clone(l.Sheets)
	maps.Copy(all, l.Tiles)
	maps.Copy(all, l.Extra)
	for n, s := range all {
		if len(s.Packs) == 0 || len(s.Frames)+len(s.Cells) == 0 || len(s.Sum) != 64 {
			t.Errorf("%s: %d packs, %d animations, sum %q", n, len(s.Packs), len(s.Frames), s.Sum)
		}
		for _, p := range s.Packs {
			if l.Packs[p].License == "" || l.Packs[p].Artist == "" || l.Packs[p].URL == "" {
				t.Errorf("%s is from %s, of which not enough is known", n, p)
			}
		}
	}
}

// What stands in for a picture has to be there, and nothing stands in for one that is.
func TestStandIns(t *testing.T) {
	b, err := os.ReadFile("../../data/art.json")
	if err != nil {
		t.Fatal(err)
	}
	var l list
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	for n := range l.Extra {
		if _, ok := l.Sheets[n]; ok {
			t.Errorf("%s has a picture of its own", n)
		}
	}
	for n, like := range l.Like {
		_, a := l.Sheets[like]
		_, b := l.Extra[like]
		_, c := l.Sheets[n]
		_, d := l.Extra[n]
		if !a && !b || c || d {
			t.Errorf("%s is to look like %s", n, like)
		}
	}
	if len(l.Art.Commit) != 40 || len(l.Art.Files) < 4 {
		t.Errorf("the finished pictures are at %q, %d files", l.Art.Commit, len(l.Art.Files))
	}
}

func TestDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/o/r/abc/a.png" || r.Header.Get("Authorization") != "Bearer key" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("picture"))
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "art")
	s := store{Repo: "o/r", Commit: "abc", Files: map[string]string{"a.png": sum([]byte("picture"))}}
	if err := s.download(srv.URL, "key", dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.png")); string(b) != "picture" {
		t.Errorf("got %q", b)
	}
	for _, bad := range []map[string]string{{"a.png": sum(nil)}, {"../a.png": sum([]byte("picture"))}, {}} {
		s.Files = bad
		if s.download(srv.URL, "key", dir) == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.png")); err != nil {
		t.Error("a failed download took the pictures away")
	}
}

func TestShare(t *testing.T) {
	// A pack's sheet with a figure on it, in eight colors.
	sheet := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	figure := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 14 {
		for x := range 14 {
			c := color.NRGBA{uint8(40 + 20*((x*y+x/3)%8)), uint8(y / 7), 9, 255}
			sheet.Set(30+x, 20+y, c)
			c.B = 200                  // recolored
			figure.Set(1+13-x, 1+y, c) // and looking the other way
		}
	}
	find := func(o image.Image) float64 {
		f := &finder{map[uint64][]want{}, map[uint64]bool{}}
		s := &source{}
		f.look(flat(o), s)
		f.search(flat(sheet), "pack")
		return s.share
	}
	if s := find(figure); s != 1 {
		t.Errorf("the recolored figure is found to %v", s)
	}
	for x := range 6 {
		figure.Set(3+x, 3, color.NRGBA{255, 255, 255, 255})
	}
	if s := find(figure); s < 0.9 || s >= 1 {
		t.Errorf("the changed figure is found to %v", s)
	}
	other := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := range 256 {
		other.Set(i%16, i/16, color.NRGBA{uint8(i * i * 7 % 11 * 20), 0, 0, 255})
	}
	if s := find(other); s > 0.5 {
		t.Errorf("another figure is found to %v", s)
	}
}
