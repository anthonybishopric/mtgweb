package scry

import (
	"strings"
	"testing"

	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
)

func pictured(d *engine.CardDef) string {
	id, ok := strings.CutPrefix(d.Raw, "Art:")
	if id, _, _ = strings.Cut(id, "\n"); !ok {
		return ""
	}
	return id
}

// Tokens which differ do not share a picture, or one could seem to fly that can't.
func TestTokensLookLikeThemselves(t *testing.T) {
	db := data.Load().DB
	bird := db.Cards["token:g_2_2_bird_landfall"]
	if id := pictured(bird); id != "1fbc471d-5948-47fc-b7cc-81cc13a4cd15" {
		t.Errorf("the bird that can't fly has the picture %q", id)
	}
	shown, n := map[string]string{}, 0
	for k, d := range db.Cards {
		id := pictured(d)
		if !strings.HasPrefix(k, "token:") || d.Back || id == "" {
			continue
		}
		n++
		is := TokenOf(d)
		if was, ok := shown[id]; ok && was != is {
			t.Errorf("%s has the picture of another token:\n%s\n%s", k, is, was)
		}
		shown[id] = is
	}
	if n < 700 {
		t.Errorf("only %d tokens have a picture", n)
	}
}

func TestToken(t *testing.T) {
	db := data.Load().DB
	c := &Card{ID: "x", Layout: "token", Face: Face{Name: "Bird", Type: "Token Creature — Bird", Power: "2", Toughness: "2", Colors: []string{"G"},
		Text: "Whenever a land you control enters the battlefield, this creature gets +1/+0 until end of turn."}}
	bird := db.Cards["token:g_2_2_bird_landfall"]
	if c.Token() != TokenOf(bird) {
		t.Errorf("not the same:\n%s\n%s", c.Token(), TokenOf(bird))
	}
	var x Tokens
	x.Add(c)
	if len(x.Of(bird, Alone(db))) != 1 {
		t.Error("it isn't found")
	}
	c.Text = "Flying"
	if c.Token() == TokenOf(bird) {
		t.Error("one that flies is the same")
	}
}
