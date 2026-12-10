package browser

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	desk "github.com/Alex4386/inaba/internal/desktop"
)

// shapeEvery is how often, at most, the pointer's shape is looked for on a watched page.
const shapeEvery = 100 * time.Millisecond

// shapeJS finds, at a point of the viewport, the facts the pointer's shape is made of: the computed cursor of the
// element there (through open shadow roots, and into iframes of the page's own origin), whether it is a field that
// takes text, and whether the point is over selectable text. elementFromPoint and caretRangeFromPoint hit-test as
// the pointer does, skipping what has pointer-events: none.
// shortcut: an iframe of another origin (out of the page's process) is not looked into, and shows its frame's own
// cursor, auto as default; a session attached to its target is the way, once that matters.
const shapeJS = `((x, y) => {
	let doc = document, el = null;
	for (let depth = 0; depth < 8; depth++) {
		let e = doc.elementFromPoint(x, y);
		while (e && e.shadowRoot) {
			const inner = e.shadowRoot.elementFromPoint(x, y);
			if (!inner || inner === e) break;
			e = inner;
		}
		if (!e) break;
		el = e;
		let inner = null;
		try { inner = (e.tagName === "IFRAME" || e.tagName === "FRAME") && e.contentDocument; } catch {}
		if (!inner) break;
		const b = e.getBoundingClientRect(), s = getComputedStyle(e);
		x -= b.left + e.clientLeft + parseFloat(s.paddingLeft);
		y -= b.top + e.clientTop + parseFloat(s.paddingTop);
		doc = inner;
	}
	if (!el) return null;
	const style = el.ownerDocument.defaultView.getComputedStyle(el);
	const editable = ` + editableJS + `;
	let text = false;
	// As Chrome, no selection starts in a form control's label: a button's, a select's (UA styles give them default,
	// this is for a page that sets auto).
	const control = el.closest("button, select, option, optgroup, input");
	const at = !control && doc.caretRangeFromPoint && doc.caretRangeFromPoint(x, y);
	const node = at && at.startContainer;
	if (node && node.nodeType === 3 && node.parentElement && getComputedStyle(node.parentElement).userSelect !== "none") {
		for (const k of [at.startOffset - 1, at.startOffset]) {
			if (k < 0 || k >= node.length) continue;
			const r = doc.createRange();
			r.setStart(node, k);
			r.setEnd(node, k + 1);
			for (const b of r.getClientRects()) if (x >= b.left && x <= b.right && y >= b.top && y <= b.bottom) text = true;
		}
	}
	return {cursor: style.cursor, editable, text};
})(%v, %v)`

// editableJS is whether an element takes typed text: the rule shapeJS's I-beam and focusJS share.
const editableJS = `el.isContentEditable || el.tagName === "TEXTAREA" ||
		(el.tagName === "INPUT" && !/^(button|submit|reset|checkbox|radio|range|color|file|image|hidden)$/i.test(el.type))`

// focusJS is whether the page's focused element takes typed text, found through open shadow roots and into iframes
// of the page's own origin, as shapeJS looks. After Enter (the argument), a one-line field of a form is not: Enter
// sent the form, whose next page has not come yet while its field still has focus, and a phone's Return puts its
// keyboard away for it as well.
// shortcut: an iframe of another origin is not looked into, as in shapeJS; it reads as not editing.
const focusJS = `((enter) => {
	let el = document.activeElement;
	for (let depth = 0; el && depth < 8; depth++) {
		let inner = null;
		if (el.shadowRoot) inner = el.shadowRoot.activeElement;
		else if (el.tagName === "IFRAME" || el.tagName === "FRAME") try { inner = el.contentDocument && el.contentDocument.activeElement; } catch {}
		if (!inner) break;
		el = inner;
	}
	if (enter && el && el.tagName === "INPUT" && el.form) return false;
	return !!el && !el.disabled && !el.readOnly && !!(` + editableJS + `);
})(%v)`

// editingIn is whether the page's focused element takes typed text, after Enter or not; ok is false when it cannot
// be told.
func editingIn(p *rod.Page, enter bool) (editing, ok bool) {
	r, err := proto.RuntimeEvaluate{Expression: fmt.Sprintf(focusJS, enter), ReturnByValue: true, Silent: true}.Call(p.Timeout(shapeEvery * 10))
	if err != nil || r.ExceptionDetails != nil {
		return false, false
	}
	return r.Result.Value.Bool(), true
}

// shape is the pointer's shape Chrome shows for an element's computed cursor, as a CSS keyword: the keyword a
// url() image falls back to, as the image itself is not sent (a page's own picture, which the host would fetch);
// auto as Chrome takes it, text over a field that takes text or over selectable text (not a button's or a select's
// label), default anywhere else.
func shape(cursor string, editable, text bool) string {
	k := cursor
	// The images come first, the keyword they fall back to last.
	if i := strings.LastIndexByte(k, ','); i >= 0 {
		k = k[i+1:]
	}
	k = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(k)), "-webkit-")
	if k == "auto" {
		if editable || text {
			return "text"
		}
		return "default"
	}
	if desk.CursorKeywords[k] {
		return k
	}
	return "default"
}

// shapeAt is the pointer's shape at a point of the page's viewport; "" when it cannot be told.
func shapeAt(p *rod.Page, x, y float64) string {
	r, err := proto.RuntimeEvaluate{Expression: fmt.Sprintf(shapeJS, x, y), ReturnByValue: true, Silent: true}.Call(p)
	if err != nil || r.ExceptionDetails != nil || r.Result.Value.Nil() {
		return ""
	}
	v := r.Result.Value
	return shape(v.Get("cursor").Str(), v.Get("editable").Bool(), v.Get("text").Bool())
}

// followShape tells the page's watchers the pointer's shape where the mouse is, the person's or the agent's: looked
// for after the mouse moves, and as the page changes under it (painted counts its frames). A screencast carries no
// pointer, and DevTools tells of no change to it.
func followShape(ctx context.Context, in *instance, p *rod.Page, painted *atomic.Uint64) {
	id := string(p.TargetID)
	tick := time.NewTicker(shapeEvery)
	defer tick.Stop()
	var moved, frames uint64
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		at, ok := in.mouseOn(id)
		if !ok || at.n == moved && painted.Load() == frames {
			continue
		}
		moved, frames = at.n, painted.Load()
		if s := shapeAt(p.Timeout(shapeEvery*10), at.x, at.y); s != "" {
			in.setShape(id, s)
		}
	}
}
