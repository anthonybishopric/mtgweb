package forge

import (
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
)

// New worlds are of Forge's size and have all its places, each of which can be reached.
func TestMake(t *testing.T) {
	p := Open(data.Adventure(), "Shandalar")
	for seed := range uint64(12) {
		at := time.Now()
		w, err := p.Make(seed)
		if err != nil {
			t.Fatal(err)
		}
		took := time.Since(at)
		m := &maker{World: w, start: spot{w.W / 2, w.H / 2}}
		seen := m.reach(m.start)
		reached, lands := 0, [8]int{}
		solid, road := 0, 0
		for i, x := range w.Tiles {
			lands[x&Land]++
			if x&Land != 0 && x&Solid != 0 {
				solid++
			}
			if x&Road != 0 {
				road++
			}
			if seen[i] {
				reached++
			}
		}
		for _, x := range w.Places {
			if tx, ty := int((x.X+x.W/2)/Unit), int((x.Y-12)/Unit); !seen[ty*w.W+tx] {
				t.Errorf("seed %d: nobody can get to %s", seed, x.Name)
			}
		}
		if w.W != 700 || w.H != 700 || len(w.Places) < 300 || lands[0] < 50000 || reached < 100000 {
			t.Errorf("seed %d: %d places, %v tiles of each land, %d of them in reach", seed, len(w.Places), lands, reached)
		}
		if seed < 3 {
			t.Logf("%v: %d places, lands %v, solid %d, road %d, reached %d", took, len(w.Places), lands, solid, road, reached)
		}
	}
	a, _ := p.Make(7)
	b, _ := p.Make(7)
	if string(a.Tiles) != string(b.Tiles) || len(a.Places) != len(b.Places) {
		t.Error("the same seed makes another world")
	}
}
