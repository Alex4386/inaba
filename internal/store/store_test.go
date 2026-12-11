package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/testdir"
)

// Two handles on one file stand in for the server and a CLI command run beside it.
func TestChangesFromAnotherProcessAreSeen(t *testing.T) {
	path := filepath.Join(testdir.New(t), "s.db")
	server, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	u, err := cli.AddLocalUser("ann", "pw1", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.AddLocalUser("ann", "x", false, nil); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate name: %v", err)
	}
	if got, err := server.LocalUser("ann"); err != nil || got.ID != u.ID {
		t.Fatalf("server does not see the CLI's user: %v %v", got, err)
	}

	_, session, _ := server.NewToken(KindSession, u.ID, "", time.Hour)
	_, api, _ := server.NewToken(KindAPI, u.ID, "ci", 0)
	_, expired, _ := server.NewToken(KindSession, u.ID, "", time.Nanosecond)
	time.Sleep(time.Millisecond)
	if _, err := server.LookupToken(expired); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired token: %v", err)
	}
	if _, err := server.LookupToken("inaba_api_wrong"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}

	// A password change signs the account out but keeps its API tokens.
	if _, err := cli.SetPassword("ann", "pw2"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.LookupToken(session); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session after password change: %v", err)
	}
	if _, err := server.LookupToken(api); err != nil {
		t.Fatalf("API token after password change: %v", err)
	}

	h, hostSecret, err := cli.AddHost("laptop", "")
	if err != nil {
		t.Fatal(err)
	}
	// One account must not revoke another's token, and nobody revokes a host secret this way.
	hostToken, _ := server.LookupToken(hostSecret)
	apiToken, _ := server.LookupToken(api)
	if _, err := server.DeleteToken(apiToken.ID, "someone-else"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoking another account's token: %v", err)
	}
	if _, err := server.DeleteToken(hostToken.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoking a host secret as a token: %v", err)
	}

	if err := cli.DeleteHost(h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.LookupToken(hostSecret); !errors.Is(err, ErrNotFound) {
		t.Fatalf("host secret after the host is removed: %v", err)
	}
	if err := cli.DeleteUser(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.LookupToken(api); !errors.Is(err, ErrNotFound) {
		t.Fatalf("API token after its account is removed: %v", err)
	}
}

// A host registered before hosts had owners is shared.
func TestHostFromBeforeOwnersIsShared(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := s.AddHost("old", "")
	if err := s.db.Exec("UPDATE hosts SET owner = NULL WHERE id = ?", h.ID).Error; err != nil {
		t.Fatal(err)
	}
	if hosts, _ := s.HostsFor("someone"); len(hosts) != 1 || hosts[0].Owner != "" {
		t.Fatalf("hosts: %+v", hosts)
	}
}

// A host from before hosts could be restricted has the column NULL: it is open to everyone, as it was.
func TestHostFromBeforeRestrictionIsOpen(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := s.AddHost("old", "")
	if err := s.db.Exec("UPDATE hosts SET restricted = NULL WHERE id = ?", h.ID).Error; err != nil {
		t.Fatal(err)
	}
	if hosts, _ := s.HostsFor("someone"); len(hosts) != 1 {
		t.Fatalf("hosts: %+v", hosts)
	}
	// Restricted, it is its members' alone.
	if err := s.UpdateHost(h.ID, map[string]any{"restricted": true}); err != nil {
		t.Fatal(err)
	}
	if hosts, _ := s.HostsFor("someone"); len(hosts) != 0 {
		t.Fatalf("a restricted host for someone not in it: %+v", hosts)
	}
	_ = s.AddMember(h.ID, "someone")
	if hosts, _ := s.HostsFor("someone"); len(hosts) != 1 {
		t.Fatalf("a restricted host for its member: %+v", hosts)
	}
}

// An account saved before the permissions were split keeps all it could do; one saved
// after gets exactly what it was given, even when that looks like an old list.
func TestPermissionsFromBeforeTheSplitExpand(t *testing.T) {
	old := &User{Permissions: "hosts,projects"}
	if got := old.Granted(); !slices.Equal(got, []string{PermSharedHosts, PermHostSettings, PermHousekeeping, PermProjects, PermThreadsAnywhere, PermAutomations}) {
		t.Fatalf("old: %v", got)
	}
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.AddLocalUser("ann", "pw", false, []string{PermProjects})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ = s.User(u.ID); !slices.Equal(u.Granted(), []string{PermProjects}) {
		t.Fatalf("new: %v", u.Granted())
	}
	if u, _ = s.SetAccess(u.ID, false, nil); len(u.Granted()) != 0 || u.Can(PermThreadsAnywhere) {
		t.Fatalf("cleared: %v", u.Granted())
	}
}

// A transaction that reads before it writes waits for another write rather than failing with
// "database is locked", as revoking a token did while its stream marked it used.
func TestTransactionsWaitForOtherWrites(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range 50 {
		tok, _, err := s.NewToken(KindAPI, "ann", "t", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tok.ID)
	}
	done := make(chan error)
	go func() {
		for _, id := range ids {
			if _, err := s.ExtendToken(id, time.Hour); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for _, id := range ids {
		if _, err := s.DeleteToken(id, "ann"); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Apps' sign-ins made before KindApp were API tokens that expire; opening the store makes them
// apps', and leaves tokens made in settings, which never expire, as they are.
func TestOldAppSignInsBecomeApps(t *testing.T) {
	path := filepath.Join(testdir.New(t), "s.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := s.AddLocalUser("ann", "pw", false, nil)
	app, _, _ := s.NewToken(KindAPI, u.ID, "Inaba Yoke on iPhone", time.Hour)
	script, _, _ := s.NewToken(KindAPI, u.ID, "ci", 0)
	session, _, _ := s.NewToken(KindSession, u.ID, "", time.Hour)
	_ = s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, want := range map[string]string{app.ID: KindApp, script.ID: KindAPI, session.ID: KindSession} {
		if got, err := s.Token(id); err != nil || got.Kind != want {
			t.Errorf("token %s: %v %v, want %s", id, got, err, want)
		}
	}
}

func TestATokenRemembersWhereItWasUsed(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tok, _, err := s.NewSignIn(KindApp, "u", "Inaba Yoke on Pixel", "198.51.100.1", "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute).Truncate(time.Second)
	if err := s.UsedToken(tok.ID, "203.0.113.7", "", at); err != nil {
		t.Fatal(err)
	}
	got, err := s.Token(tok.ID)
	if err != nil || got.CreatedIP != "198.51.100.1" || got.LastIP != "203.0.113.7" || got.LastUsedAt == nil || !got.LastUsedAt.Equal(at) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if ips, err := s.TokenIPs(tok.ID); err != nil || len(ips) != 2 {
		t.Fatalf("history, the address it was made from first: %+v %v", ips, err)
	}
}

// A token's addresses are kept once each, with when first and last seen, the latest maxTokenIPs.
func TestATokenKeepsItsLatestAddresses(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tok, _, _ := s.NewSignIn(KindSession, "u", "", "", "Mozilla/5.0", time.Hour)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i := range maxTokenIPs + 5 {
		if err := s.UsedToken(tok.ID, fmt.Sprintf("203.0.113.%d", i), "", start.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	// The first again: seen last now, first seen as before, and so among the latest.
	if err := s.UsedToken(tok.ID, "203.0.113.5", "", start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	ips, err := s.TokenIPs(tok.ID)
	if err != nil || len(ips) != maxTokenIPs {
		t.Fatalf("kept %d, %v", len(ips), err)
	}
	if ips[0].IP != "203.0.113.5" || !ips[0].FirstSeen.Equal(start.Add(5*time.Second)) || !ips[0].LastSeen.Equal(start.Add(time.Minute)) {
		t.Fatalf("latest: %+v", ips[0])
	}
	if last := ips[len(ips)-1]; last.IP != "203.0.113.6" {
		t.Fatalf("the oldest kept is %+v, not the first after the five dropped", last)
	}
	if got, _ := s.Token(tok.ID); got.Agent != "Mozilla/5.0" {
		t.Fatalf("a use that names no agent dropped it: %q", got.Agent)
	}
}

// A token's addresses go with it, however it goes: revoked, expired and swept, or its account removed.
func TestATokensAddressesGoWithIt(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, _ := s.AddLocalUser("ann", "pw", false, nil)
	other, _ := s.AddLocalUser("bob", "pw", false, nil)
	revoked, _, _ := s.NewSignIn(KindApp, u.ID, "phone", "", "", time.Hour)
	expired, _, _ := s.NewSignIn(KindSession, u.ID, "", "", "", time.Hour)
	removed, _, _ := s.NewSignIn(KindSession, other.ID, "", "", "", time.Hour)
	for _, tok := range []*Token{revoked, expired, removed} {
		if err := s.UsedToken(tok.ID, "203.0.113.1", "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DeleteToken(revoked.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExtendToken(expired.ID, -time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteExpiredTokens(); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(other.ID); err != nil {
		t.Fatal(err)
	}
	// A call let in before its token was revoked records nothing after.
	if err := s.UsedToken(revoked.ID, "203.0.113.2", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := s.db.Model(&TokenIP{}).Count(&left).Error; err != nil || left != 0 {
		t.Fatalf("%d addresses left, %v", left, err)
	}
}

func TestSettingsAreKept(t *testing.T) {
	path := filepath.Join(testdir.New(t), "s.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	type geo struct {
		Enabled bool
		Path    string
	}
	got := geo{Path: "unchanged"}
	if err := s.Setting("geoip", &got); err != nil || got.Path != "unchanged" {
		t.Fatalf("an unset setting: %+v %v", got, err)
	}
	if err := s.SetSetting("geoip", geo{Enabled: true, Path: "/a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting("geoip", geo{Enabled: true, Path: "/b"}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got = geo{}
	if err := s.Setting("geoip", &got); err != nil || got != (geo{Enabled: true, Path: "/b"}) {
		t.Fatalf("got %+v %v", got, err)
	}
}
