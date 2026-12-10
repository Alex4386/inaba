package terminal

import (
	"context"
	"testing"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
)

// A host terminal is never handed to an agent, nor listed in a thread (decisions.md).
func TestAHostTerminalIsNotShared(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s := newService()
	t.Cleanup(s.stop)
	ctx := rpc.Trusted(context.Background())
	term, err := s.OpenHostTerminal(ctx, &inabav1.OpenHostTerminalRequest{Cwd: testdir.New(t)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ShareHostTerminal(ctx, &inabav1.ShareHostTerminalRequest{Id: term.Id, ThreadId: "t"}); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("sharing a host terminal: %v", err)
	}
	if list, err := s.ListHostTerminals(ctx, &inabav1.ListHostTerminalsRequest{ThreadId: "t"}); err != nil || len(list.Terminals) != 0 {
		t.Errorf("a thread's host terminals: %v, %v", list, err)
	}
}
