package data

import (
	"testing"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Every dungeon of Forge can be read, with every floor that its doors lead to.
func TestFloors(t *testing.T) {
	p := forge.Open(Adventure(), "Shandalar")
	sites, err := p.Sites()
	if err != nil {
		t.Fatal(err)
	}
	var todo []string
	seen := map[string]bool{"": true}
	for _, s := range sites {
		if s.Type != "town" && s.Type != "capital" && s.Type != "" {
			todo = append(todo, p.MapName(s.Map))
		}
	}
	wrong, floors, foes, talks := 0, 0, 0, 0
	for len(todo) > 0 {
		n := todo[0]
		if todo = todo[1:]; seen[n] {
			continue
		}
		seen[n] = true
		f, err := p.Floor(n, nil)
		if err != nil {
			t.Log(err)
			wrong++
			continue
		}
		floors++
		in := 0
		for _, x := range f.Things {
			if x.Kind == "entry" || x.Kind == "portal" {
				todo = append(todo, x.To)
				in++
			}
			if x.Kind == "enemy" {
				foes++
			}
			talks += len(x.Talk) + len(x.Defeat)
		}
		if in == 0 {
			t.Errorf("%s has no way in", n)
		}
		if len(f.Wrong) > 0 {
			t.Logf("%s: %v", n, f.Wrong)
			wrong += len(f.Wrong)
		}
	}
	t.Logf("%d floors with %d enemies and %d dialogs, %d things wrong", floors, foes, talks, wrong)
	if floors < 250 || wrong > 80 {
		t.Error("too much cannot be read")
	}
}
