package adventure

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
)

// Inns hold drafts and sealed tournaments. They cost a fee, and are played as all drafts
// on this site are: alone with the computer, or with friends at the same table. What
// people win there comes to their collection.

// Contest is one that the player has paid for, until they have taken their prizes.
type Contest struct {
	Kind   string `json:"kind"` // draft or sealed
	Set    string `json:"set"`
	Inn    string `json:"inn"`              // the town
	Pod    string `json:"pod"`              // the id of its draft, which there may not be yet
	Joined string `json:"joined,omitempty"` // what they paid with, if somebody else in the same world had entered it
}

// Tonight is the contest that an inn offers.
type Tonight struct {
	Kind   string `json:"kind"`
	Set    string `json:"set"`
	Name   string `json:"name"` // of the set
	Gold   int    `json:"gold"`
	Shards int    `json:"shards"`
	Coin   string `json:"coin"` // the item that also pays for it
	Have   bool   `json:"have"` // the player has one
}

// What they cost in Forge, in gold, shards, or one coin.
var fees = map[string]Tonight{
	"draft":  {Gold: 3000, Shards: 50, Coin: "Challenge Coin"},
	"sealed": {Gold: 6000, Shards: 100, Coin: "Silver Challenge Coin"},
}

func today(now time.Time) int { return int(now.Unix() / 86400) }

// Tonight says what the inn of the town that the player is in offers, or nil.
func (s *Save) Tonight(k *Kit, now time.Time) *Tonight {
	if s.Inside == nil || s.Held[s.Inside.Place] >= today(now) {
		return nil
	}
	r := rand.New(rand.NewPCG(s.Seed^uint64(s.Inside.Place)<<32, uint64(today(now))))
	kind := "draft"
	if r.IntN(4) == 3 {
		kind = "sealed"
	}
	x := fees[kind]
	// As in Forge, three in five are sets of Standard or Pioneer.
	sets := k.Sets[[]int{0, 0, 0, 1, 1, 1, 2, 2, 3, 3}[r.IntN(10)]]
	if len(sets) == 0 {
		return nil
	}
	set := sets[r.IntN(len(sets))]
	x.Kind, x.Set, x.Name, x.Have = kind, set.Code, set.Name, s.has(x.Coin)
	x.Gold, x.Shards = int(math.Round(float64(x.Gold)*s.standing())), int(math.Round(float64(x.Shards)*s.standing()))
	return &x
}

// Compete pays for what the inn offers, with gold, shards or a coin. pod is the id for its draft.
func (s *Save) Compete(w *World, k *Kit, with, pod string, now time.Time) error {
	if s.Contest != nil {
		return errors.New("finish the event that you have entered first")
	}
	x := s.Tonight(k, now)
	if x == nil {
		return errors.New("there is no event here today")
	}
	if err := s.charge(x, with); err != nil {
		return err
	}
	s.Contest = &Contest{Kind: x.Kind, Set: x.Set, Pod: pod}
	if p := w.place(s.Inside.Place); p != nil {
		s.Contest.Inn = p.Name
	}
	if s.Held == nil {
		s.Held = map[int]int{}
	}
	s.Held[s.Inside.Place] = today(now) + rand.IntN(2)
	return nil
}

// charge takes the fee for an event.
func (s *Save) charge(x *Tonight, with string) error {
	switch with {
	case "gold":
		if s.Gold < x.Gold {
			return errors.New("you cannot afford that")
		}
		s.Gold -= x.Gold
	case "shards":
		if s.Shards < x.Shards {
			return fmt.Errorf("that needs %d shards", x.Shards)
		}
		s.Shards -= x.Shards
	case "coin":
		i := slices.IndexFunc(s.Items, func(y Item) bool { return y.Name == x.Coin })
		if i < 0 {
			return errors.New("you have no " + x.Coin)
		}
		s.Items = slices.Delete(s.Items, i, i+1)
	default:
		return errors.New("pay with gold, shards or a coin")
	}
	return nil
}

// Prizes ends the contest, in which the player has won so many of the three rounds. All
// that they win is theirs, and with all rounds also cards: the deck or the whole pool.
func (s *Save) Prizes(k *Kit, cards Cards, won int, keep []string) *Reward {
	c := s.Contest
	s.Contest = nil
	r := &Reward{Won: true}
	packs := 2
	if won < 1 {
		packs = 1
	}
	s.grant(k, cards, []forge.Reward{{Type: "cardPackShop", Count: packs, Editions: []string{c.Set}}}, r)
	if won >= 2 {
		n := fees[c.Kind].Coin
		s.Gain(n)
		r.Items = append(r.Items, n)
	}
	if won >= 3 {
		for _, n := range keep {
			s.Cards[n]++
		}
		r.Cards = append(slices.Clone(keep), r.Cards...)
		r.kept = len(r.Cards)
	}
	return r
}
