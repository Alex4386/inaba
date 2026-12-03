// Package instructions is the instructions module: what a host's threads' agents are told on
// top of their own instructions, the host's for every project and each project's own.
package instructions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"go.uber.org/fx"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

// Module is the instructions module, for a host to run.
var Module = module.Module{
	Name:        "instructions",
	Title:       "Instructions",
	Description: "What the agents of this host's threads are told on top of their own instructions: the host's, for every project, and each project's own.",
	Default:     true,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide((*service).contribution),
	),
}

const settingsTable = "instructions_settings"

// maxText is the most one instruction, or a project's own, may say: a system prompt, not a document.
const maxText = 32 << 10

type service struct {
	inabav1connect.UnimplementedInstructionServiceHandler
	db *gorm.DB

	mu  sync.Mutex
	set *inabav1.Instructions
}

func newService(store module.Store) (*service, error) {
	s := &service{db: store.DB, set: &inabav1.Instructions{}}
	if _, err := module.LoadSettings(s.db, settingsTable, s.set); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *service) contribution() module.Contribution {
	return module.Contribution{
		Services:     func(server *connect.Server) { inabav1connect.RegisterInstructionServiceHandler(server, s) },
		Instructions: s.forThread,
	}
}

// forThread is what the thread's agent is told: the host's instructions that are on and that its
// project does not go without, then the project's own.
func (s *service) forThread(_ *inabav1.Thread, project *inabav1.Project) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	own := s.set.Projects[project.GetId()]
	var parts []string
	for _, in := range s.set.Host {
		if in.Enabled && !slices.Contains(own.GetOff(), in.Id) {
			parts = append(parts, in.Text)
		}
	}
	if own.GetText() != "" {
		parts = append(parts, own.Text)
	}
	return strings.Join(parts, "\n\n")
}

// save keeps next as the module's settings; the caller holds s.mu.
func (s *service) save(next *inabav1.Instructions) (*inabav1.Instructions, error) {
	if err := module.SaveSettings(s.db, settingsTable, next); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not save the instructions").WithCause(err)
	}
	s.set = next
	return proto.Clone(next).(*inabav1.Instructions), nil
}

func (s *service) GetInstructions(context.Context, *inabav1.GetInstructionsRequest) (*inabav1.Instructions, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.Clone(s.set).(*inabav1.Instructions), nil
}

func (s *service) SaveHostInstructions(ctx context.Context, req *inabav1.SaveHostInstructionsRequest) (*inabav1.Instructions, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	host := make([]*inabav1.Instruction, 0, len(req.Host))
	seen := map[string]bool{}
	for _, in := range req.Host {
		in = proto.Clone(in).(*inabav1.Instruction)
		in.Name, in.Text = strings.TrimSpace(in.Name), strings.TrimSpace(in.Text)
		switch {
		case in.Name == "" || rpc.LongName(in.Name):
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("an instruction's name is 1 to %d characters", rpc.MaxName))
		case in.Text == "":
			return nil, connect.NewError(connect.CodeInvalidArgument, "the instruction "+in.Name+" says nothing")
		case len(in.Text) > maxText:
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("the instruction %s is over %d KiB", in.Name, maxText>>10))
		case seen[in.Id]:
			return nil, connect.NewError(connect.CodeInvalidArgument, "two instructions have the id "+in.Id)
		}
		if in.Id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			in.Id = hex.EncodeToString(b)
		}
		seen[in.Id] = true
		host = append(host, in)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := proto.Clone(s.set).(*inabav1.Instructions)
	next.Host = host
	// What projects went without that is gone is forgotten with it.
	for _, own := range next.Projects {
		own.Off = slices.DeleteFunc(own.Off, func(id string) bool { return !seen[id] })
	}
	return s.save(next)
}

func (s *service) SaveProjectInstructions(ctx context.Context, req *inabav1.SaveProjectInstructionsRequest) (*inabav1.Instructions, error) {
	if err := rpc.May(ctx, rpc.PermProjects); err != nil {
		return nil, err
	}
	if req.ProjectId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "which project?")
	}
	own := proto.Clone(req.Instructions).(*inabav1.ProjectInstructions)
	if own == nil {
		own = &inabav1.ProjectInstructions{}
	}
	own.Text = strings.TrimSpace(own.Text)
	if len(own.Text) > maxText {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("a project's instructions are at most %d KiB", maxText>>10))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := proto.Clone(s.set).(*inabav1.Instructions)
	if own.Text == "" && len(own.Off) == 0 {
		delete(next.Projects, req.ProjectId)
	} else {
		if next.Projects == nil {
			next.Projects = map[string]*inabav1.ProjectInstructions{}
		}
		next.Projects[req.ProjectId] = own
	}
	return s.save(next)
}
