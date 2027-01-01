package forge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Quest is a quest as Forge describes it. Its texts have places for the names of what it
// is about, such as $(poi_1) for the place of its first stage.
type Quest struct {
	ID                            int
	Name, Description             string
	RewardDescription             string
	StoryQuest, AutoTrack         bool
	OfferDialog, Prologue         *Dialog
	Epilogue, FailureDialog       *Dialog
	Stages                        []Stage
	QuestSourceTags, QuestPOITags []string
}

// Stage is one thing to do. It begins when the stages before it are done.
type Stage struct {
	ID                             int
	Name, Description              string
	Objective                      string // such as Travel, Clear or Defeat
	PrerequisiteIDs                []int
	Prologue, Epilogue             *Dialog
	FailureDialog                  *Dialog
	POITags                        []string // what the place has to be
	POIToken                       string   // or the place of another stage
	Here, AnyPOI, WorldMapOK       bool
	AllowInactivePOI               bool
	Count1, Count2, Count3, Count4 int // for places, how far away of all, in percent, and how much more or less
	EnemyTags, EnemyExcludeTags    []string
	MixedEnemies                   bool
	MapFlag                        string
	MapFlagValue                   int
	ItemNames                      []string
}

// UnmarshalJSON takes the number of a flag in quotes too, as Forge has it in one place.
func (f *Flag) UnmarshalJSON(b []byte) error {
	var x struct {
		Key, Op string
		Val     json.RawMessage
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	f.Key, f.Op, f.Val = x.Key, x.Op, 0
	if v := string(bytes.Trim(x.Val, `"`)); v != "" && v != "null" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("flag %s: %w", x.Key, err)
		}
		f.Val = n
	}
	return nil
}

// Quests are all there are, by number.
func (p *Plane) Quests() (map[int]*Quest, error) {
	var l []*Quest
	err := p.JSON("world/quests.json", &l)
	out := map[int]*Quest{}
	for _, x := range l {
		out[x.ID] = x
	}
	return out, err
}

// Tags are what enemies are said to be, by name.
func (p *Plane) Tags() (map[string][]string, error) {
	var l []struct {
		Name      string
		QuestTags []string
	}
	err := p.JSON("world/enemies.json", &l)
	out := map[string][]string{}
	for _, x := range l {
		out[x.Name] = x.QuestTags
	}
	return out, err
}

// Task is a quest that a saved game is in the middle of.
type Task struct {
	ID      int
	Source  string // where it was given out, or ""
	Tracked bool
	Stages  []TaskStage
}

type TaskStage struct {
	Status       string // INACTIVE, ACTIVE, COMPLETE or FAILED
	Done, Lost   int
	Began, Ended bool // what is said then was said
	Enemy        string
	Place        string // the name of its kind, or ""
	X, Y         float64
}

func (v values) tasks() (out []Task) {
	for _, x := range v.list("quests") {
		o, _ := x.(*Object)
		if o == nil {
			continue
		}
		t := Task{}
		t.ID, _ = plain(o.Fields["id"]).(int)
		t.Source, _ = o.Fields["sourceID"].(string)
		t.Tracked, _ = o.Fields["isTracked"].(bool)
		l, _ := o.Fields["stages"].([]any)
		for _, y := range l {
			z, _ := y.(*Object)
			if z == nil {
				continue
			}
			g := TaskStage{}
			if e, ok := z.Fields["status"].(Enum); ok {
				g.Status = e.Name
			}
			g.Done, _ = plain(z.Fields["progress3"]).(int)
			g.Lost, _ = plain(z.Fields["progress4"]).(int)
			g.Began, _ = z.Fields["prologueDisplayed"].(bool)
			g.Ended, _ = z.Fields["epilogueDisplayed"].(bool)
			if e, ok := z.Fields["targetEnemyData"].(*Object); ok {
				g.Enemy, _ = e.Fields["name"].(string)
			}
			if p, ok := z.Fields["targetPOI"].(*Object); ok {
				d, _ := p.Fields["data"].(*Object)
				at, _ := p.Fields["position"].(*Object)
				if d != nil && at != nil {
					g.Place, _ = d.Fields["name"].(string)
					g.X, g.Y = number(at.Fields["x"]), number(at.Fields["y"])
				}
			}
			t.Stages = append(t.Stages, g)
		}
		out = append(out, t)
	}
	return
}

func number(v any) float64 {
	switch v := plain(v).(type) {
	case float32:
		return float64(v)
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

// flags are the quest flags of a player and those of the character, together.
func (v values) flags() map[string]int {
	out := map[string]int{}
	for _, k := range []string{"characterFlags", "questFlags"} {
		keys, vals := v.list(k+"Key"), v.list(k+"Value")
		for i := range min(len(keys), len(vals)) {
			if s, ok := keys[i].(string); ok {
				out[s], _ = vals[i].(int)
			}
		}
	}
	return out
}

// Find is the number in Places of the place that a task speaks of, or -1.
func (w *World) Find(g TaskStage) int {
	for i, p := range w.Places {
		if p.Name == g.Place && p.X == g.X && p.Y == float64(w.H*Unit)-g.Y {
			return i
		}
	}
	return -1
}

// Source is the number of the place where a task was given out, or -1.
func (w *World) Source(t Task) int {
	if t.Source != "" {
		for i, p := range w.Places {
			if strings.HasPrefix(t.Source, w.key(p)) {
				return i
			}
		}
	}
	return -1
}
