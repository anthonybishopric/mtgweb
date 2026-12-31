package forge

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Plane is a world of the adventure mode: a folder of Forge's files, with one that
// all of them share for what it does not have itself.
type Plane struct {
	fs   fs.FS
	Name string
}

func Open(files fs.FS, name string) *Plane { return &Plane{files, name} }

// File reads a file by the path that Forge's own files use for it.
func (p *Plane) File(name string) ([]byte, error) {
	name = path.Clean(strings.TrimPrefix(name, "../common/"))
	b, err := fs.ReadFile(p.fs, path.Join(p.Name, name))
	if err != nil {
		b, err = fs.ReadFile(p.fs, path.Join("common", name))
	}
	return b, err
}

// JSON reads a file of data.
func (p *Plane) JSON(name string, v any) error {
	b, err := p.File(name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// Hero is a kind of people that a player can be. Saves know them by their place in the list.
type Hero struct{ Name, Female, Male string }

func (p *Plane) Heroes() ([]Hero, error) {
	var f struct{ Heroes []Hero }
	return f.Heroes, p.JSON("world/heroes.json", &f)
}

// Sheet is the name of the sprites of a hero.
func (h Hero) Sheet(female bool) string {
	f := h.Male
	if female {
		f = h.Female
	}
	return strings.TrimSuffix(path.Base(f), ".atlas")
}
