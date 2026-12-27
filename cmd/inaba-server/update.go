package main

import (
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/ezmode"
	"github.com/Alex4386/inaba/internal/prompt"
	"github.com/Alex4386/inaba/internal/selfupdate"
)

func updateCommand() *cobra.Command {
	var update selfupdate.Command
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Replace this inaba-server with the newest build of a channel",
		Long: `Replaces this inaba-server with the newest build of a channel from GitHub:

  release      the newest release
  pre-release  the newest release or prerelease
  nightly      the newest build of main; these are GitHub Actions artifacts,
               which only signed-in users can download, so it needs the gh CLI
               signed in (gh auth login)

In a container, pull the newer image instead.

Without --channel, it follows the channel this inaba-server came from. It asks
before updating, and for a nightly also before using gh. When ezmode runs the
server, it then offers to restart it; started any other way, the server keeps the
old build until you restart it. -y says yes to all of it, for scripts and timers.`,
		Args: cobra.NoArgs,
		// The settings only say where the running server is, to restart it; broken ones
		// must not stop an update, which may be what fixes them.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := loadSettings(cmd); err != nil {
				slog.Warn("settings not loaded, so the running server is not restarted", "error", err.Error())
				socketFile = ""
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if updated, err := update.Run(cmd.Context(), "inaba-server"); err != nil || !updated {
				return err
			}
			s := ezmodeSpec()
			if socketPath() == "" || !ezmode.RunsThis(s) {
				fmt.Println("A server that is running keeps the old one until you restart it, the way you started it (such as sudo systemctl restart inaba-server).")
				return nil
			}
			if control.Dial(socketPath()) == nil {
				return nil
			}
			if !update.Yes {
				if err := prompt.Confirm("The server running here still runs the old one. Restart it now?",
					"the server running here still runs the old one; inaba-server ezmode update --force restarts it",
					"not restarting; inaba-server ezmode update --force switches to the new one"); err != nil {
					fmt.Println(control.Plain(err))
					return nil
				}
			}
			return ezmode.Restart(cmd.Context(), s)
		},
	}
	update.Flags(cmd.Flags())
	return cmd
}
