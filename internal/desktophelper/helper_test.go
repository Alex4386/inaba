package desktophelper

import (
	"strings"
	"testing"
	"time"
)

func TestValidSID(t *testing.T) {
	for s, ok := range map[string]bool{
		"S-1-5-18": true, "S-1-5-21-1004336348-1177238915-682003330-1001": true,
		"": false, "S-1-5": false, "S-1-5-18)(A;;GA;;;WD": false, "s-1-5-18": false, "S-1-5-18 ": false,
	} {
		if ValidSID(s) != ok {
			t.Errorf("ValidSID(%q) = %v", s, !ok)
		}
	}
}

func TestPipeSDDL(t *testing.T) {
	got := PipeSDDL("S-1-5-21-1-2-3-1001")
	for _, want := range []string{"O:SY", "D:P", "(A;;GA;;;SY)", "(A;;GRGW;;;S-1-5-21-1-2-3-1001)", "S:(ML;;NW;;;ME)"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %s", got, want)
		}
	}
	if strings.Contains(got, ";;;WD)") || strings.Contains(got, ";;;AU)") || strings.Contains(got, ";;;BU)") {
		t.Errorf("%s lets others in", got)
	}
}

func TestGrant(t *testing.T) {
	const sid = "S-1-5-21-1-2-3-1001"
	const ace = "(A;;CCLCRPWPRC;;;" + sid + ")"
	base := "D:(D;;CC;;;S-1-5-7)(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)"
	for _, c := range []struct{ in, want string }{
		{base, base + ace},
		{base + "S:(AU;FA;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;WD)", base + ace + "S:(AU;FA;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;WD)"},
		{"O:SYG:SYD:P(A;;GA;;;SY)", "O:SYG:SYD:P(A;;GA;;;SY)" + ace},
		{base + ace, base + ace},
	} {
		got, err := Grant(c.in, sid)
		if err != nil || got != c.want {
			t.Errorf("Grant(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	// Never the rights that let the user repoint the service or rewrite its security.
	for _, r := range []string{"DC", "WD", "WO", "SD"} {
		if strings.Contains(serviceRights, r) {
			t.Errorf("the user is granted %s", r)
		}
	}
	if _, err := Grant("O:SYG:SY", sid); err == nil {
		t.Error("a descriptor without a DACL was given one")
	}
	if _, err := Grant(base, "S-1-5-18)(A;;GA;;;WD"); err == nil {
		t.Error("an entry was smuggled in as a SID")
	}
}

func TestCheckClient(t *testing.T) {
	const user = "S-1-5-21-1-2-3-1001"
	if err := CheckClient(user, 2, user, 2); err != nil {
		t.Errorf("the console's user was refused: %v", err)
	}
	if CheckClient("S-1-5-21-1-2-3-1002", 2, user, 2) == nil {
		t.Error("another user was let in")
	}
	if CheckClient(user, 3, user, 2) == nil {
		t.Error("the user's other session was let in")
	}
}

func TestSASAllowed(t *testing.T) {
	for _, c := range []struct {
		value uint32
		set   bool
		want  bool
	}{{0, false, true}, {0, true, false}, {1, true, true}, {2, true, false}, {3, true, true}} {
		if SASAllowed(c.value, c.set) != c.want {
			t.Errorf("SASAllowed(%d, %v) = %v", c.value, c.set, !c.want)
		}
	}
}

func TestBackoff(t *testing.T) {
	for fails, want := range map[int]time.Duration{0: 0, 1: time.Second, 2: 2 * time.Second, 6: 32 * time.Second, 7: time.Minute, 100: time.Minute} {
		if got := Backoff(fails); got != want {
			t.Errorf("Backoff(%d) = %s, want %s", fails, got, want)
		}
	}
}

func TestExitText(t *testing.T) {
	for c := uint32(ExitOK); c <= ExitRemove; c++ {
		if ExitText(c) == ExitText(99) {
			t.Errorf("exit code %d is not explained", c)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.2.4", "v1.2.3", true},
		{"v1.10.0", "v1.9.2", true},
		{"v1.2.3", "v1.2.4", false},
		{"v1.2.3", "v1.2.3", false},
		{"v1.2.3", "v1.2.3-rc.1", true},
		{"v1.2.3-rc.1", "v1.2.3", false},
		{"v1.2.3-rc.2", "v1.2.3-rc.1", true},
		{"nightly-20261127-aaaaaaa", "nightly-20261126-bbbbbbb", true},
		{"nightly-20261125-aaaaaaa", "nightly-20261126-bbbbbbb", false},
		// Across kinds the helper should be the host's build: the other one counts as newer.
		{"v1.2.3", "nightly-20261126-bbbbbbb", true},
		{"dev", "v1.2.3", true},
		{"", "v1.2.3", false},
		{"v1.2.3", "", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestOffers(t *testing.T) {
	type offers struct{ install, update, remove bool }
	for _, c := range []struct {
		st   Status
		want offers
	}{
		{Status{State: Unknown}, offers{}},
		{Status{State: NotInstalled, Staged: "v1.2.3"}, offers{install: true}},
		{Status{State: Running, Version: "v1.2.3", Staged: "v1.2.3"}, offers{remove: true}},
		{Status{State: Stopped, Version: "v1.2.2", Staged: "v1.2.3"}, offers{update: true, remove: true}},
		// An older build beside inaba is no update.
		{Status{State: Running, Version: "v1.2.3", Staged: "v1.2.2"}, offers{remove: true}},
		// Another user's is theirs.
		{Status{State: OtherUser, Version: "v1.2.2", Staged: "v1.2.3"}, offers{}},
	} {
		if got := (offers{Offers(c.st, Install), Offers(c.st, Update), Offers(c.st, Remove)}); got != c.want {
			t.Errorf("Offers(%+v) = %+v, want %+v", c.st, got, c.want)
		}
	}
}

func TestOwnerOf(t *testing.T) {
	sid := "S-1-5-21-1-2-3-1001"
	for cmd, want := range map[string]string{
		`"C:\Program Files\Inaba\inaba-desktop-helper\inaba-desktop-helper.exe" service --user ` + sid: sid,
		`C:\x.exe service --user ` + sid + ` --other`:                                                  sid,
		`C:\x.exe service`:                      "",
		`C:\x.exe service --user S-1-5-18)(A;;`: "",
	} {
		if got := OwnerOf(cmd); got != want {
			t.Errorf("OwnerOf(%q) = %q", cmd, got)
		}
	}
}

func TestParseVersion(t *testing.T) {
	for out, want := range map[string]string{"inaba-desktop-helper v1.2.3\r\n": "v1.2.3", "something else": "", "inaba-desktop-helper a b": ""} {
		if got := ParseVersion(out); got != want {
			t.Errorf("ParseVersion(%q) = %q", out, got)
		}
	}
}
