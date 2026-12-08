package browser

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"connectrpc.com/connect/v2"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

// settingsTable keeps the host's browser settings.
const settingsTable = "browser_settings"

const (
	maxFlags    = 32
	maxFlagLen  = 1024
	maxProjects = 256
	// projectKey prefixes the key of a browser a project's threads share; thread keys are thread ids.
	projectKey = "project-"
	// profileKey prefixes the key of a named profile's browser, which projects naming it share.
	profileKey = "profile-"
)

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

var flagName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// reserved are the switches inaba sets to drive the browser; changing them would cut it off.
var reserved = []string{"user-data-dir", "remote-debugging-"}

func loadSettings(db *gorm.DB) (*inabav1.BrowserSettings, error) {
	set := &inabav1.BrowserSettings{}
	if _, err := module.LoadSettings(db, settingsTable, set); err != nil {
		return nil, err
	}
	return set, nil
}

func (s *service) GetBrowserSettings(ctx context.Context, _ *inabav1.GetBrowserSettingsRequest) (*inabav1.BrowserSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	set := proto.Clone(s.settings).(*inabav1.BrowserSettings)
	s.mu.Unlock()
	set.ChromeInUse, _ = s.chrome()
	set.Profiles = s.profiles(set)
	return set, nil
}

func (s *service) SaveBrowserSettings(ctx context.Context, req *inabav1.BrowserSettings) (*inabav1.BrowserSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	set := proto.Clone(req).(*inabav1.BrowserSettings)
	if set.Defaults == nil {
		set.Defaults = &inabav1.BrowserProfile{}
	}
	if len(set.Projects) > maxProjects {
		return nil, connect.NewError(connect.CodeInvalidArgument, "settings for at most "+strconv.Itoa(maxProjects)+" projects")
	}
	if err := cleanProfile(set.Defaults); err != nil {
		return nil, err
	}
	// Each project has its own profile, or picks a named one: the host no longer sets one for all.
	set.Defaults.Sharing, set.Defaults.Profile = inabav1.BrowserSharing_BROWSER_SHARING_UNSPECIFIED, ""
	set.ChromeInUse = ""
	if err := checkChrome(set); err != nil {
		return nil, err
	}
	for id, p := range set.Projects {
		if id == "" || len(id) > 64 || p == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a project's settings need its id")
		}
		if err := cleanProfile(p); err != nil {
			return nil, err
		}
		p.Sharing = inabav1.BrowserSharing_BROWSER_SHARING_UNSPECIFIED
		// A project left with nothing of its own takes the host's settings; no need to keep it.
		if len(p.Flags) == 0 && p.Profile == "" {
			delete(set.Projects, id)
		}
	}
	s.mu.Lock()
	if err := module.SaveSettings(s.db, settingsTable, set); err != nil {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodeInternal, "could not save the browser settings: "+err.Error())
	}
	s.settings = set
	s.mu.Unlock()
	out := proto.Clone(set).(*inabav1.BrowserSettings)
	out.ChromeInUse, _ = s.chrome()
	out.Profiles = s.profiles(out)
	return out, nil
}

// profiles are the named profiles kept on disk and those the settings name.
func (s *service) profiles(set *inabav1.BrowserSettings) []string {
	names := map[string]bool{}
	if entries, err := os.ReadDir(s.dir); err == nil {
		for _, e := range entries {
			if name, ok := strings.CutPrefix(e.Name(), profileKey); ok && e.IsDir() {
				names[name] = true
			}
		}
	}
	for _, p := range append([]*inabav1.BrowserProfile{set.GetDefaults()}, slices.Collect(maps.Values(set.GetProjects()))...) {
		if p.GetProfile() != "" {
			names[p.GetProfile()] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func (s *service) DeleteBrowserProfile(ctx context.Context, req *inabav1.DeleteBrowserProfileRequest) (*inabav1.BrowserSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	var key string
	switch {
	case req.ProjectId != "" && req.Profile == "" && len(req.ProjectId) <= 64 && filepath.IsLocal(req.ProjectId):
		key = projectKey + req.ProjectId
	case req.ProjectId == "" && profileName.MatchString(req.Profile):
		key = profileKey + req.Profile
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "name one project or one profile")
	}
	s.mu.Lock()
	if s.starting[key] != nil {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodeUnavailable, "its browser is starting; try again in a moment")
	}
	in := s.browsers[key]
	delete(s.browsers, key)
	for thread, k := range s.keyOf {
		if k == key {
			delete(s.keyOf, thread)
		}
	}
	s.mu.Unlock()
	if in != nil {
		in.close()
	}
	if err := removeProfile(filepath.Join(s.dir, key)); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not delete the profile: "+err.Error())
	}
	slog.Info("browser profile deleted", "browser", key)
	// The projects that picked it go back to their own, rather than making it again, empty.
	if req.Profile != "" {
		s.mu.Lock()
		set := proto.Clone(s.settings).(*inabav1.BrowserSettings)
		for id, p := range set.Projects {
			if p.Profile == req.Profile {
				p.Profile = ""
				if len(p.Flags) == 0 {
					delete(set.Projects, id)
				}
			}
		}
		err := module.SaveSettings(s.db, settingsTable, set)
		if err == nil {
			s.settings = set
		}
		s.mu.Unlock()
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, "could not save the browser settings: "+err.Error())
		}
	}
	return s.GetBrowserSettings(ctx, &inabav1.GetBrowserSettingsRequest{})
}

func (s *service) CreateBrowserProfile(ctx context.Context, req *inabav1.CreateBrowserProfileRequest) (*inabav1.BrowserSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	if !profileName.MatchString(req.Profile) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a profile's name is lowercase letters, digits, - and _, up to 40: "+req.Profile)
	}
	dir := filepath.Join(s.dir, profileKey+req.Profile)
	if _, err := os.Stat(dir); err == nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, "there is a profile named "+req.Profile+" already")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not make the profile: "+err.Error())
	}
	return s.GetBrowserSettings(ctx, &inabav1.GetBrowserSettingsRequest{})
}

// checkChrome makes sure a browser set by path is a program that is there, before any browser tries to start it.
func checkChrome(set *inabav1.BrowserSettings) error {
	set.ChromePath = strings.TrimSpace(set.ChromePath)
	p := set.ChromePath
	if p == "" {
		return nil
	}
	if !filepath.IsAbs(p) || len(p) > 4096 || strings.ContainsFunc(p, unicode.IsControl) {
		return connect.NewError(connect.CodeInvalidArgument, "the browser's path must be a whole path, such as /usr/bin/google-chrome")
	}
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0) {
		return connect.NewError(connect.CodeInvalidArgument, "no program at "+p)
	}
	return nil
}

// cleanProfile checks a profile's name and flags, and writes the flags the one way: no leading dashes, no blanks.
func cleanProfile(p *inabav1.BrowserProfile) error {
	if p.Profile = strings.TrimSpace(p.Profile); p.Profile != "" && !profileName.MatchString(p.Profile) {
		return connect.NewError(connect.CodeInvalidArgument, "a profile's name is lowercase letters, digits, - and _, up to 40: "+p.Profile)
	}
	var out []string
	for _, f := range p.Flags {
		f = strings.TrimLeft(strings.TrimSpace(f), "-")
		if f == "" {
			continue
		}
		name, value, _ := strings.Cut(f, "=")
		if !flagName.MatchString(name) {
			return connect.NewError(connect.CodeInvalidArgument, "not a Chrome switch: "+f)
		}
		for _, r := range reserved {
			if name == r || (strings.HasSuffix(r, "-") && strings.HasPrefix(name, r)) {
				return connect.NewError(connect.CodeInvalidArgument, "inaba sets --"+name+" itself, to drive the browser")
			}
		}
		if len(f) > maxFlagLen || strings.ContainsFunc(value, unicode.IsControl) {
			return connect.NewError(connect.CodeInvalidArgument, "a switch's value is one line of at most "+strconv.Itoa(maxFlagLen)+" characters")
		}
		out = append(out, f)
	}
	if len(out) > maxFlags {
		return connect.NewError(connect.CodeInvalidArgument, "at most "+strconv.Itoa(maxFlags)+" switches")
	}
	p.Flags = out
	return nil
}

// plan is how a thread's browser starts: which browser it is, by key, and its switches.
type plan struct {
	key   string
	flags []string
}

// planFor works out the thread's browser from the host's settings and its project's. Called with s.mu held.
func (s *service) planFor(t *inabav1.Thread) plan {
	def := s.settings.GetDefaults()
	proj := s.settings.GetProjects()[t.ProjectId]
	p := plan{key: t.Id, flags: mergeFlags(def.GetFlags(), proj.GetFlags())}
	switch {
	// The named profile the project picked, shared with every project that picks it.
	case proj.GetProfile() != "":
		p.key = profileKey + proj.GetProfile()
	// Else the project's own, so a login made in one of its threads is there for the next. A thread outside
	// any project has one of its own.
	case t.ProjectId != "":
		p.key = projectKey + t.ProjectId
	}
	return p
}

// mergeFlags puts the project's switches after the host's, a project's replacing the host's of the same name.
func mergeFlags(host, project []string) []string {
	mine := map[string]bool{}
	for _, f := range project {
		name, _, _ := strings.Cut(f, "=")
		mine[name] = true
	}
	var out []string
	for _, f := range host {
		if name, _, _ := strings.Cut(f, "="); !mine[name] {
			out = append(out, f)
		}
	}
	return append(out, project...)
}

// withFlags sets the switches on a launcher, after its own, so they win.
func withFlags(l *launcher.Launcher, switches []string) *launcher.Launcher {
	for _, f := range switches {
		name, value, hasValue := strings.Cut(f, "=")
		if hasValue {
			l = l.Set(flags.Flag(name), value)
		} else {
			l = l.Set(flags.Flag(name))
		}
	}
	return l
}
