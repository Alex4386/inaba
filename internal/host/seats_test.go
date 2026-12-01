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

// Changes to a thread someone drives are theirs and an administrator's alone, whichever way the call comes; a
// host whose server never says who drives holds no one to a seat.
func TestSeatHoldsChangesToTheDriver(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	// Not asServer: each call here says its own permissions, as the server would.
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	transport := connecthttp.NewTransport(srv.Client(), srv.URL)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(transport))
	git := inabav1connect.NewGitServiceClient(connect.NewClient(transport))
	alerts := inabav1connect.NewAlertServiceClient(connect.NewClient(transport))
	ctx := context.Background()

	as := func(user, permissions string) context.Context {
		cctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set(rpc.UserHeader, user)
		info.RequestHeader().Set(rpc.PermissionsHeader, permissions)
		return cctx
	}
	// Refused for the seat, or let through to the handler, which answers whatever it answers for a made-up thread.
	refused := func(err error) bool { return connect.CodeOf(err) == connect.CodePermissionDenied }
	interrupt := func(user, permissions, thread string) bool {
		_, err := threads.Interrupt(as(user, permissions), &inabav1.InterruptRequest{ThreadId: thread})
		return refused(err)
	}
	tell := func(seq uint64, drivers map[string]string) {
		t.Helper()
		if _, err := alerts.SetSeats(ctx, &inabav1.SetSeatsRequest{Seq: seq, Drivers: drivers}); err != nil {
			t.Fatal(err)
		}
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
