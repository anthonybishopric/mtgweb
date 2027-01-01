package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math/rand/v2"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/find"
	"github.com/anthonybishopric/mtgweb/limited"
	"github.com/anthonybishopric/mtgweb/store"
)

// Constructed games: decks that people bring, for Commander or of 60 cards,
// against decks that the computer plays. They are called brews here, as decks are what drafts end in.

const maxBrews = 200 // that one player can keep

var banned = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, n := range data.Commander().Banned {
		m[n] = true
	}
	return m
})

func (s *Server) brewCard(name string) *limited.Card { return s.limitedCard("", name) }

// brewLine is a brew as the page lists it.
type brewLine struct {
	ID      string        `json:"id"`
	Format  string        `json:"format,omitempty"` // as in limited.Brew
	Name    string        `json:"name"`
	Leads   []engine.Lead `json:"leads"`
	Colors  uint8         `json:"colors"`
	Size    int           `json:"size"`
	Problem string        `json:"problem,omitempty"` // why it cannot be played
	Record  [3]int        `json:"record"`
	Date    time.Time     `json:"date"`
}

func (s *Server) lineOf(id string, b *limited.Brew) brewLine {
	l := brewLine{ID: id, Format: b.Format, Name: b.Name, Leads: b.Leads, Size: len(b.Deck) + len(b.Leads), Record: b.Record()}
	for _, x := range b.Leads {
		l.Colors |= s.brewCard(x.Name).Identity | x.Color
	}
	if b.Format == limited.Sixty {
		l.Colors = s.colorsOf(b.Deck)
	}
	if err := b.Check(s.brewCard); err != nil {
		l.Problem = err.Error()
	}
	if l.Leads == nil { // the page expects a list
		l.Leads = []engine.Lead{}
	}
	return l
}

// colorsOf is the colors of a deck's spells.
func (s *Server) colorsOf(deck []string) (c uint8) {
	for _, n := range deck {
		if x := s.brewCard(n); x.Kind != "land" && x.Kind != "basic" {
			c |= x.Colors
		}
	}
	return
}

type brewView struct {
	brewLine
	Deck    []string                 `json:"deck"`
	Missing []string                 `json:"missing"`
	Cards   map[string]*limited.Card `json:"cards"`
	Art     map[string]string        `json:"art"`
	Games   []limited.Played         `json:"games"`
	Open    string                   `json:"open,omitempty"` // the game that is being played
}

func (s *Server) viewBrew(id string, b *limited.Brew) *brewView {
	v := &brewView{brewLine: s.lineOf(id, b), Deck: b.Deck, Missing: b.Missing, Cards: map[string]*limited.Card{}, Art: map[string]string{}, Games: b.Games}
	for n, l := range pictures(b) {
		v.Art[n] = l[0]
	}
	add := func(n string) { v.Cards[n] = s.brewCard(n) }
	for _, n := range b.Deck {
		add(n)
	}
	for _, l := range b.Leads {
		add(l.Name)
	}
	for _, n := range append(limited.Basics[:], limited.Colorless) { // which the editor offers
		add(n)
	}
	if v.Deck == nil {
		v.Deck = []string{}
	}
	if v.Leads == nil {
		v.Leads = []engine.Lead{}
	}
	if v.Missing == nil {
		v.Missing = []string{}
	}
	if v.Games == nil {
		v.Games = []limited.Played{}
	}
	if n := len(b.Games); n > 0 && s.running(b.Games[n-1]) {
		v.Open = b.Games[n-1].Game
	}
	return v
}

func (s *Server) running(g limited.Played) bool { return g.Result == "" && s.playable(g.Game) }

// pictures are those of a brew's cards that are to look as in a certain set.
func pictures(b *limited.Brew) map[string][]string {
	out := map[string][]string{}
	for n, set := range b.Sets {
		if l := data.Pictures()[set][n]; len(l) > 0 {
			out[n] = l
		}
	}
	for _, n := range slices.Sorted(maps.Keys(b.Sets)) {
		tokenPictures(out, n, b.Sets[n])
	}
	return out
}

// tokenPictures adds those of the tokens that a card makes, in the set that it is from.
func tokenPictures(out map[string][]string, name, set string) {
	in := data.Pictures()[set]
	for _, t := range data.Load().DB.Get(name).Tokens() {
		if l := in[t]; len(l) > 0 && out[t] == nil {
			out[t] = l
		}
	}
}

// eventPictures are those of what somebody drafted.
func eventPictures(e *limited.Event, seat int) map[string][]string {
	out := e.Pictures(seat, data.Pictures())
	for _, p := range e.Seats[seat].Pool {
		tokenPictures(out, p.Name, p.Set)
	}
	return out
}

func (s *Server) loadBrew(id, player string) (*limited.Brew, error) {
	x, err := s.store.Brew(id)
	if err == store.ErrNotFound || err == nil && x.Player != player {
		return nil, fail("there is no such deck")
	} else if err != nil {
		return nil, err
	}
	b := &limited.Brew{}
	return b, json.Unmarshal(x.Data, b)
}

func (s *Server) keepBrew(id string, b *limited.Brew) error {
	x, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return s.store.SaveBrew(id, x)
}

func (s *Server) handleBrews(w http.ResponseWriter, r *http.Request, p *store.Player) {
	type precon struct {
		Name   string        `json:"name"`
		Year   int           `json:"year"`
		Leads  []engine.Lead `json:"leads"`
		Colors uint8         `json:"colors"`
		Other  int           `json:"other,omitempty"`
	}
	type listed struct {
		limited.Listed
		Deck   []string `json:"deck,omitempty"` // left out here
		Colors uint8    `json:"colors"`
	}
	out := struct {
		Mine    []brewLine `json:"mine"`
		Precons []precon   `json:"precons"`
		Listed  []listed   `json:"listed"`
	}{Mine: []brewLine{}}
	all, err := s.store.Brews(p.ID)
	for _, x := range all {
		b := limited.Brew{}
		if err = json.Unmarshal(x.Data, &b); err != nil {
			break
		}
		l := s.lineOf(x.ID, &b)
		l.Date = x.Updated
		out.Mine = append(out.Mine, l)
	}
	for _, x := range data.Commander().Precons {
		c := precon{Name: x.Name, Year: x.Year, Leads: x.Leads, Other: x.Other}
		for _, l := range x.Leads {
			c.Colors |= s.brewCard(l.Name).Identity | l.Color
		}
		out.Precons = append(out.Precons, c)
	}
	for _, x := range data.Standard() {
		out.Listed = append(out.Listed, listed{Listed: x, Colors: s.colorsOf(x.Deck)})
	}
	reply(w, out, err)
}

func (s *Server) handleBrew(w http.ResponseWriter, r *http.Request, p *store.Player) {
	b, err := s.loadBrew(r.PathValue("id"), p.ID)
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, s.viewBrew(r.PathValue("id"), b), nil)
}

// handleNewBrew makes a deck from a list, a link, a deck that is here (see stock) or nothing.
func (s *Server) handleNewBrew(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct{ Name, Text, Precon, Format string }
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	if in.Format != "" && in.Format != limited.Sixty {
		reply(w, nil, fail("there is no such format"))
		return
	}
	b := limited.Brew{Format: in.Format}
	if in.Precon != "" {
		x := stock(in.Format, in.Precon)
		if x == nil {
			reply(w, nil, fail("there is no such deck"))
			return
		}
		b = *x
	} else if in.Text = strings.TrimSpace(in.Text); in.Text != "" {
		title := ""
		if !strings.Contains(in.Text, "\n") && strings.Contains(in.Text, "/") {
			var err error
			if title, in.Text, err = fetchList(r.Context(), in.Text); err != nil {
				reply(w, nil, err)
				return
			}
		}
		b = limited.ReadList(in.Text, in.Format, s.names, s.brewCard)
		b.Name = title
		if len(b.Deck)+len(b.Leads) == 0 {
			reply(w, nil, fail("no cards were found in that. Each line should be a number and a name, such as 1 Sol Ring"))
			return
		}
		b.Missing = b.Missing[:min(len(b.Missing), 100)]
	}
	if n := cleanTitle(in.Name); n != "" {
		b.Name = n
	}
	if b.Name = cleanTitle(b.Name); b.Name == "" && len(b.Leads) > 0 {
		b.Name = b.Leads[0].Name
	} else if b.Name == "" {
		b.Name = "New deck"
	}
	defer s.lockUser(p.ID)()
	if all, err := s.store.Brews(p.ID); err != nil || len(all) >= maxBrews {
		if err == nil {
			err = fail(fmt.Sprintf("you have %d decks, which is as many as fit. Delete one first", maxBrews))
		}
		reply(w, nil, err)
		return
	}
	id := newID(9)
	x, err := json.Marshal(b)
	if err == nil {
		err = s.store.AddBrew(id, p.ID, x)
	}
	reply(w, s.viewBrew(id, &b), err)
}

func cleanTitle(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	return string(r[:min(len(r), 60)])
}

func preconOf(name string) *limited.Precon {
	all := data.Commander().Precons
	if i := slices.IndexFunc(all, func(x limited.Precon) bool { return x.Name == name }); i >= 0 {
		return &all[i]
	}
	return nil
}

// stock is a deck that anybody can play or copy, by name: a precon, or for 60
// cards one from a tournament. Without a name it is any.
func stock(format, name string) *limited.Brew {
	if format == limited.Sixty {
		all := data.Standard()
		if name == "" {
			name = all[rand.IntN(len(all))].Name
		}
		for _, x := range all {
			if x.Name == name {
				return &limited.Brew{Format: format, Name: x.Name, Deck: x.Deck}
			}
		}
		return nil
	}
	if name == "" {
		all := data.Commander().Precons
		name = all[rand.IntN(len(all))].Name
	}
	if x := preconOf(name); x != nil {
		return &limited.Brew{Name: x.Name, Deck: x.Deck, Leads: x.Leads}
	}
	return nil
}

// brew wraps a handler that changes a brew.
func (s *Server) brew(f func(p *store.Player, id string, b *limited.Brew, in json.RawMessage) (any, error)) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var in json.RawMessage
		if err := read(w, r, &in); err != nil {
			reply(w, nil, err)
			return
		}
		defer s.lockUser(p.ID)()
		id := r.PathValue("id")
		b, err := s.loadBrew(id, p.ID)
		if err != nil {
			reply(w, nil, err)
			return
		}
		out, err := f(p, id, b, in)
		if err == nil {
			err = s.keepBrew(id, b)
		}
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]any{"brew": s.viewBrew(id, b), "out": out}, nil)
	})
}

// doSaveBrew keeps a deck, finished or not. Only what can be told apart from a
// deck in the making is refused.
func (s *Server) doSaveBrew(_ *store.Player, _ string, b *limited.Brew, in json.RawMessage) (any, error) {
	var m struct {
		Name    string
		Deck    []string
		Leads   []engine.Lead
		Missing []string
	}
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if b.Format == limited.Sixty && len(m.Leads) > 0 {
		return nil, fail("such a deck has no commander")
	}
	if len(m.Deck) > 250 || len(m.Leads) > 2 || len(m.Missing) > 100 {
		return nil, fail("that deck is too large")
	}
	for _, n := range m.Deck {
		if _, ok := s.cards.Rarity[n]; !ok {
			return nil, fail("there is no card called " + n)
		}
	}
	for _, l := range m.Leads {
		if _, ok := s.cards.Rarity[l.Name]; !ok || s.brewCard(l.Name).Leads == 0 {
			return nil, fail(l.Name + " cannot be a commander")
		}
	}
	for _, n := range m.Missing { // it can only get shorter
		if !slices.Contains(b.Missing, n) {
			return nil, fail("bad request")
		}
	}
	if n := cleanTitle(m.Name); n != "" {
		b.Name = n
	}
	b.Deck, b.Leads, b.Missing = m.Deck, m.Leads, m.Missing
	return nil, nil
}

func (s *Server) handleDropBrew(w http.ResponseWriter, r *http.Request, p *store.Player) {
	defer s.lockUser(p.ID)()
	id := r.PathValue("id")
	_, err := s.loadBrew(id, p.ID)
	if err == nil {
		err = s.store.DropBrew(id)
	}
	reply(w, nil, err)
}

// doPlayBrew starts a game against the computer with another deck: one of the
// player's own by its id, one that is ready as "precon:" and its name, or any of those.
func (s *Server) doPlayBrew(p *store.Player, id string, b *limited.Brew, in json.RawMessage) (any, error) {
	var m struct{ Foe string }
	if json.Unmarshal(in, &m) != nil {
		return nil, fail("bad request")
	}
	if err := b.Check(s.brewCard); err != nil {
		return nil, userError{err}
	}
	foe := limited.Brew{}
	if name, ok := strings.CutPrefix(m.Foe, "precon:"); ok || m.Foe == "" {
		x := stock(b.Format, name)
		if x == nil {
			return nil, fail("there is no such deck")
		}
		foe = *x
	} else {
		x, err := s.loadBrew(m.Foe, p.ID)
		if err != nil {
			return nil, err
		}
		if x.Format != b.Format {
			return nil, fail(x.Name + " is for another format")
		}
		if err := x.Check(s.brewCard); err != nil {
			return nil, userError{fmt.Errorf("%s cannot be played yet: %w", x.Name, err)}
		}
		foe = *x
	}
	// A second click gets the same game.
	if n := len(b.Games); n > 0 && m.Foe != "" && b.Games[n-1].Foe == foe.Name && s.running(b.Games[n-1]) {
		return map[string]string{"game": b.Games[n-1].Game}, nil
	}
	seat := func(name string, b *limited.Brew) engine.Seat {
		return engine.Seat{Name: name, Deck: b.Deck, Leads: b.Leads, Life: b.Life(), Art: pictures(b)}
	}
	r := []rune(foe.Name)
	g, err := s.newGame(meta{Player: []string{p.ID, p.ID}, AI: 1, For: "brew", Ref: id}, []engine.Seat{seat(p.Name, b), seat(string(r[:min(len(r), 24)]), &foe)})
	if err != nil {
		return nil, err
	}
	b.Start(g, foe.Name, 0)
	return map[string]string{"game": g}, nil
}

// settleBrew notes the result of a finished game with its deck, if that is still there.
func (s *Server) settleBrew(rm *room) error {
	id := rm.meta.Player[0]
	defer s.lockUser(id)()
	b, err := s.loadBrew(rm.meta.Ref, id)
	if errors.As(err, &userError{}) {
		return nil
	} else if err != nil {
		return err
	}
	if !b.Result(rm.id, rm.g.S.Winner) {
		return nil
	}
	return s.keepBrew(rm.meta.Ref, b)
}

// ---- finding cards

// searchables are the cards that a deck may have, by format, the most played
// first: for 60 cards those of tournament decks, and then as in Commander.
func (s *Server) searchables() map[string][]*find.Card {
	known := map[string]*find.Card{}
	list := func(names []string) (out []*find.Card) {
		for _, n := range names {
			r, ok := s.cards.Rarity[n]
			if !ok {
				continue
			}
			if known[n] == nil {
				known[n] = find.New(s.cards.DB.Get(n), r)
				known[n].Banned = banned()[n]
			}
			out = append(out, known[n])
		}
		return
	}
	n := map[string]int{}
	for _, x := range data.Standard() {
		for _, c := range x.Deck {
			n[c]++
		}
	}
	var sixty []string
	for c := range n {
		sixty = append(sixty, c)
	}
	slices.SortFunc(sixty, func(a, b string) int { return (n[b]-n[a])*2 + strings.Compare(a, b) })
	for _, l := range [][]string{data.Commander().Popular, s.cards.Names} {
		for _, c := range l {
			if _, ok := n[c]; !ok {
				n[c] = 0
				sixty = append(sixty, c)
			}
		}
	}
	out := map[string][]*find.Card{"": list(data.Commander().Popular), limited.Sixty: list(sixty)}
	for _, x := range data.Sets() {
		for r, l := range x.Cards {
			for _, n := range l {
				if c := known[n]; c != nil {
					c.Sets[x.Code] = r
				}
			}
		}
	}
	return out
}

// setNames are the names of all sets, by code.
func (s *Server) setNames() map[string]string {
	out := map[string]string{}
	for c, x := range s.sets {
		out[c] = x.Name
	}
	return out
}

// handleSources gives the cards that somebody's browser is to look through by itself.
func (s *Server) handleSources(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Names []string
		Sets  bool
	}
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	want := map[string]bool{}
	for _, n := range in.Names[:min(len(in.Names), 1000)] {
		want[n] = true
	}
	cards := map[string]find.Source{}
	for _, x := range s.search()[limited.Sixty] { // which has every card
		if want[x.Def.Name] {
			cards[x.Def.Name] = x.Source()
		}
	}
	out := map[string]any{"cards": cards}
	if in.Sets {
		out["sets"] = s.setNames()
	}
	large(w, r, out)
}

// handleCards finds cards within a colour identity; see
// package find. Without a query they are the most played ones.
func (s *Server) handleCards(w http.ResponseWriter, r *http.Request, p *store.Player) {
	var in struct {
		Q      string
		Colors *uint8 // any if there are none
		Not    []string
		Format string // as in limited.Brew
	}
	if err := read(w, r, &in); err != nil {
		reply(w, nil, err)
		return
	}
	q := []rune(in.Q)
	if len(q) > 300 {
		reply(w, nil, fail("that is too long to search for"))
		return
	}
	query, err := find.Parse(in.Q, func(n string) string { return find.SetCode(s.setNames(), n) })
	if err != nil {
		reply(w, nil, userError{err})
		return
	}
	not := map[string]bool{}
	for _, n := range in.Not {
		not[n] = true
	}
	var named, rest []string
	const most = 60
	for _, x := range s.search()[in.Format] {
		n := x.Def.Name
		if in.Colors != nil && x.Identity&^*in.Colors != 0 || not[n] || query.Empty && x.Def.Is("Basic") || !query.Match(x) {
			continue
		}
		if query.Named(x) {
			named = append(named, n)
		} else {
			rest = append(rest, n)
		}
	}
	all := append(named, rest...)
	out := []*limited.Card{}
	for _, n := range all[:min(len(all), most)] {
		out = append(out, s.brewCard(n))
	}
	reply(w, map[string]any{"cards": out, "total": len(all)}, nil)
}

// ---- reading decks from elsewhere

var archidekt = regexp.MustCompile(`^(?:https?://)?(?:www\.)?archidekt\.com/(?:api/)?decks/(\d{1,12})\b`)

var errMoxfield = fail("Moxfield does not let other sites read its decks. Open the deck there, choose More, then Export, copy the list, and paste it here")

// fetchList reads the deck at an address as a list. Nothing but the number of
// the deck is taken from the address.
func fetchList(ctx context.Context, link string) (name, list string, err error) {
	if strings.Contains(link, "moxfield.") {
		return "", "", errMoxfield
	}
	m := archidekt.FindStringSubmatch(link)
	if m == nil {
		return "", "", fail("only links to Archidekt can be read. From anywhere else, copy the list and paste it here")
	}
	ctx, done := context.WithTimeout(ctx, 12*time.Second)
	defer done()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://archidekt.com/api/decks/"+m[1]+"/", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "deck-import/1.0")
	req.Header.Set("Accept", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("error: reading a deck: %v", err)
		return "", "", fail("Archidekt does not answer. Copy the list there and paste it here")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", fail("Archidekt does not show that deck. It may be private")
	}
	var d archidektDeck
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&d); err != nil {
		return "", "", fail("the answer from Archidekt could not be read. Copy the list there and paste it here")
	}
	return d.Name, d.list(), nil
}

type archidektDeck struct {
	Name       string
	Categories []struct {
		Name     string
		Included bool `json:"includedInDeck"`
		Premier  bool `json:"isPremier"`
	}
	Cards []struct {
		Quantity   int
		Categories []string
		Card       struct {
			OracleCard struct{ Name string } `json:"oracleCard"`
		}
	}
}

func (d *archidektDeck) list() string {
	out, lead := map[string]bool{}, map[string]bool{"Commander": true}
	for _, c := range d.Categories {
		out[c.Name], lead[c.Name] = !c.Included, c.Premier && c.Name != "Companion"
	}
	leads, rest := "Commander\n", "\nDeck\n"
	for _, c := range d.Cards {
		first := ""
		if len(c.Categories) > 0 {
			first = c.Categories[0]
		}
		l := fmt.Sprintf("%d %s\n", c.Quantity, c.Card.OracleCard.Name)
		if lead[first] {
			leads += l
		} else if !out[first] {
			rest += l
		}
	}
	return leads + rest
}
