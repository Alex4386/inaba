package rules

import "testing"

func TestPoppedOut(t *testing.T) {
	got := PoppedOut(`{"dock":{},"pages":{"browser-2":"page-7","devices-1":"emu"},"popouts":{"shell-1":{"width":800,"height":600},"browser-2":{"width":1024,"height":700},"files-1":{"width":0,"height":0}},"driver":"c1"}`)
	if len(got) != 3 {
		t.Fatalf("got %d tabs, want 3: %v", len(got), got)
	}
	want := []struct {
		tab, surface, target string
		w, h                 int32
	}{
		{"browser-2", "browser", "page-7", 1024, 700},
		{"files-1", "files", "", 0, 0},
		{"shell-1", "shell", "shell-1", 800, 600},
	}
	for i, w := range want {
		g := got[i]
		if g.Tab != w.tab || g.Surface != w.surface || g.Target != w.target || g.Width != w.w || g.Height != w.h {
			t.Errorf("tab %d = %v, want %+v", i, g, w)
		}
	}
	// A layout from before tabs popped out, and ones that cannot be read, have none.
	for _, layout := range []string{`{"right":{"open":true,"tabs":["shell-1"]},"bottom":{"open":false,"tabs":[]},"pages":{}}`, "", "garbage", `{"popouts":[1,2]}`, `[]`} {
		if got := PoppedOut(layout); len(got) != 0 {
			t.Errorf("PoppedOut(%q) = %v, want none", layout, got)
		}
	}
}
