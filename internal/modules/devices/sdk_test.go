package devices

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// fakeSDK makes an SDK folder with adb and Homebrew's way of putting only sdkmanager on the PATH.
func fakeSDK(t *testing.T) (root, bin string) {
	t.Helper()
	dir := t.TempDir()
	root, bin = filepath.Join(dir, "share", "android-commandlinetools"), filepath.Join(dir, "bin")
	for _, p := range []string{filepath.Join(root, "platform-tools", "adb"), filepath.Join(root, "cmdline-tools", "latest", "bin", "sdkmanager")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "cmdline-tools", "latest", "bin", "sdkmanager"), filepath.Join(bin, "sdkmanager")); err != nil {
		t.Fatal(err)
	}
	return root, bin
}

// noSDK hides this machine's Android SDK from androidSDK, for a test whose hub has none.
func noSDK(t *testing.T) {
	t.Helper()
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
}

func TestTheSDKIsFoundAboveSdkmanagerOnThePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks and exec bits")
	}
	root, bin := fakeSDK(t)
	noSDK(t)
	t.Setenv("PATH", bin)
	want, _ := filepath.EvalSymlinks(root)
	if got := androidSDK(""); got != want {
		t.Fatalf("androidSDK = %q, want %q", got, want)
	}
}

func TestAHubStartedWithoutTheSDKIsStartedAgainOnceThereIsOne(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks and exec bits")
	}
	root, _ := fakeSDK(t)
	noSDK(t)
	s := &service{settings: &inabav1.DevicesSettings{}, state: &inabav1.DeviceState{}, changed: make(chan struct{}), sdkChanged: make(chan chan struct{}, 1)}
	s.hub = &hub{sdk: androidSDK("")}

	// The same SDK as it started with: left running.
	s.rescan()
	if s.hub == nil {
		t.Fatal("restarted with no change")
	}
	// One set in the settings: out of service, and the supervisor handed the start callers wait on.
	s.settings.AndroidSdkPath = root
	s.rescan()
	if s.hub != nil || s.starting == nil || s.state.Status != inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_STARTING {
		t.Fatalf("hub %v, starting %v, status %v", s.hub, s.starting, s.state.Status)
	}
	select {
	case next := <-s.sdkChanged:
		if next != s.starting {
			t.Fatal("the supervisor was handed another start than callers wait on")
		}
	default:
		t.Fatal("the supervisor was not told")
	}
	s.stopping.Wait()
	// Out of service already: nothing more is queued.
	s.rescan()
	if len(s.sdkChanged) != 0 {
		t.Fatal("queued twice")
	}
}
