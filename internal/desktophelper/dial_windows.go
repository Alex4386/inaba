package desktophelper

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Dial opens the agent's pipe, for the host. At identification level, so whoever serves it cannot
// act as the host; and only when SYSTEM owns it, so a pipe another user made under its name first
// is not talked to. (Its owner, not its server's process token, is checked: a user may not open a
// SYSTEM process, and may not make an object owned by SYSTEM.)
func Dial() (*os.File, error) {
	name, err := windows.UTF16PtrFromString(Pipe)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return nil, err
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err == nil {
		var owner *windows.SID
		if owner, _, err = sd.Owner(); err == nil && owner.String() != SystemSID {
			err = fmt.Errorf("the pipe is %s's, not the desktop helper's", owner)
		}
	}
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	// Overlapped, so the wire reads and writes at once.
	return os.NewFile(uintptr(h), Pipe), nil
}
