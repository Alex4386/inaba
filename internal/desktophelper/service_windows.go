package desktophelper

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

// service is the helper's service, run as LocalSystem in session 0: it keeps one agent running in
// the console's session, as Chrome Remote Desktop's host service does, and sends Ctrl+Alt+Del for it.
type service struct {
	// owner is the SID of the user who installed it, the only one it serves.
	owner string
	log   *eventlog.Log
	exe   string
	// sas is the event the agent sets for Ctrl+Alt+Del, inherited by it.
	sas windows.Handle

	// The agent running, if one is: its job (closing it ends the agent), process and session.
	job, proc windows.Handle
	session   uint32
	started   time.Time
	// fails counts the agent's failures in a row, and next is when it may be started again.
	fails int
	next  time.Time
}

func (s *service) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	s.log, _ = eventlog.Open(Name)
	var err error
	if s.exe, err = os.Executable(); err != nil {
		s.warn("cannot find its own program: %v", err)
		return true, 1
	}
	if s.sas, err = windows.CreateEvent(&windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}, 0, 0, nil); err != nil {
		s.warn("cannot make the Ctrl+Alt+Del event: %v", err)
		return true, 1
	}
	if err := enableTcb(); err != nil {
		s.warn("cannot place a process in another session: %v", err)
		return true, 1
	}
	go s.sendSASs()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptSessionChange}
	s.check()
	// The agent exiting, and a wait after a failure ending, are noticed within a second.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				s.end()
				return false, 0
			case svc.SessionChange:
				// The notice can come late: check() reads the console's session afresh.
				s.check()
			}
		case <-tick.C:
			s.check()
		}
	}
}

func (s *service) warn(format string, args ...any) {
	if s.log != nil {
		_ = s.log.Warning(1, fmt.Sprintf(format, args...))
	}
}

// check keeps an agent running in the console's session while its owner is signed in there.
func (s *service) check() {
	console := windows.WTSGetActiveConsoleSessionId()
	if s.proc != 0 {
		running, _ := windows.WaitForSingleObject(s.proc, 0)
		if running == uint32(windows.WAIT_TIMEOUT) && console == s.session && s.ownerAt(console) {
			return
		}
		if running != uint32(windows.WAIT_TIMEOUT) {
			// Exited by itself: a failure, unless it ran a good while.
			if time.Since(s.started) > time.Minute {
				s.fails = 0
			}
			s.fails++
			s.next = time.Now().Add(Backoff(s.fails))
		}
		s.end()
	}
	// 0xFFFFFFFF while the console is between sessions.
	if console == 0xFFFFFFFF || time.Now().Before(s.next) {
		return
	}
	// Another account at the console never opted in: its secure screens are not served.
	if !s.ownerAt(console) {
		return
	}
	if err := s.spawn(console, s.owner); err != nil {
		s.warn("could not start the agent in session %d: %v", console, err)
		s.fails++
		s.next = time.Now().Add(Backoff(s.fails))
	}
}

// ownerAt is whether the owner is the one signed in to session.
func (s *service) ownerAt(session uint32) bool {
	var tok windows.Token
	if windows.WTSQueryUserToken(session, &tok) != nil {
		return false
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	return err == nil && u.User.Sid.String() == s.owner
}

// end stops the agent, if one runs.
func (s *service) end() {
	if s.job != 0 {
		windows.CloseHandle(s.job) // kills what is in it
		s.job = 0
	}
	if s.proc != 0 {
		windows.CloseHandle(s.proc)
		s.proc = 0
	}
}

// enableTcb turns on SeTcbPrivilege in the service's token, which moving a token to another
// session needs; LocalSystem holds it.
func enableTcb() error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeTcbPrivilege"), &luid); err != nil {
		return err
	}
	p := windows.Tokenprivileges{PrivilegeCount: 1, Privileges: [1]windows.LUIDAndAttributes{{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}}}
	// Without the privilege it still succeeds; moving the token then fails, and says why.
	return windows.AdjustTokenPrivileges(tok, false, &p, 0, nil, nil)
}

// spawn starts the agent in session as SYSTEM, on the session's interactive desktop, in a job of
// its own that ends it with the service and lets it start nothing.
func (s *service) spawn(session uint32, user string) error {
	var self, tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &self); err != nil {
		return err
	}
	defer self.Close()
	if err := windows.DuplicateTokenEx(self, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &tok); err != nil {
		return err
	}
	defer tok.Close()
	if err := windows.SetTokenInformation(tok, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		return fmt.Errorf("moving its token to the session: %w", err)
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrs.Delete()
	// It inherits the event and nothing else.
	handles := []windows.Handle{s.sas}
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles[0])); err != nil {
		return err
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = windows.StringToUTF16Ptr(`winsta0\default`)
	cmd := windows.StringToUTF16Ptr(syscall.EscapeArg(s.exe) + " agent --user " + user + " --sas " + strconv.FormatUint(uint64(s.sas), 10))
	var pi windows.ProcessInformation
	const flags = windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW | windows.EXTENDED_STARTUPINFO_PRESENT
	if err := windows.CreateProcessAsUser(tok, windows.StringToUTF16Ptr(s.exe), cmd, nil, nil, true, flags, nil, nil, &si.StartupInfo, &pi); err != nil {
		return err
	}
	defer windows.CloseHandle(pi.Thread)
	job, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
		limits.BasicLimitInformation.ActiveProcessLimit = 1
		if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err == nil {
			err = windows.AssignProcessToJobObject(job, pi.Process)
		}
	}
	if err == nil {
		_, err = windows.ResumeThread(pi.Thread)
	}
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		if job != 0 {
			windows.CloseHandle(job)
		}
		return err
	}
	s.job, s.proc, s.session, s.started = job, pi.Process, session, time.Now()
	return nil
}

// sendSASs sends Ctrl+Alt+Del each time the agent asks: Windows takes it only from a service.
func (s *service) sendSASs() {
	for {
		if r, err := windows.WaitForSingleObject(s.sas, windows.INFINITE); r != windows.WAIT_OBJECT_0 {
			s.warn("waiting for Ctrl+Alt+Del: %v", err)
			return
		}
		if err := sendSAS(); err != nil {
			s.warn("could not send Ctrl+Alt+Del: %v", err)
		}
	}
}

const sasKey, sasValue = `Software\Microsoft\Windows\CurrentVersion\Policies\System`, "SoftwareSASGeneration"

var sendSASProc = windows.NewLazySystemDLL("sas.dll").NewProc("SendSAS")

// sendSAS sends Ctrl+Alt+Del as Chrome Remote Desktop does: with no policy set, services are let
// send it for the moment; a policy set is left as it is, and may forbid it.
func sendSAS() error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, sasKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if _, _, err := k.GetIntegerValue(sasValue); errors.Is(err, registry.ErrNotExist) {
		if err := k.SetDWordValue(sasValue, 1); err != nil {
			return err
		}
		defer k.DeleteValue(sasValue)
	}
	// Not on every edition of Windows.
	if err := sendSASProc.Find(); err != nil {
		return err
	}
	sendSASProc.Call(0) // AsUser FALSE: from a service
	return nil
}

// sasAllowed is whether this machine's policy lets the service send Ctrl+Alt+Del.
func sasAllowed() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, sasKey, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(sasValue)
	return SASAllowed(uint32(v), err == nil)
}
