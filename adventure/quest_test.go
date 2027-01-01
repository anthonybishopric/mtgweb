package adventure

import (
	"testing"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// wanted is a town with a board that has one quest: to hunt a rat.
func wanted(stage forge.Stage) (*Data, *Kit, *Save) {
	d, w, k, s, f := inTown()
	f.Things = append(f.Things, &forge.Thing{ID: 9, Kind: "quest", Board: "town", Rect: forge.Rect{X: 100, Y: 116, W: 16, H: 16}})
	k.Folk, k.Tags, k.Names = []string{"Rat"}, map[string][]string{"Rat": {"Animal"}}, map[string]string{"Rat": "Giant Rat"}
	k.Quests = map[int]*forge.Quest{7: {ID: 7, Name: "Vermin", QuestSourceTags: []string{"town"},
		OfferDialog:   &forge.Dialog{Text: "A $(enemy_1)!", Options: []forge.Dialog{{Name: "No"}, {Name: "Yes", Action: []forge.Action{{IssueQuest: "7"}}}}},
		Epilogue:      &forge.Dialog{Text: "Thanks", Options: []forge.Dialog{{Name: "Bye", Action: []forge.Action{{AddGold: 5, AddMapReputation: 3}}}}},
		FailureDialog: &forge.Dialog{Text: "Pity", Options: []forge.Dialog{{Name: "Bye", Action: []forge.Action{{AddMapReputation: -2}}}}},
		Stages:        []forge.Stage{stage}}}
	s.On(w)
	return d, k, s
}

func (s *Save) reply(t *testing.T, k *Kit, text string, n int) {
	t.Helper()
	s.Present(k, noCards{}, &Turn{})
	x := s.Speech(nil, nil, k)
	if x == nil || x.Text != text {
		t.Fatalf("%+v instead of %s", x, text)
	}
	if _, err := s.Answer(k, noCards{}, n); err != nil {
		t.Fatal(err)
	}
	s.Present(k, noCards{}, &Turn{})
}

func TestBoard(t *testing.T) {
	_, k, s := wanted(forge.Stage{ID: 1, Objective: "Hunt", WorldMapOK: true, Count3: 30, EnemyTags: []string{"Animal"}})
	ask := func() {
		if _, err := s.Touch(k, noCards{}, 9); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	s.reply(t, k, "A Giant Rat!", 0)
	if len(s.Quests)+len(s.Says) > 0 {
		t.Fatal("it was declined", s.Quests)
	}
	ask()
	s.reply(t, k, "“We don’t have anything new for you to do right now. Come back tomorrow.”", 0)
	s.Asked = nil
	ask()
	s.reply(t, k, "A Giant Rat!", 1)
	if l := s.Log(k); len(l) != 1 || !l[0].Track || l[0].Foes[0] != "Rat" {
		t.Fatalf("%+v", l)
	}
	ask()
	s.reply(t, k, "“You haven’t finished the last thing we asked you to do!” (Vermin)", 0)
	if err := s.Abandon(k, s.Quests[0].N); err != nil {
		t.Fatal(err)
	}
	s.reply(t, k, "Pity", 0)
	if len(s.Quests) > 0 || s.Fame[0] != -2 || s.standing() != 1.01 {
		t.Error(s.Quests, s.Fame)
	}
}

func TestHunt(t *testing.T) {
	for _, won := range []bool{true, false} {
		d, k, s := wanted(forge.Stage{ID: 1, Objective: "Hunt", WorldMapOK: true, Count3: 30, EnemyTags: []string{"Animal"}})
		s.X, s.Y = 200, 200
		s.Give(k, 7)
		s.Leave(k)
		s.Last = 1
		now := time.Now()
		s.Move(d, s.world, k, 200, 200, now)
		at := -1
		for i, r := range s.Roam {
			if r.Quest != 0 {
				at = i
			}
		}
		if at < 0 {
			t.Fatal("no rat")
		}
		if won {
			s.Duel = &Duel{Enemy: "Rat", Roam: s.Roam[at].ID}
			s.Finish(d, s.world, k, noCards{}, true, 5, 0)
			s.reply(t, k, "Thanks", 0)
			if s.Fame[0] != 3 {
				t.Error(s.Fame)
			}
		} else {
			// Standing still does not let it get away, and walking does.
			for i := range 40 {
				now = now.Add(time.Second)
				s.Move(d, s.world, k, s.X, s.Y, now)
				if i == 39 && len(s.Says) > 0 {
					t.Fatal("it fled from somebody who stood still")
				}
			}
			for i := range 31 {
				now = now.Add(time.Second)
				s.Move(d, s.world, k, 200+float64(i%2)*40, 200, now)
			}
			s.reply(t, k, "Pity", 0)
		}
		if len(s.Quests) > 0 {
			t.Error(s.Quests)
		}
	}
}
