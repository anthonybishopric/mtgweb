package limited_test

import (
	"encoding/json"
	"math/bits"
	"math/rand/v2"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	. "github.com/anthonybishopric/mtgweb/limited"
)

func cubeCards(c *Cube) Cards {
	made := map[string]*Card{}
	return func(_, name string) *Card {
		if made[name] == nil {
			x := CardOf(data.Load().DB.Get(name), c.ScoreOf(name))
			made[name] = &x
		}
		return made[name]
	}
}

// Every cube can be drafted, by the computer too, whose decks are legal.
func TestDraftCube(t *testing.T) {
	for _, c := range data.Cubes() {
		look := cubeCards(c)
		card := func(n string) *Card { return look("", n) }
		for seed := range uint64(12) {
			e, err := NewCube("Ann", c, rand.New(rand.NewPCG(seed, 2)))
			if err != nil {
				t.Fatal(err)
			}
			dealt := map[string]bool{}
			for _, round := range append(e.Waiting, e.Packs) {
				for _, p := range round {
					leads := 0
					for _, x := range p {
						if dealt[x.Name] {
							t.Fatalf("%s was dealt twice", x.Name)
						}
						dealt[x.Name] = true
						if card(x.Name).Leads == 1 {
							leads++
						}
					}
					if len(p) != 20 || leads < 2 {
						t.Fatalf("a pack of %d cards has %d commanders", len(p), leads)
					}
				}
			}
			if err := e.Pick([]int{3}, look); err == nil {
				t.Fatal("one card was enough")
			}
			if err := e.Pick([]int{3, 3}, look); err == nil {
				t.Fatal("a card was taken twice")
			}
			picks := 0
			for ; e.Stage == "draft"; picks++ {
				b, _ := json.Marshal(e)
				e = &Event{}
				if err := json.Unmarshal(b, e); err != nil {
					t.Fatal(err)
				}
				var pack, pool []*Card
				for _, x := range e.Packs[0] {
					pack = append(pack, card(x.Name))
				}
				for _, x := range e.Seats[0].Pool {
					pool = append(pool, card(x.Name))
				}
				r := RankCommander(pack, pool)
				if err := e.Pick([]int{r[0].Card, r[1].Card}, look); err != nil {
					t.Fatal(err)
				}
			}
			if picks != 30 || len(e.Seats[0].Pool) != 63 {
				t.Fatalf("%d picks made a pool of %d", picks, len(e.Seats[0].Pool))
			}
			for _, s := range e.Seats[1:] {
				// The computer's deck has to pass for a person's.
				f := *e
				f.Seats = []Seat{s}
				if err := f.SetDeck(s.Deck, s.Leads, look); err != nil {
					t.Errorf("%s: %v: %v", s.Name, err, s.Leads)
				}
				colors, _ := CheckLeads(s.Leads, card)
				lands, bodies, stuck := 0, 0, 0
				for _, n := range s.Deck {
					switch x := card(n); x.Kind {
					case "land", "basic":
						lands++
					case "creature":
						bodies++
						fallthrough
					default:
						for _, p := range x.Pips {
							if p != 0 && uint8(p)&colors == 0 {
								stuck++
								break
							}
						}
					}
				}
				if seed == 0 {
					t.Logf("%s: %v, %d colours, %d lands, %d creatures", s.Name, s.Leads, bits.OnesCount8(colors), lands, bodies)
				}
				if lands < 23 || lands > 29 || bodies < 10 || stuck > 0 {
					t.Errorf("%s has %d lands, %d creatures and %d cards of other colours", s.Name, lands, bodies, stuck)
				}
			}
		}
	}
}

func TestLeads(t *testing.T) {
	c := data.Cubes()[0]
	look := cubeCards(c)
	card := func(n string) *Card { return look("", n) }
	lead := func(names ...string) (out []engine.Lead) {
		for _, n := range names {
			out = append(out, engine.Lead{Name: n})
		}
		return
	}
	for _, x := range []struct {
		leads  []engine.Lead
		colors int // or -1 if they may not lead
	}{
		{lead("Coram, the Undertaker"), 28},
		{lead("Peri Brown", "Rat King, Verminister"), 5}, // one colour each
		{lead("Peri Brown", "Coram, the Undertaker"), -1},
		{lead("Emrakul, the Promised End", "Peri Brown"), 1},
		{lead("Peri Brown", "Peri Brown"), -1},
		{lead("Dan Lewis", "The Fifteenth Doctor"), 10},
		{lead("The Fifteenth Doctor", "Peri Brown"), 11},
		{lead("The Fifteenth Doctor", "Rat King, Verminister"), -1}, // no companion
		{lead("Bill Potts", "Ace, Fearless Rebel"), 24},             // companions of one color each
		{lead("Clara Oswald", "Dr. Leonard McCoy"), -1},             // a doctor, but not the Doctor
		{lead("Haunted One"), -1},
		{lead("Haunted One", "Peri Brown"), 5},
		{lead("Haunted One", "Coram, the Undertaker"), -1},
		{lead("Swords to Plowshares"), -1},
		{lead("The Prismatic Piper", "Peri Brown"), -1}, // which colour?
		{append(lead("Peri Brown"), engine.Lead{Name: "The Prismatic Piper", Color: 16}), 17},
		{append(lead("Peri Brown"), engine.Lead{Name: "The Prismatic Piper", Color: 3}), -1},
		{[]engine.Lead{{Name: "Peri Brown", Color: 2}}, -1},
		{nil, -1},
		{lead("Peri Brown", "Rat King, Verminister", "Emrakul, the Promised End"), -1},
	} {
		got, err := CheckLeads(x.leads, card)
		if err != nil != (x.colors < 0) || err == nil && int(got) != x.colors {
			t.Errorf("%v: %d, %v", x.leads, got, err)
		}
	}
}
