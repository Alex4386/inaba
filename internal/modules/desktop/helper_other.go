//go:build !windows

package desktop

// stopHelper has nothing to stop: the helper as a service is Windows'.
func stopHelper() error { return nil }
