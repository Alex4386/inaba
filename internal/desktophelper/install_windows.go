package desktophelper

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

// dir is where the service's program lives: %ProgramFiles%\Inaba\inaba-desktop-helper, which only administrators may
// change, as a program run as SYSTEM must. Asked of Windows, not of the environment, which the user sets.
func dir() (string, error) {
	pf, err := programFiles()
	if err != nil {
		return "", err
	}
	return filepath.Join(pf, Vendor, Name), nil
}

// oldDir is where releases before the Inaba folder installed it, %ProgramFiles%\inaba-desktop-helper: emptied when it
// is installed or removed.
func oldDir() (string, error) {
	pf, err := programFiles()
	if err != nil {
		return "", err
	}
	return filepath.Join(pf, Name), nil
}

func programFiles() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
}

// install puts this program in Program Files and installs or updates its service there, which
// user may then start and stop without administrator. It runs as administrator, with consent.
func install(user string) int {
	fail := func(code int, err error) int {
		fmt.Fprintf(os.Stderr, "%s: %v\n", ExitText(uint32(code)), err)
		return code
	}
	d, err := dir()
	if err != nil {
		return fail(ExitCopy, err)
	}
	target := filepath.Join(d, Exe)
	m, err := mgr.Connect()
	if err != nil {
		return fail(ExitService, err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err == nil {
		// Stopped, so its program can be replaced.
		if err := stopService(s); err != nil {
			s.Close()
			return fail(ExitService, err)
		}
	}
	if err := copySelf(d, target); err != nil {
		if s != nil {
			s.Close()
		}
		return fail(ExitCopy, err)
	}
	// The service serves only user, who is named in its command line, which only administrators change.
	cmd := syscall.EscapeArg(target) + " service --user " + user
	if s == nil {
		s, err = m.CreateService(Name, target, mgr.Config{
			ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartManual,
			DisplayName: "inaba desktop helper",
			Description: "Serves the console's desktop, its secure screens included, to the inaba host run by the user who installed it.",
		}, "service", "--user", user)
		if err != nil {
			return fail(ExitService, err)
		}
	} else {
		c, err := s.Config()
		if err == nil {
			c.BinaryPathName, c.StartType, c.ServiceStartName = cmd, mgr.StartManual, "LocalSystem"
			err = s.UpdateConfig(c)
		}
		if err != nil {
			s.Close()
			return fail(ExitService, err)
		}
	}
	defer s.Close()
	day := uint32((24 * time.Hour).Seconds())
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
	}, day); err != nil {
		return fail(ExitService, err)
	}
	if err := grant(s.Handle, user); err != nil {
		return fail(ExitGrant, err)
	}
	// The service now runs from the Inaba folder: what an older release left in its own folder goes.
	if old, err := oldDir(); err == nil {
		removeFolder(old)
	}
	// Already there after an update; then it is fine as it is.
	_ = eventlog.InstallAsEventCreate(Name, eventlog.Error|eventlog.Warning|eventlog.Info)
	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fail(ExitStart, err)
	}
	return ExitOK
}

// copySelf copies this program to target in d, unless it is running from there.
func copySelf(d, target string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	// Whoever made the folders, only administrators may change what runs as SYSTEM from them: the Inaba folder too,
	// as whoever may change it may move the helper's folder aside and put another in its place.
	for _, f := range []string{filepath.Dir(d), d} {
		if err := protect(f); err != nil {
			return err
		}
	}
	if strings.EqualFold(filepath.Clean(self), filepath.Clean(target)) {
		return nil
	}
	src, err := os.Open(self)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(d, "."+Exe+".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, src)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// The service just stopped may hold its program a moment longer.
	for i := 0; ; i++ {
		if err = os.Rename(tmp.Name(), target); err == nil || i == 20 {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// protect gives d, and what it holds, DirSDDL's owner and DACL, inheriting nothing from above.
func protect(d string) error {
	sd, err := windows.SecurityDescriptorFromString(DirSDDL)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(d, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

// stopService stops s and waits until it has.
func stopService(s *mgr.Service) error {
	st, err := s.Control(svc.Stop)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return err
	}
	for deadline := time.Now().Add(30 * time.Second); err != nil || st.State != svc.Stopped; {
		if time.Now().After(deadline) {
			return errors.New("the service did not stop")
		}
		time.Sleep(300 * time.Millisecond)
		st, err = s.Query()
		if err != nil {
			return err
		}
	}
	return nil
}

// grant lets user query, start and stop the service, and nothing more.
func grant(h windows.Handle, user string) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	sddl, err := Grant(sd.String(), user)
	if err != nil {
		return err
	}
	next, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := next.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// uninstall stops and deletes the service, its program and its folder, if nothing else is in it. Nothing else is left:
// the Ctrl+Alt+Del policy is only set while it is sent.
func uninstall() int {
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "%s: %v\n", ExitText(ExitRemove), err)
		return ExitRemove
	}
	m, err := mgr.Connect()
	if err != nil {
		return fail(err)
	}
	defer m.Disconnect()
	if s, err := m.OpenService(Name); err == nil {
		err = stopService(s)
		if err == nil {
			err = s.Delete()
		}
		s.Close()
		if err != nil {
			return fail(err)
		}
	}
	_ = eventlog.Remove(Name)
	d, err := dir()
	if err != nil {
		return fail(err)
	}
	removeFolder(d)
	// The Inaba folder, if nothing else of inaba's is in it; and an older release's own folder.
	_ = os.Remove(filepath.Dir(d))
	if old, err := oldDir(); err == nil {
		removeFolder(old)
	}
	return ExitOK
}

// removeFolder deletes the helper's program in d, and d if then empty. One still in use (this program, run from
// there) goes, with the folder, at the next restart.
func removeFolder(d string) {
	exe := filepath.Join(d, Exe)
	if err := os.Remove(exe); err != nil && !errors.Is(err, os.ErrNotExist) {
		for _, p := range []string{exe, d} {
			from, _ := windows.UTF16PtrFromString(p)
			_ = windows.MoveFileEx(from, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		}
		return
	}
	_ = os.Remove(d) // only when empty
}
