package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/modules"
	"github.com/Alex4386/inaba/internal/selfupdate"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/internal/tunnel"
	"github.com/Alex4386/inaba/internal/version"
	"github.com/Alex4386/inaba/pkg/provider"
	"github.com/Alex4386/inaba/scripts"
)

// The script served signs in to the server's own address by default, whatever its characters.
func TestInstallScriptServer(t *testing.T) {
	if installScript("", selfupdate.Release, false) != scripts.Install {
		t.Fatal("with no address, the script is served as it is")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh here")
	}
	for _, server := range []string{"https://inaba.example.com", `https://a.example/it's "$(id)"\`} {
		script := installScript(server, selfupdate.Release, false)
		line := ""
		for l := range strings.Lines(script) {
			if strings.HasPrefix(l, "default_server=") {
				line = l
			}
		}
		if line == "" || script == scripts.Install {
			t.Fatalf("%s: the placeholder was not filled", server)
		}
		out, err := exec.Command(sh, "-c", line+`printf %s "$default_server"`).Output()
		if err != nil || string(out) != server {
			t.Errorf("%s: the script has %q (%v)", server, out, err)
		}
	}
	if !strings.Contains(installScript("", selfupdate.PreRelease, false), "\nchannel=${INABA_CHANNEL:-pre-release}\n") {
		t.Error("a prerelease server's script does not default to prereleases")
	}
}

// install.ps1 is filled in the same way, quoted for PowerShell.
func TestInstallPowerShellServer(t *testing.T) {
	if installPowerShell("", selfupdate.Release, false) != scripts.InstallPS {
		t.Fatal("with no address, the script is served as it is")
	}
	if !strings.Contains(installPowerShell("", selfupdate.PreRelease, false), "\n$defaultChannel = 'pre-release'\n") {
		t.Error("a prerelease server's script does not default to prereleases")
	}
	for _, server := range []string{"https://inaba.example.com", "https://a.example/it's \"$(id)\"\\`’‘"} {
		script := installPowerShell(server, selfupdate.Release, false)
		line := ""
		for l := range strings.Lines(script) {
			if strings.HasPrefix(l, "$defaultServer = ") {
				line = l
			}
		}
		if line == "" || script == scripts.InstallPS {
			t.Fatalf("%s: the placeholder was not filled", server)
		}
		pwsh, err := exec.LookPath("pwsh")
		if err != nil {
			continue
		}
		// As a file, so no command line's quoting comes between, and written out as UTF-8 whatever the console's code page.
		file := filepath.Join(t.TempDir(), "line.ps1")
		if err := os.WriteFile(file, []byte("\ufeff"+line+"[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)\n[Console]::Out.Write($defaultServer)\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-File", file).Output()
		if err != nil || string(out) != server {
			t.Errorf("%s: the script has %q (%v)", server, out, err)
		}
	}
}

type echoProvider struct{}

func (echoProvider) ID() string { return "echo" }
func (echoProvider) Open(_ context.Context, _ provider.Config, emit provider.Emit) (provider.Session, error) {
	return echoSession{emit}, nil
}

type echoSession struct{ emit provider.Emit }

func (echoSession) NativeSessionID() string { return "n" }
func (s echoSession) Prompt(_ context.Context, p provider.Prompt) (string, error) {
	s.emit(&inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "echo " + p.Text}}})
	return "end_turn", nil
}
func (echoSession) Interrupt(context.Context) error               { return nil }
func (echoSession) Respond(context.Context, string, string) error { return nil }
func (echoSession) Close() error                                  { return nil }

func postJSON(t *testing.T, c *http.Client, url, token string, body any) (int, map[string]any) {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req, _ := http.NewRequest("POST", url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// Signs in, registers a host, connects it, and drives a turn on it through the relay.
func TestLoginHostAndRelayedTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := New(ctx, Config{DataPath: filepath.Join(testdir.New(t), "state.db")})
	if err != nil {
		t.Fatal(err)
	}
	// Before its folder goes: the hosts' links and what they started stop first.
	t.Cleanup(func() { s.Close() })
	if _, err := s.store.AddLocalUser("admin", "pw", false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.SetAccess("admin", true, nil); err != nil {
		t.Fatal(err)
	}
	handler, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	// Not for search engines, and said to anyone, signed in or not.
	if res, err := http.Get(srv.URL + "/robots.txt"); err != nil || res.StatusCode != 200 {
		t.Fatalf("robots.txt: %v %v", res, err)
	} else if body, _ := io.ReadAll(res.Body); string(body) != "User-agent: *\nDisallow: /\n" {
		t.Fatalf("robots.txt: %q", body)
	}
	if res, err := http.Get(srv.URL + "/install.sh"); err != nil || res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/x-shellscript") {
		t.Fatalf("install.sh: %v %v", res, err)
	} else if body, _ := io.ReadAll(res.Body); string(body) != installScript(srv.URL, selfupdate.ChannelOf(version.String()), true) {
		t.Fatal("install.sh: a server not told its address signs in at the one the script was fetched from, its plain http a guess")
	}
	// Only a trusted proxy says the scheme and host; anyone else's say is not taken.
	req, _ := http.NewRequest("GET", srv.URL+"/install.sh", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	if res, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else if body, _ := io.ReadAll(res.Body); !strings.Contains(string(body), "\ndefault_server='"+srv.URL+"'\n") {
		t.Fatal("install.sh: forwarded headers from a client that is not a trusted proxy were taken")
	}

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}

	if code, _ := postJSON(t, browser, srv.URL+"/v1/hosts", "", map[string]string{"name": "h"}); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated create host: %d", code)
	}
	if code, _ := postJSON(t, browser, srv.URL+"/v1/hosts/x/threads", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated relay: %d", code)
	}
	if code, _ := postJSON(t, browser, srv.URL+"/v1/auth/login", "", map[string]string{"username": "admin", "password": "nope"}); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	if code, body := postJSON(t, browser, srv.URL+"/v1/auth/login", "", map[string]string{"username": "admin", "password": "pw"}); code != 200 || body["name"] != "admin" {
		t.Fatalf("login: %d %v", code, body)
	}

	// The session cookie now signs requests; mint an API token for the scripted part.
	_, tok := postJSON(t, browser, srv.URL+"/v1/tokens", "", map[string]string{"name": "ci"})
	apiToken, _ := tok["secret"].(string)
	if !strings.HasPrefix(apiToken, "inaba_api_") {
		t.Fatalf("create token: %v", tok)
	}
	plain := &http.Client{}
	_, created := postJSON(t, plain, srv.URL+"/v1/hosts", apiToken, map[string]any{"name": "laptop", "shared": true})
	hostID, _ := created["host"].(map[string]any)["id"].(string)
	hostSecret, _ := created["secret"].(string)

	// A host secret is not a user credential.
	if code, _ := postJSON(t, plain, srv.URL+"/v1/hosts", hostSecret, map[string]string{"name": "x"}); code != http.StatusUnauthorized {
		t.Fatalf("host secret used as a user token: %d", code)
	}
	if code, _ := postJSON(t, plain, srv.URL+"/v1/hosts/"+hostID+"/threads", apiToken, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("relay to an offline host: %d", code)
	}
	// A host the server does not know is missing, not merely offline.
	if code, _ := postJSON(t, plain, srv.URL+"/v1/hosts/nohost/threads", apiToken, nil); code != http.StatusNotFound {
		t.Fatalf("relay to an unknown host: %d", code)
	}
	// Said apart from an error of the host's own, so the web waits for the host rather than show it.
	offline, _ := http.NewRequest("POST", srv.URL+"/v1/hosts/"+hostID+"/threads", nil)
	offline.Header.Set("Authorization", "Bearer "+apiToken)
	if res, err := plain.Do(offline); err != nil || res.Header.Get(unreachableHeader) != "unreachable" {
		t.Fatalf("relay to an offline host does not say the host was unreachable: %v %v", res, err)
	}

	h := host.New(echoProvider{})
	defer h.Close()
	hostHandler, _ := h.Handler()
	mods, err := modules.Start(h, modules.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	defer mods.Close()
	// The host must never see the user's credentials.
	// The server opens several streams to the host at once, so the handler runs concurrently.
	var leakedMu sync.Mutex
	var leaked string
	l, err := tunnel.Dial(ctx, srv.URL, hostSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakedMu.Lock()
		leaked += r.Header.Get("Authorization") + r.Header.Get("Cookie")
		leakedMu.Unlock()
		// A host's answer must not set cookies on the server's origin.
		w.Header().Set("Set-Cookie", sessionCookie+"=planted")
		hostHandler.ServeHTTP(w, r)
	}))
	for online := false; !online; time.Sleep(10 * time.Millisecond) {
		res, _ := s.ListHosts(ctx, nil)
		online = res.Hosts[0].Online
		// The host says what it runs on as it connects.
		if online && (res.Hosts[0].Os != runtime.GOOS || res.Hosts[0].Arch != runtime.GOARCH) {
			t.Fatalf("platform: %q %q", res.Hosts[0].Os, res.Hosts[0].Arch)
		}
	}
	// Another machine signed in as the same host is refused while this one answers.
	if _, err := tunnel.Dial(ctx, srv.URL, hostSecret); !errors.Is(err, tunnel.ErrInUse) {
		t.Fatalf("a second link of the same host: %v", err)
	}
	// What it runs on is asked once it connects, and kept, with when it was here, for while it is away.
	for i := 0; ; i++ {
		res, _ := s.ListHosts(ctx, nil)
		if res.Hosts[0].GetSystem().GetHostname() != "" && res.Hosts[0].LastSeen != nil {
			break
		}
		if i == 200 {
			t.Fatalf("the host's system was never recorded: %v", res.Hosts[0])
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Typed client through the relay, as the web UI uses it.
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Authorization", "Bearer "+apiToken)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(connecthttp.NewTransport(plain, srv.URL+"/hosts/"+hostID)))
	cwd := t.TempDir()
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "echo", Cwd: cwd})
	if err != nil {
		t.Fatal(err)
	}
	// A module's own REST route goes through the same relay: the files panel's downloads and pictures.
	if err := os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"a.txt", filepath.Join(cwd, "a.txt") + ":87"} {
		rawReq, _ := http.NewRequest("GET", srv.URL+"/v1/hosts/"+hostID+"/threads/"+th.Id+"/raw?path="+url.QueryEscape(path), nil)
		rawReq.Header.Set("Authorization", "Bearer "+apiToken)
		res, err := plain.Do(rawReq)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || string(body) != "raw" {
			t.Fatalf("raw file %q through the relay: %d %q, %v", path, res.StatusCode, body, err)
		}
		if res.Header.Get("Set-Cookie") != "" || res.Header.Get("Content-Security-Policy") != "sandbox; default-src 'none'" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("relayed answer's headers: %v", res.Header)
		}
	}
	// REST through the relay, as a script uses it.
	if code, body := postJSON(t, plain, srv.URL+"/v1/hosts/"+hostID+"/threads/"+th.Id+"/turns", apiToken, map[string]string{"text": "hi"}); code != 200 {
		t.Fatalf("start turn over REST: %d %v", code, body)
	}
	stream, err := threads.Subscribe(ctx, &inabav1.SubscribeRequest{ThreadId: th.Id})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var text string
	for {
		ev, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		text += ev.GetTextDelta().GetText()
		if ev.GetTurnEnded() != nil {
			break
		}
	}
	// The host's API has one address: the old nested form is gone.
	if code, _ := postJSON(t, plain, srv.URL+"/hosts/"+hostID+"/v1/threads", apiToken, nil); code != http.StatusNotFound {
		t.Fatalf("nested version path: %d", code)
	}
	if text != "echo hi" {
		t.Fatalf("relayed text = %q", text)
	}
	// The conversation as the host folds it comes through the relay too.
	logStream, err := threads.SubscribeLog(ctx, &inabav1.SubscribeLogRequest{ThreadId: th.Id, Tail: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := logStream.Receive(); err != nil {
		t.Fatal(err)
	} else if items := res.Log.Items; res.Thread.GetId() != th.Id || len(items) == 0 || items[0].Item.GetUser().GetText() != "hi" ||
		items[len(items)-1].Item.GetAssistant().GetText() != "echo hi" {
		t.Fatalf("relayed log: %v", res)
	}
	logStream.Close()
	leakedMu.Lock()
	seen := leaked
	leakedMu.Unlock()
	if seen != "" {
		t.Fatalf("credentials reached the host: %q", seen)
	}

	// An automation's webhook takes calls from outside, with no account: only its secret.
	code, made := postJSON(t, plain, srv.URL+"/v1/hosts/"+hostID+"/automations", apiToken, map[string]any{
		"name": "hook", "prompt": "got {{payload}}", "enabled": true, "webhook": true, "threadId": th.Id})
	hookSecret, _ := made["webhookSecret"].(string)
	hookID, _ := made["automation"].(map[string]any)["id"].(string)
	if code != 200 || hookSecret == "" {
		t.Fatalf("create automation over REST: %d %v", code, made)
	}
	if code, _ := postJSON(t, plain, srv.URL+"/hooks/"+hostID+"/"+hookID, apiToken, map[string]int{"n": 1}); code != http.StatusUnauthorized {
		t.Fatalf("webhook called with a user token: %d", code)
	}
	if code, _ := postJSON(t, plain, srv.URL+"/hooks/"+hostID+"/"+hookID, hookSecret, map[string]int{"n": 1}); code != http.StatusAccepted {
		t.Fatalf("webhook: %d", code)
	}
	for text = ""; !strings.Contains(text, `echo got {"n":1}`); time.Sleep(10 * time.Millisecond) {
		res, _ := threads.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
		text = ""
		for _, e := range res.Events {
			text += e.GetTextDelta().GetText()
		}
	}
	// An MCP sign-in's callback reaches the host with no account; the host turns away a state it did not hand out.
	if res, err := plain.Get(srv.URL + "/oauth/mcp/" + hostID + "/callback?state=nope&code=x"); err != nil || res.StatusCode != http.StatusBadRequest || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("MCP sign-in callback: %v %v", res, err)
	}
	leakedMu.Lock()
	seenAgain := leaked
	leakedMu.Unlock()
	if seenAgain != "" {
		t.Fatalf("credentials reached the host: %q", seenAgain)
	}

	// Logging out ends the cookie session.
	if code, _ := postJSON(t, browser, srv.URL+"/v1/auth/logout", "", nil); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := postJSON(t, browser, srv.URL+"/v1/tokens", "", map[string]string{"name": "x"}); code != http.StatusUnauthorized {
		t.Fatalf("session still valid after logout: %d", code)
	}
}

// The REST paths that skip sign-in come from the proto; these are the ones it gives today.
func TestPublicHasRESTPaths(t *testing.T) {
	for _, p := range []string{"/v1/config", "/v1/auth/login", "/v1/auth/onboard", "/v1/host-logins", "/v1/host-logins/poll", "/v1/host-tokens", "/v1/auth/passkey/begin", "/v1/auth/passkey"} {
		if !slices.Contains(public, p) {
			t.Errorf("public lacks %s: %v", p, public)
		}
	}
}
