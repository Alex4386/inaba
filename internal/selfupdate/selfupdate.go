// Package selfupdate replaces the running inaba with a newer build from GitHub: a release
// or prerelease from the repository's releases, or the last nightly build, which is an
// Actions artifact and so is fetched with the gh CLI. What is replaced follows how inaba
// was installed: the binary, or on a Mac the whole Inaba.app it runs in; one in a container
// is updated by pulling its image instead.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Alex4386/inaba/internal/desktophelper"
)

// Repo is where builds come from.
const Repo = "Alex4386/inaba"

// Channels, in the order of how much they are trusted.
const (
	Release    = "release"
	PreRelease = "pre-release"
	Nightly    = "nightly"
)

// Channels are the names --channel takes.
var Channels = []string{Release, PreRelease, Nightly}

// ChannelOf is the channel a version came from: nightly builds say nightly-…, a tag
// with a dash (v1.2.0-rc.1) is a prerelease, and anything else follows releases.
func ChannelOf(version string) string {
	switch {
	case strings.HasPrefix(version, "nightly-"):
		return Nightly
	case strings.HasPrefix(version, "v") && strings.Contains(version, "-"):
		return PreRelease
	}
	return Release
}

// How inaba was installed, which decides what an update replaces.
const (
	// A binary of its own, as the archives and ezmode put it: the binary is replaced.
	KindBinary = "binary"
	// Inaba.app on a Mac, the host in it or the CLI inside it: the whole app is replaced.
	KindApp = "app"
	// In a container, whose image is what is updated.
	KindContainer = "container"
)

// AppID is Inaba.app's bundle identifier, which an app build must have to replace it.
// shortcut: it was me.alex4386.inaba, and an app that old refuses a build with this one: it is
// installed again by hand, once.
const AppID = "me.alex4386.inaba.client"

// Target is what an update replaces: the binary, or the app bundle.
type Target struct {
	Kind string
	Path string
	// Program is the binary's name in the archives; empty is inaba.
	Program string
}

// inContainer reports whether this process runs in a container; a seam for tests.
var inContainer = func() bool {
	for _, p := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// Detect is what an update of the program at exe replaces.
func Detect(exe string) Target {
	if runtime.GOOS == "darwin" {
		if i := strings.Index(exe, ".app/Contents/"); i >= 0 {
			return Target{Kind: KindApp, Path: exe[:i+len(".app")]}
		}
	}
	if runtime.GOOS == "linux" && inContainer() {
		return Target{Kind: KindContainer, Path: exe}
	}
	return Target{Kind: KindBinary, Path: exe}
}

// Here is what an update of the running program replaces.
func Here() (Target, error) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	return Detect(exe), err
}

// Refusal is why the target is not updated in place, or "" when it is.
func (t Target) Refusal() string {
	if t.Kind == KindContainer {
		name := cmp.Or(t.Program, "inaba")
		return "this " + name + " runs in a container: pull its newer image (ghcr.io/alex4386/" + name + ") and start the container again instead"
	}
	return ""
}

// asset is the parts of the archive names a target's builds have: prefix_<label>_plat ext.
// Inaba.app is one disk image for both kinds of Mac.
func asset(kind string) (prefix, plat, ext string) {
	if kind == KindApp {
		return "inaba-app", "darwin_universal", ".dmg"
	}
	return "inaba", platform(), archiveExt()
}

// Build is one build a channel offers for this platform.
type Build struct {
	// Version is what the build will say with --version: the tag, or for a nightly the
	// commit it was built from, which is all a nightly's version is known by beforehand.
	Version string
	// Commit is the nightly's full commit; empty for releases.
	Commit string
	// Archive is the file's name, and fetch writes it into a folder.
	Archive string
	// Kind is the kind of installation it is a build for.
	Kind  string
	fetch func(ctx context.Context, dir string) error
	sum   string // the archive's SHA-256, when the release lists one
}

// Current says whether the running version is this build.
func (b *Build) Current(version string) bool {
	if b.Commit != "" {
		// nightly-20261126-3eb4834: the last part is the commit.
		i := strings.LastIndexByte(version, '-')
		return strings.HasPrefix(version, "nightly-") && i > 0 && len(version)-i > 4 && strings.HasPrefix(b.Commit, version[i+1:])
	}
	return version == b.Version
}

func platform() string {
	return runtime.GOOS + "_" + runtime.GOARCH
}

func archiveExt() string {
	if runtime.GOOS == "windows" {
		return ".zip"
	}
	return ".tar.gz"
}

// Latest finds the newest build of the channel for this platform and kind of installation.
func Latest(ctx context.Context, channel, kind string) (*Build, error) {
	if kind == KindContainer {
		return nil, errors.New(Target{Kind: kind}.Refusal())
	}
	if kind == KindApp && runtime.GOOS != "darwin" {
		return nil, errors.New("Inaba.app is a Mac app")
	}
	var b *Build
	var err error
	switch channel {
	case Release, PreRelease:
		b, err = latestRelease(ctx, channel == PreRelease, kind)
	case Nightly:
		b, err = latestNightly(ctx, kind)
	default:
		return nil, fmt.Errorf("no channel %q: it is one of %s", channel, strings.Join(Channels, ", "))
	}
	if b != nil {
		b.Kind = cmp.Or(kind, KindBinary)
	}
	return b, err
}

// Put installs the build in place of the target, as its kind is installed.
func Put(ctx context.Context, b *Build, t Target) (said string, err error) {
	switch t.Kind {
	case KindApp:
		return InstallApp(ctx, b, t.Path)
	case KindContainer:
		return "", errors.New(t.Refusal())
	}
	program := cmp.Or(t.Program, "inaba")
	said, err = Install(ctx, b, program, t.Path)
	if err == nil && program == "inaba" && (runtime.GOOS == "windows" || runtime.GOOS == "linux") {
		// Beside inaba. On Windows it is staged there: the service in Program Files takes it only when
		// an administrator allows it from the desktop settings, never by itself. On Linux the host runs
		// it from there, as the user, the next time it starts it.
		// shortcut: the build is downloaded a second time for it; fetch once if updates get slow.
		name := desktophelper.Name
		if runtime.GOOS == "windows" {
			name = desktophelper.Exe
		}
		helper := filepath.Join(filepath.Dir(t.Path), name)
		if _, herr := Install(ctx, b, desktophelper.Name, helper); herr != nil && !errors.Is(herr, errNotInArchive) {
			said += "\n(" + name + " was not updated: " + herr.Error() + ")"
		}
	}
	return said, err
}

// release is the part of GitHub's release that matters here.
type release struct {
	Tag        string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// pickRelease is the newest release, prereleases too when pre is set. GitHub lists
// them by creation, which is not always the order they came out in.
func pickRelease(list []release, pre bool) *release {
	list = slices.DeleteFunc(slices.Clone(list), func(r release) bool { return r.Draft || r.Prerelease && !pre })
	if len(list) == 0 {
		return nil
	}
	r := slices.MaxFunc(list, func(a, b release) int { return a.Published.Compare(b.Published) })
	return &r
}

var client = &http.Client{Timeout: 5 * time.Minute}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "inaba-update")
	if strings.HasPrefix(url, "https://api.github.com/") {
		req.Header.Set("Accept", "application/vnd.github+json")
		// Releases are public; a token only lifts the rate limit.
		if t := cmp.Or(os.Getenv("GH_TOKEN"), os.Getenv("GITHUB_TOKEN")); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("GitHub answered %s for %s", res.Status, url)
	}
	return res, nil
}

func latestRelease(ctx context.Context, pre bool, kind string) (*Build, error) {
	res, err := get(ctx, "https://api.github.com/repos/"+Repo+"/releases?per_page=50")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var list []release
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("reading the releases: %w", err)
	}
	r := pickRelease(list, pre)
	if r == nil {
		if !pre && pickRelease(list, true) != nil {
			return nil, errors.New("there is no release yet, only prereleases: try --channel=pre-release")
		}
		return nil, errors.New("there are no releases yet")
	}
	prefix, plat, ext := asset(kind)
	name := prefix + "_" + r.Tag + "_" + plat + ext
	var url, sums string
	for _, a := range r.Assets {
		switch a.Name {
		case name:
			url = a.URL
		case "SHA256SUMS":
			sums = a.URL
		}
	}
	if url == "" {
		return nil, fmt.Errorf("release %s has no %s build for %s/%s", r.Tag, prefix, runtime.GOOS, runtime.GOARCH)
	}
	b := &Build{Version: r.Tag, Archive: name}
	// shortcut: SHA256SUMS is unsigned and comes from the same release, so this catches a corrupt
	// download, not a tampered release; upgrade by signing SHA256SUMS (minisign/cosign) with an embedded key.
	b.fetch = func(ctx context.Context, dir string) error {
		if sums == "" {
			return fmt.Errorf("release %s has no SHA256SUMS to check the download against", r.Tag)
		}
		list, err := fetchBytes(ctx, sums)
		if err != nil {
			return err
		}
		if b.sum = sumFor(list, name); b.sum == "" {
			return fmt.Errorf("SHA256SUMS of %s does not list %s", r.Tag, name)
		}
		data, err := fetchBytes(ctx, url)
		if err != nil {
			return err
		}
		if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != b.sum {
			return fmt.Errorf("%s does not match its SHA256SUMS entry; nothing was changed", name)
		}
		return os.WriteFile(filepath.Join(dir, name), data, 0o600)
	}
	return b, nil
}

func fetchBytes(ctx context.Context, url string) ([]byte, error) {
	res, err := get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	// The archives are some tens of megabytes; this only stops a runaway download.
	return io.ReadAll(io.LimitReader(res.Body, 1<<30))
}

// sumFor finds name's hash in a sha256sum listing.
func sumFor(list []byte, name string) string {
	for _, line := range strings.Split(string(list), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// artifact is the part of GitHub's Actions artifact that matters here.
type artifact struct {
	Name    string    `json:"name"`
	Expired bool      `json:"expired"`
	Created time.Time `json:"created_at"`
	Run     struct {
		ID       int64  `json:"id"`
		Repo     int64  `json:"repository_id"`
		HeadRepo int64  `json:"head_repository_id"`
		Branch   string `json:"head_branch"`
		SHA      string `json:"head_sha"`
	} `json:"workflow_run"`
}

// pickArtifact is the newest artifact still there that was built from this repo's main:
// a fork's main has the same branch name, so the run's head repository must be this one.
func pickArtifact(list []artifact, name string) *artifact {
	list = slices.DeleteFunc(slices.Clone(list), func(a artifact) bool {
		return a.Name != name || a.Expired || a.Run.Branch != "main" || a.Run.HeadRepo == 0 || a.Run.HeadRepo != a.Run.Repo
	})
	if len(list) == 0 {
		return nil
	}
	a := slices.MaxFunc(list, func(a, b artifact) int { return a.Created.Compare(b.Created) })
	return &a
}

func latestNightly(ctx context.Context, kind string) (*Build, error) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return nil, errors.New("nightly builds are GitHub Actions artifacts, which only signed-in users can download: install the gh CLI (https://cli.github.com) and run gh auth login")
	}
	prefix, plat, ext := asset(kind)
	name := prefix + "_nightly_" + plat
	out, err := exec.CommandContext(ctx, gh, "api", "repos/"+Repo+"/actions/artifacts?per_page=100&name="+name).Output()
	if err != nil {
		return nil, ghError("listing the nightly builds", err)
	}
	var list struct {
		Artifacts []artifact `json:"artifacts"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("reading the nightly builds: %w", err)
	}
	a := pickArtifact(list.Artifacts, name)
	if a == nil {
		return nil, fmt.Errorf("there is no nightly %s build for %s/%s right now (they expire after 90 days)", prefix, runtime.GOOS, runtime.GOARCH)
	}
	b := &Build{Version: "nightly " + a.Run.SHA[:min(7, len(a.Run.SHA))], Commit: a.Run.SHA, Archive: name + ext}
	b.fetch = func(ctx context.Context, dir string) error {
		// gh unpacks the artifact's zip, which holds the archive the build made.
		cmd := exec.CommandContext(ctx, gh, "run", "download", fmt.Sprint(a.Run.ID), "-R", Repo, "-n", name, "-D", dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			return ghError("downloading the nightly build", fmt.Errorf("%w: %s", err, bytes.TrimSpace(out)))
		}
		return nil
	}
	return b, nil
}

func ghError(doing string, err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	return fmt.Errorf("%s with gh: %w (is gh signed in? gh auth status)", doing, err)
}

// Install downloads the build, takes the program named name out of it, checks that it
// runs, and puts it in place of exe. On Windows, where a running program cannot be
// replaced, the old one is left beside it as name.old and removed next time.
func Install(ctx context.Context, b *Build, name, exe string) (said string, err error) {
	dir := filepath.Dir(exe)
	if runtime.GOOS == "windows" {
		name += ".exe"
		_ = os.Remove(exe + ".old")
	}
	tmp, err := os.MkdirTemp("", "inaba-update-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := b.fetch(ctx, tmp); err != nil {
		return "", err
	}
	archive, err := os.Open(filepath.Join(tmp, b.Archive))
	if err != nil {
		return "", fmt.Errorf("the download has no %s: %w", b.Archive, err)
	}
	defer archive.Close()
	// Beside the old one, so the swap is a rename on the same disk.
	next, err := os.CreateTemp(dir, "."+name+".new-*")
	if err != nil {
		return "", fmt.Errorf("cannot write next to %s (%w); run it as a user who can", exe, err)
	}
	defer os.Remove(next.Name())
	if strings.HasSuffix(b.Archive, ".zip") {
		err = fromZip(archive, name, next)
	} else {
		err = fromTarGz(archive, name, next)
	}
	if cerr := next.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if err := os.Chmod(next.Name(), 0o755); err != nil {
		return "", err
	}
	out, err := exec.CommandContext(ctx, next.Name(), "--version").Output()
	if err != nil {
		return "", fmt.Errorf("the new %s does not run here (%w); nothing was changed", name, err)
	}
	said = strings.TrimSpace(string(out))
	if runtime.GOOS == "windows" {
		// One not there yet (the desktop helper, new in an update) has nothing to move aside.
		had := true
		if err := os.Rename(exe, exe+".old"); errors.Is(err, os.ErrNotExist) {
			had = false
		} else if err != nil {
			return "", err
		}
		if err := os.Rename(next.Name(), exe); err != nil {
			if had {
				_ = os.Rename(exe+".old", exe)
			}
			return "", err
		}
		return said, nil
	}
	return said, os.Rename(next.Name(), exe)
}

// errNotInArchive is a program the archive lacks, as releases from before the desktop helper do.
var errNotInArchive = errors.New("the archive has no")

// The archives hold one folder, inaba_<label>_<os>_<arch>, with the programs in it.
func inArchive(entry, name string) bool {
	entry = strings.TrimPrefix(entry, "./")
	return path.Base(entry) == name && strings.Count(strings.TrimSuffix(entry, "/"), "/") <= 1
}

func fromTarGz(r io.Reader, name string, w io.Writer) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return fmt.Errorf("%w %s", errNotInArchive, name)
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeReg && inArchive(h.Name, name) {
			_, err = io.Copy(w, io.LimitReader(t, 1<<30))
			return err
		}
	}
}

func fromZip(f *os.File, name string, w io.Writer) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, fi.Size())
	if err != nil {
		return err
	}
	for _, e := range z.File {
		if !e.FileInfo().IsDir() && inArchive(e.Name, name) {
			rc, err := e.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			_, err = io.Copy(w, io.LimitReader(rc, 1<<30))
			return err
		}
	}
	return fmt.Errorf("%w %s", errNotInArchive, name)
}

// errNotInPlace is why an app opened where it was downloaded, or on its disk image, is not updated.
var errNotInPlace = errors.New("Move Inaba to Applications to update it.")

// inPlace is whether the app at bundle can be replaced where it is: macOS runs an app opened from
// Downloads off a read-only copy (App Translocation), and the disk image it came on is read-only.
func inPlace(bundle string) error {
	if strings.Contains(bundle, "/AppTranslocation/") {
		return errNotInPlace
	}
	probe, err := os.MkdirTemp(filepath.Dir(bundle), ".inaba-update-")
	if errors.Is(err, syscall.EROFS) {
		return errNotInPlace
	}
	if err == nil {
		_ = os.Remove(probe)
	}
	return nil
}

// InstallApp downloads an Inaba.app build, checks that it is Inaba.app and that its CLI runs,
// and puts it in place of the app at bundle. The running app keeps running from memory; it
// is the next launch that runs the new one.
func InstallApp(ctx context.Context, b *Build, bundle string) (said string, err error) {
	if err := inPlace(bundle); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "inaba-update-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := b.fetch(ctx, tmp); err != nil {
		return "", err
	}
	// The disk image is opened read-only and out of Finder's sight, and closed once the app is copied out.
	out := filepath.Join(tmp, "mnt")
	if msg, err := exec.CommandContext(ctx, "hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", out, filepath.Join(tmp, b.Archive)).CombinedOutput(); err != nil {
		return "", fmt.Errorf("could not open %s: %w: %s", b.Archive, err, bytes.TrimSpace(msg))
	}
	// Not the request's context: the image is closed even when the update was called off.
	defer exec.Command("hdiutil", "detach", "-force", out).Run()
	apps, _ := filepath.Glob(filepath.Join(out, "*.app"))
	if len(apps) != 1 {
		return "", fmt.Errorf("%s holds no app; nothing was changed", b.Archive)
	}
	app := apps[0]
	id, err := exec.CommandContext(ctx, "plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil || strings.TrimSpace(string(id)) != AppID {
		return "", fmt.Errorf("%s is not Inaba.app (%s); nothing was changed", b.Archive, strings.TrimSpace(string(id)))
	}
	ran, err := exec.CommandContext(ctx, filepath.Join(app, "Contents", "Helpers", "inaba"), "--version").Output()
	if err != nil {
		return "", fmt.Errorf("the new app's inaba does not run here (%w); nothing was changed", err)
	}
	said = strings.TrimSpace(string(ran))
	// An app from before it was named Inaba.app takes the new one's name; one renamed otherwise keeps its own.
	// The swap below renames through a temporary name, so this works where case is all that differs, as on
	// a Mac's usual case-insensitive disk.
	dest := bundle
	if strings.EqualFold(filepath.Base(bundle), filepath.Base(app)) {
		dest = filepath.Join(filepath.Dir(bundle), filepath.Base(app))
	}
	// Copied beside the old one first, so the swap is two renames on one disk.
	next, old := bundle+".new", bundle+".old"
	_ = os.RemoveAll(next)
	_ = os.RemoveAll(old)
	if msg, err := exec.CommandContext(ctx, "ditto", app, next).CombinedOutput(); err != nil {
		_ = os.RemoveAll(next)
		return "", fmt.Errorf("cannot write next to %s (%w: %s); run it as a user who can", bundle, err, bytes.TrimSpace(msg))
	}
	if err := os.Rename(bundle, old); err != nil {
		_ = os.RemoveAll(next)
		return "", err
	}
	if err := os.Rename(next, dest); err != nil {
		_ = os.Rename(old, bundle)
		return "", err
	}
	_ = os.RemoveAll(old)
	return said, nil
}
