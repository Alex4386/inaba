// inaba runs coding agents on this machine and connects them to an inaba-server.
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/ezmode"
	"github.com/Alex4386/inaba/internal/hostrun"
	"github.com/Alex4386/inaba/internal/mcpbridge"
	"github.com/Alex4386/inaba/internal/modules/browser"
	"github.com/Alex4386/inaba/internal/tray"
	"github.com/Alex4386/inaba/internal/version"
)

func main() {
	root := &cobra.Command{
		Use:           "inaba",
		Short:         "Run coding agents and terminals on this machine for an inaba-server",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		// Every command needs the database and socket, so settings load before any of them runs.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error { return loadSettings(cmd) },
	}
	f := root.PersistentFlags()
	f.StringVar(&configPath, "config", "", "JSON or YAML settings file read last, over the others found (default: $INABA_CONFIG; see the README)")
	f.String("data", "", "SQLite file that stores this host's projects and threads; its folder also holds worktrees and the sign-in (default: see the README)")
	f.String("socket", "", "control socket the host listens on and the other commands talk to (default: see the README)")
	root.AddCommand(loginCommand(), logoutCommand(), connectCommand(), openCommand(), projectCommand(), sessionCommand(), housekeepingCommand(), automationCommand(), moduleCommand(), mcpCommand(), mcpBridgeCommand(), browserMCPCommand(), updateCommand(), restartCommand(), ezmodeCommand())
	if err := root.Execute(); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

// browserMCPCommand runs an agent's browser tools (Playwright MCP) on stdio; the host has agents
// start them through it, so a tool called while a person has the browser is answered.
func browserMCPCommand() *cobra.Command {
	return &cobra.Command{
		Use:    browser.GateCommand + " CONTROL COMMAND [ARG...]",
		Short:  "Run the MCP server COMMAND on stdio, answering for a browser a person has taken",
		Hidden: true,
		Args:   cobra.MinimumNArgs(2),
		// The command's own flags are its own.
		DisableFlagParsing: true,
		// It needs its arguments alone: the host's settings, read in the agent's folder, must not stop an agent's tools.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, args []string) error {
			return browser.RunGate(cmd.Context(), args[0], args[1:], os.Stdin, os.Stdout)
		},
	}
}

// settings are the host's own; the same file's "providers" belong to hostconfig.
type settings struct {
	Server string `koanf:"server"`
	Token  string `koanf:"token"`
	Data   string `koanf:"data"`
	Socket string `koanf:"socket"`
	Listen string `koanf:"listen"`
	// NoTray keeps the host out of Windows' notification area.
	NoTray bool `koanf:"no_tray"`
}

// flagKeys maps each flag to the setting it overrides.
var flagKeys = map[string]string{"server": "server", "token": "token", "data": "data", "socket": "socket", "listen": "listen", "no-tray": "no_tray"}

var (
	cfg settings
	// configPath is --config, the settings file read over every other.
	configPath string
	// settingsFiles are every settings file, lowest first, and userFile the one the
	// host settings in the web UI write to.
	settingsFiles []string
	userFile      string
	// settingsRead are the files that existed, logged at startup.
	settingsRead []string
	// dataPath is the database every command works on.
	dataPath string
	// socketFile is where the other commands ask the running host; they work on the
	// database themselves only when no host is running.
	socketFile string
)

func socketPath() string { return socketFile }

// loadSettings fills cfg and the paths: defaults < file < INABA_ environment < flags given.
func loadSettings(cmd *cobra.Command) error {
	var err error
	if settingsFiles, err = config.Host.Files(configPath); err != nil {
		return err
	}
	if userFile, err = config.Host.UserFile(); err != nil {
		return err
	}
	settingsRead, err = config.Load(settings{}, config.Options{
		Files:     settingsFiles,
		Secrets:   []string{"token"},
		Overrides: config.FlagOverrides(cmd.Flags(), flagKeys),
	}, &cfg)
	if err != nil {
		return err
	}
	if cfg.Server, err = hostrun.ServerURL(cfg.Server); err != nil {
		return err
	}
	dataPath = cmp.Or(cfg.Data, config.Host.DataPath())
	socketFile = cmp.Or(cfg.Socket, config.SocketPath(dataPath))
	return nil
}

// ezmodeCommand runs the host in the background; see internal/ezmode.
func ezmodeCommand() *cobra.Command {
	return ezmode.Command(func() ezmode.Spec {
		return ezmode.Spec{
			Name: "inaba", Noun: "the host", Sub: "connect",
			Socket: socketPath(), Dir: filepath.Dir(dataPath),
			SettingsFile: userFile, EnvFile: filepath.Join(filepath.Dir(userFile), "host.env"),
			DesktopHelper: true,
			Restart:       restartHost,
			Ready: func() error {
				if cfg.Token != "" || cfg.Listen != "" {
					return nil
				}
				if _, err := os.Stat(hostrun.CredentialsPath(dataPath)); err != nil {
					return errors.New("this machine is not signed in: run inaba login --server URL first")
				}
				return nil
			},
		}
	})
}

func connectCommand() *cobra.Command {
	var logTo func() error
	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Connect this machine to an inaba-server and run its threads",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := logTo(); err != nil {
				return err
			}
			slog.Info("settings", "files", settingsRead)
			o := hostrun.Options{
				Server: cfg.Server, Token: cfg.Token, Listen: cfg.Listen,
				DataPath: dataPath, SocketPath: socketPath(),
				SettingsFiles: settingsFiles, UserFile: userFile,
			}
			// Agents that cannot reach HTTP MCP servers get them through this binary.
			if exe, err := os.Executable(); err == nil {
				o.MCPBridge = []string{exe, "mcp-bridge"}
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			logFile, _ := cmd.Flags().GetString(ezmode.LogFileFlagName)
			var hide func()
			o.Connected, hide = tray.Start(tray.Options{
				Server: cfg.Server, DataPath: dataPath, Socket: socketPath(),
				LogFile: logFile, Off: cfg.NoTray, Quit: stop,
			})
			defer hide()
			err := hostrun.Run(ctx, o)
			if errors.Is(err, hostrun.ErrRestart) {
				stop()
				slog.Info("starting again")
				return reexec()
			}
			return err
		},
	}
	f := cmd.Flags()
	f.String("server", "", "inaba-server URL, such as https://inaba.example.com (default: $INABA_SERVER, else the one signed in to)")
	f.String("token", "", "this host's secret, from `inaba-server host add`; prefer $INABA_TOKEN, since others can see flags; without it, the sign-in from `inaba login` is used")
	f.String("listen", "", "also serve the API here with every permission and no sign-in, for local development; loopback addresses only, such as 127.0.0.1:8081")
	f.Bool("no-tray", false, "on Windows, do not show the host in the notification area, where it is shown when its log goes to a file as ezmode runs it")
	logTo = ezmode.LogFileFlag(cmd)
	return cmd
}

// mcpBridgeCommand serves an HTTP MCP server on stdio; the host gives it to agents that
// only start MCP servers as commands.
func mcpBridgeCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "mcp-bridge URL",
		Short:  "Serve the MCP server at URL on stdio",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			headers, err := mcpbridge.HeadersFromEnv()
			if err != nil {
				return err
			}
			return mcpbridge.Run(cmd.Context(), args[0], headers, &mcp.StdioTransport{})
		},
	}
}
