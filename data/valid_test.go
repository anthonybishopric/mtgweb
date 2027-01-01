package data

import (
	"strings"
	"testing"
)

// The importer leaves out what does not validate, so a change to the engine
// that makes a bundled card invalid would lose it at the next import.
func TestEveryCardIsStillValid(t *testing.T) {
	db := Load().DB
	bad := 0
	for n, d := range db.Cards {
		if r := db.Validate(d); len(r) > 0 && !strings.Contains(n, "//") && !strings.HasPrefix(n, "kw:") {
			if bad++; bad <= 20 {
				t.Errorf("%s: %s", n, strings.Join(r, "; "))
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d cards", bad)
	}
}
