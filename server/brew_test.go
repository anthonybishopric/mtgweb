package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/find"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Somebody brings a deck that lacks some cards, fixes it, and plays it.
func TestBrew(t *testing.T) {
	h := newHost(t)
	b, eve := h.browser("Ann"), h.browser("Eve")
	x := data.Commander().Precons[0]
	list := "1 " + x.Leads[0].Name + "\n1 No Such Card\n"
	for _, n := range x.Deck[1:] {
		list += "1 " + n + "\n"
	}
	var v brewView
	b.must("POST", "/api/brews", map[string]any{"text": list}, &v)
	if v.Size != 99 || len(v.Missing) != 1 || v.Problem == "" || v.Name != x.Leads[0].Name {
		t.Fatalf("read %d cards, missing %v, problem %q, name %q", v.Size, v.Missing, v.Problem, v.Name)
	}
	at := "/api/brew/" + v.ID
	if c := b.do("POST", at+"/play", map[string]any{}, nil); c != 422 {
		t.Errorf("an unfinished deck can be played: %d", c)
	}
	for _, path := range []string{at, at + "/play", at + "/delete"} {
		if c := eve.do("POST", path, map[string]any{"deck": []string{}}, nil); c != 422 {
			t.Errorf("a stranger may use %s: %d", path, c)
		}
	}
	if c := b.do("POST", at, map[string]any{"deck": []string{"Black Lotus of Doom"}}, nil); c != 422 {
		t.Errorf("a made up card can be saved: %d", c)
	}
	var r struct {
		Brew brewView
		Out  struct{ Game string }
	}
	b.must("POST", at, map[string]any{"name": "  Fixed  deck ", "deck": x.Deck, "leads": x.Leads}, &r)
	if r.Brew.Problem != "" || r.Brew.Name != "Fixed deck" || len(r.Brew.Missing) != 0 {
		t.Fatalf("after fixing: %q, %q, %v", r.Brew.Problem, r.Brew.Name, r.Brew.Missing)
	}
	foe := map[string]any{"foe": "precon:" + data.Commander().Precons[1].Name}
	b.must("POST", at+"/play", foe, &r)
	game := r.Out.Game
	if b.must("POST", at+"/play", foe, &r); r.Out.Game != game || r.Brew.Open != game {
		t.Error("a second click starts a second game")
	}
	rm, err := h.s.room(game)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range rm.g.S.Players {
		if p.Life != 40 || len(p.Command) == 0 || len(p.Library)+len(p.Hand)+len(p.Command) != 100 {
			t.Errorf("%s starts at %d life with %d commanders", p.Name, p.Life, len(p.Command))
		}
	}
	rm.mu.Lock()
	rm.g.Concede(1)
	h.s.settle(rm)
	h.s.settle(rm)
	rm.mu.Unlock()
	if b.must("GET", at, nil, &v); v.Record != [3]int{1, 0, 0} || v.Games[0].Result != "won" {
		t.Errorf("the record is %v, %v", v.Record, v.Games)
	}
	b.must("POST", at+"/play", map[string]any{"foe": v.ID}, &r) // against itself
	b.must("POST", at+"/play", map[string]any{"foe": ""}, &r)
	b.must("POST", at+"/delete", map[string]any{}, nil)
	var all struct{ Mine []brewLine }
	if b.must("GET", "/api/brews", nil, &all); len(all.Mine) != 0 {
		t.Error("the deck is still there")
	}
}

func TestFindCards(t *testing.T) {
	h := newHost(t)
	b := h.browser("Ann")
	find := func(q map[string]any) (out []string) {
		var r struct{ Cards []*limited.Card }
		b.must("POST", "/api/cards", q, &r)
		for _, c := range r.Cards {
			if k, ok := q["colors"]; ok && int(c.Identity)&^k.(int) != 0 {
				t.Errorf("%s is not of the colors", c.Name)
			}
			out = append(out, c.Name)
		}
		return
	}
	if l := find(map[string]any{"q": ""}); len(l) != 60 || l[0] != "Sol Ring" {
		t.Errorf("the most played are %v", l)
	}
	if l := find(map[string]any{"q": "llanowar elv", "colors": int(engine.Green)}); len(l) == 0 || l[0] != "Llanowar Elves" {
		t.Errorf("found %v", l)
	}
	if l := find(map[string]any{"q": "llanowar elves", "colors": int(engine.Red)}); len(l) != 0 {
		t.Errorf("found %v", l)
	}
	if l := find(map[string]any{"q": "instant draw", "colors": int(engine.Blue)}); !slices.Contains(l, "Brainstorm") {
		t.Errorf("found %v", l)
	}
}

func TestFindLikeScryfall(t *testing.T) {
	h := newHost(t)
	b := h.browser("Ann")
	var r struct {
		Cards []*limited.Card
		Total int
	}
	b.must("POST", "/api/cards", map[string]any{"q": `t:elf mv=1 produces:g id<=g`}, &r)
	if len(r.Cards) < 3 || r.Total < len(r.Cards) || !slices.ContainsFunc(r.Cards, func(c *limited.Card) bool { return c.Name == "Llanowar Elves" }) {
		t.Errorf("found %d of %d", len(r.Cards), r.Total)
	}
	b.must("POST", "/api/cards", map[string]any{"q": "s:ltr r:mythic", "format": limited.Sixty}, &r)
	if n := len(data.Sets()[slices.IndexFunc(data.Sets(), func(s *limited.Set) bool { return s.Code == "LTR" })].Cards["M"]); r.Total != n {
		t.Errorf("found %d mythics, not %d", r.Total, n)
	}
	// Among their own cards, browsers look by themselves with what they get here.
	own := []string{"Shock", "Llanowar Elves", "Krenko, Mob Boss", "No Such Card"}
	var x struct {
		Cards map[string]find.Source
		Sets  map[string]string
	}
	b.must("POST", "/api/sources", map[string]any{"names": own, "sets": true}, &x)
	var pool find.Pool
	if err := pool.Learn(x.Cards, x.Sets); err != nil || len(x.Cards) != 3 {
		t.Fatal(len(x.Cards), err)
	}
	for q, want := range map[string]string{"c:r -t:creature": "Shock", "t:elf": "Llanowar Elves", "t:goblin is:commander r>=rare": "Krenko, Mob Boss", "s:foundations t:elf": "Llanowar Elves"} {
		if l, err := pool.Find(q, own); err != nil || !slices.Equal(l, []string{want}) {
			t.Errorf("%s found %v, %v", q, l, err)
		}
	}
	if _, err := pool.Find("usd<5", own); err == nil {
		t.Error("the price can be asked for")
	}
	if c := b.do("POST", "/api/cards", map[string]any{"q": "usd<5"}, nil); c != 422 {
		t.Errorf("status %d", c)
	}
}

func BenchmarkFind(b *testing.B) {
	st, _ := store.Open(b.TempDir() + "/x.db")
	s, err := New(Options{Store: st})
	if err != nil {
		b.Fatal(err)
	}
	all := s.search()[limited.Sixty]
	q, _ := find.Parse(`o:"no such words" or zzz`, func(n string) string { return find.SetCode(s.setNames(), n) })
	for b.Loop() {
		for _, c := range all {
			q.Match(c)
		}
	}
}

func TestLinks(t *testing.T) {
	for link, want := range map[string]string{"https://www.moxfield.com/decks/abc": "choose More", "http://localhost/decks/1": "only links to Archidekt", "https://evil.example/?archidekt.com/decks/1": "only links"} {
		if _, _, err := fetchList(t.Context(), link); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", link, err)
		}
	}
	var d archidektDeck
	json.Unmarshal([]byte(`{"name":"X","categories":[{"name":"Commander","isPremier":true,"includedInDeck":true},{"name":"Maybeboard","includedInDeck":false}],"cards":[
		{"quantity":1,"categories":["Commander"],"card":{"oracleCard":{"name":"Krenko, Mob Boss"}}},{"quantity":9,"categories":["Land"],"card":{"oracleCard":{"name":"Mountain"}}},
		{"quantity":1,"categories":["Maybeboard"],"card":{"oracleCard":{"name":"Shock"}}}]}`), &d)
	if got := d.list(); got != "Commander\n1 Krenko, Mob Boss\n\nDeck\n9 Mountain\n" {
		t.Errorf("the list is %q", got)
	}
}

// What is popular depends on the format.
func TestFindSixty(t *testing.T) {
	h := newHost(t)
	var r struct{ Cards []*limited.Card }
	b := h.browser("Ann")
	b.must("POST", "/api/cards", map[string]any{"q": "", "format": "sixty", "colors": int(engine.Blue)}, &r)
	if len(r.Cards) != 60 || slices.ContainsFunc(r.Cards[:10], func(c *limited.Card) bool { return c.Name == "Sol Ring" }) {
		t.Errorf("found %d, first %s", len(r.Cards), r.Cards[0].Name)
	}
	b.must("POST", "/api/cards", map[string]any{"q": "black lotus", "format": "sixty"}, &r)
	if len(r.Cards) == 0 || r.Cards[0].Name != "Black Lotus" {
		t.Error("there is no Black Lotus")
	}
}
