package host

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/selfupdate"
	"github.com/Alex4386/inaba/internal/testdir"
)

// The automatic check is off until set, keeps to its interval, and remembers what it found;
// each person's ignored version is their own, and only those who may update see any of it.
func TestUpdateCheck(t *testing.T) {
	var newest atomic.Pointer[string]
	v1 := "v99.0.0"
	newest.Store(&v1)
	was := latestBuild
	latestBuild = func(context.Context, string) (*selfupdate.Build, error) {
		return &selfupdate.Build{Version: *newest.Load()}, nil
	}
	t.Cleanup(func() { latestBuild = was })
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	ctx := rpc.Trusted(context.Background())
	// Far ahead of the clock, so the loop's own first check, whenever it runs, is never the later one.
	t0 := time.Now().Add(1000 * time.Hour)

	if c, _ := h.GetUpdateCheck(ctx, &inabav1.GetUpdateCheckRequest{}); c.EveryHours != 0 {
		t.Fatalf("a host that never set it checks every %d hours", c.EveryHours)
	}
	h.checkForUpdate(t0)
	if c, _ := h.GetUpdateCheck(ctx, &inabav1.GetUpdateCheckRequest{}); c.Latest != "" {
		t.Fatalf("checked while off: %v", c)
	}
	if _, err := h.SetUpdateCheck(ctx, &inabav1.UpdateCheck{EveryHours: 5}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("every 5 hours was taken: %v", err)
	}
	if _, err := h.SetUpdateCheck(context.Background(), &inabav1.UpdateCheck{EveryHours: 24}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("set without the restart permission: %v", err)
	}
	if c, err := h.SetUpdateCheck(ctx, &inabav1.UpdateCheck{EveryHours: 24}); err != nil || c.EveryHours != 24 || c.Latest != v1 || !c.Tell {
		t.Fatalf("turning it on did not check at once: %v %v", c, err)
	}
	h.checkForUpdate(t0)
	if c, _ := h.GetUpdateCheck(ctx, &inabav1.GetUpdateCheckRequest{}); c.Latest != v1 || !c.Available || !c.CheckedAt.AsTime().Equal(t0) {
		t.Fatalf("after a check: %v", c)
	}
	v2 := "v99.0.1"
	newest.Store(&v2)
	h.checkForUpdate(t0.Add(time.Hour))
	if c, _ := h.GetUpdateCheck(ctx, &inabav1.GetUpdateCheckRequest{}); c.Latest != v1 {
		t.Fatalf("checked again an hour on, with a day between checks: %v", c)
	}
	h.checkForUpdate(t0.Add(24 * time.Hour))
	if c, _ := h.GetUpdateCheck(ctx, &inabav1.GetUpdateCheckRequest{}); c.Latest != v2 {
		t.Fatalf("not checked again a day on: %v", c)
	}

	transport, as, _ := seatClient(t, h)
	sys := inabav1connect.NewSystemServiceClient(connect.NewClient(transport))
	if _, err := sys.GetUpdateCheck(as("bob", rpc.PermHostSettings), &inabav1.GetUpdateCheckRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("read by someone who may not update: %v", err)
	}
	if c, err := sys.IgnoreUpdate(as("alice", rpc.PermRestart), &inabav1.IgnoreUpdateRequest{Version: v2}); err != nil || c.Ignored != v2 {
		t.Fatalf("ignoring: %v %v", c, err)
	}
	if c, _ := sys.GetUpdateCheck(as("alice", rpc.PermRestart), &inabav1.GetUpdateCheckRequest{}); c.Ignored != v2 || c.Tell {
		t.Fatalf("alice's ignore was not kept: %v", c)
	}
	if c, _ := sys.GetUpdateCheck(as("carol", rpc.PermRestart), &inabav1.GetUpdateCheckRequest{}); c.Ignored != "" || !c.Tell {
		t.Fatalf("alice's ignore holds for carol: %v", c)
	}
}
