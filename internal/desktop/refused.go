package desktop

import (
	"errors"
	"fmt"
	"strings"
)

// Windows' integrity levels, the last part of a token's mandatory label (S-1-16-<level>).
const (
	integrityHigh   = 0x3000 // run as administrator
	integritySystem = 0x4000 // Windows' own, such as a UAC prompt
)

// helperSetting is where the desktop helper, which reaches what the host cannot, is turned on.
const helperSetting = "turn on Secure screens and administrator windows in the desktop module's settings (it installs inaba-desktop-helper)"

// refused says why Windows took no input, which it only tells as "Access is denied": desktop is
// the name of the desktop taking input ("" when it could not be opened, as a secure one cannot),
// front and own the integrity levels of the window in front (0 when unknown) and of the host.
func refused(desktop string, front, own uint32, err error) error {
	switch {
	case !strings.EqualFold(desktop, "Default"):
		return errors.New("Windows is showing a secure screen (a UAC prompt, the lock screen or Ctrl+Alt+Del), which the host cannot use: answer it at the machine, or " + helperSetting + ".")
	case front >= integritySystem && own < integritySystem:
		return errors.New("The window in front is Windows' own (such as a UAC prompt), which the host cannot use: answer it at the machine, or " + helperSetting + ".")
	case front > own && own != 0:
		return errors.New("The window in front runs as administrator, and the host does not: to use it, " + helperSetting + ".")
	}
	return fmt.Errorf("Windows took no input: %w", err)
}
