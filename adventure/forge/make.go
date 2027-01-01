package forge

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"path"
	"strings"
)

// Making new worlds, as Forge's World.java does: lands around their own points, bent by
// noise, with places strewn over them and roads from town to town. The woods, lakes and
// mountains come from small patterns in Forge; here they grow where noise wants them to,
// in the same areas.

type worldData struct {
	Width, Height                    int
	PlayerStartPosX, PlayerStartPosY float64
	NoiseZoomBiome                   float64
	BiomesNames                      []string
}

type biomeData struct {
	StartPointX, StartPointY float64
	NoiseWeight, DistWeight  float64
	Width, Height            float64
	InvertHeight, Collision  bool
	PointsOfInterest         []string
	Structures               []struct {
		X, Y, Width, Height float64
		MaskPath            string
	}
}

// pointData is how a point of interest is put on the map.
type pointData struct {
	Name, DisplayName, Type        string
	Count                          int
	RadiusFactor, OffsetX, OffsetY float64
}

func (p *pointData) town() bool { return p.Type == "town" || p.Type == "capital" }

// waves is gradient noise in 0..1.
type waves struct{ seed uint64 }

func (w waves) slope(x, y int, dx, dy float64) float64 {
	h := w.seed ^ uint64(uint32(x))*0x9e3779b97f4a7c15 ^ uint64(uint32(y))*0xc2b2ae3d27d4eb4f
	h = (h ^ h>>31) * 0xbf58476d1ce4e5b9
	h = (h ^ h>>29) * 0x94d049bb133111eb
	a := slopes[h>>59]
	return a[0]*dx + a[1]*dy
}

var slopes = func() (out [32][2]float64) {
	for i := range out {
		out[i][1], out[i][0] = math.Sincos(float64(i) * math.Pi / 16)
	}
	return
}()

func (w waves) at(x, y float64) float64 {
	x0, y0 := math.Floor(x), math.Floor(y)
	dx, dy, i, j := x-x0, y-y0, int(x0), int(y0)
	u, v := dx*dx*dx*(dx*(dx*6-15)+10), dy*dy*dy*(dy*(dy*6-15)+10)
	a, b := w.slope(i, j, dx, dy), w.slope(i+1, j, dx-1, dy)
	c, d := w.slope(i, j+1, dx, dy-1), w.slope(i+1, j+1, dx-1, dy-1)
	a += u * (b - a)
	c += u * (d - c)
	return min(max((a+v*(c-a))*.7+.5, 0), 1) // at most about ±.7 before
}

type spot struct{ x, y int }

// Make makes the world of a seed. Places without a name of their own, which are towns, get none.
func (p *Plane) Make(seed uint64) (*World, error) {
	var d worldData
	if err := p.JSON("world/world.json", &d); err != nil {
		return nil, err
	}
	if d.Width < 50 || d.Height < 50 || d.Width > maxSide || d.Height > maxSide || len(d.BiomesNames) < 2 || len(d.BiomesNames) > Land+1 {
		return nil, fmt.Errorf("a world of %d by %d with %d lands", d.Width, d.Height, len(d.BiomesNames))
	}
	var l []*pointData
	if err := p.JSON("world/points_of_interest.json", &l); err != nil {
		return nil, err
	}
	points := map[string]*pointData{}
	for _, x := range l {
		points[x.Name] = x
	}
	r := rand.New(rand.NewPCG(seed, 20))
	m := &maker{World: &World{W: d.Width, H: d.Height, Tiles: make([]byte, d.Width*d.Height), Seed: int(seed)}, start: spot{int(float64(d.Width) * d.PlayerStartPosX), int(float64(d.Height) * d.PlayerStartPosY)}}
	n, grove := waves{r.Uint64()}, waves{r.Uint64()}
	biomes := make([]biomeData, len(d.BiomesNames))
	for i, name := range d.BiomesNames {
		if err := p.JSON(name, &biomes[i]); err != nil {
			return nil, err
		}
		m.land(byte(i), &biomes[i], d.NoiseZoomBiome, n, grove)
	}
	// Places need room around them. If one finds none, as in Forge, all are strewn anew.
	land := string(m.Tiles)
	for try := 0; ; try++ {
		if try == 20 {
			return nil, fmt.Errorf("no room for all places with seed %d", seed)
		}
		copy(m.Tiles, land)
		m.Places, m.spots, m.towns = nil, nil, nil
		m.clear(m.start, 10)
		if m.strew(biomes, points, r) {
			break
		}
	}
	m.roads()
	return m.World, nil
}

type maker struct {
	*World
	start spot
	spots []spot // where the places are
	towns []int
}

func (m *maker) in(t spot) bool { return t.x >= 0 && t.y >= 0 && t.x < m.W && t.y < m.H }

// land lays one land over those before it.
func (m *maker) land(number byte, b *biomeData, zoom float64, n, grove waves) {
	w, h := b.Width*float64(m.W), b.Height*float64(m.H)
	cx, cy := b.StartPointX*float64(m.W), b.StartPointY*float64(m.H)
	for y := max(0, int(cy-h/2)); y < min(m.H, int(cy+h/2)); y++ {
		for x := max(0, int(cx-w/2)); x < min(m.W, int(cx+w/2)); x++ {
			fx, fy := float64(x), float64(y)
			noise := n.at(fx/float64(m.W)*zoom, fy/float64(m.H)*zoom) * b.NoiseWeight
			dist := math.Hypot(fx-cx, fy-cy) / (max(w, h) / 2) * b.DistWeight
			if noise+dist >= 1 && !(b.InvertHeight && 1-noise+dist < 1) {
				continue
			}
			t := number
			if b.Collision {
				t |= Solid
			}
			for _, s := range b.Structures {
				// Where in its area this is, from -1 to 1 either way.
				sx, sy := (fx-(cx+(s.X-.5)*w))/(s.Width*w/2), (fy-(cy+(s.Y-.5)*h))/(s.Height*h/2)
				far := math.Hypot(sx, sy)
				if far > 1 || strings.HasPrefix(path.Base(s.MaskPath), "ring") && far < .4 {
					continue
				}
				// Thinner at the edge, and always with ways through.
				if grove.at(fx/4.5, fy/4.5)*.7+grove.at(fx/2+900, fy/2)*.3 > .53+.1*far*far {
					t = number | Solid | Built
				}
			}
			m.Tiles[y*m.W+x] = t
		}
	}
}

func (m *maker) clear(c spot, size int) {
	for y := c.y - size; y <= c.y+size; y++ {
		for x := c.x - size; x <= c.x+size; x++ {
			if t := (spot{x, y}); m.in(t) && m.Tiles[y*m.W+x]&Land != 0 {
				m.Tiles[y*m.W+x] &= Land
			}
		}
	}
}

func (m *maker) strew(biomes []biomeData, points map[string]*pointData, r *rand.Rand) bool {
	for i := range biomes {
		b := &biomes[i]
		for _, name := range b.PointsOfInterest {
			x := points[name]
			if x == nil {
				continue
			}
			for range x.Count {
				if !m.put(byte(i), b, x, r) {
					return false
				}
			}
		}
	}
	return true
}

// put finds a spot for a place: at random around the middle of its land, but never close to another.
func (m *maker) put(number byte, b *biomeData, x *pointData, r *rand.Rand) bool {
	w, h := b.Width*float64(m.W), b.Height*float64(m.H)
	for range 2000 {
		far, a := math.Sqrt(r.Float64()/2*x.RadiusFactor), r.Float64()*2*math.Pi
		t := spot{int(b.StartPointX*float64(m.W) + x.OffsetX*w + far*math.Cos(a)*w/2), int(b.StartPointY*float64(m.H) - x.OffsetY*h - far*math.Sin(a)*h/2)}
		free := func() bool {
			if t.x < 3 || t.y < 3 || t.x >= m.W-3 || t.y >= m.H-3 || m.Tiles[t.y*m.W+t.x]&Land != number {
				return false
			}
			for _, s := range m.spots {
				if max(s.x-t.x, t.x-s.x) < 4 && max(s.y-t.y, t.y-s.y) < 4 {
					return false
				}
			}
			return true
		}
		// A place that has one spot only, such as a castle, may have to move a little.
		for k := 0; !free() && k < 40; k++ {
			t.x += r.IntN(5) - 2
			t.y += r.IntN(5) - 2
		}
		if !free() {
			continue
		}
		if x.town() {
			m.towns = append(m.towns, len(m.spots))
		}
		m.spots = append(m.spots, t)
		m.clear(t, 3)
		label := x.DisplayName
		if !x.town() {
			label = cmp.Or(label, x.Name)
		}
		// So that the tile of its door is this spot; see Place.
		m.Places = append(m.Places, Place{Name: x.Name, Label: label, X: float64(t.x * Unit), Y: float64(t.y*Unit) + 20, W: Unit, H: Unit, Active: true})
		return true
	}
	return false
}

// way changes the tiles in a line, which never goes from one to the next across a corner.
func (m *maker) way(a, b spot, f func(at int)) {
	dx, dy, sx, sy := b.x-a.x, b.y-a.y, 1, 1
	if dx < 0 {
		dx, sx = -dx, -1
	}
	if dy < 0 {
		dy, sy = -dy, -1
	}
	for e := dx - dy; ; {
		if f(a.y*m.W + a.x); a == b {
			return
		}
		if 2*e > -dy && a.x != b.x {
			e -= dy
			a.x += sx
		} else {
			e += dx
			a.y += sy
		}
	}
}

func (m *maker) road(at int) { m.Tiles[at] = m.Tiles[at]&Land | Road }

// trail is a way without a road. Where there is sea, there is a narrow strip of land.
func (m *maker) trail(at int) {
	if m.Tiles[at] &= Land | Road; m.Tiles[at]&Land == 0 {
		m.Tiles[at] |= 1
	}
}

func (m *maker) nearest(a spot, of func(i int) bool) int {
	best, far := -1, math.Inf(1)
	for i, s := range m.spots {
		if d := math.Hypot(float64(s.x-a.x), float64(s.y-a.y)); d < far && of(i) {
			best, far = i, d
		}
	}
	return best
}

// roads joins each town to the closest, and every other place to a town. Then it sees to
// it that everything can be reached from the start, which Forge leaves to luck.
func (m *maker) roads() {
	isTown := map[int]bool{}
	for _, i := range m.towns {
		isTown[i] = true
	}
	joined := map[[2]int]bool{}
	for i, s := range m.spots {
		to := m.nearest(s, func(j int) bool { return j != i && isTown[j] && !(isTown[i] && joined[[2]int{j, i}]) })
		if to < 0 {
			continue
		}
		if !isTown[i] {
			m.way(s, m.spots[to], m.trail)
			continue
		}
		joined[[2]int{i, to}] = true
		for y := s.y - 1; y <= s.y+1; y++ {
			for x := s.x - 1; x <= s.x+1; x++ {
				m.road(y*m.W + x)
			}
		}
		m.way(s, m.spots[to], m.road)
	}
	for {
		seen := m.reach(m.start)
		lost := func(i int) bool { return !seen[m.spots[i].y*m.W+m.spots[i].x] }
		i := m.nearest(m.start, lost)
		if i < 0 {
			return
		}
		from := m.start
		if j := m.nearest(m.spots[i], func(j int) bool { return !lost(j) }); j >= 0 {
			from = m.spots[j]
		}
		m.way(from, m.spots[i], m.trail)
	}
}

// reach marks the tiles that can be walked to.
func (m *maker) reach(from spot) []bool {
	at := from.y*m.W + from.x
	seen, todo := make([]bool, len(m.Tiles)), []int{at}
	seen[at] = true
	for len(todo) > 0 {
		t := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, s := range []spot{{t%m.W - 1, t / m.W}, {t%m.W + 1, t / m.W}, {t % m.W, t/m.W - 1}, {t % m.W, t/m.W + 1}} {
			if n := s.y*m.W + s.x; m.in(s) && !seen[n] && Passable(m.Tiles[n]) {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	return seen
}

// Passable says whether somebody can walk on a tile. Roads lead over the sea, too.
func Passable(t byte) bool { return t&Solid == 0 && t&(Land|Road) != 0 }
