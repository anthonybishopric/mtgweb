package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// planes are the worlds of Forge's adventure mode that are taken over. All others build on common.
var planes = []string{"common", "Shandalar"}

// packAdventure puts Forge's own files for its adventure mode in one archive, as they
// are, but for pictures and sound. Package adventure/forge reads them from there, so a
// new version of Forge needs nothing but this.
func packAdventure(res, out string) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	n := 0
	for _, p := range planes {
		root := filepath.Join(res, "adventure")
		if err := filepath.WalkDir(filepath.Join(root, p), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !slices.Contains([]string{".json", ".tmx", ".tsx", ".tx", ".dck", ".txt", ".atlas", ".properties"}, filepath.Ext(path)) {
				return err
			}
			name, _ := filepath.Rel(root, path)
			if name = filepath.ToSlash(name); strings.Contains(name, "/skin/") || strings.Contains(name, "/ui/") {
				return nil
			}
			f, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			w, err := z.Create(name) // without a time, so the same files make the same archive
			if err == nil {
				_, err = w.Write(f)
			}
			n++
			return err
		}); err != nil {
			log.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(out, "data", "adventure.zip"), b.Bytes())
	fmt.Printf("adventure: %d of Forge's files, %d kB\n", n, b.Len()/1000)
}
