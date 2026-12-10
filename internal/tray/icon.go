package tray

import (
	"bytes"
	"encoding/binary"
	"math"
)

// iconSizes are the sizes in the .ico; Windows picks the nearest for the screen's scale.
var iconSizes = []int{16, 20, 24, 32, 48, 64}

// Icon is inaba's mark, the web's rabbit ears (web/public/favicon.svg, drawn the same in the Mac app's
// Ears.swift), as an .ico: filled ears when connected, outlined while connecting, and faded when the
// link dropped. light is a light taskbar, which takes the mark in dark ink.
func Icon(s State, light bool) []byte {
	// The favicon's two inks.
	ink := [3]byte{0xf2, 0xf0, 0xeb}
	if light {
		ink = [3]byte{0x1d, 0x1c, 0x1a}
	}
	fade := 1.0
	if s == Disconnected {
		fade = 0.45
	}
	var images [][]byte
	for _, n := range iconSizes {
		images = append(images, dib(n, ink, fade, s == Connected))
	}
	var b bytes.Buffer
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	le([3]uint16{0, 1, uint16(len(images))})
	offset := 6 + 16*len(images)
	for i, img := range images {
		n := byte(iconSizes[i])
		b.Write([]byte{n, n, 0, 0})
		le([2]uint16{1, 32})
		le([2]uint32{uint32(len(img)), uint32(offset)})
		offset += len(img)
	}
	for _, img := range images {
		b.Write(img)
	}
	return b.Bytes()
}

// dib is one n×n image of the .ico: a 32-bit bitmap, bottom row first, and its all-clear mask.
func dib(n int, ink [3]byte, fade float64, filled bool) []byte {
	var b bytes.Buffer
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	// BITMAPINFOHEADER; its height counts the mask too.
	le(struct {
		Size, Width, Height  uint32
		Planes, BitCount     uint16
		Compression, ImgSize uint32
		XPels, YPels         int32
		ClrUsed, ClrImp      uint32
	}{Size: 40, Width: uint32(n), Height: uint32(2 * n), Planes: 1, BitCount: 32})
	const ss = 4 // samples a side
	for y := n - 1; y >= 0; y-- {
		for x := range n {
			hit := 0
			for sy := range ss {
				for sx := range ss {
					// The mark's own 24-unit box.
					px := (float64(x) + (float64(sx)+0.5)/ss) * 24 / float64(n)
					py := (float64(y) + (float64(sy)+0.5)/ss) * 24 / float64(n)
					if inMark(px, py, filled) {
						hit++
					}
				}
			}
			a := float64(hit) / ss / ss * fade
			// Straight alpha: an icon's 32-bit pixels are not premultiplied; Windows does that as it draws.
			b.Write([]byte{ink[2], ink[1], ink[0], byte(math.Round(255 * a))})
		}
	}
	b.Write(make([]byte, (n+31)/32*4*n))
	return b.Bytes()
}

// inMark is whether the point is on the mark, in its 24-unit box with y down.
func inMark(x, y float64, filled bool) bool {
	for _, ear := range [2][2]float64{{8, -10}, {16, 10}} {
		g, d := ellipse(x-ear[0], y-10, 2.8, 7.5, ear[1])
		if (filled && g <= 0) || (!filled && d <= 1) {
			return true
		}
	}
	// The head: the top half of an ellipse 14 wide and 9 high on y 21.5, with round ends.
	if y <= 21.5 {
		_, d := ellipse(x-12, y-21.5, 7, 4.5, 0)
		return d <= 1
	}
	return math.Hypot(x-5, y-21.5) <= 1 || math.Hypot(x-19, y-21.5) <= 1
}

// ellipse gives, for a point from an ellipse's centre, the ellipse's equation (negative inside) and
// about how far the point is from its line, the ellipse turned by deg degrees.
func ellipse(x, y, rx, ry, deg float64) (g, d float64) {
	sin, cos := math.Sincos(-deg * math.Pi / 180)
	x, y = x*cos-y*sin, x*sin+y*cos
	g = x*x/(rx*rx) + y*y/(ry*ry) - 1
	return g, math.Abs(g) / math.Hypot(2*x/(rx*rx), 2*y/(ry*ry))
}
