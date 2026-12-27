# ezmode

> [!WARNING]  
> [イージーモード？　キモ～い♡](https://youtu.be/spx_FOCO9ko?t=49s)  
> <a href="https://youtu.be/spx_FOCO9ko?t=49s"><img width="480" height="360" alt="キモ～い♡" src="https://github.com/user-attachments/assets/8eac00ae-c441-464b-ae00-c1276c501d76" /></a>

Fine. You don't know how to set up systemd, and you don't want to babysit `inaba connect` in a terminal forever. Nobody's judging. (We are.)

```sh
inaba login --server https://inaba.example.com   # if you haven't yet
inaba ezmode install                              # yes, `inaba ezmodo install` works too
```

That's it. The host now runs in the background, and comes back after a reboot.

Running the server yourself? It has ezmode too. Flags after `--` go along to `inaba-server serve`:

```sh
inaba-server ezmode install -- --public-url https://inaba.example.com
```

The first time it starts, its log has the one-time link for making the first admin. Everything below works the same for it, with `inaba-server` wherever it says `inaba`.

## What it actually does

The easiest thing your OS has, so you don't have to learn it:

| OS | What you get | Where it is | Its log |
| --- | --- | --- | --- |
| Linux | a systemd user service, plus lingering so it keeps running after you log out and starts at boot | `~/.config/systemd/user/inaba.service` | `journalctl --user -u inaba` |
| macOS | a launchd agent, which runs while you're logged in | `~/Library/LaunchAgents/me.alex4386.inaba.plist` | `~/Library/Logs/inaba.log` |
| Windows | a Task Scheduler task started when you sign in, in a headless console so no window stares at you | the `inaba` task in Task Scheduler | `inaba.log` beside the database, in `%LocalAppData%\inaba` |

It runs **this** `inaba` binary, as you, with the same settings and sign-in `inaba connect` would use. If you passed `--config`, `--data` or `--socket`, those go along too, and so does anything after `--`.

## The Windows tray icon

On Windows the host shows inaba's ears in the notification area while it runs: filled when it is connected to the server, outlined while it connects, faded when the link dropped and it is trying again. Hover for the host's name and state. Its menu has:

- **Open Web UI**: the host's page, in your default browser.
- **Open Log Folder**: where `inaba.log` is.
- **Check for Updates**, then **Update now**: the update the web UI offers, followed by a restart. On a nightly build this uses your `gh` sign-in, and the item says so.
- **Restart**: what `inaba restart` does.

- **Desktop Helper ▸**: everything about the desktop helper, in a submenu of its own (below).
- **Quit**: stops the host, as Ctrl+C would. The task stays, so it starts again the next time you sign in.

Update now and Restart ask first, since turns that are running on the host end, for everyone using it.

The **Desktop Helper** submenu starts with the helper's state (not installed, installed but not running, running, an update available, or installed for another user of the PC), then what can be done: **Install Desktop Helper…**, **Update Desktop Helper…** or **Uninstall Desktop Helper…**. The desktop helper is a Windows service run as SYSTEM that lets inaba show and drive the lock screen, UAC prompts, the Ctrl+Alt+Del screen and windows run as administrator; whoever drives the desktop from inaba can then answer UAC prompts. Installed, it's in use; there's no separate on/off. Each of these explains that first and asks, and then Windows asks for an administrator. When an update is waiting, the submenu says so in its title, **Desktop Helper — Update Available**.

The same question shows up at the machine when someone asks for it from inaba (Request install, update or removal in the desktop module's settings): nothing is installed or removed from afar. And after inaba updated itself with a newer helper beside it, it asks once whether to update the helper; say No and it won't ask again for that version (the menu still does it).

The menu is in English, Korean or Japanese, after your Windows display language.

The icon is shown only when the host's log goes to a file, as the task runs it; `inaba connect` in a terminal has the terminal for that. Don't want it? Put `no_tray: true` in your [settings file](./CONFIGURATION.md) and restart the host. Without the icon (or in a terminal), the desktop helper's questions still show up at the machine when someone asks from inaba, as boxes of their own; a host run as a Windows service has no one to ask, so the request fails and says so.

## Things it takes along, and things it doesn't

- **Your shell's `PATH`** (Linux and macOS), so the host finds the same `claude`, `npx` and friends you do. Installed an agent somewhere new? Run `inaba ezmode install` again.
- **Not your `INABA_` variables.** They might be secrets, and it isn't writing those into a file for you. It tells you which ones it skipped; put them in your [settings file](./CONFIGURATION.md), or on Linux in `~/.config/inaba/host.env` (`server.env` for the server).

## Running it again

Moved `inaba`, installed new agents, changed your mind about flags? Run `inaba ezmode install` again. It writes the setup afresh and restarts the host, and since that ends any turn that's running, it asks first. `-y` doesn't.

## Updating it

```sh
inaba ezmode update
```

Swaps the program ezmode runs for the newest build and restarts it with the flags you installed it with. It asks first, since that ends any turn that's running; `-y` doesn't. `--check` only looks, and `--channel` takes `release`, `pre-release` or `nightly` (that one needs the [gh CLI](https://cli.github.com) signed in). It updates the `inaba` you run it with, so if ezmode runs a different one, it says so and leaves both alone.

`inaba-server ezmode update` does the same for the server. `inaba update`, `inaba-server update` and `inaba restart` work as usual too.

## Getting rid of it

```sh
inaba ezmode uninstall
```

Stops the host and removes what `install` set up. Your settings, sign-in, projects and threads stay, so `inaba connect` (or another `install`) picks up where you left off. On Linux, lingering stays on, since something else might want it: `loginctl disable-linger` if not.

On Windows, the tray icon goes with the host, since it's part of it. If the desktop helper is installed for you, it asks whether to remove that too; it's a service of its own, in `%ProgramFiles%\Inaba\inaba-desktop-helper` (usually `C:\Program Files\Inaba\inaba-desktop-helper`), so Windows asks for an administrator. Say no (or run it without a terminal, or with `-y`) and it stays; remove it later with

```sh
inaba ezmode uninstall --full
```

which removes the desktop helper too, without asking first (Windows still asks for an administrator). `--full` still keeps your settings, sign-in, projects and threads. On Linux there's nothing extra: `inaba-desktop-helper` is just a file beside `inaba`.

## When it doesn't work

- **"this machine is not signed in"**: `inaba login --server …` first. It can't approve itself.
- **"a host is already running here"**: you have `inaba connect` open in a terminal somewhere. Close it, then install.
- **Linux: "no systemd user session here"**: WSL without systemd, a container, or you got here with `su`. Log in properly, or run `inaba connect` under whatever does start your programs.
- **Linux: lingering didn't turn on**: some systems want an admin for that. `sudo loginctl enable-linger $USER`, once. Until then it runs only while you're logged in.
- **Linux: the desktop module says "inaba-desktop-helper ... is not running"**: on GNOME, KDE and COSMIC the host shares the screen through `inaba-desktop-helper`, which the release and `install.sh` put beside `inaba`. Put it back there (or run `inaba update`). The first time someone opens the desktop in inaba, the machine asks whether to share it: someone there answers once.
- **macOS over SSH**: launchd agents live in your login session, and SSH alone doesn't have one. Log in at the Mac once.
- **Windows: "Access is denied"**: some Windows setups let only administrators add a task that starts at sign-in. Run it once from a terminal opened as administrator; the host still runs as you, not as an administrator.
- **It started, then didn't**: read its log (see the table). It's usually a `PATH` that doesn't find your agents, or a settings file it didn't like.

## Grown-up mode

Want to know what it wrote? It's all plain files in the places above, with a comment on top saying `inaba ezmode install` wrote them. Edit them by hand if you like, but the next `install` writes them afresh. If you'd rather write your own, the systemd unit in [contrib/systemd](../contrib/systemd) has how.
