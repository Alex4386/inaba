package desktophelper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Query is the helper here as the user running this sees it: whether its service is installed and for whom, whether
// it runs, the installed program's version and that of the one beside this inaba.exe. It needs no administrator: the
// installer lets its user query the service, and Windows lets interactive users query any.
func Query() Status {
	st := Status{State: NotInstalled}
	if exe, err := os.Executable(); err == nil {
		st.Staged = exeVersion(filepath.Join(filepath.Dir(exe), Exe))
	}
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return Status{Staged: st.Staged}
	}
	defer windows.CloseServiceHandle(m)
	h, err := windows.OpenService(m, windows.StringToUTF16Ptr(Name), windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return st
	}
	if err != nil {
		// Shut out of it: not one its installer let this user in to.
		st.State = OtherUser
		return st
	}
	s := &mgr.Service{Name: Name, Handle: h}
	defer s.Close()
	c, err := s.Config()
	u, uerr := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || uerr != nil || OwnerOf(c.BinaryPathName) != u.User.Sid.String() {
		st.State = OtherUser
		return st
	}
	if exe, err := InstalledExe(); err == nil {
		st.Version = exeVersion(exe)
	}
	st.State = Stopped
	if q, err := s.Query(); err == nil && (q.State == svc.Running || q.State == svc.StartPending) {
		st.State = Running
	}
	return st
}

// InstalledExe is the installed program, in Program Files, which only administrators change.
func InstalledExe() (string, error) {
	d, err := dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, Exe), nil
}

// versions are programs' versions by path, size and time, so each is run once a build.
var versions sync.Map

// exeVersion is what the helper at path says its version is, run as this user; "" when it is not there or will not say.
func exeVersion(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	key := fmt.Sprint(path, "\x00", fi.Size(), "\x00", fi.ModTime().UnixNano())
	if v, ok := versions.Load(key); ok {
		return v.(string)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	v := ""
	if err == nil {
		v = ParseVersion(string(out))
	}
	versions.Store(key, v)
	return v
}
