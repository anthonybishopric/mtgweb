package adventure

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

// A world can be shared by several players. Each has a character of their own, with
// their own cards, gold, quests and shops. What they have in common is the land, and what
// has been done in its dungeons and castles: what one of them has beaten or taken is gone
// for all. Towns are left out, as what people say there depends on who asks, and so is
// any place that somebody has a quest for: they find it as if nobody had been there, or
// they could never finish the quest. When that is over, what they did there counts for all.

// Common is what the players of a world have done in its dungeons.
type Common struct {
	Done   map[string]*Done `json:"done,omitempty"` // as in Save
	Beaten []string         `json:"beaten,omitempty"`
}

// Share tells a save where to find what its world has in common. It is only loaded when it is needed.
func (s *Save) Share(k *Kit, load func() *Common) {
	s.common, s.kit = load, k
}

// commonly tells whether a place is the same for all players of a shared world.
func (s *Save) commonly(id int) bool {
	if s.common == nil || s.world == nil {
		return false
	}
	p := s.world.place(id)
	if p == nil || p.town() {
		return false
	}
	if x, _ := s.kit.site(p); slices.Contains(x.QuestTags, "Spawn") {
		return false // everybody begins there
	}
	return !slices.ContainsFunc(s.Quests, func(q *Quest) bool {
		return q.State != done && q.State != failed && slices.ContainsFunc(q.Stages, func(g Step) bool { return g.Place == id })
	})
}

// add puts what somebody did next to what others have done.
func (d *Done) add(x *Done) {
	for _, id := range x.Gone {
		d.lose(id)
	}
	if len(x.Flags) > 0 && d.Flags == nil {
		d.Flags = map[string]int{}
	}
	maps.Copy(d.Flags, x.Flags)
}

func (d *Done) lose(id int) {
	if !slices.Contains(d.Gone, id) {
		d.Gone = append(d.Gone, id)
	}
}

// at is what was done on a floor.
func at(m *map[string]*Done, key string) *Done {
	if *m == nil {
		*m = map[string]*Done{}
	}
	if (*m)[key] == nil {
		(*m)[key] = &Done{}
	}
	return (*m)[key]
}

// own gives a player a place as it is for all, before it becomes theirs alone.
func (s *Save) own(place int) {
	for key, d := range s.common().Done {
		if strings.HasPrefix(key, floorKey(place, "")) {
			at(&s.Done, key).add(d)
		}
	}
}

// Clone is a copy that nothing changes.
func (c *Common) Clone() *Common {
	out := &Common{Beaten: slices.Clone(c.Beaten)}
	for key, d := range c.Done {
		at(&out.Done, key).add(d)
	}
	return out
}

// Take adds what was done between two states of it, while somebody else has changed it too.
func (c *Common) Take(before, after *Common) {
	for _, n := range after.Beaten {
		if !slices.Contains(c.Beaten, n) && !slices.Contains(before.Beaten, n) {
			c.Beaten = append(c.Beaten, n)
		}
	}
	for key, d := range after.Done {
		was := before.Done[key]
		if was == nil {
			was = &Done{}
		}
		x := &Done{Flags: map[string]int{}}
		for _, id := range d.Gone {
			if !slices.Contains(was.Gone, id) {
				x.Gone = append(x.Gone, id)
			}
		}
		for f, n := range d.Flags {
			if v, ok := was.Flags[f]; !ok || v != n {
				x.Flags[f] = n
			}
		}
		if len(x.Gone)+len(x.Flags) > 0 {
			at(&c.Done, key).add(x)
		}
	}
}

// Same tells whether nothing was done between two states.
func (c *Common) Same(x *Common) bool {
	n := &Common{}
	n.Take(c, x)
	return len(n.Done)+len(n.Beaten) == 0
}

// Enroll pays for a seat in the event that another player of the same world has entered, so that it
// has prizes for both of them.
func (s *Save) Enroll(c Contest, with string) error {
	if s.Contest != nil {
		return errors.New("finish the event that you have entered first")
	}
	x, ok := fees[c.Kind]
	if !ok {
		return errors.New("there is no such event")
	}
	if err := s.charge(&x, with); err != nil {
		return err
	}
	s.Contest = &Contest{Kind: c.Kind, Set: c.Set, Inn: c.Inn, Pod: c.Pod, Joined: with}
	return nil
}

// Refund ends an event that began without the player, and gives back what they paid.
func (s *Save) Refund() {
	c := s.Contest
	if c == nil || c.Joined == "" {
		return
	}
	s.Contest = nil
	switch x := fees[c.Kind]; c.Joined {
	case "gold":
		s.Gold += x.Gold
	case "shards":
		s.Shards += x.Shards
	case "coin":
		s.Gain(x.Coin)
	}
}

// Toll is what it costs to join an event.
func (s *Save) Toll(kind string) Tonight {
	x := fees[kind]
	x.Kind, x.Have = kind, s.has(x.Coin)
	return x
}

// Cleared lists the bosses that are gone for everybody in a shared world.
func (s *Save) Cleared() []string {
	if s.common == nil {
		return nil
	}
	return s.common().Beaten
}
