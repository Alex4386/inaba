// Package desktophelper is inaba-desktop-helper: on Windows, a service run as SYSTEM that keeps an
// agent in the console's session, serving that session's desktop to the host over a named pipe.
// Run as SYSTEM on the desktop taking input, the agent sees and drives what the host, run as the
// user, cannot: the lock screen, UAC's prompt, Ctrl+Alt+Del's screen and windows run as
// administrator. It holds the desktop and nothing else: no network, no settings, no agents' code.
// The service is installed only when the person at the machine says yes, in the tray's Desktop Helper menu or to a
// question a request from the desktop module's settings puts up there, and then Windows' own consent: installed, it is
// in use; there is no other switch.
//
// This file is what does not need Windows, so it is tested anywhere.
package desktophelper

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// Name names the service, its event log source and its folder in Program Files, inside Vendor's.
	Name = "inaba-desktop-helper"
	// Vendor is the folder in Program Files that holds Name's: %ProgramFiles%\Inaba\inaba-desktop-helper.
	Vendor = "Inaba"
	// Exe is the program, beside inaba.exe as released and in Program Files once installed.
	Exe = Name + ".exe"
	// Pipe is where the agent serves the desktop.
	Pipe = `\\.\pipe\` + Name
	// SystemSID is LocalSystem's, which the host requires of the pipe's server.
	SystemSID = "S-1-5-18"
	// DirSDDL is the security of the helper's folder and what it holds: owned by Administrators,
	// changed only by them and SYSTEM, read and run by users; nothing inherited from above.
	DirSDDL = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;BU)"
)

// The installer's exit codes, so the host that asked for it says what failed.
const (
	ExitOK = iota
	ExitFailed
	ExitUsage
	ExitCopy
	ExitService
	ExitGrant
	ExitStart
	ExitRemove
)

// ExitText says what an installer's exit code means.
func ExitText(code uint32) string {
	switch code {
	case ExitOK:
		return "done"
	case ExitUsage:
		return "it was started wrongly"
	case ExitCopy:
		return "it could not copy itself to Program Files"
	case ExitService:
		return "it could not create or change its service"
	case ExitGrant:
		return "it could not let this user start and stop its service"
	case ExitStart:
		return "its service did not start"
	case ExitRemove:
		return "it could not remove its service or folder"
	}
	return fmt.Sprintf("it failed (exit code %d)", code)
}

var sidPattern = regexp.MustCompile(`^S-1-[0-9]+(-[0-9]+)+$`)

// ValidSID is whether s is a SID in its string form, the only form taken from a command line.
func ValidSID(s string) bool { return len(s) < 200 && sidPattern.MatchString(s) }

// PipeSDDL is the pipe's security descriptor: SYSTEM, and user to read and write it, at medium
// integrity or above, so the user's low-integrity and AppContainer processes are kept out.
func PipeSDDL(user string) string {
	return "O:SYG:SYD:P(A;;GA;;;SY)(A;;GRGW;;;" + user + ")S:(ML;;NW;;;ME)"
}

// serviceRights are what the installing user gets on the service: query its configuration and
// status, start, stop, and read its security. Never change its configuration (DC), which would
// point it at a program of theirs run as SYSTEM, nor its security or owner (WD, WO, SD).
const serviceRights = "CCLCRPWPRC"

// Grant is a service's security descriptor (as SDDL, its DACL at least) with an entry letting sid
// start and stop it added at the end of its DACL, after any denials, as Windows orders them.
func Grant(sddl, sid string) (string, error) {
	if !ValidSID(sid) {
		return "", fmt.Errorf("not a SID: %q", sid)
	}
	ace := "(A;;" + serviceRights + ";;;" + sid + ")"
	d := strings.Index(sddl, "D:")
	if d < 0 {
		// No DACL lets everyone in; adding one with only this entry would shut administrators out.
		return "", errors.New("the service's security has no DACL")
	}
	if strings.Contains(sddl[d:], ace) {
		return sddl, nil
	}
	end := len(sddl)
	if s := strings.Index(sddl[d:], "S:"); s >= 0 {
		end = d + s
	}
	return sddl[:end] + ace + sddl[end:], nil
}

// CheckClient admits a pipe's client when it runs as user in session: the person signed in at the
// console, not a process of another user nor one of theirs in another session.
func CheckClient(clientUser string, clientSession uint32, user string, session uint32) error {
	if clientUser != user {
		return fmt.Errorf("a process of %s, not of %s, the user at the console", clientUser, user)
	}
	if clientSession != session {
		return fmt.Errorf("a process of session %d, not of %d, the console's", clientSession, session)
	}
	return nil
}

// SASAllowed is whether Windows' SoftwareSASGeneration policy lets a service send Ctrl+Alt+Del:
// unset, the helper sets it for the moment it sends; else it must include services (1, or 3 with
// Ease of Access applications).
func SASAllowed(value uint32, set bool) bool { return !set || value&1 != 0 }

// Backoff is how long the service waits before starting the agent again after it failed fails
// times in a row: a second, doubling, at most a minute.
func Backoff(fails int) time.Duration {
	if fails <= 0 {
		return 0
	}
	return min(time.Second<<min(fails-1, 6), time.Minute)
}

// State is the helper's service on this machine, as the host's user sees it. Its values are DesktopHelperState's.
type State int

const (
	// Unknown is a machine whose services could not be asked, or one with no such helper (not Windows).
	Unknown State = iota
	NotInstalled
	// Stopped is installed for this user and not running; the host starts it whenever it runs the desktop module.
	Stopped
	Running
	// OtherUser is installed for another user of this machine, whom alone it serves.
	OtherUser
)

// Status is the helper here: its state, the installed build's version and the version of the one beside inaba.exe,
// each empty when not known.
type Status struct {
	State           State
	Version, Staged string
}

// Ours is whether it is installed for this user.
func (s Status) Ours() bool { return s.State == Stopped || s.State == Running }

// Update is the version an update would install: the one beside inaba.exe when it is newer than the one installed for
// this user; "" when there is none.
func (s Status) Update() string {
	if s.Ours() && Newer(s.Staged, s.Version) {
		return s.Staged
	}
	return ""
}

// Action is what the person at the machine is asked to allow. Its values are DesktopHelperAction's.
type Action int

const (
	Install Action = iota + 1
	Update
	Remove
)

// Offers is whether a is something to ask for with the helper as st is: installing one not there, updating one of this
// user's with a newer build beside inaba.exe, removing one of this user's. One installed for another user is theirs:
// nothing is offered, as installing would take it from them.
func Offers(st Status, a Action) bool {
	switch a {
	case Install:
		return st.State == NotInstalled
	case Update:
		return st.Update() != ""
	case Remove:
		return st.Ours()
	}
	return false
}

// Newer is whether build a is newer than build b. Releases compare as versions (v1.10.0 after v1.9.2, a release after
// its own prereleases), nightlies by their date; across kinds, or with "dev", any other build counts as newer, since
// the helper and the host should be the same build. Either empty is not newer.
func Newer(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	if na, nb := strings.HasPrefix(a, "nightly-"), strings.HasPrefix(b, "nightly-"); na && nb {
		// Two of one day cannot be told apart: the other is taken as newer.
		return nightlyDate(a) >= nightlyDate(b)
	}
	va, oka := parseVersion(a)
	vb, okb := parseVersion(b)
	if !oka || !okb {
		return true
	}
	for i := range 3 {
		if va.n[i] != vb.n[i] {
			return va.n[i] > vb.n[i]
		}
	}
	switch {
	case va.pre == "":
		return vb.pre != ""
	case vb.pre == "":
		return false
	}
	// shortcut: prereleases compare as text, so rc.10 sorts before rc.9; compare their numbers if tags get there.
	return va.pre > vb.pre
}

// nightlyDate is a nightly's date, as nightly-20261126-3eb4834 has it.
func nightlyDate(v string) string {
	d, _, _ := strings.Cut(strings.TrimPrefix(v, "nightly-"), "-")
	return d
}

type semver struct {
	n   [3]int
	pre string
}

// parseVersion reads v1.2.3 and v1.2.3-rc.1.
func parseVersion(v string) (semver, bool) {
	var out semver
	core, pre, _ := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	parts := strings.Split(core, ".")
	if !strings.HasPrefix(v, "v") || len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out.n[i] = n
	}
	out.pre = pre
	return out, true
}

// OwnerOf is the SID of the user a service command line (the installer's: ... service --user SID) serves.
func OwnerOf(cmd string) string {
	_, after, ok := strings.Cut(cmd, " --user ")
	if !ok {
		return ""
	}
	sid, _, _ := strings.Cut(after, " ")
	if !ValidSID(sid) {
		return ""
	}
	return sid
}

// ParseVersion is the version in what the helper's --version prints: "inaba-desktop-helper v1.2.3".
func ParseVersion(out string) string {
	v, ok := strings.CutPrefix(strings.TrimSpace(out), Name+" ")
	if !ok || strings.ContainsAny(v, " \n") {
		return ""
	}
	return v
}

// ErrDeclined is Windows' prompt for administrator, or the question before it, answered no at the machine.
var ErrDeclined = errors.New("declined at the machine")

// ErrNoOneToAsk is a host with no one to ask at the machine: run as a service, or by another program in no session
// anyone is signed in to.
var ErrNoOneToAsk = errors.New("no one signed in at the machine can be asked: the host runs where Windows shows nothing (in session 0, as a service)")

var asker atomic.Pointer[func(Action, func(error)) error]

// SetAsker is how the host asks the person at the machine to allow a, and does it once they do: the tray's question,
// set by the tray in the host's process. ask puts the question up, or is why it cannot (one is open already), and
// gives back at once; done is called later with the answer and what followed it.
func SetAsker(ask func(a Action, done func(error)) error) { asker.Store(&ask) }

// CanAsk is whether there is someone to ask: SetAsker was called.
func CanAsk() bool { return asker.Load() != nil }

// Ask asks the person at the machine to allow a, as SetAsker set, and gives back once the question is up, or why it
// is not (ErrNoOneToAsk when none was set); done gets the outcome, only when Ask gave back nil.
func Ask(a Action, done func(error)) error {
	ask := asker.Load()
	if ask == nil {
		return ErrNoOneToAsk
	}
	return (*ask)(a, done)
}
