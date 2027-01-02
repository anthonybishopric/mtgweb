package main

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"strings"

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
		Out  bool    `json:"out"`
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
					out.Things = append(out.Things, thing{t.ID, t.Kind, t.X, t.Y, t.W, t.H, t.Kind == "entry" && t.To == ""})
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
	towns(p)
}

// towns draws every town as the page does, and checks that signs hang on the shops that have a wall
// for one, and that no path breaks off where a piece of it has no picture. Of every other floor it
// checks that no part of a building is missing.
func towns(p *forge.Plane) {
	maps, err := p.Sites()
	if err != nil {
		fail("%v", err)
	}
	tints, seen, signs, pieces, count := data.Tints(), map[string]bool{}, 0, 0, 0
	var todo []string
	sites := map[string]bool{}
	for _, s := range maps {
		sites[p.MapName(s.Map)] = true
		todo = append(todo, s.Map)
	}
	for ; len(todo) > 0; todo = todo[1:] {
		f, err := p.Floor(todo[0], tints)
		if err != nil || seen[f.Map] {
			continue
		}
		seen[f.Map] = true
		for _, t := range f.Things {
			if t.To != "" {
				todo = append(todo, t.To)
			}
		}
		town := sites[f.Map] && (strings.Contains(f.Map, "town") || strings.Contains(f.Map, "capital"))
		type thing struct {
			ID   int         `json:"id"`
			Kind string      `json:"kind"`
			X    float64     `json:"x"`
			Y    float64     `json:"y"`
			W    float64     `json:"w"`
			H    float64     `json:"h"`
			Out  bool        `json:"out"`
			Goes string      `json:"goes"`
			Sign *[2]float64 `json:"sign"`
		}
		in := struct {
			W      int      `json:"w"`
			H      int      `json:"h"`
			Tiles  [][6]any `json:"tiles"`
			Layers [][]byte `json:"layers"`
			Things []thing  `json:"things"`
			Town   bool     `json:"town"`
		}{W: f.W, H: f.H, Town: town}
		for _, t := range f.Tiles {
			in.Tiles = append(in.Tiles, [6]any{t.Picture, t.N, t.Tint[0], t.Tint[1], t.Tint[2], t.Tint[3]})
		}
		for _, l := range f.Layers {
			var b []byte
			for _, n := range l {
				b = binary.LittleEndian.AppendUint16(b, n)
			}
			in.Layers = append(in.Layers, b)
		}
		for _, t := range f.Things {
			if t.Kind == "Rotating" {
				t.Kind = "shop"
			}
			in.Things = append(in.Things, thing{t.ID, t.Kind, t.X, t.Y, t.W, t.H, t.To == "", t.Goes(), t.Sign})
		}
		b, err := json.Marshal(in)
		if err != nil {
			fail("%v", err)
		}
		var got struct {
			Signs, Pieces int
			Off           []string
		}
		if err := json.Unmarshal([]byte(js("("+drawTown+")("+string(b)+")")), &got); err != nil {
			fail("%v", err)
		}
		if len(got.Off) > 0 {
			fail("%s: %q", f.Map, got.Off)
		}
		if town {
			count++
			signs, pieces = signs+got.Signs, pieces+got.Pieces
		}
		if *picture != "" && strings.Contains(f.Map, *picture) {
			shot("floor-" + strings.TrimSuffix(path.Base(f.Map), ".tmx"))
			js(`(()=>{const d=document.querySelector('#floors');d.scrollTo(Math.max(0,2*window.wayOut[0]-innerWidth/2+d.firstChild.offsetLeft),2*window.wayOut[1]-innerHeight/2)})()`)
			shot("out-" + strings.TrimSuffix(path.Base(f.Map), ".tmx"))
		}
	}
	fmt.Printf("%d towns, %d signs on walls, %d pieces of paths put together; no building lacks a part on %d floors\n", count, signs, pieces, len(seen))
	if signs < 20 || pieces < 5 {
		fail("the towns are not drawn as they were")
	}
}

const drawTown = `async s => {
	const f = await import('/js/floor.js'), m = await import('/js/map.js'), art = await m.loadTiles(), off = [];
	if (!art.image) return JSON.stringify({ signs: 99, pieces: 99, off });
	const floor = Object.assign(s, f.paint(s, art, { wall: () => false })), spots = f.posts(floor, s.things), c = floor.picture.getContext('2d');
	for (const n of new Set(floor.plain)) off.push('part ' + n + ' of a building is not drawn');
	let signs = 0;
	for (const t of s.things) {
		const at = spots.get(t.id);
		if (!at) continue;
		f.board(c, t.kind, ...at);
		signs += at[2];
		if (s.town && at[2] && Math.hypot(at[0] - t.x - t.w / 2, at[1] - t.y - t.h / 2) > 24) off.push('sign of ' + t.id + ' at ' + at);
	}
	// With some of the dark around it, into which the ways out lead.
	const ways = f.exits(floor, s.things), whole = document.createElement('canvas'), w = whole.getContext('2d');
	whole.width = floor.picture.width + 96; whole.height = floor.picture.height + 96;
	w.fillStyle = '#0b0d12'; w.fillRect(0, 0, whole.width, whole.height); w.translate(48, 48); w.drawImage(floor.picture, 0, 0);
	let gates = 0;
	for (const t of s.things.filter(t => t.kind === 'entry')) f.trail(w, floor, t, ways.get(t.id), 400, true);
	for (const t of s.things.filter(t => t.kind === 'entry')) {
		const way = ways.get(t.id);
		f.pointer(w, t, way);
		if (t.out && way.sign) { window.wayOut = [t.x + t.w / 2 + 48, t.y + t.h / 2 + 48]; gates++; }
		if (s.town && way.sign && s.things.some(o => o.id !== t.id && spots.get(o.id) && Math.hypot(spots.get(o.id)[0] - way.sign[0], spots.get(o.id)[1] - way.sign[1]) < 12)) off.push('two signs at ' + way.sign);
	}
	if (s.town && gates !== 1 && s.things.some(t => t.out)) off.push(gates + ' signs to the way out');
	const at = i => art.at('main.png', i), lack = s.tiles.filter(([name, n]) => name === 'main.png' && !at(n)).map(t => t[1]);
	const path = n => [1073, 1077, 1680, 2308].some(p => n > p && (n - p) % 158 < 4 && n - p < 632);
	if (s.town) for (const n of lack) if (path(n) && !f.joined(n, at)) off.push('piece ' + n);
	let d = document.querySelector('#floors'); if (!d) { d = document.createElement('div'); d.id = 'floors'; d.style = 'position:fixed;inset:0;z-index:99;background:#000;overflow:auto'; document.body.append(d); }
	whole.style = 'width:' + 2 * whole.width + 'px;image-rendering:pixelated'; d.replaceChildren(whole);
	return JSON.stringify({ signs, pieces: lack.filter(n => f.joined(n, at)).length, off });
}`
