package devices

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
)

// fakeHub answers everything, and keeps the last request it was sent.
func fakeHub(t *testing.T) (*httptest.Server, *http.Request) {
	last := &http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*last = *r.Clone(context.Background())
		w.Header().Set("Set-Cookie", "hub=1")
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("hub"))
	}))
	t.Cleanup(srv.Close)
	return srv, last
}

func serve(s *service, r *http.Request) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	for pattern, h := range s.contribution().Routes {
		mux.Handle(pattern, h)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestTheProxyPassesOnlyTheHubsAllowedPaths(t *testing.T) {
	srv, _ := fakeHub(t)
	s := &service{hub: &hub{origin: srv.URL, token: "tok"}, state: &inabav1.DeviceState{}}
	for _, c := range []struct {
		method, path string
		ws, operate  bool
		want         int
	}{
		{"GET", "/api/devices", false, false, 200},
		{"GET", "/vendor/serve-sim/helper/ABC/stream.avcc", false, false, 200},
		{"POST", "/vendor/serve-sim/helper/ABC/webrtc/offer", false, false, 200},
		{"POST", "/api/devices", false, false, 405},
		{"GET", "/vendor/serve-emu/webrtc/offer", false, false, 405},
		{"POST", "/vendor/serve-emu/exec", false, true, 404},
		{"GET", "/vendor/serve-emu/exec", false, true, 404},
		{"POST", "/vendor/serve-sim/exec", false, true, 404},
		{"GET", "/api/devices/boot", false, true, 404},
		{"GET", "/vendor/serve-emu/ws", false, true, 426},
		{"GET", "/vendor/serve-emu/ws", false, false, 403},
		{"POST", "/vendor/serve-sim/helper/%2e%2e/webrtc/offer", false, false, 404},
		{"GET", "/api/devices", true, true, 404},
		{"GET", "/api/devices/ws", true, false, 200},
		{"GET", "/vendor/serve-emu/ws", true, false, 403},
		{"GET", "/vendor/serve-emu/ws", true, true, 200},
		{"POST", "/vendor/serve-emu/api/stream-settings", false, false, 403},
		{"POST", "/vendor/serve-emu/api/stream-settings", false, true, 200},
		{"GET", "/vendor/serve-emu/api/fold", false, false, 200},
		{"POST", "/vendor/serve-emu/api/fold", false, false, 403},
	} {
		r := httptest.NewRequest(c.method, hubPath+c.path, nil)
		if c.ws {
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
		}
		if c.operate {
			r.Header.Set(rpc.PermissionsHeader, "projects,"+rpc.PermThreadsAnywhere)
		}
		if got := serve(s, r).Code; got != c.want {
			t.Errorf("%s %s (ws %v, operate %v): %d, want %d", c.method, c.path, c.ws, c.operate, got, c.want)
		}
	}
}

func TestTheProxyRefusesSocketsFromOtherOrigins(t *testing.T) {
	srv, _ := fakeHub(t)
	s := &service{hub: &hub{origin: srv.URL, token: "tok"}, state: &inabav1.DeviceState{}}
	for _, c := range []struct {
		header, value string
		want          int
	}{
		{"Sec-Fetch-Site", "same-site", 403},
		{"Sec-Fetch-Site", "cross-site", 403},
		{"Origin", "https://blog.example.com", 403},
		{"Sec-Fetch-Site", "same-origin", 200},
		{"Origin", "http://example.com", 200},
		{"", "", 200},
	} {
		r := httptest.NewRequest("GET", hubPath+"/api/devices/ws", nil)
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("Upgrade", "websocket")
		if c.header != "" {
			r.Header.Set(c.header, c.value)
		}
		if got := serve(s, r).Code; got != c.want {
			t.Errorf("%s %q: %d, want %d", c.header, c.value, got, c.want)
		}
	}
}

func TestTheProxyScrubsHeaders(t *testing.T) {
	srv, last := fakeHub(t)
	s := &service{hub: &hub{origin: srv.URL, token: "tok"}, state: &inabav1.DeviceState{}}
	r := httptest.NewRequest("GET", hubPath+"/api/devices?x=1", nil)
	for k, v := range map[string]string{"Cookie": "inaba_session=s", "Authorization": "Bearer user", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "a", rpc.UserHeader: "u1", rpc.PermissionsHeader: "hosts", "Origin": "https://inaba.example"} {
		r.Header.Set(k, v)
	}
	w := serve(s, r)
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if last.URL.Path != "/api/devices" || last.URL.RawQuery != "x=1" {
		t.Errorf("hub was asked for %s", last.URL)
	}
	if got := last.Header.Get("Authorization"); got != "Bearer tok" {
		t.Errorf("authorization %q", got)
	}
	if got := last.Header.Get("Origin"); got != srv.URL {
		t.Errorf("origin %q", got)
	}
	for _, h := range []string{"Cookie", "X-Forwarded-Proto", "X-Forwarded-Host", rpc.UserHeader, rpc.PermissionsHeader} {
		if last.Header.Get(h) != "" {
			t.Errorf("%s reached the hub", h)
		}
	}
	for k, v := range map[string]string{"Cache-Control": "no-store, no-transform", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'; sandbox", "Set-Cookie": ""} {
		if got := w.Header().Get(k); got != v || len(w.Header().Values(k)) > 1 {
			t.Errorf("response %s %q, want %q once", k, w.Header().Values(k), v)
		}
	}
}

func TestTheProxyWaitsForTheHub(t *testing.T) {
	s := &service{state: &inabav1.DeviceState{}}
	if got := serve(s, httptest.NewRequest("GET", hubPath+"/api/devices", nil)).Code; got != 503 {
		t.Fatalf("status %d", got)
	}
}

func TestADevicesScreenshotIsTakenInProcess(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get("Authorization")
		_, _ = w.Write([]byte("png"))
	}))
	defer srv.Close()
	s := &service{hub: &hub{origin: srv.URL, token: "tok"}, state: &inabav1.DeviceState{Devices: []*inabav1.Device{{Id: "emulator-5554", Platform: "android"}}}}
	w := serve(s, httptest.NewRequest("GET", hubPath+"/vendor/serve-emu/api/screenshot?device=emulator-5554", nil))
	if w.Code != 200 || w.Body.String() != "png" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
	if asked != "POST /vendor/serve-emu/api/screenshot?device=emulator-5554 Bearer tok" {
		t.Fatalf("hub was asked %q", asked)
	}
}

func TestTheTokenIsReadFromTheHubsLink(t *testing.T) {
	for line, want := range map[string]string{
		"  Local: http://127.0.0.1:4100/?token=a1B2_c.3~d-e": "a1B2_c.3~d-e",
		"http://127.0.0.1:4100/?x=1&token=abc def":           "abc",
		"no link here": "",
		"mytoken=abc":  "",
	} {
		got := ""
		if m := tokenPattern.FindStringSubmatch(line); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

func TestTheHubListsOnlyThePlatformsTheHostHas(t *testing.T) {
	for _, c := range []struct{ goos, sdk, want string }{
		{"linux", "/sdk", "android"}, {"linux", "", "android"}, {"windows", "", "android"},
		{"darwin", "", "ios"}, {"darwin", "/sdk", ""},
	} {
		if got := hubPlatform(c.goos, c.sdk); got != c.want {
			t.Errorf("%s with SDK %q: %q", c.goos, c.sdk, got)
		}
	}
	if args := strings.Join(hubArgs("hub.mjs", 1, "ios"), " "); !strings.HasSuffix(args, "--platform ios") {
		t.Errorf("args: %s", args)
	}
	if args := strings.Join(hubArgs("hub.mjs", 1, ""), " "); strings.Contains(args, "--platform") {
		t.Errorf("args for both: %s", args)
	}
}

func TestRestartsBackOff(t *testing.T) {
	var b backoff
	var got []time.Duration
	for range 8 {
		got = append(got, b.after(time.Second))
	}
	want := []time.Duration{0, 1, 2, 4, 8, 16, 30, 30}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("delays %v", got)
		}
	}
	if d := b.after(2 * time.Minute); d != 0 {
		t.Fatalf("after a long run: %v", d)
	}
	if d := b.after(time.Second); d != time.Second {
		t.Fatalf("after a long run and a short one: %v", d)
	}
}

// fakeNPM puts an npm on the PATH that runs script, with the args, and counts its runs in a file.
func fakeNPM(t *testing.T, script string) (count func() int) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake npm is a shell script")
	}
	bin := t.TempDir()
	runs := filepath.Join(bin, "runs")
	body := "#!/bin/sh\necho x >> " + runs + "\necho 'npm ERR! //registry/:_authToken=secret' >&2\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		data, _ := os.ReadFile(runs)
		return strings.Count(string(data), "x")
	}
}

func TestTheHubIsInstalledThroughAStagingFolder(t *testing.T) {
	// npm install --prefix <staging> ...: make the entry under the prefix.
	runs := fakeNPM(t, `mkdir -p "$3/node_modules/expo-device-hub/dist/server" && touch "$3/node_modules/expo-device-hub/dist/server/cli.mjs"`)
	base := t.TempDir()
	entry, err := install(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	if entry != hubEntry(toolDir(base)) || !installed(toolDir(base)) {
		t.Fatalf("entry %s, installed %v", entry, installed(toolDir(base)))
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(toolDir(base)), ".staging-*"))
	if len(left) != 0 {
		t.Fatalf("staging left: %v", left)
	}
	if _, err := install(context.Background(), base); err != nil || runs() != 1 {
		t.Fatalf("a second install ran npm: %v, %d runs", err, runs())
	}
	// An install without its sentinel, as when npm was cut off, is done again.
	if err := os.Remove(filepath.Join(toolDir(base), ".install-complete")); err != nil {
		t.Fatal(err)
	}
	if _, err := install(context.Background(), base); err != nil || runs() != 2 {
		t.Fatalf("an unfinished install was kept: %v, %d runs", err, runs())
	}
}

func TestAFailedInstallSaysOnlyWhy(t *testing.T) {
	fakeNPM(t, "exit 3")
	base := t.TempDir()
	_, err := install(context.Background(), base)
	if err == nil || !strings.Contains(err.Error(), "exit code 3") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error: %v", err)
	}
	if _, statErr := os.Stat(toolDir(base)); !os.IsNotExist(statErr) {
		t.Fatalf("a failed install left its folder: %v", statErr)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(toolDir(base)), ".staging-*"))
	if len(left) != 0 {
		t.Fatalf("staging left: %v", left)
	}
}

func TestAnInstallWithoutTheProgramFails(t *testing.T) {
	fakeNPM(t, "exit 0")
	if _, err := install(context.Background(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "checking the installed program") {
		t.Fatalf("error: %v", err)
	}
}

func TestAVDsTheHubDidNotListAreAdded(t *testing.T) {
	listed := []*inabav1.Device{{Id: "emulator-5554", Name: "Pixel", Platform: "android", Booted: true}}
	got := mergeAVDs(listed, []string{"Pixel", "Fresh"})
	if len(got) != 2 || got[1].Id != "Fresh" || got[1].Booted || got[1].Platform != "android" {
		t.Fatalf("merged: %v", got)
	}
}

func TestSimulatorsTheHubDidNotListAreAdded(t *testing.T) {
	listed := []*inabav1.Device{{Id: "A", Name: "iPhone 17e", Platform: "ios", Booted: true}}
	got := mergeSimulators(listed, []byte(`{"devices":{
		"com.apple.CoreSimulator.SimRuntime.iOS-27-2":[
			{"udid":"A","name":"iPhone 17e","state":"Booted","isAvailable":true},
			{"udid":"B","name":"iPhone 17","state":"Shutdown","isAvailable":true},
			{"udid":"C","name":"Broken","state":"Shutdown","isAvailable":false}],
		"com.apple.CoreSimulator.SimRuntime.iOS-27-2-iPhone19-4":[{"udid":"D","name":"iPhone Duo","state":"Booted","isAvailable":true}],
		"com.apple.CoreSimulator.SimRuntime.watchOS-27-2":[{"udid":"W","name":"Watch","state":"Shutdown","isAvailable":true}]}}`))
	if len(got) != 3 || got[1].Id != "B" || got[1].Booted || got[1].Version != "iOS 27.2" || got[1].Platform != "ios" || got[2].Id != "D" || !got[2].Booted {
		t.Fatalf("merged: %v", got)
	}
	if got := mergeSimulators(listed, []byte("not json")); len(got) != 1 {
		t.Fatalf("merged from no list: %v", got)
	}
}

func TestWatchingListsTheDevices(t *testing.T) {
	// Not this machine's own simulators.
	real := listSimulators
	listSimulators = func(context.Context) ([]byte, error) { return []byte(`{"devices":{}}`), nil }
	defer func() { listSimulators = real }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"simulators":[],"emulators":[{"id":"emulator-5554","name":"Pixel","platform":"android","booted":true}],"errors":[]}`))
	}))
	defer srv.Close()
	noSDK(t)
	s := &service{life: context.Background(), hub: &hub{origin: srv.URL, token: "tok"}, state: &inabav1.DeviceState{}, changed: make(chan struct{})}
	server := connect.NewServer()
	inabav1connect.RegisterDevicesServiceHandler(server, s)
	mux := http.NewServeMux()
	if err := rpc.Mount(mux, server); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(mux)
	defer api.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := connect.NewClient(connecthttp.NewTransport(api.Client(), api.URL))
	stream, err := inabav1connect.NewDevicesServiceClient(client).WatchDeviceState(ctx, &inabav1.WatchDeviceStateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for {
		st, err := stream.Receive()
		if err != nil {
			t.Fatalf("no devices before the stream ended: %v", err)
		}
		if len(st.Devices) == 1 {
			return
		}
	}
}
