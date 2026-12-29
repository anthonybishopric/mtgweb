package server

import (
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"path"
	"regexp"
	"strings"
)

// A picture is a creature, one of the files in avatars, and three colors.
var goodAvatar = regexp.MustCompile(`^[a-z]{1,20}(-[0-9a-f]{6}){3}$`)

// randomAvatar is a picture for somebody new. It is empty if there are no creatures.
func (s *Server) randomAvatar() string {
	all, _ := fs.Glob(s.pages, "avatars/*.png") // the pattern is good
	if len(all) == 0 {
		return ""
	}
	creature := strings.TrimSuffix(path.Base(all[rand.IntN(len(all))]), ".png")
	return creature + "-" + strings.Join(harmony(), "-")
}

// harmony finds three colors that go together: a dark one and a light one, with
// hues not far from the main color or, for the light, sometimes opposite.
// web/js/avatar.js does the same.
func harmony() []string {
	between := func(a, b float64) float64 { return a + rand.Float64()*(b-a) }
	hue, turn := between(0, 360), between(25, 65)
	if rand.IntN(2) == 0 {
		turn = -turn
	}
	shine := hue + turn
	if rand.IntN(3) == 0 {
		shine = hue + 180
	}
	return []string{hsl(hue-turn/2, between(.35, .6), between(.11, .17)), hsl(hue, between(.45, .8), between(.42, .55)), hsl(shine, between(.6, .95), between(.78, .87))}
}

// hsl writes a color with a hue in degrees, a saturation and a lightness.
func hsl(h, s, l float64) (out string) {
	for _, n := range []float64{0, 8, 4} {
		k := math.Mod(n+h/30+24, 12)
		v := l - s*min(l, 1-l)*max(-1, min(k-3, 9-k, 1))
		out += fmt.Sprintf("%02x", int(math.Round(v*255)))
	}
	return
}
