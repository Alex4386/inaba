package host

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	// Windows runners may have no zoneinfo of their own.
	_ "time/tzdata"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/testdir"
)

func TestLimitReset(t *testing.T) {
	seoul, _ := time.LoadLocation("Asia/Seoul")
	ny, _ := time.LoadLocation("America/New_York")
	// 14:00 in Seoul; the host's own zone is UTC, where it is 05:00.
	now := time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		text string
		now  time.Time
		want time.Time
	}{
		{"You've hit your 5-hour limit · resets 3:30pm (Asia/Seoul)", now, time.Date(2026, 12, 17, 15, 31, 0, 0, seoul)},
		// ACP v2 keeps the error's message, with the adapter's prefix.
		{"Internal error: You've hit your 5-hour limit · resets 11:50pm (Asia/Seoul)", now, time.Date(2026, 12, 17, 23, 51, 0, 0, seoul)},
		// No zone: the host's.
		{"You've hit your 5-hour limit · resets 9am", now, time.Date(2026, 12, 17, 9, 1, 0, 0, time.UTC)},
		{"You've hit your 5-hour limit · resets 12am", now, time.Date(2026, 12, 18, 0, 1, 0, 0, time.UTC)},
		{"You've hit your 5-hour limit · resets 12:15pm", now, time.Date(2026, 12, 17, 12, 16, 0, 0, time.UTC)},
		// Past today is tomorrow's.
		{"You've hit your 5-hour limit · resets 3am", now, time.Date(2026, 12, 18, 3, 1, 0, 0, time.UTC)},
		{"You've hit your 5-hour limit · resets 12:30pm (Asia/Seoul)", now, time.Date(2026, 12, 18, 12, 31, 0, 0, seoul)},
		// Within its minute it is still today's, and still a minute off.
		{"You've hit your 5-hour limit · resets 2pm (Asia/Seoul)", now.Add(30 * time.Second), now.Add(90 * time.Second)},
		// Just past, as the host's clock runs ahead: a minute from now, not tomorrow.
		{"You've hit your 5-hour limit · resets 1:30pm (Asia/Seoul)", now, now.Add(time.Minute)},
		{"You've hit your weekly limit · resets Dec 17, 1:30pm (Asia/Seoul)", now, now.Add(time.Minute)},
		// With a date, and a date past this year is next year's.
		{"You've hit your weekly limit · resets Dec 18, 3pm (Asia/Seoul)", now, time.Date(2026, 12, 18, 15, 1, 0, 0, seoul)},
		{"You've hit your weekly limit · resets Jan 2, 3pm", now, time.Date(2027, 1, 2, 15, 1, 0, 0, time.UTC)},
		{"You've hit your weekly limit · resets Dec 18, 2026, 3:30 PM (America/New_York)", now, time.Date(2026, 12, 18, 15, 31, 0, 0, ny)},
		{"You've hit your weekly limit · resets Dec 18 at 3pm", now, time.Date(2026, 12, 18, 15, 1, 0, 0, time.UTC)},
		// A zone the host does not know is taken as its own.
		{"You've hit your 5-hour limit · resets 9am (Mars/Base)", now, time.Date(2026, 12, 17, 9, 1, 0, 0, time.UTC)},
		// ACP v1 keeps the whole error, its data too.
		{`{"code":-32603,"message":"Internal error: You've hit your 5-hour limit · resets 2:30pm (Asia/Seoul)","data":{"errorKind":"rate_limit"}}`, now, time.Date(2026, 12, 17, 14, 31, 0, 0, seoul)},
		{`{"code":-32603,"message":"Internal error: You've hit your 5-hour limit · resets 3:20am (Asia/Seoul)","data":{"errorKind":"rate_limit","rateLimit":{"status":"rejected","resetsAt":1796926800,"unifiedWindows":{"seven_day":{"resetsAt":1797148800}}}}}`, time.Unix(1796926800-3600, 0), time.Unix(1796926800, 0).Add(time.Minute)},
		{`{"code":-32003,"message":"Quota exceeded","data":{"errorKind":"rate_limit","resetsAt":"2026-12-17T07:00:00.000Z"}}`, now, time.Date(2026, 12, 17, 7, 1, 0, 0, time.UTC)},
		// A rate_limit_event that let the turn through is not the limit that stopped it: the text says when.
		{`{"code":-32603,"message":"Internal error: You've hit your 5-hour limit · resets 2:30pm (Asia/Seoul)","data":{"errorKind":"rate_limit","rateLimit":{"status":"allowed","resetsAt":1796926800}}}`, now, time.Date(2026, 12, 17, 14, 31, 0, 0, seoul)},
		// A time given already gone by is a minute from now, so a resume does not run on end.
		{`{"code":-32003,"message":"Quota exceeded","data":{"errorKind":"rate_limit","resetsAt":"2026-12-17T04:00:00Z"}}`, now, now.Add(time.Minute)},
	} {
		got, ok := limitReset(c.text, c.now)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s: %v %v, want %v", c.text, got, ok, c.want)
		}
	}
	for _, text := range []string{
		"refused",
		"the agent stopped before finishing this turn (process exited)",
		"You've hit your 5-hour limit",
		"You've hit your 5-hour limit · resets 13pm",
		"You've hit your 5-hour limit · resets 3:75pm",
		"You've hit your weekly limit · resets Foo 18, 3pm",
		`{"code":-32603,"message":"Internal error: boom","data":{"errorKind":"overloaded"}}`,
		// A plain 429 after an allowed rate_limit_event.
		`{"code":-32603,"message":"Internal error: API Error: 429","data":{"errorKind":"rate_limit","rateLimit":{"status":"allowed","resetsAt":1796926800}}}`,
	} {
		if got, ok := limitReset(text, now); ok {
			t.Errorf("%s: %v, want none", text, got)
		}
	}
}

func TestAutoResumeSetting(t *testing.T) {
	ctx := Trusted(context.Background())
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	proj, _ := h.CreateProject(ctx, &inabav1.CreateProjectRequest{Cwd: t.TempDir()})
	inside, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", ProjectId: proj.Id})
	outside, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	set := func(project, thread string, on *bool) {
		t.Helper()
		if _, err := h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{ProjectId: project, ThreadId: thread, On: on}); err != nil {
			t.Fatal(err)
		}
	}
	resumes := func(th *inabav1.Thread) bool { return h.autoResumes(th) }
	if resumes(inside) || resumes(outside) {
		t.Fatal("on before anyone set it")
	}
	set("", "", proto.Bool(true))
	if !resumes(inside) || !resumes(outside) {
		t.Fatal("the host's does not reach its threads")
	}
	set(proj.Id, "", proto.Bool(false))
	if resumes(inside) || !resumes(outside) {
		t.Fatal("a project's does not override the host's, for its threads only")
	}
	set("", inside.Id, proto.Bool(true))
	if !resumes(inside) {
		t.Fatal("a thread's does not override its project's")
	}
	got, _ := h.GetAutoResume(ctx, nil)
	if !got.Host || got.Projects[proj.Id] || !got.Threads[inside.Id] || len(got.Threads) != 1 {
		t.Fatalf("levels = %v", got)
	}
	// Cleared, a level follows the one below again.
	set("", inside.Id, nil)
	if resumes(inside) {
		t.Fatal("a cleared thread does not follow its project")
	}
	set(proj.Id, "", nil)
	if !resumes(inside) {
		t.Fatal("a cleared project does not follow the host")
	}
	// Each level is held to who may change it.
	if _, err := h.SetAutoResume(context.Background(), &inabav1.SetAutoResumeRequest{On: proto.Bool(false)}); err == nil {
		t.Fatal("the host's was set without host-settings")
	}
	if _, err := h.SetAutoResume(context.Background(), &inabav1.SetAutoResumeRequest{ProjectId: proj.Id, On: proto.Bool(false)}); err == nil {
		t.Fatal("a project's was set without projects")
	}
	if _, err := h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{ProjectId: "nope", On: proto.Bool(false)}); err == nil {
		t.Fatal("a project that does not exist was set")
	}
	// A deleted thread takes its own with it.
	set("", outside.Id, proto.Bool(true))
	h.DeleteThread(ctx, &inabav1.DeleteThreadRequest{ThreadId: outside.Id})
	if got, _ := h.GetAutoResume(ctx, nil); len(got.Threads) != 0 {
		t.Fatalf("after the thread was deleted: %v", got.Threads)
	}
}

func TestAutoResumeAfterLimit(t *testing.T) {
	path := filepath.Join(testdir.New(t), "inaba.db")
	ctx := Trusted(context.Background())
	h := New(fakeProvider{})
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	get := func() *inabav1.Thread {
		got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
		return got
	}
	hit := func() *inabav1.Thread {
		t.Helper()
		h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "limit:3:30pm (Asia/Seoul)"})
		for range 500 {
			if got := get(); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE && got.LastTurnFailed {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the limit's turn did not end")
		return nil
	}
	// Off, the default: nothing is planned.
	if got := hit(); got.ResumeAt != nil {
		t.Fatalf("planned with auto-resume off: %v", got.ResumeAt)
	}
	h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{On: proto.Bool(true)})
	if got := hit(); got.ResumeAt == nil || !got.ResumeAt.AsTime().After(time.Now()) {
		t.Fatalf("not planned after the limit: %v", got.ResumeAt)
	}
	// Anything sent calls it off.
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"})
	waitIdleHost(t, h, th.Id)
	if got := get(); got.ResumeAt != nil {
		t.Fatalf("still planned after a message: %v", got.ResumeAt)
	}
	// So does CancelResume, and turning the setting off where the thread is.
	hit()
	if got, _ := h.CancelResume(ctx, &inabav1.CancelResumeRequest{ThreadId: th.Id}); got.ResumeAt != nil {
		t.Fatalf("still planned after cancelling: %v", got.ResumeAt)
	}
	hit()
	h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{ThreadId: th.Id, On: proto.Bool(false)})
	if got := get(); got.ResumeAt != nil {
		t.Fatalf("still planned with it turned off: %v", got.ResumeAt)
	}
	h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{ThreadId: th.Id})

	// Planned with a message queued behind the limit, the queue waits; once due, "continue" goes, then the queue.
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"})
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "limit:3:30pm (Asia/Seoul)"})
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "after"})
	t1, _ := h.thread(th.Id)
	t1.mu.Lock()
	sess := t1.sess.(*fakeSession)
	t1.mu.Unlock()
	sess.stop <- struct{}{}
	var planned *inabav1.Thread
	for range 500 {
		if planned = get(); planned.ResumeAt != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if planned.ResumeAt == nil || !planned.QueuePaused || len(planned.Queue) != 1 {
		t.Fatalf("after the limit with a message queued: %v", planned)
	}
	before := logLine(t, h, th.Id)
	t1.mu.Lock()
	t1.meta.ResumeAt = timestamppb.Now()
	t1.armResume()
	t1.mu.Unlock()
	endsWith(t, h, th.Id, before+" user:continue ended:end_turn user:after ended:end_turn")
	if got := get(); got.ResumeAt != nil || got.QueuePaused {
		t.Fatalf("after resuming: %v", got)
	}

	// The plan outlives a restart, and one due by then goes once the host can start agents.
	hit()
	t1, _ = h.thread(th.Id)
	t1.mu.Lock()
	t1.meta.ResumeAt = timestamppb.New(time.Now().Add(-time.Minute))
	t1.save.meta(t1.meta)
	t1.mu.Unlock()
	before = logLine(t, h, th.Id)
	h.Close()
	h = New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.ResumeAt == nil {
		t.Fatal("the plan was lost in the restart")
	}
	h.ResumeTurns()
	endsWith(t, h, th.Id, before+" user:continue ended:end_turn")
}

// A resume due is called off where it is no longer wanted, waits for a thread that is not idle, and goes as the
// person whose turn met the limit.
func TestAutoResumeWhenDue(t *testing.T) {
	ctx := Trusted(context.Background())
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{On: proto.Bool(true)})
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	t1, _ := h.thread(th.Id)
	hit := func() {
		t.Helper()
		h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "limit:3:30pm (Asia/Seoul)"})
		for range 500 {
			if t1.snapshot().ResumeAt != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("not planned after the limit")
	}
	// fire makes the plan due now and waits for the timer to have run.
	fire := func() *inabav1.Thread {
		t.Helper()
		t1.mu.Lock()
		at := time.Now()
		t1.meta.ResumeAt = timestamppb.New(at)
		t1.mu.Unlock()
		t1.resumeAfterLimit(at)
		return t1.snapshot()
	}
	hit()
	before := logLine(t, h, th.Id)
	h.SetLabel(th.Id, "archived", "1")
	if got := fire(); got.ResumeAt != nil || logLine(t, h, th.Id) != before {
		t.Fatalf("resumed while archived: %v", got.ResumeAt)
	}
	h.SetLabel(th.Id, "archived", "")
	hit()
	// The setting gone from under it, not through SetAutoResume.
	h.dropSetting(autoResumeKey)
	if got := fire(); got.ResumeAt != nil || logLine(t, h, th.Id) != before+" user:limit:3:30pm (Asia/Seoul) failed" {
		t.Fatalf("resumed with the setting off: %v", got.ResumeAt)
	}
	h.SetAutoResume(ctx, &inabav1.SetAutoResumeRequest{On: proto.Bool(true)})
	hit()
	t1.mu.Lock()
	t1.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_WAITING
	t1.mu.Unlock()
	if got := fire(); got.ResumeAt == nil || !got.ResumeAt.AsTime().After(time.Now()) {
		t.Fatalf("not tried again while waiting: %v", got.ResumeAt)
	}
	t1.mu.Lock()
	t1.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_IDLE
	t1.asker = func(p string) bool { return p == "host-settings" }
	t1.mu.Unlock()
	before = logLine(t, h, th.Id)
	fire()
	endsWith(t, h, th.Id, before+" user:continue ended:end_turn")
	if !h.AskerMay(th.Id, "host-settings") {
		t.Fatal("the resume lost its sender's permissions")
	}
}

func waitIdleHost(t *testing.T, h *Host, id string) {
	t.Helper()
	for range 500 {
		if th, _ := h.GetThread(Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: id}); th.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("thread did not become idle")
}

func endsWith(t *testing.T, h *Host, id, want string) {
	t.Helper()
	for range 500 {
		if logLine(t, h, id) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := logLine(t, h, id); !strings.HasSuffix(got, want) {
		t.Fatalf("log = %s\nwant %s", got, want)
	}
}
