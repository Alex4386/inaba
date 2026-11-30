package browser

import (
	"connectrpc.com/connect/v2"

	"os"
	"path/filepath"
	"slices"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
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

	// A named profile: a project's own first, else the host's, for every thread; per thread stays per thread.
	s.settings.Defaults.Profile = "main"
	s.settings.Projects["w"] = &inabav1.BrowserProfile{Profile: "work"}
	s.settings.Projects["solo"] = &inabav1.BrowserProfile{Sharing: inabav1.BrowserSharing_BROWSER_SHARING_THREAD}
	for _, c := range []struct{ thread, project, key string }{
		{"t4", "w", "profile-work"},
		{"t5", "q", "profile-main"},
		{"t6", "", "profile-main"},
		{"t7", "solo", "t7"},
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
