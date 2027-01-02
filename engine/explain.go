package engine

import (
	"slices"
	"strconv"
	"strings"
)

// explain has a question say what it is for: the text of the ability that asks,
// unless the question says that itself, and the card it is on.
func (g *Game) explain(d *Decision) {
	rc := g.asking
	if d.Kind != "choose" || d.Why == "legend" || rc == nil || rc.it == nil {
		return
	}
	if d.Source == nil {
		d.Source = &rc.src
	}
	if *d.Source != rc.src { // it is about something else, such as a cost
		return
	}
	t := g.saying(rc)
	if !strings.Contains(d.Prompt, strings.TrimSuffix(t, ".")) {
		d.Text = t
	}
}

// saying is what a spell or ability says that it does: for one with modes only
// those chosen, and for a card only the ability that this is.
func (g *Game) saying(rc *rctx) string {
	it := rc.it
	d := g.DB.Get(it.Def)
	name := func(s string) string {
		s = g.called(s, it.Src.I)
		return strings.Join(strings.Fields(strings.ReplaceAll(s, `\n`, " ")), " ")
	}
	out := ""
	if it.TKey != "" {
		if t := d.trigger(it.TKey); t != nil {
			out = name(t.says(d.does(it)))
		}
	}
	if it.Kind == "ability" && len(it.Parts) > 0 {
		if a := d.Ability(it.Parts[0].Key); a != nil && a.P["SpellDescription"] != "" {
			out = name(g.abilityText(it.Src.I, a))
		}
	}
	if strings.Count(out, " ") < 2 { // what its parts do, those still to come too
		var l []string
		add := func(a *Ability) {
			if a == nil {
				return
			}
			if s := name(a.P["SpellDescription"]); s != "" && s != "ABILITY" && !slices.Contains(l, s) {
				l = append(l, s)
			}
		}
		for _, p := range it.Parts {
			add(d.Ability(p.Key))
		}
		if rc.part < len(it.Parts) {
			for a := d.Ability(it.Parts[rc.part].Key); a != nil; a = a.Sub {
				add(a)
			}
		}
		if s := strings.Join(l, " "); s != "" {
			out = s
		} else if out == "" && it.Kind == "spell" { // such as an Aura
			out = name(d.Oracle)
		}
	}
	if it.X > 0 && slices.Contains(strings.FieldsFunc(out, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') }), "X") {
		out = strings.TrimSuffix(out, ".") + ". X is " + strconv.Itoa(it.X) + "."
	}
	return out
}

// does is what the modes say that were chosen for something on the stack.
func (d *CardDef) does(it *Item) string {
	var l []string
	for _, p := range it.Parts {
		if a := d.Ability(p.Key); a != nil && a.P["SpellDescription"] != "" {
			l = append(l, a.P["SpellDescription"])
		}
	}
	return strings.Join(l, " ")
}

// says is the description of a trigger. Where that only has the word ABILITY for
// what happens, such as one of several modes, it gets what is known of that.
func (t *Trigger) says(does string) string {
	s := t.P["TriggerDescription"]
	if !strings.Contains(s, "ABILITY") {
		return s
	}
	if does == "" {
		does = "…"
	} else if !strings.HasPrefix(does, "CARDNAME") && !strings.HasPrefix(does, "NICKNAME") {
		does = strings.ToLower(does[:1]) + does[1:]
	}
	return strings.Replace(s, "ABILITY", does, 1)
}
