package tray

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/desktophelper"
	"github.com/Alex4386/inaba/internal/hostrun"
	"github.com/Alex4386/inaba/internal/selfupdate"
	"github.com/Alex4386/inaba/internal/version"
)

// Start shows the icon when Wanted, and in any session someone is signed in to, icon or not, is
// what asks them about the desktop helper (desktophelper.SetAsker). It gives back what to tell it of
// the link to the server (hostrun.Options.Connected), and what takes it away again, before the
// process ends.
func Start(o Options) (connected func(bool), stop func()) {
	var session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) != nil || session == 0 {
		return func(bool) {}, func() {}
	}
	langID, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	// Someone is signed in to this session, so the desktop helper's questions are asked here, icon or not.
	h := &helperAsker{t: TextsFor(uint16(langID)), declinedFile: filepath.Join(filepath.Dir(o.DataPath), "desktop-helper-declined"), changed: make(chan struct{}, 1)}
	desktophelper.SetAsker(func(a desktophelper.Action, done func(error)) error {
		if !h.mu.TryLock() {
			return errAsking
		}
		go func() { done(h.asked(a, true, false)) }()
		return nil
	})
	if !Wanted(session, o.LogFile, o.Off) {
		return func(bool) {}, func() {}
	}
	states := make(chan State, 1)
	go func() {
		// The icon's window and its messages are one thread's.
		runtime.LockOSThread()
		systray.Run(func() { go menu(o, states, h) }, nil)
	}()
	return func(up bool) {
		s := Disconnected
		if up {
			s = Connected
		}
		// Only the newest state matters; the one link reports, so no one else fills the slot between.
		select {
		case <-states:
		default:
		}
		states <- s
	}, systray.Quit
}

// menu builds the menu and then answers it, for as long as the process runs.
func menu(o Options, states <-chan State, h *helperAsker) {
	t := h.t
	server, name, page := o.Server, "", ""
	if creds, err := hostrun.LoadCredentials(o.DataPath); err == nil {
		server, name = cmp.Or(server, creds.Server), creds.HostName
		page = Page(server, creds.HostID)
	} else if server != "" {
		page = Page(server, "")
	}
	if name == "" {
		name, _ = os.Hostname()
	}

	// shortcut: the items have no icons, against the house rule. fyne.io/systray draws a menu item's icon only from an
	// .ico file, so Windows' own (the UAC shield, the shell's stock icons) would have to be copied out to one, and
	// Windows' notification-area menus carry none; give them icons once the tray draws its own glyphs.
	title := systray.AddMenuItem("", "")
	title.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem(t.OpenWebUI, "")
	if page == "" {
		open.Hide()
	}
	logs := systray.AddMenuItem(t.OpenLogFolder, "")
	check := t.CheckUpdates
	channel := selfupdate.ChannelOf(version.String())
	if channel == selfupdate.Nightly {
		check = t.CheckNightly
	}
	update := systray.AddMenuItem(check, "")
	target, err := selfupdate.Here()
	if err != nil || target.Refusal() != "" {
		update.Hide()
	}
	restart := systray.AddMenuItem(t.Restart, "")
	// Everything of the desktop helper's is in its submenu: its state first, then what can be done.
	helper := systray.AddMenuItem(t.Helper, "")
	helperLine := helper.AddSubMenuItem("", "")
	helperLine.Disable()
	helper.AddSeparator()
	install := helper.AddSubMenuItem(t.InstallHelper, "")
	updateHelper := helper.AddSubMenuItem(t.UpdateHelper, "")
	uninstall := helper.AddSubMenuItem(t.UninstallHelper, "")
	systray.AddSeparator()
	quit := systray.AddMenuItem(t.Quit, "")

	var transport connect.Transport
	dial := func() connect.Transport {
		if transport == nil {
			transport = control.Dial(o.Socket)
		}
		return transport
	}
	system := func() inabav1connect.SystemServiceClient {
		if dial() == nil {
			return nil
		}
		return inabav1connect.NewSystemServiceClient(connect.NewClient(transport))
	}

	show := func(s State) {
		systray.SetIcon(Icon(s, lightTaskbar()))
		systray.SetTooltip(Tooltip(name, s, t))
		title.SetTitle(name + " — " + t.state(s))
	}
	show(Connecting)
	// offered is the update inaba asked about by itself in this run, so it asks once.
	offered := ""
	showHelper := func() {
		st := desktophelper.Query()
		head, line, offers := helperMenu(st, t)
		if head == "" {
			helper.Hide()
			return
		}
		helper.SetTitle(head)
		helperLine.SetTitle(line)
		for i, item := range []*systray.MenuItem{install, updateHelper, uninstall} {
			if offers[i] {
				item.Show()
			} else {
				item.Hide()
			}
		}
		helper.Show()
		// After inaba updated itself, with the newer helper beside it: asked once a version, and a No is kept.
		if u := st.Update(); u != offered && offerUpdate(st, h.declined()) {
			offered = u
			go h.ask(desktophelper.Update, false, true)
		}
	}
	showHelper()
	tick := time.NewTicker(10 * time.Second)
	// The menu's item for a nightly says it uses the gh sign-in, so clicking it agrees to that.
	req := &inabav1.UpgradeHostRequest{Channel: channel, UseGh: channel == selfupdate.Nightly}
	// found is the newer version a check found, which the next click installs.
	var found string
	type checked struct {
		res *inabav1.CheckUpgradeResponse
		// restarting is an update put in place: the host restarts onto it, menu and all.
		restarting bool
		err        error
	}
	updated := make(chan checked, 1)
	for {
		select {
		case s := <-states:
			show(s)
		case <-tick.C:
			showHelper()
		case <-h.changed:
			showHelper()
		case <-install.ClickedCh:
			go h.ask(desktophelper.Install, false, false)
		case <-updateHelper.ClickedCh:
			go h.ask(desktophelper.Update, false, false)
		case <-uninstall.ClickedCh:
			go h.ask(desktophelper.Remove, false, false)
		case <-open.ClickedCh:
			shellOpen(page)
		case <-logs.ClickedCh:
			shellOpen(filepath.Dir(o.LogFile))
		case <-restart.ClickedCh:
			if !ask(t.AskRestart, name, t) {
				break
			}
			if err := restartHost(system()); err != nil {
				slog.Warn("tray: restart", "error", err)
			}
		case <-quit.ClickedCh:
			o.Quit()
		case <-update.ClickedCh:
			if found != "" && !ask(t.AskUpdate, name, t) {
				break
			}
			client := system()
			if client == nil {
				slog.Warn("tray: update", "error", "the host's control socket does not answer")
				update.SetTitle(t.UpdateFailed)
				break
			}
			update.Disable()
			update.SetTitle(map[bool]string{true: t.Checking, false: t.Updating}[found == ""])
			go func(install bool) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				defer cancel()
				if !install {
					res, err := client.CheckUpgrade(ctx, req)
					updated <- checked{res: res, err: control.Plain(err)}
					return
				}
				// Through the host, as the web's update goes, so one update runs at a time and the
				// host notes the newest build.
				res, err := client.UpgradeHost(ctx, req)
				updated <- checked{res: &inabav1.CheckUpgradeResponse{Current: res.GetFrom()}, restarting: res.GetUpdated(), err: control.Plain(err)}
			}(found != "")
		case c := <-updated:
			found = ""
			if c.restarting {
				break
			}
			update.Enable()
			switch {
			case c.err != nil:
				slog.Warn("tray: update", "error", c.err)
				update.SetTitle(t.UpdateFailed)
			case !c.res.GetAvailable():
				update.SetTitle(t.UpToDate + c.res.GetCurrent())
			default:
				found = c.res.GetLatest()
				update.SetTitle(t.UpdateTo + found)
			}
		}
	}
}

// ask is whether the person says yes to a question that ends running turns, asked in a box of
// Windows' own, No the default.
func ask(question, host string, t Texts) bool {
	const idYes = 6
	return box(fmt.Sprintf(question, host)+"\n\n"+t.Ends, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2) == idYes
}

// helperAsker asks the person at the machine about the desktop helper, one question at a time, and does what they
// allow: from the menu, by itself after an update, or for a request from inaba (desktophelper.SetAsker).
type helperAsker struct {
	t  Texts
	mu sync.Mutex
	// declinedFile keeps the helper's version whose unprompted update the person said no to.
	declinedFile string
	// changed tells the menu to show the helper afresh.
	changed chan struct{}
}

var errAsking = errors.New("a question about the desktop helper is already open at the machine")

// ask asks whether to do a, explaining first, and on a yes does it through Windows' prompt for an administrator.
func (h *helperAsker) ask(a desktophelper.Action, afar, unprompted bool) error {
	if !h.mu.TryLock() {
		return errAsking
	}
	return h.asked(a, afar, unprompted)
}

// asked is ask once h.mu is held, which it lets go.
func (h *helperAsker) asked(a desktophelper.Action, afar, unprompted bool) error {
	defer h.mu.Unlock()
	defer func() {
		select {
		case h.changed <- struct{}{}:
		default:
		}
	}()
	st := desktophelper.Query()
	if !desktophelper.Offers(st, a) {
		return errors.New("that does not fit the desktop helper as it is now")
	}
	const idYes = 6
	if box(helperQuestion(a, st, h.t, afar, unprompted), windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2) != idYes {
		if a == desktophelper.Update {
			h.decline(st.Update())
		}
		return desktophelper.ErrDeclined
	}
	var err error
	if a == desktophelper.Remove {
		err = desktophelper.UninstallService(context.Background())
	} else {
		err = desktophelper.InstallService(context.Background())
	}
	switch {
	case errors.Is(err, desktophelper.ErrDeclined):
		// Windows' prompt was answered no: that answer is theirs, and needs no box of ours.
		if a == desktophelper.Update {
			h.decline(st.Update())
		}
	case err != nil:
		slog.Warn("tray: desktop helper", "error", err)
		box(fmt.Sprintf(h.t.HelperFailed, err), windows.MB_OK|windows.MB_ICONERROR)
	}
	return err
}

// declined is the helper version whose update the person said no to, "" when none.
func (h *helperAsker) declined() string {
	b, _ := os.ReadFile(h.declinedFile)
	return strings.TrimSpace(string(b))
}

func (h *helperAsker) decline(version string) {
	if err := os.WriteFile(h.declinedFile, []byte(version+"\n"), 0o600); err != nil {
		slog.Warn("tray: desktop helper", "error", err)
	}
}

// box shows text in a box of Windows' own, in front, and is the button pressed.
func box(text string, flags uint32) int32 {
	got, _ := windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr("inaba"), flags|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
	return got
}

// restartHost asks the host to restart, as `inaba restart` and the web UI do; the host starts
// its process again, icon and all.
func restartHost(system inabav1connect.SystemServiceClient) error {
	if system == nil {
		return errors.New("the host's control socket does not answer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := system.RestartHost(ctx, &inabav1.RestartHostRequest{})
	return control.Plain(err)
}

// shellOpen opens a web page in the default browser, or a folder in Explorer.
func shellOpen(target string) {
	if target == "" || target == "." {
		return
	}
	if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(target), nil, nil, windows.SW_SHOWNORMAL); err != nil {
		slog.Warn("tray: open", "target", target, "error", err)
	}
}

// lightTaskbar is whether Windows draws the taskbar light; it is dark when Windows does not say.
// shortcut: read as the icon changes, so a theme switch shows at the next state change; watch the key if that is too late.
func lightTaskbar() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("SystemUsesLightTheme")
	return err == nil && v == 1
}
