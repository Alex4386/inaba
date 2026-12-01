package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/Alex4386/inaba/internal/hostrun"
	"github.com/Alex4386/inaba/internal/rules"
)

// style dresses text for a terminal and leaves it plain for a pipe or a log.
type style bool

func (s style) wrap(code, text string) string {
	if !s {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}
func (s style) bold(t string) string  { return s.wrap("1", t) }
func (s style) dim(t string) string   { return s.wrap("2", t) }
func (s style) cyan(t string) string  { return s.wrap("36", t) }
func (s style) green(t string) string { return s.wrap("32", t) }

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func openBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}

func loginCommand() *cobra.Command {
	var server, name string
	var noBrowser bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Sign this machine in to an inaba-server as a host",
		Long: "Shows a code and a link. Open the link signed in to inaba, check the code, and approve;\n" +
			"the host is then yours, and `inaba connect` connects it with no more flags.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			server = cmp.Or(server, cfg.Server)
			if server == "" {
				return errors.New("pass --server, the address you open inaba at, such as https://inaba.example.com")
			}
			var err error
			if server, err = rules.ServerURL(server); err != nil {
				return err
			}
			if name == "" {
				name, _ = os.Hostname()
			}
			ctx := cmd.Context()
			start, link, err := hostrun.BeginLogin(ctx, server, name)
			if err != nil {
				return err
			}
			tty := isTerminal(os.Stdout)
			st := style(tty)
			fmt.Printf("\n  To sign %s in to inaba, open\n\n      %s\n\n  and check that it shows the code  %s\n\n", st.bold(name), st.cyan(link), st.bold(start.UserCode))
			if tty && !noBrowser {
				openBrowser(link)
			}

			interval := time.Duration(max(start.IntervalSeconds, 1)) * time.Second
			deadline := start.ExpiresAt.AsTime()
			frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
			var mu sync.Mutex
			waiting := true
			if tty {
				go func() {
					for i := 0; ; i++ {
						mu.Lock()
						if !waiting {
							mu.Unlock()
							return
						}
						left := time.Until(deadline).Round(time.Second)
						fmt.Printf("\r  %s %s ", st.cyan(frames[i%len(frames)]), st.dim(fmt.Sprintf("Waiting for approval… %s left", left)))
						mu.Unlock()
						time.Sleep(100 * time.Millisecond)
					}
				}()
			} else {
				fmt.Println("  Waiting for approval…")
			}
			stop := func() {
				mu.Lock()
				waiting = false
				if tty {
					fmt.Print("\r\x1b[2K")
				}
				mu.Unlock()
			}
			for {
				select {
				case <-ctx.Done():
					stop()
					return ctx.Err()
				case <-time.After(interval):
				}
				res, err := hostrun.PollLogin(ctx, server, start.DeviceCode, dataPath)
				if errors.Is(err, hostrun.ErrSlowDown) {
					interval += time.Second
					continue
				}
				if err == nil && res.Pending {
					continue
				}
				stop()
				if err != nil {
					return err
				}
				kind := "yours"
				if res.Host.Shared {
					kind = "shared with every account"
				}
				fmt.Printf("  %s Signed in as host %s, %s.\n\n  Start it with  %s\n\n", st.green("✓"), st.bold(res.Host.Name), kind, st.bold("inaba connect"))
				return nil
			}
		},
	}
	f := cmd.Flags()
	f.StringVar(&server, "server", "", "inaba-server URL, such as https://inaba.example.com (default: $INABA_SERVER or the settings file)")
	f.StringVar(&name, "name", "", "what to call this host (default: the machine's hostname)")
	f.BoolVar(&noBrowser, "no-browser", false, "only print the link; do not open a browser")
	return cmd
}

func logoutCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Forget this machine's sign-in",
		Long:  "Removes the saved refresh token. The host stays on the server until it is removed there.",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			c, err := hostrun.LoadCredentials(dataPath)
			if errors.Is(err, os.ErrNotExist) {
				fmt.Println("Not signed in.")
				return nil
			}
			if err := os.Remove(hostrun.CredentialsPath(dataPath)); err != nil {
				return err
			}
			if c != nil {
				fmt.Printf("Signed out of %s. Remove host %s there too, so its token stops working.\n", c.Server, c.HostName)
			}
			return nil
		},
	}
}
