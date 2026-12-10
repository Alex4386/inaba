package host

import (
	"context"
	"slices"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// envProvider is the fake agent, noting the environment each session opens with.
type envProvider struct {
	fakeProvider
	opened chan []string
}

func (p envProvider) Open(ctx context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	p.opened <- cfg.Env
	return p.fakeProvider.Open(ctx, cfg, emit)
}

// What a module gives a thread's processes reaches its agent's session, each thread its own, and the modules that start
// the thread's other processes.
func TestModulesGiveEachThreadItsEnvironment(t *testing.T) {
	p := envProvider{opened: make(chan []string, 4)}
	h := New(p)
	t.Cleanup(h.Close)
	h.served.mu.Lock()
	h.served.contributions = []module.Contribution{{Env: func(th *inabav1.Thread, _ *inabav1.Project) map[string]string {
		return map[string]string{"DISPLAY": ":" + th.Id}
	}}}
	h.served.mu.Unlock()
	ctx := Trusted(context.Background())
	for range 2 {
		th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
			t.Fatal(err)
		}
		select {
		case env := <-p.opened:
			if !slices.Equal(env, []string{"DISPLAY=:" + th.Id}) {
				t.Fatalf("thread %s opened with %v", th.Id, env)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no session opened")
		}
		if env := h.Env(th.Id); !slices.Equal(env, []string{"DISPLAY=:" + th.Id}) {
			t.Fatalf("Env(%s) = %v", th.Id, env)
		}
	}
	if env := h.Env("nope"); env != nil {
		t.Fatalf("a thread that is not: %v", env)
	}
}
