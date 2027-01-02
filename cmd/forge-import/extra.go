package main

import (
	"embed"
	"io/fs"
	"log"
	"path"
	"regexp"
	"strings"
)

// Forge writes some cards as a change to another card's script, lacks some
// altogether, and has mistakes in others. This file sees to all three.

// extra holds scripts written for this project: cards/ and tokens/ are like
// Forge's folders, and pictures.txt has a line "picture rarity name" for cards
// whose picture or rarity no other file gives.
//
//go:embed extra
var extra embed.FS

func extraScripts(dir string) map[string]string {
	out := map[string]string{}
	files, err := fs.ReadDir(extra, "extra/"+dir)
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		b, _ := extra.ReadFile(path.Join("extra", dir, f.Name()))
		out[strings.TrimSuffix(f.Name(), ".txt")] = string(b)
	}
	return out
}

// correct applies fixes.txt.
func correct(cards map[string]string) {
	b, _ := extra.ReadFile("extra/fixes.txt")
	at := map[string]string{}
	for k, s := range cards {
		at[nameIn(s)] = k
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.SplitN(l, " | ", 3)
		if len(f) != 3 || l[0] == '#' {
			continue
		}
		if f[2] == "-" { // the line goes
			f[1], f[2] = f[1]+"\n", ""
		}
		old, all := strings.CutPrefix(f[1], "*")
		if k := at[f[0]]; strings.Count(cards[k], old) != 1 && !(all && strings.Contains(cards[k], old)) || f[2] != "" && strings.Contains(cards[k], f[2]) {
			log.Printf("look at fixes.txt again: %s is not as it was", f[0])
		} else {
			cards[k] = strings.ReplaceAll(cards[k], old, f[2])
		}
	}
}

// extraFacts reads pictures.txt into the pictures and rarities, where those are silent.
func extraFacts(art pictures, rarity map[string]string) {
	b, _ := extra.ReadFile("extra/pictures.txt")
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.SplitN(l, " ", 3); len(f) == 3 && f[0] != "#" {
			if f[0] != "-" {
				art[f[2]] = f[0]
			}
			if rarity[f[2]] == "" && f[1] != "-" {
				rarity[f[2]] = f[1]
			}
		}
	}
}

func nameIn(script string) string {
	_, s, ok := strings.Cut("\n"+script, "\nName:")
	if !ok {
		return ""
	}
	s, _, _ = strings.Cut(s, "\n")
	return strings.TrimSpace(s)
}

const flavor = "\nVariant:UniversesWithin:FlavorName:"

// expand writes out cards that borrow a face from another one, and adds the
// cards that are another one under a different name. of is what each of those is.
func expand(cards map[string]string) (of map[string]string) {
	faces := map[string]string{}
	for k, s := range cards {
		s = strings.ReplaceAll(s, "\r", "")
		cards[k] = s
		for i, f := range strings.Split(s, "\nALTERNATE") {
			if n := nameIn(f); n != "" && (i == 0 || faces[n] == "") && !strings.Contains(f, "\nCopyFaceFrom:") {
				faces[n] = strings.TrimSpace(f) + "\n"
			}
		}
	}
	of = map[string]string{}
	for _, k := range sortedKeys(cards) {
		s := cards[k]
		if before, rest, ok := strings.Cut(s, "\nCopyFaceFrom:"); ok {
			n, after, _ := strings.Cut(rest, "\n")
			s = before + "\n" + faces[strings.TrimSpace(n)] + after
			cards[k] = s
		}
		if !strings.Contains(s, flavor) {
			continue
		}
		var out []string
		for _, f := range strings.Split(s, "\nALTERNATE") {
			if _, n, ok := strings.Cut(f, flavor); ok {
				n, _, _ = strings.Cut(n, "\n")
				old := nameIn(f)
				if f = shortly(strings.ReplaceAll(strings.Replace(f, flavor+n, "", 1), old, strings.TrimSpace(n)), old, strings.TrimSpace(n)); len(out) == 0 {
					of[strings.TrimSpace(n)] = old
				}
			}
			out = append(out, f)
		}
		cards[k+" as within"] = strings.Join(out, "\nALTERNATE")
	}
	return
}

// shortly replaces the short form of a card's old name in its rules text, as in
// "Ken gains first strike", but not where the word is a creature type or
// belongs to an ability's name.
func shortly(script, old, name string) string {
	short, _, ok := strings.Cut(old, ",")
	if !ok {
		return script
	}
	name, _, _ = strings.Cut(name, ",")
	before, text, ok := strings.Cut(script, "\nOracle:")
	if !ok {
		return script
	}
	re := regexp.MustCompile(`(^|\\n|[^-\w])` + regexp.QuoteMeta(short) + `((?: (?:enters?|leaves|attacks|blocks|deals|dies|is|was|has|gets|gains|becomes|connives|can't|from|by|to|and|without)\b)|'s\b|[.,:]|\\n|$)`)
	return before + "\nOracle:" + re.ReplaceAllString(text, "${1}"+strings.ReplaceAll(name, "$", "$$")+"${2}")
}
