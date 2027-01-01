package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
)

func TestScene(t *testing.T) {
	for _, x := range data.Sets() {
		for i := range 5 {
			s := sceneOf(fmt.Sprint("game", i), meta{For: "event", Place: x.Code})
			if s == nil || s.Set != x.Name || s.Art == "" || s.By == "" || !strings.HasPrefix(s.Link, "https://") {
				t.Fatalf("%s: %+v", x.Code, s)
			}
		}
	}
	names := map[string]string{"W": "Plains", "U": "Island", "B": "Swamp", "R": "Mountain", "G": "Forest", "C": "Wastes"}
	for k, n := range names {
		seen := map[string]bool{}
		for i := range 60 {
			s := sceneOf(fmt.Sprint("duel", i), meta{For: "adventure", Place: "~" + k})
			if s == nil || !strings.HasSuffix(s.Name, n) || s.Set == "Star Trek" {
				t.Fatalf("%s: %+v", k, s)
			}
			seen[s.Art] = true
		}
		if len(seen) < 3 {
			t.Errorf("only %d paintings of %s", len(seen), n)
		}
	}
	// Games from before places were kept, cubes and decks of one's own.
	for _, m := range []meta{{For: "brew"}, {For: "adventure"}, {For: "event", Place: "no such set"}} {
		a, b := sceneOf("x", m), sceneOf("x", m)
		if a == nil || *a != *b {
			t.Errorf("%+v: %+v, then %+v", m, a, b)
		}
	}
	if b := data.Lands().Beyond; !slices.Contains(b, "TRK") || slices.Contains(b, "FRA") || slices.Contains(b, "DOM") {
		t.Errorf("sets of other worlds: %v", b)
	}
}
