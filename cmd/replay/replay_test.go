package main

import (
	"path/filepath"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
)

// The games in testdata go the way they went when they were played. If a change
// to the rules is meant to change them, play them again:
//
//	go run ./cmd/replay -play 30 cmd/replay/testdata
func TestSameGames(t *testing.T) {
	files, err := filepath.Glob("testdata/*" + ending)
	if err != nil || len(files) < 30 {
		t.Fatalf("%d games: %v", len(files), err)
	}
	db := data.Load().DB
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			t.Parallel()
			if s, _ := again(db, f); s != "" {
				t.Error(s)
			}
		})
	}
}
