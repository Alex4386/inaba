package browser

import (
	"context"
	"net/url"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
)

// page finds a page of the thread's browser by id, or its newest page.
func (s *service) page(ctx context.Context, threadID, pageID string) (*instance, *rod.Page, error) {
	in, err := s.open(ctx, threadID)
	if err != nil {
		return nil, nil, err
	}
	p, err := find(in, pageID, true)
	return in, p, err
}

// find is a page of a browser by id, or its newest page; with none, a blank one when it may add one.
func find(in *instance, pageID string, add bool) (*rod.Page, error) {
	if pageID == "" {
		st, err := state(in)
		if err != nil {
			return nil, err
		}
		if len(st.Pages) == 0 {
			if !add {
				return nil, connect.NewError(connect.CodeFailedPrecondition, "the browser has no page open")
			}
			t, err := proto.TargetCreateTarget{URL: "about:blank"}.Call(in.browser.Timeout(cdpTimeout()))
			if err == nil {
				var p *rod.Page
				if p, err = pageFrom(in.browser, t.TargetID); err == nil {
					return p, nil
				}
			}
			return nil, connect.NewError(connect.CodeUnavailable, "could not open a page: "+err.Error())
		}
		pageID = st.Pages[len(st.Pages)-1].Id
	}
	p, err := pageFrom(in.browser, proto.TargetTargetID(pageID))
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, "no such page in the browser")
	}
	return p, nil
}

func (s *service) WatchPage(ctx context.Context, req *inabav1.WatchPageRequest, stream inabav1connect.BrowserServiceWatchPageServerStream) error {
	var in *instance
	var p *rod.Page
	var err error
	// Someone else drives the thread: its running browser is watched as it is, not started, given a page or sized.
	watching := s.threads.MayDrive(ctx, req.ThreadId)
	if watching != nil {
		if in = s.running(req.ThreadId); in == nil {
			return watching
		}
		p, err = find(in, req.PageId, false)
	} else {
		in, p, err = s.page(ctx, req.ThreadId, req.PageId)
	}
	if err != nil {
		return err
	}
	in.touch(1)
	defer in.touch(-1)
	in.view(1)
	defer in.view(-1)
	// The stream is written from here and from the hand-over below.
	var sendMu sync.Mutex
	closed := false
	send := func(f *inabav1.PageFrame) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		if closed {
			return context.Canceled
		}
		return stream.Send(f)
	}
	// Nothing is sent once the call is over: a hand-over heard just then is dropped, not written to a closed stream.
	defer func() {
		sendMu.Lock()
		closed = true
		sendMu.Unlock()
	}()
	// Who has the browser, now and whenever that changes, so the viewer knows whether it may act.
	control, changed := in.watchControl()
	pageID := string(p.TargetID)
	if err := send(&inabav1.PageFrame{PageId: pageID, Control: control, AgentCursor: in.cursorOf(pageID), Dialog: in.dialogOf(pageID), Cursor: in.shapeOf(pageID)}); err != nil {
		return err
	}
	go func(changed <-chan struct{}) {
		// A frame now and then even when nothing changes, so a viewer can tell a quiet page from a dead connection.
		beat := time.NewTicker(heartbeat)
		defer beat.Stop()
		for {
			now := control
			select {
			case <-changed:
				now, changed = in.watchControl()
			case <-beat.C:
				now = in.controlNow()
			case <-ctx.Done():
				return
			}
			if send(&inabav1.PageFrame{PageId: pageID, Control: now, AgentCursor: in.cursorOf(pageID), Dialog: in.dialogOf(pageID), Cursor: in.shapeOf(pageID)}) != nil {
				return
			}
		}
	}(changed)
	// The window stays as the agent has it while it works: a new size would change the page under it.
	if watching == nil && req.WindowWidth > 0 && req.WindowHeight > 0 && (control != inabav1.BrowserControl_BROWSER_CONTROL_AGENT || in.toolsOf(pageID) != "") {
		// A viewport the agent set would keep the page its size whatever the window, and throw off the measuring below.
		in.unemulate(pageID)
		if err := resize(p, int(req.WindowWidth), int(req.WindowHeight)); err != nil {
			return connect.NewError(connect.CodeUnavailable, "could not size the window: "+err.Error())
		}
	}
	// The picture, shared with whoever else watches this page.
	frames, ended, leave, failed := s.watch(in, p)
	defer leave()
	// Its sound, for a viewer that plays it; a nil channel, never ready, for one that does not.
	var sound <-chan *inabav1.PageAudio
	if req.Audio {
		var quiet func()
		sound, quiet = s.listen(p)
		defer quiet()
	}
	for {
		select {
		case f := <-frames:
			if err := send(f); err != nil {
				return err
			}
		case a := <-sound:
			// As a frame of who has the browser, which a viewer reads any frame without a picture as.
			if err := send(&inabav1.PageFrame{PageId: pageID, Control: in.controlNow(), AgentCursor: in.cursorOf(pageID), Dialog: in.dialogOf(pageID), Cursor: in.shapeOf(pageID), Audio: a}); err != nil {
				return err
			}
		case <-ended:
			if err := failed(); err != nil {
				return connect.NewError(connect.CodeUnavailable, "the page would not show itself: "+err.Error())
			}
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *service) AnswerDialog(ctx context.Context, req *inabav1.AnswerDialogRequest) (*inabav1.BrowserInputResponse, error) {
	in, p, err := s.page(ctx, req.ThreadId, req.PageId)
	if err != nil {
		return nil, err
	}
	in.touch(0)
	if err := in.personMay(string(p.TargetID)); err != nil {
		return nil, err
	}
	if d := in.dialogOf(string(p.TargetID)); d != nil && d.Type == passkeyDialog {
		// Nothing to accept: the only way out the browser would offer is to cancel.
		if _, err := p.Eval(`() => window.__inabaCancelPasskeys?.()`); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, "could not cancel the passkey request: "+err.Error())
		}
		return &inabav1.BrowserInputResponse{}, nil
	}
	if err := (proto.PageHandleJavaScriptDialog{Accept: req.Accept, PromptText: req.PromptText}).Call(p); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the page shows no dialog")
	}
	return &inabav1.BrowserInputResponse{}, nil
}

func ptr[T any](v T) *T { return &v }

// heartbeat is how often a viewer hears from a page that has nothing new to show.
var heartbeat = 5 * time.Second

// The smallest window the browser is made, so a page still lays itself out sensibly.
const minWindowWidth, minWindowHeight = 320, 240

// maxFrame is the most a window's frame around its page is taken to be, either way.
const maxFrame = 160

// resize makes the window of the page this size, in CSS pixels. In a headless browser
// the window is the viewport, so pages see a real size, not an emulated one, and so
// does the agent's Playwright.
func resize(p *rod.Page, width, height int) error {
	win, err := proto.BrowserGetWindowForTarget{TargetID: p.TargetID}.Call(p)
	if err != nil {
		return err
	}
	// Even headless, a window can be taller or wider than its page, by a frame no one
	// sees; measure it and add it, so the page gets the size asked for. A page still at a
	// size just taken off it (an agent's viewport) reads as a frame far larger than any
	// is: it is read again a moment later, and a frame is never taken as more than one can be.
	extraW, extraH := 0, 0
	for try := 0; ; try++ {
		inner, err := proto.RuntimeEvaluate{Expression: "[innerWidth, innerHeight]", ReturnByValue: true}.Call(p)
		if err != nil {
			return err
		}
		size := inner.Result.Value.Arr()
		if len(size) == 2 && win.Bounds != nil && win.Bounds.Width != nil && win.Bounds.Height != nil {
			extraW, extraH = *win.Bounds.Width-size[0].Int(), *win.Bounds.Height-size[1].Int()
		}
		if (extraW >= 0 && extraW <= maxFrame && extraH >= 0 && extraH <= maxFrame) || try == 10 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	extraW, extraH = min(max(0, extraW), maxFrame), min(max(0, extraH), maxFrame)
	width, height = max(width, minWindowWidth), max(height, minWindowHeight)
	set := func(w, h int) error {
		return proto.BrowserSetWindowBounds{WindowID: win.WindowID, Bounds: &proto.BrowserBounds{Width: ptr(w + extraW), Height: ptr(h + extraH)}}.Call(p)
	}
	if err := set(width, height); err != nil {
		return err
	}
	// The page takes its new size a moment after its window, so it is read until it has the size asked for.
	read := func() (w, h int, err error) {
		for try := 0; try < 10; try++ {
			inner, err := proto.RuntimeEvaluate{Expression: "[innerWidth, innerHeight]", ReturnByValue: true}.Call(p)
			if err != nil {
				return 0, 0, err
			}
			if size := inner.Result.Value.Arr(); len(size) == 2 {
				w, h = size[0].Int(), size[1].Int()
			}
			if w == width && h == height {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		return w, h, nil
	}
	got, gotH, err := read()
	if err != nil {
		return nil
	}
	// The frame measured above can be off, read while the page still had the size before; how far the page
	// came out from the size asked for is the frame's error, put right once.
	fixW, fixH := min(max(0, extraW+width-got), maxFrame), min(max(0, extraH+height-gotH), maxFrame)
	if fixW != extraW || fixH != extraH {
		extraW, extraH = fixW, fixH
		if err := set(width, height); err != nil {
			return err
		}
		if got, _, err = read(); err != nil {
			return nil
		}
	}
	// Chrome keeps a window at least some 500 wide, wider than a phone: the page then came out wider and shorter
	// than the panel, a picture that stopped short of its foot. Made as much taller, it keeps the panel's shape.
	if got > width {
		return set(got, height*got/width)
	}
	return nil
}

func (s *service) Input(ctx context.Context, req *inabav1.BrowserInputRequest) (*inabav1.BrowserInputResponse, error) {
	in, p, err := s.page(ctx, req.ThreadId, req.PageId)
	if err != nil {
		return nil, err
	}
	in.touch(0)
	if err := in.personMay(string(p.TargetID)); err != nil {
		return nil, err
	}
	switch e := req.Event.(type) {
	case *inabav1.BrowserInputRequest_Mouse:
		m := e.Mouse
		types := map[string]proto.InputDispatchMouseEventType{
			"pressed": proto.InputDispatchMouseEventTypeMousePressed, "released": proto.InputDispatchMouseEventTypeMouseReleased,
			"moved": proto.InputDispatchMouseEventTypeMouseMoved, "wheel": proto.InputDispatchMouseEventTypeMouseWheel,
		}
		t, ok := types[m.Type]
		if !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a mouse event is pressed, released, moved or wheel")
		}
		ev := proto.InputDispatchMouseEvent{Type: t, X: m.X, Y: m.Y, Modifiers: int(m.Modifiers), ClickCount: int(m.Clicks), DeltaX: m.DeltaX, DeltaY: m.DeltaY}
		// Without the buttons held, a move is only hovering: the page sees no drag.
		if m.Buttons != 0 {
			ev.Buttons = ptr(int(m.Buttons))
		}
		if m.Button != "" {
			ev.Button = proto.InputMouseButton(m.Button)
		} else if t != proto.InputDispatchMouseEventTypeMouseWheel {
			ev.Button = proto.InputMouseButtonNone
		}
		err = ev.Call(p)
		in.mouseTo(string(p.TargetID), m.X, m.Y)
	case *inabav1.BrowserInputRequest_Key:
		k := e.Key
		t := proto.InputDispatchKeyEventTypeKeyUp
		if k.Type == "down" {
			// A key that types makes its character; one that does not is only pressed.
			t = proto.InputDispatchKeyEventTypeRawKeyDown
			if k.Text != "" {
				t = proto.InputDispatchKeyEventTypeKeyDown
			}
		}
		err = proto.InputDispatchKeyEvent{Type: t, Key: k.Key, Code: k.Code, WindowsVirtualKeyCode: int(k.KeyCode), Text: k.Text, UnmodifiedText: k.Text, Modifiers: int(k.Modifiers), Commands: k.Commands}.Call(p)
	case *inabav1.BrowserInputRequest_Text:
		// Inserting text also commits whatever was being composed.
		err = proto.InputInsertText{Text: e.Text}.Call(p)
	case *inabav1.BrowserInputRequest_Composition:
		n := len([]rune(e.Composition))
		err = proto.InputImeSetComposition{Text: e.Composition, SelectionStart: n, SelectionEnd: n}.Call(p)
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "say what to put in: a mouse event, a key or text")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "the page did not take it: "+err.Error())
	}
	res := &inabav1.BrowserInputResponse{}
	// After a click or a key's release (Enter sending a form, Tab moving on), whether a text field has focus: a
	// phone raises its keyboard for one only.
	if e := req.GetMouse(); e != nil && e.Type == "released" || req.GetKey().GetType() == "up" {
		if editing, ok := editingIn(p, req.GetKey().GetKey() == "Enter"); ok {
			res.Editing = &editing
		}
	}
	return res, nil
}

func (s *service) Navigate(ctx context.Context, req *inabav1.NavigateRequest) (*inabav1.BrowserState, error) {
	if req.Url != "" {
		if u, err := url.Parse(req.Url); err != nil || u.Scheme == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "give a full address, such as https://example.com")
		}
	}
	if req.NewPage {
		in, err := s.open(ctx, req.ThreadId)
		if err != nil {
			return nil, err
		}
		t, err := proto.TargetCreateTarget{URL: req.Url}.Call(in.browser.Timeout(cdpTimeout()))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, "could not open the page: "+err.Error())
		}
		st, err := state(in)
		if st != nil {
			st.Opened = string(t.TargetID)
		}
		return st, err
	}
	in, p, err := s.page(ctx, req.ThreadId, req.PageId)
	if err != nil {
		return nil, err
	}
	// Chrome's own developer tools for the page, as it serves them where it listens for DevTools: in a page of
	// their own, open to a person while the agent works too, and a window of their own, as in the page's they
	// would take the front from it, which stops it and its picture, and their size would be its size.
	if req.Action == "devtools" {
		// Headless, the page goes hidden, which stops it and its picture, once its tools attach, window apart or not.
		_ = proto.EmulationSetFocusEmulationEnabled{Enabled: true}.Call(p)
		t, err := proto.TargetCreateTarget{URL: devtoolsURL(in.debug, string(p.TargetID)), NewWindow: true}.Call(in.browser.Timeout(cdpTimeout()))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, "could not open the developer tools: "+err.Error())
		}
		in.mu.Lock()
		if in.tools == nil {
			in.tools = map[string]string{}
		}
		in.tools[string(t.TargetID)] = string(p.TargetID)
		in.mu.Unlock()
		st, err := state(in)
		if st != nil {
			st.Opened = string(t.TargetID)
		}
		return st, err
	}
	// Closing a page is closing its tab, which is the person's to do; going somewhere in it is not, while the agent works there.
	if req.Action != "close" {
		if err := in.personMay(string(p.TargetID)); err != nil {
			return nil, err
		}
	}
	switch {
	case req.Action == "back":
		err = step(p, -1)
	case req.Action == "forward":
		err = step(p, 1)
	case req.Action == "reload":
		err = p.Reload()
	case req.Action == "close":
		if err := p.Close(); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, "the page did not close: "+err.Error())
		}
		return state(in)
	case req.Url != "":
		err = p.Navigate(req.Url)
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "give an address, or back, forward, reload, close or devtools")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "the page did not go: "+err.Error())
	}
	// Answer with the page where it went; a page that never finishes loading is not waited for long.
	_ = p.Timeout(loadWait).WaitLoad()
	return state(in)
}

// devtoolsURL is where the browser listening at debug serves its developer tools for one of its pages: the
// whole of them, without the picture of the page beside them that inspector.html adds and a page behind another has none of.
func devtoolsURL(debug, pageID string) string {
	return "http://" + debug + "/devtools/devtools_app.html?ws=" + debug + "/devtools/page/" + pageID
}

// step goes back or forward in the page's history through Chrome's own, not the page's history.back(), which
// failed as the page it ran in went away ("Inspected target navigated or closed"), as going back to a blank one.
func step(p *rod.Page, by int) error {
	h, err := proto.PageGetNavigationHistory{}.Call(p)
	if err != nil {
		return err
	}
	at := h.CurrentIndex + by
	if at < 0 || at >= len(h.Entries) {
		return nil
	}
	return proto.PageNavigateToHistoryEntry{EntryID: h.Entries[at].ID}.Call(p)
}

// How long Navigate waits for a page to load before answering anyway.
const loadWait = 10 * time.Second
