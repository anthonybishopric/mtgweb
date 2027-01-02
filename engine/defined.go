package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// who finds the cards and players that a Defined$ name stands for.
type who func(g *Game, rc *rctx) []Ref

var whoCache sync.Map

type whoResult struct {
	f   who
	err error
}

func definedFunc(name string) (who, error) {
	if r, ok := whoCache.Load(name); ok {
		return r.(whoResult).f, r.(whoResult).err
	}
	f := compileDefined(name)
	r := whoResult{f: f}
	if f == nil {
		r.err = fmt.Errorf("defined %s", strings.SplitN(name, " ", 2)[0])
	}
	whoCache.Store(name, r)
	return r.f, r.err
}

func (g *Game) defined(rc *rctx, name string) []Ref {
	if f, _ := definedFunc(name); f != nil {
		return f(g, rc)
	}
	return nil
}

func one(r *Ref) []Ref {
	if r == nil {
		return nil
	}
	return []Ref{*r}
}

func compileDefined(name string) who {
	if strings.Contains(name, " & ") {
		var all []who
		for _, n := range strings.Split(name, " & ") {
			f := compileDefined(n)
			if f == nil {
				return nil
			}
			all = append(all, f)
		}
		return func(g *Game, rc *rctx) (out []Ref) {
			for _, f := range all {
				for _, r := range f(g, rc) {
					if !slices.Contains(out, r) {
						out = append(out, r)
					}
				}
			}
			return
		}
	}
	if f := definedNames[name]; f != nil {
		return f
	}
	if r, ok := strings.CutPrefix(name, "Player."); ok && strings.Contains(r, ",") { // "Player.controlsEnchantment,controlsArtifact"
		alts := strings.Split(r, ",")
		for i, a := range alts {
			if !strings.Contains(a, ".") {
				alts[i] = "Player." + a
			}
		}
		if n := strings.Join(alts, ","); n != name {
			return compileDefined(n)
		}
	}
	if name == ".Chosen,You" {
		return compileDefined("ChosenPlayer & You")
	}
	if n, ok := strings.CutPrefix(name, "Spawner>"); ok { // what set off the ability that this one came from
		return compileDefined(n)
	}
	if r, ok := strings.CutPrefix(name, "Top_"); ok { // so many cards of the library
		k, ok := strings.CutSuffix(r, "_OfLibrary")
		n, err := strconv.Atoi(k)
		if !ok || err != nil {
			return nil
		}
		return func(g *Game, rc *rctx) []Ref { return g.refs(g.top(rc.you, n)) }
	}
	if (strings.HasPrefix(name, "Player.") || strings.HasPrefix(name, "Opponent.") && strings.Contains(name, " ")) && getFilter(name).err == nil {
		return func(g *Game, rc *rctx) (out []Ref) {
			for _, p := range g.S.Around(rc.you) {
				if getFilter(name).player(g, p, rc) {
					out = append(out, PlayerRef(p))
				}
			}
			return
		}
	}
	if n, ok := strings.CutPrefix(name, "AttachedBy "); ok { // what those are attached to
		n, props, _ := strings.Cut(n, ".")
		if f, fl := compileDefined(n), getFilter("Card."+props); f != nil && (props == "" || fl.err == nil) {
			return func(g *Game, rc *rctx) (out []Ref) {
				of := f(g, rc)
				if strings.HasSuffix(n, "LKICopy") { // it has left by now
					of = g.asTheyWere(rc, of)
				}
				for _, r := range of {
					if a := g.attachedTo(r); a != nil && (props == "" || a.K == "c" && g.refMatches(fl, *a, rc)) {
						out = append(out, *a)
					}
				}
				return
			}
		}
		return nil
	}
	if k, f, ok := strings.Cut(name, " "); ok {
		if k == "ValidStack" && f != "Spell.IsRemembered" { // the spells and abilities themselves, but what is remembered is the card
			alts, _, ok := compileAct(f)
			if !ok {
				return nil
			}
			return func(g *Game, rc *rctx) (out []Ref) {
				for i := range g.S.Stack {
					x := g.asAct(&g.S.Stack[i])
					if slices.ContainsFunc(alts, func(t actTest) bool { return t(g, &x, rc) }) {
						out = append(out, Ref{K: "s", I: g.S.Stack[i].ID})
					}
				}
				return
			}
		}
		z, ok := strings.CutPrefix(k, "Valid")
		zone := Battlefield
		if z != "" {
			zone = zoneNames[z]
		}
		if !ok || zone == NoZone || getFilter(f).err != nil {
			return nil
		}
		return func(g *Game, rc *rctx) (out []Ref) {
			for _, id := range g.matching(rc, f, zone) {
				out = append(out, g.ref(id))
			}
			return
		}
	}
	if f := definedNames[name]; f != nil {
		return f
	}
	// The same thing as it last was: references already remember that.
	for _, s := range []string{"LKICopy", "LKI"} {
		if n, ok := strings.CutSuffix(name, s); ok {
			return compileDefined(n)
		}
	}
	if base, props, ok := strings.Cut(name, "."); ok {
		if base == "Player" || base == "Opponent" || base == "You" {
			fl := getFilter(name)
			if fl.err != nil || len(fl.players) == 0 {
				return nil
			}
			return func(g *Game, rc *rctx) (out []Ref) {
				for _, p := range g.S.Around(g.S.Active) {
					if fl.player(g, p, rc) {
						out = append(out, PlayerRef(p))
					}
				}
				return
			}
		}
		f, fl := compileDefined(base), getFilter("Card."+props)
		if fl.err != nil && f != nil { // it may describe a player
			if fl = getFilter("Player." + props); fl.err != nil {
				return nil
			}
			return func(g *Game, rc *rctx) (out []Ref) {
				for _, r := range f(g, rc) {
					if r.K == "p" && fl.player(g, r.I, rc) {
						out = append(out, r)
					}
				}
				return
			}
		}
		if f == nil || fl.err != nil {
			return nil
		}
		return func(g *Game, rc *rctx) (out []Ref) {
			for _, r := range f(g, rc) {
				if r = g.asCard(r); r.K == "c" && g.refMatches(fl, r, rc) {
					out = append(out, r)
				}
			}
			return
		}
	}
	if n, ok := strings.CutPrefix(name, "Opp"); ok && strings.HasPrefix(n, "Non") {
		if f := compileDefined(n); f != nil {
			return func(g *Game, rc *rctx) []Ref {
				return slices.DeleteFunc(slices.Clone(f(g, rc)), func(r Ref) bool { return r.K != "p" || r.I == rc.you })
			}
		}
	}
	if n, ok := strings.CutPrefix(name, "Non"); ok { // the players who are not that one
		if f := compileDefined(n); f != nil {
			return func(g *Game, rc *rctx) (out []Ref) {
				not := f(g, rc)
				for _, p := range g.S.Around(g.S.Active) {
					if !slices.Contains(not, PlayerRef(p)) {
						out = append(out, PlayerRef(p))
					}
				}
				return
			}
		}
	}
	for _, s := range []string{"Controller", "Owner"} {
		if n, ok := strings.CutSuffix(name, s); ok && n != "" {
			if f := compileDefined(n); f != nil {
				return func(g *Game, rc *rctx) []Ref { return g.playersOf(rc, f(g, rc), s == "Owner") }
			}
		}
	}
	return nil
}

// refMatches applies a filter to a card as the reference knew it.
func (g *Game) refMatches(fl *Filter, r Ref, rc *rctx) bool {
	x := *rc
	x.last = g.lastOf(r) != nil
	return fl.card(g, r.I, &x)
}

// playersOf turns cards and spells into their controllers or owners.
func (g *Game) playersOf(rc *rctx, rs []Ref, owner bool) (out []Ref) {
	for _, r := range rs {
		p := r.I
		switch r.K {
		case "c":
			if owner {
				p = g.S.Cards[r.I].Owner
			} else {
				p = g.ctrlLast(r)
			}
		case "s":
			p = g.whose(r, g.S.After(rc.you))
		}
		if x := PlayerRef(p); !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return
}

// whose is the player who controls something on the stack, or did until it left.
func (g *Game) whose(r Ref, unknown int) int {
	if it := g.item(r); it != nil {
		return it.Ctrl
	}
	for i := len(g.S.Past) - 1; i >= 0; i-- {
		switch e := &g.S.Past[i]; e.Mode {
		case "SpellCast", "SpellCastOrCopy", "SpellAbilityCast", "AbilityCast", "Countered":
			if e.Item == r.I {
				return e.Player
			}
		}
	}
	return unknown
}

// targets finds the targets of this part of a spell, or of the nearest one before it that has any.
func targets(rc *rctx, from int, only string) []Ref {
	if rc.it == nil {
		return nil
	}
	for i := min(from, len(rc.it.Parts)-1); i >= 0; i-- {
		var out []Ref
		for _, r := range rc.it.Parts[i].Targets {
			if only == "" || r.K == only {
				out = append(out, r)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// chosen is targets, or for a part that has none of its own the targets of all
// that lead to it: "up to one target artifact, up to one target creature, …".
func chosen(only string) who {
	return func(g *Game, rc *rctx) []Ref {
		out := targets(rc, rc.part, only)
		if rc.it == nil {
			return out
		}
		i := min(rc.part, len(rc.it.Parts)-1)
		if len(out) == 0 && rc.part < len(rc.it.Parts) { // it is about what a later part targets
			own := func(x Part) bool {
				a := g.DB.Get(rc.it.Def).Ability(x.Key)
				return a != nil && a.P.has("ValidTgts")
			}
			if !slices.ContainsFunc(rc.it.Parts[:rc.part+1], own) {
				if k := slices.IndexFunc(rc.it.Parts, own); k >= 0 {
					return targets(&rctx{it: &Item{Parts: rc.it.Parts[k : k+1]}}, 0, only)
				}
			}
		}
		if i < 0 {
			return out
		}
		at := func(i int) *Ability { return g.DB.Get(rc.it.Def).Ability(rc.it.Parts[i].Key) }
		if a := at(i); i < rc.part || a == nil || a.P.has("ValidTgts") && a.API != "TargetOnly" {
			return out
		}
		var all []Ref
		for ; i >= 0; i-- {
			for _, r := range slices.Backward(rc.it.Parts[i].Targets) {
				if (only == "" || r.K == only) && !slices.Contains(all, r) {
					all = append([]Ref{r}, all...)
				}
			}
			if i == 0 {
				break
			}
			if a := at(i - 1); a == nil || "V:"+a.P["SubAbility"] != rc.it.Parts[i].Key { // another mode, or what a keyword adds
				break
			}
		}
		if len(all) > 0 {
			return all
		}
		return out
	}
}

var definedNames map[string]who

func init() {
	trig := func(f func(e *Event) *Ref) who {
		return func(_ *Game, rc *rctx) []Ref {
			if rc.it == nil || rc.it.Trig == nil {
				return nil
			}
			return one(f(rc.it.Trig))
		}
	}
	trigAll := func(f func(e *Event) []Ref) who {
		return func(_ *Game, rc *rctx) []Ref {
			if rc.it == nil || rc.it.Trig == nil {
				return nil
			}
			return f(rc.it.Trig)
		}
	}
	rep := func(f func(e *Event) *Ref) who {
		return func(_ *Game, rc *rctx) []Ref {
			if rc.it == nil || rc.it.rep == nil {
				return nil
			}
			return one(f(rc.it.rep))
		}
	}
	note := func(f func(n *Notes) []Ref) who {
		return func(g *Game, rc *rctx) []Ref { return f(g.notes(rc.src)) }
	}
	tgt := func(only string) who {
		return func(_ *Game, rc *rctx) []Ref { return targets(rc, rc.part, only) }
	}
	player := func(e *Event) *Ref { return refp(PlayerRef(e.Player)) }
	// What a card remembers lasts from one of its abilities to the next.
	remembered := func(g *Game, rc *rctx) []Ref {
		if rc.it != nil && rc.it.Eff != 0 {
			return rc.it.Own
		}
		if rc.own != nil {
			return rc.own
		}
		if m := g.notes(rc.src).Mem; len(m) > 0 {
			return m
		}
		if rc.it != nil {
			return rc.it.Own
		}
		return nil
	}
	only := func(f who, k string) who {
		return func(g *Game, rc *rctx) (out []Ref) {
			for _, r := range f(g, rc) {
				if r.K == k {
					out = append(out, r)
				}
			}
			return
		}
	}
	attached := func(g *Game, rc *rctx) []Ref { return one(g.attachedTo(rc.src)) }
	definedNames = map[string]who{
		"You":      func(_ *Game, rc *rctx) []Ref { return []Ref{PlayerRef(rc.you)} },
		"Opponent": func(g *Game, rc *rctx) []Ref { return playerRefs(g.S.Foes(rc.you)) },
		"Player":   func(g *Game, rc *rctx) []Ref { return playerRefs(g.S.Around(g.S.Active)) },
		"Self":     func(_ *Game, rc *rctx) []Ref { return []Ref{rc.src} },

		"Targeted":       chosen(""),
		"TargetedPlayer": tgt("p"),
		"TargetedCard": func(g *Game, rc *rctx) []Ref {
			out := chosen("c")(g, rc)
			if len(out) == 0 { // the card that is being cast
				for _, r := range chosen("s")(g, rc) {
					if r = g.asCard(r); r.K == "c" {
						out = append(out, r)
					}
				}
			}
			return out
		},
		"ParentTarget": func(_ *Game, rc *rctx) []Ref { return targets(rc, rc.part-1, "") },
		"TargetedController": func(g *Game, rc *rctx) []Ref { // nobody, if the target is a player
			return g.playersOf(rc, slices.DeleteFunc(slices.Clone(targets(rc, rc.part, "")), func(r Ref) bool { return r.K == "p" }), false)
		},
		"TargetedOrController": func(g *Game, rc *rctx) []Ref { return g.playersOf(rc, targets(rc, rc.part, ""), false) },
		"TargetedAndYou": func(_ *Game, rc *rctx) []Ref {
			return append(slices.Clone(targets(rc, rc.part, "")), PlayerRef(rc.you))
		},
		"TriggeredCard": trig(func(e *Event) *Ref { return e.Card }),
		"TriggeredAttacker": trig(func(e *Event) *Ref {
			if e.Mode == "Blocks" {
				return e.Target
			}
			return e.Card
		}),
		"TriggeredBlocker": trig(func(e *Event) *Ref {
			if e.Mode == "AttackerBlockedByCreature" {
				return e.Target
			}
			return e.Card
		}),
		"TriggeredSource":          trig(func(e *Event) *Ref { return e.Source }),
		"TriggeredTarget":          trig(func(e *Event) *Ref { return e.Target }),
		"TriggeredPlayer":          trig(player),
		"TriggeredDefendingPlayer": func(g *Game, rc *rctx) []Ref { return g.defender(rc, true) },
		"TriggeredDefender":        trig(func(e *Event) *Ref { return e.Target }),
		"TriggeredSpellAbility": trig(func(e *Event) *Ref {
			if e.Mode == "AbilityResolves" { // it is no more, but what it was an ability of says as much
				return e.Card
			}
			return &Ref{K: "s", I: e.Item}
		}),
		"TargetedObjects": func(_ *Game, rc *rctx) (out []Ref) { // all targets of the whole spell
			if rc.it != nil {
				for _, x := range rc.it.Parts {
					out = append(out, x.Targets...)
				}
			}
			return
		},
		"TargetedByTarget": func(g *Game, rc *rctx) (out []Ref) { // what the spell or ability that is the target has as its targets
			for _, r := range targets(rc, 0, "s") {
				if it := g.item(r); it != nil {
					for _, x := range it.Parts {
						out = append(out, x.Targets...)
					}
				}
			}
			return
		},
		"Enchanted":      attached,
		"Equipped":       attached,
		"Remembered":     remembered,
		"RememberedCard": only(remembered, "c"),
		"RememberedLast": func(g *Game, rc *rctx) []Ref {
			l := remembered(g, rc)
			return l[max(0, len(l)-1):]
		},
		"RememberedPlayer": only(remembered, "p"),
		"DelayTriggerRemembered": func(_ *Game, rc *rctx) []Ref {
			if rc.it != nil {
				return rc.it.Own
			}
			return rc.own
		},
		"Imprinted": func(g *Game, rc *rctx) []Ref {
			if rc.it != nil && rc.it.Eff != 0 && len(rc.it.Imp) > 0 {
				return rc.it.Imp
			}
			return g.notes(rc.src).Imp
		},
		"ExiledWith": note(func(n *Notes) []Ref { return n.With }),
		"ChosenCard": func(g *Game, rc *rctx) []Ref { return g.picked(rc).Cards },
		"ChosenPlayer": func(g *Game, rc *rctx) []Ref {
			n := g.picked(rc)
			if n.Player == 0 {
				return nil
			}
			return []Ref{PlayerRef(n.Player - 1)}
		},
		"Sacrificed": func(_ *Game, rc *rctx) []Ref {
			if rc.it != nil {
				return rc.it.Paid
			}
			return nil
		},
		"Exiled": func(g *Game, rc *rctx) []Ref {
			if rc.it == nil {
				return nil
			}
			out := slices.DeleteFunc(slices.Clone(rc.it.Paid), func(r Ref) bool {
				return r.K != "c" || g.S.Cards[r.I].Zone != Exile || g.S.Cards[r.I].Z > r.Z+1
			})
			if len(out) == 0 { // it has gone on from there
				return rc.it.Paid
			}
			return out
		},
		"ExiledCards": func(g *Game, rc *rctx) (out []Ref) { // what was exiled as a cost, as the cards in exile that they are now
			if rc.it != nil {
				for _, r := range rc.it.Paid {
					if r.K == "c" && g.S.Cards[r.I].Zone == Exile && g.S.Cards[r.I].Z <= r.Z+1 {
						out = append(out, g.ref(r.I))
					}
				}
			}
			return
		},
		"TopOfLibrary": func(g *Game, rc *rctx) []Ref {
			if l := g.S.Players[rc.you].Library; len(l) > 0 {
				return []Ref{g.ref(l[len(l)-1])}
			}
			return nil
		},
		"ReplacedCard":   rep(func(e *Event) *Ref { return e.Card }),
		"ReplacedSource": rep(func(e *Event) *Ref { return e.Source }),
		"ReplacedTarget": rep(func(e *Event) *Ref { return e.Target }),
		"ReplacedPlayer": rep(player),
	}
	cast := func(f func(c *Cast) []Ref) who {
		return func(g *Game, rc *rctx) []Ref {
			if c := g.castOf(rc); c != nil {
				return f(c)
			}
			return nil
		}
	}
	more := map[string]who{
		"ThisTargetedCard":        tgt("c"),
		"AttachedBy Self":         attached,
		"TriggeredAttackedTarget": definedNames["TriggeredTarget"],
		"TriggeredObject": trig(func(e *Event) *Ref {
			if e.Mode == "Unattached" { // what it was attached to
				return e.Target
			}
			return e.Card
		}),
		"TriggeredCauser": trig(func(e *Event) *Ref {
			if e.Source == nil || e.Source.K != "p" {
				return nil
			}
			return e.Source
		}),
		"Promised": func(g *Game, rc *rctx) []Ref {
			return []Ref{PlayerRef(g.pickFoe(rc.you, "Who gets the gift?", rc.src))}
		},
		"Collected": cast(func(c *Cast) []Ref { return c.Paid }),
		"OriginalHost": func(g *Game, rc *rctx) []Ref {
			if g.rcDef(rc).Key == g.defKey(rc.src.I) {
				return []Ref{rc.src}
			}
			for _, id := range g.S.Field {
				if a := g.S.Cards[id].Att; a != nil && *a == rc.src && g.defKey(id) == g.rcDef(rc).Key {
					return []Ref{g.ref(id)}
				}
			}
			if rc.it != nil { // it was unattached or sacrificed as a cost
				for _, r := range rc.it.Paid {
					if r.K == "c" && g.defKey(r.I) == g.rcDef(rc).Key {
						return []Ref{r}
					}
				}
			}
			for _, it := range g.S.Stack { // a spell that gives it while it is there
				if it.Kind == "spell" && it.Src.K == "c" && g.defKey(it.Src.I) == g.rcDef(rc).Key {
					return []Ref{it.Src}
				}
			}
			for id := range g.S.Cards { // it has left since
				if l := g.S.Cards[id].Last; l != nil && l.Att != nil && *l.Att == rc.src && g.defKey(id) == g.rcDef(rc).Key {
					return []Ref{{K: "c", I: id, Z: l.Z}}
				}
			}
			for _, id := range g.S.Field { // it is not attached, and gives it to others
				if g.defKey(id) == g.rcDef(rc).Key {
					return []Ref{g.ref(id)}
				}
			}
			return nil
		},
		"TriggeredOpponentVotedSame": func(g *Game, rc *rctx) []Ref { return g.votedLike(rc.you, trigText(rc), true) },
		"TriggeredOpponentVotedDiff": func(g *Game, rc *rctx) []Ref { return g.votedLike(rc.you, trigText(rc), false) },
		"TriggeredTargets": trigAll(func(e *Event) []Ref {
			if e.Mode == "Blocks" && len(e.Cards) == 0 {
				return []Ref{*e.Target}
			}
			return e.Cards
		}),
		"TriggeredPlayersTargets": func(g *Game, rc *rctx) (out []Ref) { // the opponents among them
			if rc.it == nil || rc.it.Trig == nil {
				return nil
			}
			for _, r := range rc.it.Trig.Cards {
				if r.K == "p" && r.I != rc.you && !slices.Contains(out, r) {
					out = append(out, r)
				}
			}
			return
		},
		"TriggeredSources": trigAll(func(e *Event) []Ref {
			if e.Mode == "DamageAll" { // the others are what was dealt damage
				return []Ref{*e.Source}
			}
			return e.Cards
		}),
		"Emerged":                    cast(func(c *Cast) []Ref { return one(c.Fed) }),
		"Convoked":                   cast(func(c *Cast) []Ref { return c.Helped }),
		"TriggerRemembered":          definedNames["DelayTriggerRemembered"],
		"AttachedTo":                 attached,
		"DefendingPlayer":            func(g *Game, rc *rctx) []Ref { return g.defender(rc, false) },
		"TriggeredDefender.Opponent": func(g *Game, rc *rctx) []Ref { return playerRefs(g.S.Foes(rc.you)) },
		"TriggeredSpellAbilityTargets": func(g *Game, rc *rctx) (out []Ref) {
			if rc.it != nil && rc.it.Trig != nil {
				if it := g.item(Ref{K: "s", I: rc.it.Trig.Item}); it != nil {
					for _, p := range it.Parts {
						out = append(out, p.Targets...)
					}
				}
			}
			return
		},
		"NextPlayerToYourLeft":  func(g *Game, rc *rctx) []Ref { return []Ref{PlayerRef(g.S.After(rc.you))} },
		"NextPlayerToYourRight": func(g *Game, rc *rctx) []Ref { f := g.S.Around(rc.you); return []Ref{PlayerRef(f[len(f)-1])} },
		"ActivePlayer":          func(g *Game, _ *rctx) []Ref { return []Ref{PlayerRef(g.S.Active)} },
		"TriggeredCardOpponent": func(g *Game, rc *rctx) (out []Ref) {
			for _, r := range g.playersOf(rc, g.defined(rc, "TriggeredCard"), false) {
				out = append(out, playerRefs(g.S.Foes(r.I))...)
			}
			return
		},
		"TargetedSource": func(g *Game, rc *rctx) (out []Ref) { // the cards that those spells and abilities come from
			for _, r := range targets(rc, rc.part, "") {
				out = append(out, g.asCard(r))
			}
			return
		},
		"TargetedPlayerOrController": definedNames["TargetedOrController"],
		"Commander": func(g *Game, rc *rctx) (out []Ref) { // the ones that this player owns
			for _, m := range g.S.Commanders {
				if m.ID >= 0 && g.S.Cards[m.ID].Owner == rc.you {
					out = append(out, g.ref(m.ID))
				}
			}
			return
		},
	}
	for n, f := range more {
		definedNames[n] = f
	}
	for alias, n := range map[string]string{"Player.You": "You", "Player.Opponent": "Opponent", "Player.Other": "Opponent", "OpponentYouCtrl": "Opponent", "Each": "Player",
		"CardSource": "Self", "EnchantedPlayer": "Enchanted", "TriggeredOriginalController": "TriggeredPlayer", "ExiledWithSource": "ExiledWith", "CorrectedSelf": "Self", "Parent": "Self", "ThisTargetedPlayer": "TargetedPlayer",
		"TriggeredNewCard": "TriggeredCard", "TriggeredActivator": "TriggeredPlayer", "TriggeredAttackingPlayer": "TriggeredPlayer",
		"TriggeredSpell": "TriggeredSpellAbility", "Discarded": "Sacrificed", "TopOfLibraryYou": "TopOfLibrary", "TriggeredCardSpellAbility": "TriggeredSpellAbility",
		"EffectSource": "Self", "DirectRemembered": "Remembered", "SacrificedCards": "Sacrificed", "Tapped": "Sacrificed", "Untapped": "Sacrificed", "Returned": "Sacrificed", "Revealed": "Sacrificed", "TappedCards": "Sacrificed", "Beheld": "Sacrificed", "RevealedCards": "Sacrificed",
		"TriggeredAttackers": "TriggeredTargets", "TriggeredBlockers": "TriggeredTargets", "TriggeredCards": "TriggeredTargets", "TriggerObjectsAttackers": "TriggeredTargets", "TriggerObjectsCards": "TriggeredTargets", "TriggeredCrew": "TriggeredTargets",
		"SourceController": "You", "ThisTargetedController": "TargetedController", "ParentTargetedController": "ParentTargetController", "SpellTargeted": "Targeted", "TriggeredSourceSA": "TriggeredSpellAbility", "TriggeredExploited": "TriggeredCard", "TriggeredVoter": "TriggeredPlayer", "CardOwner": "SelfOwner", "CardController": "SelfController", "ChosenCards": "ChosenCard", "TriggeredScryer": "TriggeredPlayer", "ReplacedCards": "ReplacedCard", "ReplacedNewCard": "ReplacedCard", "DiscardedCards": "Sacrificed"} {
		if definedNames[n] == nil {
			definedNames[n] = compileDefined(n)
		}
		definedNames[alias] = definedNames[n]
	}
}

// asCard turns a spell or ability on the stack into the card it came from.
func (g *Game) asCard(r Ref) Ref {
	if r.K == "s" {
		if it := g.item(r); it != nil {
			return it.Src
		} else if it = g.left(r); it != nil {
			return it.Src
		}
	}
	return r
}

// attachedTo is what a card is attached to, or was when it left.
func (g *Game) attachedTo(r Ref) *Ref {
	if l := g.lastOf(r); l != nil {
		return l.Att
	}
	return g.S.Cards[r.I].Att
}

// lastOf is what a card was like when it left the battlefield, if r refers to it as it was there.
func (g *Game) lastOf(r Ref) *Last {
	if r.K != "c" {
		return nil
	}
	if c := &g.S.Cards[r.I]; c.Z != r.Z && c.Last != nil && c.Last.Z == r.Z {
		return c.Last
	}
	return nil
}

var noNotes = &Notes{}

// notes reads what has been recorded on a card.
func (g *Game) notes(r Ref) *Notes {
	if r.K != "c" {
		return noNotes
	}
	n := g.S.Cards[r.I].Notes
	if l := g.lastOf(r); l != nil {
		n = l.Notes
	}
	if n == nil {
		return noNotes
	}
	return n
}

// picked reads what has been chosen for an ability. A lasting effect goes by what was
// chosen as it began: its source may be used again, or forget it at once.
func (g *Game) picked(rc *rctx) *Notes {
	n := g.notes(rc.src)
	if rc.it == nil || rc.it.Kept == nil || rc.it.Kind == "trigger" && (len(n.Cards) > 0 || n.Player > 0) {
		return n
	}
	return rc.it.Kept
}

// nameChosen is the card name that was chosen, for an effect as it began.
func (g *Game) nameChosen(rc *rctx) string {
	if rc.it != nil && rc.it.Kept != nil && rc.it.Kept.Name != "" {
		return rc.it.Kept.Name
	}
	return g.notes(rc.src).Name
}

// note returns a card's notes to be changed. A card that has left keeps its last ones.
func (g *Game) note(r Ref) *Notes {
	n := *g.notes(r)
	c := &g.S.Cards[r.I]
	if l := g.lastOf(r); l != nil {
		x := *l
		x.Notes = &n
		c.Last = &x
	} else {
		c.Notes = &n
	}
	return &n
}

// named are the effects that apply to what Defined$ names even if they have
// targets, which are then who gets it or what is counted: "target opponent gains
// control of this creature".
var named = map[string]bool{"GainControl": true, "CopyPermanent": true, "PutCounter": true, "RemoveCounter": true, "ChangeZone": true, "Goad": true, "Attach": true, "Unattach": true}

// subjects is what an effect applies to: its targets if it has any of its own,
// otherwise what Defined$ names, otherwise the default.
func (g *Game) subjects(rc *rctx, a *Ability, def string) []Ref {
	if a.P.has("ValidTgts") && !(named[a.API] && a.P.has("Defined")) {
		t := rc.it.Parts[rc.part].Targets
		if d := a.P["Defined"]; strings.HasSuffix(d, " & Targeted") {
			return g.defined(rc, d)
		}
		if d := a.P["ThisDefinedAndTgts"]; d != "" {
			t = append(slices.Clone(g.defined(rc, d)), t...)
		}
		return t
	}
	rs := g.defined(rc, a.P.or("Defined", def))
	if a.P["Defined"] == "ExiledCards" && slices.ContainsFunc(a.Cost.Parts, func(x CostPart) bool { return x.Kind == "CollectEvidence" }) {
		rs = rs[:min(1, len(rs))] // the evidence, which was exiled after it, isn't meant
	}
	return rs
}

// players is who an effect applies to. If it has targets and also says who does
// something, the targets are only what that is about, as in "you and target
// opponent each draw" or "draw a card for each creature target opponent controls".
func (g *Game) players(rc *rctx, a *Ability, def string) (out []int) {
	rs := g.subjects(rc, a, def)
	if d, ok := a.P["DefinedPlayer"]; ok {
		if rs = g.defined(rc, d); d == "Targeted" && !slices.ContainsFunc(rs, func(r Ref) bool { return r.K == "p" }) { // "target opponent and up to one target creature they control"
			rs = targets(rc, rc.part, "p")
		}
	} else if d, ok := a.P["Defined"]; ok && a.P.has("ValidTgts") {
		player := func(r Ref) bool { return r.K == "p" }
		if who := g.defined(rc, d); slices.ContainsFunc(who, player) || !slices.ContainsFunc(rs, player) {
			rs = who
		}
	} else if d == "Targeted" && len(rs) > 0 && !slices.ContainsFunc(rs, func(r Ref) bool { return r.K == "p" }) { // "… cards from target player's graveyard. That player …"
		rs = targets(rc, rc.part, "p")
	}
	for _, r := range rs {
		if r.K == "p" {
			out = append(out, r.I)
		}
	}
	return
}

// permanents keeps the subjects that are still the same objects on the battlefield.
func (g *Game) permanents(rc *rctx, a *Ability, def string) (out []int) {
	for _, r := range g.subjects(rc, a, def) {
		if r.K == "c" && !g.onField(r) && g.returned(rc, r) {
			r = g.ref(r.I)
		}
		if r.K == "c" && g.onField(r) {
			out = append(out, r.I)
		}
	}
	return
}

// returned reports whether a target was put onto the battlefield by an earlier
// part of what is resolving, which can go on about it.
func (g *Game) returned(rc *rctx, r Ref) bool {
	return g.S.Cards[r.I].Zone == Battlefield && g.carried(rc, r)
}

// carried is the same for any zone.
func (g *Game) carried(rc *rctx, r Ref) bool {
	c := &g.S.Cards[r.I]
	if rc.it == nil || c.Z != r.Z+1 {
		return false
	}
	for _, x := range rc.it.Parts[:min(rc.part, len(rc.it.Parts))] {
		if a := g.rcDef(rc).Ability(x.Key); a != nil && a.API == "ChangeZone" && zoneNames[a.P["Destination"]] == c.Zone && (slices.Contains(x.Targets, r) || a.P["Defined"] == "Self" && r == rc.src || strings.HasPrefix(a.P["Defined"], "DelayTriggerRemembered") && slices.Contains(rc.it.Own, r)) {
			return true
		}
	}
	return false
}

// among is what an effect about all of something is about: when it is aimed at a
// player, only what that player has.
func (g *Game) among(rc *rctx, a *Ability, f string, z Zone) []int {
	ids := g.matching(rc, f, z)
	var ps []Ref
	if t := a.P["ValidTgts"]; strings.HasPrefix(t, "Player") || strings.HasPrefix(t, "Opponent") {
		ps = targets(rc, rc.part, "p")
	} else if d, ok := a.P["Defined"]; ok && t == "" {
		ps = g.defined(rc, d)
	} else {
		return ids
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return !slices.Contains(ps, PlayerRef(g.S.Cards[id].Ctrl)) })
}

func (g *Game) matching(rc *rctx, f string, z Zone) (out []int) {
	fl := getFilter(f)
	for _, id := range g.zoneCards(z) {
		if fl.card(g, id, rc) {
			out = append(out, id)
		}
	}
	return
}

// trigText is the text of the event that set off what is resolving.
func trigText(rc *rctx) string {
	if rc.it == nil || rc.it.Trig == nil {
		return ""
	}
	return rc.it.Trig.Text
}
