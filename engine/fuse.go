package engine

import (
	"regexp"
	"strconv"
	"strings"
)

// Both halves of a card with fuse can be cast as one spell. That spell is a
// definition of its own, with the second half's instructions after the first's.

const fused = "//f"

// scriptKey is the card whose script holds a definition: one script has both
// faces and what they are when fused.
func scriptKey(k string) string {
	for _, s := range []string{"//2", fused, cleft, small} {
		k = strings.TrimSuffix(k, s)
	}
	return k
}

// rename gives a line of a script another name everywhere it is meant, which is
// not where the same word says what kind of effect something is.
func rename(script, from, to string) string {
	return regexp.MustCompile(`((?:Mode|Event|SP|AB|DB)\$ )?\b`+regexp.QuoteMeta(from)+`\b`).ReplaceAllStringFunc(script, func(m string) string {
		return ternary(m == from, to, m)
	})
}

func (d *CardDef) fuse() *CardDef {
	if _, ok := d.kwArg("Fuse"); !ok || d.Alt == nil || d.Back {
		return nil
	}
	front, back, _ := strings.Cut(d.Raw, "\nALTERNATE")
	for n, v := range d.Alt.SVars {
		if w, ok := d.SVars[n]; ok && w != v {
			back = rename(back, n, n+"Second")
		}
	}
	var out []string
	for _, l := range strings.Split(front+"\n"+back, "\n") {
		k, _, _ := strings.Cut(l, ":")
		switch k {
		case "Name", "ManaCost", "Colors", "K", "AlternateMode", "Oracle", "Art":
		case "A":
			if out = append(out, l); strings.Contains(strings.Join(out[:len(out)-1], "\n"), "\nA:") {
				out[len(out)-1] = "SVar:FuseSecond:" + strings.Replace(strings.TrimPrefix(l, "A:"), "SP$", "DB$", 1)
			}
		case "Types":
			if len(out) == 0 {
				out = append(out, "Name:"+d.Name+" // "+d.Alt.Name, l)
			}
		default:
			out = append(out, l)
		}
	}
	// The second half follows the last instruction of the first.
	last := "A"
	for a := d.Spell; a != nil && a.Sub != nil; a = a.Sub {
		last = "SVar:" + strings.TrimPrefix(a.Sub.Key, "V:")
	}
	for i, l := range out {
		if strings.HasPrefix(l, last+":") {
			out[i] += " | SubAbility$ FuseSecond"
			break
		}
	}
	f, err := parseFace(strings.Join(out, "\n"))
	if err != nil {
		return nil
	}
	f.Cost = d.Cost.add(d.Alt.Cost)
	f.CostStr = d.CostStr + " " + d.Alt.CostStr
	f.Colors = d.Colors | d.Alt.Colors
	f.base = f.baseChars()
	return f
}

// A spell cast for its cleave cost does without the words in square brackets.
// Forge has that as a second spell ability, and here it is a definition of its own.

const cleft = "//c"

func cleaved(line string) bool {
	return strings.Contains(line, "SP$") && strings.Contains(line, "PrecostDesc$ Cleave")
}

var cleaveOnly = regexp.MustCompile(`\| (Cost|PrecostDesc|CostDesc|NonBasicSpell)\$ [^|]*`)

func (d *CardDef) cleave() *CardDef {
	if _, ok := d.kwArg("Cleave"); !ok {
		return nil
	}
	var out []string
	for _, l := range strings.Split(d.Raw, "\n") {
		if cleaved(l) {
			l = strings.TrimSpace(cleaveOnly.ReplaceAllString(l, ""))
		} else if strings.HasPrefix(l, "A:SP$") {
			continue
		}
		out = append(out, l)
	}
	f, err := parseFace(strings.Join(out, "\n"))
	if err != nil {
		return nil
	}
	return f
}

// What is cast for its prototype cost is smaller and has a color, as a spell and
// as a permanent, and copies of it are the same (rule 718).

const small = "//p"

func (d *CardDef) prototype() *CardDef {
	arg, ok := d.kwArg("Prototype")
	a := strings.Split(arg, ":")
	if !ok || len(a) != 3 {
		return nil
	}
	out := strings.Split(d.Raw, "\n")
	for i, l := range out {
		if strings.HasPrefix(l, "ManaCost:") {
			out[i] = "ManaCost:" + a[0]
		} else if strings.HasPrefix(l, "PT:") {
			out[i] = "PT:" + a[1] + "/" + a[2]
		}
	}
	f, err := parseFace(strings.Join(out, "\n"))
	if err != nil {
		return nil
	}
	return f
}

// A card spliced onto a spell adds its instructions to it, for that time only.
// Such a spell is a definition of its own too, named after both cards.

const splicedOn = "//+"

// spliced makes the definition that a key such as "Glacial Ray//+Desperate
// Ritual" names, or nil. V:Splice1 and so on are what each spliced card adds.
func (db *DB) spliced(key string) *CardDef {
	ks := strings.Split(key, splicedOn)
	if len(ks) == 1 {
		return nil
	}
	d := db.Get(ks[0])
	src, _, _ := strings.Cut(d.Raw, "\nALTERNATE")
	var also []string
	for i, k := range ks[1:] {
		x := db.Get(k)
		if d == unknownCard || x.Spell == nil {
			return nil
		}
		nth := strconv.Itoa(i + 1)
		add, _, _ := strings.Cut(x.Raw, "\nALTERNATE")
		for n := range x.SVars { // each card's amounts and effects are its own
			add = rename(add, n, n+"Spliced"+nth)
		}
		for _, l := range strings.Split(add, "\n") {
			if a, ok := strings.CutPrefix(l, "A:"); ok {
				src += "\nSVar:Splice" + nth + ":" + a
				also = append(also, "Splice"+nth)
			} else if strings.HasPrefix(l, "SVar:") {
				src += "\n" + l
			}
		}
	}
	f, err := parseFace(src)
	if err != nil {
		return nil
	}
	for _, n := range also {
		f.parseAbility("V:"+n, f.SVars[n], 0)
	}
	f.name(key)
	return f
}
