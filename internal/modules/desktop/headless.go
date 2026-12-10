package desktop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
)

// headless is the host's own desktop while the settings ask for one shared host-wide, and what it took the place of.
type headless struct {
	run *desktop.Headless
	// As it was set up: another size or session makes it again.
	size, session string
	// The desktop registered before, nil for none, and DISPLAY before, given back when it ends.
	before        desktop.Desktop
	beforeDisplay string
	hadDisplay    bool
}

var sizeRe = regexp.MustCompile(`^(\d{3,4})x(\d{3,4})$`)

// headlessSize is the display's size as set: empty is 1920x1080.
func headlessSize(s string) (int, int, error) {
	if s == "" {
		return 1920, 1080, nil
	}
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, fmt.Errorf("a headless size is width x height, as 1920x1080, not %q", s)
	}
	w, _ := strconv.Atoi(m[1])
	h, _ := strconv.Atoi(m[2])
	if w < 320 || h < 240 || w > 7680 || h > 4320 {
		return 0, 0, fmt.Errorf("a headless display is 320x240 to 7680x4320, not %s", s)
	}
	return w, h, nil
}

// holdHeadless runs the host's own desktop as set says, or ends it, and ends the shared ones it no longer says the same
// of; the caller holds s.mu.
func (s *service) holdHeadless(set *inabav1.DesktopSettings) error {
	if len(set.GetHeadlessSession()) > 1024 {
		return fmt.Errorf("the headless session's command is 1024 bytes at most")
	}
	w, h, err := headlessSize(set.GetHeadlessSize())
	// GNOME shared directly makes a monitor of that size too, for a session with none.
	if (set.GetHeadless() || set.GetGnomeDirect()) && err != nil {
		return err
	}
	shared := sharing(set)
	if shared {
		// They start when first used: whether they can is asked now, so a setting that cannot work is not saved.
		if err := desktop.CanHeadless(); err != nil {
			return err
		}
	}
	if s.stopped {
		return nil
	}
	if m := s.shared.made; m == nil || set.GetHeadless() != m.GetHeadless() || set.GetHeadlessSize() != m.GetHeadlessSize() ||
		set.GetHeadlessSession() != m.GetHeadlessSession() || set.GetHeadlessSharing() != m.GetHeadlessSharing() {
		// Shared as before, the threads keep their desktops, made again as set on the displays they had; else they are
		// given theirs anew.
		same := m != nil && shared && sharing(m) && set.GetHeadlessSharing() == m.GetHeadlessSharing()
		was := s.endShared(!same)
		s.shared.made = set
		if same {
			for _, key := range was {
				if _, err := s.ensureKey(key); err != nil {
					slog.Warn("could not make a shared headless desktop again", "key", key, "err", err)
				}
			}
		}
	}
	if s.own != nil && (!set.GetHeadless() || shared || s.own.size != set.GetHeadlessSize() || s.own.session != set.GetHeadlessSession()) {
		s.endHeadless()
	}
	if !set.GetHeadless() || shared || s.own != nil {
		return nil
	}
	run, err := desktop.StartHeadless("", s.shared.held(""), w, h, set.GetHeadlessSession())
	if err != nil {
		return err
	}
	own := &headless{run: run, size: set.GetHeadlessSize(), session: set.GetHeadlessSession()}
	own.before, _ = desktop.Current()
	own.beforeDisplay, own.hadDisplay = os.LookupEnv("DISPLAY")
	// A button an agent holds on the desktop it stands in for is let go there: a later up would reach this one.
	s.host.held.up()
	s.host.held = nil
	desktop.Register(run.Desktop)
	// What the host starts from now on, the agents' programs above all, opens on it.
	os.Setenv("DISPLAY", run.Display)
	s.own = own
	return nil
}

// endHeadless stops the host's own desktop and gives back what it stood in for; the caller holds s.mu.
func (s *service) endHeadless() {
	if s.own == nil {
		return
	}
	// A button an agent holds is let go on the desktop it was pressed on, before that may stop.
	s.host.held.up()
	s.host.held = nil
	s.own.run.Stop()
	desktop.Register(s.own.before)
	if s.own.hadDisplay {
		os.Setenv("DISPLAY", s.own.beforeDisplay)
	} else {
		os.Unsetenv("DISPLAY")
	}
	s.own = nil
}

// sharedIdle is how long a headless desktop shared per project or per thread runs unused (no one watching it, no turn
// running of a thread given it, no program started by another on it) before it is stopped. Used again, it is made
// again on its display, held for it meanwhile, where the programs given its DISPLAY look.
var sharedIdle = 15 * time.Minute

// reapEvery is how often the unused ones are looked for.
var reapEvery = time.Minute

// sharedScreens are the headless desktops shared per project or per thread, guarded by the service's mu.
type sharedScreens struct {
	// made is the settings they are made by.
	made *inabav1.DesktopSettings
	// screens are by key: "project:" and its id, or "thread:" and its id.
	screens map[string]*screen
	// displays is the display each key last had, to make it again there, held for it: a thread's processes keep the
	// DISPLAY they were given, and must not find another's desktop on it.
	displays map[string]string
	// keys is the key each thread was given a desktop under, and running the threads in a turn now.
	keys    map[string]string
	running map[string]bool
}

func (sh *sharedScreens) init() {
	if sh.screens == nil {
		sh.screens, sh.displays, sh.keys, sh.running = map[string]*screen{}, map[string]string{}, map[string]string{}, map[string]bool{}
	}
}

// held is the displays held for keys other than key.
func (sh *sharedScreens) held(key string) []string {
	var out []string
	for k, d := range sh.displays {
		if k != key {
			out = append(out, d)
		}
	}
	return out
}

func (sh *sharedScreens) all() []*screen {
	out := make([]*screen, 0, len(sh.screens))
	for _, sc := range sh.screens {
		out = append(out, sc)
	}
	return out
}

// sharing is whether set asks for headless desktops shared per project or per thread rather than one host-wide.
func sharing(set *inabav1.DesktopSettings) bool {
	return set.GetHeadless() && set.GetHeadlessSharing() != inabav1.DesktopSharing_DESKTOP_SHARING_UNSPECIFIED
}

// sharedKey is the key of the desktop the thread shares as set says: its project's, or its own, as a thread outside any
// project has.
func sharedKey(set *inabav1.DesktopSettings, thread *inabav1.Thread) string {
	if set.GetHeadlessSharing() == inabav1.DesktopSharing_DESKTOP_SHARING_PROJECT && thread.GetProjectId() != "" {
		return "project:" + thread.GetProjectId()
	}
	return "thread:" + thread.GetId()
}

// screenFor is the desktop the thread means: the host's for none, or while it is shared host-wide; else the thread's
// project's or its own, started if it is not running.
func (s *service) screenFor(ctx context.Context, threadID string) (*screen, error) {
	s.mu.Lock()
	shared := sharing(s.settings)
	s.mu.Unlock()
	if threadID == "" || !shared {
		return s.host, nil
	}
	th, err := s.threads.GetThread(rpc.Trusted(ctx), &inabav1.GetThreadRequest{ThreadId: threadID})
	if err != nil {
		return nil, err
	}
	// Someone else drives the thread: its desktop is watched as it is, not started for them, as a thread's browser.
	notDriver := s.threads.MayDrive(ctx, threadID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if notDriver != nil {
		if sc := s.shared.screens[sharedKey(s.settings, th)]; sc != nil && sharing(s.settings) {
			return sc, nil
		}
		return nil, notDriver
	}
	sc, err := s.ensure(th)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	return sc, nil
}

// ensure is the thread's desktop as the settings share it, started if it is not running; the caller holds s.mu.
func (s *service) ensure(thread *inabav1.Thread) (*screen, error) {
	if !sharing(s.settings) {
		return s.host, nil
	}
	key := sharedKey(s.settings, thread)
	s.shared.init()
	s.shared.keys[thread.GetId()] = key
	return s.ensureKey(key)
}

// ensureKey is the shared desktop of key, started if it is not running; the caller holds s.mu.
func (s *service) ensureKey(key string) (*screen, error) {
	sh := &s.shared
	sh.init()
	if sc := sh.screens[key]; sc != nil {
		sc.used = time.Now()
		return sc, nil
	}
	// Stopped, the module would leave one started now running on with no one to stop it.
	if s.stopped {
		return nil, errors.New("the desktop module has stopped")
	}
	w, h, err := headlessSize(sh.made.GetHeadlessSize())
	if err != nil {
		return nil, err
	}
	// shortcut: started under s.mu, so the module's other calls wait the moment Xvfb takes to start; fine for one made
	// once a project or thread, worth starting outside the lock if it is ever slow.
	run, err := desktop.StartHeadless(sh.displays[key], sh.held(key), w, h, sh.made.GetHeadlessSession())
	if err != nil {
		return nil, err
	}
	if d := sh.displays[key]; d != "" && d != run.Display {
		slog.Warn("a shared headless desktop's display was taken by another program; its threads' programs still look there", "key", key, "display", d, "now", run.Display)
	}
	life, end := context.WithCancel(s.life)
	sc := newScreen(life, end, run)
	sh.screens[key], sh.displays[key] = sc, run.Display
	return sc, nil
}

// stopShared stops the shared desktop of key, and with it its captures and watchers; the caller holds s.mu.
func (s *service) stopShared(key string) {
	sc := s.shared.screens[key]
	if sc == nil {
		return
	}
	delete(s.shared.screens, key)
	// What an agent held on it goes with its display.
	sc.held = nil
	sc.end()
	if sc.unwatched != nil {
		sc.unwatched.Stop()
	}
	sc.run.Stop()
}

// endShared stops every shared desktop, as the settings that made them changed, and says which there were. Their
// displays stay held. forget gives the threads their desktops anew: those that had one have their agent sessions
// started again, to take up the DISPLAY they are given now. The caller holds s.mu.
func (s *service) endShared(forget bool) (was []string) {
	for key := range s.shared.screens {
		was = append(was, key)
		s.stopShared(key)
	}
	if forget {
		for thread := range s.shared.keys {
			// Not under s.mu, which the session opened again asks for its DISPLAY.
			go s.threads.ReloadTools(thread)
		}
		clear(s.shared.keys)
		clear(s.shared.running)
	}
	return was
}

// envFor gives the thread's processes the DISPLAY of the desktop it shares, started for them, while it is shared per
// project or per thread; host-wide, the host's own DISPLAY is already it.
func (s *service) envFor(thread *inabav1.Thread, _ *inabav1.Project) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sharing(s.settings) {
		return nil
	}
	sc, err := s.ensure(thread)
	if err != nil {
		slog.Warn("could not start the thread's headless desktop", "thread", thread.GetId(), "err", err)
		return nil
	}
	return map[string]string{"DISPLAY": sc.run.Display}
}

// turnStarted counts the thread's turn as using its desktop, and makes that again if it ended unused meanwhile: its
// agent's programs still look for it on its display.
func (s *service) turnStarted(thread string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.shared.keys[thread]
	if !ok {
		return
	}
	s.shared.running[thread] = true
	if _, err := s.ensureKey(key); err != nil {
		slog.Warn("could not start the thread's headless desktop again", "thread", thread, "err", err)
	}
}

func (s *service) turnEnded(thread string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.shared.running, thread)
	if sc := s.shared.screens[s.shared.keys[thread]]; sc != nil {
		sc.used = time.Now()
	}
}

// threadGone stops the desktop of a thread deleted, and forgets it.
func (s *service) threadGone(thread string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := "thread:" + thread
	s.stopShared(key)
	delete(s.shared.displays, key)
	delete(s.shared.keys, thread)
	delete(s.shared.running, thread)
}

// reapIdle stops, now and then, the shared desktops unused for sharedIdle, until the func it gives is called.
func (s *service) reapIdle() func() {
	tick := time.NewTicker(reapEvery)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-tick.C:
				s.reap()
			case <-done:
				return
			}
		}
	}()
	return func() {
		tick.Stop()
		close(done)
	}
}

func (s *service) reap() {
	idle := s.idle()
	for key, sc := range idle {
		// Asked outside s.mu: it talks to the display. A program a shell or an agent's CLI started there keeps it.
		if sc.run.InUse() {
			delete(idle, key)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	still := s.idleLocked()
	for key, sc := range idle {
		if still[key] == sc {
			s.stopShared(key)
		}
	}
}

// idle is the shared desktops unused for sharedIdle, by key.
func (s *service) idle() map[string]*screen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idleLocked()
}

func (s *service) idleLocked() map[string]*screen {
	busy := map[string]bool{}
	for thread := range s.shared.running {
		busy[s.shared.keys[thread]] = true
	}
	out := map[string]*screen{}
	for key, sc := range s.shared.screens {
		if sc.viewers <= 0 && sc.watchers <= 0 && !busy[key] && time.Since(sc.used) >= sharedIdle {
			out[key] = sc
		}
	}
	return out
}
