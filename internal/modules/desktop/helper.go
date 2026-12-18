package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/version"
)

// inaba-desktop-helper serves the host a desktop it cannot serve itself, over the wire of
// internal/desktop's pipe.go; while the host reaches it, it is the host's desktop in place of the
// one the host has itself. On Windows it is a service run as
// SYSTEM, for the console's secure screens, in use whenever it is installed; on Linux, a child of the host's run as the user, for a
// Wayland session shared only through its portal (GNOME, KDE, COSMIC). Starting it is in
// helper_<os>.go.

var (
	// helperRetry is how often the host tries the helper again while it is on.
	helperRetry = 2 * time.Second
	// helperHello is how long the helper gets to say hello; one serving another host does not.
	helperHello = 10 * time.Second
	// helperIdle is how often a host whose session needs no helper (helper_linux.go: none signed in yet, or one the
	// host drives itself) looks again.
	helperIdle = 10 * time.Second
	// helperSteady is how long a helper reached must last for the next to be tried at once: one dying sooner is
	// tried again later and later, at most a minute apart, so a helper that crashes does not put the portal's
	// dialog up at the machine again and again.
	helperSteady = 30 * time.Second
)

// errHelperIdle is a host that needs no helper now: no note is shown, and its own desktop stays.
var errHelperIdle = errors.New("no desktop helper is needed")

// holdHelper follows the helper run with args, or none when args is nil; the caller holds s.mu.
func (s *service) holdHelper(args []string) {
	key := strings.Join(args, "\x00")
	if args != nil && s.helper != nil && key == s.helperArgs {
		return
	}
	if s.helper != nil {
		s.helper()
		s.helper, s.helperNote, s.helperBuild, s.helperArgs = nil, "", "", ""
	}
	if args == nil {
		return
	}
	ctx, stop := context.WithCancel(s.life)
	s.helper, s.helperArgs = stop, key
	s.helpers.Go(func() { s.followHelper(ctx, func() (io.ReadWriteCloser, error) { return dialHelper(args) }) })
}

// followHelper makes the helper the host's desktop whenever it is reached, and gives back the one it
// stood in for whenever it is not, until ctx ends.
func (s *service) followHelper(ctx context.Context, dial func() (io.ReadWriteCloser, error)) {
	fails := 0
	wait := func(d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
	for ctx.Err() == nil {
		conn, err := dial()
		if errors.Is(err, errHelperIdle) {
			s.noteHelper(ctx, "", "")
			wait(helperIdle)
			continue
		}
		var r *desk.Remote
		var build string
		var done <-chan error
		if err == nil {
			late := time.AfterFunc(helperHello, func() { conn.Close() })
			r, build, done, err = desk.DialRemote(conn, version.String())
			if !late.Stop() && err == nil {
				err = fmt.Errorf("no hello within %s", helperHello)
			}
			if err != nil {
				conn.Close()
				// Started but never said hello: tried again later and later.
				fails++
			}
		}
		if err != nil {
			s.noteHelper(ctx, "", helperUnreachable(err))
			wait(helperBackoff(fails))
			continue
		}
		note := ""
		if build != version.String() {
			note = helperStaleNote(build)
		}
		s.noteHelper(ctx, build, note)
		before, _ := desk.Current()
		s.switchHost(nil, r)
		reached := time.Now()
		select {
		case <-done:
		case <-ctx.Done():
		}
		conn.Close()
		// Given back only if it is still the host's: a headless desktop started meanwhile stays, and gives back
		// what the helper stood in for when it ends, not the helper gone.
		s.mu.Lock()
		if s.own != nil && s.own.before == desk.Desktop(r) {
			s.own.before = before
		}
		s.mu.Unlock()
		s.switchHost(r, before)
		if time.Since(reached) < helperSteady {
			fails++
			wait(helperBackoff(fails))
		} else {
			fails = 0
		}
	}
}

// helperBackoff is how long to wait before trying a helper that failed fails times in a row: helperRetry, doubling, at
// most a minute.
func helperBackoff(fails int) time.Duration {
	return min(helperRetry<<min(max(fails-1, 0), 6), time.Minute)
}

func (s *service) noteHelper(ctx context.Context, build, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() == nil {
		s.helperBuild, s.helperNote = build, note
	}
}

// switchHost makes d the host's desktop, when from is set only while from still is: what an
// agent held on the one before is let go there, and its captures end, so their viewers watch d when they come back.
func (s *service) switchHost(from, d desk.Desktop) {
	s.mu.Lock()
	if cur, _ := desk.Current(); from != nil && cur != from {
		s.mu.Unlock()
		return
	}
	desk.Register(d)
	h := s.host.held
	s.host.held = nil
	casts := s.host.casts
	s.host.casts = map[uint32]*cast{}
	s.mu.Unlock()
	h.up()
	for _, c := range casts {
		c.stop()
	}
	go s.describe(s.host.life, s.host)
}
