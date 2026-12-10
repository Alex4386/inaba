# Testing the desktop against real compositors

The desktop's providers (`internal/desktop`) are unit-tested without a display, but what they do on a real screen is
tested against real display servers, which `go test` starts when it finds them and skips cleanly when it does not:

- **X11**: `TestTheX11ScreenIsCopiedAndDriven` and the headless tests, under any X display. CI runs `go test` under
  `xvfb-run`.
- **Wayland, wlroots** (`wayland_test.go`): `TestTheWaylandScreenIsCopiedAndDriven` and `TestTheWaylandScreenIsTurned`
  start their own headless Sway (`WLR_BACKENDS=headless WLR_RENDERER=pixman`, no GPU) on a private runtime folder,
  when `sway` is on the PATH; the input checks also need `wev` (and `stdbuf`, to read it line by line). CI installs
  them on its Ubuntu runner.
- **Wayland, through the portal** (`internal/desktop/portal`): the unit tests cover the consent rules with a fake
  backend (nothing asked until a person shares, a refusal kept, the grant dropped once stopped at the machine, no
  asking while locked), matching streams to outputs and the pointer from SPA_META_Cursor. `helper_test.go` runs the
  real `inaba-desktop-helper serve` over a socketpair, as the host does: `TestTheHelperSharesThroughThePortal` against
  a fake xdg-desktop-portal of the test's own (godbus) on a private session bus, with PipeWire, WirePlumber, a
  GStreamer `videotestsrc` node as the screen and a headless Sway for the outputs; `TestTheHelperSharesGNOMEDirectly`
  against a real Mutter run headless (`mutter --headless --wayland --no-x11`, with and without `--virtual-monitor`)
  for GNOME's own API. They need `dbus-daemon`, `pipewire`, `wireplumber`, `pw-dump`, `gst-launch-1.0` (with
  gstreamer1.0-pipewire) and `sway`, or `mutter`, and build the helper with `go build` unless `INABA_HELPER` names
  one; missing, they skip. `internal/desktophelper/pipewire`'s own test reads a GStreamer stream the same way.

## In containers

Each compositor version that matters has an image in `contrib/desktop-test/`:

| Image | What it covers |
| --- | --- |
| `sway-ubuntu.Dockerfile` | Sway 1.9: wlr-screencopy only, the pointer drawn in |
| `sway-arch.Dockerfile` | the current Sway: ext-image-copy-capture with its cursor session, the pointer sent apart |
| `portal-ubuntu.Dockerfile` | inaba-desktop-helper: PipeWire, WirePlumber, GStreamer and Sway behind the fake portal, and Mutter 46 headless |

`TestInContainers` builds the images, builds the tests and the helper without cgo (`CGO_ENABLED=0 go test -c`, and
`go build ./cmd/inaba-desktop-helper`, which loads libpipewire from the image at run time), and runs the Wayland tests
in each container, failing (not skipping) when what they need is missing there. It takes minutes the
first time, so it runs only when asked, and skips without docker:

```sh
INABA_DESKTOP_CONTAINERS=1 go test ./internal/desktop -run TestInContainers -v
# with a user just added to the docker group, before signing in again:
sg docker -c 'INABA_DESKTOP_CONTAINERS=1 go test ./internal/desktop -run TestInContainers -v'
```

To look at a failure by hand, run one image with the test binary mounted:

```sh
CGO_ENABLED=0 go test -c -o /tmp/t/desktop.test ./internal/desktop
docker run --rm -e INABA_WANT_SWAY=1 -e INABA_TEST_SHOTS=/shots -v /tmp/shots:/shots -v /tmp/t:/t:ro \
  inaba-test-sway-arch /t/desktop.test -test.run '^TestTheWaylandScreen' -test.v
```

`INABA_TEST_SHOTS` saves the screenshots of a pointer check that failed; the test prints Sway's log on failure, and
`-e WAYLAND_DEBUG=server` puts every request and event in it. The images are the tests' own (`inaba-test-*`): remove
them with `docker rmi` when done; leave every other container and image on the machine alone.

Known: Sway 1.9's pixman renderer draws nothing on a flipped output, so those cases skip there; the Arch image covers
them.

To run the helper's tests in their image by hand:

```sh
CGO_ENABLED=0 go test -c -o /tmp/t/portal.test ./internal/desktop/portal
CGO_ENABLED=0 go build -o /tmp/t/inaba-desktop-helper ./cmd/inaba-desktop-helper
docker run --rm -e INABA_WANT_PORTAL=1 -e INABA_HELPER=/t/inaba-desktop-helper -v /tmp/t:/t:ro \
  inaba-test-portal-ubuntu /t/portal.test -test.run '^TestTheHelper' -test.v
```

Not in a container: the real GNOME and KDE portals (xdg-desktop-portal-gnome and -kde), whose dialog no one is there to
answer, so the fake portal stands in for them.

## By hand, before a release

What no container shows: a real Hyprland (with `ecosystem.enforce_permissions` on and off), niri (screencopy, the
pointer drawn in), two monitors at different scales, and typing into an XWayland program (a keymap taken late shows as
dropped or wrong characters: it must pass).

On GNOME (47 or later) and KDE Plasma (6.3 or later), and COSMIC, through the portal: the first open of the desktop in
a client puts up the system's dialog and nothing before it does (not the host starting, not the settings page, not an
agent's tool, which says to open the desktop in inaba); the hint goes from waiting to live without a reload; the host
restarted shares again with no dialog; Stop sharing in the system's indicator asks again on the next open; a locked
screen is not asked at; a refusal is not asked again within a minute; two monitors, one at 1.5; the pointer sent apart
(its image and place); typing a character outside the layout gives a clean error. With Share GNOME without asking: no
dialog at all, and a `gnome-shell --headless` session gets a virtual monitor of the Size.
