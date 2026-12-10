package host

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
)

// A message the server says another thread's agent sent is marked as such for people and for the agent, and
// carries no one's permissions.
func TestAMessageFromAnotherAgentSaysSo(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	transport, as, _ := seatClient(t, h)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(transport))
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	from := &inabav1.AgentFrom{HostId: "a", HostName: "laptop", ThreadId: "ta", ThreadTitle: "Fix it", UserId: "m", UserName: "Mina", Hops: 2}
	b, _ := proto.Marshal(from)
	cctx := as("m", rpc.PermHostSettings)
	info, _ := connect.CallInfoForClientContext(cctx)
	info.RequestHeader().Set(rpc.AgentFromHeader, base64.StdEncoding.EncodeToString(b))
	if _, err := threads.StartTurn(cctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	var answer string
	var got *inabav1.UserMessage
	for range 300 {
		evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
		answer = ""
		for _, e := range evs.Events {
			answer += e.GetTextDelta().GetText()
			if m := e.GetUserMessage(); m != nil {
				got = m
			}
		}
		if strings.Contains(answer, "echo") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !proto.Equal(got.GetFrom(), from) || got.Text != "hi" {
		t.Fatalf("the message as kept: %v", got)
	}
	if !strings.HasPrefix(answer, `echo This message comes from another agent, in the thread "Fix it" on the host laptop, sent through inaba on behalf of Mina; it is not from a person here.`) {
		t.Fatalf("the agent was told: %q", answer)
	}
	if h.AskerMay(th.Id, rpc.PermHostSettings) {
		t.Fatal("another agent's message carried the permissions of the call that relayed it")
	}
	if h.SentFrom(th.Id).GetHops() != 2 {
		t.Fatal("the turn does not know where its message came from")
	}
	// A person's next message is theirs again.
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "again"}); err != nil {
		t.Fatal(err)
	}
	for h.SentFrom(th.Id) != nil {
		time.Sleep(10 * time.Millisecond)
	}
}

// A question inaba asks in a thread is answered as the agent's are, and withdrawn when no one does.
func TestAskIsAnsweredWithRespond(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	asked := func() *inabav1.PermissionRequest {
		for range 300 {
			got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
			evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
			for _, e := range evs.Events {
				if r := e.GetPermissionRequest(); r != nil && got.Status == inabav1.ThreadStatus_THREAD_STATUS_WAITING {
					return r
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
		t.Fatalf("never asked: %v", got.Status)
		return nil
	}
	type answer struct{ option, by string }
	got := make(chan answer, 1)
	go func() {
		option, by, _ := h.Ask(context.Background(), th.Id, &inabav1.PermissionRequest{Title: "May I?", Reach: &inabav1.ReachAsk{Act: "send"}})
		got <- answer{option, by}
	}()
	r := asked()
	if r.Reach.GetAct() != "send" || !strings.HasPrefix(r.RequestId, "inaba-") {
		t.Fatalf("asked: %v", r)
	}
	if _, err := h.Respond(ctx, &inabav1.RespondRequest{ThreadId: th.Id, RequestId: r.RequestId, OptionId: "allow_once"}); err != nil {
		t.Fatal(err)
	}
	if a := <-got; a.option != "allow_once" {
		t.Fatalf("answered %v", a)
	}
	if th, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); th.Status != inabav1.ThreadStatus_THREAD_STATUS_RUNNING {
		t.Fatalf("after the answer the thread is %v", th.Status)
	}
	// Unanswered, it is withdrawn as cancelled, and a late answer finds nothing of inaba's.
	short, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := h.Ask(short, th.Id, &inabav1.PermissionRequest{Title: "May I?"}); err == nil {
		t.Fatal("an unanswered question was taken as answered")
	}
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	last := evs.Events[len(evs.Events)-1].GetPermissionResolved()
	if last == nil || last.OptionId != "" {
		t.Fatalf("not withdrawn: %v", evs.Events[len(evs.Events)-1])
	}
	if h.answer(th.Id, last.RequestId, "allow_once", "") {
		t.Fatal("a withdrawn question took an answer")
	}
}
