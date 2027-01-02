// Command card shows the scripts of cards, as the engine gets them and, with a
// Forge checkout, as Forge has them, for those that are left out. Names are
// separated by |. Why each card that is left out is comes from forge-import -why all.
//
//	card "Havengul Lich|Crystal Shard"
//	card -forge ../forge "Gollum, Obsessed Stalker"
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

func main() {
	forge := flag.String("forge", "", "path to a Forge checkout")
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	want := strings.Split(strings.Join(flag.Args(), "|"), "|")
	db := data.Load().DB
	scripts := map[string]string{}
	if *forge != "" {
		if err := find(filepath.Join(*forge, "forge-gui", "res", "cardsfolder"), want, scripts); err != nil {
			log.Fatal(err)
		}
	}
	for _, n := range want {
		fmt.Println("##", n)
		if db.Has(n) {
			fmt.Println(strings.TrimSpace(db.Closure([]string{n})[n]))
			continue
		}
		s, ok := scripts[n]
		if !ok {
			fmt.Println("not playable, and no script was found")
			continue
		}
		fmt.Println(s)
		if d, err := engine.ParseCard(s); err != nil {
			fmt.Println("left out:", err)
		} else if why := db.Validate(d); len(why) > 0 {
			fmt.Println("left out:", strings.Join(why, "; "))
		}
	}
}

// find reads the scripts with these names.
func find(dir string, want []string, scripts map[string]string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".txt") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		first, _, _ := bytes.Cut(b, []byte("\n"))
		for _, n := range want {
			if string(bytes.TrimSpace(first)) == "Name:"+n {
				scripts[n] = strings.TrimSpace(strings.ReplaceAll(string(b), "\r", ""))
			}
		}
		return nil
	})
}
