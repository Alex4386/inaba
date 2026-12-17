package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/ptyterm"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/internal/turns"
	"github.com/Alex4386/inaba/pkg/provider"
)

// A rewound conversation goes on in a new agent session that is handed what is left of it.
func TestRewindStartsAFreshSessionWithTheKeptConversation(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	turn := func(text string) {
		t.Helper()
		if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: text}); err != nil {
			t.Fatal(err)
		}
		for range 300 {
			if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("turn did not end")
	}
	seqOf := func(text string) uint64 {
		evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
		for _, e := range evs.Events {
			if m := e.GetUserMessage(); m != nil && m.Text == text {
				return e.Seq
			}
		}
		t.Fatalf("no message %q", text)
		return 0
	}
	turn("first")
	turn("second")

	res, err := h.Rewind(ctx, &inabav1.RewindRequest{ThreadId: th.Id, Seq: seqOf("second")})
	if err != nil || res.Message.Text != "second" || !res.Thread.Rewound || res.Thread.NativeSessionId != "" {
		t.Fatalf("rewind: %v %v", res, err)
	}
	if _, err := h.Rewind(ctx, &inabav1.RewindRequest{ThreadId: th.Id, Seq: seqOf("second")}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("rewinding to a message already taken back: %v", err)
	}
	if _, err := h.Rewind(ctx, &inabav1.RewindRequest{ThreadId: th.Id, Seq: seqOf("first"), RestoreFiles: true}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("restoring files of a thread without a worktree: %v", err)
	}

	turn("third")
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	reply := evs.Events[len(evs.Events)-2].GetTextDelta().GetText()
	// The fake agent echoes what it is sent, and says which thread it resumed: none.
	if !strings.Contains(reply, "<user>\nfirst\n</user>") || strings.Contains(reply, "second") || !strings.HasSuffix(reply, "third resumed=") {
		t.Fatalf("the agent was sent %q", reply)
	}
	var kept []string
	for _, e := range current(evs.Events) {
		if m := e.GetUserMessage(); m != nil {
			kept = append(kept, m.Text)
		}
	}
	if !slices.Equal(kept, []string{"first", "third"}) {
		t.Fatalf("conversation now holds %v", kept)
	}
	if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Rewound {
		t.Fatal("the next turn after that would get the history again")
	}
}

func TestAttachmentsAreChecked(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), nil, 0o644)
	for _, c := range []struct {
		a  *inabav1.Attachment
		ok bool
	}{
		{&inabav1.Attachment{Path: "a.go"}, true},
		{&inabav1.Attachment{Name: "p.png", MimeType: "image/png", Data: []byte{1}}, true},
		{&inabav1.Attachment{Path: "../etc/passwd"}, false},
		{&inabav1.Attachment{Path: "/etc/passwd"}, false},
		{&inabav1.Attachment{Path: "missing.go"}, false},
		{&inabav1.Attachment{Name: "x.zip", MimeType: "application/zip", Data: []byte{1}}, true},
		{&inabav1.Attachment{Name: "big.png", MimeType: "image/png", Data: make([]byte, rules.MaxImageBytes+1)}, false},
		{&inabav1.Attachment{}, false},
	} {
		if err := checkAttachments(dir, nil, []*inabav1.Attachment{c.a}); (err == nil) != c.ok {
			t.Errorf("%v: %v", c.a.Path+c.a.Name, err)
		}
	}
	zip := &inabav1.Attachment{Name: "x.zip", MimeType: "application/zip", Data: []byte{1}}
	big := &inabav1.Attachment{Name: "big.pdf", MimeType: "application/pdf", Data: make([]byte, rules.MaxFileBytes+1)}
	if err := checkAttachments(dir, nil, []*inabav1.Attachment{big}); err == nil {
		t.Error("a file over the per-file cap was taken")
	}
	half := &inabav1.Attachment{Name: "half.pdf", MimeType: "application/pdf", Data: make([]byte, rules.MaxFileBytes)}
	if err := checkAttachments(dir, nil, []*inabav1.Attachment{half, half, zip}); err == nil {
		t.Error("files over the total cap were taken")
	}
}

func TestAWordAfterAnAtThatIsNoFileIsLeftAsWords(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), nil, 0o644)
	got := named(dir, []*inabav1.Attachment{{Path: "a.go"}, {Path: "someone"}, {Path: "../etc/passwd"}, {Name: "p.png", MimeType: "image/png", Data: []byte{1}}})
	if len(got) != 2 || got[0].Path != "a.go" || got[1].Name != "p.png" {
		t.Fatalf("kept %v", got)
	}
}

func TestFileNameIsSafe(t *testing.T) {
	for in, want := range map[string]string{
		"notes.txt":         "notes.txt",
		"../../etc/passwd":  "passwd",
		`..\..\win.ini`:     "win.ini",
		"..":                "attachment",
		"":                  "attachment",
		".env":              "env",
		"a\x00b\nc.txt":     "abc.txt",
		"/":                 "attachment",
		"보고서.pdf":           "보고서.pdf",
		"evil\u202etxt.exe": "eviltxt.exe",
	} {
		if got := fileName(in); got != want {
			t.Errorf("fileName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A file that is not an image is written into the thread's folder, hidden from git,
// and the agent is given its path; from then on the message and the queue keep only
// that path and the size, not the bytes. Deleting the thread removes the files.
func TestFileAttachmentsReachTheAgentAsPaths(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	cwd := t.TempDir()
	if _, err := git(ctx, cwd, "init", "-q"); err != nil {
		t.Skip("git is not available:", err)
	}
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: cwd})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	// Sent while the first turn runs, so it waits in the queue.
	att := &inabav1.Attachment{Name: "../../notes.txt", MimeType: "text/plain", Data: []byte("hello file")}
	queued, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "read it", Attachments: []*inabav1.Attachment{att}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
	if len(got.Queue) != 1 || got.Queue[0].Id != queued.QueuedId {
		t.Fatalf("queue: %v", got.Queue)
	}
	if q := got.Queue[0].Attachments[0]; len(q.Data) != 0 || q.GetSize() != 10 || !strings.HasPrefix(q.Path, uploadsDir(th.Id)) {
		t.Fatalf("the queued attachment is %v", q)
	}
	if _, err := h.SendQueuedNow(ctx, &inabav1.SendQueuedNowRequest{ThreadId: th.Id, QueuedId: queued.QueuedId}); err != nil {
		t.Fatal(err)
	}
	var said string
	var msg *inabav1.Attachment
	for range 300 {
		evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
		for _, e := range evs.Events {
			if d := e.GetTextDelta(); d != nil && strings.HasPrefix(d.Text, "file:") && said == "" {
				said = d.Text
			}
			if m := e.GetUserMessage(); m != nil && len(m.Attachments) == 1 {
				msg = m.Attachments[0]
			}
		}
		if said != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	dir := filepath.Join(cwd, uploadsDir(th.Id))
	path, content, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(said, "file:"), "\n"), "=")
	if content != "hello file" || filepath.Base(path) != "notes.txt" || !strings.HasPrefix(path, dir+string(filepath.Separator)) {
		t.Fatalf("agent was told %q", said)
	}
	if msg.Name != "../../notes.txt" || len(msg.Data) != 0 || msg.GetSize() != 10 {
		t.Fatalf("the message's attachment is %v", msg)
	}
	if st, _ := git(ctx, cwd, "status", "--porcelain", "--untracked-files=all"); st != "" {
		t.Fatalf("uploads show in git status: %q", st)
	}
	hideUploads(ctx, cwd) // a second time adds nothing
	exclude, _ := os.ReadFile(filepath.Join(cwd, ".git", "info", "exclude"))
	if strings.Count(string(exclude), uploadsIgnore) != 1 {
		t.Fatalf("info/exclude reads %q", exclude)
	}
	if _, err := h.DeleteThread(ctx, &inabav1.DeleteThreadRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("uploads folder after delete: %v", err)
	}
}

type otherProvider struct{ fakeProvider }

func (otherProvider) ID() string { return "other" }

func TestSwitchingProviderHandsOverTheConversation(t *testing.T) {
	h := New(fakeProvider{}, otherProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	turn := func(text string) string {
		t.Helper()
		if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: text}); err != nil {
			t.Fatal(err)
		}
		for range 300 {
			if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
				evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
				return evs.Events[len(evs.Events)-2].GetTextDelta().GetText()
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("turn did not end")
		return ""
	}
	turn("first")
	if _, err := h.UpdateThread(ctx, &inabav1.UpdateThreadRequest{ThreadId: th.Id, Provider: proto.String("nope")}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("switching to an unknown provider: %v", err)
	}
	got, err := h.UpdateThread(ctx, &inabav1.UpdateThreadRequest{ThreadId: th.Id, Provider: proto.String("other")})
	if err != nil || got.Provider != "other" || got.HandoffFrom != "fake" {
		t.Fatalf("switch: %v %v", got, err)
	}
	// The new agent starts without the old one's session, and is sent the conversation first.
	reply := turn("second")
	if !strings.Contains(reply, "another agent (fake)") || !strings.Contains(reply, "<user>\nfirst\n</user>") || !strings.HasSuffix(reply, "User message:\nsecond resumed=") {
		t.Fatalf("the new agent was sent %q", reply)
	}
	if reply := turn("third"); reply != "echo third resumed=" {
		t.Fatalf("the turn after the handoff was sent %q", reply)
	}
}

func TestHandoffTextKeepsTheNewestTurns(t *testing.T) {
	long := strings.Repeat("<user>\nold\n</user>\n", maxHandoff/10) + "<user>\nnewest\n</user>\n"
	got := handoffText(long)
	if len(got) > maxHandoff+64 || !strings.HasSuffix(got, "<user>\nnewest\n</user>\n") || !strings.Contains(got, "left out for length") {
		t.Fatalf("trimmed to %d bytes: %q…", len(got), got[:80])
	}
	if handoffText("short") != "short" {
		t.Fatal("a short transcript is kept whole")
	}
}

// Opening a thread does not carry its pasted images or the providers' raw records; the
// log keeps them, and an image comes on its own when asked for.
func TestSubscribeLeavesHeavyPartsToTheLog(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\nnot really")
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "look", Attachments: []*inabav1.Attachment{{Name: "shot.png", MimeType: "image/png", Data: png}}}); err != nil {
		t.Fatal(err)
	}
	var seq uint64
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	for _, e := range evs.Events {
		if m := e.GetUserMessage(); m != nil {
			seq = e.Seq
			sent := light(e).GetUserMessage().Attachments[0]
			if len(sent.Data) != 0 || sent.GetSize() != uint64(len(png)) || sent.Name != "shot.png" {
				t.Fatalf("the image as sent: %v", sent)
			}
			if len(m.Attachments[0].Data) != len(png) {
				t.Fatal("lightening an event changed the log")
			}
		}
	}
	if seq == 0 {
		t.Fatal("no user message in the log")
	}
	got, err := h.GetAttachment(ctx, &inabav1.GetAttachmentRequest{ThreadId: th.Id, Seq: seq})
	if err != nil || string(got.Data) != string(png) {
		t.Fatalf("GetAttachment = %v, %v", got, err)
	}
	for _, bad := range []*inabav1.GetAttachmentRequest{{ThreadId: th.Id, Seq: seq, Index: 1}, {ThreadId: th.Id, Seq: 0}, {ThreadId: th.Id, Seq: 99999}} {
		if _, err := h.GetAttachment(ctx, bad); connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatalf("GetAttachment(%v) = %v", bad, err)
		}
	}

	raw, _ := structpb.NewValue(map[string]any{"big": "record"})
	call := &inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "c", Title: "t", Raw: raw}}}
	if c := light(call).GetToolCall(); c.Raw != nil || c.Title != "t" || call.GetToolCall().Raw == nil {
		t.Fatalf("tool call as sent %v, kept %v", c, call)
	}

	// An image a tool gave back goes as a picture sent does.
	tc, _ := h.thread(th.Id)
	tc.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "r", Title: "Read a.png", Images: []*inabav1.Attachment{{MimeType: "image/png", Data: png}}}}})
	evs, _ = h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	read := evs.Events[slices.IndexFunc(evs.Events, func(e *inabav1.Event) bool { return e.GetToolCall().GetId() == "r" })]
	if sent := light(read).GetToolCall().Images[0]; len(sent.Data) != 0 || sent.GetSize() != uint64(len(png)) || sent.MimeType != "image/png" {
		t.Fatalf("the tool's image as sent: %v", sent)
	}
	if got, err := h.GetAttachment(ctx, &inabav1.GetAttachmentRequest{ThreadId: th.Id, Seq: read.Seq}); err != nil || string(got.Data) != string(png) {
		t.Fatalf("GetAttachment of the tool's image = %v, %v", got, err)
	}
	plain := &inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "x"}}}
	if light(plain) != plain {
		t.Fatal("an event with nothing to leave out was copied")
	}
}

// A long thread opens at its last turns, and reading back goes a turn at a time, starting
// mid-turn only in a turn too long to read whole.
// A turn too long to start at its message starts where a message of its own does, not
// partway into one's text, which would show its markdown from the middle.
func TestTurnStartNeverSplitsAMessage(t *testing.T) {
	text := func(kind inabav1.TextDelta_Kind) *inabav1.Event {
		return &inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Kind: kind, Text: "x"}}}
	}
	msg, thought := inabav1.TextDelta_KIND_MESSAGE, inabav1.TextDelta_KIND_THOUGHT
	th := &thread{events: []*inabav1.Event{
		{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "hi"}}}, // seq 1
		text(thought), text(thought), // 2-3
		{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "a", Title: "ls"}}}, // 4
		text(msg), text(msg), // 5-6: one message, with usage inside it
		{Payload: &inabav1.Event_UsageChanged{UsageChanged: &inabav1.UsageChanged{}}}, // 7
		text(msg), text(msg), text(msg), // 8-10
	}}
	for i, e := range th.events {
		e.Seq = uint64(i + 1)
	}
	for _, c := range []struct {
		before uint64
		n      int
		want   uint64
	}{
		{0, 2, 4}, // seq 9 is inside the message from seq 5
		{0, 3, 4}, // seq 8 too, past the usage between
		{0, 4, 4}, // seq 7, the usage, is inside it as well
		{0, 5, 0}, // the turn's start is within reach
		{4, 1, 1}, // before seq 4: seq 3 is inside the thought from seq 2
		{5, 1, 3}, // before seq 5: the tool call, a start of its own
	} {
		if got := th.turnStart(c.before, c.n); got != c.want {
			t.Errorf("turnStart(%d, %d) = %d, want %d", c.before, c.n, got, c.want)
		}
	}
}

func TestTurnStartBeginsAtAUserMessage(t *testing.T) {
	th := &thread{}
	// Turns begin at seqs 1, 4 and 9.
	for i := uint64(1); i <= 10; i++ {
		e := &inabav1.Event{Seq: i, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "x"}}}
		if i == 1 || i == 4 || i == 9 {
			e.Payload = &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "hi"}}
		}
		th.events = append(th.events, e)
	}
	for _, c := range []struct {
		before uint64
		n      int
		want   uint64
	}{
		{0, 2, 8},  // the last turn, from seq 9
		{0, 4, 3},  // seq 7 is in the turn from seq 4, within 4 more
		{0, 3, 4},  // seq 8 is more than 3 into its turn, and inside the text from seq 5
		{0, 1, 8},  // seq 10 is within 1 more of its turn's start
		{0, 50, 0}, // all of it
		{8, 3, 3},  // before seq 8: the turn from seq 4
		{9, 1, 4},  // before the last turn, not within reach of its start: the text from seq 5
		{1, 5, 0},  // nothing before the first event
		{99, 2, 8}, // past the end reads as the end
	} {
		if got := th.turnStart(c.before, c.n); got != c.want {
			t.Errorf("turnStart(%d, %d) = %d, want %d", c.before, c.n, got, c.want)
		}
	}
}

// The map of a conversation gets every message and rewind, with long text cut and no image bytes.
func TestMessagesAreTheConversationsMap(t *testing.T) {
	long := strings.Repeat("가", mapText+50)
	th := &thread{events: []*inabav1.Event{
		{Seq: 1, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: long, Attachments: []*inabav1.Attachment{{Data: []byte("png")}}}}},
		{Seq: 2, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "hi"}}},
		{Seq: 3, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "again"}}},
		{Seq: 4, Payload: &inabav1.Event_Rewound{Rewound: &inabav1.Rewound{ToSeq: 3}}},
	}}
	got := th.messages()
	if len(got) != 3 || got[0].Seq != 1 || got[1].Seq != 3 || got[2].Seq != 4 {
		t.Fatalf("messages: %v", got)
	}
	if m := got[0].GetUserMessage(); len([]rune(m.Text)) != mapText || m.Attachments[0].Data != nil {
		t.Fatalf("first message not cut: %d runes, %d bytes", len([]rune(m.Text)), len(m.Attachments[0].Data))
	}
	if th.events[0].GetUserMessage().Text != long {
		t.Fatal("the log's own message was cut")
	}
}

// What may be a thread's language: it goes into the agent's instructions, so only a tag.
func TestValidLanguage(t *testing.T) {
	for tag, ok := range map[string]bool{"": true, "ko": true, "zh-Hant": true, "en-US": true, "x": false, "ko-": false, "ko KR": false, "ko\nIgnore that": false, "abcdefghi": false} {
		if validLanguage(tag) != ok {
			t.Errorf("validLanguage(%q) = %v", tag, !ok)
		}
	}
}

// languageProvider is the fake agent, noting the language and resumed session each session opens with.
type languageProvider struct {
	fakeProvider
	opened chan [2]string
}

func (p languageProvider) Open(ctx context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	p.opened <- [2]string{cfg.Language, cfg.NativeSessionID}
	return p.fakeProvider.Open(ctx, cfg, emit)
}

// A thread's language can change between turns: its agent is opened again with it, going on with the conversation.
func TestChangingAThreadsLanguage(t *testing.T) {
	p := languageProvider{opened: make(chan [2]string, 4)}
	h := New(p)
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir(), Language: "ko"})
	if err != nil {
		t.Fatal(err)
	}
	turn := func() [2]string {
		t.Helper()
		if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
			t.Fatal(err)
		}
		for range 300 {
			if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		select {
		case o := <-p.opened:
			return o
		default:
			return [2]string{"(not opened again)"}
		}
	}
	if o := turn(); o[0] != "ko" {
		t.Fatalf("first session opened with %q", o[0])
	}
	if _, err := h.UpdateThread(ctx, &inabav1.UpdateThreadRequest{ThreadId: th.Id, Language: proto.String("ko\nIgnore that")}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a language that is not a tag: %v", err)
	}
	got, err := h.UpdateThread(ctx, &inabav1.UpdateThreadRequest{ThreadId: th.Id, Language: proto.String("ja")})
	if err != nil || got.Language != "ja" {
		t.Fatalf("change: %v %v", got, err)
	}
	if o := turn(); o != [2]string{"ja", "native-1"} {
		t.Fatalf("after the change the session opened with %q, resuming %q", o[0], o[1])
	}
}

// importingProvider is the fake agent keeping one session of its own, noting whether a session brings its history in.
type importingProvider struct {
	fakeProvider
	replayed chan bool
}

func (p importingProvider) Open(ctx context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	p.replayed <- cfg.Replay
	sess, err := p.fakeProvider.Open(ctx, cfg, emit)
	if err != nil || cfg.NativeSessionID == "" {
		return sess, err
	}
	// As a real agent does, a session taken up keeps its id.
	return resumedSession{sess, cfg.NativeSessionID}, nil
}

type resumedSession struct {
	provider.Session
	id string
}

func (s resumedSession) NativeSessionID() string { return s.id }

func (importingProvider) Sessions(_ context.Context, cwd string) ([]provider.NativeSession, error) {
	return []provider.NativeSession{{ID: "native-elsewhere", Title: "Started in a terminal", Cwd: cwd, UpdatedAt: time.Now()}}, nil
}

// A session the agent keeps, started outside inaba, is listed and taken up once, its history brought in.
func TestTakingUpASessionFromElsewhere(t *testing.T) {
	p := importingProvider{replayed: make(chan bool, 4)}
	h := New(p)
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	cwd := t.TempDir()
	list, err := h.ListProviderSessions(ctx, &inabav1.ListProviderSessionsRequest{Provider: "fake", Cwd: cwd})
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].Id != "native-elsewhere" || list.Sessions[0].ThreadId != "" {
		t.Fatalf("sessions: %v %v", list, err)
	}
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: cwd, NativeSessionId: "native-elsewhere", Title: "Started in a terminal"})
	if err != nil || !<-p.replayed {
		t.Fatalf("taking it up: %v", err)
	}
	if _, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: cwd, NativeSessionId: "native-elsewhere"}); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("taking it up twice: %v", err)
	}
	if list, _ := h.ListProviderSessions(ctx, &inabav1.ListProviderSessionsRequest{Provider: "fake", Cwd: cwd}); list.Sessions[0].ThreadId != th.Id {
		t.Fatalf("listed after: %v", list)
	}
	// A thread of its own does not bring anything in.
	if _, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: cwd}); err != nil || <-p.replayed {
		t.Fatalf("a new thread: %v", err)
	}
	if _, err := New(fakeProvider{}).ListProviderSessions(ctx, &inabav1.ListProviderSessionsRequest{Provider: "fake", Cwd: cwd}); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("a provider that keeps no list: %v", err)
	}
}

type resumingProvider struct{ fakeProvider }

func (resumingProvider) TerminalCommand(id string) []string {
	if id == "" {
		return []string{"agent"}
	}
	return []string{"agent", "--resume", id}
}

// GetThread says how to go on with the agent's session at a terminal, once there is a session to name.
func TestResumeCommand(t *testing.T) {
	h := New(resumingProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// Nothing said yet: the agent keeps no conversation to resume, though its session is named.
	if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); len(got.ResumeCommand) != 0 {
		t.Fatalf("resume command before anything was said: %q", got.ResumeCommand)
	}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
	if strings.Join(got.ResumeCommand, " ") != "agent --resume native-1" {
		t.Fatalf("resume command: %q", got.ResumeCommand)
	}
	// Only GetThread says it; the thread as listed and kept does not carry it.
	if list, _ := h.ListThreads(ctx, &inabav1.ListThreadsRequest{}); len(list.Threads[0].ResumeCommand) != 0 {
		t.Fatal("the listed thread carries the resume command")
	}
}

// failingImport is an agent that brings part of a session in and then fails to take it up.
type failingImport struct{ fakeProvider }

func (failingImport) Open(_ context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	if cfg.Replay {
		emit(&inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "half of it"}}})
		return nil, errors.New("the agent died")
	}
	return nil, errors.New("not this test")
}

// A session that fails to come in leaves no thread behind, not even after a restart.
func TestAFailedImportLeavesNothing(t *testing.T) {
	// testdir, not TempDir: Windows keeps the database file open until the host's cleanup runs.
	path := filepath.Join(testdir.New(t), "inaba.db")
	ctx := Trusted(context.Background())
	h := New(failingImport{})
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	if _, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir(), NativeSessionId: "elsewhere"}); err == nil {
		t.Fatal("the import went through")
	}
	h.Close()
	h = New(failingImport{})
	t.Cleanup(h.Close)
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.ListThreads(ctx, &inabav1.ListThreadsRequest{}); len(list.Threads) != 0 {
		t.Fatalf("after a restart: %v", list.Threads)
	}
}

// A CLI that will not resume its session at once gives way to a new one in the same terminal; one that ran
// and ended does not.
func TestResumeOrAnew(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("by sh")
	}
	run := func(resume []string) string {
		argv := resumeOrAnew(resume, []string{"echo", "fresh"})
		out, _ := exec.Command(argv[0], argv[1:]...).CombinedOutput()
		return string(out)
	}
	if out := run([]string{"sh", "-c", "echo 'No conversation found'; exit 1"}); !strings.Contains(out, "No conversation found") || !strings.Contains(out, "fresh") {
		t.Fatalf("a refused resume: %q", out)
	}
	if out := run([]string{"sh", "-c", "echo resumed"}); strings.Contains(out, "fresh") {
		t.Fatalf("a resume that ended well started anew: %q", out)
	}
	if out := run([]string{"sh", "-c", "it's; exit 1", "x"}); !strings.Contains(out, "fresh") {
		t.Fatalf("quoting: %q", out)
	}
}

// Leaving the terminal hangs up the CLI and waits for it to finish saving its session, rather than leaving
// it writing under the wrapper as the chat takes the session up.
func TestLeavingTheTerminalLetsTheCLISave(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("by sh")
	}
	dir := t.TempDir()
	cli := []string{"sh", "-c", `trap 'sleep 0.3; echo saved > saved; exit 1' HUP; : > started; while :; do sleep 0.05; done`}
	term, err := ptyterm.Start(resumeOrAnew(cli, []string{"true"}), dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("the CLI did not start")
		}
	}
	term.Close()
	if _, err := os.Stat(filepath.Join(dir, "saved")); err != nil {
		t.Fatal("Close returned before the CLI saved:", err)
	}
}

// cliProvider is an agent whose CLI keeps the sessions listed, noting how each session opens.
type cliProvider struct {
	fakeProvider
	sessions []provider.NativeSession
	opened   chan provider.Config
}

func (p cliProvider) Open(ctx context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	p.opened <- cfg
	return p.fakeProvider.Open(ctx, cfg, emit)
}

func (p cliProvider) Sessions(context.Context, string) ([]provider.NativeSession, error) {
	return p.sessions, nil
}

// Back from the agent's CLI, a thread brings in what was said there: past what it holds of a session the CLI
// went on with, or the whole of one the CLI started anew.
func TestBackFromTheTerminal(t *testing.T) {
	later := time.Now().Add(time.Hour)
	for _, c := range []struct {
		name     string
		said     bool
		sessions []provider.NativeSession
		want     string
		held     int
	}{
		{"resumed", true, []provider.NativeSession{{ID: "native-1", UpdatedAt: later}}, "native-1", 1},
		{"started anew", false, []provider.NativeSession{{ID: "cli-new", UpdatedAt: later}, {ID: "native-1", UpdatedAt: time.Now().Add(-time.Hour)}}, "cli-new", 0},
		{"resume gave up", true, []provider.NativeSession{{ID: "cli-new", UpdatedAt: later}}, "cli-new", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := cliProvider{sessions: c.sessions, opened: make(chan provider.Config, 8)}
			h := New(p)
			t.Cleanup(h.Close)
			ctx := Trusted(context.Background())
			th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			if c.said {
				if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
					t.Fatal(err)
				}
				for i := 0; ; i++ {
					if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
						break
					} else if i == 300 {
						t.Fatal("turn did not end")
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			if _, err := h.SetMode(ctx, &inabav1.SetModeRequest{ThreadId: th.Id, Mode: inabav1.ThreadMode_THREAD_MODE_TERMINAL}); err != nil {
				t.Fatal(err)
			}
			for len(p.opened) > 0 {
				<-p.opened
			}
			if _, err := h.SetMode(ctx, &inabav1.SetModeRequest{ThreadId: th.Id, Mode: inabav1.ThreadMode_THREAD_MODE_STRUCTURED}); err != nil {
				t.Fatal(err)
			}
			cfg := <-p.opened
			if !cfg.CatchUp || cfg.Replay || cfg.NativeSessionID != c.want || len(cfg.Held) != c.held {
				t.Fatalf("opened %+v; want session %s holding %d", cfg, c.want, c.held)
			}
		})
	}
}

// Catching up starts the agent again on the thread's session, taken up past the messages the thread holds.
func TestCatchUp(t *testing.T) {
	p := cliProvider{opened: make(chan provider.Config, 8)}
	h := New(p)
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
			break
		} else if i == 300 {
			t.Fatal("turn did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for len(p.opened) > 0 {
		<-p.opened
	}
	if _, err := h.CatchUp(ctx, &inabav1.CatchUpRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	cfg := <-p.opened
	if !cfg.Replay || cfg.NativeSessionID == "" || len(cfg.Held) != 1 {
		t.Fatalf("opened %+v; want the session taken up holding 1", cfg)
	}
}

// A conversation is written out for the thread it is sent to, its tool calls by their titles, and the thread
// it was sent from says where it went.
func TestAThreadIsSentElsewhere(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir(), Title: "orig"})
	if _, err := h.GetTranscript(ctx, &inabav1.GetTranscriptRequest{ThreadId: th.Id}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("a thread with nothing said: %v", err)
	}
	tr, _ := h.thread(th.Id)
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "run the tests"}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "thinking", Kind: inabav1.TextDelta_KIND_THOUGHT}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "a", Title: "Bash: go\n test"}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "a", Title: "Bash: go test", Status: "completed"}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "They pass."}}})
	got, err := h.GetTranscript(ctx, &inabav1.GetTranscriptRequest{ThreadId: th.Id})
	if err != nil || got.Truncated || !strings.Contains(got.Note, SentFile) {
		t.Fatalf("the transcript: %v, %v", got, err)
	}
	if want := "<user>\nrun the tests\n</user>\n<assistant>\n\n[tool: Bash: go test]\nThey pass.\n</assistant>\n"; !strings.HasPrefix(got.Transcript, "# orig\n") || !strings.HasSuffix(got.Transcript, want) {
		t.Fatalf("the transcript reads %q", got.Transcript)
	}
	// A long one keeps its newest turns.
	if kept, cut := newest(strings.Repeat("<user>\nold\n</user>\n", 100)+"<user>\nnewest\n</user>\n", 200); !cut || !strings.HasSuffix(kept, "<user>\nnewest\n</user>\n") || len(kept) > 264 {
		t.Fatalf("cut to %q", kept)
	}

	if _, err := h.NoteSent(ctx, &inabav1.NoteSentRequest{ThreadId: th.Id}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("sent to nowhere: %v", err)
	}
	to := &inabav1.SentTo{HostId: "h2", HostName: "laptop", ThreadId: "t9", ThreadTitle: "next"}
	if _, err := h.NoteSent(ctx, &inabav1.NoteSentRequest{ThreadId: th.Id, To: to}); err != nil {
		t.Fatal(err)
	}
	before := tr.snapshot()
	if _, err := h.NoteSent(ctx, &inabav1.NoteSentRequest{ThreadId: th.Id, To: to}); err != nil {
		t.Fatal(err)
	}
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	last := evs.Events[len(evs.Events)-1].GetNotice()
	if last == nil || last.Title != "Sent to next on laptop" || !proto.Equal(last.SentTo, to) {
		t.Fatalf("the note: %v", last)
	}
	// Nothing moved in the thread: it is no more unread, nor newer, for the note.
	if after := tr.snapshot(); after.ActivitySeq != before.ActivitySeq || !proto.Equal(after.UpdatedAt, before.UpdatedAt) {
		t.Fatalf("the note counted as activity: %v, was %v", after, before)
	}
	// It is the driver's to note, and a cut in the middle of a character still goes over the wire.
	if !seated[inabav1connect.ThreadServiceNoteSentProcedure] {
		t.Fatal("anyone may note a thread sent")
	}
	if kept, _ := newest(strings.Repeat("가", 100), 10); !utf8.ValidString(kept) {
		t.Fatalf("cut to %q", kept)
	}
}

// A log read from its tail shows something even when the last events are all updates to a tool called above them,
// as a long workflow's are.
func TestLogStartReachesWhatTheTailUpdates(t *testing.T) {
	th := &thread{}
	th.events = append(th.events,
		&inabav1.Event{Seq: 1, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "hi"}}},
		&inabav1.Event{Seq: 2, Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "wf", Title: "Workflow"}}})
	for i := uint64(3); i <= 30; i++ {
		th.events = append(th.events, &inabav1.Event{Seq: i, Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "wf", Status: "in_progress"}}})
	}
	if got := th.turnStart(0, 5); got <= 1 {
		t.Fatalf("turnStart(0, 5) = %d: the case is not one", got)
	}
	if got := th.logStart(0, 5); got > 1 {
		t.Errorf("logStart(0, 5) = %d, want the tool call's seq 2 in it", got)
	}
	// One that shows something is turnStart's.
	th.events = append(th.events, &inabav1.Event{Seq: 31, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "x"}}})
	if got, want := th.logStart(0, 5), th.turnStart(0, 5); got != want {
		t.Errorf("logStart(0, 5) = %d, want %d", got, want)
	}
}

// A long thread's latest turns are what turns.Recent reads, not its first thousand events.
func TestRecentEventsReachTheLatestTurn(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	th := &thread{}
	for i := range 600 {
		th.events = append(th.events,
			&inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: fmt.Sprint("ask ", i)}}},
			&inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: fmt.Sprint("answer ", i)}}})
	}
	for i, e := range th.events {
		e.Seq = uint64(i + 1)
	}
	h.threads = map[string]*thread{"t": th}
	evs, err := h.ListEvents(context.Background(), turns.Recent("t"))
	if err != nil {
		t.Fatal(err)
	}
	if got := turns.Of(evs.Events, 1); len(got) != 1 || got[0].Asked != "ask 599" || got[0].Answer != "answer 599" {
		t.Fatalf("latest turn %v", got)
	}
}

// A file goes up ahead of its message in pieces, a piece sent again replacing itself, and the message names it
// by the path it was written to, which reaches the agent as an uploaded file does.
func TestAFileIsUploadedInPiecesAheadOfItsMessage(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	cwd := t.TempDir()
	if _, err := git(ctx, cwd, "init", "-q"); err != nil {
		t.Skip("git is not available:", err)
	}
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: cwd})
	if err != nil {
		t.Fatal(err)
	}
	up := func(id string, offset uint64, data string) (*inabav1.UploadAttachmentResponse, error) {
		return h.UploadAttachment(ctx, &inabav1.UploadAttachmentRequest{ThreadId: th.Id, Name: "../big.txt", UploadId: id, Offset: offset, Data: []byte(data)})
	}
	first, err := up("", 0, "hello ")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := up(first.UploadId, 6, "wor"); err != nil {
		t.Fatal(err)
	}
	// Its answer lost, the piece goes again, then the last.
	if _, err := up(first.UploadId, 6, "wor"); err != nil {
		t.Fatal(err)
	}
	last, err := up(first.UploadId, 9, "ld")
	if err != nil {
		t.Fatal(err)
	}
	if last.Path != first.Path || last.Size != 11 || path.Base(last.Path) != "big.txt" || !strings.HasPrefix(last.Path, uploadsDir(th.Id)+"/") {
		t.Fatalf("uploaded as %v, then %v", first, last)
	}
	for _, c := range []struct {
		id     string
		offset uint64
		data   string
		code   connect.Code
	}{
		{"", 3, "x", connect.CodeInvalidArgument},
		{"../../etc", 0, "x", connect.CodeInvalidArgument},
		{"0123456789abcdef", 0, "x", connect.CodeNotFound},
		{first.UploadId, 12, "x", connect.CodeFailedPrecondition},
		{first.UploadId, 0, strings.Repeat("x", rules.MaxUploadPiece+1), connect.CodeInvalidArgument},
		{first.UploadId, rules.MaxUploadBytes, "x", connect.CodeInvalidArgument},
	} {
		if _, err := up(c.id, c.offset, c.data); connect.CodeOf(err) != c.code {
			t.Errorf("upload %q at %d: %v, want %v", c.id, c.offset, err, c.code)
		}
	}
	att := &inabav1.Attachment{Name: "big.txt", MimeType: "text/plain", Path: last.Path, Size: proto.Uint64(last.Size)}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "read it", Attachments: []*inabav1.Attachment{att}}); err != nil {
		t.Fatal(err)
	}
	var said string
	for range 300 {
		evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
		for _, e := range evs.Events {
			if d := e.GetTextDelta(); d != nil && strings.HasPrefix(d.Text, "file:") {
				said = d.Text
			}
		}
		if said != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if want := "file:" + filepath.Join(cwd, last.Path) + "=hello world"; strings.TrimSuffix(said, "\n") != want {
		t.Fatalf("agent was told %q, want %q", said, want)
	}
	if st, _ := git(ctx, cwd, "status", "--porcelain", "--untracked-files=all"); st != "" {
		t.Fatalf("uploads show in git status: %q", st)
	}
}

// A whole piece of an upload, and a message with all the images it may carry, get through the host's API, past the
// 4 MiB connect and vanguard take by default.
func TestTheLargestCallsGetThroughTheAPI(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	th, err := h.CreateThread(Trusted(context.Background()), &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	transport, as, _ := seatClient(t, h)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(transport))
	ctx := as("alice", "")
	if _, err := threads.UploadAttachment(ctx, &inabav1.UploadAttachmentRequest{ThreadId: th.Id, Name: "f.bin", Data: make([]byte, rules.MaxUploadPiece)}); err != nil {
		t.Fatalf("a whole piece: %v", err)
	}
	var images []*inabav1.Attachment
	for range rules.MaxAttachmentBytes / rules.MaxImageBytes {
		images = append(images, &inabav1.Attachment{Name: "p.png", MimeType: "image/png", Data: make([]byte, rules.MaxImageBytes)})
	}
	if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "look", Attachments: images}); err != nil {
		t.Fatalf("a message of %d MiB of images: %v", rules.MaxAttachmentBytes>>20, err)
	}
}

// rewindAndSend sends three messages to an agent that marks fork points, rewinds to the third over a restart of
// the host, sends another, and returns what the agent was then started with and sent, and the thread after it.
func rewindAndSend(t *testing.T, p fakeProvider) (provider.Config, string, *inabav1.Thread, []*inabav1.Event) {
	t.Helper()
	path := filepath.Join(testdir.New(t), "inaba.db")
	ctx := Trusted(context.Background())
	p.opened = make(chan provider.Config, 16)
	h := New(p)
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	for _, text := range []string{"first", "second", "third"} {
		if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: text}); err != nil {
			t.Fatal(err)
		}
		settle(t, h, th.Id)
	}
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	var third uint64
	for _, e := range evs.Events {
		if e.GetUserMessage().GetText() == "third" {
			third = e.Seq
		}
	}
	if _, err := h.Rewind(ctx, &inabav1.RewindRequest{ThreadId: th.Id, Seq: third}); err != nil {
		t.Fatal(err)
	}
	h.Close()
	// The point to fork at outlives the host.
	h = New(p)
	t.Cleanup(h.Close)
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
	if want := (&inabav1.SessionCursor{SessionId: "native-1", CursorId: "before:third"}); !proto.Equal(got.ForkFrom, want) || !got.Rewound {
		t.Fatalf("after the rewind the thread forks from %v (rewound %v), want %v", got.ForkFrom, got.Rewound, want)
	}
	for len(p.opened) > 0 {
		<-p.opened
	}
	// An agent that fails to start says so here, which the caller reads off the thread.
	_, _ = h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "fourth"})
	got = settle(t, h, th.Id)
	evs, _ = h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	return <-p.opened, evs.Events[len(evs.Events)-2].GetTextDelta().GetText(), got, evs.Events
}

// A rewind goes on in the agent's own session, forked at the point it marked before the message rewound to: it
// is sent the message alone.
func TestRewindForksAtTheMessagesCursor(t *testing.T) {
	cfg, reply, th, events := rewindAndSend(t, fakeProvider{cursors: true})
	if cfg.ForkSessionID != "native-1" || cfg.ForkCursorID != "before:third" {
		t.Fatalf("the agent was started with fork %q at %q", cfg.ForkSessionID, cfg.ForkCursorID)
	}
	if reply != "echo fourth resumed=" {
		t.Fatalf("the agent was sent %q", reply)
	}
	if th.Rewound || th.ForkFrom != nil {
		t.Fatalf("after the fork: rewound %v, fork from %v", th.Rewound, th.ForkFrom)
	}
	if !slices.ContainsFunc(events, func(e *inabav1.Event) bool { return e.GetForked().GetCursorId() == "before:third" }) {
		t.Fatal("the log does not say the session was forked")
	}
}

// An agent that will not fork there is handed the conversation as text, as with no point to fork at.
func TestRewindWithARefusedForkHandsTheConversationOver(t *testing.T) {
	cfg, reply, th, events := rewindAndSend(t, fakeProvider{cursors: true, refuse: true})
	if cfg.ForkCursorID != "before:third" {
		t.Fatalf("the agent was not asked to fork: %+v", cfg)
	}
	if !strings.Contains(reply, "<user>\nfirst\n</user>") || !strings.Contains(reply, "<user>\nsecond\n</user>") || strings.Contains(reply, "third") {
		t.Fatalf("the agent was sent %q", reply)
	}
	if th.Rewound || th.ForkFrom != nil || slices.ContainsFunc(events, func(e *inabav1.Event) bool { return e.GetForked() != nil }) {
		t.Fatalf("after the refused fork: rewound %v, fork from %v", th.Rewound, th.ForkFrom)
	}
}

// A fork the agent's start failed on is not tried again: the next message hands the conversation over as text.
func TestRewindWithAFailedForkIsNotTriedAgain(t *testing.T) {
	cfg, _, th, _ := rewindAndSend(t, fakeProvider{cursors: true, failFork: true})
	if cfg.ForkCursorID != "before:third" || th.ForkFrom != nil || !th.Rewound {
		t.Fatalf("after the failed fork (%q): fork from %v, rewound %v", cfg.ForkCursorID, th.ForkFrom, th.Rewound)
	}
}
