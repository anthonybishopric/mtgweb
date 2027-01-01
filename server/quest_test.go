package server

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure"
	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// quester goes after quests without playing any duels.
type quester struct {
	t    *testing.T
	s    *Server
	w    *adventure.World
	save *adventure.Save
	r    *rand.Rand
	log  []string
}

// listen answers whatever is said, and takes on what is offered.
func (q *quester) listen() {
	out := &adventure.Turn{}
	for i := 0; i < 500; i++ {
		q.save.Present(q.s.kit, cardInfo{q.s}, out)
		x := q.save.Speech(q.s.world, q.w, q.s.kit)
		if x == nil {
			return
		}
		if strings.Contains(x.Text, "$(") {
			q.t.Errorf("a name is missing: %s", x.Text)
		}
		l := slices.DeleteFunc(slices.Clone(x.Options), func(o adventure.Option) bool {
			return o.Off || strings.Contains(o.Text, "Decline") || strings.Contains(o.Text, "Future release")
		})
		if len(l) == 0 {
			l = x.Options
		}
		n := l[q.r.IntN(len(l))].N
		for _, o := range l {
			if strings.Contains(o.Text, "Accept") {
				n = o.N
			}
		}
		if _, err := q.save.Answer(q.s.kit, cardInfo{q.s}, n); err != nil {
			q.t.Fatal(err, x)
		}
	}
	q.t.Fatal("the talk never ends")
}

func (q *quester) goTo(id int) {
	if q.save.Inside != nil {
		if q.save.Inside.Place == id {
			return
		}
		q.save.Leave(q.s.kit)
		q.listen()
	}
	for _, p := range q.w.Places {
		if p.ID == id {
			q.save.X, q.save.Y = (float64(p.X)+.5)*adventure.Tile, (float64(p.Y)+.5)*adventure.Tile
			if err := q.save.Enter(q.w, q.s.kit); err != nil {
				q.t.Fatal(p, err)
			}
			if q.save.Inside.Place != id {
				q.t.Fatalf("%d is in the way of %d", q.save.Inside.Place, id)
			}
			q.listen()
			return
		}
	}
	q.t.Fatal("no place", id)
}

func (q *quester) win(d adventure.Duel) {
	q.save.Duel = &d
	q.save.Finish(q.s.world, q.w, q.s.kit, cardInfo{q.s}, true, 20, 5)
	q.save.Reward = nil
	q.listen()
}

func (q *quester) board() *forge.Thing {
	f, err := q.s.kit.Floor(q.save.Inside.Map)
	if err != nil {
		q.t.Fatal(err)
	}
	for _, t := range f.Things {
		if t.Kind == "quest" {
			return t
		}
	}
	return nil
}

// ask gets a quest from a town's board.
func (q *quester) ask() {
	b := q.board()
	q.save.Asked = nil
	q.save.Inside.X, q.save.Inside.Y = b.X+b.W/2, b.Y+b.H
	if _, err := q.save.Touch(q.s.kit, cardInfo{q.s}, b.ID); err != nil {
		q.t.Fatal(err)
	}
	q.listen()
}

// further does what a quest wants next.
func (q *quester) further(x *adventure.Quest) {
	k := q.s.kit
	tpl := k.Quests[x.ID]
	for i := range x.Stages {
		g, st := &x.Stages[i], &tpl.Stages[i]
		if g.State != "on" {
			continue
		}
		place := g.Place
		if place < 0 {
			for _, p := range q.w.Places {
				if site := k.Sites[p.Type]; !q.save.Hidden(k, &p) && (p.Type != "" || len(st.POITags) == 0 || slices.Contains(st.POITags, "Town") || slices.Contains(st.POITags, "QuestSource")) &&
					(p.Type == "" && (p.Kind == "town" || p.Kind == "capital") || p.Type != "" && !slices.ContainsFunc(st.POITags, func(t string) bool { return !slices.Contains(site.QuestTags, t) })) {
					place = p.ID
					break
				}
			}
		}
		q.log = append(q.log, fmt.Sprintf("%d.%d %s", x.ID, st.ID, st.Objective))
		switch st.Objective {
		case "Travel":
			if q.save.Inside != nil {
				q.save.Leave(k)
				q.listen()
			}
			if g.State == "on" {
				q.goTo(place)
			}
		case "Leave":
			if q.save.Inside == nil || g.Place >= 0 && q.save.Inside.Place != g.Place {
				q.goTo(place)
			}
			q.save.Leave(k)
			q.listen()
		case "Clear":
			q.goTo(place)
			for _, m := range q.floors() {
				f, _ := k.Floor(m)
				for _, t := range f.Things {
					if t.Kind == "enemy" && g.State == "on" {
						q.save.Inside.Map = f.Map
						q.win(adventure.Duel{Enemy: t.Enemy, Foe: &adventure.Foe{Thing: t.ID}})
					}
				}
			}
		case "Defeat", "Hunt":
			if place >= 0 && !st.WorldMapOK {
				q.goTo(place)
				f, _ := k.Floor(q.save.Inside.Map)
				for _, t := range f.Things {
					if t.Kind == "enemy" && slices.Contains(k.Tags[t.Enemy], "Captain") {
						q.win(adventure.Duel{Enemy: t.Enemy, Foe: &adventure.Foe{Thing: t.ID}})
					}
				}
				break
			}
			if q.save.Inside != nil {
				q.save.Leave(k)
				q.listen()
			}
			q.save.Moved = time.Now()
			q.save.Move(q.s.world, q.w, k, q.save.X, q.save.Y, time.Now())
			var want []string
			for _, t := range q.save.Log(k) {
				if t.N == x.N {
					want = t.Foes
				}
			}
			i := slices.IndexFunc(q.save.Roam, func(r adventure.Roamer) bool {
				return slices.Contains(want, r.Enemy) && (st.Objective == "Defeat" || r.Quest == x.N)
			})
			if i < 0 {
				q.t.Fatalf("quest %d: nobody of %v is about", x.ID, want)
			}
			q.win(adventure.Duel{Enemy: q.save.Roam[i].Enemy, Roam: q.save.Roam[i].ID})
		case "Arena":
			q.goTo(place)
			f, _ := k.Floor(q.save.Inside.Map)
			for _, t := range f.Things {
				if t.Kind != "arena" {
					continue
				}
				q.save.Gold = 100000
				if err := q.save.Join(q.s.world, q.s.kit, t); err != nil {
					q.t.Fatal(err)
				}
				for q.save.Inside.Bout != nil {
					q.save.Duel = &adventure.Duel{Enemy: "x", Foe: &adventure.Foe{Thing: t.ID, Arena: true}}
					q.save.Finish(q.s.world, q.w, k, cardInfo{q.s}, true, 20, 5)
				}
				q.listen()
			}
		case "CompleteQuest":
			q.goTo(place)
			if q.board() == nil {
				q.t.Fatal("no board in a town")
			}
			q.ask()
			if n := q.save.Quests[len(q.save.Quests)-1]; n != x && n.From >= 0 {
				for range 40 {
					if !slices.Contains(q.save.Quests, n) {
						break
					}
					q.further(n)
				}
			}
		case "Fetch":
			q.save.Gain(st.ItemNames[0])
			q.goTo(place)
			q.save.Leave(k)
			q.listen()
		case "MapFlag":
			q.goTo(place)
			f := floorDone(q.save)
			if f.Flags == nil {
				f.Flags = map[string]int{}
			}
			f.Flags[st.MapFlag] = st.MapFlagValue
			q.save.Leave(k)
			q.listen()
			q.goTo(place)
		case "QuestFlag":
			if q.save.Flags == nil {
				q.save.Flags = map[string]int{}
			}
			q.save.Flags[st.MapFlag] = max(st.MapFlagValue, q.save.Flags[st.MapFlag], 1)
			if q.save.Inside != nil {
				q.save.Leave(k)
			} else {
				q.goTo(0)
			}
			q.listen()
		default:
			q.t.Fatalf("quest %d wants %s", x.ID, st.Objective)
		}
		return
	}
}

// floors are all that can be reached from the one the player is on.
func (q *quester) floors() []string {
	l := []string{q.save.Inside.Map}
	for i := 0; i < len(l); i++ {
		if f, err := q.s.kit.Floor(l[i]); err == nil {
			for _, t := range f.Things {
				if (t.Kind == "entry" || t.Kind == "portal") && t.To != "" && !slices.Contains(l, t.To) {
					l = append(l, t.To)
				}
			}
		}
	}
	return l
}

func floorDone(s *adventure.Save) *adventure.Done {
	key := fmt.Sprintf("%d|%s", s.Inside.Place, s.Inside.Map)
	if s.Done == nil {
		s.Done = map[string]*adventure.Done{}
	}
	if s.Done[key] == nil {
		s.Done[key] = &adventure.Done{}
	}
	return s.Done[key]
}

func newQuester(t *testing.T, s *Server, seed uint64) *quester {
	sv, err := adventure.New(s.world, s.kit, adventure.Generate(s.world, seed), seed, adventure.Choice{Level: "Normal", Mode: "Constructed", Color: "W", Hero: s.world.Heroes[0]})
	if err != nil {
		t.Fatal(err)
	}
	w := adventure.Generate(s.world, seed)
	sv.On(w)
	return &quester{t: t, s: s, w: w, save: sv, r: rand.New(rand.NewPCG(seed, 5))}
}

// Every quest that boards can give out can be finished, and leaves nothing behind.
func TestBoardQuests(t *testing.T) {
	s := newHost(t).s
	for id, x := range s.kit.Quests {
		if x.StoryQuest || x.OfferDialog == nil || len(x.OfferDialog.Options) == 0 { // one has no words yet
			continue
		}
		q := newQuester(t, s, uint64(id))
		// A generated world has only some dungeons, and quests about the others are not given out there.
		for _, st := range x.Stages {
			for n, site := range s.kit.Sites {
				if !st.AnyPOI && len(st.POITags) > 0 && slices.Contains(site.QuestTags, "Hostile") && !slices.ContainsFunc(st.POITags, func(t string) bool { return !slices.Contains(site.QuestTags, t) }) {
					q.w.Places = append(q.w.Places, adventure.Place{ID: len(q.w.Places), Kind: "dungeon", Type: n, Name: n, X: 1 + 4*len(q.w.Places)%150, Y: 1})
					break
				}
			}
		}
		town := -1
		for _, p := range q.w.Places {
			if p.Kind == "town" || p.Kind == "capital" {
				q.goTo(p.ID)
				if b := q.board(); b != nil && slices.Contains(x.QuestSourceTags, b.Board) {
					town = p.ID
					break
				}
			}
		}
		if town < 0 {
			t.Logf("quest %d: no town of this world has it", id)
			continue
		}
		q.save.Quests = nil
		var got *adventure.Quest
		for range 400 {
			if q.save.Quests, q.save.Says = nil, nil; q.save.Inside == nil {
				q.goTo(town)
			}
			q.ask()
			if len(q.save.Quests) == 1 && q.save.Quests[0].ID == id {
				got = q.save.Quests[0]
				break
			}
		}
		if got == nil {
			t.Errorf("quest %d %s is never offered", id, x.Name)
			continue
		}
		for i := 0; i < 40 && slices.Contains(q.save.Quests, got); i++ {
			q.further(got)
		}
		if len(q.save.Quests)+len(q.save.Says) > 0 {
			t.Errorf("quest %d %s does not end: %v\n%v", id, x.Name, got, q.log)
		}
	}
}

// The story leads from the cave to the castles.
func TestStory(t *testing.T) {
	s := newHost(t).s
	for seed := range uint64(6) {
		q := newQuester(t, s, seed+100)
		q.save.Begin(s.kit)
		if q.save.Inside == nil || len(q.save.Quests) != 1 {
			t.Fatal("the story does not begin")
		}
		q.listen()
		had := map[int]bool{}
		for i := 0; i < 300 && !had[52]; i++ {
			for _, x := range q.save.Quests {
				had[x.ID] = true
			}
			i := slices.IndexFunc(q.save.Quests, func(x *adventure.Quest) bool { return s.kit.Quests[x.ID].StoryQuest })
			if i < 0 {
				break
			}
			q.further(q.save.Quests[i])
		}
		if !had[52] || q.save.Flags["mainQuest"] != 2 {
			t.Fatalf("seed %d: the story stops: %v %v\n%v", seed, q.save.Quests, q.save.Flags, q.log)
		}
		for _, p := range q.w.Places {
			if p.Kind == "castle" && q.save.Hidden(s.kit, &p) {
				t.Error("still hidden:", p)
			}
		}
	}
}

// What quests pay is here.
func TestQuestRewards(t *testing.T) {
	s := newHost(t).s
	var look func(id int, d *forge.Dialog)
	look = func(id int, d *forge.Dialog) {
		if d == nil {
			return
		}
		for _, a := range d.Action {
			if a.AddItem != "" && s.kit.Items[a.AddItem] == nil {
				t.Errorf("quest %d: no item %s", id, a.AddItem)
			}
			for _, r := range append(slices.Clone(a.GrantRewards), a.GrantRewardsChoice...) {
				if (r.Type == "card" || r.Type == "randomCard") && r.CardName == "" && len(cardInfo{s}.Find(r)) == 0 {
					t.Errorf("quest %d: no card for %+v", id, r)
				}
				if r.Type == "item" && r.ItemName != "" && s.kit.Items[r.ItemName] == nil {
					t.Errorf("quest %d: no item %s", id, r.ItemName)
				}
			}
		}
		for i := range d.Options {
			look(id, &d.Options[i])
		}
	}
	for id, x := range s.kit.Quests {
		for _, d := range []*forge.Dialog{x.OfferDialog, x.Prologue, x.Epilogue, x.FailureDialog} {
			look(id, d)
		}
		for i := range x.Stages {
			look(id, x.Stages[i].Prologue)
			look(id, x.Stages[i].Epilogue)
		}
	}
}
