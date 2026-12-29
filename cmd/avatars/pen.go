package main

import "math"

const size = 128

// pen draws shaded shapes on a square of tones, from 0, dark, to 1, light.
// The light comes from the upper left.
type pen struct {
	tone [size][size]float64
	on   [size][size]bool
	both bool    // also draw the mirror image
	flat bool    // no shading
	edge float64 // width of the dark line around a shape
}

type P [2]float64

// lit is the tone of a surface that leans by (nx, ny) from facing the viewer.
func lit(bias, nx, ny float64) float64 {
	l := math.Hypot(nx, ny)
	if l > 1 {
		nx, ny = nx/l, ny/l
	}
	nz := math.Sqrt(max(0, 1-nx*nx-ny*ny))
	return bias + ((-.48*nx-.64*ny+.6*nz)-.6)*.75
}

// shape paints where f says that a pixel is inside, how deep, and which way it leans.
func (c *pen) shape(bias float64, f func(x, y float64) (depth, nx, ny float64)) {
	for m := 0; m < 2; m++ {
		if m == 1 && !c.both {
			return
		}
		for y := range size {
			for x := range size {
				px, sign := float64(x)+.5, 1.0
				if m == 1 {
					px, sign = size-px, -1
				}
				d, nx, ny := f(px, float64(y)+.5)
				if d <= 0 {
					continue
				}
				v := bias
				if !c.flat {
					v = lit(bias, nx*sign, ny)
				}
				if d < c.edge {
					v = 0
				}
				c.tone[y][x], c.on[y][x] = v, true
			}
		}
	}
}

// ball paints an ellipsoid.
func (c *pen) ball(bias, cx, cy, rx, ry float64) {
	c.shape(bias, func(x, y float64) (float64, float64, float64) {
		nx, ny := (x-cx)/rx, (y-cy)/ry
		return (1 - math.Hypot(nx, ny)) * min(rx, ry), nx, ny
	})
}

// limb paints a tube through points of x, y and radius, with soft bends.
func (c *pen) limb(bias float64, v ...float64) {
	var at []P
	var r []float64
	for i := 0; i < len(v); i += 3 {
		at, r = append(at, P{v[i], v[i+1]}), append(r, v[i+2])
	}
	at, r = smooth(at, r, false)
	c.shape(bias, func(x, y float64) (float64, float64, float64) {
		best, bx, by := -1.0, 0.0, 0.0
		for i := 1; i < len(at); i++ {
			dx, dy, t := near(x, y, at[i-1], at[i])
			w := r[i-1] + (r[i]-r[i-1])*t
			if d := w - math.Hypot(dx, dy); d > best {
				best, bx, by = d, dx/w, dy/w
			}
		}
		return best, bx, by
	})
}

// poly paints an area with corners, and round edges of a width.
func (c *pen) poly(bias, bevel float64, v ...float64) { c.area(bias, bevel, points(v)) }

// blob is a poly without corners.
func (c *pen) blob(bias, bevel float64, v ...float64) {
	at, _ := smooth(points(v), nil, true)
	c.area(bias, bevel, at)
}

func points(v []float64) (at []P) {
	for i := 0; i < len(v); i += 2 {
		at = append(at, P{v[i], v[i+1]})
	}
	return
}

func (c *pen) area(bias, bevel float64, at []P) {
	c.shape(bias, func(x, y float64) (float64, float64, float64) {
		in, best, bx, by := false, 1e9, 0.0, 0.0
		for i := range at {
			a, b := at[i], at[(i+1)%len(at)]
			if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
				in = !in
			}
			dx, dy, _ := near(x, y, a, b)
			if d := math.Hypot(dx, dy); d < best {
				best, bx, by = d, dx, dy
			}
		}
		if !in {
			return -1, 0, 0
		}
		if best == 0 || best >= bevel {
			return best + .01, 0, 0
		}
		k := (1 - best/bevel) / best
		return best + .01, -bx * k, -by * k
	})
}

// near is the way from the closest point of a line to (x, y), and where that point is.
func near(x, y float64, a, b P) (dx, dy, t float64) {
	ex, ey := b[0]-a[0], b[1]-a[1]
	if l := ex*ex + ey*ey; l > 0 {
		t = min(1, max(0, ((x-a[0])*ex+(y-a[1])*ey)/l))
	}
	return x - a[0] - ex*t, y - a[1] - ey*t, t
}

// smooth puts more points between points, on a curve through them.
func smooth(at []P, r []float64, closed bool) (out []P, or []float64) {
	n := len(at)
	get := func(i int) P {
		if closed {
			return at[(i+n)%n]
		}
		return at[min(n-1, max(0, i))]
	}
	last := n - 1
	if closed {
		last = n
	}
	for i := range last {
		a, b, c, d := get(i-1), get(i), get(i+1), get(i+2)
		for k := range 8 {
			t := float64(k) / 8
			var p P
			for j := range p {
				p[j] = .5 * (2*b[j] + (c[j]-a[j])*t + (2*a[j]-5*b[j]+4*c[j]-d[j])*t*t + (3*b[j]-a[j]-3*c[j]+d[j])*t*t*t)
			}
			out = append(out, p)
			if r != nil {
				or = append(or, r[i]+(r[i+1]-r[i])*t)
			}
		}
	}
	if !closed {
		out = append(out, at[n-1])
		or = append(or, r[n-1])
	}
	return
}

// mirror draws the same on both sides.
func (c *pen) mirror(f func()) { c.both = true; f(); c.both = false }

// mark draws something flat without a line around it, such as an eye.
func (c *pen) mark(f func()) {
	e := c.edge
	c.flat, c.edge = true, 0
	f()
	c.flat, c.edge = false, e
}

// soft draws shaded shapes without a line around them.
func (c *pen) soft(f func()) {
	e := c.edge
	c.edge = 0
	f()
	c.edge = e
}

var bayer = [4][4]float64{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

// pixels are the picture in 0, nothing, and 1 to 3, the dark, middle and light color.
func (c *pen) pixels() (out [size][size]uint8) {
	for y := range size {
		for x := range size {
			if !c.on[y][x] {
				continue
			}
			v := c.tone[y][x] + (bayer[y%4][x%4]-7.5)/16*.13
			switch {
			case v < .3:
				out[y][x] = 1
			case v < .62:
				out[y][x] = 2
			default:
				out[y][x] = 3
			}
		}
	}
	return
}
