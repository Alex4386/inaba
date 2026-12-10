package tray

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Alex4386/inaba/internal/desktophelper"
)

func TestWanted(t *testing.T) {
	for _, c := range []struct {
		session uint32
		log     string
		off     bool
		want    bool
	}{
		{1, `C:\Users\a\AppData\Local\inaba\inaba.log`, false, true},
		{1, `C:\inaba.log`, true, false},
		// In a terminal, the terminal is the host's window.
		{1, "", false, false},
		// Session 0 is services'.
		{0, `C:\inaba.log`, false, false},
	} {
		if got := Wanted(c.session, c.log, c.off); got != c.want {
			t.Errorf("Wanted(%d, %q, %v) = %v", c.session, c.log, c.off, got)
		}
	}
}

func TestTextsFor(t *testing.T) {
	for id, want := range map[uint16]string{0x0409: "Quit", 0x0412: "종료", 0x0411: "終了", 0x0000: "Quit", 0x0407: "Quit"} {
		if got := TextsFor(id).Quit; got != want {
			t.Errorf("TextsFor(%#x).Quit = %q, want %q", id, got, want)
		}
	}
	// Every language has every word.
	for lang, tx := range texts {
		v := reflect.ValueOf(tx)
		for i := range v.NumField() {
			if v.Field(i).String() == "" {
				t.Errorf("%s: %s is empty", lang, v.Type().Field(i).Name)
			}
		}
		if !strings.Contains(tx.AskRestart, "%s") || !strings.Contains(tx.AskUpdate, "%s") {
			t.Errorf("%s: a question leaves out the host's name", lang)
		}
		for _, f := range []string{tx.HelperUpdate, tx.AskUpdateHelper} {
			if strings.Count(f, "%s") != 2 {
				t.Errorf("%s: %q does not take both versions", lang, f)
			}
		}
		if strings.Count(tx.HelperFailed, "%s") != 1 {
			t.Errorf("%s: HelperFailed leaves out why", lang)
		}
	}
}

func TestTooltip(t *testing.T) {
	en := TextsFor(0x0409)
	if got := Tooltip("mini", Connected, en); got != "inaba — mini — connected" {
		t.Errorf("Tooltip = %q", got)
	}
	if got := Tooltip("mini", Disconnected, en); !strings.HasSuffix(got, en.Disconnected) {
		t.Errorf("Tooltip = %q", got)
	}
	// The notification area keeps 127 UTF-16 units, and half an emoji is not one.
	long := Tooltip(strings.Repeat("a", 116)+"😀😀", Connecting, en)
	if n := len(utf16.Encode([]rune(long))); n > 127 {
		t.Errorf("Tooltip is %d units long", n)
	}
	if strings.ContainsRune(long, '\uFFFD') {
		t.Errorf("Tooltip %q cut a pair in half", long)
	}
}

func TestPage(t *testing.T) {
	if got := Page("https://inaba.example.com/", "h 1"); got != "https://inaba.example.com/ui/hosts/h%201" {
		t.Errorf("Page = %q", got)
	}
	if got := Page("https://example.com/inaba", ""); got != "https://example.com/inaba/ui/" {
		t.Errorf("Page = %q", got)
	}
}

func TestIcon(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range []State{Connecting, Connected, Disconnected} {
		for _, light := range []bool{false, true} {
			ico := Icon(s, light)
			var head [3]uint16
			if err := binary.Read(bytes.NewReader(ico), binary.LittleEndian, &head); err != nil || head != [3]uint16{0, 1, uint16(len(iconSizes))} {
				t.Fatalf("header %v, %v", head, err)
			}
			// Each entry's image is where it says, and as long as a bitmap of its size with its mask.
			for i, n := range iconSizes {
				e := ico[6+16*i:]
				size, offset := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
				if int(e[0]) != n || int(size) != 40+4*n*n+(n+31)/32*4*n || int(offset+size) > len(ico) {
					t.Fatalf("entry %d: %d px, %d bytes at %d of %d", i, e[0], size, offset, len(ico))
				}
			}
			seen[string(ico)] = true
		}
	}
	// Straight alpha: a half-covered pixel of the faded mark keeps the ink's full colour.
	ico := Icon(Disconnected, false)
	px := ico[binary.LittleEndian.Uint32(ico[18:])+40:]
	for i := 0; i+3 < 4*16*16; i += 4 {
		if px[i+3] != 0 && [3]byte(px[i:i+3]) != [3]byte{0xeb, 0xf0, 0xf2} {
			t.Fatalf("pixel %d is %v, premultiplied", i/4, px[i:i+4])
		}
	}
	if len(seen) != 6 {
		t.Errorf("%d of 6 icons differ", len(seen))
	}
	// Filled ears cover more than outlined ones.
	if inMark(8, 10, false) || !inMark(8, 10, true) || !inMark(12, 17, false) || inMark(12, 23, false) {
		t.Error("the mark is not where the favicon draws it")
	}
}

func TestHelperMenu(t *testing.T) {
	en := TextsFor(0x0409)
	for _, c := range []struct {
		st                desktophelper.Status
		title, line       string
		install, upd, rem bool
	}{
		{desktophelper.Status{}, "", "", false, false, false},
		{desktophelper.Status{State: desktophelper.NotInstalled, Staged: "v1.2.3"}, en.Helper, en.HelperNotInstalled, true, false, false},
		{desktophelper.Status{State: desktophelper.Stopped, Version: "v1.2.3", Staged: "v1.2.3"}, en.Helper, en.HelperStopped + " (v1.2.3)", false, false, true},
		{desktophelper.Status{State: desktophelper.Running, Version: "v1.2.3", Staged: "v1.2.3"}, en.Helper, en.HelperRunning + " (v1.2.3)", false, false, true},
		{desktophelper.Status{State: desktophelper.Running, Version: "v1.2.2", Staged: "v1.2.3"}, en.HelperAttention, "Desktop helper: update available (v1.2.2 → v1.2.3)", false, true, true},
		{desktophelper.Status{State: desktophelper.OtherUser, Staged: "v1.2.3"}, en.Helper, en.HelperOther, false, false, false},
	} {
		title, line, offers := helperMenu(c.st, en)
		if title != c.title || line != c.line || offers != [3]bool{c.install, c.upd, c.rem} {
			t.Errorf("helperMenu(%+v) = %q, %q, %v", c.st, title, line, offers)
		}
	}
}

func TestOfferUpdate(t *testing.T) {
	st := desktophelper.Status{State: desktophelper.Running, Version: "v1.2.2", Staged: "v1.2.3"}
	if !offerUpdate(st, "") || !offerUpdate(st, "v1.2.1") {
		t.Error("a new helper is not offered")
	}
	// A No is kept for that version, and only that one.
	if offerUpdate(st, "v1.2.3") {
		t.Error("offered again after a No")
	}
	if offerUpdate(desktophelper.Status{State: desktophelper.NotInstalled, Staged: "v1.2.3"}, "") {
		t.Error("installing is offered unprompted")
	}
}

func TestHelperQuestion(t *testing.T) {
	en := TextsFor(0x0409)
	st := desktophelper.Status{State: desktophelper.Running, Version: "v1.2.2", Staged: "v1.2.3"}
	q := helperQuestion(desktophelper.Update, st, en, false, true)
	if !strings.Contains(q, "v1.2.2 to v1.2.3") || !strings.Contains(q, en.HelperIs) || !strings.Contains(q, en.Remembered) || strings.Contains(q, en.Afar) {
		t.Errorf("update question: %q", q)
	}
	if q := helperQuestion(desktophelper.Install, desktophelper.Status{State: desktophelper.NotInstalled}, en, true, false); !strings.HasPrefix(q, en.Afar) || !strings.Contains(q, en.HelperIs) {
		t.Errorf("install question from afar: %q", q)
	}
}
