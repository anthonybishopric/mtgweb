package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"

	"github.com/anthonybishopric/mtgweb/adventure/forge"
	"github.com/anthonybishopric/mtgweb/data"
)

//go:embed reach.js
var reach string

// floors checks that a tap leads to every sign, shop and door of the adventure.
func floors() {
	p := forge.Open(data.Adventure(), "Shandalar")
	sites, err := p.Sites()
	if err != nil {
		fail("%v", err)
	}
	type thing struct {
		ID   int     `json:"id"`
		Kind string  `json:"kind"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
		W    float64 `json:"w"`
		H    float64 `json:"h"`
	}
	type floor struct {
		Map    string       `json:"map"`
		W      int          `json:"w"`
		H      int          `json:"h"`
		Walls  [][4]float64 `json:"walls"`
		Things []thing      `json:"things"`
	}
	var all []floor
	seen := map[string]bool{}
	for _, s := range sites {
		for todo := []string{s.Map}; len(todo) > 0; todo = todo[1:] {
			f, err := p.Floor(todo[0], nil)
			if err != nil || seen[f.Map] {
				continue
			}
			seen[f.Map] = true
			out := floor{Map: f.Map, W: f.W, H: f.H}
			for _, r := range f.Walls {
				out.Walls = append(out.Walls, [4]float64{math.Round(r.X * 10), math.Round(r.Y * 10), math.Round(r.W * 10), math.Round(r.H * 10)})
			}
			for _, t := range f.Things {
				if t.To != "" {
					todo = append(todo, t.To)
				}
				if t.Kind != "enemy" && !t.Hidden {
					out.Things = append(out.Things, thing{t.ID, t.Kind, t.X, t.Y, t.W, t.H})
				}
			}
			all = append(all, out)
		}
	}
	b, err := json.Marshal(all)
	if err != nil {
		fail("%v", err)
	}
	var got struct {
		Tried, Treasures int
		Out              []string
	}
	if err := json.Unmarshal([]byte(js("("+reach+")("+string(b)+")")), &got); err != nil {
		fail("%v", err)
	}
	fmt.Printf("%d floors, %d things, %d treasures out of reach\n", len(all), got.Tried, got.Treasures)
	if got.Tried < 2000 || len(got.Out) > 0 || got.Treasures > 5 {
		fail("a tap does not lead to %q", got.Out)
	}
}
