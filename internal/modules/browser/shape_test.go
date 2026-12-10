package browser

import (
	"os"
	"testing"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// A computed cursor is the keyword Chrome shows: auto as text over text or a field and default elsewhere, an image's
// fallback keyword, a prefixed keyword unprefixed, and anything unknown as default.
func TestShape(t *testing.T) {
	for _, c := range []struct {
		cursor         string
		editable, text bool
		want           string
	}{
		{"auto", false, false, "default"},
		{"auto", true, false, "text"},
		{"auto", false, true, "text"},
		{"pointer", false, true, "pointer"},
		{`url("https://example.com/a,b.png") 4 4, url(x.cur), grab`, false, false, "grab"},
		{"-webkit-grabbing", false, false, "grabbing"},
		{"NS-RESIZE", false, false, "ns-resize"},
		{"none", false, false, "none"},
		{"url(x.png)", false, false, "default"},
		{"javascript:alert(1)", false, false, "default"},
	} {
		if got := shape(c.cursor, c.editable, c.text); got != c.want {
			t.Fatalf("shape(%q, %v, %v) = %q, want %q", c.cursor, c.editable, c.text, got, c.want)
		}
	}
}

// On a page, the shape is found as Chrome shows it: over a link, text, a field, a styled box, under a box that lets
// the pointer through, inside an open shadow root, inside an iframe of the page's own, and over a button's label.
func TestShapeAtOnAPage(t *testing.T) {
	bin, ok := launcher.LookPath()
	if !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	if b := os.Getenv("INABA_BROWSER"); b != "" {
		bin = b
	}
	u, err := launcher.New().Bin(bin).Headless(true).Launch()
	if err != nil {
		t.Skip("Chrome would not start:", err)
	}
	b := rod.New().ControlURL(u)
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	p, err := b.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetDocumentContent(`<style>body{margin:0;font:20px sans-serif} div{position:absolute;left:0;width:200px;height:40px}</style>
<div style="top:0"><a href="#">a link here</a></div>
<div style="top:50px">some text here</div>
<div style="top:100px"><input style="width:190px"></div>
<div style="top:150px;cursor:move"></div>
<div style="top:200px;cursor:wait"></div><div style="top:200px;cursor:help;pointer-events:none"></div>
<div style="top:250px" id="host"></div>
<iframe style="position:absolute;top:300px;left:0;width:200px;height:60px;border:0" srcdoc="<body style='margin:0;cursor:crosshair'>x"></iframe>
<div style="top:400px"></div>
<div style="top:450px"><button style="font:20px sans-serif;width:190px;height:36px;cursor:auto">a button</button></div>
<script>document.getElementById("host").attachShadow({mode: "open"}).innerHTML = "<span style='cursor:zoom-in'>zoom</span>"</script>`); err != nil {
		t.Fatal(err)
	}
	if err := p.WaitLoad(); err != nil {
		t.Fatal(err)
	}
	// The iframe's document loads on its own.
	_, _ = p.Eval(`() => new Promise(r => { const f = document.querySelector("iframe"); f.contentDocument.readyState === "complete" ? r() : f.onload = r })`)
	for _, c := range []struct {
		x, y float64
		want string
	}{
		{10, 10, "pointer"}, {10, 60, "text"}, {190, 60, "default"}, {20, 120, "text"}, {20, 170, "move"},
		{20, 220, "wait"}, {10, 260, "zoom-in"}, {5, 310, "crosshair"}, {20, 420, "default"},
		{60, 468, "default"},
	} {
		if got := shapeAt(p, c.x, c.y); got != c.want {
			t.Errorf("shape at %v,%v = %q, want %q", c.x, c.y, got, c.want)
		}
	}
}

// The focused element takes typed text when it is a text field, a textarea or contenteditable, also inside an open
// shadow root or an iframe of the page's own; not a checkbox, a button, a read-only or disabled field, or nothing.
func TestEditingOnAPage(t *testing.T) {
	bin, ok := launcher.LookPath()
	if !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	if b := os.Getenv("INABA_BROWSER"); b != "" {
		bin = b
	}
	u, err := launcher.New().Bin(bin).Headless(true).Launch()
	if err != nil {
		t.Skip("Chrome would not start:", err)
	}
	b := rod.New().ControlURL(u)
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	p, err := b.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetDocumentContent(`<input id="text"><input id="search" type="search"><textarea id="area"></textarea>
<div id="rich" contenteditable>x</div><input id="box" type="checkbox"><button id="button">b</button>
<input id="ro" readonly><input id="off" disabled><div id="host"></div><form><input id="formed"></form>
<iframe srcdoc="<input id='inner'>"></iframe>
<script>document.getElementById("host").attachShadow({mode: "open"}).innerHTML = "<input id='shadowed'>"</script>`); err != nil {
		t.Fatal(err)
	}
	if err := p.WaitLoad(); err != nil {
		t.Fatal(err)
	}
	_, _ = p.Eval(`() => new Promise(r => { const f = document.querySelector("iframe"); f.contentDocument.readyState === "complete" ? r() : f.onload = r })`)
	for _, c := range []struct {
		focus string
		want  bool
	}{
		{`document.getElementById("text").focus()`, true},
		{`document.getElementById("search").focus()`, true},
		{`document.getElementById("area").focus()`, true},
		{`document.getElementById("rich").focus()`, true},
		{`document.getElementById("host").shadowRoot.getElementById("shadowed").focus()`, true},
		{`document.querySelector("iframe").contentDocument.getElementById("inner").focus()`, true},
		{`document.getElementById("box").focus()`, false},
		{`document.getElementById("button").focus()`, false},
		{`document.getElementById("ro").focus()`, false},
		{`document.getElementById("off").focus()`, false},
		{`document.activeElement.blur()`, false},
	} {
		if _, err := p.Eval(`() => { ` + c.focus + ` }`); err != nil {
			t.Fatal(err)
		}
		if got, ok := editingIn(p, false); !ok || got != c.want {
			t.Errorf("after %s editing = %v (%v), want %v", c.focus, got, ok, c.want)
		}
	}
	// After Enter, a form's one-line field has sent the form, and the keyboard goes; a textarea, or a field of no
	// form, still takes text.
	for _, c := range []struct {
		focus string
		want  bool
	}{
		{`document.getElementById("formed").focus()`, false},
		{`document.getElementById("text").focus()`, true},
		{`document.getElementById("area").focus()`, true},
	} {
		if _, err := p.Eval(`() => { ` + c.focus + ` }`); err != nil {
			t.Fatal(err)
		}
		if got, ok := editingIn(p, true); !ok || got != c.want {
			t.Errorf("after Enter in %s editing = %v (%v), want %v", c.focus, got, ok, c.want)
		}
	}
}
