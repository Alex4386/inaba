package host

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
)

// logView is a viewer of SubscribeLog: it applies each message as the proto says.
type logView struct {
	items  []*inabav1.ThreadLogItem
	blocks []*inabav1.ThreadLogBlock
	thread *inabav1.Thread
	last   *inabav1.ThreadLogDelta
}

func (v *logView) apply(res *inabav1.SubscribeLogResponse) {
	d := res.Log
	v.items = append(v.items[:min(len(v.items), int(d.ItemCount))], make([]*inabav1.ThreadLogItem, max(0, int(d.ItemCount)-len(v.items)))...)
	for _, e := range d.Items {
		v.items[e.Index] = e.Item
	}
	v.blocks = append(v.blocks[:min(len(v.blocks), int(d.BlockCount))], make([]*inabav1.ThreadLogBlock, max(0, int(d.BlockCount)-len(v.blocks)))...)
	for _, b := range d.Blocks {
		v.blocks[b.Index] = b.Block
	}
	if res.Thread != nil {
		v.thread = res.Thread
	}
	v.last = d
}

// until applies messages until done says the view is there.
func (v *logView) until(t *testing.T, stream inabav1connect.ThreadServiceSubscribeLogClientStream, done func() bool) []*inabav1.SubscribeLogResponse {
	t.Helper()
	var got []*inabav1.SubscribeLogResponse
	for !done() {
		res, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		v.apply(res)
		got = append(got, res)
	}
	return got
}

func (v *logView) answered(text string) bool {
	n := len(v.items)
	return n > 0 && v.items[n-1].GetAssistant().GetText() == text && v.thread.GetStatus() == inabav1.ThreadStatus_THREAD_STATUS_IDLE
}

func turn(t *testing.T, ctx context.Context, threads inabav1connect.ThreadServiceClient, id, text string) {
	t.Helper()
	if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: id, Text: text}); err != nil {
		t.Fatal(err)
	}
}

// The host folds a thread's events into its log and sends each viewer what changed.
func TestSubscribeLogSendsTheLogThenWhatChanged(t *testing.T) {
	_, threads, _ := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	turn(t, ctx, threads, th.Id, "hi")
	stream, err := threads.SubscribeLog(ctx, &inabav1.SubscribeLogRequest{ThreadId: th.Id})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var v logView
	got := v.until(t, stream, func() bool { return v.answered("echo hi resumed=") })
	// The first is the whole log as it was, with the thread.
	if first := got[0]; first.Thread == nil || len(first.Log.Items) != int(first.Log.ItemCount) || len(first.Log.Blocks) != int(first.Log.BlockCount) {
		t.Fatalf("first message is not the whole log: %v", first)
	}
	if v.items[0].GetUser().GetText() != "hi" || v.last.Partial || v.last.FirstSeq != 1 || v.thread.Id != th.Id {
		t.Fatalf("log = %v", v.items)
	}

	// The next turn adds its items; those before it are not sent again.
	before := len(v.items)
	turn(t, ctx, threads, th.Id, "again")
	got = v.until(t, stream, func() bool { return v.answered("echo again resumed=") })
	for _, res := range got {
		for _, e := range res.Log.Items {
			if int(e.Index) < before-1 {
				t.Fatalf("item %d sent again: %v", e.Index, e.Item)
			}
		}
	}

	// Read from partway: it begins at the last turn's message, and says so.
	second := v.items[before].GetUser()
	if second == nil {
		t.Fatalf("item %d = %v, want the second message", before, v.items[before])
	}
	first := func(req *inabav1.SubscribeLogRequest) *inabav1.ThreadLogDelta {
		t.Helper()
		s, err := threads.SubscribeLog(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		res, err := s.Receive()
		if err != nil {
			t.Fatal(err)
		}
		return res.Log
	}
	partway := first(&inabav1.SubscribeLogRequest{ThreadId: th.Id, Tail: 2})
	if !partway.Partial || partway.FirstSeq != second.Seq || partway.Items[0].Item.GetUser().GetText() != "again" {
		t.Fatalf("from partway: %v", partway)
	}
	// Further back, from where that began: the turn before it too, which begins the conversation.
	earlier := first(&inabav1.SubscribeLogRequest{ThreadId: th.Id, Tail: 2, BeforeSeq: partway.FirstSeq})
	if earlier.FirstSeq != v.items[0].GetUser().Seq || int(earlier.ItemCount) != len(v.items) {
		t.Fatalf("further back: %v", earlier)
	}

	// connect-go may answer the error with the first read rather than the call.
	nope, err := threads.SubscribeLog(ctx, &inabav1.SubscribeLogRequest{ThreadId: "nope"})
	if err == nil {
		_, err = nope.Receive()
	}
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("a log of no thread: %v", err)
	}
}
