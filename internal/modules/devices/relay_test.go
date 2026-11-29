package devices

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A tap passes through the relay as it was, and where it landed is noted on the thread's session.
func TestRelayNotesTouches(t *testing.T) {
	answer := `{"type":"progress"}` + "\n" + `{"type":"response","response":{"jsonrpc":"2.0","id":"1","result":{"ok":true,"data":{"x":539,"y":2337,"referenceWidth":1080,"referenceHeight":2395}}}}` + "\n"
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, answer) }))
	defer daemon.Close()
	s := &service{dir: t.TempDir(), state: &inabav1.DeviceState{Sessions: []*inabav1.DeviceSession{
		{DeviceId: "emulator-5554", ThreadId: "t1", Agent: true},
		{DeviceId: "emulator-5554", ThreadId: "t2"},
	}}, changed: make(chan struct{})}
	port := strconv.Itoa(daemon.Listener.Addr().(*net.TCPAddr).Port)
	_ = os.MkdirAll(s.daemonDir(), 0o700)
	if err := os.WriteFile(filepath.Join(s.daemonDir(), "daemon.json"), []byte(`{"httpPort":`+port+`,"token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.startRelay(); err != nil {
		t.Fatal(err)
	}
	defer s.relayListener.Close()
	for i := 1; i <= 2; i++ {
		body := `{"jsonrpc":"2.0","method":"agent_device.command","params":{"session":"` + agentSession("t1", "emulator-5554") + `","command":"press","positionals":["@e2"]}}`
		res, err := http.Post(s.relayURL()+"/rpc", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(got) != answer {
			t.Fatalf("passed on %q", got)
		}
		s.mu.Lock()
		touch := s.state.Sessions[0].Touch
		s.mu.Unlock()
		if touch.GetX() != 539 || touch.GetY() != 2337 || touch.GetWidth() != 1080 || touch.GetAction() != "press" || touch.GetSeq() != uint64(i) {
			t.Fatalf("touch %d: %v", i, touch)
		}
		if s.state.Sessions[1].Touch != nil {
			t.Fatal("another thread's session was touched")
		}
	}
	// An answer that is not streamed is the JSON-RPC answer alone, as for iOS; a tap at a point
	// says no size, and keeps the last one said.
	s.touched(rpcCommand{Session: agentSession("t1", "emulator-5554"), Command: "press"}, []byte(`{"jsonrpc":"2.0","id":"1","result":{"ok":true,"data":{"x":195,"y":792,"referenceWidth":390,"referenceHeight":844}}}`))
	s.touched(rpcCommand{Session: agentSession("t1", "emulator-5554"), Command: "press"}, []byte(`{"jsonrpc":"2.0","id":"2","result":{"ok":true,"data":{"x":200,"y":300,"targetKind":"point"}}}`))
	if touch := s.state.Sessions[0].Touch; touch.GetX() != 200 || touch.GetY() != 300 || touch.GetWidth() != 390 || touch.GetHeight() != 844 || touch.GetSeq() != 4 {
		t.Fatalf("plain answers: %v", touch)
	}
}
