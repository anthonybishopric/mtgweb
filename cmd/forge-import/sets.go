package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/anthonybishopric/mtgweb/limited"
)

// slot is one part of a booster, such as "3 Uncommon:!dfc" or `1 fromSheet("BRO lands")`.
var slot = regexp.MustCompile(`^\s*(\d+) (.+)$`)

// importSets reads every edition that was sold in booster packs. Only the set's
// own sheet is used: bonus sheets and alternative art are not separate cards here.
func importSets(res, out string, playable map[string]bool, why map[string][]string, top int, report bool) {
	ranks := readRanks(filepath.Join(res, "draft", "rankings"))
	files, _ := filepath.Glob(filepath.Join(res, "editions", "*.txt"))
	var sets []*limited.Set
	block := map[string]int{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			log.Fatal(err)
		}
		s := &limited.Set{Cards: map[string][]string{}}
		section, booster, kind := "", "", ""
		total, have := 0, 0
		for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
			if strings.HasPrefix(l, "[") {
				section = strings.Trim(strings.TrimSpace(l), "[]")
				continue
			}
			if section == "metadata" {
				k, v, _ := strings.Cut(l, "=")
				switch k {
				case "Code":
					s.Code = v
				case "Name":
					s.Name = v
				case "Date":
					s.Date = v
				case "Type":
					kind = v
				case "Booster", "DraftBooster":
					booster = v
				}
			}
			m := editionLine.FindStringSubmatch(l)
			if section != "cards" || m == nil {
				continue
			}
			n := cardName(m[2])
			if slices.Contains(s.Cards[m[1]], n) {
				continue
			}
			if m[1] != "L" {
				total++
			}
			if !playable[n] {
				if m[1] != "L" {
					s.Missing = append(s.Missing, n)
				}
				if len(why[n]) == 1 {
					block[why[n][0]]++
				}
				continue
			}
			if m[1] != "L" {
				have++
			}
			s.Cards[m[1]] = append(s.Cards[m[1]], n)
		}
		if booster == "" || total < 60 || kind != "Expansion" && kind != "Core" && kind != "Draft" && kind != "Reprint" && kind != "Starter" {
			for _, n := range s.Missing {
				if len(why[n]) == 1 {
					block[why[n][0]]--
				}
			}
			continue
		}
		for _, piece := range strings.Split(booster, ",") {
			m := slot.FindStringSubmatch(piece)
			if m == nil {
				continue
			}
			k, _ := strconv.Atoi(m[1])
			n, sheet := strings.ToLower(m[2]), false
			if !strings.HasPrefix(n, "fromsheet") {
				n, _, _ = strings.Cut(n, ":")
			} else {
				sheet = true
			}
			switch {
			case !sheet && strings.HasPrefix(n, "uncommon"):
				s.Pack.U += k
			case !sheet && (strings.HasPrefix(n, "rare") || strings.HasPrefix(n, "mythic")):
				s.Pack.R += k
			case strings.Contains(n, "land"):
				s.Pack.L += k
			case sheet, strings.Contains(n, "wildcard"), n == "dfc", n == "any", n == "foil":
				s.Pack.W += k
			default:
				s.Pack.C += k
			}
		}
		s.Playable = 100 * have / total
		if rank := ranks[s.Code]; rank != nil {
			s.Score = map[string][]int{}
			for r, names := range s.Cards {
				for _, n := range names {
					score, ok := rank[n]
					if !ok {
						score = -1
					}
					if r != "L" {
						s.Score[r] = append(s.Score[r], score)
					}
				}
			}
		}
		if s.Code == whyNot {
			for _, n := range s.Missing {
				fmt.Printf("%s %s: %s\n", s.Code, n, strings.Join(why[n], "; "))
			}
		}
		sets = append(sets, s)
	}
	slices.SortFunc(sets, func(a, b *limited.Set) int { return strings.Compare(b.Date+b.Code, a.Date+a.Code) })
	b, err := json.Marshal(sets)
	if err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(out, "data", "sets.json"), b)
	bands := [5]int{}
	sum := 0
	for _, s := range sets {
		sum += s.Playable
		for i, min := range []int{100, 90, 80, 70, 0} {
			if s.Playable >= min {
				bands[i]++
				break
			}
		}
		if report {
			fmt.Printf("%s %-5s %3d%% %4d missing  %s %+v\n", s.Date, s.Code, s.Playable, len(s.Missing), s.Name, s.Pack)
		}
	}
	fmt.Printf("sets: %d with boosters, %d%% playable on average; complete %d, 90%%+ %d, 80%%+ %d, 70%%+ %d, less %d\n", len(sets), sum/len(sets), bands[0], bands[1], bands[2], bands[3], bands[4])
	keys := sortedKeys(block)
	slices.SortStableFunc(keys, func(a, b string) int { return block[b] - block[a] })
	fmt.Println("cards in these sets blocked only by:")
	for _, k := range keys[:min(top, len(keys))] {
		fmt.Printf("%4d %s\n", block[k], k)
	}
}

// readRanks reads Forge's draft rankings, by set and card, as scores from 0 to
// 100 for the best card of the set.
func readRanks(dir string) map[string]map[string]int {
	out := map[string]map[string]int{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.rnk"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			log.Fatal(err)
		}
		rank, last := map[string]map[string]int{}, map[string]int{}
		for _, l := range strings.Split(string(b), "\n") {
			p := strings.Split(strings.TrimSpace(l), "|") // #1|Razormane Masticore|R|10E
			if len(p) < 4 || !strings.HasPrefix(p[0], "#") {
				continue
			}
			n, err := strconv.Atoi(p[0][1:])
			if err != nil {
				continue
			}
			if rank[p[3]] == nil {
				rank[p[3]] = map[string]int{}
			}
			rank[p[3]][p[1]] = n
			last[p[3]] = max(last[p[3]], n)
		}
		for set, m := range rank {
			if out[set] == nil {
				out[set] = map[string]int{}
			}
			for n, r := range m {
				out[set][n] = 100 - 100*r/last[set]
			}
		}
	}
	return out
}

// cardName is the name a card has in the database: that of its first face.
func cardName(s string) string {
	n, _, _ := strings.Cut(strings.TrimSpace(s), " // ")
	return n
}
