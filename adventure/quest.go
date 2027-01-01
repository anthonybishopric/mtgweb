package adventure

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Quest is a quest that the player has, or was offered. What it is about is in Forge's
// data, under its ID; this is how far it has come.
type Quest struct {
	N      int    `json:"n"`
	ID     int    `json:"id"`
	From   int    `json:"from"` // the town that gave it out, or -1
	State  string `json:"state,omitempty"`
	Track  bool   `json:"track,omitempty"`
	Began  bool   `json:"began,omitempty"` // its first words were said
	Stages []Step `json:"stages"`
}

// A quest is underway in state "". The others are kept only until everything is said.
const (
	offered = "offer"
	done    = "done"
	failed  = "failed"
	active  = "on" // of stages
)

// Step is a stage of a quest.
type Step struct {
	State string `json:"state,omitempty"` // "" until those before it are done
	Place int    `json:"place"`           // where to go, or -1
	Enemy string `json:"enemy,omitempty"` // whom to beat
	Count int    `json:"count,omitempty"`
	Lost  int    `json:"lost,omitempty"`
	Began bool   `json:"began,omitempty"`
	Ended bool   `json:"ended,omitempty"`
}

// event is something that quests may wait for.
type event struct {
	kind  string // enter, leave, duel, flight, arena or quest
	won   bool
	clear bool   // nobody is left on the floor
	enemy string // by Forge's name
	quest int    // whose enemy it was, or for quest, the one that was finished
}

// maxBoard is how many quests from boards one can have at a time, as in Forge.
const maxBoard = 5

// On tells an adventure in which world it is. Quests need to know.
func (s *Save) On(w *World) *Save {
	s.world = w
	return s
}

func (s *Save) quest(n int) *Quest {
	for _, q := range s.Quests {
		if q.N == n {
			return q
		}
	}
	return nil
}

// Hidden tells whether a place is not on the map yet. Some show up when a flag is set.
func (s *Save) Hidden(k *Kit, p *Place) bool {
	if k == nil {
		return p.Hidden
	}
	x, ok := k.site(p)
	if !ok || len(x.QuestFlagsToActivate) == 0 {
		return p.Hidden && !ok
	}
	return slices.ContainsFunc(x.QuestFlagsToActivate, func(f forge.Flag) bool { return !compare(s.Flags[f.Key], f.Op, f.Val) })
}

func all(want, have []string) bool {
	return !slices.ContainsFunc(want, func(t string) bool { return !slices.Contains(have, t) })
}

// tagged are the places that a stage can mean, by their numbers.
func (s *Save) tagged(k *Kit, st *forge.Stage) (out []*Place) {
	if s.world == nil {
		return
	}
	for i := range s.world.Places {
		p := &s.world.Places[i]
		if x, ok := k.site(p); ok && all(st.POITags, x.QuestTags) && (st.AllowInactivePOI || !s.Hidden(k, p)) {
			out = append(out, p)
		}
	}
	return
}

// foes are the enemies that a stage can mean. Those that rule a place are meant only if
// it asks for them.
func (k *Kit) foes(st *forge.Stage) (out []string) {
	for _, n := range k.Folk {
		if t := k.Tags[n]; all(st.EnemyTags, t) && !slices.ContainsFunc(st.EnemyExcludeTags, func(x string) bool { return slices.Contains(t, x) }) &&
			(!slices.Contains(t, "Boss") || slices.Contains(st.EnemyTags, "Boss")) {
			out = append(out, n)
		}
	}
	return
}

// issue makes a quest: it chooses the places and enemies that it is about. It is nil if
// this world has none that would do.
func (s *Save) issue(k *Kit, id, from int) *Quest {
	x := k.Quests[id]
	if x == nil {
		return nil
	}
	q := &Quest{ID: id, From: from}
	for i := range x.Stages {
		st := &x.Stages[i]
		g := Step{Place: -1}
		switch {
		case st.WorldMapOK:
		case st.Objective == "Hunt" || strings.HasPrefix(st.Objective, "HaveReputation"):
		case st.AnyPOI:
			if st.Objective != "Leave" && len(st.POITags) > 0 && len(s.tagged(k, st)) == 0 {
				return nil
			}
		case st.POIToken != "":
			n, _ := strconv.Atoi(strings.Trim(st.POIToken, "$(poi_)"))
			for j := range i {
				if x.Stages[j].ID == n {
					g.Place = q.Stages[j].Place
				}
			}
		case st.Here:
			if g.Place = s.last(); g.Place < 0 { // the closest town will do
				for _, p := range s.tagged(k, &forge.Stage{POITags: []string{"Town"}}) {
					if at := s.world.place(g.Place); at == nil || s.far(p) < s.far(at) {
						g.Place = p.ID
					}
				}
			}
		default:
			l := s.tagged(k, st)
			if st.Objective == "Arena" {
				l = slices.DeleteFunc(l, func(p *Place) bool { return !k.arena(p) })
			}
			if len(l) == 0 {
				return nil
			}
			slices.SortStableFunc(l, func(a, b *Place) int { return cmp.Compare(s.far(a), s.far(b)) })
			at, more := st.Count1*len(l)/100, st.Count2*len(l)/100
			at += int(float64(more) * (rand.Float64()*2 - 1))
			g.Place = l[min(max(at, 0), len(l)-1)].ID
		}
		if st.Objective == "Arena" {
			if p := s.world.place(g.Place); p == nil || !k.arena(p) {
				return nil
			}
		}
		if st.Objective == "Hunt" || st.Objective == "Defeat" {
			l := k.foes(st)
			if len(l) == 0 {
				return nil
			}
			if !st.MixedEnemies {
				g.Enemy = l[rand.IntN(len(l))]
			}
		}
		q.Stages = append(q.Stages, g)
	}
	s.LastQuest++
	q.N = s.LastQuest
	return q
}

// arena tells whether a town has an arena that is open.
func (k *Kit) arena(p *Place) bool {
	x, ok := k.site(p)
	if !ok {
		return false
	}
	f, err := k.Floor(x.Map)
	return err == nil && slices.ContainsFunc(f.Things, func(t *forge.Thing) bool { return t.Kind == "arena" && t.Arena != nil })
}

func (s *Save) far(p *Place) float64 {
	return math.Hypot((float64(p.X)+.5)*Tile-s.X, (float64(p.Y)+.5)*Tile-s.Y)
}

// last is the place that the player is in or was in last, or -1.
func (s *Save) last() int {
	if s.Inside != nil {
		return s.Inside.Place
	}
	return s.Last - 1
}

// accept takes on a quest. Dungeons that it leads to are as they were at first.
func (s *Save) accept(k *Kit, q *Quest) {
	q.State = ""
	if s.Inside != nil && s.commonly(s.Inside.Place) && slices.ContainsFunc(q.Stages, func(g Step) bool { return g.Place == s.Inside.Place }) {
		s.own(s.Inside.Place)
	}
	if s.quest(q.N) == nil {
		s.Quests = append(s.Quests, q)
	}
	for i := range q.Stages {
		p := s.world.place(q.Stages[i].Place)
		if p == nil || s.Inside != nil && s.Inside.Place == p.ID {
			continue
		}
		if x, _ := k.site(p); slices.Contains([]string{"cave", "dungeon", "sidebosseasy", "sidebossmoderate", "sidebosshard"}, strings.ToLower(x.Type)) {
			for key, d := range s.Done {
				if strings.HasPrefix(key, floorKey(p.ID, "")) {
					d.Gone = nil
				}
			}
		}
	}
	if k.Quests[q.ID].AutoTrack || !slices.ContainsFunc(s.Quests, func(q *Quest) bool { return q.Track }) {
		s.track(q)
	}
}

func (s *Save) track(q *Quest) {
	for _, x := range s.Quests {
		x.Track = x == q
	}
}

// Give has the player take on a quest that nobody asks them about.
func (s *Save) Give(k *Kit, id int) {
	if s.world == nil || slices.ContainsFunc(s.Quests, func(q *Quest) bool { return q.ID == id && q.State != done && q.State != failed }) {
		return
	}
	if q := s.issue(k, id, -1); q != nil {
		s.accept(k, q)
		s.settle(k)
	}
}

// Begin starts the story of a new character, if the world has the place for it.
func (s *Save) Begin(k *Kit) {
	for i := range s.world.Places {
		p := &s.world.Places[i]
		x, ok := k.site(p)
		if !ok || !slices.Contains(x.QuestTags, "Spawn") {
			continue
		}
		s.Inside, s.Last = &Inside{Place: p.ID}, p.ID+1
		if s.arrive(k, x.Map, "", 0) != nil {
			s.Inside = nil
			return
		}
		s.Give(k, 28)
		return
	}
}

// at tells whether the player is where a stage wants them.
func (s *Save) at(k *Kit, st *forge.Stage, g *Step) bool {
	if s.Inside == nil {
		return st.WorldMapOK
	}
	if g.Place >= 0 {
		return g.Place == s.Inside.Place
	}
	return (st.AnyPOI || strings.HasPrefix(st.Objective, "HaveReputation")) && s.is(k, s.Inside.Place, st.POITags)
}

func (s *Save) is(k *Kit, place int, tags []string) bool {
	p := s.world.place(place)
	if p == nil {
		return false
	}
	x, _ := k.site(p)
	return all(tags, x.QuestTags)
}

// happen tells all quests what has come to pass.
func (s *Save) happen(k *Kit, e event) {
	if s.world == nil {
		return
	}
	for _, q := range s.Quests {
		x := k.Quests[q.ID]
		if q.State != "" || x == nil || e.kind == "quest" && e.quest == q.N {
			continue
		}
		for i := range min(len(q.Stages), len(x.Stages)) {
			if q.Stages[i].State == active {
				s.hear(k, q, &x.Stages[i], &q.Stages[i], e)
			}
		}
	}
	s.settle(k)
}

func (s *Save) hear(k *Kit, q *Quest, st *forge.Stage, g *Step, e event) {
	more := func() {
		if g.Count++; g.Count >= st.Count3 {
			g.State = done
		}
	}
	less := func() {
		if g.Lost++; st.Count4 > 0 && g.Lost >= st.Count4 {
			g.State = failed
		}
	}
	switch st.Objective {
	case "Hunt": // for one enemy, wherever they meet
		if e.quest != q.N || e.kind != "duel" && e.kind != "flight" {
			return
		}
		switch {
		case e.kind == "flight":
			g.State = failed
		case e.won:
			g.State = done
		default:
			less()
		}
		return
	case "CompleteQuest": // it counts where that one was from
		if o := s.quest(e.quest); e.kind == "quest" && o != nil && o.From >= 0 && (g.Place == o.From || st.AnyPOI && s.is(k, o.From, st.POITags)) {
			more()
		}
		return
	}
	if !s.at(k, st, g) || e.kind == "duel" && !k.meant(st, g, e.enemy) {
		return
	}
	switch st.Objective {
	case "Clear":
		if e.won && e.clear {
			g.State = done
		}
	case "Defeat":
		if e.kind == "duel" && e.won {
			more()
		} else if e.kind == "duel" {
			less()
		}
	case "Arena":
		if e.kind == "arena" && e.won {
			more()
		}
	case "Leave":
		if e.kind == "leave" {
			more()
		}
	case "Travel", "Delivery":
		more()
	}
}

// meant tells whether an enemy is one that a stage is about.
func (k *Kit) meant(st *forge.Stage, g *Step, enemy string) bool {
	if g.Enemy != "" {
		return g.Enemy == enemy
	}
	t := k.Tags[enemy]
	return all(st.EnemyTags, t) && !slices.ContainsFunc(st.EnemyExcludeTags, func(x string) bool { return slices.Contains(t, x) })
}

// met tells whether what a stage waits for is the case already.
func (s *Save) met(k *Kit, st *forge.Stage, g *Step) bool {
	switch st.Objective {
	case "QuestFlag", "CharacterFlag":
		n, ok := s.Flags[st.MapFlag]
		return ok && n >= st.MapFlagValue
	case "MapFlag":
		if s.Inside == nil || !s.at(k, st, g) {
			return false
		}
		n, ok := s.done().Flags[st.MapFlag]
		return ok && n >= st.MapFlagValue
	case "Fetch":
		n := 0
		for _, it := range s.Items {
			if slices.Contains(st.ItemNames, it.Name) {
				n++
			}
		}
		return n >= max(st.Count1, 1)
	case "HaveReputation", "HaveReputationInCurrentLocation":
		return s.Inside != nil && s.at(k, st, g) && s.Fame[s.Inside.Place] >= st.Count3
	}
	return false
}

// settle goes on to the next stages, ends what is over, and lines up what is to be said.
func (s *Save) settle(k *Kit) {
	for again := true; again; {
		again = false
		for _, q := range slices.Clone(s.Quests) {
			x := k.Quests[q.ID]
			if q.State != "" || x == nil {
				continue
			}
			n := min(len(q.Stages), len(x.Stages))
			for more := true; more; {
				more = false
				var ids []int
				for i := range n {
					if q.Stages[i].State == done {
						ids = append(ids, x.Stages[i].ID)
					}
				}
				for i := range n {
					st, g := &x.Stages[i], &q.Stages[i]
					if g.State == "" && !slices.ContainsFunc(st.PrerequisiteIDs, func(id int) bool { return !slices.Contains(ids, id) }) {
						g.State = active
					}
					if g.State == active && s.met(k, st, g) {
						g.State, more = done, true
					}
				}
			}
			say := func(part string, stage int, d *forge.Dialog) {
				if d != nil && (d.Text != "" || len(d.Options)+len(d.Action) > 0) {
					s.Says = append(s.Says, &Talk{Quest: q.N, Part: part, Stage: stage, At: []int{0}})
				}
			}
			if !q.Began {
				q.Began = true
				say("prologue", -1, x.Prologue)
			}
			over, lost := true, false
			for i := range n {
				st, g := &x.Stages[i], &q.Stages[i]
				if g.State != "" && !g.Began {
					g.Began = true
					say("prologue", i, st.Prologue)
				}
				if g.State == failed {
					lost = true
					say("failure", i, st.FailureDialog)
				}
				if g.State == done && !g.Ended {
					g.Ended = true
					say("epilogue", i, st.Epilogue)
				}
				over = over && g.State == done
			}
			switch {
			case lost:
				q.State, again = failed, true
				say("failure", -1, x.FailureDialog)
			case over:
				q.State, again = done, true
				say("epilogue", -1, x.Epilogue)
				if rand.Float64() <= .85 { // the town may have more to do today
					delete(s.Asked, q.From)
				}
				s.happen(k, event{kind: "quest", quest: q.N})
			}
			if q.State != "" {
				q.Track = false
			}
		}
	}
	s.sweep()
}

// sweep forgets quests that are over once everything about them is said.
func (s *Save) sweep() {
	s.Quests = slices.DeleteFunc(s.Quests, func(q *Quest) bool {
		return q.State != "" && !slices.ContainsFunc(s.Says, func(t *Talk) bool { return t.Quest == q.N })
	})
}

// Abandon gives up a quest from a board.
func (s *Save) Abandon(k *Kit, n int) error {
	q := s.quest(n)
	if q == nil || q.State != "" || k.Quests[q.ID] == nil {
		return errors.New("you do not have that quest")
	}
	if k.Quests[q.ID].StoryQuest {
		return errors.New("the story cannot be given up")
	}
	q.State, q.Track = failed, false
	if k.Quests[q.ID].FailureDialog != nil {
		s.Says = append(s.Says, &Talk{Quest: n, Part: "failure", Stage: -1, At: []int{0}})
	}
	s.sweep()
	return nil
}

// Follow has the map point the way to a quest, or to none with 0.
func (s *Save) Follow(n int) error {
	q := s.quest(n)
	if n != 0 && (q == nil || q.State != "") {
		return errors.New("you do not have that quest")
	}
	s.track(q)
	return nil
}

// ask looks at the board of a town.
func (s *Save) ask(k *Kit, t *forge.Thing, now time.Time) {
	from := s.Inside.Place
	say := func(part string, n int) {
		s.Says = append(s.Says, &Talk{Quest: n, Part: part, Stage: -1, At: []int{0}})
	}
	boards := 0
	for _, q := range s.Quests {
		if q.State == "" && q.From == from {
			say("busy", q.N)
			return
		}
		if q.State == "" && q.From >= 0 {
			boards++
		}
	}
	day := int(now.Unix() / 86400)
	if last, ok := s.Asked[from]; ok && last >= day {
		say("tomorrow", 0)
		return
	}
	if boards >= maxBoard {
		say("full", 0)
		return
	}
	var ids []int
	for _, id := range slices.Sorted(maps.Keys(k.Quests)) {
		if x := k.Quests[id]; !x.StoryQuest && x.OfferDialog != nil && len(x.OfferDialog.Options) > 0 && slices.Contains(x.QuestSourceTags, t.Board) && !slices.ContainsFunc(s.Quests, func(q *Quest) bool { return q.ID == id }) {
			ids = append(ids, id)
		}
	}
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	for _, id := range ids {
		if q := s.issue(k, id, from); q != nil {
			if s.Asked == nil {
				s.Asked = map[int]int{}
			}
			s.Asked[from] = day
			q.State = offered
			s.Quests = append(s.Quests, q)
			say("offer", q.N)
			return
		}
	}
	say("tomorrow", 0)
}

func plain(text, answer string) *forge.Dialog {
	return &forge.Dialog{Text: text, Options: []forge.Dialog{{Name: answer}}}
}

// root is what a talk that belongs to no floor begins with.
func (s *Save) root(k *Kit, t *Talk) *forge.Dialog {
	if t.Item != "" {
		if x := k.Items[t.Item]; x != nil {
			return x.DialogOnUse
		}
		return nil
	}
	q := s.quest(t.Quest)
	var x *forge.Quest
	if q != nil {
		x = k.Quests[q.ID]
	}
	switch t.Part {
	case "tomorrow":
		return plain("“We don’t have anything new for you to do right now. Come back tomorrow.”", "“Okay.” (Leave)")
	case "full":
		return plain("“Adventurer, we need your assistance!”", "“I can’t, I have far too many things to do right now.” (Your quest log is full)")
	}
	if x == nil {
		return nil
	}
	if t.Part == "busy" {
		return plain("“You haven’t finished the last thing we asked you to do!” ("+s.fill(k, q, x.Name)+")", "“Oh, right, let me go take care of that.”")
	}
	if t.Stage >= len(x.Stages) {
		return nil
	}
	l := map[string]*forge.Dialog{"offer": x.OfferDialog, "prologue": x.Prologue, "epilogue": x.Epilogue, "failure": x.FailureDialog}
	if t.Stage >= 0 {
		g := &x.Stages[t.Stage]
		l = map[string]*forge.Dialog{"prologue": g.Prologue, "epilogue": g.Epilogue, "failure": g.FailureDialog}
	}
	return l[t.Part]
}

// Present begins what is to be said next, if nothing else is going on.
func (s *Save) Present(k *Kit, cards Cards, out *Turn) {
	for len(s.Says) > 0 && !s.Says[0].Open && s.Duel == nil && (s.Inside == nil || s.Inside.Talk == nil && s.Inside.Fight == 0 && s.Inside.Bout == nil) {
		t := s.Says[0]
		t.Open = true
		f, _, d := s.line(k)
		if d == nil || !s.holds(f, d.Condition) {
			s.hush()
			continue
		}
		for i := range d.Action {
			s.act(k, cards, f, nil, &d.Action[i], out)
		}
		if d.Text == "" && len(d.Options) == 0 {
			s.hush()
		}
	}
}

// hush ends the talk that is on, unless it is about something on a floor.
func (s *Save) hush() {
	if len(s.Says) > 0 && s.Says[0].Open {
		s.Says = s.Says[1:]
	}
	s.sweep()
}

var token = regexp.MustCompile(`\$\((poi|biome|enemy)_(\d+)\)|\$\((\w+)\)`)

// fill puts the names of what a quest is about into its texts.
func (s *Save) fill(k *Kit, q *Quest, text string) string {
	if q == nil {
		return text
	}
	x := k.Quests[q.ID]
	return token.ReplaceAllStringFunc(text, func(t string) string {
		m := token.FindStringSubmatch(t)
		switch m[3] {
		case "playername":
			return cmp.Or(s.Name, "traveler")
		case "playerrace":
			return s.people()
		case "currentbiome":
			return "this land"
		}
		n, _ := strconv.Atoi(m[2])
		for i := range min(len(q.Stages), len(x.Stages)) {
			if x.Stages[i].ID != n {
				continue
			}
			p := s.world.place(q.Stages[i].Place)
			switch {
			case m[1] == "poi" && p != nil:
				return p.Name
			case m[1] == "biome" && p != nil:
				return townLands[p.Biome]
			case m[1] == "enemy" && q.Stages[i].Enemy != "":
				return cmp.Or(k.Names[q.Stages[i].Enemy], q.Stages[i].Enemy)
			}
		}
		return map[string]string{"poi": "that place", "biome": "that land", "enemy": "enemy"}[m[1]]
	})
}

// people is what the player's hero is.
func (s *Save) people() string {
	n, _, _ := strings.Cut(s.Hero, "_")
	return cmp.Or(n, "stranger")
}

// gainFame changes the reputation at a place that a quest speaks of, or else here.
func (s *Save) gainFame(k *Kit, q *Quest, ref string, n int) {
	at := s.last()
	if m := token.FindStringSubmatch(ref); m != nil && q != nil {
		id, _ := strconv.Atoi(m[2])
		x := k.Quests[q.ID]
		for i := range min(len(q.Stages), len(x.Stages)) {
			if x.Stages[i].ID == id && q.Stages[i].Place >= 0 {
				at = q.Stages[i].Place
			}
		}
	}
	if at < 0 {
		return
	}
	if s.Fame == nil {
		s.Fame = map[int]int{}
	}
	s.Fame[at] += n
}

// standing is what prices here are multiplied with: the reputation makes them lower or
// higher by up to a tenth.
func (s *Save) standing() float64 {
	if s.Inside == nil {
		return 1
	}
	return 1 - .005*float64(max(-20, min(20, s.Fame[s.Inside.Place])))
}

// hunted are the enemies that quests want on the map: those to look for, and those that
// come by themselves, by the number of their quest.
func (s *Save) hunted(k *Kit) (look []string, come map[int]string) {
	come = map[int]string{}
	if k == nil {
		return
	}
	for _, q := range s.Quests {
		x := k.Quests[q.ID]
		if q.State != "" || x == nil {
			continue
		}
		for i := range min(len(q.Stages), len(x.Stages)) {
			g, st := &q.Stages[i], &x.Stages[i]
			switch {
			case g.State != active:
			case st.Objective == "Hunt":
				come[q.N] = g.Enemy
			case st.Objective == "Defeat" && st.WorldMapOK && g.Enemy != "":
				look = append(look, g.Enemy)
			case st.Objective == "Defeat" && st.WorldMapOK:
				look = append(look, k.foes(st)...)
			}
		}
	}
	return
}

// Task is a quest in the player's log.
type Task struct {
	N      int      `json:"n"`
	Name   string   `json:"name"`
	Text   string   `json:"text,omitempty"`
	Pays   string   `json:"pays,omitempty"`
	From   string   `json:"from,omitempty"`
	Story  bool     `json:"story,omitempty"`
	Track  bool     `json:"track,omitempty"`
	Do     []ToDo   `json:"do"`
	Places []int    `json:"places,omitempty"` // where to go, any of them
	Foes   []string `json:"foes,omitempty"`
}

type ToDo struct {
	Name  string `json:"name"`
	Text  string `json:"text,omitempty"`
	Place string `json:"place,omitempty"`
	Count int    `json:"count,omitempty"`
	Of    int    `json:"of,omitempty"`
}

// Log is all quests underway.
func (s *Save) Log(k *Kit) []Task {
	out := []Task{}
	if s.world == nil {
		return out
	}
	for _, q := range s.Quests {
		x := k.Quests[q.ID]
		if q.State != "" || x == nil {
			continue
		}
		t := Task{N: q.N, Name: s.fill(k, q, x.Name), Text: s.fill(k, q, x.Description), Pays: s.fill(k, q, x.RewardDescription), Story: x.StoryQuest, Track: q.Track, Do: []ToDo{}}
		if p := s.world.place(q.From); p != nil {
			t.From = p.Name
		}
		for i := range min(len(q.Stages), len(x.Stages)) {
			g, st := &q.Stages[i], &x.Stages[i]
			if g.State != active {
				continue
			}
			d := ToDo{Name: s.fill(k, q, st.Name), Text: s.fill(k, q, st.Description)}
			if st.Count3 > 1 && st.Objective != "Hunt" {
				d.Count, d.Of = g.Count, st.Count3
			}
			if p := s.world.place(g.Place); p != nil {
				d.Place = p.Name
				t.Places = append(t.Places, p.ID)
			} else if !st.WorldMapOK && len(st.POITags) > 0 && (st.AnyPOI || strings.HasPrefix(st.Objective, "HaveReputation")) {
				for _, p := range s.tagged(k, st) {
					t.Places = append(t.Places, p.ID)
				}
			}
			if st.Objective == "Hunt" || st.Objective == "Defeat" {
				if g.Enemy != "" {
					t.Foes = append(t.Foes, g.Enemy)
				} else {
					t.Foes = append(t.Foes, k.foes(st)...)
				}
			}
			t.Do = append(t.Do, d)
		}
		out = append(out, t)
	}
	return out
}

// Tasks takes over the quests that a saved game of Forge is in the middle of.
func (s *Save) Tasks(k *Kit, f *forge.Save) {
	for _, t := range f.Tasks {
		x := k.Quests[t.ID]
		if x == nil || len(x.Stages) != len(t.Stages) {
			continue // one that Forge has changed since
		}
		s.LastQuest++
		q := &Quest{N: s.LastQuest, ID: t.ID, From: f.World.Source(t), Track: t.Tracked, Began: true}
		for i, g := range t.Stages {
			st := Step{State: map[string]string{"ACTIVE": active, "COMPLETE": done, "FAILED": failed}[g.Status], Place: f.World.Find(g), Count: g.Done, Lost: g.Lost, Began: g.Began, Ended: g.Ended}
			if o := x.Stages[i].Objective; (o == "Hunt" || o == "Defeat") && !x.Stages[i].MixedEnemies {
				st.Enemy = g.Enemy
			}
			q.Stages = append(q.Stages, st)
		}
		s.Quests = append(s.Quests, q)
	}
	s.settle(k)
}

func (q *Quest) String() string { return fmt.Sprintf("%d (%d) %s %+v", q.N, q.ID, q.State, q.Stages) }
