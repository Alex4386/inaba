package server

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/internal/tunnel"
)

func TestReachForResolvesNarrowestLevel(t *testing.T) {
	host := store.AgentReach{Scope: "", SetBy: "h"}
	project := store.AgentReach{Scope: "p:p1", SetBy: "p"}
	thread := store.AgentReach{Scope: "t:t1", SetBy: "t"}
	rows := []store.AgentReach{host, project, thread}
	for _, c := range []struct{ project, thread, want string }{
		{"p1", "t1", "t"},
		{"p1", "t2", "p"},
		{"p2", "t2", "h"},
		{"", "t2", "h"},
		{"", "t1", "t"},
	} {
		if got := reachFor(rows, c.project, c.thread); got == nil || got.SetBy != c.want {
			t.Errorf("%s/%s: %v, want %s", c.project, c.thread, got, c.want)
		}
	}
	if reachFor([]store.AgentReach{project}, "p2", "t1") != nil {
		t.Error("nothing set is nothing reached")
	}
	r := &store.AgentReach{Targets: `[{"host_id":"b","project_ids":["p1"]},{"host_id":"c"}]`}
	for _, c := range []struct {
		host, project string
		want          bool
	}{{"b", "p1", true}, {"b", "p2", false}, {"b", "", false}, {"c", "p9", true}, {"c", "", true}, {"d", "p1", false}} {
		if allowsProject(r, c.host, c.project) != c.want {
			t.Errorf("%s/%s: want %v", c.host, c.project, c.want)
		}
	}
	if !allowsProject(&store.AgentReach{AnyHost: true}, "z", "") || allowsHost(r, "d") || !allowsHost(r, "c") {
		t.Error("any host reaches every host; a list only those it names")
	}
}

func TestReachLimits(t *testing.T) {
	var l reachLimits
	for i := range reachThreadActs {
		if err := l.take("a/t1", "m"); err != nil {
			t.Fatalf("act %d: %v", i, err)
		}
	}
	if l.take("a/t1", "m") == nil {
		t.Fatal("a thread past its acts was let through")
	}
	// The grantor's own limit holds across threads.
	for i := reachThreadActs; i < reachGrantorActs; i++ {
		if err := l.take("a/t"+string(rune('a'+i%26))+string(rune('a'+i/26)), "m"); err != nil {
			t.Fatalf("act %d: %v", i, err)
		}
	}
	if err := l.take("a/fresh", "m"); err == nil || !strings.Contains(err.Error(), "agents acting as m") {
		t.Fatalf("past the grantor's acts: %v", err)
	}
	if l.take("a/fresh", "n") != nil {
		t.Fatal("another grantor is held to the first's count")
	}
	if !l.read("a/t1") || l.read("a/t1") {
		t.Fatal("reads are paced")
	}
}

// reachWorld is a server with M's hosts A and B (B connected, with a project and threads) and N's host C.
type reachWorld struct {
	s          *Server
	m, n       *store.User
	a, b, c    *store.Host
	aSecret    string
	hb         *host.Host
	project    *inabav1.Project
	other      *inabav1.Project
	tb, driven *inabav1.Thread
}

func newReachWorld(t *testing.T) *reachWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	s, err := New(ctx, Config{DataPath: filepath.Join(testdir.New(t), "state.db")})
	if err != nil {
		t.Fatal(err)
	}
	// Last, before its folder goes: the hosts' links and what they started stop first.
	t.Cleanup(func() { s.Close() })
	w := &reachWorld{s: s}
	if w.m, err = s.store.AddLocalUser("m", "pw", false, nil); err != nil {
		t.Fatal(err)
	}
	if w.n, err = s.store.AddLocalUser("n", "pw", false, nil); err != nil {
		t.Fatal(err)
	}
	w.a, w.aSecret, _ = s.store.AddHost("a", w.m.ID)
	b, bSecret, _ := s.store.AddHost("b", w.m.ID)
	w.b = b
	w.c, _, _ = s.store.AddHost("c", w.n.ID)
	handler, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	// The host closes before its folder goes, as cleanups run last first.
	hostDir := testdir.New(t)
	w.hb = host.New(echoProvider{})
	t.Cleanup(w.hb.Close)
	if err := w.hb.OpenData(filepath.Join(hostDir, "b.db")); err != nil {
		t.Fatal(err)
	}
	hostHandler, _ := w.hb.Handler()
	l, err := tunnel.Dial(ctx, srv.URL, bSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go http.Serve(l, hostHandler)
	for !s.answers(b.ID) {
		time.Sleep(10 * time.Millisecond)
	}
	trusted := rpc.Trusted(ctx)
	if w.project, err = w.hb.CreateProject(trusted, &inabav1.CreateProjectRequest{Name: "p", Cwd: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if w.other, err = w.hb.CreateProject(trusted, &inabav1.CreateProjectRequest{Name: "q", Cwd: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if w.tb, err = w.hb.CreateThread(trusted, &inabav1.CreateThreadRequest{Provider: "echo", ProjectId: w.project.Id}); err != nil {
		t.Fatal(err)
	}
	if w.driven, err = w.hb.CreateThread(trusted, &inabav1.CreateThreadRequest{Provider: "echo", ProjectId: w.project.Id}); err != nil {
		t.Fatal(err)
	}
	// N drives one of B's threads.
	conn, done := s.links[b.ID].client()
	defer done()
	if _, err := inabav1connect.NewAlertServiceClient(conn).SetSeats(ctx, &inabav1.SetSeatsRequest{Seq: math.MaxUint64, Drivers: map[string]string{w.driven.Id: w.n.ID}}); err != nil {
		t.Fatal(err)
	}
	return w
}

// fromA is a call of host A's, as its token makes one.
func (w *reachWorld) fromA() context.Context {
	return context.WithValue(context.Background(), hostKey{}, w.a.ID)
}

func TestAgentReachEditing(t *testing.T) {
	w := newReachWorld(t)
	reach := agentReach{w.s}
	asM, asN := asUser(context.Background(), w.m), asUser(context.Background(), w.n)
	toB := &inabav1.AgentReach{Targets: []*inabav1.ReachTarget{{HostId: w.b.ID}}}
	if _, err := reach.SetAgentReach(asN, &inabav1.SetAgentReachRequest{HostId: w.a.ID, Reach: toB}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("someone who cannot use the host set its list: %v", err)
	}
	// A grant never goes past its grantor's own access.
	if _, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, Reach: &inabav1.AgentReach{Targets: []*inabav1.ReachTarget{{HostId: w.c.ID}}}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a host the editor cannot use was granted: %v", err)
	}
	if _, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, ProjectId: "p", ThreadId: "t", Reach: toB}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("two levels at once: %v", err)
	}
	got, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, Reach: toB})
	if err != nil || got.Host.GetSetBy() != w.m.ID || got.Host.SetByName != "m" || len(got.Host.Targets) != 1 {
		t.Fatalf("set: %v %v", got, err)
	}
	// Someone driving a thread holds its level too.
	if _, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, ThreadId: "t1", Reach: &inabav1.AgentReach{}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := reach.GetAgentReach(asM, &inabav1.GetAgentReachRequest{HostId: w.a.ID}); got.Threads["t1"] == nil || got.Host == nil {
		t.Fatalf("get: %v", got)
	}
	// A deleted thread's level goes with it.
	w.s.fanOut(w.a.ID, &inabav1.Alert{Event: rules.EventThreadDeleted, ThreadId: "t1"})
	if got, _ := reach.GetAgentReach(asM, &inabav1.GetAgentReachRequest{HostId: w.a.ID}); got.Threads["t1"] != nil {
		t.Fatal("a deleted thread kept its access list")
	}
	// Clearing a level lets it follow the one below.
	if got, _ := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID}); got.Host != nil {
		t.Fatal("not cleared")
	}
}

func TestAgentLinkActsWithinTheList(t *testing.T) {
	w := newReachWorld(t)
	link, reach := agentLink{w.s}, agentReach{w.s}
	asM := asUser(context.Background(), w.m)
	from := &inabav1.ReachFrom{ThreadId: "ta", ProjectId: "pa", ThreadTitle: "caller"}
	send := func(to string, f *inabav1.ReachFrom) error {
		_, err := link.ReachAct(w.fromA(), &inabav1.ReachActRequest{From: f, Act: actSend, Target: &inabav1.ReachTargetRef{HostId: w.b.ID, ThreadId: to}, Text: "hello"})
		return err
	}
	if err := send(w.tb.Id, from); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("nothing set, yet it reached: %v", err)
	}
	if _, err := link.Reachable(context.Background(), &inabav1.ReachableRequest{From: from}); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("a call without a host's token: %v", err)
	}
	// The project's list: B's project p only, with auto mode.
	if _, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, ProjectId: "pa", Reach: &inabav1.AgentReach{Auto: true, Targets: []*inabav1.ReachTarget{{HostId: w.b.ID, ProjectIds: []string{w.project.Id}}}}}); err != nil {
		t.Fatal(err)
	}
	chk, err := link.CheckReach(w.fromA(), &inabav1.CheckReachRequest{From: from, Act: actCreate, Target: &inabav1.ReachTargetRef{HostId: w.b.ID, ProjectId: w.project.Id}})
	if err != nil || !chk.Auto || chk.HostName != "b" || chk.ProjectName != "p" {
		t.Fatalf("check: %v %v", chk, err)
	}
	if _, err := link.CheckReach(w.fromA(), &inabav1.CheckReachRequest{From: from, Act: actCreate, Target: &inabav1.ReachTargetRef{HostId: w.b.ID, ProjectId: w.other.Id}}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a project outside the list: %v", err)
	}
	if _, err := link.CheckReach(w.fromA(), &inabav1.CheckReachRequest{From: from, Act: actCreate, Target: &inabav1.ReachTargetRef{HostId: w.c.ID, ProjectId: "x"}}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a host outside the list: %v", err)
	}
	places, err := link.Reachable(w.fromA(), &inabav1.ReachableRequest{From: from})
	if err != nil || len(places.Places) != 1 || places.Places[0].HostId != w.b.ID || len(places.Places[0].Projects) != 1 || places.Places[0].Projects[0].Id != w.project.Id {
		t.Fatalf("places: %v %v", places, err)
	}
	listed, err := link.Reachable(w.fromA(), &inabav1.ReachableRequest{From: from, HostId: w.b.ID})
	if err != nil || len(listed.Threads) != 2 {
		t.Fatalf("threads: %v %v", listed, err)
	}

	if err := send(w.tb.Id, from); err != nil {
		t.Fatal(err)
	}
	// B sees where it came from, on whose behalf, and holds it to nothing that needs a permission.
	var msg *inabav1.UserMessage
	for msg == nil {
		evs, _ := w.hb.ListEvents(rpc.Trusted(context.Background()), &inabav1.ListEventsRequest{ThreadId: w.tb.Id})
		for _, e := range evs.Events {
			if m := e.GetUserMessage(); m != nil {
				msg = m
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if f := msg.From; f.GetHostId() != w.a.ID || f.ThreadId != "ta" || f.UserId != w.m.ID || f.Hops != 1 || f.ThreadTitle != "caller" {
		t.Fatalf("from: %v", f)
	}
	if w.hb.AskerMay(w.tb.Id, rpc.PermHostSettings) {
		t.Fatal("an agent's message carried its grantor's permissions")
	}
	// The target host still holds the grantor to its seats.
	if err := send(w.driven.Id, from); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a thread someone else drives: %v", err)
	}
	// A message that went through three agents stops.
	if err := send(w.tb.Id, &inabav1.ReachFrom{ThreadId: "ta", ProjectId: "pa", Hops: rules.MaxReachHops}); err == nil || !strings.Contains(err.Error(), "a person has to send") {
		t.Fatalf("past the hop limit: %v", err)
	}
	if _, err := link.CheckReach(w.fromA(), &inabav1.CheckReachRequest{From: from, Act: actSend, Target: &inabav1.ReachTargetRef{HostId: w.a.ID, ThreadId: "ta"}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a thread sending to itself: %v", err)
	}
	created, err := link.ReachAct(w.fromA(), &inabav1.ReachActRequest{From: from, Act: actCreate, Target: &inabav1.ReachTargetRef{HostId: w.b.ID, ProjectId: w.project.Id}, Text: "do it", Provider: "echo", HandOver: true})
	if err != nil || created.Thread.GetProjectId() != w.project.Id || created.HostName != "b" {
		t.Fatalf("create: %v %v", created, err)
	}
	read, err := link.ReachRead(w.fromA(), &inabav1.ReachReadRequest{From: from, Target: &inabav1.ReachTargetRef{HostId: w.b.ID, ThreadId: created.Thread.Id}, Events: true})
	if err != nil || read.Thread.Id != created.Thread.Id || len(read.Events) == 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	if _, err := link.ReachRead(w.fromA(), &inabav1.ReachReadRequest{From: from, Target: &inabav1.ReachTargetRef{HostId: w.b.ID, ThreadId: created.Thread.Id}}); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("reads are paced: %v", err)
	}
	// A thread's own list of nothing overrides its project's.
	if _, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, ThreadId: "ta", Reach: &inabav1.AgentReach{}}); err != nil {
		t.Fatal(err)
	}
	if err := send(w.tb.Id, from); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a thread's nothing did not override its project's list: %v", err)
	}
	// A grantor who loses the target host loses the reach with it.
	if _, err := reach.SetAgentReach(asM, &inabav1.SetAgentReachRequest{HostId: w.a.ID, ThreadId: "ta"}); err != nil {
		t.Fatal(err)
	}
	if err := w.s.store.UpdateHost(w.b.ID, map[string]any{"owner": w.n.ID}); err != nil {
		t.Fatal(err)
	}
	if err := send(w.tb.Id, from); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a host the grantor can no longer use: %v", err)
	}
}

// Hosts call the agent link with their own token, and nothing else does.
func TestAgentLinkTakesOnlyHostTokens(t *testing.T) {
	w := newReachWorld(t)
	handler, _ := w.s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	call := func(token string) error {
		ctx, info := connect.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", "Bearer "+token)
		_, err := inabav1connect.NewAgentLinkServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, srv.URL))).
			Reachable(ctx, &inabav1.ReachableRequest{From: &inabav1.ReachFrom{ThreadId: "ta"}})
		return err
	}
	_, userToken, _ := w.s.store.NewToken(store.KindAPI, w.m.ID, "t", 0)
	if err := call(userToken); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("a user's token: %v", err)
	}
	// A's own token gets as far as A's (empty) access list.
	if err := call(w.aSecret); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("the host's token: %v", err)
	}
}
