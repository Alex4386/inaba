package host

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
)

// Every procedure held to the driver names its thread, or the check would let it through unseen.
func TestSeatedProceduresNameTheirThread(t *testing.T) {
	for procedure := range seated {
		service, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
		d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service))
		if err != nil {
			t.Fatalf("%s: %v", procedure, err)
		}
		m := d.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(method))
		if m == nil {
			t.Fatalf("%s: no such method", procedure)
		}
		if f := m.Input().Fields().ByName("thread_id"); f == nil || f.Kind() != protoreflect.StringKind {
			t.Errorf("%s: %s has no thread_id", procedure, m.Input().FullName())
		}
	}
}

// Handing a terminal or a thread's shell to an agent is held to the seat of the thread named; the modules check the rest.
func TestSharingATerminalIsSeated(t *testing.T) {
	for _, p := range []string{inabav1connect.HostTerminalServiceShareHostTerminalProcedure, inabav1connect.ShellServiceShareShellProcedure} {
		if !seated[p] {
			t.Errorf("anyone may call %s", p)
		}
	}
}

// seatClient serves h's API and returns how to call it as a person, and how to tell it who drives, as the server.
func seatClient(t *testing.T, h *Host) (transport connect.Transport, as func(user, permissions string) context.Context, tell func(seq uint64, drivers map[string]string)) {
	t.Helper()
	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	// Not asServer: each call here says its own permissions, as the server would.
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	transport = connecthttp.NewTransport(srv.Client(), srv.URL)
	alerts := inabav1connect.NewAlertServiceClient(connect.NewClient(transport))
	as = func(user, permissions string) context.Context {
		cctx, info := connect.NewClientContext(context.Background())
		info.RequestHeader().Set(rpc.UserHeader, user)
		info.RequestHeader().Set(rpc.PermissionsHeader, permissions)
		return cctx
	}
	tell = func(seq uint64, drivers map[string]string) {
		t.Helper()
		if _, err := alerts.SetSeats(context.Background(), &inabav1.SetSeatsRequest{Seq: seq, Drivers: drivers}); err != nil {
			t.Fatal(err)
		}
	}
	return transport, as, tell
}

// refused is a call refused for the seat, not one let through to the handler, which answers whatever it answers.
func refused(err error) bool { return connect.CodeOf(err) == connect.CodePermissionDenied }

// Changes to a thread someone drives are theirs and an administrator's alone, whichever way the call comes; a
// host whose server never says who drives holds no one to a seat.
func TestSeatHoldsChangesToTheDriver(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	transport, as, tell := seatClient(t, h)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(transport))
	git := inabav1connect.NewGitServiceClient(connect.NewClient(transport))

	interrupt := func(user, permissions, thread string) bool {
		_, err := threads.Interrupt(as(user, permissions), &inabav1.InterruptRequest{ThreadId: thread})
		return refused(err)
	}

	if interrupt("bob", "", "t1") {
		t.Fatal("refused before the server said who drives (an older server)")
	}
	tell(10, map[string]string{"t1": "alice"})
	for _, c := range []struct {
		name, user, permissions, thread string
		refused                         bool
	}{
		{"the driver", "alice", "", "t1", false},
		{"someone else", "bob", "projects,host-settings", "t1", true},
		{"an administrator", "bob", rpc.PermDriveAny, "t1", false},
		{"no person (a webhook)", "", "", "t1", false},
		{"a free thread", "bob", "", "t2", false},
	} {
		if got := interrupt(c.user, c.permissions, c.thread); got != c.refused {
			t.Errorf("%s: refused %v, want %v", c.name, got, c.refused)
		}
	}
	// Not only the conversation: the thread's folder too.
	if _, err := git.Commit(as("bob", ""), &inabav1.GitCommitRequest{ThreadId: "t1", Message: "m"}); !refused(err) {
		t.Errorf("someone else committed in the driven thread: %v", err)
	}
	// Reading stays open to everyone.
	if _, err := threads.GetThread(as("bob", ""), &inabav1.GetThreadRequest{ThreadId: "t1"}); refused(err) {
		t.Error("someone else was refused a read")
	}
	// A late, older word does not undo the newer one.
	tell(5, nil)
	if !interrupt("bob", "", "t1") {
		t.Error("an older call freed the seat")
	}
	tell(11, nil)
	if interrupt("bob", "", "t1") {
		t.Error("still refused once the seat is free")
	}
}

// A thread's terminal is watched by others at its driver's size: attaching does not resize it, as Resize would not.
func TestSeatKeepsTheDriversTerminalSize(t *testing.T) {
	// Made before the host, so it is removed after the host has closed the terminal: Windows cannot remove a folder a process is in.
	dir := t.TempDir()
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SetMode(ctx, &inabav1.SetModeRequest{ThreadId: th.Id, Mode: inabav1.ThreadMode_THREAD_MODE_TERMINAL}); err != nil {
		t.Fatal(err)
	}
	transport, as, tell := seatClient(t, h)
	terms := inabav1connect.NewTerminalServiceClient(connect.NewClient(transport))
	tell(1, map[string]string{th.Id: "alice"})
	// The first chunk of an attach says the terminal's size.
	cols := func(user, permissions string, cols uint32) uint32 {
		t.Helper()
		out, err := terms.Attach(as(user, permissions), &inabav1.AttachRequest{ThreadId: th.Id, Cols: cols, Rows: 30})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		first, err := out.Receive()
		if err != nil {
			t.Fatal(err)
		}
		return first.Cols
	}
	if got := cols("alice", "", 120); got != 120 {
		t.Fatalf("the driver's attach left the terminal %d wide", got)
	}
	if got := cols("bob", "", 100); got != 120 {
		t.Fatalf("someone else's attach made the terminal %d wide", got)
	}
	if got := cols("carol", rpc.PermDriveAny, 90); got != 90 {
		t.Fatalf("an administrator's attach left the terminal %d wide", got)
	}
}

// Of UpdateThread, only what changes the running work (its agent, its language) is held to the driver; a title, a
// pin and archiving are anyone's on the host.
func TestSeatHoldsOnlyTheWorkOfUpdateThread(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	th, err := h.CreateThread(Trusted(context.Background()), &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	transport, as, tell := seatClient(t, h)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(transport))
	tell(1, map[string]string{th.Id: "alice"})
	title, on, lang, prov := "Renamed", true, "ja", "fake"
	for _, c := range []struct {
		name, user string
		req        *inabav1.UpdateThreadRequest
		refused    bool
	}{
		{"a title", "bob", &inabav1.UpdateThreadRequest{Title: &title}, false},
		{"a pin", "bob", &inabav1.UpdateThreadRequest{Pinned: &on}, false},
		{"archiving", "bob", &inabav1.UpdateThreadRequest{Archived: &on}, false},
		{"the language", "bob", &inabav1.UpdateThreadRequest{Language: &lang}, true},
		{"the provider", "bob", &inabav1.UpdateThreadRequest{Provider: &prov}, true},
		{"a title with the language", "bob", &inabav1.UpdateThreadRequest{Title: &title, Language: &lang}, true},
		{"the driver's language", "alice", &inabav1.UpdateThreadRequest{Language: &lang}, false},
	} {
		c.req.ThreadId = th.Id
		_, err := threads.UpdateThread(as(c.user, ""), c.req)
		if refused(err) != c.refused {
			t.Errorf("%s by %s: %v, want refused %v", c.name, c.user, err, c.refused)
		}
		if !c.refused && err != nil {
			t.Errorf("%s by %s: %v", c.name, c.user, err)
		}
	}
}
