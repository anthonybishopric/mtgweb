package main

// The tones that things have when they face the viewer.
const (
	black = 0.0
	dark  = .22
	mid   = .46
	pale  = .6
	light = .74
	white = 1.0
)

type creature struct {
	id   string
	draw func(c *pen)
}

var creatures = []creature{
	{"angel", angel}, {"artificer", artificer}, {"bird", bird}, {"cat", cat},
	{"demon", demon}, {"dragon", dragon}, {"dwarf", dwarf}, {"elf", elf},
	{"goblin", goblin}, {"knight", knight}, {"merfolk", merfolk}, {"ooze", ooze},
	{"robot", robot}, {"shade", shade}, {"skeleton", skeleton}, {"spider", spider},
	{"treefolk", treefolk}, {"vampire", vampire}, {"wizard", wizard}, {"wolf", wolf},
}

// person draws a head without hair on a neck: its width, the height of the chin, and the skin.
func person(c *pen, w, chin, skin float64) {
	c.limb(skin-.12, 64, 80, 11, 64, 112, 13)
	c.blob(skin, 16, 64, 28, 64+w*.8, 36, 64+w, 58, 64+w*.78, chin-14, 64+w*.3, chin, 64-w*.3, chin, 64-w*.78, chin-14, 64-w, 58, 64-w*.8, 36)
}

// face draws eyes, a nose and a mouth.
func face(c *pen, eyes, mouth float64) {
	c.mark(func() {
		c.mirror(func() {
			c.poly(black, 1, 43, eyes-3, 50, eyes-5, 58, eyes-1, 57, eyes+4, 47, eyes+4)
			c.poly(white, 1, 45, eyes-1, 50, eyes-2, 56, eyes+1, 55, eyes+3, 48, eyes+3)
			c.poly(black, 1, 50, eyes-3, 54, eyes-2, 54, eyes+4, 50, eyes+4)
			c.limb(black, 41, eyes-8, 1, 49, eyes-11, 1.6, 58, eyes-7, 1.3)
		})
		c.limb(black, 66, eyes+4, .6, 68, eyes+15, .9, 63, eyes+17, 1)
		c.limb(black, 56, mouth, .7, 64, mouth+1.5, 1.2, 72, mouth, .7)
		c.limb(dark, 60, mouth+6, .8, 68, mouth+6, .8)
	})
}

func angel(c *pen) {
	for i, y := range []float64{0, 13, 26, 39} { // wings, feather by feather
		k := float64(i)
		c.mirror(func() {
			c.limb(light, 46, 96, 7, 24+k, 70+y*.6, 8, 5+k*5, 26+y*1.3, 4)
			c.limb(light, 46, 98, 6, 32, 82+y*.5, 7, 14+k*4, 48+y*1.1, 3.5)
		})
	}
	c.mark(func() {
		for _, r := range []float64{4, 2.4} {
			b := map[bool]float64{true: black, false: white}[r > 3]
			c.limb(b, 38, 14, r, 50, 9, r, 64, 7, r, 78, 9, r, 90, 14, r, 78, 19, r, 64, 21, r, 50, 19, r, 38, 14, r)
		}
	})
	c.blob(dark, 9, 64, 24, 86, 32, 94, 56, 92, 84, 98, 104, 82, 110, 46, 110, 30, 104, 36, 84, 34, 56, 42, 32)
	c.blob(mid, 12, 40, 106, 64, 116, 88, 106, 106, 114, 112, 132, 16, 132, 22, 114)
	person(c, 24, 90, pale)
	face(c, 60, 78)
	c.blob(dark, 6, 64, 24, 84, 30, 92, 54, 89, 62, 82, 44, 66, 34, 46, 44, 39, 62, 36, 54, 44, 30)
	c.poly(light, 4, 64, 100, 72, 112, 64, 126, 56, 112)
}

func artificer(c *pen) {
	c.blob(dark, 10, 36, 102, 64, 112, 92, 102, 112, 112, 118, 134, 10, 134, 16, 112)
	c.mirror(func() { c.limb(mid, 42, 102, 5, 48, 116, 5, 50, 132, 5) })
	person(c, 25, 92, pale)
	c.blob(mid, 7, 40, 68, 48, 76, 64, 72, 80, 76, 88, 68, 88, 86, 76, 102, 64, 108, 52, 102, 40, 86)
	c.mark(func() {
		c.limb(black, 55, 84, 1, 64, 82, 1.6, 73, 84, 1)
		c.limb(black, 64, 66, .8, 67, 72, 1, 62, 74, 1)
	})
	c.blob(dark, 7, 38, 46, 40, 24, 64, 14, 88, 24, 90, 46, 64, 40)
	c.limb(mid, 36, 48, 4.5, 64, 42, 4.5, 92, 48, 4.5)
	c.limb(dark, 34, 57, 3, 64, 54, 3, 94, 57, 3)
	c.mirror(func() {
		c.ball(mid, 49, 57, 14, 14)
		c.ball(light, 49, 57, 10, 10)
	})
	c.mark(func() {
		for _, x := range []float64{49, 79} {
			c.limb(black, x+1, 53, 1, x+5, 58, 1.4, x+2, 62, 1)
			c.limb(white, x-5, 57, 1.2, x-3, 52, 1.4)
		}
		c.mirror(func() { c.ball(light, 44, 121, 2, 2) })
	})
	c.limb(mid, 98, 66, 5, 104, 92, 5, 104, 128, 6) // a wrench on the shoulder
	c.poly(light, 4, 88, 64, 86, 46, 93, 42, 94, 54, 101, 55, 104, 43, 110, 48, 108, 64, 100, 70)
}

func bird(c *pen) {
	c.mirror(func() {
		for i := range 4 {
			k := float64(i)
			c.limb(dark+.05, 44, 112, 8, 24-k*2, 98+k*5, 8, 8-k, 74+k*14, 4)
		}
	})
	c.blob(mid, 18, 40, 74, 88, 74, 100, 104, 98, 134, 30, 134, 28, 104)
	c.mark(func() {
		for y := 0; y < 4; y++ {
			for x := -3; x <= 3; x++ {
				cx, cy := 64+float64(x)*10+float64(y%2)*5, 96+float64(y)*9
				c.limb(black, cx-3, cy-3, .8, cx, cy, 1, cx+3, cy-3, .8)
			}
		}
	})
	c.blob(light, 16, 64, 20, 90, 28, 98, 52, 92, 74, 80, 90, 64, 98, 48, 90, 36, 74, 30, 52, 38, 28)
	for i := range 5 { // a crest
		k := float64(i) - 2
		c.limb(mid, 64+k*4, 34, 4.5, 64+k*9, 20+k*k, 5, 64+k*15, 6+k*k*2.5, 1.5)
	}
	c.mirror(func() {
		c.blob(dark, 6, 36, 46, 46, 38, 60, 46, 58, 60, 46, 66, 37, 58)
		c.ball(white, 48, 53, 8, 8)
		c.mark(func() { c.ball(black, 50, 53, 4, 4.5); c.ball(white, 48, 51, 1.3, 1.3) })
		c.limb(dark, 34, 42, 2.5, 48, 40, 3.5, 60, 49, 2.5)
	})
	c.blob(mid, 9, 64, 46, 75, 58, 73, 74, 65, 94, 62, 94, 55, 74, 53, 58)
	c.mark(func() {
		c.limb(black, 56, 72, .8, 64, 77, 1.1, 72, 72, .8)
		c.mirror(func() { c.ball(black, 60, 62, 1.3, 2) })
	})
}

func cat(c *pen) {
	for i := range 11 { // a mane
		k := float64(i) - 5
		c.limb(dark, 64+k*4, 70, 12, 64+k*7.5, 74+(25-k*k)*1.3, 9, 64+k*9.5, 88+(25-k*k)*1.6, 2)
	}
	c.mirror(func() {
		for i := range 5 {
			k := float64(i)
			c.limb(dark, 34, 40+k*11, 11, 22-k*.6, 40+k*13, 8, 9+k*1.5, 34+k*17, 2)
		}
	})
	c.blob(dark, 14, 64, 14, 92, 24, 104, 58, 98, 92, 84, 108, 44, 108, 30, 92, 24, 58, 36, 24)
	c.mirror(func() {
		c.blob(mid, 7, 30, 44, 26, 14, 40, 16, 54, 32)
		c.blob(dark, 5, 34, 36, 32, 21, 42, 25, 48, 33)
	})
	c.blob(mid, 18, 64, 26, 88, 34, 95, 58, 86, 80, 74, 96, 54, 96, 42, 80, 33, 58, 40, 34)
	c.mark(func() {
		c.mirror(func() {
			c.poly(black, 1, 38, 52, 46, 48, 58, 58, 52, 63, 43, 61)
			c.poly(white, 1, 41, 53, 46, 50, 56, 58, 51, 61, 44, 59)
			c.limb(black, 49, 51, 1.6, 50, 60, 1.6)
			c.limb(black, 46, 32, 1, 50, 40, 1.6)
			c.limb(black, 38, 38, 1, 44, 43, 1.6)
			c.limb(black, 35, 66, 1, 41, 67, 1.6)
			c.limb(black, 38, 74, 1, 43, 73, 1.6)
		})
		c.limb(black, 64, 28, 1, 64, 40, 1.8)
	})
	c.limb(pale, 64, 46, 6, 64, 72, 9)
	c.mirror(func() { c.ball(light, 54, 82, 12, 9) })
	c.ball(light, 64, 93, 8, 6)
	c.mark(func() {
		c.poly(black, 1, 55, 70, 73, 70, 67, 78, 61, 78)
		c.limb(black, 64, 76, 1, 64, 86, 1)
		c.mirror(func() {
			c.limb(black, 64, 86, 1.3, 56, 90, 1.3, 48, 86, 1)
			c.ball(black, 50, 82, 1, 1)
			c.ball(black, 55, 84, 1, 1)
			c.limb(white, 46, 82, .7, 30, 80, .6, 18, 84, .5)
			c.limb(white, 46, 86, .7, 32, 88, .6, 22, 95, .5)
		})
	})
}

func demon(c *pen) {
	c.mirror(func() {
		c.poly(dark, 5, 40, 124, 6, 128, 2, 60, 8, 40, 14, 62, 22, 70, 30, 88)
		c.limb(mid, 40, 118, 4, 14, 74, 3, 8, 34, 2)
		c.limb(light, 48, 36, 9, 28, 32, 8, 18, 18, 5.5, 26, 3, 1.5)
		c.blob(mid, 5, 40, 58, 18, 44, 24, 64, 40, 74)
	})
	c.blob(dark, 14, 38, 100, 90, 100, 116, 112, 122, 134, 6, 134, 12, 112)
	c.limb(dark, 64, 88, 14, 64, 112, 18)
	c.blob(mid, 16, 64, 28, 86, 34, 93, 54, 84, 78, 72, 100, 64, 104, 56, 100, 44, 78, 35, 54, 42, 34)
	c.mirror(func() {
		c.limb(mid, 37, 46, 4, 50, 52, 5.5, 62, 61, 4)
		c.limb(mid, 42, 72, 2, 50, 74, 5, 56, 70, 2)
		c.mark(func() {
			c.poly(black, 1, 38, 54, 60, 65, 56, 70, 44, 67)
			c.poly(white, 1, 41, 58, 58, 66, 54, 68, 45, 65)
			c.limb(black, 46, 34, .8, 52, 42, 1.2)
		})
	})
	c.blob(mid, 4, 64, 56, 71, 72, 64, 78, 57, 72)
	c.mark(func() {
		c.blob(black, 1, 46, 82, 64, 86, 82, 82, 76, 93, 64, 96, 52, 93)
		c.mirror(func() {
			c.poly(white, 1, 49, 82, 56, 84, 53, 93)
			c.poly(white, 1, 58, 85, 62, 85, 60, 89)
			c.poly(white, 1, 56, 94, 61, 95, 59, 90)
			c.ball(black, 60, 74, 1.5, 1.5)
		})
	})
}

func dragon(c *pen) { // from the side, looking left
	c.poly(dark, 6, 70, 70, 84, 20, 92, 4, 98, 24, 112, 14, 110, 36, 126, 34, 118, 54, 127, 64, 116, 78, 122, 96, 96, 100) // a wing
	c.limb(mid, 88, 50, 3, 92, 26, 2.5, 93, 6, 1.5)
	c.limb(mid, 90, 54, 3, 104, 36, 2.5, 112, 17, 1.5)
	c.limb(mid, 92, 58, 3, 110, 48, 2.5, 125, 36, 1.5)
	for i, p := range []P{{84, 52}, {92, 66}, {94, 82}, {93, 98}, {91, 114}} { // spikes down the neck
		k := float64(i)
		c.poly(light, 3, p[0]-8, p[1]-8, p[0]+13-k, p[1]-7, p[0]-4, p[1]+10)
	}
	c.limb(mid, 66, 50, 17, 78, 72, 18, 76, 100, 23, 62, 134, 30)
	for i := range 6 { // the belly
		k := float64(i)
		c.limb(light, 60-k*2.4+k*k*.1, 74+k*11, 3.5+k*.3, 50-k*2.6, 78+k*11, 5.5+k*.4)
	}
	c.limb(light, 76, 34, 6, 92, 26, 5, 104, 30, 3.5, 112, 24, 1.2) // horns
	c.limb(light, 72, 28, 6, 84, 14, 5, 97, 10, 3.2, 104, 2, 1.2)
	c.blob(dark, 6, 52, 60, 36, 72, 18, 74, 24, 80, 44, 84, 62, 74) // the lower jaw
	c.mark(func() { c.blob(black, 1, 50, 56, 24, 64, 16, 72, 40, 74, 60, 66) })
	c.blob(mid, 13, 80, 30, 86, 46, 74, 62, 56, 62, 40, 62, 18, 66, 8, 60, 8, 50, 20, 44, 38, 40, 50, 26, 66, 22)
	c.limb(mid, 40, 42, 4, 54, 32, 6, 72, 34, 5)
	c.mark(func() {
		c.poly(black, 1, 46, 42, 64, 36, 66, 44, 56, 48)
		c.poly(white, 1, 49, 42, 62, 38, 63, 43, 56, 46)
		c.limb(black, 57, 39, 1.3, 57, 46, 1.3)
		c.ball(black, 14, 52, 2.6, 2)
		c.limb(black, 24, 50, .8, 34, 46, 1.1)
		for i := range 5 {
			x := 16 + float64(i)*8
			c.poly(white, 1, x, 64-float64(i)*.4, x+5, 63-float64(i)*.4, x+2, 71-float64(i)*.6)
		}
		c.poly(white, 1, 22, 75, 27, 76, 24, 69)
		c.poly(white, 1, 36, 75, 41, 74, 39, 68)
		for y := range 4 {
			for x := range 3 {
				cx, cy := 74+float64(x)*8+float64(y%2)*4, 66+float64(y)*12
				c.limb(dark, cx-2, cy-2, .8, cx, cy+1, 1, cx+3, cy-2, .8)
			}
		}
	})
}

func dwarf(c *pen) {
	c.blob(dark, 12, 34, 92, 94, 92, 122, 108, 126, 134, 2, 134, 6, 108)
	person(c, 28, 90, pale)
	c.mirror(func() { c.ball(pale, 35, 64, 5, 8) })
	c.mark(func() {
		c.mirror(func() {
			c.poly(black, 1, 42, 57, 58, 57, 56, 63, 45, 63)
			c.poly(white, 1, 45, 58, 56, 58, 55, 62, 47, 62)
			c.ball(black, 51, 60, 2.2, 2.4)
		})
	})
	c.blob(mid, 9, 34, 66, 42, 78, 64, 74, 86, 78, 94, 66, 98, 92, 90, 116, 74, 128, 64, 134, 54, 128, 38, 116, 30, 92)
	c.mark(func() { c.blob(black, 1, 54, 84, 64, 82, 74, 84, 64, 89) })
	c.mirror(func() {
		c.limb(light, 63, 76, 5, 50, 80, 6, 38, 92, 5, 30, 90, 1.5)
		c.limb(mid, 44, 98, 6, 44, 114, 7, 50, 130, 5)
		c.limb(light, 38, 111, 4, 50, 112, 4)
		c.mark(func() { c.limb(black, 58, 96, .8, 57, 112, 1.1, 60, 126, .8) })
		c.limb(mid, 40, 53, 3, 50, 50, 4.5, 60, 55, 3)
	})
	c.ball(pale, 64, 70, 8, 6.5)
	c.blob(mid, 10, 30, 50, 34, 26, 50, 12, 64, 8, 78, 12, 94, 26, 98, 50, 64, 44) // a helmet
	c.limb(light, 28, 51, 5, 64, 46, 5.5, 100, 51, 5)
	c.limb(light, 64, 8, 5, 64, 44, 5)
	c.mirror(func() {
		c.limb(light, 34, 34, 7, 18, 30, 6.5, 8, 18, 4.5, 10, 4, 1.5)
		c.mark(func() { c.ball(black, 46, 49, 1.6, 1.6); c.ball(black, 33, 51, 1.6, 1.6) })
	})
}

func elf(c *pen) {
	c.mirror(func() { c.blob(pale, 7, 42, 54, 22, 44, 4, 26, 12, 50, 26, 66, 42, 72) })
	c.mirror(func() { c.mark(func() { c.limb(dark, 38, 60, 1, 24, 52, 1.6, 12, 36, .8) }) })
	c.blob(dark, 9, 64, 12, 90, 22, 97, 54, 94, 90, 100, 120, 28, 120, 34, 90, 31, 54, 38, 22)
	c.blob(mid, 10, 38, 104, 64, 114, 90, 104, 110, 114, 118, 134, 10, 134, 18, 114)
	person(c, 23, 94, pale)
	face(c, 60, 81)
	c.blob(dark, 8, 64, 14, 86, 22, 93, 50, 90, 80, 84, 62, 78, 42, 64, 32, 50, 42, 44, 62, 38, 80, 35, 50, 42, 22)
	c.mark(func() {
		for i := range 3 {
			k := float64(i) * 7
			c.mirror(func() { c.limb(mid, 62-k*.4, 18, .7, 50-k*.7, 26+k*.4, 1, 40-k*.3, 48+k, .7) })
		}
	})
	c.limb(light, 38, 42, 2.5, 52, 37, 3, 64, 42, 3, 76, 37, 3, 90, 42, 2.5)
	c.poly(white, 4, 64, 34, 70, 42, 64, 52, 58, 42)
	c.mirror(func() { c.blob(light, 5, 62, 116, 44, 106, 32, 112, 46, 124) })
	c.ball(white, 64, 117, 5, 5)
}

func goblin(c *pen) {
	c.mirror(func() {
		c.blob(mid, 8, 40, 50, 22, 40, 1, 30, 8, 54, 24, 72, 42, 74)
		c.blob(dark, 5, 36, 56, 22, 48, 9, 38, 16, 54, 28, 65, 38, 68)
	})
	c.blob(dark, 12, 40, 104, 88, 104, 110, 114, 116, 134, 12, 134, 18, 114)
	c.limb(mid, 64, 88, 12, 64, 112, 13)
	c.blob(mid, 18, 64, 22, 86, 28, 96, 50, 92, 74, 78, 96, 64, 102, 50, 96, 36, 74, 32, 50, 42, 28)
	c.mirror(func() {
		c.ball(white, 49, 54, 10.5, 11)
		c.mark(func() { c.ball(black, 52, 56, 4, 4.5); c.ball(white, 50.5, 54, 1.3, 1.3) })
		c.limb(mid, 36, 42, 3, 48, 42, 5, 60, 49, 3)
		c.mark(func() { c.limb(black, 38, 67, .8, 46, 69, 1, 54, 67, .8) })
	})
	c.limb(mid, 64, 50, 5, 64, 66, 7, 66, 76, 5)
	c.mark(func() {
		c.blob(black, 1, 38, 76, 50, 82, 64, 83, 78, 82, 90, 76, 82, 92, 64, 97, 46, 92)
		for i := range 6 {
			x := 43 + float64(i)*7.4
			c.poly(white, 1, x, 80+min(3, float64(i)), x+5, 81+float64(5-i)*.4, x+2.5, 88)
		}
		for i := range 4 {
			x := 50 + float64(i)*7.6
			c.poly(white, 1, x, 93, x+5, 93.5, x+2.5, 86)
		}
		c.mirror(func() { c.ball(black, 61, 73, 1.2, 1.5) })
	})
	c.blob(dark, 7, 34, 38, 40, 18, 64, 9, 88, 18, 94, 38, 64, 31) // a cap
	c.limb(light, 34, 38, 3, 64, 31, 3.5, 94, 38, 3)
	c.mark(func() {
		c.limb(white, 18, 60, 3, 13, 66, 3, 18, 71, 3, 22, 66, 3, 18, 60, 3)
		c.ball(black, 17.5, 66, 2, 3)
	})
}

func knight(c *pen) {
	for i := range 6 { // a plume
		k := float64(i)
		c.limb(pale, 62, 22, 5, 70+k*6, 6+k*2, 6, 88+k*5, 14+k*9, 5, 94+k*3, 34+k*11, 2)
	}
	c.mirror(func() {
		c.blob(mid, 12, 38, 100, 18, 96, 2, 112, 0, 134, 40, 134)
		c.limb(light, 38, 100, 3, 18, 97, 3.5, 4, 111, 3)
	})
	c.blob(mid, 14, 40, 100, 88, 100, 100, 134, 28, 134)
	c.limb(dark, 42, 98, 7, 64, 106, 8, 86, 98, 7)
	c.blob(mid, 20, 64, 10, 84, 18, 95, 42, 94, 72, 84, 96, 64, 108, 44, 96, 34, 72, 33, 42, 44, 18)
	c.limb(light, 64, 12, 4, 64, 46, 4.5)
	c.mark(func() {
		c.mirror(func() {
			c.poly(black, 1, 36, 52, 61, 56, 61, 64, 40, 61)
			for i := range 3 {
				y := 76 + float64(i)*7
				c.limb(black, 46+float64(i)*2, y, 1.4, 54, y+3, 1.4)
			}
			c.limb(white, 42, 57, 1.2, 50, 58.5, 1.2)
		})
	})
	c.poly(light, 4, 33, 46, 64, 50, 95, 46, 94, 53, 69, 57, 67, 104, 64, 108, 61, 104, 59, 57, 34, 53)
	c.mirror(func() { c.ball(light, 36, 64, 4.5, 4.5) })
	c.poly(light, 4, 60, 114, 68, 114, 68, 119, 73, 119, 73, 125, 68, 125, 68, 134, 60, 134, 60, 125, 55, 125, 55, 119, 60, 119)
}

func merfolk(c *pen) {
	c.mirror(func() {
		c.poly(dark, 5, 42, 46, 22, 26, 20, 40, 6, 42, 14, 56, 2, 68, 16, 74, 14, 90, 42, 80)
		for _, e := range []P{{22, 28}, {8, 43}, {4, 68}, {15, 88}} {
			c.limb(mid, 42, 64, 3, (42+e[0])/2, (64+e[1])/2, 2.2, e[0], e[1], 1)
		}
	})
	c.poly(dark, 5, 46, 40, 44, 18, 52, 22, 56, 6, 64, 14, 72, 6, 76, 22, 84, 18, 82, 40)
	for _, x := range []float64{46, 57, 71, 82} {
		c.limb(mid, 64+(x-64)*.6, 40, 3, x, 21-min(12, (18-max(x-64, 64-x))*1.1), 1.2)
	}
	c.blob(dark, 12, 40, 102, 88, 102, 108, 112, 116, 134, 12, 134, 20, 112)
	c.limb(mid, 64, 84, 12, 64, 114, 14)
	c.blob(mid, 18, 64, 26, 85, 34, 92, 58, 84, 82, 72, 97, 56, 97, 44, 82, 36, 58, 43, 34)
	c.mirror(func() {
		c.blob(white, 6, 40, 60, 48, 52, 58, 60, 56, 67, 46, 68)
		c.mark(func() {
			c.ball(black, 51, 61, 3.4, 4.4)
			c.ball(white, 50, 59, 1.1, 1.1)
			for i := range 3 {
				y := 96 + float64(i)*5
				c.limb(black, 54, y, 1.2, 60, y+3, 1.2)
			}
			for i, p := range []P{{45, 44}, {52, 40}, {59, 44}, {52, 48}, {42, 74}, {48, 78}} {
				_ = i
				c.limb(light, p[0]-2, p[1], .8, p[0], p[1]+2, .9, p[0]+2, p[1], .8)
			}
			c.limb(black, 62, 74, 1, 61, 77, 1)
		})
	})
	c.mark(func() { c.limb(black, 52, 86, .8, 64, 84, 1.4, 76, 86, .8) })
	c.limb(light, 40, 42, 2, 64, 33, 3, 88, 42, 2)
	c.ball(white, 64, 35, 5, 6)
	c.limb(light, 40, 112, 3.5, 52, 121, 3.5, 64, 124, 3.5, 76, 121, 3.5, 88, 112, 3.5)
}

func ooze(c *pen) {
	c.blob(mid, 22, 64, 18, 88, 28, 100, 56, 108, 88, 124, 108, 118, 126, 64, 127, 10, 126, 4, 108, 20, 88, 28, 56, 40, 28)
	c.mark(func() {
		c.limb(white, 40, 42, 2, 45, 34, 3, 53, 30, 2.2)
		c.ball(white, 37, 50, 2, 2.6)
	})
	c.limb(mid, 26, 92, 6, 18, 104, 6, 16, 116, 7)
	c.limb(mid, 100, 84, 6, 108, 100, 6, 108, 114, 8)
	c.ball(white, 50, 62, 12, 13)
	c.ball(white, 80, 58, 9, 10)
	c.mark(func() {
		c.ball(black, 53, 64, 5, 6)
		c.ball(white, 51, 61, 1.6, 1.8)
		c.ball(black, 80, 60, 4, 5)
		c.ball(white, 78.5, 57.5, 1.3, 1.4)
		c.blob(black, 1, 40, 84, 56, 88, 76, 86, 92, 78, 88, 96, 72, 106, 54, 104)
	})
	c.mark(func() {
		c.poly(white, 1, 50, 87, 57, 88, 53, 95)
		c.poly(white, 1, 78, 86, 85, 82, 83, 92)
		c.limb(dark, 58, 101, 2, 68, 97, 4, 78, 98, 2)
	})
	c.limb(pale, 34, 82, 1, 34, 96, 3.5)
	c.limb(pale, 97, 66, 1, 98, 78, 3)
	for _, b := range [][3]float64{{26, 112, 4}, {92, 110, 5}, {76, 116, 3}, {44, 116, 3}, {104, 30, 5}, {112, 44, 3}, {22, 38, 4}} {
		c.ball(pale, b[0], b[1], b[2], b[2])
	}
}

func robot(c *pen) {
	c.limb(mid, 64, 30, 2.5, 64, 12, 2.5)
	c.ball(white, 64, 10, 6, 6)
	c.limb(dark, 64, 90, 13, 64, 110, 13)
	c.mark(func() {
		for i := range 3 {
			y := 97 + float64(i)*5
			c.limb(light, 53, y, .9, 75, y, .9)
		}
	})
	c.mirror(func() {
		c.ball(mid, 16, 116, 16, 18)
		c.poly(dark, 4, 34, 50, 24, 52, 24, 74, 34, 76)
		c.ball(light, 24, 63, 6, 9)
	})
	c.poly(mid, 7, 30, 110, 98, 110, 106, 134, 22, 134)
	c.poly(mid, 8, 36, 28, 92, 28, 98, 36, 98, 88, 90, 96, 38, 96, 30, 88, 30, 36)
	c.poly(dark, 4, 37, 42, 91, 42, 94, 48, 94, 64, 89, 70, 39, 70, 34, 64, 34, 48)
	c.mirror(func() {
		c.ball(light, 49, 56, 9.5, 9.5)
		c.mark(func() { c.ball(white, 49, 56, 5, 5); c.ball(black, 49, 56, 2.2, 2.2) })
		c.mark(func() {
			c.ball(black, 37, 35, 1.8, 1.8)
			c.ball(black, 37, 89, 1.8, 1.8)
			c.ball(white, 36.5, 34.5, .8, .8)
		})
	})
	c.poly(dark, 3, 44, 77, 84, 77, 84, 90, 44, 90)
	c.mark(func() {
		for i := range 5 {
			x := 47.0 + float64(i)*7.2
			c.poly(light, 1, x, 79, x+5, 79, x+5, 88, x, 88)
		}
		c.limb(black, 78, 28, .9, 82, 34, .9, 80, 40, .9)
	})
	c.ball(white, 64, 122, 6, 6)
	c.mark(func() { c.limb(black, 38, 116, 1, 38, 130, 1); c.limb(black, 90, 116, 1, 90, 130, 1) })
}

func shade(c *pen) {
	for i := range 7 { // it comes apart below
		k := float64(i) - 3
		c.limb(dark, 64+k*11, 88, 11, 64+k*14, 112-k*k, 9, 64+k*16+4, 127-k*k*1.6, 2)
	}
	c.mirror(func() {
		c.limb(dark, 38, 78, 11, 18, 78, 7, 10, 60, 4.5)
		for i := range 4 {
			k := float64(i)
			c.limb(mid, 11, 62, 3, 3+k*6, 50-k, 2.2, 1+k*8, 36+k*1.5, 1)
		}
	})
	c.blob(dark, 20, 64, 6, 84, 18, 96, 46, 98, 78, 108, 104, 64, 114, 20, 104, 30, 78, 32, 46, 44, 18)
	c.mirror(func() {
		c.limb(mid, 62, 9, 2, 44, 24, 4, 36, 50, 5, 38, 76, 2)
	})
	c.mark(func() {
		c.blob(black, 1, 64, 24, 80, 34, 86, 56, 78, 80, 64, 92, 50, 80, 42, 56, 48, 34)
		c.mirror(func() {
			c.poly(white, 1, 45, 48, 60, 57, 56, 62, 48, 59)
			c.limb(mid, 50, 66, .8, 54, 74, 1.4, 58, 82, .8)
		})
		c.poly(light, 1, 54, 70, 58, 74, 61, 71, 64, 75, 67, 71, 70, 74, 74, 70, 70, 80, 67, 77, 64, 82, 61, 77, 58, 80)
		c.limb(mid, 44, 98, 1, 50, 110, 1.6, 46, 120, .8)
		c.limb(mid, 82, 96, 1, 78, 108, 1.6, 84, 120, .8)
		c.limb(mid, 63, 100, 1, 66, 112, 1.6, 62, 122, .8)
	})
}

func skeleton(c *pen) {
	c.limb(light, 64, 88, 7, 64, 118, 7)
	c.mark(func() {
		for _, y := range []float64{99, 106, 113} {
			c.limb(black, 56, y, .9, 72, y, .9)
		}
	})
	c.mirror(func() {
		c.limb(light, 60, 112, 5, 38, 104, 5, 14, 112, 6)
		c.ball(light, 13, 116, 9, 9)
		c.limb(light, 60, 122, 4, 42, 118, 4, 30, 128, 4)
	})
	c.blob(light, 7, 42, 74, 86, 74, 84, 94, 74, 102, 54, 102, 44, 94) // the jaw
	c.blob(light, 22, 64, 8, 88, 16, 100, 40, 94, 64, 84, 72, 80, 84, 48, 84, 44, 72, 34, 64, 28, 40, 40, 16)
	c.mark(func() {
		c.mirror(func() {
			c.blob(black, 1, 38, 48, 48, 44, 59, 50, 58, 62, 46, 66, 38, 59)
			c.ball(white, 50, 56, 2.4, 2.4)
			c.blob(dark, 1, 34, 66, 40, 70, 44, 78, 38, 72)
		})
		c.poly(black, 1, 64, 62, 69, 74, 64, 72, 59, 74)
		c.poly(black, 1, 46, 81, 82, 81, 80, 91, 48, 91)
		for i := range 7 {
			x := 47.6 + float64(i)*4.8
			c.poly(white, 1, x, 80, x+3.8, 80, x+3.4, 85.4, x+.4, 85.4)
			c.poly(white, 1, x+.3, 86.6, x+3.5, 86.6, x+3.8, 92, x, 92)
		}
		c.limb(black, 76, 14, .8, 72, 24, 1.1, 78, 30, 1, 75, 38, .7)
	})
}

func spider(c *pen) {
	c.mirror(func() {
		c.limb(mid, 46, 74, 5, 22, 44, 4.5, 14, 14, 3, 20, 2, 1)
		c.limb(mid, 44, 80, 5, 14, 66, 4.5, 5, 40, 3, 6, 24, 1)
		c.limb(mid, 44, 86, 5, 14, 90, 4.5, 4, 112, 3, 6, 126, 1)
		c.limb(mid, 48, 92, 5, 28, 106, 4.5, 24, 122, 3, 28, 130, 1)
	})
	c.ball(dark, 64, 40, 34, 34)
	c.mark(func() {
		c.poly(white, 1, 54, 16, 74, 16, 64, 30)
		c.poly(white, 1, 64, 28, 76, 46, 52, 46)
		c.mirror(func() { c.limb(mid, 40, 26, 1, 46, 38, 1.8, 42, 52, 1) })
	})
	c.blob(mid, 16, 64, 52, 86, 58, 92, 80, 82, 98, 64, 104, 46, 98, 36, 80, 42, 58)
	c.mirror(func() {
		c.ball(white, 55, 76, 7.5, 7.5)
		c.ball(white, 42, 71, 4.6, 4.6)
		c.ball(white, 52, 62, 3.6, 3.6)
		c.ball(white, 43, 84, 3.2, 3.2)
		c.mark(func() {
			c.ball(black, 56, 77, 3.6, 3.6)
			c.ball(black, 43, 71.5, 2, 2)
			c.ball(white, 54, 74.5, 1.2, 1.2)
		})
		c.limb(dark, 54, 94, 6.5, 50, 106, 6)
		c.limb(light, 50, 108, 4, 52, 118, 3, 59, 126, 1)
	})
}

func treefolk(c *pen) {
	c.mirror(func() {
		c.limb(mid, 46, 40, 8, 26, 26, 5, 18, 6, 2)
		c.limb(mid, 30, 30, 4, 12, 30, 3, 3, 20, 1.2)
		c.limb(mid, 34, 110, 9, 14, 116, 7, 2, 128, 4)
	})
	c.blob(dark, 12, 64, 1, 84, 4, 104, 2, 114, 12, 126, 20, 122, 34, 108, 38, 94, 34, 80, 40, 64, 34, 48, 40, 34, 34, 20, 38, 6, 34, 2, 20, 14, 12, 24, 2, 44, 4)
	c.mark(func() { // leaves
		for i := range 9 {
			for j := range 3 {
				x, y := 12+float64(i)*12.4+float64(j%2)*6, 11+float64(j)*9+float64(i*7%5)
				if x < 118 {
					c.limb(mid, x-4, y+2, .8, x, y-2, 1.8, x+4, y+1, .8)
				}
			}
		}
		for _, p := range []P{{26, 10}, {48, 9}, {70, 7}, {14, 20}, {92, 8}} {
			c.limb(light, p[0]-3, p[1]+1, .7, p[0], p[1]-1, 1.5, p[0]+3, p[1]+1, .7)
		}
	})
	c.blob(mid, 16, 44, 24, 64, 28, 84, 24, 92, 50, 90, 80, 98, 112, 108, 134, 20, 134, 30, 112, 38, 80, 36, 50)
	c.mark(func() {
		for _, l := range [][]float64{{44, 34, 42, 52, 46, 60}, {52, 30, 53, 42, 50, 48}, {64, 30, 62, 42, 65, 50}, {76, 30, 75, 42, 79, 47}, {85, 34, 86, 48, 82, 58}, {42, 84, 44, 104, 36, 126}, {52, 112, 50, 120, 52, 130}, {86, 82, 85, 104, 92, 126}, {74, 112, 77, 120, 74, 130}, {64, 116, 62, 122, 64, 130}} {
			c.limb(black, l[0], l[1], .7, l[2], l[3], 1.3, l[4], l[5], .7)
		}
	})
	c.mirror(func() {
		c.limb(mid, 38, 50, 4, 50, 51, 6, 60, 58, 3.5)
		c.mark(func() {
			c.blob(black, 1, 40, 59, 50, 57, 59, 63, 54, 70, 44, 69)
			c.ball(white, 50, 63.5, 3.4, 3.4)
		})
	})
	c.limb(mid, 64, 56, 4, 63, 72, 6.5, 66, 80, 5)
	c.mark(func() {
		c.blob(black, 1, 44, 88, 56, 91, 64, 88, 74, 92, 84, 87, 78, 104, 66, 108, 52, 104)
		c.poly(mid, 1, 52, 89, 58, 91, 55, 98)
		c.poly(mid, 1, 70, 90, 76, 91, 74, 97)
	})
	for i := range 7 { // moss for a beard
		k := float64(i) - 3
		c.limb(dark+.1, 64+k*6, 106-k*k*.4, 4.5, 64+k*6.4, 122-k*k*1.6, 2)
	}
}

func vampire(c *pen) {
	c.mirror(func() { // a collar
		c.poly(dark, 6, 58, 118, 34, 96, 14, 52, 8, 78, 2, 134, 58, 134)
		c.poly(pale, 5, 56, 114, 38, 94, 20, 64, 22, 92, 40, 122)
	})
	c.limb(light, 64, 80, 11, 64, 112, 12)
	c.mirror(func() { c.blob(light, 5, 42, 56, 31, 42, 30, 62, 41, 72) })
	person(c, 24, 97, light)
	c.mark(func() {
		c.mirror(func() {
			c.poly(black, 1, 41, 56, 59, 62, 56, 67, 45, 65)
			c.poly(white, 1, 44, 59, 57, 63, 54, 65.5, 47, 64)
			c.ball(black, 51.5, 62.5, 1.9, 2.2)
			c.limb(black, 40, 51, 1, 48, 50, 2, 60, 57, 1.4)
			c.limb(mid, 43, 74, .8, 47, 81, 1.2, 52, 86, .7)
		})
		c.limb(dark, 66, 64, .7, 68, 74, 1, 63, 76, 1)
		c.blob(black, 1, 50, 82, 58, 82, 64, 84, 70, 82, 78, 82, 72, 90, 64, 91, 56, 90)
		c.mirror(func() { c.poly(white, 1, 54, 82.5, 59, 83, 57, 92) })
	})
	c.blob(dark, 7, 64, 14, 84, 20, 93, 42, 88, 62, 84, 42, 74, 36, 64, 52, 54, 36, 44, 42, 40, 62, 35, 42, 44, 20)
	c.mark(func() {
		c.mirror(func() {
			c.limb(mid, 58, 19, .8, 46, 26, 1.3, 40, 42, .8)
			c.limb(mid, 62, 24, .7, 54, 28, 1, 48, 35, .7)
		})
	})
	c.poly(light, 5, 64, 104, 73, 116, 64, 130, 55, 116)
}

func wizard(c *pen) {
	c.blob(mid, 12, 36, 100, 92, 100, 114, 112, 122, 134, 6, 134, 14, 112)
	person(c, 25, 88, pale)
	c.mark(func() {
		c.mirror(func() {
			c.poly(black, 1, 43, 60, 57, 61, 55, 66, 46, 66)
			c.poly(white, 1, 45, 61, 56, 62, 54, 65, 47, 65)
			c.ball(black, 51, 63, 1.9, 2)
		})
	})
	c.blob(light, 9, 38, 64, 46, 78, 64, 74, 82, 78, 90, 64, 94, 88, 84, 112, 68, 132, 60, 132, 44, 112, 34, 88)
	c.mark(func() {
		c.limb(black, 57, 83, .8, 64, 85, 1.4, 71, 83, .8)
		c.mirror(func() {
			c.limb(dark, 50, 88, .7, 52, 104, 1, 60, 122, .7)
			c.limb(dark, 43, 84, .7, 44, 96, 1, 50, 110, .7)
		})
		c.limb(dark, 64, 94, .7, 65, 108, 1, 63, 124, .7)
	})
	c.mirror(func() {
		c.limb(light, 62, 77, 4, 51, 80, 5, 42, 90, 1.5)
		c.limb(light, 40, 55, 2.5, 50, 54, 4, 59, 59, 2.5)
	})
	c.limb(pale, 64, 60, 4, 65, 73, 5.5)
	c.blob(dark, 10, 36, 48, 46, 26, 60, 10, 84, 2, 98, 12, 84, 14, 82, 28, 92, 48, 64, 54) // a hat
	c.limb(dark, 14, 52, 4, 40, 53, 6.5, 64, 56, 7, 88, 53, 6.5, 114, 50, 4)
	c.limb(light, 38, 46, 3.5, 64, 50, 4, 90, 46, 3.5)
	star := func(x, y, r float64) {
		c.mark(func() {
			c.poly(white, 1, x, y-r, x+r*.28, y-r*.28, x+r, y, x+r*.28, y+r*.28, x, y+r, x-r*.28, y+r*.28, x-r, y, x-r*.28, y-r*.28)
		})
	}
	star(64, 31, 8)
	star(78, 13, 4.5)
	star(20, 24, 6)
	star(110, 74, 6)
	star(24, 118, 5)
	star(104, 120, 5)
}

func wolf(c *pen) {
	for i := range 9 { // fur
		k := float64(i) - 4
		c.limb(dark, 64+k*6, 70, 12, 64+k*11, 100-k*k, 9, 64+k*13, 127-k*k*2, 2)
	}
	c.mirror(func() {
		c.poly(mid, 7, 34, 52, 28, 4, 58, 34)
		c.poly(dark, 5, 37, 42, 33, 16, 50, 34)
		c.poly(mid, 6, 40, 40, 24, 56, 30, 60, 18, 74, 28, 76, 22, 90, 34, 88, 34, 100, 56, 96)
	})
	c.blob(mid, 16, 64, 26, 84, 34, 94, 56, 86, 76, 74, 90, 54, 90, 42, 76, 34, 56, 44, 34)
	c.mirror(func() {
		c.poly(light, 5, 38, 66, 54, 72, 56, 92, 46, 88, 44, 80, 36, 78)
		c.mark(func() {
			c.poly(black, 1, 39, 52, 58, 61, 54, 66, 44, 62)
			c.poly(white, 1, 42, 55, 56, 62, 53, 64, 46, 61)
			c.ball(black, 51, 61, 1.8, 2)
		})
		c.limb(mid, 38, 47, 2.5, 50, 51, 4, 60, 58, 2.5)
	})
	c.blob(light, 9, 64, 46, 71, 62, 78, 80, 76, 96, 64, 104, 52, 96, 50, 80, 57, 62)
	c.mark(func() {
		c.blob(black, 1, 55, 76, 64, 73, 73, 76, 68, 84, 60, 84)
		c.limb(white, 59, 77, .9, 62, 76, 1)
		c.limb(black, 64, 82, 1, 64, 90, 1)
		c.blob(black, 1, 50, 89, 64, 91, 78, 89, 72, 100, 64, 103, 56, 100)
		c.mirror(func() {
			c.poly(white, 1, 52, 90, 57, 91, 55, 98)
			c.poly(white, 1, 58, 101, 62, 102, 60, 96)
		})
		c.limb(dark, 64, 30, 1.2, 64, 44, 2)
	})
}
