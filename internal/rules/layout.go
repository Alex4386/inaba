package rules

import (
	"encoding/json"
	"sort"
	"strings"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// PoppedOut reads the tabs of a thread's layout (Thread.layout, as the web writes it) that its driver
// is using in windows of their own. Only the layout's "popouts" and "pages" are read: the rest is the
// web's dockview layout, whose shape is that library's. A layout that cannot be read, or one from
// before tabs could pop out, has none.
func PoppedOut(layout string) []*inabav1.PoppedOutTab {
	var l struct {
		Popouts map[string]struct {
			Width  int32 `json:"width"`
			Height int32 `json:"height"`
		} `json:"popouts"`
		Pages map[string]string `json:"pages"`
	}
	if json.Unmarshal([]byte(layout), &l) != nil {
		return nil
	}
	out := make([]*inabav1.PoppedOutTab, 0, len(l.Popouts))
	for tab, size := range l.Popouts {
		surface, _, _ := strings.Cut(tab, "-")
		target := l.Pages[tab]
		// A terminal's tab is named by its shell's id.
		if surface == "shell" {
			target = tab
		}
		out = append(out, &inabav1.PoppedOutTab{Tab: tab, Surface: surface, Target: target, Width: size.Width, Height: size.Height})
	}
	// The same layout reads the same each time.
	sort.Slice(out, func(i, j int) bool { return out[i].Tab < out[j].Tab })
	return out
}
