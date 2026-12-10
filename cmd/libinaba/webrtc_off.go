//go:build cgo && !webrtc

package main

import "errors"

// Built without -tags webrtc, as the notification extension's is: no direct connections, so the app's
// calls to hosts go through the server's relay as they did before.

func peerBase(string) (string, error) { return "", errors.New("built without webrtc") }

func peerDirect(string) bool { return false }

func peerReset() {}

func peerRoots([]byte) error { return nil }
