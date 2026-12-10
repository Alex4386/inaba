//go:build linux

package desktop

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestKeysym(t *testing.T) {
	for r, want := range map[rune]uint32{'a': 0x61, 'é': 0xe9, '한': 0x0100d55c, '\n': 0xff0d} {
		if got := keysym(r); got != want {
			t.Fatalf("keysym(%q) = %#x, want %#x", r, got, want)
		}
	}
	if sym, err := keyOf("ArrowLeft"); err != nil || sym != 0xff51 {
		t.Fatalf("ArrowLeft is %#x (%v)", sym, err)
	}
	if _, err := keyOf("NoSuchKey"); err == nil {
		t.Fatal("a key no one has was taken")
	}
}

// recorder is a driver that writes down each step.
type recorder struct{ steps []string }

func (r *recorder) add(f string, a ...any) error {
	r.steps = append(r.steps, fmt.Sprintf(f, a...))
	return nil
}
func (r *recorder) move(d uint32, x, y float64) error { return r.add("move %d %g,%g", d, x, y) }
func (r *recorder) button(b inabav1.DesktopButton, down bool) error {
	return r.add("button %d %v", b, down)
}
func (r *recorder) wheel(dx, dy int) error { return r.add("wheel %d,%d", dx, dy) }
func (r *recorder) hold(mods []string) (func() error, error) {
	r.add("hold %v", mods)
	return func() error { return r.add("release") }, nil
}
func (r *recorder) tap(sym uint32, mods []string, a inabav1.DesktopKey_Action) error {
	return r.add("tap %#x %v %d", sym, mods, a)
}
func (r *recorder) text(syms []uint32) error { return r.add("text %x", syms) }
func (r *recorder) flush() error             { return nil }

// Each input is the same steps on every desktop that drives it.
func TestDrive(t *testing.T) {
	right := inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT
	for _, c := range []struct {
		in   *inabav1.DesktopInput
		want string
	}{
		{&inabav1.DesktopInput{DisplayId: 2, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 1, Y: 2}}}, "move 2 1,2"},
		{&inabav1.DesktopInput{DisplayId: 2, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 3, Y: 4, Button: right, Count: 2, Modifiers: []string{"ctrl"}}}},
			"move 2 3,4|hold [ctrl]|button 2 true|button 2 false|button 2 true|button 2 false|release"},
		{&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 3, Action: inabav1.DesktopKey_ACTION_DOWN}}}, "button 0 true"},
		{&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Scroll{Scroll: &inabav1.DesktopScroll{X: 5, Y: 6, Dx: -1.4, Dy: 2.6}}}, "move 0 5,6|wheel -1,3"},
		{&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: "Enter", Modifiers: []string{"shift"}}}}, "tap 0xff0d [shift] 0"},
		{&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "a\r\n한"}}}, "text [61 ff0d 100d55c]"},
	} {
		r := &recorder{}
		if err := drive(r, c.in); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(r.steps, "|"); got != c.want {
			t.Fatalf("%v: %s, want %s", c.in, got, c.want)
		}
	}
	r := &recorder{}
	if err := drive(r, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Drag{Drag: &inabav1.DesktopDrag{FromX: 0, ToX: 100}}}); err != nil {
		t.Fatal(err)
	}
	if r.steps[0] != "move 0 0,0" || r.steps[1] != "button 0 true" || r.steps[11] != "move 0 100,0" || r.steps[12] != "button 0 false" || len(r.steps) != 13 {
		t.Fatalf("drag: %v", r.steps)
	}
	if !slices.Contains(r.steps, "move 0 50,0") {
		t.Fatalf("drag has no step on the way: %v", r.steps)
	}
	if drive(r, &inabav1.DesktopInput{}) == nil {
		t.Fatal("no input was taken")
	}
}
