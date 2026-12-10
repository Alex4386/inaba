package desktop

import (
	"bytes"
	"image"
	"image/png"
	"strings"
)

// CursorKeywords are the CSS cursor keywords a pointer's shape is sent as (DesktopCursor.css, and a browser page's
// PageFrame.cursor), which every viewer knows how to show.
var CursorKeywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`default none context-menu help pointer progress wait cell crosshair text vertical-text
		alias copy move no-drop not-allowed grab grabbing all-scroll col-resize row-resize n-resize e-resize s-resize
		w-resize ne-resize nw-resize se-resize sw-resize ew-resize ns-resize nesw-resize nwse-resize zoom-in zoom-out`) {
		CursorKeywords[k] = true
	}
}

// cursorPNG is a pointer's image, w by h pixels of straight-alpha RGBA, as PNG; nil when it cannot be made.
func cursorPNG(w, h int, rgba []byte) []byte {
	if w <= 0 || h <= 0 || len(rgba) < w*h*4 {
		return nil
	}
	var out bytes.Buffer
	if png.Encode(&out, &image.NRGBA{Pix: rgba[:w*h*4], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}) != nil {
		return nil
	}
	return out.Bytes()
}
