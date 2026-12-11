package rules

import "math"

// A touch screen used as a trackpad over a remote desktop's picture: a finger moves the desktop's pointer by
// how far it goes, faster the faster it goes; a tap clicks where the pointer is, two fingers tapped right-click,
// two fingers dragged scroll, and a tap then a finger moved drags. Lengths are in points (iOS points, Android
// dp, CSS pixels), times in seconds. The web, which cannot link this, has a copy (web/src/lib/trackpad.ts)
// tested against testdata/trackpad.json, which these tests check.
const (
	// A finger that moves less than this is still tapping.
	TapSlop = 10.0
	// A tap is lifted sooner than this.
	TapTime = 0.3
	// A tap this soon after the last counts up (a double click), and a finger put down this soon and moved drags.
	TapAgain = 0.4
	// Points of a scroll, or of two fingers' travel, to a line of the desktop's wheel.
	ScrollStep = 20.0
	// The pointer goes as far as the finger up to SlowSpeed points a second, and gains a time more for each
	// GainSpeed faster, up to MaxGain times.
	SlowSpeed = 150.0
	GainSpeed = 400.0
	MaxGain   = 4.0
)

// A point, on the screen in points or on the display in its pixels.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// TouchEvent is what the screen felt: a finger down, the fingers moved, one up, or the touch cancelled; or
// a scroll, from a trackpad's or mouse's wheel or two fingers on the picture outside trackpad use.
type TouchEvent struct {
	// down, move, up, cancel or wheel.
	Kind string `json:"kind"`
	// Fingers on the screen after it.
	Fingers int `json:"fingers"`
	// Where the fingers are, between them; for wheel, how far it scrolled.
	X float64 `json:"x"`
	Y float64 `json:"y"`
	T float64 `json:"t"`
	// The display's pixels to a point of the picture, and the display's size.
	Scale  float64 `json:"scale"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// Where the desktop says its pointer is, when it says, for the first finger down.
	Cursor *Point `json:"cursor,omitempty"`
}

// PointerAct is what to send the desktop, in its pixels: move the pointer, click (count clicks of button),
// press or release the left button (down, up) for a drag, or scroll dx and dy lines.
type PointerAct struct {
	Act    string  `json:"act"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Button string  `json:"button,omitempty"`
	Count  int     `json:"count,omitempty"`
	DX     int     `json:"dx,omitempty"`
	DY     int     `json:"dy,omitempty"`
}

// Trackpad reads one picture's touches as a trackpad. The zero value is ready, its pointer at the display's corner.
type Trackpad struct {
	cursor   Point
	fingers  int
	most     int
	start    Point
	startT   float64
	last     Point
	lastT    float64
	moved    bool
	again    bool
	dragging bool
	taps     int
	tapT     float64
	rest     Point
}

// Gain is how many times farther the pointer goes than a finger that went dist points in dt seconds.
func Gain(dist, dt float64) float64 {
	if dt <= 0 {
		return 1
	}
	return math.Min(MaxGain, 1+math.Max(0, dist/dt-SlowSpeed)/GainSpeed)
}

// lines is the wheel's whole lines from a move, the rest kept for the next: a finger moved up scrolls down, as a
// touch screen's content follows the finger.
func (p *Trackpad) lines(dx, dy float64) (int, int) {
	p.rest.X -= dx / ScrollStep
	p.rest.Y -= dy / ScrollStep
	lx, ly := math.Trunc(p.rest.X), math.Trunc(p.rest.Y)
	p.rest.X -= lx
	p.rest.Y -= ly
	return int(lx), int(ly)
}

// restart measures the slop from where the fingers are now, as the point between them moved only because one
// came or went.
func (p *Trackpad) restart(e TouchEvent) {
	if !p.moved {
		p.start = Point{e.X, e.Y}
	}
}

func (p *Trackpad) at(act string) PointerAct {
	return PointerAct{Act: act, X: p.cursor.X, Y: p.cursor.Y}
}

// Feed takes what the screen felt and says what to send the desktop for it, if anything.
func (p *Trackpad) Feed(e TouchEvent) []PointerAct {
	switch e.Kind {
	case "wheel":
		dx, dy := p.lines(e.X, e.Y)
		if dx == 0 && dy == 0 {
			return nil
		}
		a := p.at("scroll")
		a.DX, a.DY = dx, dy
		return []PointerAct{a}
	case "down":
		if p.fingers == 0 {
			if e.Cursor != nil {
				p.cursor = *e.Cursor
			}
			p.start, p.startT, p.most, p.moved, p.rest = Point{e.X, e.Y}, e.T, 0, false, Point{}
			p.again = p.taps > 0 && e.T-p.tapT < TapAgain
		}
		p.fingers, p.last, p.lastT = e.Fingers, Point{e.X, e.Y}, e.T
		p.most = max(p.most, e.Fingers)
		p.restart(e)
		return nil
	case "move":
		if p.fingers == 0 {
			return nil
		}
		// The point between the fingers jumps when one comes or goes: start again from there.
		if e.Fingers != p.fingers {
			p.fingers, p.last, p.lastT = e.Fingers, Point{e.X, e.Y}, e.T
			p.most = max(p.most, e.Fingers)
			p.restart(e)
			return nil
		}
		dx, dy, dt := e.X-p.last.X, e.Y-p.last.Y, e.T-p.lastT
		p.last, p.lastT = Point{e.X, e.Y}, e.T
		if !p.moved {
			// Within the slop the finger is still tapping, and the pointer stays.
			if math.Sqrt((e.X-p.start.X)*(e.X-p.start.X)+(e.Y-p.start.Y)*(e.Y-p.start.Y)) < TapSlop {
				return nil
			}
			p.moved = true
		}
		if p.most >= 2 {
			lx, ly := p.lines(dx, dy)
			if lx == 0 && ly == 0 {
				return nil
			}
			a := p.at("scroll")
			a.DX, a.DY = lx, ly
			return []PointerAct{a}
		}
		var acts []PointerAct
		if p.again && !p.dragging {
			p.dragging = true
			acts = append(acts, p.at("down"))
		}
		g := Gain(math.Sqrt(dx*dx+dy*dy), dt) * e.Scale
		p.cursor = Point{math.Max(0, math.Min(e.Width, p.cursor.X+dx*g)), math.Max(0, math.Min(e.Height, p.cursor.Y+dy*g))}
		return append(acts, p.at("move"))
	case "up", "cancel":
		if p.fingers == 0 {
			return nil
		}
		p.fingers = e.Fingers
		if e.Kind == "cancel" {
			p.fingers = 0
		}
		if p.fingers > 0 {
			p.last, p.lastT = Point{e.X, e.Y}, e.T
			p.restart(e)
			return nil
		}
		if p.dragging {
			p.dragging, p.taps = false, 0
			return []PointerAct{p.at("up")}
		}
		if e.Kind == "cancel" || p.moved || e.T-p.startT >= TapTime {
			p.taps = 0
			return nil
		}
		a := p.at("click")
		if p.most >= 2 {
			p.taps = 0
			a.Button, a.Count = "right", 1
			return []PointerAct{a}
		}
		if p.again {
			p.taps = min(p.taps+1, 3)
		} else {
			p.taps = 1
		}
		p.tapT = e.T
		a.Button, a.Count = "left", p.taps
		return []PointerAct{a}
	}
	return nil
}
