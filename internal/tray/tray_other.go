//go:build !windows

package tray

// Start shows nothing: the icon is Windows' (macOS has the Mac app's menu bar item).
func Start(Options) (connected func(bool), stop func()) { return func(bool) {}, func() {} }
