//go:build !windows

package desktophelper

// Query is Unknown: the helper as a service is Windows'. (On Linux the host runs it as a child of its own.)
func Query() Status { return Status{} }
