package agenttools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
)

// fakeLink is inaba-server's AgentLinkService as the tools see it: it allows what refuse does not, in auto mode
// when auto is set, and keeps what it was asked to do.
type fakeLink struct {
	mu     sync.Mutex
	auto   bool
	refuse string
	old    bool
	acts   []*inabav1.ReachActRequest
}

func (f *fakeLink) gone() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.old {
		return connect.NewError(connect.CodeUnimplemented, "404")
	}
	return nil
}

func (f *fakeLink) Reachable(_ context.Context, req *inabav1.ReachableRequest) (*inabav1.ReachableResponse, error) {
	if err := f.gone(); err != nil {
		return nil, err
	}
	if req.HostId == "" {
		return &inabav1.ReachableResponse{Places: []*inabav1.ReachPlace{{HostId: "b", HostName: "desk", Projects: []*inabav1.Project{{Id: "p", Name: "web"}}}}}, nil
	}
	return &inabav1.ReachableResponse{Threads: []*inabav1.Thread{{Id: "tb", Title: "there", Status: inabav1.ThreadStatus_THREAD_STATUS_IDLE}}}, nil
}

func (f *fakeLink) CheckReach(_ context.Context, req *inabav1.CheckReachRequest) (*inabav1.CheckReachResponse, error) {
	if err := f.gone(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" {
		return nil, connect.NewError(connect.CodePermissionDenied, f.refuse)
	}
	return &inabav1.CheckReachResponse{Auto: f.auto, HostName: "desk", ProjectName: "web", ThreadTitle: "there"}, nil
}

func (f *fakeLink) ReachAct(_ context.Context, req *inabav1.ReachActRequest) (*inabav1.ReachActResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acts = append(f.acts, req)
	return &inabav1.ReachActResponse{HostId: req.Target.HostId, HostName: "desk", Thread: &inabav1.Thread{Id: "new", Title: "made"}}, nil
}

func (f *fakeLink) ReachRead(_ context.Context, req *inabav1.ReachReadRequest) (*inabav1.ReachReadResponse, error) {
	res := &inabav1.ReachReadResponse{Thread: &inabav1.Thread{Id: req.Target.ThreadId, Status: inabav1.ThreadStatus_THREAD_STATUS_IDLE}}
	if req.Events {
		res.Events = []*inabav1.Event{
			{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "q"}}},
			{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "a"}}},
		}
	}
	return res, nil
}

func (f *fakeLink) took() []*inabav1.ReachActRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.acts
}

// The tools reach other threads through the server, asking the thread's people first unless they need not.
func TestReachingOtherThreadsAsksFirst(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	h := host.New(echoAgent{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	link := &fakeLink{}
	mux, err := inabaLink(link)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s := newService(h)
	s.link, s.hostID = linkTo(module.Server{URL: srv.URL, HostID: "a", Client: srv.Client()}), "a"
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	project, _ := h.CreateProject(ctx, &inabav1.CreateProjectRequest{Cwd: t.TempDir()})
	boss, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "echo", ProjectId: project.Id, Title: "boss"})
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: boss.Id, Text: "the work so far"}); err != nil {
		t.Fatal(err)
	}
	me := connectAs(t, s, boss.Id)

	// A message another agent sent goes on to the thread's own threads here as one, a hop further, so the hop
	// limit holds through them; the note links to this host.
	for th, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: boss.Id}); th.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE; th, _ = h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: boss.Id}) {
		time.Sleep(10 * time.Millisecond)
	}
	relayed := module.WithAgentFrom(ctx, &inabav1.AgentFrom{HostId: "b", ThreadId: "tb", UserId: "u", Hops: 1})
	if _, err := h.StartTurn(relayed, &inabav1.StartTurnRequest{ThreadId: boss.Id, Text: "from b"}); err != nil {
		t.Fatal(err)
	}
	var child startOut
	if msg := me.call("start_thread", map[string]any{"message": "yours", "conversation": true}, &child); msg != "" {
		t.Fatal(msg)
	}
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: child.ID})
	if from := evs.Events[0].GetUserMessage().GetFrom(); from.GetHops() != 2 || from.ThreadId != boss.Id || from.UserId != "u" || !from.HandOver {
		t.Fatalf("passed on: %v", evs.Events)
	}
	evs, _ = h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: boss.Id})
	if to := evs.Events[len(evs.Events)-1].GetNotice().GetSentTo(); to.GetHostId() != "a" || to.ThreadId != child.ID {
		t.Fatalf("the note: %v", evs.Events[len(evs.Events)-1])
	}

	// answer waits for the question asked in the thread and answers it with option.
	answer := func(option string) *inabav1.PermissionRequest {
		t.Helper()
		for range 500 {
			evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: boss.Id})
			var open *inabav1.PermissionRequest
			for _, e := range evs.Events {
				if r := e.GetPermissionRequest(); r != nil {
					open = r
				}
				if r := e.GetPermissionResolved(); r != nil && open != nil && r.RequestId == open.RequestId {
					open = nil
				}
			}
			if open != nil {
				if _, err := h.Respond(ctx, &inabav1.RespondRequest{ThreadId: boss.Id, RequestId: open.RequestId, OptionId: option}); err != nil {
					t.Fatal(err)
				}
				return open
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("nothing was asked")
		return nil
	}
	call := func(name string, args map[string]any, out any) chan string {
		done := make(chan string, 1)
		go func() { done <- me.call(name, args, out) }()
		return done
	}

	// Declined: nothing is sent.
	done := call("send_message", map[string]any{"id": "tb", "host": "b", "message": "hello"}, nil)
	asked := answer("reject_once")
	if msg := <-done; !strings.Contains(msg, "declined") || len(link.took()) != 0 {
		t.Fatalf("declined: %q %v", msg, link.took())
	}
	if asked.Reach.GetAct() != "send" || asked.Reach.HostName != "desk" || asked.Reach.TextPreview != "hello" || len(asked.Options) != 3 {
		t.Fatalf("the question: %v", asked)
	}

	// Allowed once: sent, and the thread says where.
	var sent sendOut
	done = call("send_message", map[string]any{"id": "tb", "host": "b", "message": "hello"}, &sent)
	answer("allow_once")
	if msg := <-done; msg != "" || sent.HostID != "b" {
		t.Fatalf("allowed: %q %v", msg, sent)
	}
	acts := link.took()
	if len(acts) != 1 || acts[0].Act != "send" || acts[0].From.GetThreadId() != boss.Id || acts[0].Target.ThreadId != "tb" || acts[0].Text != "hello" {
		t.Fatalf("acts: %v", acts)
	}
	evs, _ = h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: boss.Id})
	if to := evs.Events[len(evs.Events)-1].GetNotice().GetSentTo(); !to.GetByAgent() || !to.MessageOnly || to.HostName != "desk" {
		t.Fatalf("the note: %v", evs.Events[len(evs.Events)-1])
	}

	// Allowed for the thread: the next to the same place goes without asking.
	done = call("start_thread", map[string]any{"host": "b", "project": "p", "message": "take it", "conversation": true}, nil)
	answer("allow_always")
	if msg := <-done; msg != "" {
		t.Fatal(msg)
	}
	if msg := me.call("start_thread", map[string]any{"host": "b", "project": "p", "message": "again"}, nil); msg != "" {
		t.Fatal(msg)
	}
	acts = link.took()
	if len(acts) != 3 || acts[1].Act != "create" || !acts[1].HandOver || len(acts[1].Attachments) != 1 || acts[1].Attachments[0].Name != "conversation.md" ||
		!strings.Contains(string(acts[1].Attachments[0].Data), "the work so far") || !strings.HasSuffix(acts[1].Text, "take it") || acts[2].HandOver {
		t.Fatalf("hand-over: %v", acts[1:])
	}

	// Auto mode skips the question, never the server's check.
	link.mu.Lock()
	link.auto = true
	link.mu.Unlock()
	if msg := me.call("send_message", map[string]any{"id": "tb", "host": "b", "message": "auto"}, nil); msg != "" || len(link.took()) != 4 {
		t.Fatalf("auto: %q", msg)
	}
	link.mu.Lock()
	link.refuse = "this thread may not reach that project"
	link.mu.Unlock()
	if msg := me.call("send_message", map[string]any{"id": "tb", "host": "b", "message": "no"}, nil); !strings.Contains(msg, "may not reach") || len(link.took()) != 4 {
		t.Fatalf("refused: %q", msg)
	}

	// Reading goes by the list, without asking.
	var read readOut
	if msg := me.call("read_thread", map[string]any{"id": "tb", "host": "b"}, &read); msg != "" || len(read.Turns) != 1 || read.Turns[0].Answer != "a" {
		t.Fatalf("read: %q %v", msg, read)
	}
	var list listOut
	if msg := me.call("list_threads", map[string]any{"places": true}, &list); msg != "" || len(list.Places) != 1 || list.Places[0].Projects[0].Name != "web" || len(list.Threads) != 2 {
		t.Fatalf("places: %q %v", msg, list)
	}
	if msg := me.call("list_threads", map[string]any{"host": "b"}, &list); msg != "" || len(list.Threads) != 1 || list.Threads[0].HostID != "b" {
		t.Fatalf("threads there: %q %v", msg, list)
	}

	// An older server says it has to be updated.
	link.mu.Lock()
	link.old = true
	link.mu.Unlock()
	if msg := me.call("list_threads", map[string]any{"places": true}, nil); !strings.Contains(msg, "updated") {
		t.Fatalf("old server: %q", msg)
	}
}

// inabaLink serves a fake AgentLinkService.
func inabaLink(f *fakeLink) (*http.ServeMux, error) {
	server := connect.NewServer()
	inabav1connect.RegisterAgentLinkServiceHandler(server, f)
	mux := http.NewServeMux()
	return mux, rpc.Mount(mux, server)
}
