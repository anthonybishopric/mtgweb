package engine

import (
	"regexp"
	"strings"
)

// Both halves of a card with fuse can be cast as one spell. That spell is a
// definition of its own, with the second half's instructions after the first's.

const fused = "//f"

// scriptKey is the card whose script holds a definition: one script has both
// faces and what they are when fused.
func scriptKey(k string) string {
	return strings.TrimSuffix(strings.TrimSuffix(k, "//2"), fused)
}

func (d *CardDef) fuse() *CardDef {
	if _, ok := d.kwArg("Fuse"); !ok || d.Alt == nil || d.Back {
		return nil
	}
	front, back, _ := strings.Cut(d.Raw, "\nALTERNATE")
	for n, v := range d.Alt.SVars {
		if w, ok := d.SVars[n]; ok && w != v {
			back = regexp.MustCompile(`\b`+regexp.QuoteMeta(n)+`\b`).ReplaceAllString(back, n+"Second")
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
