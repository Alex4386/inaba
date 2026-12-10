//go:build linux

package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The desktop tests that need a real compositor, run in the containers of contrib/desktop-test, each with its own: an
// older Sway with wlr-screencopy only, a current one with ext-image-copy-capture, and PipeWire with a fake portal for
// inaba-desktop-helper. They build images and take
// minutes, so they run only when asked: INABA_DESKTOP_CONTAINERS=1 go test ./internal/desktop -run Containers. See
// docs/ai/testing-desktop.md.
func TestInContainers(t *testing.T) {
	if os.Getenv("INABA_DESKTOP_CONTAINERS") == "" {
		t.Skip("INABA_DESKTOP_CONTAINERS is not set")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	if out, err := exec.Command("docker", "info").CombinedOutput(); err != nil {
		t.Skipf("docker cannot be reached: %v: %s", err, out)
	}
	// The tests, built without cgo, so they run in any image; and the portal's helper, which loads libpipewire.
	bin := t.TempDir()
	for _, b := range [][]string{
		{"test", "-c", "-o", filepath.Join(bin, "desktop.test"), "."},
		{"test", "-c", "-o", filepath.Join(bin, "portal.test"), "./portal"},
		{"build", "-o", filepath.Join(bin, "inaba-desktop-helper"), "../../cmd/inaba-desktop-helper"},
	} {
		build := exec.Command("go", b...)
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("building %s: %v: %s", b[len(b)-1], err, out)
		}
	}
	os.Chmod(bin, 0o755)
	contrib, _ := filepath.Abs("../../contrib/desktop-test")
	for _, c := range []struct{ image, test, run string }{
		{"sway-ubuntu", "desktop.test", "TestTheWaylandScreen"},
		{"sway-arch", "desktop.test", "TestTheWaylandScreen"},
		{"portal-ubuntu", "portal.test", "TestTheHelper"},
	} {
		t.Run(c.image, func(t *testing.T) {
			tag := "inaba-test-" + c.image
			if out, err := exec.Command("docker", "build", "-q", "-t", tag, "-f", filepath.Join(contrib, c.image+".Dockerfile"), contrib).CombinedOutput(); err != nil {
				t.Fatalf("building %s: %v: %s", tag, err, out)
			}
			out, err := exec.Command("docker", "run", "--rm", "-e", "INABA_WANT_SWAY=1", "-e", "INABA_WANT_PORTAL=1",
				"-e", "INABA_HELPER=/t/inaba-desktop-helper", "-v", bin+":/t:ro", tag,
				"/t/"+c.test, "-test.run", "^"+c.run, "-test.v", "-test.count=1").CombinedOutput()
			t.Logf("%s", out)
			if err != nil || !strings.Contains(string(out), "\nPASS") {
				t.Fatalf("%s failed: %v", c.image, err)
			}
		})
	}
}
