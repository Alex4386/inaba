package desktophelper

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/version"
)

var impersonateNamedPipeClient = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")

// agent serves this session's desktop on the pipe to the console's user, one connection at a time,
// as SYSTEM: internal/desktop's own Windows desktop, which follows the desktop taking input.
func agent(user string, sas windows.Handle) error {
	d, err := desktop.Current()
	if err != nil {
		return err
	}
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(PipeSDDL(user))
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	sendSAS := func() error {
		if !sasAllowed() {
			return errors.New("a policy on this PC forbids programs from sending Ctrl+Alt+Del")
		}
		return windows.SetEvent(sas)
	}
	name := windows.StringToUTF16Ptr(Pipe)
	const flags = windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED
	const mode = windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS
	// The first instance must be ours: one another program made first is not shared, and the
	// service tries again later.
	next, err := windows.CreateNamedPipe(name, flags|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, mode, 2, 64<<10, 64<<10, 0, sa)
	if err != nil {
		return fmt.Errorf("making the pipe (another program may hold its name): %w", err)
	}
	for {
		h := next
		if err := connect(h); err != nil {
			windows.CloseHandle(h)
			return err
		}
		// The next instance is made before this one is served, so the name is never free to take.
		if next, err = windows.CreateNamedPipe(name, flags, mode, 2, 64<<10, 64<<10, 0, sa); err != nil {
			windows.CloseHandle(h)
			return err
		}
		serve(h, d, user, session, sendSAS)
	}
}

// connect waits for a client on the pipe instance h, opened for overlapped I/O.
func connect(h windows.Handle) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	ov := windows.Overlapped{HEvent: ev}
	switch err := windows.ConnectNamedPipe(h, &ov); err {
	case nil, windows.ERROR_PIPE_CONNECTED:
		return nil
	case windows.ERROR_IO_PENDING:
		var n uint32
		return windows.GetOverlappedResult(h, &ov, &n, true)
	default:
		return err
	}
}

// serve serves one client, if it is the console's user, until it goes.
func serve(h windows.Handle, d desktop.Desktop, user string, session uint32, sas func() error) {
	// Overlapped, so the wire reads and writes at once.
	f := os.NewFile(uintptr(h), Pipe)
	defer f.Close()
	_ = f.SetDeadline(time.Now().Add(10 * time.Second))
	// Windows lets a pipe's server see its client only once it has read from it.
	if _, _, err := desktop.ReadHello(f); err != nil {
		return
	}
	admitted := make(chan error, 1)
	// On a goroutine of its own: a thread that cannot stop being the client ends with it.
	go func() { admitted <- admit(h, user, session) }()
	if <-admitted != nil {
		return
	}
	if desktop.WriteHello(f, version.String()) != nil {
		return
	}
	_ = f.SetDeadline(time.Time{})
	_ = desktop.ServeRemote(f, d, sas)
}

// admit checks who the pipe's client is, by the token it lends, not by its process id.
func admit(h windows.Handle, user string, session uint32) error {
	runtime.LockOSThread()
	if r, _, err := impersonateNamedPipeClient.Call(uintptr(h)); r == 0 {
		runtime.UnlockOSThread()
		return err
	}
	var tok windows.Token
	err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &tok)
	if windows.RevertToSelf() != nil {
		// Left locked, the thread ends with this goroutine rather than run others as the client.
		return errors.New("could not stop acting as the client")
	}
	runtime.UnlockOSThread()
	if err != nil {
		return err
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil {
		return err
	}
	var theirs, n uint32
	if err := windows.GetTokenInformation(tok, windows.TokenSessionId, (*byte)(unsafe.Pointer(&theirs)), 4, &n); err != nil {
		return err
	}
	return CheckClient(u.User.Sid.String(), theirs, user, session)
}
