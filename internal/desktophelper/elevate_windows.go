package desktophelper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// InstallService installs the helper for this user, or updates it, from the one beside this inaba.exe: Windows' prompt asks
// for an administrator at the machine, and this waits for the answer and the installer. Only once the person at the
// machine said yes to the tray's question.
func InstallService(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	staged := filepath.Join(filepath.Dir(exe), Exe)
	if _, err := os.Stat(staged); err != nil {
		return fmt.Errorf("there is no %s beside this inaba to install: get it from the same release", Exe)
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	// The user is named, as the consent may come from another account, an administrator's.
	args := "install --user " + u.User.Sid.String()
	code, err := Elevate(ctx, staged, args)
	if errors.Is(err, ErrDeclined) {
		return fmt.Errorf("%w; or, from a terminal opened as administrator, run: %s %s", err, syscall.EscapeArg(staged), args)
	}
	if err != nil {
		return fmt.Errorf("could not install the desktop helper: %w", err)
	}
	if code != ExitOK {
		return fmt.Errorf("installing the desktop helper failed: %s", ExitText(code))
	}
	return nil
}

// UninstallService removes the helper, as administrator through Windows' prompt at the machine, by the installed program in
// Program Files, never the copy beside inaba.exe, which the user can change. The installed program stops the service
// first.
func UninstallService(ctx context.Context) error {
	exe, err := InstalledExe()
	if err != nil {
		return err
	}
	code, err := Elevate(ctx, exe, "uninstall")
	if errors.Is(err, ErrDeclined) {
		return fmt.Errorf("%w; or, from a terminal opened as administrator, run: %s uninstall", err, syscall.EscapeArg(exe))
	}
	if err != nil {
		return fmt.Errorf("could not remove the desktop helper: %w", err)
	}
	if code != ExitOK {
		return fmt.Errorf("removing the desktop helper failed: %s", ExitText(code))
	}
	return nil
}

// shellExecuteInfo is Windows' SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size        uint32
	mask        uint32
	hwnd        uintptr
	verb, file  *uint16
	params, dir *uint16
	show        int32
	instApp     uintptr
	idList      uintptr
	class       *uint16
	classKey    uintptr
	hotKey      uint32
	iconOrMon   uintptr
	process     windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// Elevate runs exe with args as administrator, through UAC's prompt on the machine's secure desktop, and is its exit
// code; ErrDeclined when the prompt is answered no. Before the helper is installed no one remote can answer that
// prompt; once it runs, whoever drives the desktop can (that is what it is for), so an update or removal asked from
// afar can be approved from afar too, by someone who could already answer any UAC prompt there.
func Elevate(ctx context.Context, exe, args string) (uint32, error) {
	type result struct {
		code uint32
		err  error
	}
	got := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		// The shell wants COM on the thread it runs on.
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil {
			defer windows.CoUninitialize()
		}
		const noCloseProcess, noAsync, noUI = 0x40, 0x100, 0x400
		info := shellExecuteInfo{
			mask: noCloseProcess | noAsync | noUI,
			verb: windows.StringToUTF16Ptr("runas"), file: windows.StringToUTF16Ptr(exe), params: windows.StringToUTF16Ptr(args),
		}
		info.size = uint32(unsafe.Sizeof(info))
		if r, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
			if errors.Is(err, windows.ERROR_CANCELLED) {
				err = ErrDeclined
			}
			got <- result{err: err}
			return
		}
		defer windows.CloseHandle(info.process)
		if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
			got <- result{err: err}
			return
		}
		var code uint32
		err := windows.GetExitCodeProcess(info.process, &code)
		got <- result{code, err}
	}()
	select {
	case r := <-got:
		return r.code, r.err
	case <-ctx.Done():
		return 0, errors.New("no answer yet to Windows' prompt at the machine")
	}
}
