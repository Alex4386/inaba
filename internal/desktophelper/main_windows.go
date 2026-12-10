package desktophelper

import (
	"flag"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"github.com/Alex4386/inaba/internal/version"
)

const usage = `inaba-desktop-helper serves the console's desktop, run as SYSTEM, to the inaba host.
Install it from the inaba icon's Desktop Helper menu, which asks first; or from a terminal run as administrator:

  inaba-desktop-helper install --user SID   install or update it for the user with SID
  inaba-desktop-helper uninstall            remove it
`

// Main runs the command args name and is the program's exit code.
func Main(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return ExitUsage
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	user := f.String("user", "", "the SID of the user the helper serves")
	sas := f.String("sas", "", "the event the agent sets for Ctrl+Alt+Del")
	if err := f.Parse(args[1:]); err != nil || f.NArg() > 0 {
		return ExitUsage
	}
	switch args[0] {
	case "--version", "version":
		fmt.Println(Name, version.String())
		return ExitOK
	case "install":
		if !ValidSID(*user) {
			fmt.Fprintln(os.Stderr, "install needs --user and the SID of the user who may use the helper")
			return ExitUsage
		}
		return install(*user)
	case "uninstall":
		return uninstall()
	case "service":
		if is, err := svc.IsWindowsService(); err != nil || !is {
			fmt.Fprintln(os.Stderr, "service is run by Windows' service manager")
			return ExitUsage
		}
		if !ValidSID(*user) {
			return ExitUsage
		}
		if err := svc.Run(Name, &service{owner: *user}); err != nil {
			return ExitFailed
		}
		return ExitOK
	case "agent":
		h, err := strconv.ParseUint(*sas, 10, 64)
		if !ValidSID(*user) || err != nil {
			return ExitUsage
		}
		if err := agent(*user, windows.Handle(h)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return ExitFailed
		}
		return ExitOK
	}
	fmt.Fprint(os.Stderr, usage)
	return ExitUsage
}
