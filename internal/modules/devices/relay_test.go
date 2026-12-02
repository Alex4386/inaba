package devices

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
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

// While a person has a device the agent's commands that act wait, answer before the agent gives
// up having done nothing, and go on once it is given back; reading goes on all along.
func TestPeopleAndAgentsTakeTurns(t *testing.T) {
	var seen []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, string(b))
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":"1","result":{"ok":true}}`)
	}))
	defer daemon.Close()
	s := &service{dir: t.TempDir(), state: &inabav1.DeviceState{Sessions: []*inabav1.DeviceSession{{DeviceId: "d", ThreadId: "t1", Agent: true}}}, changed: make(chan struct{})}
	port := strconv.Itoa(daemon.Listener.Addr().(*net.TCPAddr).Port)
	_ = os.MkdirAll(s.daemonDir(), 0o700)
	if err := os.WriteFile(filepath.Join(s.daemonDir(), "daemon.json"), []byte(`{"httpPort":`+port+`,"token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.startRelay(); err != nil {
		t.Fatal(err)
	}
	defer s.relayListener.Close()
	callBudget = 100 * time.Millisecond
	t.Cleanup(func() { callBudget = 45 * time.Second })
	send := func(command string) (int, string) {
		body := `{"jsonrpc":"2.0","id":"7","method":"agent_device.command","params":{"session":"` + agentSession("t1", "d") + `","command":"` + command + `"}}`
		res, err := http.Post(s.relayURL()+"/rpc", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(got)
	}
	holders := func() []*inabav1.DeviceHolder { st, _ := s.snapshot(); return st.Holders }

	if send("snapshot"); len(holders()) != 0 {
		t.Fatal("reading took the device")
	}
	if send("press"); len(holders()) != 1 || holders()[0].Control != inabav1.DeviceControl_DEVICE_CONTROL_AGENT || holders()[0].AgentThreadId != "t1" {
		t.Fatalf("acting did not take the device: %v", holders())
	}
	if _, err := s.SetDeviceControl(rpc.Trusted(context.Background()), &inabav1.SetDeviceControlRequest{DeviceId: "d", Control: inabav1.DeviceControl_DEVICE_CONTROL_USER}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("taken with no thread, past its seat")
	}
	if _, err := s.SetDeviceControl(rpc.Trusted(context.Background()), &inabav1.SetDeviceControlRequest{DeviceId: "d", ThreadId: "t1", Control: inabav1.DeviceControl_DEVICE_CONTROL_AGENT}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("a person handed the device to the agent")
	}
	if _, err := s.SetDeviceControl(rpc.Trusted(context.Background()), &inabav1.SetDeviceControlRequest{DeviceId: "d", ThreadId: "t1", Control: inabav1.DeviceControl_DEVICE_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	before := len(seen)
	if code, got := send("press"); code != http.StatusInternalServerError || !strings.Contains(got, `"id":"7"`) || !strings.Contains(got, "has taken the device") || len(seen) != before {
		t.Fatalf("while a person has it: %d %s", code, got)
	}
	if send("screenshot"); len(seen) != before+1 {
		t.Fatal("reading waited on a person")
	}
	if _, err := s.SetDeviceControl(rpc.Trusted(context.Background()), &inabav1.SetDeviceControlRequest{DeviceId: "d", ThreadId: "t1"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := send("press"); code != http.StatusOK || len(seen) != before+2 {
		t.Fatal("the agent did not go on once given back")
	}
	s.agentDone("t1")
	if len(holders()) != 0 {
		t.Fatalf("the turn ended and the agent kept the device: %v", holders())
	}
}

// A device someone took with no one watching is given back, so the agent does not wait on no one.
func TestATakenDeviceNoOneWatchesIsGivenBack(t *testing.T) {
	unwatchedGrace = 10 * time.Millisecond
	t.Cleanup(func() { unwatchedGrace = 10 * time.Second })
	s := &service{state: &inabav1.DeviceState{}, changed: make(chan struct{})}
	s.view("d", 1)
	if _, err := s.SetDeviceControl(rpc.Trusted(context.Background()), &inabav1.SetDeviceControlRequest{DeviceId: "d", ThreadId: "t1", Control: inabav1.DeviceControl_DEVICE_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if st, _ := s.snapshot(); len(st.Holders) != 1 {
		t.Fatal("given back while watched")
	}
	s.view("d", -1)
	time.Sleep(50 * time.Millisecond)
	if st, _ := s.snapshot(); len(st.Holders) != 0 {
		t.Fatalf("kept with no one watching: %v", st.Holders)
	}
}
