package desktop

import (
	"errors"
	"fmt"
	"io"

	"golang.org/x/sys/windows"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktophelper"
	"github.com/Alex4386/inaba/internal/version"
)

// dialHelper reaches the helper when it is installed for this user, starting its service first if it is stopped: once
// installed it is in use, with no switch of its own. Not installed, or another user's, the host needs none.
func dialHelper([]string) (io.ReadWriteCloser, error) {
	switch desktophelper.Query().State {
	case desktophelper.Stopped:
		if err := startHelper(); err != nil {
			return nil, fmt.Errorf("could not start it: %w", err)
		}
	case desktophelper.Running:
	default:
		return nil, errHelperIdle
	}
	return desktophelper.Dial()
}

// helperFor follows the helper always: dialHelper waits while it is not installed.
func (s *service) helperFor(*inabav1.DesktopSettings) []string { return []string{} }

func helperUnreachable(err error) string {
	return "The desktop helper is not reachable (" + err.Error() + "): this is the desktop as the host sees it, without Windows' secure screens."
}

func helperStaleNote(build string) string {
	return fmt.Sprintf("The desktop helper is %s and the host %s: update it from the inaba icon's Desktop Helper menu at the machine, or request the update in the desktop settings (someone at the machine approves it).", build, version.String())
}

// helperService opens the helper's service with access, which its installer granted the host's user.
func helperService(access uint32) (windows.Handle, func(), error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, nil, err
	}
	h, err := windows.OpenService(m, windows.StringToUTF16Ptr(desktophelper.Name), access)
	if err != nil {
		windows.CloseServiceHandle(m)
		return 0, nil, err
	}
	return h, func() { windows.CloseServiceHandle(h); windows.CloseServiceHandle(m) }, nil
}

// startHelper starts the helper's service, which needs no administrator once installed.
func startHelper() error {
	h, done, err := helperService(windows.SERVICE_START)
	if err != nil {
		return err
	}
	defer done()
	if err := windows.StartService(h, 0, nil); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return err
	}
	return nil
}

// stopHelper stops the helper's service, and with it its agent, when it runs for this user.
func stopHelper() error {
	if desktophelper.Query().State != desktophelper.Running {
		return nil
	}
	h, done, err := helperService(windows.SERVICE_STOP)
	if err != nil {
		return err
	}
	defer done()
	var st windows.SERVICE_STATUS
	if err := windows.ControlService(h, windows.SERVICE_CONTROL_STOP, &st); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return err
	}
	return nil
}
