// Avatars draws the creatures that people choose their picture from.
//
//	go run ./cmd/avatars          # writes web/avatars
//
// Each is a PNG of 128 pixels with four palette entries: nothing, and a dark, a
// middle and a light color, which the page replaces with those that people choose.
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
)

func main() {
	palette := color.Palette{color.NRGBA{}, color.NRGBA{40, 24, 60, 255}, color.NRGBA{140, 100, 180, 255}, color.NRGBA{240, 220, 250, 255}}
	for _, x := range creatures {
		c := &pen{edge: 1.5}
		x.draw(c)
		m := image.NewPaletted(image.Rect(0, 0, size, size), palette)
		for y, row := range c.pixels() {
			copy(m.Pix[y*m.Stride:], row[:])
		}
		f, err := os.Create(filepath.Join("web/avatars", x.id+".png"))
		if err == nil {
			err = png.Encode(f, m)
		}
		if err == nil {
			err = f.Close()
		}
		if err != nil {
			log.Fatal(err)
		}
	}
}
