package desktop

import "math"

// scaled is w by h with its long side at most limit, which zero leaves as it is.
func scaled(w, h, limit int) (int, int) {
	long := max(w, h)
	if limit <= 0 || long <= limit {
		return w, h
	}
	k := float64(limit) / float64(long)
	return max(1, int(math.Round(float64(w)*k))), max(1, int(math.Round(float64(h)*k)))
}

// Resize scales a picture of 4-byte pixels (BGRA or RGBA), sw by sh with rows packed, to dw by
// dh: shrunk, each pixel is the average of those it covers, so text stays readable; grown, each
// is the nearest.
func Resize(src []byte, sw, sh, dw, dh int) []byte {
	dst := make([]byte, dw*dh*4)
	for y := range dh {
		y0 := y * sh / dh
		y1 := max((y+1)*sh/dh, y0+1)
		for x := range dw {
			x0 := x * sw / dw
			x1 := max((x+1)*sw/dw, x0+1)
			var b, g, r, n int
			for yy := y0; yy < y1; yy++ {
				row := src[(yy*sw+x0)*4 : (yy*sw+x1)*4]
				for i := 0; i < len(row); i += 4 {
					b, g, r, n = b+int(row[i]), g+int(row[i+1]), r+int(row[i+2]), n+1
				}
			}
			o := (y*dw + x) * 4
			dst[o], dst[o+1], dst[o+2], dst[o+3] = byte(b/n), byte(g/n), byte(r/n), 0xff
		}
	}
	return dst
}
