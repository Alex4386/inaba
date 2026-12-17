//go:build !windows

package proc

// legacy reads s in the system's legacy code page; outside Windows text is UTF-8 or nothing known.
func legacy(string) (string, bool) { return "", false }
