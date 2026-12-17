//go:build ignore

// Generates the tray icons from the panel's page glyph:
// go run icongen.go (from this folder; go generate does it).
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const size, samples = 64, 4

type seg struct{ x1, y1, x2, y2 float64 }

// The glyph in a 24-unit box, as in panel.html.
var lines = []seg{{8, 8, 16, 8}, {8, 12, 14, 12}, {11, 18, 13, 18}}

func segment(px, py float64, s seg) float64 {
	dx, dy := s.x2-s.x1, s.y2-s.y1
	t := math.Max(0, math.Min(1, ((px-s.x1)*dx+(py-s.y1)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(px-s.x1-t*dx, py-s.y1-t*dy)
}

// roundRect is the signed distance to a rectangle with rounded corners.
func roundRect(px, py, x, y, w, h, r float64) float64 {
	cx, cy := x+w/2, y+h/2
	qx, qy := math.Abs(px-cx)-w/2+r, math.Abs(py-cy)-h/2+r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

// render draws one icon; paint returns the color at a point in glyph units.
func render(paint func(x, y float64) color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			var r, g, b, a float64
			for sy := range samples {
				for sx := range samples {
					u := (float64(x) + (float64(sx)+.5)/samples) * 24 / size
					v := (float64(y) + (float64(sy)+.5)/samples) * 24 / size
					c := paint(u, v)
					alpha := float64(c.A) / 255
					r, g, b, a = r+float64(c.R)*alpha, g+float64(c.G)*alpha, b+float64(c.B)*alpha, a+alpha
				}
			}
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(255 * a / samples / samples)})
			}
		}
	}
	return img
}

func onLine(u, v, width float64) bool {
	for _, s := range lines {
		if segment(u, v, s) <= width/2 {
			return true
		}
	}
	return false
}

func main() {
	ink := color.NRGBA{0x17, 0x17, 0x17, 255}
	// macOS template: the outline glyph in black; the system tints it.
	template := render(func(u, v float64) color.NRGBA {
		if math.Abs(roundRect(u, v, 4, 2, 16, 20, 3)) <= 1 || onLine(u, v, 2) {
			return color.NRGBA{0, 0, 0, 255}
		}
		return color.NRGBA{}
	})
	// Windows and Linux: a filled page in the site's orange, readable on
	// light and dark taskbars.
	colored := render(func(u, v float64) color.NRGBA {
		switch d := roundRect(u, v, 3.5, 1.5, 17, 21, 3.5); {
		case onLine(u, v, 2) && d < 0:
			return ink
		case d <= 0:
			return color.NRGBA{0xff, 0xb3, 0x2f, 255}
		case d <= .9:
			return ink
		}
		return color.NRGBA{}
	})
	write("template.png", encode(template))
	data := encode(colored)
	write("icon.png", data)
	// An ICO that holds the PNG, which Windows reads since Vista.
	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, []uint16{0, 1, 1})
	ico.Write([]byte{size, size, 0, 0})
	binary.Write(&ico, binary.LittleEndian, []uint16{1, 32})
	binary.Write(&ico, binary.LittleEndian, []uint32{uint32(len(data)), 22})
	ico.Write(data)
	write("icon.ico", ico.Bytes())
}

func encode(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func write(name string, data []byte) {
	if err := os.WriteFile(name, data, 0644); err != nil {
		panic(err)
	}
}
