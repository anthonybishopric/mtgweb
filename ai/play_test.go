package ai

import (
	"bytes"
	"encoding/json"
	"math/rand"
	randv2 "math/rand/v2"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

var basics = []string{"Plains", "Island", "Swamp", "Mountain", "Forest"}

// randomDeck is two colours of random playable cards. With SET=commander, games are
// Commander with decks drafted from the cube, with
// SET=precon or standard of decks that are here. With SET=TRK in the
// environment it is three colours of that set's cards, the dearest ones too; with a path
// there, of the cards named in that file, one to a line, and with some of its lands.
func randomDeck(r *rand.Rand) (deck []string) {
	c := data.Load()
	var lands []string
	names, colors, most := c.Names, r.Perm(5)[:2], 6
	if code := os.Getenv("SET"); code != "" {
		names, colors, most = nil, r.Perm(5)[:3], 9
		if code == "commander" || code == "precon" || code == "standard" { // see TestSelfPlay
			return
		}
		if b, err := os.ReadFile(code); err == nil {
			for _, n := range strings.Split(string(b), "\n") {
				n, _, _ = strings.Cut(strings.TrimSpace(n), " // ")
				if n == "" || n[0] == '#' {
					continue
				}
				if !slices.Contains(c.Names, n) {
					panic("no card " + n)
				}
				if c.DB.Get(n).Is("Land") {
					lands = append(lands, n)
				} else {
					names = append(names, n)
				}
			}
		}
		for _, s := range data.Sets() {
			for _, k := range []string{"C", "U", "R", "M"} {
				if s.Code == code {
					names = append(names, s.Cards[k]...)
				}
			}
		}
	}
	ok := uint8(0)
	for _, k := range colors {
		ok |= 1 << k
	}
	for len(deck) < 24 {
		n := names[r.Intn(len(names))]
		d := c.DB.Get(n)
		if d.Is("Land") || d.Colors&^ok != 0 || d.Cost.CMC() > most {
			continue
		}
		deck = append(deck, n)
	}
	for i := range 17 {
		deck = append(deck, basics[colors[i%len(colors)]])
	}
	for i := range min(4, len(lands)) {
		deck[24+i] = lands[r.Intn(len(lands))]
	}
	return
}

func check(t *testing.T, g *engine.Game) {
	t.Helper()
	n := map[int]int{}
	for z := engine.Library; z <= engine.CommandZone; z++ {
		for _, id := range g.ZoneCards(z) {
			n[id]++
			if g.S.Cards[id].Zone != z {
				t.Fatalf("card %d is listed in zone %d but says %d", id, z, g.S.Cards[id].Zone)
			}
		}
	}
	for i := range g.S.Cards {
		if c := &g.S.Cards[i]; c.Zone != engine.NoZone && n[i] != 1 {
			t.Fatalf("card %d (%s) in zone %d is listed %d times", i, c.Def, c.Zone, n[i])
		}
	}
}

// where lists the engine functions a panic passed through.
func where() (out string) {
	lines := strings.Split(string(debug.Stack()), "\n")
	if os.Getenv("STACK") != "" {
		return string(debug.Stack())
	}
	for i := 0; i+1 < len(lines); i++ {
		if _, f, ok := strings.Cut(lines[i], "/engine."); ok && strings.Count(out, "\n") < 9 {
			_, at, _ := strings.Cut(lines[i+1], "/engine/")
			at, _, _ = strings.Cut(at, " ")
			f, _, _ = strings.Cut(f, "(0x")
			out += "  " + f + " " + at + "\n"
		}
	}
	return
}

// drafted is two decks that the computer drafted from the first cube.
func drafted(t *testing.T, seed uint64) (out []engine.Seat) {
	out = make([]engine.Seat, 2)
	c := data.Cubes()[0]
	made := map[string]*limited.Card{}
	look := func(_, n string) *limited.Card {
		if made[n] == nil {
			x := limited.CardOf(data.Load().DB.Get(n), c.ScoreOf(n))
			made[n] = &x
		}
		return made[n]
	}
	e, err := limited.NewCube("A", c, randv2.New(randv2.NewPCG(seed, 9)))
	for err == nil && e.Stage == "draft" {
		err = e.Pick([]int{0, 1}, look)
	}
	if err != nil {
		t.Fatal(err)
	}
	for i := range out {
		s := e.Seats[1+(int(seed)+i)%7]
		out[i] = engine.Seat{Name: string(rune('A' + i)), Deck: s.Deck, Leads: s.Leads, Life: 40}
	}
	return
}

// TestSelfPlay plays whole games between two AIs that see only what a browser
// is sent, saving and reloading along the way.
func TestSelfPlay(t *testing.T) {
	games := 12
	if s := os.Getenv("GAMES"); s != "" {
		games, _ = strconv.Atoi(s)
	}
	from, _ := strconv.Atoi(os.Getenv("FROM"))
	db := data.Load().DB
	for seed := from; seed < from+games; seed++ {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			t.Parallel()
			defer func() { // one broken card should not hide the others
				if e := recover(); e != nil {
					t.Errorf("panic: %v\n%s", e, where())
				}
			}()
			r := rand.New(rand.NewSource(int64(seed)))
			seats := []engine.Seat{{Name: "A", Deck: randomDeck(r)}, {Name: "B", Deck: randomDeck(r)}}
			if os.Getenv("SET") == "commander" {
				seats = drafted(t, uint64(seed))
			}
			if all := data.Commander().Precons; os.Getenv("SET") == "precon" {
				for i := range seats { // each of them in turn, against any
					d := all[(seed*(1-i)+i*r.Intn(len(all)))%len(all)]
					seats[i] = engine.Seat{Name: d.Name, Deck: d.Deck, Leads: d.Leads, Life: 40}
				}
			}
			if all := data.Standard(); os.Getenv("SET") == "standard" {
				for i := range seats { // in the same way
					d := all[(seed*(1-i)+i*r.Intn(len(all)))%len(all)]
					seats[i] = engine.Seat{Name: d.Name, Deck: d.Deck}
				}
			}
			g := engine.NewGame(db, uint64(seed), seats)
			ais := [2]*Player{{Seat: 0, Budget: 60 * time.Millisecond}, {Seat: 1, Budget: 60 * time.Millisecond}}
			blind := 0
			moves := 0
			for ; g.D != nil && moves < 12000; moves++ {
				if g.AtStep() && g.D.Kind == "priority" {
					check(t, g)
				}
				p := g.D.Player
				b, err := json.Marshal(g.ViewFor(p, nil))
				if err != nil {
					t.Fatal(err)
				}
				var v engine.View
				if err := json.Unmarshal(b, &v); err != nil {
					t.Fatal(err)
				}
				sim, ok := v.Open(db)
				if !ok {
					blind++
				}
				a := ais[p].Decide(sim, ok)
				if moves > 2950 && testing.Verbose() {
					t.Logf("turn %d, %d: %s: %s", g.S.Turn, p, v.Decision.Prompt, Describe(v.Decision, a))
				}
				if err := g.Submit(p, a); err != nil {
					t.Logf("turn %d: %s: %v", g.S.Turn, Describe(v.Decision, a), err)
					if g.D.Kind == "priority" {
						g.Submit(p, engine.Answer{Picks: []int{0}})
					} else if g.D.Kind == "block" {
						g.Submit(p, engine.Answer{})
					} else {
						t.Fatalf("stuck on %+v", g.D)
					}
				}
				if r.Intn(10) == 0 {
					s1, _ := g.Save()
					h, err := engine.Load(db, s1)
					if err != nil {
						t.Fatal(err)
					}
					x, _ := json.Marshal(g.S)
					y, _ := json.Marshal(h.S)
					if !bytes.Equal(x, y) {
						t.Fatalf("reloading changed the game\n%s\n%s", x, y)
					}
					g = h
				}
			}
			if !g.S.Over {
				t.Fatalf("game not over after %d moves, turn %d", moves, g.S.Turn)
			}
			t.Logf("winner %d (%s) on turn %d after %d decisions, %d without simulation", g.S.Winner, g.S.Events[len(g.S.Events)-1].Text, g.S.Turn, moves, blind)
		})
	}
}
