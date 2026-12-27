package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestChannelOf(t *testing.T) {
	for v, want := range map[string]string{
		"nightly-20261126-3eb4834": Nightly,
		"v1.2.0-rc.1":              PreRelease,
		"v1.2.0":                   Release,
		"3eb4834":                  Release,
		"dev":                      Release,
	} {
		if got := ChannelOf(v); got != want {
			t.Errorf("ChannelOf(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestCurrent(t *testing.T) {
	nightly := &Build{Version: "nightly 3eb4834", Commit: "3eb4834d5e0801c51b07c5cdd998e169d5ba07fe"}
	if !nightly.Current("nightly-20261126-3eb4834") {
		t.Error("the nightly built from the same commit is not current")
	}
	for _, v := range []string{"nightly-20261126-1467df1", "3eb4834", "v1.0.0", "nightly-20261126-"} {
		if nightly.Current(v) {
			t.Errorf("%q is taken for the nightly of 3eb4834", v)
		}
	}
	rel := &Build{Version: "v1.0.0"}
	if !rel.Current("v1.0.0") || rel.Current("v1.0.1") {
		t.Error("a release is current only when the tag matches")
	}
}

func TestPickRelease(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	list := []release{
		{Tag: "v1.1.0-rc.1", Prerelease: true, Published: day(20)},
		{Tag: "v1.2.0", Draft: true, Published: day(25)},
		{Tag: "v1.0.1", Published: day(10)},
		{Tag: "v1.0.0", Published: day(1)},
	}
	if r := pickRelease(list, false); r == nil || r.Tag != "v1.0.1" {
		t.Errorf("release channel picked %+v", r)
	}
	if r := pickRelease(list, true); r == nil || r.Tag != "v1.1.0-rc.1" {
		t.Errorf("pre-release channel picked %+v", r)
	}
	if r := pickRelease(list[:2], false); r != nil {
		t.Errorf("picked %q though there is no release", r.Tag)
	}
}

func TestPickArtifact(t *testing.T) {
	mk := func(branch string, expired bool, d int, sha string) artifact {
		a := artifact{Name: "inaba_nightly_linux_amd64", Expired: expired, Created: time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC)}
		a.Run.Branch, a.Run.SHA, a.Run.Repo, a.Run.HeadRepo = branch, sha, 1, 1
		return a
	}
	fork := mk("main", false, 26, "fork")
	fork.Run.HeadRepo = 2
	list := []artifact{mk("main", false, 20, "old"), mk("ci-tweak", false, 25, "pr"), mk("main", true, 24, "gone"), mk("main", false, 22, "new"), fork}
	if a := pickArtifact(list, "inaba_nightly_linux_amd64"); a == nil || a.Run.SHA != "new" {
		t.Errorf("picked %+v", a)
	}
	if a := pickArtifact(list, "inaba_nightly_darwin_arm64"); a != nil {
		t.Errorf("picked %+v for another platform", a)
	}
}

func TestSumFor(t *testing.T) {
	h := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	list := []byte(h + "  inaba_v1.0.0_linux_amd64.tar.gz\n" + h[:63] + "0 *inaba_v1.0.0_windows_amd64.zip\n")
	if got := sumFor(list, "inaba_v1.0.0_linux_amd64.tar.gz"); got != h {
		t.Errorf("got %q", got)
	}
	if got := sumFor(list, "inaba_v1.0.0_windows_amd64.zip"); got != h[:63]+"0" {
		t.Errorf("binary-mode entry: got %q", got)
	}
	if got := sumFor(list, "inaba_v1.0.0_darwin_arm64.tar.gz"); got != "" {
		t.Errorf("unlisted file: got %q", got)
	}
}

// Install takes the program out of the archive, runs it, and puts it in place.
func TestInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in program is a shell script")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "inaba")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := &Build{Version: "v9.9.9", Archive: "inaba_v9.9.9_" + platform() + ".tar.gz"}
	b.fetch = func(_ context.Context, to string) error {
		f, err := os.Create(filepath.Join(to, b.Archive))
		if err != nil {
			return err
		}
		defer f.Close()
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		for name, body := range map[string]string{
			"inaba_v9.9.9_x/README.md":    "hi",
			"inaba_v9.9.9_x/inaba-server": "#!/bin/sh\necho wrong one\n",
			"inaba_v9.9.9_x/inaba":        "#!/bin/sh\necho inaba version v9.9.9\n",
		} {
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
				return err
			}
			if _, err := tw.Write([]byte(body)); err != nil {
				return err
			}
		}
		if err := tw.Close(); err != nil {
			return err
		}
		return gz.Close()
	}
	said, err := Install(context.Background(), b, "inaba", exe)
	if err != nil {
		t.Fatal(err)
	}
	if said != "inaba version v9.9.9" {
		t.Errorf("the new one said %q", said)
	}
	if got, _ := os.ReadFile(exe); string(got) != "#!/bin/sh\necho inaba version v9.9.9\n" {
		t.Errorf("%s is now %q", exe, got)
	}
	// The server's own update takes the server out of the same archive.
	server := filepath.Join(dir, "inaba-server")
	if said, err := Put(context.Background(), b, Target{Kind: KindBinary, Path: server, Program: "inaba-server"}); err != nil || said != "wrong one" {
		t.Errorf("the server's update said %q (%v)", said, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".inaba.new-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A program that does not run is not put in place.
func TestInstallKeepsOldOnBrokenBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in program is a shell script")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "inaba")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := &Build{Version: "v9.9.9", Archive: "x.tar.gz"}
	b.fetch = func(_ context.Context, to string) error {
		f, _ := os.Create(filepath.Join(to, b.Archive))
		defer f.Close()
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		body := "#!/bin/sh\nexit 3\n"
		_ = tw.WriteHeader(&tar.Header{Name: "d/inaba", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
		_ = tw.Close()
		return gz.Close()
	}
	if _, err := Install(context.Background(), b, "inaba", exe); err == nil {
		t.Fatal("a program that fails --version was installed")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("%s was changed to %q", exe, got)
	}
}

func TestDetect(t *testing.T) {
	was := inContainer
	t.Cleanup(func() { inContainer = was })
	inContainer = func() bool { return false }
	if got := Detect("/usr/local/bin/inaba"); got != (Target{Kind: KindBinary, Path: "/usr/local/bin/inaba"}) {
		t.Errorf("a binary: %+v", got)
	}
	app := Detect("/Applications/Inaba.app/Contents/Helpers/inaba")
	main := Detect("/Applications/Inaba.app/Contents/MacOS/Inaba")
	if runtime.GOOS == "darwin" {
		if app != (Target{Kind: KindApp, Path: "/Applications/Inaba.app"}) || main != app {
			t.Errorf("in the app: %+v %+v", app, main)
		}
	} else if app.Kind != KindBinary {
		t.Errorf("an .app path off a Mac: %+v", app)
	}
	inContainer = func() bool { return true }
	if got := Detect("/usr/local/bin/inaba"); (got.Kind == KindContainer) != (runtime.GOOS == "linux") || (got.Refusal() == "") != (got.Kind != KindContainer) {
		t.Errorf("in a container: %+v %q", got, got.Refusal())
	}
}

// appBuild is a Build whose archive is an app with the identifier id, its CLI saying v9.9.9.
func appBuild(t *testing.T, id string) *Build {
	src := filepath.Join(t.TempDir(), "Inaba.app")
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + id + `</string></dict></plist>`
	for name, body := range map[string]string{
		"Contents/Info.plist":    plist,
		"Contents/MacOS/Inaba":   "#!/bin/sh\n",
		"Contents/Helpers/inaba": "#!/bin/sh\necho inaba version v9.9.9\n",
	} {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A disk image as released: the app beside a link to Applications, which the update leaves be.
	if err := os.Symlink("/Applications", filepath.Join(filepath.Dir(src), "Applications")); err != nil {
		t.Fatal(err)
	}
	b := &Build{Version: "v9.9.9", Archive: "inaba-app_v9.9.9_darwin_universal.dmg", Kind: KindApp}
	b.fetch = func(ctx context.Context, to string) error {
		return exec.CommandContext(ctx, "hdiutil", "create", "-quiet", "-fs", "HFS+", "-volname", "inaba", "-srcfolder", filepath.Dir(src), filepath.Join(to, b.Archive)).Run()
	}
	return b
}

func TestAsset(t *testing.T) {
	if p, plat, ext := asset(KindApp); p+"_v1.0.0_"+plat+ext != "inaba-app_v1.0.0_darwin_universal.dmg" {
		t.Errorf("the app's asset is %s_v1.0.0_%s%s", p, plat, ext)
	}
	if p, plat, ext := asset(KindBinary); p+"_v1.0.0_"+plat+ext != "inaba_v1.0.0_"+runtime.GOOS+"_"+runtime.GOARCH+archiveExt() {
		t.Errorf("the binary's asset is %s_v1.0.0_%s%s", p, plat, ext)
	}
}

func TestInPlace(t *testing.T) {
	if err := inPlace("/private/var/folders/x/T/AppTranslocation/ABC/d/inaba.app"); err != errNotInPlace {
		t.Errorf("a translocated app: %v", err)
	}
	dir := t.TempDir()
	if err := inPlace(filepath.Join(dir, "inaba.app")); err != nil {
		t.Errorf("an app in a folder it can write: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".inaba-update-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	// On the disk image it came on, which is read-only.
	b := appBuild(t, AppID)
	if err := b.fetch(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	mnt := filepath.Join(dir, "mnt")
	if out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mnt, filepath.Join(dir, b.Archive)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	defer exec.Command("hdiutil", "detach", "-force", mnt).Run()
	if err := inPlace(filepath.Join(mnt, "Inaba.app")); err != errNotInPlace {
		t.Errorf("an app on its disk image: %v", err)
	}
}

func TestInstallApp(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Inaba.app is a Mac app")
	}
	bundle := filepath.Join(t.TempDir(), "Inaba.app")
	if err := os.MkdirAll(filepath.Join(bundle, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "Contents", "old"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallApp(context.Background(), appBuild(t, "com.example.other"), bundle); err == nil {
		t.Fatal("put another app in its place")
	}
	if _, err := os.Stat(filepath.Join(bundle, "Contents", "old")); err != nil {
		t.Fatal("the old app is gone after a refused build")
	}
	said, err := InstallApp(context.Background(), appBuild(t, AppID), bundle)
	if err != nil {
		t.Fatal(err)
	}
	if said != "inaba version v9.9.9" {
		t.Errorf("the new one said %q", said)
	}
	if _, err := os.Stat(filepath.Join(bundle, "Contents", "Helpers", "inaba")); err != nil {
		t.Error("the new app is not in place")
	}
	if _, err := os.Stat(filepath.Join(bundle, "Contents", "old")); err == nil {
		t.Error("the old app's files are still there")
	}
	if left, _ := filepath.Glob(bundle + ".*"); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// An app from before it was named Inaba.app is replaced by one that is, also where the disk ignores case.
func TestInstallAppRenames(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Inaba.app is a Mac app")
	}
	for _, old := range []string{"inaba.app", "Inaba.app", "inaba copy.app"} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, old, "Contents"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallApp(context.Background(), appBuild(t, AppID), filepath.Join(dir, old)); err != nil {
			t.Fatal(err)
		}
		want := "Inaba.app"
		if old == "inaba copy.app" {
			want = old // renamed by its owner: their name stays
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 || entries[0].Name() != want {
			t.Errorf("%s became %v, not only %s", old, entries, want)
		}
	}
}
