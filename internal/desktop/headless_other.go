//go:build !linux

package desktop

import "errors"

// Headless is Linux's alone: elsewhere the host shows the screen the machine has.
type Headless struct {
	Display string
	Desktop Desktop
}

func StartHeadless(int, int, string) (*Headless, error) {
	return nil, errors.New("a desktop of the host's own is for Linux hosts; this one shows the screen it has")
}

func (*Headless) Stop() {}
