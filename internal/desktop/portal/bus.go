//go:build linux && !android

package portal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	desk "github.com/Alex4386/inaba/internal/desktop"
)

// AppID is inaba's name to the portal, which its dialog shows from the .desktop file of that name
// (contrib/linux/me.alex4386.inaba.desktop), and which the person's answer is kept for.
const AppID = "me.alex4386.inaba"

// sessionBus connects to the user's session bus, once it is known to be the user's: a bus at a path must be a socket
// this user owns, so a host run as another user (or root) given someone's address is not let into their session.
func sessionBus() (*dbus.Conn, error) {
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		return nil, errors.New("no session bus (DBUS_SESSION_BUS_ADDRESS is not set): run the host in the desktop's session, or import its environment (systemctl --user import-environment)")
	}
	for _, part := range strings.Split(strings.SplitN(addr, ";", 2)[0], ",") {
		if p, ok := strings.CutPrefix(strings.TrimPrefix(part, "unix:"), "path="); ok {
			var st syscall.Stat_t
			if err := syscall.Stat(p, &st); err != nil {
				return nil, fmt.Errorf("the session bus at %s: %w", p, err)
			}
			if int(st.Uid) != os.Geteuid() {
				return nil, fmt.Errorf("the session bus at %s is another user's", p)
			}
		}
	}
	return dbus.ConnectSessionBus()
}

// screenLocked is whether logind says the session's screen is locked; not knowing (no logind, or no session of the
// host's), it says no.
func screenLocked(ctx context.Context) bool {
	c, err := dbus.ConnectSystemBus()
	if err != nil {
		return false
	}
	defer c.Close()
	var v dbus.Variant
	err = c.Object("org.freedesktop.login1", "/org/freedesktop/login1/session/auto").
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, "org.freedesktop.login1.Session", "LockedHint").Store(&v)
	locked, _ := v.Value().(bool)
	return err == nil && locked
}

// signals hands a connection's signals to those waiting on them, by object path and member.
type signals struct {
	mu      sync.Mutex
	waiting map[string]chan *dbus.Signal
}

func listen(c *dbus.Conn) *signals {
	s := &signals{waiting: map[string]chan *dbus.Signal{}}
	ch := make(chan *dbus.Signal, 16)
	c.Signal(ch)
	go func() {
		for sig := range ch {
			member := sig.Name[strings.LastIndex(sig.Name, ".")+1:]
			s.mu.Lock()
			w := s.waiting[string(sig.Path)+" "+member]
			s.mu.Unlock()
			if w != nil {
				select {
				case w <- sig:
				default:
				}
			}
		}
		// The connection is gone: so are its sessions.
		s.mu.Lock()
		for k, w := range s.waiting {
			close(w)
			delete(s.waiting, k)
		}
		s.mu.Unlock()
	}()
	return s
}

// on is where path's member signals come; closed with the connection.
func (s *signals) on(c *dbus.Conn, path dbus.ObjectPath, iface, member string) (<-chan *dbus.Signal, error) {
	w := make(chan *dbus.Signal, 4)
	s.mu.Lock()
	s.waiting[string(path)+" "+member] = w
	s.mu.Unlock()
	return w, c.AddMatchSignal(dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(iface), dbus.WithMatchMember(member))
}

func token() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "inaba" + hex.EncodeToString(b)
}

// closedWith is closed once ch gives a signal or is closed, or c ends.
func closedWith(c *dbus.Conn, ch <-chan *dbus.Signal) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		select {
		case <-ch:
		case <-c.Context().Done():
		}
		close(done)
	}()
	return done
}

// xdp is xdg-desktop-portal's RemoteDesktop with ScreenCast: the system asks the person at the machine.
type xdp struct {
	mu sync.Mutex
	ok bool
}

const (
	portalName = "org.freedesktop.portal.Desktop"
	portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	ifRemote   = "org.freedesktop.portal.RemoteDesktop"
	ifCast     = "org.freedesktop.portal.ScreenCast"
)

func (x *xdp) asks() bool { return true }

func (x *xdp) available(ctx context.Context) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.ok {
		return nil
	}
	c, err := sessionBus()
	if err != nil {
		return err
	}
	defer c.Close()
	o := c.Object(portalName, portalPath)
	var v dbus.Variant
	if err := o.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, ifRemote, "AvailableDeviceTypes").Store(&v); err != nil {
		return errors.New("this Wayland desktop shares its screen only through xdg-desktop-portal's remote desktop, which is not running here: install GNOME's, KDE's or COSMIC's portal backend (xdg-desktop-portal-wlr has no remote desktop), or turn on Headless in the desktop's settings")
	}
	if types, _ := v.Value().(uint32); types&3 != 3 {
		return errors.New("this desktop's screen-sharing portal cannot share the keyboard and pointer")
	}
	x.ok = true
	return nil
}

// requestPath is where the portal answers a request of sender's made with token.
func requestPath(sender, token string) dbus.ObjectPath {
	return dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + strings.ReplaceAll(strings.TrimPrefix(sender, ":"), ".", "_") + "/" + token)
}

// request calls a portal method that answers through a Request, and waits for its Response: 0 is done, 1 the person
// at the machine saying no.
func request(ctx context.Context, c *dbus.Conn, sig *signals, method string, args ...any) (map[string]dbus.Variant, error) {
	tok := token()
	names := c.Names()
	if len(names) == 0 {
		return nil, errors.New("not on the session bus")
	}
	answer, err := sig.on(c, requestPath(names[0], tok), "org.freedesktop.portal.Request", "Response")
	if err != nil {
		return nil, err
	}
	opts := args[len(args)-1].(map[string]dbus.Variant)
	opts["handle_token"] = dbus.MakeVariant(tok)
	if call := c.Object(portalName, portalPath).CallWithContext(ctx, method, 0, args...); call.Err != nil {
		return nil, fmt.Errorf("the screen-sharing portal: %s: %w", method[strings.LastIndex(method, ".")+1:], call.Err)
	}
	select {
	case s, ok := <-answer:
		if !ok {
			return nil, errors.New("the session bus went away")
		}
		var code uint32
		var results map[string]dbus.Variant
		if err := dbus.Store(s.Body, &code, &results); err != nil {
			return nil, err
		}
		switch code {
		case 0:
			return results, nil
		case 1:
			return nil, errRefused
		}
		return nil, errDismissed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (x *xdp) start(ctx context.Context, restore string, _ []desk.Output) (*session, error) {
	c, err := sessionBus()
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()
	sig := listen(c)
	o := c.Object(portalName, portalPath)
	// Named, so the dialog says inaba and the grant is inaba's, where the portal can tell (1.19 and later); older ones
	// do not know the call, and say "an application".
	_ = o.CallWithContext(ctx, "org.freedesktop.host.portal.Registry.Register", 0, AppID, map[string]dbus.Variant{}).Err
	res, err := request(ctx, c, sig, ifRemote+".CreateSession", map[string]dbus.Variant{"session_handle_token": dbus.MakeVariant(token())})
	if err != nil {
		return nil, err
	}
	handle, _ := res["session_handle"].Value().(string)
	if handle == "" {
		return nil, errors.New("the screen-sharing portal made no session")
	}
	sess := dbus.ObjectPath(handle)
	closed, err := sig.on(c, sess, "org.freedesktop.portal.Session", "Closed")
	if err != nil {
		return nil, err
	}
	devices := map[string]dbus.Variant{"types": dbus.MakeVariant(uint32(1 | 2)), "persist_mode": dbus.MakeVariant(uint32(2))}
	if restore != "" {
		devices["restore_token"] = dbus.MakeVariant(restore)
	}
	if _, err := request(ctx, c, sig, ifRemote+".SelectDevices", sess, devices); err != nil {
		return nil, err
	}
	// The pointer apart where the portal can send it so, else drawn in.
	cursor, metadata := uint32(2), false
	var modes dbus.Variant
	if o.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, ifCast, "AvailableCursorModes").Store(&modes) == nil {
		if m, _ := modes.Value().(uint32); m&4 != 0 {
			cursor, metadata = 4, true
		}
	}
	if _, err := request(ctx, c, sig, ifCast+".SelectSources", sess, map[string]dbus.Variant{
		"types": dbus.MakeVariant(uint32(1)), "multiple": dbus.MakeVariant(true), "cursor_mode": dbus.MakeVariant(cursor)}); err != nil {
		return nil, err
	}
	res, err = request(ctx, c, sig, ifRemote+".Start", sess, "", map[string]dbus.Variant{})
	if err != nil {
		return nil, err
	}
	s := &session{metadata: metadata}
	s.token, _ = res["restore_token"].Value().(string)
	var streams [][]any
	if v, ok := res["streams"]; ok {
		_ = dbus.Store([]any{v.Value()}, &streams)
	}
	for _, it := range streams {
		if len(it) < 2 {
			continue
		}
		node, _ := it[0].(uint32)
		props, _ := it[1].(map[string]dbus.Variant)
		st := &stream{node: node}
		st.out.LX, st.out.LY = pair(props["position"])
		st.out.LW, st.out.LH = pair(props["size"])
		s.streams = append(s.streams, st)
	}
	if len(s.streams) == 0 {
		return nil, errors.New("no screen was shared at the machine")
	}
	var fd dbus.UnixFD
	if err := o.CallWithContext(ctx, ifCast+".OpenPipeWireRemote", 0, sess, map[string]dbus.Variant{}).Store(&fd); err != nil {
		return nil, fmt.Errorf("the screen-sharing portal gave no PipeWire: %w", err)
	}
	s.fd = int(fd)
	s.closed = closedWith(c, closed)
	s.input = &xdpInput{c: c, sess: sess}
	s.close = func() {
		_ = c.Object(portalName, sess).Call("org.freedesktop.portal.Session.Close", 0).Err
		syscall.Close(s.fd)
		c.Close()
	}
	ok = true
	return s, nil
}

// pair is a (ii) as two ints.
func pair(v dbus.Variant) (int, int) {
	var p []any
	if dbus.Store([]any{v.Value()}, &p) != nil || len(p) < 2 {
		return 0, 0
	}
	a, _ := p[0].(int32)
	b, _ := p[1].(int32)
	return int(a), int(b)
}

type xdpInput struct {
	c    *dbus.Conn
	sess dbus.ObjectPath
}

func (in *xdpInput) call(method string, args ...any) error {
	return in.c.Object(portalName, portalPath).Call(ifRemote+"."+method, 0, append([]any{in.sess, map[string]dbus.Variant{}}, args...)...).Err
}

func (in *xdpInput) motion(st *stream, x, y float64) error {
	return in.call("NotifyPointerMotionAbsolute", st.node, x, y)
}

func (in *xdpInput) button(code uint32, down bool) error {
	return in.call("NotifyPointerButton", int32(code), pressed(down))
}

func (in *xdpInput) axis(horizontal bool, steps int32) error {
	return in.call("NotifyPointerAxisDiscrete", axisOf(horizontal), steps)
}

func (in *xdpInput) keysym(sym uint32, down bool) error {
	return in.call("NotifyKeyboardKeysym", int32(sym), pressed(down))
}

func pressed(down bool) uint32 {
	if down {
		return 1
	}
	return 0
}

func axisOf(horizontal bool) uint32 {
	if horizontal {
		return 1
	}
	return 0
}

// mutter is GNOME's own org.gnome.Mutter.RemoteDesktop and ScreenCast, which share without asking anyone: any program
// of the user's may call them, and the host's settings opted into inaba doing so.
type mutter struct {
	width, height int
}

const (
	mutterRemote = "org.gnome.Mutter.RemoteDesktop"
	mutterCast   = "org.gnome.Mutter.ScreenCast"
)

func (m *mutter) asks() bool { return false }

func (m *mutter) available(ctx context.Context) error {
	c, err := sessionBus()
	if err != nil {
		return err
	}
	defer c.Close()
	var v dbus.Variant
	if err := c.Object(mutterRemote, "/org/gnome/Mutter/RemoteDesktop").
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, mutterRemote, "Version").Store(&v); err != nil {
		return errors.New("this session has no GNOME remote desktop (org.gnome.Mutter.RemoteDesktop): it is not GNOME, so turn off Share GNOME without asking in the desktop's settings")
	}
	return nil
}

func (m *mutter) start(ctx context.Context, _ string, outs []desk.Output) (*session, error) {
	c, err := sessionBus()
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()
	sig := listen(c)
	var rdPath dbus.ObjectPath
	if err := c.Object(mutterRemote, "/org/gnome/Mutter/RemoteDesktop").CallWithContext(ctx, mutterRemote+".CreateSession", 0).Store(&rdPath); err != nil {
		return nil, fmt.Errorf("GNOME's remote desktop: %w", err)
	}
	rd := c.Object(mutterRemote, rdPath)
	closed, err := sig.on(c, rdPath, mutterRemote+".Session", "Closed")
	if err != nil {
		return nil, err
	}
	idv, err := rd.GetProperty(mutterRemote + ".Session.SessionId")
	if err != nil {
		return nil, err
	}
	id, _ := idv.Value().(string)
	var scPath dbus.ObjectPath
	if err := c.Object(mutterCast, "/org/gnome/Mutter/ScreenCast").CallWithContext(ctx, mutterCast+".CreateSession", 0,
		map[string]dbus.Variant{"remote-desktop-session-id": dbus.MakeVariant(id)}).Store(&scPath); err != nil {
		return nil, fmt.Errorf("GNOME's screen cast: %w", err)
	}
	sc := c.Object(mutterCast, scPath)
	// The pointer apart (metadata), as GNOME always can.
	props := map[string]dbus.Variant{"cursor-mode": dbus.MakeVariant(uint32(2))}
	s := &session{fd: -1, metadata: true}
	type added struct {
		st *stream
		ch <-chan *dbus.Signal
	}
	var waits []added
	record := func(method string, args ...any) error {
		var p dbus.ObjectPath
		if err := sc.CallWithContext(ctx, mutterCast+".Session."+method, 0, args...).Store(&p); err != nil {
			return fmt.Errorf("GNOME's screen cast: %s: %w", method, err)
		}
		ch, err := sig.on(c, p, mutterCast+".Stream", "PipeWireStreamAdded")
		if err != nil {
			return err
		}
		st := &stream{path: string(p)}
		s.streams = append(s.streams, st)
		waits = append(waits, added{st, ch})
		return nil
	}
	for _, o := range outs {
		if o.Connector == "" {
			continue
		}
		if err := record("RecordMonitor", o.Connector, props); err != nil {
			return nil, err
		}
		s.streams[len(s.streams)-1].out = o
	}
	if len(s.streams) == 0 {
		// No monitor (a session started headless): one is made, of the size asked for, whose stream is the platform's
		// own monitor.
		virtual := map[string]dbus.Variant{"cursor-mode": dbus.MakeVariant(uint32(2)), "is-platform": dbus.MakeVariant(true)}
		if err := record("RecordVirtual", virtual); err != nil {
			return nil, err
		}
		st := s.streams[0]
		st.width, st.height = max(m.width, 320), max(m.height, 240)
		st.out.LW, st.out.LH = st.width, st.height
	}
	if err := rd.CallWithContext(ctx, mutterRemote+".Session.Start", 0).Err; err != nil {
		return nil, fmt.Errorf("GNOME's remote desktop did not start: %w", err)
	}
	for _, w := range waits {
		select {
		case sg, ok := <-w.ch:
			if !ok || dbus.Store(sg.Body, &w.st.node) != nil {
				return nil, errors.New("GNOME's screen cast gave no stream")
			}
		case <-time.After(10 * time.Second):
			return nil, errors.New("GNOME's screen cast gave no stream within 10 seconds")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.closed = closedWith(c, closed)
	s.input = &mutterInput{rd: rd}
	s.close = func() {
		_ = rd.Call(mutterRemote+".Session.Stop", 0).Err
		c.Close()
	}
	ok = true
	return s, nil
}

type mutterInput struct{ rd dbus.BusObject }

func (in *mutterInput) call(method string, args ...any) error {
	return in.rd.Call(mutterRemote+".Session."+method, 0, args...).Err
}

func (in *mutterInput) motion(st *stream, x, y float64) error {
	return in.call("NotifyPointerMotionAbsolute", st.path, x, y)
}

func (in *mutterInput) button(code uint32, down bool) error {
	return in.call("NotifyPointerButton", int32(code), down)
}

func (in *mutterInput) axis(horizontal bool, steps int32) error {
	return in.call("NotifyPointerAxisDiscrete", axisOf(horizontal), steps)
}

func (in *mutterInput) keysym(sym uint32, down bool) error {
	return in.call("NotifyKeyboardKeysym", sym, down)
}
