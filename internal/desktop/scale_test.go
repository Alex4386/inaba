package desktop

import (
	"bytes"
	"testing"
)

func TestScaled(t *testing.T) {
	for _, c := range [][5]int{{3840, 2160, 1568, 1568, 882}, {1920, 1080, 0, 1920, 1080}, {800, 600, 1920, 800, 600}} {
		if w, h := scaled(c[0], c[1], c[2]); w != c[3] || h != c[4] {
			t.Fatalf("scaled(%d, %d, %d) = %d, %d", c[0], c[1], c[2], w, h)
		}
	}
}

// Four pixels to one is their average.
func TestShrinkAverages(t *testing.T) {
	src := []byte{
		0, 0, 0, 0, 100, 40, 8, 0,
		200, 80, 16, 0, 100, 40, 8, 0,
	}
	if got := shrink(src, 2, 2, 1, 1); !bytes.Equal(got, []byte{100, 40, 8, 0xff}) {
		t.Fatalf("got %v", got)
	}
	// 3 to 2 keeps every row and column in some pixel.
	if got := shrink(make([]byte, 3*3*4), 3, 3, 2, 2); len(got) != 2*2*4 {
		t.Fatalf("got %d bytes", len(got))
	}
}
