package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
)

func TestPageAudioIsRead(t *testing.T) {
	a := pageAudio("48000,2,AAABAAIAAwA=")
	if a == nil || a.SampleRate != 48000 || a.Channels != 2 || len(a.Pcm) != 8 {
		t.Fatalf("read %v", a)
	}
	for _, bad := range []string{"", "48000,2", "x,2,AAAA", "48000,0,AAAA", "0,2,AAAA", "48000,2,!!", "48000,2,AAAA AA", "48000,2,AAA="} {
		if pageAudio(bad) != nil {
			t.Errorf("%q read", bad)
		}
	}
}

// A viewer that asks for the sound hears the page, and again after it navigates; none comes while it is silent,
// and the capture stops once no one listens.
func TestAListenerHearsThePage(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	if _, err := exec.LookPath("npx"); err != nil {
		t.Skip("no Node on this machine")
	}
	ctx := rpc.Trusted(context.Background())
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(h, h, module.DataDir(h.DataDir()), module.Store{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	if err := h.Contribute([]module.Contribution{s.contribution()}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)
	client := inabav1connect.NewBrowserServiceClient(connect.NewClient(connecthttp.NewTransport(api.Client(), api.URL)))
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<!doctype html><title>tone</title><script>function tone() { const c = new AudioContext(); const o = c.createOscillator(); o.connect(c.destination); o.start(); }</script>`))
	}))
	t.Cleanup(site.Close)
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	st, err := client.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: th.Id, Url: site.URL + "/one"})
	if err != nil {
		t.Fatal(err)
	}
	pageID := st.Pages[0].Id
	// The tone starts as from a click, which a page's sound waits on.
	tone := func() {
		t.Helper()
		p, err := find(s.running(th.Id), pageID, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (proto.RuntimeEvaluate{Expression: "tone()", UserGesture: true}).Call(p); err != nil {
			t.Fatal(err)
		}
	}

	listening, stop := context.WithTimeout(ctx, 60*time.Second)
	defer stop()
	frames, err := client.WatchPage(listening, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: pageID, Audio: true})
	if err != nil {
		t.Fatal(err)
	}
	// What comes within d: a frame's sound, or none.
	sound := make(chan *inabav1.PageAudio, 64)
	go func() {
		for {
			f, err := frames.Receive()
			if err != nil {
				close(sound)
				return
			}
			if f.Audio != nil {
				sound <- f.Audio
			}
		}
	}()
	heard := func(d time.Duration) *inabav1.PageAudio {
		t.Helper()
		select {
		case a := <-sound:
			return a
		case <-time.After(d):
			return nil
		}
	}
	if a := heard(1500 * time.Millisecond); a != nil {
		t.Fatalf("sound from a silent page: %d bytes", len(a.Pcm))
	}
	tone()
	a := heard(10 * time.Second)
	if a == nil || a.SampleRate != 48000 || a.Channels != 2 || len(a.Pcm) == 0 {
		t.Fatalf("no tone heard: %v", a)
	}
	loud := false
	for i := 0; i+1 < len(a.Pcm); i += 2 {
		if v := int16(a.Pcm[i]) | int16(a.Pcm[i+1])<<8; v > 1000 || v < -1000 {
			loud = true
			break
		}
	}
	if !loud {
		t.Fatal("the tone came as silence")
	}

	// A new document is silent until it plays, then heard too.
	if _, err := client.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: th.Id, PageId: pageID, Url: site.URL + "/two"}); err != nil {
		t.Fatal(err)
	}
	for heard(1500*time.Millisecond) != nil {
	}
	tone()
	if heard(10*time.Second) == nil {
		t.Fatal("no tone heard after navigating")
	}

	stop()
	for range 100 {
		s.mu.Lock()
		n := len(s.listens)
		s.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("still capturing with no one listening")
}
