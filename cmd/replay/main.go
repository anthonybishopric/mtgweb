// Command replay plays logged games again with the engine as it is now, and says
// where they go another way than they went. That is how to see what a change to
// the rules does, in games that were really played.
//
//	replay -play 50 DIR   lets the computer play games and puts their logs there
//	replay DIR|FILE...    plays logs again; those of the site come from its admin page
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

const ending = ".mtglog"

func main() {
	play := flag.Int("play", 0, "how many games to play first, with the precons")
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	db := data.Load().DB
	if *play > 0 {
		each(*play, func(i int) {
			b, err := game(db, i)
			if err == nil {
				err = os.WriteFile(filepath.Join(flag.Arg(0), fmt.Sprintf("game-%d%s", i, ending)), b, 0o644)
			}
			if err != nil {
				log.Fatal(err)
			}
		})
		fmt.Println("played", *play, "games")
		return
	}
	var files []string
	for _, a := range flag.Args() {
		if err := filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && (p == a || strings.HasSuffix(p, ending)) {
				files = append(files, p)
			}
			return err
		}); err != nil {
			log.Fatal(err)
		}
	}
	said, moves := make([]string, len(files)), make([]int, len(files))
	each(len(files), func(i int) { said[i], moves[i] = again(db, files[i]) })
	other, all := 0, 0
	for i, s := range said {
		if all += moves[i]; s != "" {
			other++
			fmt.Printf("%s: %s\n", files[i], s)
		}
	}
	fmt.Printf("%d games with %d moves, %d of them another way\n", len(files), all, other)
	if other > 0 {
		os.Exit(1)
	}
}

// each does something n times, on all processors.
func each(n int, f func(int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range next {
				f(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// again plays a log and says what is different now, if anything is.
func again(db *engine.DB, file string) (string, int) {
	b, err := os.ReadFile(file)
	if err != nil {
		return err.Error(), 0
	}
	l, err := engine.ReadLog(b)
	if err != nil {
		return err.Error(), 0
	}
	r := engine.NewReplay(db, l)
	var out []string
	for r.At < len(l.Moves) {
		stray, d, turn := r.Stray, r.D, r.S.Turn
		if r.Next(); r.Stray && !stray {
			m := l.Moves[r.At-1]
			s := fmt.Sprintf("move %d, turn %d: ", r.At, turn)
			if d != nil && m.Answer != nil && d.Check(*m.Answer) != nil {
				s += fmt.Sprintf("%s, asked %q, can no longer choose the same", r.S.Players[d.Player].Name, d.Prompt)
			} else if d != nil && m.Answer != nil {
				s += fmt.Sprintf("%s, asked %q: %s", r.S.Players[d.Player].Name, d.Prompt, ai.Describe(d, *m.Answer))
			} else {
				s += m.Kind
			}
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\t"), len(l.Moves)
}

// game is the log of one between two computer players.
func game(db *engine.DB, seed int) ([]byte, error) {
	all := data.Commander().Precons
	var seats []engine.Seat
	var ais []*ai.Player
	for i := range 2 {
		d := all[(seed*(1+6*i)+i)%len(all)]
		seats = append(seats, engine.Seat{Name: d.Name, Deck: d.Deck, Leads: d.Leads, Life: 40})
		ais = append(ais, &ai.Player{Seat: i, Budget: 5 * time.Millisecond})
	}
	g := engine.NewGame(db, uint64(seed), seats)
	if err := g.Record(); err != nil {
		return nil, err
	}
	for n := 0; g.D != nil && n < 3000; n++ {
		p := g.D.Player
		v, ok := g.ViewFor(p, nil).Open(db)
		if g.Submit(p, ais[p].Decide(v, ok)) != nil && g.D != nil {
			if g.D.Kind == "priority" {
				g.Submit(p, engine.Answer{Picks: []int{0}})
			} else {
				g.Submit(p, engine.Answer{})
			}
		}
	}
	return g.Tape.Pack()
}
