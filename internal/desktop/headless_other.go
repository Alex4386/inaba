//go:build !linux

package desktop

import "errors"

// Headless is Linux's alone: elsewhere the host shows the screen the machine has.
type Headless struct {
	Display string
	Desktop Desktop
}

var errNoHeadless = errors.New("a desktop of the host's own is for Linux hosts; this one shows the screen it has")

func CanHeadless() error { return errNoHeadless }

func StartHeadless(string, []string, int, int, string) (*Headless, error) { return nil, errNoHeadless }

func (*Headless) Stop() {}

func (*Headless) InUse() bool { return false }
