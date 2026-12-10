package spa

import (
	"encoding/binary"
	"testing"
)

// A format as a producer answers it, its video format a choice with the chosen first.
func TestAFormatIsRead(t *testing.T) {
	pod := object(objectFormat, ParamFormat,
		prop{formatMediaType, id(mediaVideo)},
		prop{formatVideoFormat, choice(choiceEnum, typeID, 4, u32(nil, FormatRGBx), u32(nil, FormatRGBx), u32(nil, FormatBGRx))},
		prop{formatVideoSize, value(typeRectangle, u32(nil, 2560, 1440))},
	)
	f, err := ParseFormat(pod)
	if err != nil || f != (Format{Video: FormatRGBx, Width: 2560, Height: 1440}) {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := ParseFormat(pod[:20]); err == nil {
		t.Fatal("a pod cut short was read")
	}
	// What inaba offers reads back as a format too: its first choices.
	if f, err := ParseFormat(EnumFormat(800, 600)); err != nil || f.Video != FormatBGRx || f.Width != 800 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestThePointersMeta(t *testing.T) {
	le := binary.LittleEndian
	meta := make([]byte, 28+20+4)
	if c := ParseCursor(meta); c.Valid {
		t.Fatal("id 0 is nothing new")
	}
	le.PutUint32(meta, 3)
	le.PutUint32(meta[8:], 10)
	le.PutUint32(meta[12:], 20)
	if c := ParseCursor(meta); !c.Valid || c.X != 10 || c.Y != 20 || c.Image != nil || c.Hidden {
		t.Fatalf("a place with no bitmap: %+v", c)
	}
	le.PutUint32(meta[24:], 28)
	le.PutUint32(meta[28:], FormatRGBA)
	le.PutUint32(meta[32:], 1)
	le.PutUint32(meta[36:], 1)
	le.PutUint32(meta[40:], 4)
	if c := ParseCursor(meta); !c.Hidden {
		t.Fatalf("a bitmap with no pixels hides the pointer: %+v", c)
	}
	le.PutUint32(meta[44:], 20)
	copy(meta[48:], []byte{1, 2, 3, 4})
	if c := ParseCursor(meta); string(c.Image) != "\x03\x02\x01\x04" || c.ImageW != 1 {
		t.Fatalf("RGBA comes as BGRA: %+v", c)
	}
	// A bitmap past the meta's end is not read.
	le.PutUint32(meta[36:], 9)
	if c := ParseCursor(meta); c.Image != nil {
		t.Fatal("read past the end")
	}
}
