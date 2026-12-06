package browser

import (
	"context"

	"connectrpc.com/connect/v2"

	"os"
	"path/filepath"
	"slices"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

func TestCleanProfile(t *testing.T) {
	p := &inabav1.BrowserProfile{Flags: []string{" --lang=ko ", "", "disable-gpu"}}
	if err := cleanProfile(p); err != nil || !slices.Equal(p.Flags, []string{"lang=ko", "disable-gpu"}) {
		t.Fatalf("cleaned: %v %v", p.Flags, err)
	}
	for _, bad := range []string{"user-data-dir=/tmp/x", "--remote-debugging-port=9222", "Bad Name", "proxy-server=a\nb"} {
		if err := cleanProfile(&inabav1.BrowserProfile{Flags: []string{bad}}); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestPlanFor(t *testing.T) {
	s := &service{settings: &inabav1.BrowserSettings{
		Defaults: &inabav1.BrowserProfile{Flags: []string{"lang=en", "disable-gpu"}},
		Projects: map[string]*inabav1.BrowserProfile{"p": {Sharing: inabav1.BrowserSharing_BROWSER_SHARING_PROJECT, Flags: []string{"lang=ko"}}},
	}}
	got := s.planFor(&inabav1.Thread{Id: "t1", ProjectId: "p"})
	if got.key != "project-p" || !slices.Equal(got.flags, []string{"disable-gpu", "lang=ko"}) {
		t.Fatalf("a sharing project's thread: %+v", got)
	}
	// Unset, a project's threads share its browser, so logins are kept.
	if got := s.planFor(&inabav1.Thread{Id: "t2", ProjectId: "q"}); got.key != "project-q" || !slices.Equal(got.flags, []string{"lang=en", "disable-gpu"}) {
		t.Fatalf("another project's thread: %+v", got)
	}
	if got := s.planFor(&inabav1.Thread{Id: "t3"}); got.key != "t3" {
		t.Fatalf("a thread outside projects: %+v", got)
	}

	// A project's named profile; the host's old sharing and profile for all no longer count.
	s.settings.Defaults.Profile = "main"
	s.settings.Defaults.Sharing = inabav1.BrowserSharing_BROWSER_SHARING_THREAD
	s.settings.Projects["w"] = &inabav1.BrowserProfile{Profile: "work"}
	s.settings.Projects["solo"] = &inabav1.BrowserProfile{Sharing: inabav1.BrowserSharing_BROWSER_SHARING_THREAD}
	for _, c := range []struct{ thread, project, key string }{
		{"t4", "w", "profile-work"},
		{"t5", "q", "project-q"},
		{"t6", "", "t6"},
		{"t7", "solo", "project-solo"},
		{"t8", "p", "project-p"},
	} {
		if got := s.planFor(&inabav1.Thread{Id: c.thread, ProjectId: c.project}); got.key != c.key {
			t.Errorf("%s in %q: %s, want %s", c.thread, c.project, got.key, c.key)
		}
	}
	if err := cleanProfile(&inabav1.BrowserProfile{Profile: "../x"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a profile name out of the folder: %v", err)
	}
}

// A browser set by path must be a program that is there; one set is the one that runs.
func TestChromePath(t *testing.T) {
	prog := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"chrome", "/no/such/chrome", t.TempDir()} {
		if err := checkChrome(&inabav1.BrowserSettings{ChromePath: bad}); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	set := &inabav1.BrowserSettings{ChromePath: " " + prog + " "}
	if err := checkChrome(set); err != nil || set.ChromePath != prog {
		t.Fatalf("a program: %q %v", set.ChromePath, err)
	}
	if bin, err := (&service{settings: set}).chrome(); err != nil || bin != prog {
		t.Fatalf("runs %q %v", bin, err)
	}
}

// A named profile is made empty for projects to pick, once; deleting it takes it off the projects that picked it.
func TestNamedProfiles(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	s := &service{dir: t.TempDir(), settings: &inabav1.BrowserSettings{Projects: map[string]*inabav1.BrowserProfile{
		"a": {Profile: "work"},
		"b": {Profile: "work", Flags: []string{"lang=ko"}},
		"c": {Profile: "home"},
	}}, browsers: map[string]*instance{}, keyOf: map[string]string{}, starting: map[string]chan struct{}{}}
	got, err := s.CreateBrowserProfile(ctx, &inabav1.CreateBrowserProfileRequest{Profile: "work"})
	if err != nil || !slices.Contains(got.Profiles, "work") {
		t.Fatalf("made: %v %v", got.GetProfiles(), err)
	}
	if _, err := s.CreateBrowserProfile(ctx, &inabav1.CreateBrowserProfileRequest{Profile: "work"}); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Errorf("made twice: %v", err)
	}
	if _, err := s.CreateBrowserProfile(ctx, &inabav1.CreateBrowserProfileRequest{Profile: "../x"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a name out of the folder: %v", err)
	}
	got, err = s.DeleteBrowserProfile(ctx, &inabav1.DeleteBrowserProfileRequest{Profile: "work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Projects["a"]; ok || got.Projects["b"].GetProfile() != "" || !slices.Equal(got.Projects["b"].GetFlags(), []string{"lang=ko"}) || got.Projects["c"].GetProfile() != "home" {
		t.Fatalf("after deleting: %v", got.Projects)
	}
}
