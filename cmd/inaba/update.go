package main

import (
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/prompt"
	"github.com/Alex4386/inaba/internal/selfupdate"
)

func updateCommand() *cobra.Command {
	var update selfupdate.Command
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Replace this inaba with the newest build of a channel",
		Long: `Replaces this inaba with the newest build of a channel from GitHub:

  release      the newest release
  pre-release  the newest release or prerelease
  nightly      the newest build of main; these are GitHub Actions artifacts,
               which only signed-in users can download, so it needs the gh CLI
               signed in (gh auth login)

What is replaced follows how inaba was installed: this binary, or Inaba.app as a
whole when it is the one inside the Mac app. In a container, pull the newer image
instead.

Without --channel, it follows the channel this inaba came from. It asks before
updating, and for a nightly also before using gh. When a host is running here,
it then offers to restart it (inaba restart), which ends running turns. -y says
yes to all of it, for scripts and timers.`,
		Args: cobra.NoArgs,
		// The settings only say where the running host is, to restart it; broken ones
		// must not stop an update, which may be what fixes them.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := loadSettings(cmd); err != nil {
				slog.Warn("settings not loaded, so the running host is not restarted", "error", err.Error())
				socketFile = ""
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if updated, err := update.Run(cmd.Context(), "inaba"); err != nil || !updated {
				return err
			}
			// The host running here keeps the old one until it restarts.
			if socketPath() == "" || control.Dial(socketPath()) == nil {
				return nil
			}
			if !update.Yes {
				if err := confirm("The host running here still runs the old one. Restart it now? Turns that are running will end.",
					"the host running here still runs the old one; inaba restart switches to the new one",
					"not restarting; inaba restart switches to the new one"); err != nil {
					fmt.Println(control.Plain(err))
					return nil
				}
			}
			return restartHost(cmd.Context())
		},
	}
	update.Flags(cmd.Flags())
	return cmd
}

// confirm asks the person at the terminal; see prompt.Confirm.
var confirm = prompt.Confirm
