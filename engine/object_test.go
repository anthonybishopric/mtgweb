package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Only object.go knows how often a card has moved. Elsewhere that led to one
// special case after another; what they needed is there by name.
func TestObjectsInOnePlace(t *testing.T) {
	byHand := regexp.MustCompile(`\.Z ?(==|!=|<|>|\+|-)`)
	allowed := []string{
		"c.Z++",             // it moves
		"c.Last.Z",          // that is kept up to date
		"f.S.Cards[x].Z !=", // in two games
		"m.Asked",           // a commander is asked about once for each move
		"r.Z == z-1",        // what is entering
		"x.Z == a.Z",        // an Aura on a card in a graveyard
	}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if f == "object.go" || strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
	next:
		for i, l := range strings.Split(string(b), "\n") {
			if !byHand.MatchString(l) {
				continue
			}
			for _, a := range allowed {
				if strings.Contains(l, a) {
					continue next
				}
			}
			t.Errorf("%s:%d: %s", f, i+1, strings.TrimSpace(l))
		}
	}
}
