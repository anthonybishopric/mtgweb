package forge

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Floor is one map of a dungeon, drawn with Tiled. Positions are in units from its
// north-west corner, like those of the world.
// A Tile is a cell of one of Forge's pictures, counted from the left and then downwards.
type Tile struct {
	Picture string // its file's name
	N       int
	Tint    [4]byte // its average color: red, green, blue and how much there is
}

// A cell of a layer is the number of its tile plus one, or 0. The upper three bits tell that
// it is mirrored: from left to right, from top to bottom, and then along the diagonal, which
// comes first.
const Flipped = 0xE000

type Floor struct {
	Map     string // its file, see Plane.MapName
	W, H    int    // in tiles
	Walls   []Rect // where nobody can walk
	Things  []*Thing
	Tiles   []Tile
	Layers  [][]uint16 // what is seen, from the bottom up; see Flipped
	Effect  *Effect    // on everybody who lives there
	Respawn bool       // enemies come back
	points  map[string][2]float64
	Wrong   []string // texts that are not valid JSON, which are left out
}

type Rect struct{ X, Y, W, H float64 }

func (r Rect) Hits(o Rect) bool {
	return r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H
}

// Thing is something on a floor. What it is comes from its Type in Forge: entry,
// portal, reward, enemy, dialog, inn, shop and so on.
type Thing struct {
	Rect
	ID     int
	Kind   string
	Hidden bool
	Not    [4]bool // on which levels it is not there; see Level.SpawnRank
	// Of ways in and out.
	To        string // another map, or "" for the world outside
	Target    int    // where one arrives there
	Direction string
	Spawn     bool // whoever comes from outside arrives here
	NoExit    bool
	Closed    bool // a portal that has to be opened
	// Of enemies.
	Enemy, Name, Deck     string
	Threat, Pursue, Speed float64 // how near one can come, how far it follows, and what is added to its speed
	Way                   []Step
	Inactive              bool // until something wakes it
	Effect                *Effect
	NoFloorEffect         bool
	Defeat                []Dialog // what comes after it was beaten
	// Of shops: the lists that one is chosen from, the common ones first. A stall that
	// changes has only the first.
	Shops     [4][]string
	NoRestock bool
	Arena     *Arena
	Board     string // the kind of quests that are given out here
	Optional  bool   // a floor is clear without beating this enemy
	// Of anything.
	Reward []Reward
	Talk   []Dialog
	Sprite string
	// Where the sign of a shop hangs, from its door: the place on the house that is meant for it.
	Sign *[2]float64
}

// Arena is where one fights several enemies in turn.
type Arena struct {
	EnemyPool        []string
	Rounds, EntryFee int
	Rewards          [][]Reward // for each round that was won
}

// Step is a part of the way that an enemy goes: a place to go to or a time to wait.
type Step struct{ X, Y, Wait float64 }

// Dialog is a text with answers, each a dialog itself, and what it does.
type Dialog struct {
	Name, Text string
	IsDisabled bool
	Action     []Action
	Condition  []Condition
	Options    []Dialog
}

type Flag struct {
	Key, Op string
	Val     int
}

type Action struct {
	RemoveItem, AddItem                                    string
	AddLife, AddGold, AddShards                            int
	DeleteMapObject, ActivateMapObject, BattleWithActorID  int // -1 is whose dialog it is
	GiveBlessing, SetEffect                                *Effect
	SetMapFlag, SetQuestFlag, SetCharacterFlag             *Flag
	AdvanceMapFlag, AdvanceQuestFlag, AdvanceCharacterFlag string
	IssueQuest                                             any
	GrantRewards, GrantRewardsChoice                       []Reward
	AddMapReputation                                       int
	POIReference                                           string // whose reputation that is, if not that of this place
}

type Condition struct {
	Item, ColorIdentity, HasBlessing                 string
	HasGold, HasShards, HasLife, ActorID             int
	GetMapFlag, GetQuestFlag, GetCharacterFlag       *Flag
	CheckMapFlag, CheckQuestFlag, CheckCharacterFlag string
	HasMapReputation                                 *int
	Not                                              bool
}

// What Tiled writes.
type (
	tmxProps []struct {
		Name string `xml:"name,attr"`
		// A long value is the text of the element.
		Value *string `xml:"value,attr"`
		Text  string  `xml:",chardata"`
	}
	tmxObject struct {
		ID       int      `xml:"id,attr"`
		Type     string   `xml:"type,attr"`
		Class    string   `xml:"class,attr"`
		Template string   `xml:"template,attr"`
		GID      uint32   `xml:"gid,attr"`
		X        float64  `xml:"x,attr"`
		Y        float64  `xml:"y,attr"`
		W        *float64 `xml:"width,attr"`
		H        *float64 `xml:"height,attr"`
		Visible  *int     `xml:"visible,attr"`
		Props    tmxProps `xml:"properties>property"`
	}
	tmxSet struct {
		First  uint32 `xml:"firstgid,attr"`
		Source string `xml:"source,attr"`
		Count  int    `xml:"tilecount,attr"`
		Image  struct {
			Source string `xml:"source,attr"`
		} `xml:"image"`
		Tiles []struct {
			ID    int         `xml:"id,attr"`
			Solid []tmxObject `xml:"objectgroup>object"`
		} `xml:"tile"`
	}
	tmxMap struct {
		W      int        `xml:"width,attr"`
		H      int        `xml:"height,attr"`
		Props  tmxProps   `xml:"properties>property"`
		Sets   []tmxSet   `xml:"tileset"`
		Layers []tmxLayer `xml:"layer"`
		Groups []struct {
			Objects []tmxObject `xml:"object"`
		} `xml:"objectgroup"`
	}
	tmxLayer struct {
		W       int    `xml:"width,attr"`
		H       int    `xml:"height,attr"`
		Visible *int   `xml:"visible,attr"`
		Opacity string `xml:"opacity,attr"`
		Data    struct {
			Encoding    string `xml:"encoding,attr"`
			Compression string `xml:"compression,attr"`
			Text        string `xml:",chardata"`
		} `xml:"data"`
	}
)

func (p tmxProps) into(m map[string]string) {
	for _, x := range p {
		if x.Value != nil {
			m[x.Name] = *x.Value
		} else {
			m[x.Name] = x.Text
		}
	}
}

// MapName is the name of a map without the ways to write it that Forge knows.
func (p *Plane) MapName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return path.Clean(strings.TrimPrefix(strings.TrimPrefix(name, "../common/"), "../"+p.Name+"/"))
}

func (p *Plane) xml(name string, v any) error {
	b, err := p.File(name)
	if err != nil {
		return err
	}
	if err := xml.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

type tmxTemplate struct {
	Object tmxObject `xml:"object"`
}

// sharedXML reads a file once and keeps it. Nobody changes what it returns.
func sharedXML[T any](p *Plane, name string) (*T, error) {
	if v, ok := p.shared.Load(name); ok {
		return v.(*T), nil
	}
	v := new(T)
	if err := p.xml(name, v); err != nil {
		return nil, err
	}
	p.shared.Store(name, v)
	return v, nil
}

const flips, maxTiles = 0xE0000000, 400 * 400

func (l *tmxLayer) cells() ([]uint32, error) {
	n := l.W * l.H
	if l.W <= 0 || l.H <= 0 || n > maxTiles {
		return nil, errors.New("a layer of no good size")
	}
	out := make([]uint32, n)
	text := strings.TrimSpace(l.Data.Text)
	if l.Data.Encoding == "csv" {
		for i, s := range strings.Split(text, ",") {
			if i < n {
				v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
				if err != nil {
					return nil, err
				}
				out[i] = uint32(v)
			}
		}
		return out, nil
	}
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, err
	}
	if l.Data.Compression == "zlib" {
		z, err := zlib.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if b, err = io.ReadAll(io.LimitReader(z, int64(4*n))); err != nil {
			return nil, err
		}
	} else if l.Data.Compression != "" {
		return nil, errors.New("a layer compressed in a way that is not known")
	}
	if len(b) < 4*n {
		return nil, io.ErrUnexpectedEOF
	}
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	return out, nil
}

// Floor reads a map. tints has the average colours of the tiles of each picture, four
// bytes for every one.
func (p *Plane) Floor(name string, tints map[string][]byte) (*Floor, error) {
	name = p.MapName(name)
	var m tmxMap
	if err := p.xml(name, &m); err != nil {
		return nil, err
	}
	if m.W <= 0 || m.H <= 0 || m.W*m.H > maxTiles {
		return nil, fmt.Errorf("%s has no good size", name)
	}
	f := &Floor{Map: name, W: m.W, H: m.H, points: map[string][2]float64{}}
	dir := path.Dir(name)
	solid := map[uint32][]tmxObject{}
	for i := range m.Sets {
		s := &m.Sets[i]
		if s.Source != "" {
			first := s.First
			got, err := sharedXML[tmxSet](p, path.Join(dir, s.Source))
			if err != nil {
				continue // some maps name one that they do not use
			}
			*s = *got
			s.First = first
		}
		for _, t := range s.Tiles {
			if len(t.Solid) > 0 {
				solid[s.First+uint32(t.ID)] = t.Solid
			}
		}
	}
	slices.SortStableFunc(m.Sets, func(a, b tmxSet) int { return int(a.First) - int(b.First) })
	known := map[uint32]uint16{}
	tile := func(g uint32) uint16 {
		if n, ok := known[g]; ok {
			return n
		}
		n := uint16(0)
		for i := len(m.Sets) - 1; i >= 0; i-- {
			if s := &m.Sets[i]; g >= s.First {
				x := Tile{Picture: path.Base(s.Image.Source), N: int(g - s.First)}
				if t := tints[x.Picture]; x.N*4+4 <= len(t) {
					copy(x.Tint[:], t[x.N*4:])
				}
				if x.Tint[3] > 0 && len(f.Tiles) < Flipped^0xFFFF {
					f.Tiles = append(f.Tiles, x)
					n = uint16(len(f.Tiles))
				}
				break
			}
		}
		known[g] = n
		return n
	}
	for i := range m.Layers {
		l := &m.Layers[i]
		cells, err := l.cells()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		seen := (l.Visible == nil || *l.Visible != 0) && l.Opacity != "0"
		look := make([]uint16, f.W*f.H)
		for c, g := range cells {
			turn := uint16(g >> 16 & Flipped)
			x, y := c%l.W, c/l.W
			if g &= ^uint32(flips); g == 0 || x >= f.W || y >= f.H {
				continue
			}
			for _, o := range solid[g] {
				if o.W != nil && o.H != nil && *o.W > 0 && *o.H > 0 {
					f.Walls = append(f.Walls, Rect{float64(x*Unit) + o.X, float64(y*Unit) + o.Y, math.Round(*o.W), math.Round(*o.H)})
				}
			}
			if n := tile(g); n > 0 {
				look[y*f.W+x] = n | turn
			}
		}
		if seen && slices.Max(look) > 0 {
			f.Layers = append(f.Layers, look)
		}
	}
	f.join()
	props := map[string]string{}
	m.Props.into(props)
	if s := strings.TrimSpace(props["dungeonEffect"]); s != "" {
		var e Effect
		if err := json.Unmarshal([]byte(s), &e); err != nil {
			f.Wrong = append(f.Wrong, fmt.Sprintf("dungeonEffect: %v", err))
		} else {
			f.Effect = &e
		}
	}
	f.Respawn = props["respawnEnemies"] == "true"
	ways := map[*Thing]string{}
	for _, g := range m.Groups {
		for i := range g.Objects {
			if t, way := p.thing(f, dir, &g.Objects[i]); t != nil {
				f.Things = append(f.Things, t)
				ways[t] = way
			}
		}
	}
	for t, way := range ways {
		for _, s := range strings.Split(way, ",") {
			s = strings.TrimSpace(s)
			if n, ok := strings.CutPrefix(s, "wait"); ok {
				if v, err := strconv.ParseFloat(n, 64); err == nil {
					t.Way = append(t.Way, Step{Wait: max(v, 0)})
				}
			} else if at, ok := f.points[s]; ok {
				t.Way = append(t.Way, Step{X: at[0], Y: at[1]})
			}
		}
	}
	return f, nil
}

// join makes one wall of those that lie next to each other in a row.
func (f *Floor) join() {
	slices.SortFunc(f.Walls, func(a, b Rect) int {
		for _, d := range []float64{a.Y - b.Y, a.H - b.H, a.X - b.X, a.W - b.W} {
			if d < 0 {
				return -1
			} else if d > 0 {
				return 1
			}
		}
		return 0
	})
	out := f.Walls[:0]
	for _, r := range f.Walls {
		if n := len(out) - 1; n >= 0 && out[n].Y == r.Y && out[n].H == r.H && r.X <= out[n].X+out[n].W {
			out[n].W = max(out[n].W, r.X+r.W-out[n].X)
			continue
		}
		out = append(out, r)
	}
	f.Walls = out
}

// thing makes something of an object. Waypoints and walls are kept by the floor.
func (p *Plane) thing(f *Floor, dir string, o *tmxObject) (*Thing, string) {
	v := map[string]string{}
	kind := ""
	if o.Template != "" {
		if t, err := sharedXML[tmxTemplate](p, path.Join(dir, o.Template)); err == nil {
			t.Object.Props.into(v)
			kind = t.Object.Type + t.Object.Class
			if o.GID == 0 {
				o.GID = t.Object.GID
			}
			if o.W == nil {
				o.W = t.Object.W
			}
			if o.H == nil {
				o.H = t.Object.H
			}
			if o.Visible == nil {
				o.Visible = t.Object.Visible
			}
		}
	}
	o.Props.into(v)
	if s := o.Type + o.Class; s != "" {
		kind = s
	}
	if kind == "" {
		kind = v["type"]
	}
	t := &Thing{ID: o.ID, Kind: kind, Hidden: o.Visible != nil && *o.Visible == 0, Rect: Rect{X: o.X, Y: o.Y}}
	if o.W != nil {
		t.W = *o.W
	}
	if o.H != nil {
		t.H = *o.H
	}
	if o.GID != 0 { // a tile stands on its position
		t.Y -= t.H
	}
	num := func(k string) float64 { n, _ := strconv.ParseFloat(strings.TrimSpace(v[k]), 64); return n }
	// Texts have to be JSON as it is defined. One that is not counts as missing, and is
	// named in Wrong; nothing here guesses what it was meant to be.
	reads := func(k string, to any) bool {
		s := strings.TrimSpace(v[k])
		if s == "" {
			return false
		}
		if err := json.Unmarshal([]byte(s), to); err != nil {
			f.Wrong = append(f.Wrong, fmt.Sprintf("%s of %d: %v", k, o.ID, err))
			return false
		}
		return true
	}
	switch kind {
	case "collision":
		if t.W > 0 && t.H > 0 {
			f.Walls = append(f.Walls, t.Rect)
		}
		return nil, ""
	case "waypoint":
		f.points[strconv.Itoa(o.ID)] = [2]float64{t.X + t.W/2, t.Y + t.H}
		return nil, ""
	case "reward", "enemy":
		for i, l := range []string{"Easy", "Normal", "Hard", "Insane"} {
			t.Not[i] = v["spawn."+l] == "false"
		}
	case "entry", "portal", "dialog", "inn", "exit", "shop", "spellsmith", "shardtrader":
	case "quest":
		if t.Board = v["questtype"]; t.Board == "" {
			return nil, ""
		}
	case "arena":
		if a := new(Arena); reads("arena", a) {
			t.Arena = a
		}
	case "RotatingShop", "Rotating":
		kind, t.Kind = "Rotating", "Rotating"
	default:
		return nil, ""
	}
	for i, k := range []string{"commonShopList", "uncommonShopList", "rareShopList", "mythicShopList"} {
		if kind == "Rotating" && i == 0 {
			k = "rotation"
		}
		for _, n := range strings.Split(v[k], ",") {
			if n = strings.Join(strings.Fields(n), ""); n != "" {
				t.Shops[i] = append(t.Shops[i], n)
			}
		}
	}
	t.NoRestock = v["noRestock"] == "true"
	t.Sprite = v["sprite"]
	if path.Base(o.Template) == "gate.tx" {
		t.Sprite = "gate"
	}
	t.To, t.Direction, t.Spawn, t.NoExit = p.MapName(v["teleport"]), v["direction"], v["spawn"] == "true", v["noExit"] == "true"
	t.Target = int(num("teleportObjectId"))
	t.Closed = kind == "portal" && v["portalState"] != "active"
	if !reads("reward", &t.Reward) {
		t.Reward = nil
	}
	if !reads("dialog", &t.Talk) {
		t.Talk = nil
	}
	if kind == "enemy" {
		if t.Enemy = strings.TrimSpace(v["enemy"]); t.Enemy == "" {
			return nil, ""
		}
		if !reads("defeatDialog", &t.Defeat) {
			t.Defeat = nil
		}
		t.Name, t.Deck = strings.TrimSpace(v["displayNameOverride"]), v["deckOverride"]
		t.Threat, t.Pursue, t.Speed = num("threatRange"), num("pursueRange"), num("speedModifier")
		t.Hidden = t.Hidden || v["hidden"] == "true"
		t.Optional = v["optional"] == "true"
		t.Inactive, t.NoFloorEffect = v["inactive"] == "true", v["ignoreDungeonEffect"] == "true"
		if e := new(Effect); reads("effect", e) {
			t.Effect = e
		}
	}
	switch kind {
	case "shop", "Rotating", "inn", "spellsmith", "shardtrader", "arena", "quest":
		if v["hasSign"] == "true" { // measured upward, from the lower left corner
			t.Sign = &[2]float64{t.X + num("signXOffset"), t.Y + t.H - Unit - num("signYOffset")}
		}
		// Some doors end a hair behind the wall they are in.
		t.Rect = Rect{t.X - 2, t.Y - 2, t.W + 4, t.H + 4}
	}
	return t, v["waypoints"]
}

// Site is a point of interest as Forge describes it.
type Site struct {
	Name, DisplayName, Type, Map, Sprite string
	QuestTags                            []string
	QuestFlagsToActivate                 []Flag // it is not on the map before these hold
}

// Sites are all points of interest, by name.
func (p *Plane) Sites() (map[string]Site, error) {
	var l []Site
	err := p.JSON("world/points_of_interest.json", &l)
	out := map[string]Site{}
	for _, x := range l {
		out[x.Name] = x
	}
	return out, err
}

// SitesOf are the points of interest that a land has, by the name of its biome.
func (p *Plane) SitesOf(biome string) ([]string, error) {
	var b struct{ PointsOfInterest []string }
	return b.PointsOfInterest, p.JSON("world/biomes/"+biome+".json", &b)
}

// Done is what a player has done on a floor: the objects that are gone, and its flags.
type Done struct {
	Gone  []int
	Flags map[string]int
	Fame  int // the player's reputation there
}

// key is what the changes of a place are kept under, but for the map.
func (w *World) key(p Place) string {
	seed := int64(p.X)*715567 + int64(float64(w.H*Unit)-p.Y) + int64(javaHash(p.Name+"/"))
	return strconv.FormatInt(seed, 10) + p.Name + "/"
}

func javaHash(s string) (h int32) {
	for _, c := range s {
		h = h*31 + c
	}
	return
}

// Done reads what was done in the places of a saved world: for the number of each in
// Places and the name of a map.
func (w *World) Done(p *Plane, sites map[string]Site) map[int]map[string]Done {
	l, err := readJava(w.Changes)
	if err != nil || len(l) == 0 {
		return nil
	}
	v := saveData(l[0])
	keys := v.list("keys")
	out := map[int]map[string]Done{}
	at := map[string]int{}
	for i, x := range w.Places {
		if s, ok := sites[x.Name]; ok {
			at[w.key(x)+s.Map] = i
		}
	}
	for n, k := range keys {
		key, _ := k.(string)
		x, ok := at[key]
		name := ""
		if ok {
			name = sites[w.Places[x].Name].Map
		} else { // another floor has its name after that of the place
			i := strings.LastIndex(key, "../")
			if i <= 0 {
				continue
			}
			if x, ok = at[key[:i]]; !ok {
				continue
			}
			name = key[i:]
		}
		o := v.sub("value_" + strconv.Itoa(n))
		d := Done{Flags: map[string]int{}}
		for _, e := range o.set("deletedObjects") {
			if id, ok := plain(e).(int); ok {
				d.Gone = append(d.Gone, id)
			}
		}
		fl := o.set("mapFlags")
		for i := 0; i+1 < len(fl); i += 2 {
			if k, ok := fl[i].(string); ok {
				d.Flags[k], _ = plain(fl[i+1]).(int)
			}
		}
		fame := o.set("reputation")
		for i := 0; i+1 < len(fame); i += 2 {
			if id, ok := plain(fame[i]).(int); ok && id == 0 {
				d.Fame, _ = plain(fame[i+1]).(int)
			}
		}
		if len(d.Gone)+len(d.Flags) == 0 && d.Fame == 0 {
			continue
		}
		if out[x] == nil {
			out[x] = map[string]Done{}
		}
		slices.Sort(d.Gone)
		out[x][p.MapName(name)] = d
	}
	return out
}

// set is what a HashSet or HashMap holds, the keys and values of the latter in turn.
func (v values) set(k string) []any {
	if l, err := readJava(v[k]); err == nil && len(l) > 0 {
		if o, ok := l[0].(*Object); ok && len(o.Extra) > 0 {
			return o.Extra[1:]
		}
	}
	return nil
}

// Goes is which way somebody walks through an entry. Forge says on which side of it one arrives.
func (t *Thing) Goes() string {
	switch t.Direction {
	case "down":
		return "up"
	case "left", "right":
		return t.Direction
	}
	return "down"
}
