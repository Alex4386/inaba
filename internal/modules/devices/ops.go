package devices

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

const (
	// Longer than the hub's own 30s simctl timeout, so its error comes first.
	listTimeout       = 40 * time.Second
	bootTimeout       = 3 * time.Minute
	screenshotTimeout = 20 * time.Second
	// The hub's Android shutdown waits up to 30s for the emulator to leave adb.
	shutdownTimeout = 45 * time.Second
	// The most of a hub's diagnostics passed on: they can hold a whole stderr dump.
	maxDiagnostics = 2000
)

// client calls a running hub's API.
type client struct {
	origin, token string
	// The Android SDK's folder, empty when there is none.
	sdk string
}

// vendor is the hub's streamer for a platform's devices.
func vendor(platform string) string {
	if platform == "ios" {
		return "/vendor/serve-sim"
	}
	return "/vendor/serve-emu"
}

// call sends a request to the hub and decodes its JSON answer into out, if out is set.
func (c client) call(ctx context.Context, method, path string, body any, timeout time.Duration, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("the device hub did not answer within %s", timeout)
		}
		return errors.New("the device hub did not answer")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the device hub refused it (%s)", res.Status)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return errors.New("the device hub's answer could not be read")
	}
	return nil
}

type hubDevice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Platform string `json:"platform"`
	Booted   bool   `json:"booted"`
	Physical bool   `json:"physical"`
}

type hubError struct {
	Message string `json:"message"`
	Error   string `json:"error"`
}

type hubResult struct {
	OK     bool       `json:"ok"`
	ID     string     `json:"id"`
	Serial string     `json:"serial"`
	Error  string     `json:"error"`
	Errors []hubError `json:"errors"`
}

func bound(s string) string {
	if len(s) > maxDiagnostics {
		return s[:maxDiagnostics-3] + "..."
	}
	return s
}

// list is the hub's devices, and what it could not list, for people to read.
func (c client) list(ctx context.Context) ([]*inabav1.Device, string, error) {
	var listed struct {
		Simulators []hubDevice `json:"simulators"`
		Emulators  []hubDevice `json:"emulators"`
		Errors     []hubError  `json:"errors"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/devices", nil, listTimeout, &listed); err != nil {
		return nil, "", err
	}
	var out []*inabav1.Device
	for _, d := range append(listed.Simulators, listed.Emulators...) {
		out = append(out, &inabav1.Device{Id: d.ID, Name: d.Name, Version: d.Version, Platform: d.Platform, Booted: d.Booted, Physical: d.Physical})
	}
	var notes []string
	for _, e := range listed.Errors {
		notes = append(notes, e.Message)
	}
	// The hub lists only the AVDs that have run before; the emulator knows all of them.
	if c.sdk != "" {
		avds, err := listAVDs(ctx, filepath.Join(c.sdk, "emulator", "emulator"))
		if err != nil {
			notes = append(notes, "Could not list Android virtual devices (emulator -list-avds): "+err.Error())
		}
		out = mergeAVDs(out, avds)
	}
	// Likewise for Apple's simulators: only those used before are listed, and simctl knows all.
	if runtime.GOOS == "darwin" {
		sims, err := listSimulators(ctx)
		if err != nil {
			notes = append(notes, "Could not list iOS Simulators (xcrun simctl list devices): "+err.Error())
		}
		out = mergeSimulators(out, sims)
	}
	return out, bound(strings.Join(notes, "\n")), nil
}

// listSimulators is simctl's own list of the simulators that can run, as its JSON; a seam for tests.
var listSimulators = func(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "xcrun", "simctl", "list", "devices", "available", "-j").Output()
}

// iosRuntime finds the iOS version in a simulator runtime's name, as in SimRuntime.iOS-18-2.
var iosRuntime = regexp.MustCompile(`\.iOS-(\d+)-(\d+)`)

// mergeSimulators adds the iOS Simulators the hub did not list, from simctl's JSON.
func mergeSimulators(devices []*inabav1.Device, simctl []byte) []*inabav1.Device {
	var listed struct {
		Devices map[string][]struct {
			UDID, Name, State string
			IsAvailable       bool
		} `json:"devices"`
	}
	if json.Unmarshal(simctl, &listed) != nil {
		return devices
	}
	// In the runtimes' order, so the list does not shuffle between refreshes.
	for _, runtime := range slices.Sorted(maps.Keys(listed.Devices)) {
		m := iosRuntime.FindStringSubmatch(runtime)
		if m == nil {
			continue
		}
		for _, sim := range listed.Devices[runtime] {
			if !sim.IsAvailable || slices.ContainsFunc(devices, func(d *inabav1.Device) bool { return d.Id == sim.UDID }) {
				continue
			}
			devices = append(devices, &inabav1.Device{Id: sim.UDID, Name: sim.Name, Platform: "ios", Version: "iOS " + m[1] + "." + m[2], Booted: sim.State == "Booted"})
		}
	}
	return devices
}

// listAVDs is the names of the AVDs the emulator knows; none when it is not installed.
func listAVDs(ctx context.Context, emulator string) ([]string, error) {
	if runtime.GOOS == "windows" {
		emulator += ".exe"
	}
	if _, err := os.Stat(emulator); err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	stdout, err := exec.CommandContext(ctx, emulator, "-list-avds").Output()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(stdout), "\n") {
		// The emulator can log to stdout before the list.
		if line = strings.TrimSpace(line); line != "" && !strings.Contains(line, " ") {
			names = append(names, line)
		}
	}
	return names, nil
}

// mergeAVDs adds the AVDs the hub did not list, by name, as turned-off devices.
func mergeAVDs(devices []*inabav1.Device, avds []string) []*inabav1.Device {
	for _, name := range avds {
		if !slices.ContainsFunc(devices, func(d *inabav1.Device) bool { return d.Platform == "android" && d.Name == name }) {
			devices = append(devices, &inabav1.Device{Id: name, Name: name, Platform: "android", Version: "Android"})
		}
	}
	return devices
}

// boot turns a device on, and readies an iOS one's stream.
func (c client) boot(ctx context.Context, d *inabav1.Device) error {
	var res hubResult
	if err := c.call(ctx, http.MethodPost, "/api/devices/boot", map[string]string{"platform": d.Platform, "id": d.Id, "name": d.Name}, bootTimeout, &res); err != nil {
		return err
	}
	if !res.OK {
		why := []string{}
		for _, s := range append([]string{res.Error}, flatten(res.Errors)...) {
			if strings.TrimSpace(s) != "" {
				why = append(why, s)
			}
		}
		return fmt.Errorf("the device did not boot: %s", bound(strings.Join(why, "\n\n")))
	}
	return c.attach(ctx, d)
}

func flatten(errs []hubError) []string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Message, e.Error)
	}
	return out
}

// attach readies a booted device's stream: booting alone gives an iOS Simulator no streamer,
// and starting one is harmless when it has one.
func (c client) attach(ctx context.Context, d *inabav1.Device) error {
	if d.Platform != "ios" {
		return nil
	}
	return c.call(ctx, http.MethodPost, vendor("ios")+"/grid/api/start", map[string]string{"udid": d.Id}, bootTimeout, nil)
}

// shutdown turns a device off. An iOS Simulator goes through its streamer, which lets go
// of the device's capture first.
func (c client) shutdown(ctx context.Context, d *inabav1.Device) error {
	path, body := "/api/devices/shutdown", map[string]string{"platform": d.Platform, "id": d.Id}
	if d.Platform == "ios" {
		path, body = vendor("ios")+"/grid/api/shutdown", map[string]string{"udid": d.Id}
	}
	var res hubResult
	if err := c.call(ctx, http.MethodPost, path, body, shutdownTimeout, &res); err != nil {
		return err
	}
	if !res.OK {
		return fmt.Errorf("the device hub could not turn the device off: %s", bound(res.Error))
	}
	return nil
}

// screenshot is a PNG of the device's screen.
func (c client) screenshot(ctx context.Context, d *inabav1.Device) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, screenshotTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+vendor(d.Platform)+"/api/screenshot?device="+url.QueryEscape(d.Id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("the device hub did not answer")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the device hub could not take a screenshot (%s)", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<20))
}

// waitBooted waits until Android on the device has finished starting, within bootTimeout.
func (c client) waitBooted(ctx context.Context, serial string) error {
	adb := "adb"
	if c.sdk != "" {
		adb = filepath.Join(c.sdk, "platform-tools", "adb")
	}
	ctx, cancel := context.WithTimeout(ctx, bootTimeout)
	defer cancel()
	for {
		out, _ := exec.CommandContext(ctx, adb, "-s", serial, "shell", "getprop", "sys.boot_completed").Output()
		if strings.TrimSpace(string(out)) == "1" {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Android on %s did not finish starting in time", serial)
		case <-time.After(2 * time.Second):
		}
	}
}
