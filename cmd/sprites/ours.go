package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A store is the private repository with the pictures as they are served. Theirs
// are licenses that do not allow passing the pictures on by themselves, which a
// public repository would do.
type store struct {
	Repo   string            `json:"repo"`
	Commit string            `json:"commit"`
	Files  map[string]string `json:"files"` // SHA-256 by name
}

// download gets the finished pictures from the private repository. All of them are
// there and are the right ones, or there is an error and nothing is written.
func (s store) download(base, token, dir string) error {
	if len(s.Files) == 0 {
		return errors.New("data/art.json names no finished pictures")
	}
	got := map[string][]byte{}
	for _, n := range slices.Sorted(maps.Keys(s.Files)) {
		if !fs.ValidPath(n) || strings.Contains(n, "/") {
			return fmt.Errorf("%q is no file name", n)
		}
		var b []byte
		var err error
		for try := range 3 {
			time.Sleep(time.Duration(try) * 2 * time.Second)
			if b, err = load(base+"/"+s.Repo+"/"+s.Commit+"/"+n, token); err == nil {
				break
			}
		}
		if err != nil {
			return err
		}
		if sum(b) != s.Files[n] {
			return fmt.Errorf("%s is not the file that data/art.json names", n)
		}
		got[n] = b
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for n, b := range got {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// pin notes which commit of the private repository has the pictures in dir.
func (s *store) pin(commit, dir string) error {
	if len(commit) != 40 {
		return fmt.Errorf("%q is no full commit", commit)
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	s.Commit, s.Files = commit, map[string]string{}
	for _, e := range es {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		s.Files[e.Name()] = sum(b)
	}
	return nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// local reads a sheet that Forge does not have from what was downloaded from its artist.
func (c cleared) local(packs string) (image.Image, error) {
	if len(c.Packs) != 1 || !fs.ValidPath(c.Path) {
		return nil, fmt.Errorf("%q is not in one pack", c.Path)
	}
	b, err := os.ReadFile(filepath.Join(packs, c.Packs[0], filepath.FromSlash(c.Path)))
	if err != nil {
		return nil, err
	}
	if sum(b) != c.Sum {
		return nil, fmt.Errorf("%s is not the picture that was cleared", c.Path)
	}
	return png.Decode(bytes.NewReader(b))
}

func load(url, token string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return fetchBody(req)
}
