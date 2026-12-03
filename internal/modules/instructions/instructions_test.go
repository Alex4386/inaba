package instructions

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// recorder is an agent that remembers the instructions each session was given.
type recorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *recorder) ID() string { return "rec" }
func (r *recorder) Open(_ context.Context, cfg provider.Config, _ provider.Emit) (provider.Session, error) {
	r.mu.Lock()
	r.seen = append(r.seen, cfg.Instructions)
	r.mu.Unlock()
	return idle{}, nil
}
func (r *recorder) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seen[len(r.seen)-1]
}

type idle struct{}

func (idle) NativeSessionID() string                                 { return "n" }
func (idle) Prompt(context.Context, provider.Prompt) (string, error) { return "end_turn", nil }
func (idle) Interrupt(context.Context) error                         { return nil }
func (idle) Respond(context.Context, string, string) error           { return nil }
func (idle) Close() error                                            { return nil }

func TestSessionsAreToldTheHostsAndTheirProjectsInstructions(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	rec := &recorder{}
	h := host.New(rec)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(module.Store{DB: h.DB()})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Contribute([]module.Contribution{s.contribution()}); err != nil {
		t.Fatal(err)
	}
	project, _ := h.CreateProject(ctx, &inabav1.CreateProjectRequest{Cwd: t.TempDir()})
	told := func(in *inabav1.CreateThreadRequest) string {
		t.Helper()
		in.Provider = "rec"
		if _, err := h.CreateThread(ctx, in); err != nil {
			t.Fatal(err)
		}
		return rec.last()
	}

	for name, bad := range map[string]*inabav1.Instruction{
		"no name":   {Text: "x"},
		"no text":   {Name: "a", Text: "  "},
		"too long":  {Name: "a", Text: strings.Repeat("x", maxText+1)},
		"long name": {Name: strings.Repeat("n", rpc.MaxName+1), Text: "x"},
	} {
		if _, err := s.SaveHostInstructions(ctx, &inabav1.SaveHostInstructionsRequest{Host: []*inabav1.Instruction{bad}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.SaveHostInstructions(context.Background(), &inabav1.SaveHostInstructionsRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("without the host settings permission: %v", err)
	}
	if _, err := s.SaveProjectInstructions(context.Background(), &inabav1.SaveProjectInstructionsRequest{ProjectId: project.Id}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("without the projects permission: %v", err)
	}

	got, err := s.SaveHostInstructions(ctx, &inabav1.SaveHostInstructionsRequest{Host: []*inabav1.Instruction{
		{Name: "Tests", Text: " Run the tests. ", Enabled: true},
		{Name: "Off", Text: "Never told.", Enabled: false},
		{Name: "Style", Text: "Keep it short.", Enabled: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tests, style := got.Host[0].Id, got.Host[2].Id
	if tests == "" || tests == style {
		t.Fatalf("ids %q %q", tests, style)
	}
	if got := told(&inabav1.CreateThreadRequest{ProjectId: project.Id}); got != "Run the tests.\n\nKeep it short." {
		t.Fatalf("a project thread was told %q", got)
	}

	// The project goes without one of the host's and adds its own, after them, those that are on.
	if _, err := s.SaveProjectInstructions(ctx, &inabav1.SaveProjectInstructionsRequest{ProjectId: project.Id, Instructions: &inabav1.ProjectInstructions{Own: []*inabav1.Instruction{{Text: "x"}}}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a project's own without a name: %v", err)
	}
	mine, err := s.SaveProjectInstructions(ctx, &inabav1.SaveProjectInstructionsRequest{ProjectId: project.Id, Instructions: &inabav1.ProjectInstructions{Off: []string{style}, Own: []*inabav1.Instruction{
		{Name: "pnpm", Text: "Use pnpm.", Enabled: true},
		{Name: "Off", Text: "Not this.", Enabled: false},
		{Name: "Go", Text: "Use Go 1.26.", Enabled: true},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if own := mine.Projects[project.Id].Own; own[0].Id == "" || own[0].Id == own[2].Id {
		t.Fatalf("a project's own ids %v", own)
	}
	if got := told(&inabav1.CreateThreadRequest{ProjectId: project.Id}); got != "Run the tests.\n\nUse pnpm.\n\nUse Go 1.26." {
		t.Fatalf("with its own, a project thread was told %q", got)
	}
	if got := told(&inabav1.CreateThreadRequest{Cwd: t.TempDir()}); got != "Run the tests.\n\nKeep it short." {
		t.Fatalf("a thread outside the project was told %q", got)
	}

	// An instruction the host drops is forgotten by the projects that went without it; the
	// settings outlive the process, and a project left with nothing is dropped.
	if _, err := s.SaveHostInstructions(ctx, &inabav1.SaveHostInstructionsRequest{Host: []*inabav1.Instruction{got.Host[0]}}); err != nil {
		t.Fatal(err)
	}
	again, err := newService(module.Store{DB: h.DB()})
	if err != nil {
		t.Fatal(err)
	}
	if own := again.set.Projects[project.Id]; len(own.GetOwn()) != 3 || len(own.GetOff()) != 0 {
		t.Fatalf("after a reload the project has %v", own)
	}
	if _, err := s.SaveProjectInstructions(ctx, &inabav1.SaveProjectInstructionsRequest{ProjectId: project.Id}); err != nil {
		t.Fatal(err)
	}
	if len(s.set.Projects) != 0 {
		t.Fatalf("an empty project stays: %v", s.set.Projects)
	}

	// A project's one text from before it had a list is its first own, once and for good.
	s.set.Projects = map[string]*inabav1.ProjectInstructions{project.Id: {Text: "Old."}} //nolint:staticcheck // the old field
	if err := module.SaveSettings(h.DB(), settingsTable, s.set); err != nil {
		t.Fatal(err)
	}
	once, err := newService(module.Store{DB: h.DB()})
	if err != nil {
		t.Fatal(err)
	}
	twice, err := newService(module.Store{DB: h.DB()})
	if err != nil {
		t.Fatal(err)
	}
	a, b := once.set.Projects[project.Id].GetOwn(), twice.set.Projects[project.Id].GetOwn()
	if len(a) != 1 || a[0].Text != "Old." || !a[0].Enabled || len(b) != 1 || b[0].Id != a[0].Id {
		t.Fatalf("moved into %v, then %v", a, b)
	}
}
