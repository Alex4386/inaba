// Package spa is the little of PipeWire's SPA a screen's video stream needs: the POD values a stream is offered and
// told its format in, and the pointer's metadata. libpipewire's headers build these with inline functions, which a
// program that loads libpipewire at run time (inaba-desktop-helper, through purego) cannot call, so they are written
// here in plain Go, and tested anywhere.
package spa

import (
	"encoding/binary"
	"errors"
)

// SPA's numbers, from spa/utils/type.h, spa/param/*.h and spa/buffer/*.h: an ABI, so they do not change.
const (
	typeID        = 3
	typeInt       = 4
	typeRectangle = 10
	typeFraction  = 11
	typeObject    = 15
	typeChoice    = 19

	objectFormat  = 0x40003
	objectBuffers = 0x40004
	objectMeta    = 0x40005

	paramEnumFormat = 3
	// ParamFormat is the id of the param a stream is told its format in.
	ParamFormat  = 4
	paramBuffers = 5
	paramMeta    = 6

	formatMediaType    = 1
	formatMediaSubtype = 2
	formatVideoFormat  = 0x20001
	formatVideoSize    = 0x20003
	formatFramerate    = 0x20004

	mediaVideo = 2
	subtypeRaw = 1

	buffersDataType = 6
	metaType        = 1
	metaSize        = 2

	metaHeader = 1
	metaCursor = 5

	dataMemPtr = 1
	dataMemFd  = 2

	choiceRange = 1
	choiceEnum  = 3
	choiceFlags = 4
)

// The video formats inaba takes (spa_video_format): four bytes a pixel, in each order a screen comes in.
const (
	FormatRGBx = 7
	FormatBGRx = 8
	FormatxRGB = 9
	FormatxBGR = 10
	FormatRGBA = 11
	FormatBGRA = 12
	FormatARGB = 13
	FormatABGR = 14
)

// Formats are those offered, BGR first: what inaba sends on, so no bytes are swapped.
var Formats = []uint32{FormatBGRx, FormatBGRA, FormatRGBx, FormatRGBA, FormatxRGB, FormatARGB, FormatxBGR, FormatABGR}

// Pod is a SPA POD: each value its size and type, then its body padded to eight bytes.
type Pod []byte

func u32(b []byte, v ...uint32) []byte {
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, x)
	}
	return b
}

func value(typ uint32, body []byte) []byte {
	b := u32(nil, uint32(len(body)), typ)
	b = append(b, body...)
	for len(b)%8 != 0 {
		b = append(b, 0)
	}
	return b
}

// choice is a Choice of kind over values of typ, each of size bytes.
func choice(kind, typ uint32, size int, values ...[]byte) []byte {
	body := u32(nil, kind, 0, uint32(size), typ)
	for _, v := range values {
		body = append(body, v...)
	}
	return value(typeChoice, body)
}

// object is an Object of typ and id, with its properties, each a key and its value.
func object(typ, id uint32, props ...prop) Pod {
	body := u32(nil, typ, id)
	for _, p := range props {
		body = u32(body, p.key, 0)
		body = append(body, p.value...)
	}
	return value(typeObject, body)
}

type prop struct {
	key   uint32
	value []byte
}

func id(v uint32) []byte      { return value(typeID, u32(nil, v)) }
func integer(v uint32) []byte { return value(typeInt, u32(nil, v)) }

// EnumFormat is what the stream takes: raw video in Formats, with no modifier, so the producer sends memory inaba maps
// (SHM or a memfd) and never a DMA-BUF, which would need a GPU to read. width and height, when set, are the one size
// asked for, which a virtual monitor is made at; else any size.
func EnumFormat(width, height int) Pod {
	formats := make([][]byte, 0, len(Formats)+1)
	formats = append(formats, u32(nil, Formats[0]))
	for _, f := range Formats {
		formats = append(formats, u32(nil, f))
	}
	size := choice(choiceRange, typeRectangle, 8, u32(nil, 1920, 1080), u32(nil, 1, 1), u32(nil, 8192, 8192))
	if width > 0 && height > 0 {
		size = value(typeRectangle, u32(nil, uint32(width), uint32(height)))
	}
	return object(objectFormat, paramEnumFormat,
		prop{formatMediaType, id(mediaVideo)},
		prop{formatMediaSubtype, id(subtypeRaw)},
		prop{formatVideoFormat, choice(choiceEnum, typeID, 4, formats...)},
		prop{formatVideoSize, size},
		prop{formatFramerate, choice(choiceRange, typeFraction, 8, u32(nil, 30, 1), u32(nil, 0, 1), u32(nil, 360, 1))},
	)
}

// cursorMetaSize is SPA_META_Cursor's size with a w by h bitmap: spa_meta_cursor, spa_meta_bitmap, and the pixels.
func cursorMetaSize(w, h uint32) uint32 { return 28 + 20 + w*h*4 }

// Params are what is asked of the stream's buffers once a format is chosen: memory inaba maps, a header, and with
// cursor, the pointer in SPA_META_Cursor rather than drawn in, up to 1024 by 1024 (GNOME offers room for 384 by 384:
// a range that does not take it gets no pointer at all).
func Params(cursor bool) []Pod {
	out := []Pod{
		object(objectBuffers, paramBuffers, prop{buffersDataType, choice(choiceFlags, typeInt, 4, u32(nil, 1<<dataMemPtr|1<<dataMemFd))}),
		object(objectMeta, paramMeta, prop{metaType, id(metaHeader)}, prop{metaSize, integer(32)}),
	}
	if cursor {
		out = append(out, object(objectMeta, paramMeta, prop{metaType, id(metaCursor)},
			prop{metaSize, choice(choiceRange, typeInt, 4, u32(nil, cursorMetaSize(64, 64)), u32(nil, cursorMetaSize(1, 1)), u32(nil, cursorMetaSize(1024, 1024)))}))
	}
	return out
}

// Format is the format the producer chose: its spa_video_format and size.
type Format struct {
	Video         uint32
	Width, Height int
}

var errPod = errors.New("a SPA POD cut short")

// ParseFormat reads a Format param.
func ParseFormat(b []byte) (Format, error) {
	var f Format
	if len(b) < 16 || binary.LittleEndian.Uint32(b[4:]) != typeObject {
		return f, errPod
	}
	size := int(binary.LittleEndian.Uint32(b))
	if 8+size > len(b) || size < 8 {
		return f, errPod
	}
	body := b[16 : 8+size]
	for len(body) >= 16 {
		key := binary.LittleEndian.Uint32(body)
		vsize := int(binary.LittleEndian.Uint32(body[8:]))
		vtype := binary.LittleEndian.Uint32(body[12:])
		end := 16 + vsize
		if end > len(body) {
			return f, errPod
		}
		v := body[16:end]
		// A choice's first value is the one chosen.
		if vtype == typeChoice && len(v) >= 16 {
			vtype, v = binary.LittleEndian.Uint32(v[12:]), v[16:]
		}
		switch {
		case key == formatVideoFormat && vtype == typeID && len(v) >= 4:
			f.Video = binary.LittleEndian.Uint32(v)
		case key == formatVideoSize && vtype == typeRectangle && len(v) >= 8:
			f.Width, f.Height = int(binary.LittleEndian.Uint32(v)), int(binary.LittleEndian.Uint32(v[4:]))
		}
		body = body[min(len(body), (end+7)&^7):]
	}
	if f.Video == 0 || f.Width <= 0 || f.Height <= 0 {
		return f, errors.New("the stream's format has no video format or size")
	}
	return f, nil
}

// Cursor is SPA_META_Cursor: the pointer, in the buffer's pixels. Image is set only when the meta brings a new one, as
// BGRA, ImageW by ImageH, its alpha premultiplied as GNOME's and KDE's are.
type Cursor struct {
	// Valid is false for a meta that says nothing new of the pointer (id 0).
	Valid          bool
	X, Y           int
	HotX, HotY     int
	Image          []byte
	ImageW, ImageH int
	// Hidden is a new bitmap with no pixels: the pointer is not shown.
	Hidden bool
}

// ParseCursor reads SPA_META_Cursor's bytes: spa_meta_cursor, and at its bitmap_offset a spa_meta_bitmap with the
// pixels at that one's offset. The image comes as BGRA, its bytes put in that order whatever the bitmap's format.
func ParseCursor(b []byte) Cursor {
	var c Cursor
	if len(b) < 28 {
		return c
	}
	le := binary.LittleEndian
	if le.Uint32(b) == 0 {
		return c
	}
	c.Valid = true
	c.X, c.Y = int(int32(le.Uint32(b[8:]))), int(int32(le.Uint32(b[12:])))
	c.HotX, c.HotY = int(int32(le.Uint32(b[16:]))), int(int32(le.Uint32(b[20:])))
	off := int(le.Uint32(b[24:]))
	if off < 28 || off+20 > len(b) {
		return c
	}
	bm := b[off:]
	format, w, h := le.Uint32(bm), int(le.Uint32(bm[4:])), int(le.Uint32(bm[8:]))
	stride, poff := int(int32(le.Uint32(bm[12:]))), int(le.Uint32(bm[16:]))
	if format == 0 {
		return c
	}
	if poff == 0 || w <= 0 || h <= 0 {
		c.Hidden = true
		return c
	}
	if stride < w*4 || poff < 20 || off+poff+stride*(h-1)+w*4 > len(b) {
		return c
	}
	px := b[off+poff:]
	c.Image, c.ImageW, c.ImageH = make([]byte, w*h*4), w, h
	for y := range h {
		ToBGRA(c.Image[y*w*4:(y+1)*w*4], px[y*stride:y*stride+w*4], format)
	}
	return c
}

// ToRGBA puts a row of pixels in format into dst as RGBA; a format with no alpha gets it opaque.
func ToRGBA(dst, src []byte, format uint32) {
	for i := 0; i+3 < len(src) && i+3 < len(dst); i += 4 {
		p := src[i : i+4 : i+4]
		var r, g, b, a byte
		switch format {
		case FormatRGBA, FormatRGBx:
			r, g, b, a = p[0], p[1], p[2], p[3]
		case FormatBGRA, FormatBGRx:
			r, g, b, a = p[2], p[1], p[0], p[3]
		case FormatARGB, FormatxRGB:
			r, g, b, a = p[1], p[2], p[3], p[0]
		case FormatABGR, FormatxBGR:
			r, g, b, a = p[3], p[2], p[1], p[0]
		}
		switch format {
		case FormatRGBx, FormatBGRx, FormatxRGB, FormatxBGR:
			a = 0xff
		}
		dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, a
	}
}

// ToBGRA puts a row of pixels in format into dst as BGRA, the order frames are sent in.
func ToBGRA(dst, src []byte, format uint32) {
	if format == FormatBGRA || format == FormatBGRx {
		copy(dst, src)
		return
	}
	ToRGBA(dst, src, format)
	for i := 0; i+3 < len(dst); i += 4 {
		dst[i], dst[i+2] = dst[i+2], dst[i]
	}
}

// Stream is a screen's PipeWire stream to take video from.
type Stream struct {
	// Fd is the PipeWire remote to reach it on, which the portal opened for it (OpenPipeWireRemote); -1 is the user's
	// own PipeWire, where GNOME's own screen cast puts its streams. It is the caller's, and stays open.
	Fd int
	// Node is the stream's node, as the portal names it; 0 for none.
	Node uint32
	// Target, when set, is the node's name or serial to link to (PipeWire's target.object), for a stream not named by
	// the portal.
	Target string
	// Width and Height, when set, are the one size asked for, which a virtual monitor is made at.
	Width, Height int
	// Cursor asks for the pointer in SPA_META_Cursor rather than drawn into the picture.
	Cursor bool
}

// Buffer is one buffer of a stream: a picture, or only the pointer's metadata, the memory good only during the call it
// comes in.
type Buffer struct {
	Format        uint32
	Width, Height int
	Stride        int
	// Data is nil for a buffer that brings only the pointer.
	Data []byte
	// Cursor is SPA_META_Cursor's bytes, nil when there is none.
	Cursor []byte
}
