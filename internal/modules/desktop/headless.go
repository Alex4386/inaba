package desktop

import (
	"fmt"
	"os"
	"regexp"
	"strconv"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop"
)

// headless is the host's own desktop while the settings ask for one, and what it took the place of.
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

// holdHeadless runs the host's own desktop as set says, or ends it; the caller holds s.mu.
func (s *service) holdHeadless(set *inabav1.DesktopSettings) error {
	if len(set.GetHeadlessSession()) > 1024 {
		return fmt.Errorf("the headless session's command is 1024 bytes at most")
	}
	w, h, err := headlessSize(set.GetHeadlessSize())
	if set.GetHeadless() && err != nil {
		return err
	}
	if s.own != nil && (!set.GetHeadless() || s.own.size != set.GetHeadlessSize() || s.own.session != set.GetHeadlessSession()) {
		s.endHeadless()
	}
	if !set.GetHeadless() || s.own != nil {
		return nil
	}
	run, err := desktop.StartHeadless(w, h, set.GetHeadlessSession())
	if err != nil {
		return err
	}
	own := &headless{run: run, size: set.GetHeadlessSize(), session: set.GetHeadlessSession()}
	own.before, _ = desktop.Current()
	own.beforeDisplay, own.hadDisplay = os.LookupEnv("DISPLAY")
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
	s.own.run.Stop()
	desktop.Register(s.own.before)
	if s.own.hadDisplay {
		os.Setenv("DISPLAY", s.own.beforeDisplay)
	} else {
		os.Unsetenv("DISPLAY")
	}
	s.own = nil
}
