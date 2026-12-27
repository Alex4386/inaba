package threadlog

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The cases of yoke's ThreadTests.swift and Android's ThreadLogTest.kt, which these replace.

var at = &timestamppb.Timestamp{Seconds: 1_700_000_000}

func ev(seq uint64, p any) *inabav1.Event {
	e := &inabav1.Event{Seq: seq, Time: at}
	switch p := p.(type) {
	case *inabav1.UserMessage:
		e.Payload = &inabav1.Event_UserMessage{UserMessage: p}
	case *inabav1.TextDelta:
		e.Payload = &inabav1.Event_TextDelta{TextDelta: p}
	case *inabav1.ToolCall:
		e.Payload = &inabav1.Event_ToolCall{ToolCall: p}
	case *inabav1.TurnStarted:
		e.Payload = &inabav1.Event_TurnStarted{TurnStarted: p}
	case *inabav1.TurnEnded:
		e.Payload = &inabav1.Event_TurnEnded{TurnEnded: p}
	case *inabav1.Rewound:
		e.Payload = &inabav1.Event_Rewound{Rewound: p}
	case *inabav1.Plan:
		e.Payload = &inabav1.Event_Plan{Plan: p}
	case *inabav1.Notice:
		e.Payload = &inabav1.Event_Notice{Notice: p}
	case *inabav1.PromptSuggestions:
		e.Payload = &inabav1.Event_PromptSuggestions{PromptSuggestions: p}
	case *inabav1.Compaction:
		e.Payload = &inabav1.Event_Compaction{Compaction: p}
	case *inabav1.FormRequest:
		e.Payload = &inabav1.Event_FormRequest{FormRequest: p}
	case *inabav1.PermissionRequest:
		e.Payload = &inabav1.Event_PermissionRequest{PermissionRequest: p}
	case *inabav1.PermissionResolved:
		e.Payload = &inabav1.Event_PermissionResolved{PermissionResolved: p}
	case *inabav1.TurnChanges:
		e.Payload = &inabav1.Event_TurnChanges{TurnChanges: p}
	case *inabav1.RawEvent:
		e.Payload = &inabav1.Event_Raw{Raw: p}
	case *inabav1.ThreadTitle:
		e.Payload = &inabav1.Event_ThreadTitle{ThreadTitle: p}
	case *inabav1.QueueChanged:
		e.Payload = &inabav1.Event_QueueChanged{QueueChanged: p}
	case *inabav1.ModeChanged:
		e.Payload = &inabav1.Event_ModeChanged{ModeChanged: p}
	case *inabav1.ProviderChanged:
		e.Payload = &inabav1.Event_ProviderChanged{ProviderChanged: p}
	default:
		panic(p)
	}
	return e
}

func user(text string) *inabav1.UserMessage { return &inabav1.UserMessage{Text: text} }
func delta(text string) *inabav1.TextDelta {
	return &inabav1.TextDelta{Text: text, Kind: inabav1.TextDelta_KIND_MESSAGE}
}
func thought(text string) *inabav1.TextDelta {
	return &inabav1.TextDelta{Text: text, Kind: inabav1.TextDelta_KIND_THOUGHT}
}
func ended(reason, err string) *inabav1.TurnEnded {
	return &inabav1.TurnEnded{StopReason: reason, Error: err}
}

var started = &inabav1.TurnStarted{}

var events = []*inabav1.Event{
	ev(1, user("hi")),
	ev(2, started),
	ev(3, thought("hm")),
	ev(4, &inabav1.ToolCall{Id: "t", Title: "ls", Status: "pending"}),
	ev(5, &inabav1.ToolCall{Id: "t", Status: "completed", Output: "a"}),
	ev(6, delta("he")),
	ev(7, delta("llo")),
	ev(8, ended("end_turn", "")),
}

func fold(evs ...[]*inabav1.Event) *Log {
	l := New()
	for _, e := range evs {
		l.Apply(e)
	}
	return l
}

func cat(a []*inabav1.Event, b ...*inabav1.Event) []*inabav1.Event {
	return append(slices.Clone(a), b...)
}

// kinds names each item by its kind, as the oneof's field is named.
func kinds(items []*inabav1.ThreadLogItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = string(it.ProtoReflect().WhichOneof(it.ProtoReflect().Descriptor().Oneofs().ByName("kind")).Name())
	}
	return out
}

func same(t *testing.T, got, want []*inabav1.ThreadLogItem) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d items, want %d: %v", len(got), len(want), kinds(got))
	}
	for i := range got {
		if !proto.Equal(got[i], want[i]) {
			t.Fatalf("item %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func eq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestABatchFoldsAsOneEventAtATimeWould(t *testing.T) {
	one := New()
	for _, e := range events {
		one.Apply([]*inabav1.Event{e})
	}
	same(t, fold(events[:3], events[3:]).Items(), one.Items())
}

func TestALogReadFromPartwayFoldsAsTheWholeWould(t *testing.T) {
	all := cat(events, ev(9, &inabav1.Rewound{ToSeq: 1}))
	// From inside the tool call: its update and a rewind above where it begins show nothing.
	for _, k := range kinds(fold(all[4:]).Items()) {
		if k == "tool" || k == "user" {
			t.Fatalf("partial log shows a %s", k)
		}
	}
	n := 0
	for _, k := range kinds(fold(all[4:8]).Items()) {
		if k == "assistant" {
			n++
		}
	}
	eq(t, n, 1)
	// From the start, the same update is kept with its call.
	tool := fold(events).Items()[3].GetTool()
	eq(t, tool.Status+tool.Output+tool.Title, "completedals")
}

func TestAToolKeepsItsImagesAndTheirEventThroughUpdatesWithoutThem(t *testing.T) {
	size := uint64(3)
	image := &inabav1.Attachment{MimeType: "image/png", Size: &size}
	tool := fold([]*inabav1.Event{
		ev(1, &inabav1.ToolCall{Id: "t", Title: "Read a.png"}),
		ev(2, &inabav1.ToolCall{Id: "t", Images: []*inabav1.Attachment{image}}),
		ev(3, &inabav1.ToolCall{Id: "t", Status: "completed"}),
	}).Items()[0].GetTool()
	eq(t, tool.Status, "completed")
	eq(t, len(tool.Images), 1)
	eq(t, proto.Equal(tool.Images[0], image), true)
	eq(t, tool.ImagesSeq, 2)
}

func TestAToolKeepsTheTimeItBeganAndTheTimeItFirstEnded(t *testing.T) {
	timed := func(seq uint64, after int64, c *inabav1.ToolCall) *inabav1.Event {
		e := ev(seq, c)
		e.Time = &timestamppb.Timestamp{Seconds: at.Seconds + after}
		return e
	}
	running := fold([]*inabav1.Event{ev(1, &inabav1.ToolCall{Id: "t", Title: "ls"})}).Items()[0].GetTool()
	eq(t, running.EndedAt == nil, true)
	tool := fold([]*inabav1.Event{
		ev(1, &inabav1.ToolCall{Id: "t", Title: "ls"}),
		timed(2, 30, &inabav1.ToolCall{Id: "t", Output: "a"}),
		timed(3, 90, &inabav1.ToolCall{Id: "t", Status: "completed"}),
		timed(4, 120, &inabav1.ToolCall{Id: "t", Output: "a b"}),
	}).Items()[0].GetTool()
	eq(t, tool.At.GetSeconds(), at.Seconds)
	eq(t, tool.EndedAt.GetSeconds(), at.Seconds+90)
}

func TestWhatAResumedStreamSendsAgainIsSkipped(t *testing.T) {
	same(t, fold(events[:5], events[2:]).Items(), fold(events).Items())
}

func TestDeltasOfOneKindAreOneMessage(t *testing.T) {
	items := fold(events).Items()
	want := &inabav1.ThreadLogItem{Kind: &inabav1.ThreadLogItem_Assistant{Assistant: &inabav1.ThreadLogItem_Text{Text: "hello", At: at, Seq: 6}}}
	eq(t, proto.Equal(items[len(items)-1], want), true)
}

func TestAFormStandsInForTheToolThatAsksThenSaysItsAnswer(t *testing.T) {
	content, _ := structpb.NewStruct(map[string]any{"question_0": "A"})
	items := fold([]*inabav1.Event{
		ev(1, &inabav1.ToolCall{Id: "t", Title: "Which?"}),
		ev(2, &inabav1.FormRequest{RequestId: "r", Message: "Which?", ToolCallId: "t"}),
		ev(3, &inabav1.ToolCall{Id: "t", Status: "completed"}),
		ev(4, &inabav1.PermissionResolved{RequestId: "r", OptionId: "accept", Content: content}),
	}).Items()
	eq(t, len(items), 1)
	f := items[0].GetForm()
	eq(t, f.GetAnswer(), "accept")
	eq(t, f.Content.Fields["question_0"].GetStringValue(), "A")
}

// The web's case: a form on its own, its fields and pairs worked out with it.
func TestAFormShowsWhatItWasAnsweredWith(t *testing.T) {
	schema, _ := structpb.NewStruct(map[string]any{"type": "object", "properties": map[string]any{
		"question_0": map[string]any{"type": "string", "title": "Pick", "oneOf": []any{map[string]any{"const": "A", "title": "A"}}}}})
	content, _ := structpb.NewStruct(map[string]any{"question_0": "A"})
	l := fold([]*inabav1.Event{ev(1, &inabav1.FormRequest{RequestId: "r", Message: "Which?", Schema: schema, Url: "javascript:alert(1)"})})
	f := l.Items()[0].GetForm()
	// Still a URL form, offering only Skip, but the page is not one to open.
	eq(t, f.Url != nil && f.GetUrl() == "" && f.Answer == nil && len(f.Pairs) == 0, true)
	eq(t, len(f.Fields), 1)
	l.Apply([]*inabav1.Event{ev(2, &inabav1.PermissionResolved{RequestId: "r", OptionId: "accept", Content: content})})
	f = l.Items()[0].GetForm()
	eq(t, f.GetAnswer(), "accept")
	eq(t, len(f.Pairs), 1)
	// A lone question is the form's message.
	eq(t, f.Pairs[0].Question+"="+f.Pairs[0].Answer, "Which?=A")
	ok := fold([]*inabav1.Event{ev(1, &inabav1.FormRequest{RequestId: "r", Url: "https://example.com/a"})}).Items()[0].GetForm()
	eq(t, ok.GetUrl(), "https://example.com/a")
}

func TestAPermissionSaysItsAnswerOrThatItWasCancelled(t *testing.T) {
	l := fold([]*inabav1.Event{
		ev(1, &inabav1.PermissionRequest{RequestId: "a", Title: "Run?"}),
		ev(2, &inabav1.PermissionRequest{RequestId: "b", Title: "Run?"}),
		ev(3, &inabav1.PermissionResolved{RequestId: "a", OptionId: "allow"}),
		ev(4, &inabav1.PermissionResolved{RequestId: "b"}),
		ev(5, &inabav1.PermissionResolved{RequestId: "nope", OptionId: "x"}),
	})
	eq(t, l.Items()[0].GetPermission().GetAnswer(), "allow")
	eq(t, l.Items()[1].GetPermission().GetAnswer(), "cancelled")
}

func TestPlansAreKeptByIdPerTurnAndSuggestionsLastUntilThePersonSpeaks(t *testing.T) {
	l := fold([]*inabav1.Event{
		ev(1, user("go")),
		ev(2, &inabav1.Plan{Id: "plan", Entries: []*inabav1.Plan_Entry{{Content: "a", Status: "pending"}}}),
		ev(3, &inabav1.Plan{Id: "approved", Markdown: "# Do it"}),
		ev(4, &inabav1.Plan{Id: "plan", Entries: []*inabav1.Plan_Entry{{Content: "a", Status: "completed"}}}),
		ev(5, &inabav1.Plan{Id: "plan:sub", Entries: []*inabav1.Plan_Entry{{Content: "b"}}}),
		ev(6, &inabav1.Plan{Id: "plan:sub", Removed: true}),
		ev(7, &inabav1.Notice{Severity: "warning", Title: "Limit", Description: "soon", Notified: true}),
		ev(8, &inabav1.PromptSuggestions{Suggestions: []string{"run the tests"}}),
	})
	var plans []*inabav1.ThreadLogItem_PlanItem
	for _, it := range l.Items() {
		if p := it.GetPlan(); p != nil {
			plans = append(plans, p)
		}
	}
	eq(t, len(plans), 2)
	eq(t, plans[0].Id+","+plans[1].Id, "plan,approved")
	eq(t, plans[0].Entries[0].Status, "completed")
	eq(t, plans[1].GetMarkdown(), "# Do it")
	eq(t, plans[0].Markdown == nil, true)
	items := l.Items()
	eq(t, proto.Equal(items[len(items)-1].GetNotice(), &inabav1.Notice{Severity: "warning", Title: "Limit", Description: "soon"}), true)
	d := l.Apply(nil)
	eq(t, strings.Join(d.GetSuggestions().GetTexts(), ","), "run the tests")
	eq(t, l.Apply([]*inabav1.Event{ev(9, user("ok"))}).Suggestions == nil, true)
}

func TestACompactionShowsOnceAsItLastStoodAndEndsWithItsTurn(t *testing.T) {
	items := fold([]*inabav1.Event{
		ev(1, started),
		ev(2, &inabav1.Compaction{Id: "a", Status: "in_progress"}),
		ev(3, &inabav1.Compaction{Id: "a", Status: "completed", Summary: "we did it"}),
		ev(4, &inabav1.Compaction{Id: "b", Status: "in_progress"}),
		ev(5, &inabav1.TurnEnded{}),
	}).Items()
	var got []string
	for _, it := range items {
		if c := it.GetCompaction(); c != nil {
			got = append(got, c.Id+"/"+c.Status+"/"+c.Summary)
		}
	}
	eq(t, strings.Join(got, ","), "a/completed/we did it,b/cancelled/")
}

var two = []*inabav1.Event{ev(1, user("one")), ev(2, delta("a")), ev(3, user("two")), ev(4, delta("b")), ev(5, &inabav1.PromptSuggestions{Suggestions: []string{"more"}})}

func TestARewindCutsAtItsMessageNotesItOnceAndDropsSuggestions(t *testing.T) {
	l := fold(cat(two, ev(6, &inabav1.Rewound{ToSeq: 3})))
	eq(t, strings.Join(kinds(l.Items()), ","), "user,assistant,note")
	eq(t, l.Apply(nil).Suggestions == nil, true)
	l.Apply([]*inabav1.Event{ev(7, &inabav1.Rewound{ToSeq: 99})})
	eq(t, strings.Join(kinds(l.Items()), ","), "user,assistant,note")
	// Taken back elsewhere: the note says so, in place of the one before it.
	l.Apply([]*inabav1.Event{ev(8, &inabav1.Rewound{ToSeq: 99, Elsewhere: true})})
	eq(t, l.Items()[2].GetNote().Kind, inabav1.ThreadLogItem_Note_KIND_REWOUND_ELSEWHERE)
	eq(t, len(l.Items()), 3)
}

func TestARewindLeavesNoNoteWithNoMessageLeft(t *testing.T) {
	eq(t, len(fold(cat(two, ev(6, &inabav1.Rewound{ToSeq: 1}))).Items()), 0)
}

func TestARewindPastWhatWasReadInClearsAPartialLog(t *testing.T) {
	eq(t, len(fold(cat(two[2:], ev(6, &inabav1.Rewound{ToSeq: 1}))).Items()), 0)
}

func TestATurnEndedOddlyOrFailedSaysSo(t *testing.T) {
	items := fold([]*inabav1.Event{ev(1, user("x")), ev(2, started), ev(3, ended("cancelled", "")), ev(4, started), ev(5, ended("", "boom")),
		ev(6, &inabav1.UserMessage{Text: "y", Resume: true}), ev(7, started), ev(8, ended("host_restarted", ""))}).Items()
	eq(t, items[2].GetNote().Kind, inabav1.ThreadLogItem_Note_KIND_TURN_ENDED)
	eq(t, items[2].GetNote().Reason, "cancelled")
	eq(t, items[4].GetError().Text, "boom")
	eq(t, proto.Equal(items[5].GetRestarted().At, at), true)
	eq(t, len(items), 7)
}

func TestNotesForProvidersAndModes(t *testing.T) {
	items := fold([]*inabav1.Event{ev(1, &inabav1.ProviderChanged{From: "a", Provider: "b"}),
		ev(2, &inabav1.ModeChanged{Mode: inabav1.ThreadMode_THREAD_MODE_TERMINAL}), ev(3, &inabav1.ModeChanged{Mode: inabav1.ThreadMode_THREAD_MODE_STRUCTURED})}).Items()
	eq(t, items[0].GetNote().From+">"+items[0].GetNote().To, "a>b")
	eq(t, items[1].GetNote().Kind, inabav1.ThreadLogItem_Note_KIND_TO_TERMINAL)
	eq(t, items[2].GetNote().Kind, inabav1.ThreadLogItem_Note_KIND_FROM_TERMINAL)
}

func TestASideChatForksThroughTheLastTurnThatEnded(t *testing.T) {
	eq(t, SideForkSeq(nil), 0)
	// Asked but not yet answered: nothing has ended to fork through.
	eq(t, SideForkSeq(fold(events[:7]).Items()), 0)
	eq(t, SideForkSeq(fold(events).Items()), 1)
	// A second turn still running forks through the first.
	eq(t, SideForkSeq(fold(cat(events, ev(9, user("more")), ev(10, started), ev(11, delta("so")))).Items()), 1)
	eq(t, SideForkSeq(fold(cat(events, ev(9, user("more")), ev(10, started), ev(11, ended("", "")))).Items()), 9)
	eq(t, fold(events).Apply(nil).SideForkSeq, 1)
}

func TestWorkAfterATurnEndedGetsATurnOfItsOwn(t *testing.T) {
	items := fold(cat(events, ev(9, delta("report")))).Items()
	own := items[len(items)-2].GetTurn()
	eq(t, own.Own, true)
	eq(t, own.Seq, 9)
	// More of it moves its end on rather than starting another.
	l := fold(cat(events, ev(9, delta("report")), ev(10, &inabav1.ToolCall{Id: "u", Title: "x"})))
	eq(t, strings.Join(kinds(l.Items()), ","), "user,turn,thought,tool,assistant,turn,assistant,tool")
}

// A turn the agent starts with no message, as an ACP v2 agent does to report work that ended, is its own and
// runs until it ends; the next with a message is the person's again. A log read from partway takes its first
// turn as the person's, as what came before it is not known.
func TestATurnStartedWithNoMessageIsTheAgentsOwnAndRunsUntilItEnds(t *testing.T) {
	l := fold(cat(events, ev(9, started), ev(10, delta("report"))))
	items := l.Items()
	own := items[len(items)-2].GetTurn()
	eq(t, own.Own, true)
	eq(t, own.Seq, 9)
	eq(t, own.EndedAt == nil, true)
	l.Apply([]*inabav1.Event{ev(11, ended("end_turn", "")), ev(12, user("next")), ev(13, started)})
	items = l.Items()
	eq(t, items[len(items)-4].GetTurn().EndedAt != nil, true)
	eq(t, items[len(items)-1].GetTurn().Own, false)
	eq(t, fold([]*inabav1.Event{ev(5, started)}).Items()[0].GetTurn().Own, false)
	eq(t, fold([]*inabav1.Event{ev(1, started)}).Items()[0].GetTurn().Own, true)
}

func TestRawParamsAreIndentedAsYokeShowsThem(t *testing.T) {
	params, _ := structpb.NewValue(map[string]any{"b": "x\"y/é\u0001", "a": 1.0, "c": []any{}, "d": map[string]any{}, "e": []any{0.1, true, nil, map[string]any{"z": 1e20}}})
	items := fold([]*inabav1.Event{ev(1, &inabav1.RawEvent{Method: "m", Params: params}), ev(2, &inabav1.RawEvent{Method: "n"})}).Items()
	want := "{\n  \"a\" : 1,\n  \"b\" : \"x\\\"y/é\\u0001\",\n  \"c\" : [\n\n  ],\n  \"d\" : {\n\n  },\n  \"e\" : [\n    0.10000000000000001,\n    true,\n    null,\n    {\n      \"z\" : 1e+20\n    }\n  ]\n}"
	if items[0].GetRaw().Json != want {
		t.Fatalf("%q\n%q", items[0].GetRaw().Json, want)
	}
	eq(t, items[0].GetRaw().Method, "m")
	eq(t, items[1].GetRaw().Json, "")
	eq(t, Pretty(structpb.NewStringValue("s")), `"s"`)
	eq(t, Pretty(structpb.NewNumberValue(1e-7)), "9.9999999999999995e-08")
}

func TestATurnsStepsFoldAndItsAnswerStandsAlone(t *testing.T) {
	items := fold(events).Items()
	blocks := Blocks(items)
	eq(t, len(blocks), 3)
	w := blocks[1].GetWork()
	eq(t, items[w.Turn].GetTurn().EndedAt != nil, true)
	eq(t, len(w.Items), 2)
	eq(t, items[blocks[2].GetItem()].GetAssistant().Text, "hello")
}

func TestARunningTurnFoldsEvenItsTextAndAnAnswerAloneIsNotFolded(t *testing.T) {
	running := Blocks(fold([]*inabav1.Event{ev(1, user("hi")), ev(2, started), ev(3, delta("so far"))}).Items())
	eq(t, len(running[1].GetWork().Items), 1)
	plain := Blocks(fold([]*inabav1.Event{ev(1, user("hi")), ev(2, started), ev(3, delta("hey")), ev(4, ended("", ""))}).Items())
	eq(t, len(plain), 2)
}

// A question answered is one of the steps, in its place among them: the work after it comes after it. One still
// waiting stays in view, under the steps.
func TestAnAnsweredQuestionStaysWhereItWasAsked(t *testing.T) {
	asked := []*inabav1.Event{ev(1, user("hi")), ev(2, started), ev(3, &inabav1.ToolCall{Id: "a", Title: "one"}),
		ev(4, &inabav1.FormRequest{RequestId: "q", Message: "Pick?"})}
	items := fold(asked).Items()
	blocks := Blocks(items)
	eq(t, len(blocks), 3)
	eq(t, items[blocks[2].GetItem()].GetForm().RequestId, "q")
	items = fold(cat(asked, ev(5, &inabav1.PermissionResolved{RequestId: "q", OptionId: "accept"}),
		ev(6, &inabav1.ToolCall{Id: "b", Title: "two"}), ev(7, delta("done")), ev(8, ended("", "")))).Items()
	blocks = Blocks(items)
	// user, the work (one, the question, two), the answer.
	eq(t, len(blocks), 3)
	var work []string
	for _, i := range blocks[1].GetWork().Items {
		work = append(work, kinds(items[i:i+1])...)
	}
	eq(t, strings.Join(work, ","), "tool,form,tool")
}

// A compaction in the middle of a turn is one of its steps, in its place: the work after it comes after it, and it is
// not drawn under all of them. One that is all a turn did (/compact) stays in view. One under way is not laid out, as
// it is said over the message box.
func TestACompactionStaysWhereItHappened(t *testing.T) {
	for _, events := range [][]*inabav1.Event{
		{ev(1, user("hi")), ev(2, started), ev(3, &inabav1.ToolCall{Id: "a", Title: "one"}), ev(4, &inabav1.Compaction{Id: "c", Status: "in_progress"})},
		{ev(1, user("hi")), ev(2, started), ev(3, delta("done")), ev(4, ended("", "")), ev(5, &inabav1.Compaction{Id: "c", Status: "in_progress"})},
	} {
		items := fold(events).Items()
		for _, b := range Blocks(items) {
			if w := b.GetWork(); w != nil {
				for _, i := range w.Items {
					eq(t, items[i].GetCompaction() == nil, true)
				}
			} else {
				eq(t, items[b.GetItem()].GetCompaction() == nil, true)
			}
		}
	}
	compacted := []*inabav1.Event{ev(1, user("hi")), ev(2, started), ev(3, &inabav1.ToolCall{Id: "a", Title: "one"}),
		ev(4, &inabav1.Compaction{Id: "c", Status: "in_progress"}), ev(5, &inabav1.Compaction{Id: "c", Status: "completed"}),
		ev(6, &inabav1.ToolCall{Id: "b", Title: "two"})}
	for _, events := range [][]*inabav1.Event{compacted, cat(compacted, ev(7, delta("done")), ev(8, ended("", "")))} {
		items := fold(events).Items()
		blocks := Blocks(items)
		var work []string
		for _, i := range blocks[1].GetWork().Items {
			work = append(work, kinds(items[i:i+1])...)
		}
		eq(t, strings.Join(work, ","), "tool,compaction,tool")
		for _, b := range blocks[2:] {
			eq(t, items[b.GetItem()].GetCompaction() == nil, true)
		}
	}
	alone := fold([]*inabav1.Event{ev(1, user("/compact")), ev(2, started), ev(3, &inabav1.Compaction{Id: "c", Status: "completed"}), ev(4, ended("", ""))}).Items()
	blocks := Blocks(alone)
	eq(t, len(blocks), 2)
	eq(t, alone[blocks[1].GetItem()].GetCompaction().Status, "completed")
}

func TestAWorkflowsAgentsStayInView(t *testing.T) {
	items := fold([]*inabav1.Event{ev(1, user("hi")), ev(2, started), ev(3, thought("x")),
		ev(4, &inabav1.ToolCall{Id: "w", Title: "workflow", Agents: []*inabav1.WorkflowAgent{{Id: "a"}}}), ev(5, delta("done")), ev(6, ended("", ""))}).Items()
	blocks := Blocks(items)
	// user, the work (the thought), the workflow's tool, the answer.
	eq(t, len(blocks), 4)
	eq(t, items[blocks[2].GetItem()].GetTool().Id, "w")
}

func TestKeysStayAndRepeatsAreCountedAfterTheLastMark(t *testing.T) {
	var keys []string
	for _, b := range Blocks(fold(cat(events, ev(9, &inabav1.TurnChanges{}), ev(10, &inabav1.TurnChanges{}))).Items()) {
		keys = append(keys, b.Key)
	}
	eq(t, strings.Join(keys, ","), "s1,s2,s6,s6+1,s6+2")
}

func TestATurnsChangesAreItems(t *testing.T) {
	items := fold(cat(events, ev(9, &inabav1.TurnChanges{Before: "a", After: "b", Files: 2}), ev(10, &inabav1.TurnChanges{Before: "b", After: "c"}))).Items()
	eq(t, items[len(items)-2].GetChanges().Files, 2)
	eq(t, items[len(items)-1].GetChanges().After, "c")
}

func TestALongTitleIsCut(t *testing.T) {
	eq(t, len([]rune(TitleFrom(strings.Repeat("a", 100)))), 80)
	eq(t, TitleFrom(strings.Repeat("a", 80)), strings.Repeat("a", 80))
	eq(t, TitleFrom(strings.Repeat("가", 81)), strings.Repeat("가", 79)+"…")
}

func TestAFormIsReadFilledAndSummed(t *testing.T) {
	schema := &structpb.Struct{}
	if err := protojson.Unmarshal([]byte(`{"type":"object","properties":{"question_1":{"type":"array","title":"Which","items":{"anyOf":[{"const":"x","title":"X"},{"const":"y"}]}},"question_0":{"type":"string","description":"Pick one","oneOf":[{"const":"A","title":"A"}]},"question_0_custom":{"type":"string"},"n":{"type":"number"},"e":{"enum":["p","q"]}}}`), schema); err != nil {
		t.Fatal(err)
	}
	fields := Fields(schema)
	var keys []string
	for _, f := range fields {
		keys = append(keys, f.Key)
	}
	eq(t, strings.Join(keys, ","), "e,n,question_0,question_0_custom,question_1")
	eq(t, fields[4].Choices[0].Title+fields[4].Choices[1].Title, "Xy")
	eq(t, fields[4].Multiple && fields[4].HasChoices, true)
	eq(t, fields[0].Type+fields[0].Choices[1].Value, "stringq")
	eq(t, fields[1].HasChoices, false)
	content, _ := structpb.NewStruct(map[string]any{"n": 3.0, "question_0_custom": "B", "question_1": []any{"x", "y"}})
	var qs, as []string
	for _, p := range Pairs("", fields, content) {
		qs, as = append(qs, p.Question), append(as, p.Answer)
	}
	eq(t, strings.Join(qs, "|"), "n|Pick one|Which")
	eq(t, strings.Join(as, "|"), "3|B|x, y")
	eq(t, len(Pairs("", fields, nil)), 0)
	eq(t, WebURL("javascript:alert(1)"), "")
	eq(t, WebURL("file:///etc/passwd"), "")
	eq(t, WebURL("https:/nohost"), "")
	eq(t, WebURL("HTTPS://example.com/a"), "HTTPS://example.com/a")
}

func TestNumbersAreShownAsWritten(t *testing.T) {
	for n, want := range map[float64]string{3: "3", -2: "-2", 1.5: "1.5", 0.1: "0.1", 1e20: "1e+20", 1234567.5: "1234567.5", 1e-5: "1e-05"} {
		eq(t, shown(structpb.NewNumberValue(n)), want)
	}
	eq(t, shown(structpb.NewBoolValue(true)), "true")
}

// Swift's localizedStandardCompare, as it sorted these on macOS.
func TestKeysSortAsAPersonCounts(t *testing.T) {
	keys := []string{"question_10", "question_2", "Question_3", "a", "B", "n", "question_0_custom", "question_0", "x10y", "x9z", "a-b", "a_b", "ab", "a b", "_a", "1", "01", "é", "e", "f", "item02", "item2", "item1", "Ä", "z", "file1.txt", "file01.txt", "File1.txt"}
	want := []string{"_a", "1", "01", "a", "Ä", "a b", "a_b", "a-b", "ab", "B", "e", "é", "f", "file1.txt", "file01.txt", "File1.txt", "item1", "item2", "item02", "n", "question_0", "question_0_custom", "question_2", "Question_3", "question_10", "x9z", "x10y", "z"}
	rand.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	slices.SortFunc(keys, Compare)
	eq(t, strings.Join(keys, " "), strings.Join(want, " "))
}

// client is what a viewer keeps, applying each delta as SubscribeLogResponse says.
type client struct {
	items  []*inabav1.ThreadLogItem
	blocks []*inabav1.ThreadLogBlock
}

func (c *client) apply(d *inabav1.ThreadLogDelta) {
	c.items = slices.Grow(c.items[:min(len(c.items), int(d.ItemCount))], int(d.ItemCount))[:d.ItemCount]
	for _, e := range d.Items {
		c.items[e.Index] = e.Item
	}
	c.blocks = slices.Grow(c.blocks[:min(len(c.blocks), int(d.BlockCount))], int(d.BlockCount))[:d.BlockCount]
	for _, b := range d.Blocks {
		c.blocks[b.Index] = b.Block
	}
}

// long is a made-up long thread: turns of thinking, tools with updates, streamed answers, plans
// put up and taken down, forms, rewinds.
func long(n int, r *rand.Rand) []*inabav1.Event {
	var out []*inabav1.Event
	var users []uint64
	add := func(p any) { out = append(out, ev(uint64(len(out)+1), p)) }
	for len(out) < n {
		add(user("ask"))
		users = append(users, uint64(len(out)))
		add(started)
		for range r.IntN(8) + 1 {
			switch r.IntN(9) {
			case 0, 1:
				for range r.IntN(5) + 1 {
					add(thought("think "))
				}
			case 2, 3:
				id := string(rune('a'+r.IntN(26))) + string(rune('a'+len(out)%26))
				add(&inabav1.ToolCall{Id: id, Title: "Bash", Input: "ls"})
				add(&inabav1.ToolCall{Id: id, Status: "completed", Output: "out"})
			case 4:
				add(&inabav1.Plan{Id: "p", Entries: []*inabav1.Plan_Entry{{Content: "x", Status: "pending"}}})
				if r.IntN(2) == 0 {
					add(&inabav1.Plan{Id: "p", Removed: true})
				}
			case 5:
				id := "f" + string(rune('a'+len(out)%26))
				add(&inabav1.ToolCall{Id: id, Title: "Ask"})
				add(&inabav1.FormRequest{RequestId: id, ToolCallId: id, Message: "?"})
				add(&inabav1.PermissionResolved{RequestId: id, OptionId: "accept"})
			case 6:
				if len(users) > 1 && r.IntN(4) == 0 {
					add(&inabav1.Rewound{ToSeq: users[r.IntN(len(users))]})
				}
			default:
				for range r.IntN(20) + 1 {
					add(delta("word "))
				}
			}
		}
		add(ended("end_turn", ""))
		if r.IntN(5) == 0 {
			add(delta("after"))
		}
	}
	return out
}

// Applying every delta, over the batches a stream may cut it in, gives the log and its blocks.
func TestDeltasRebuildTheLog(t *testing.T) {
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 1))
		evs := long(600, r)
		start := 0
		if seed%3 == 0 {
			start = r.IntN(len(evs) / 2) // a log read in from partway
		}
		l, c := New(), &client{}
		for i := start; i < len(evs); {
			n := min(len(evs)-i, r.IntN(12)+1)
			// A resumed stream sends some again.
			from := max(start, i-r.IntN(3))
			c.apply(l.Apply(evs[from : i+n]))
			i += n
			same(t, c.items, l.Items())
			want := Blocks(l.Items())
			if len(c.blocks) != len(want) {
				t.Fatalf("seed %d: %d blocks, want %d", seed, len(c.blocks), len(want))
			}
			for j := range want {
				if !proto.Equal(c.blocks[j], want[j]) {
					t.Fatalf("seed %d: block %d = %v, want %v", seed, j, c.blocks[j], want[j])
				}
			}
		}
		// The same as folding it all at once.
		same(t, c.items, fold(evs[start:]).Items())
	}
}

// Text streaming into an answer changes that one item, not the log.
func TestAStreamingAnswerSendsOneItem(t *testing.T) {
	l := New()
	first := l.Apply(long(400, rand.New(rand.NewPCG(1, 2))))
	eq(t, len(first.Items), int(first.ItemCount))
	eq(t, len(first.Blocks), int(first.BlockCount))
	seq := first.LastSeq
	l.Apply([]*inabav1.Event{ev(seq+1, user("more")), ev(seq+2, started), ev(seq+3, delta("a"))})
	for i := range uint64(5) {
		d := l.Apply([]*inabav1.Event{ev(seq+4+i, delta("b"))})
		eq(t, len(d.Items), 1)
		eq(t, len(d.Blocks), 0)
		eq(t, int(d.Items[0].Index), int(d.ItemCount)-1)
	}
	// Nothing new: nothing to send.
	before := l.Apply(nil)
	eq(t, Changed(l.Apply(nil), before), false)
	eq(t, Changed(l.Apply([]*inabav1.Event{ev(seq+20, delta("c"))}), before), true)
}

func BenchmarkFold2000(b *testing.B) {
	evs := long(2000, rand.New(rand.NewPCG(7, 7)))
	b.ReportAllocs()
	for b.Loop() {
		New().Apply(evs)
	}
}

// A word streaming into an answer at the end of a 2000-event log.
func BenchmarkStreamingDelta(b *testing.B) {
	evs := long(2000, rand.New(rand.NewPCG(7, 7)))
	l := New()
	l.Apply(evs)
	seq := uint64(len(evs))
	asked := seq + 1
	l.Apply([]*inabav1.Event{ev(seq+1, user("more")), ev(seq+2, started), ev(seq+3, delta("a"))})
	seq += 3
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		// An answer of 200 words, then it is taken back and asked again, so the log stays its size.
		if i%200 == 199 {
			l.Apply([]*inabav1.Event{ev(seq+1, ended("", "")), ev(seq+2, &inabav1.Rewound{ToSeq: asked}), ev(seq+3, user("more")), ev(seq+4, started)})
			asked = seq + 3
			seq += 4
		}
		seq++
		l.Apply([]*inabav1.Event{ev(seq, delta("word "))})
	}
}

// Token counts logged raw, before inaba read them, show no row; another update it does not know still does.
func TestTokenUsageShowsNoRow(t *testing.T) {
	raw := func(kind string) *inabav1.RawEvent {
		v, err := structpb.NewValue(map[string]any{"sessionId": "s", "update": map[string]any{"sessionUpdate": kind}})
		if err != nil {
			t.Fatal(err)
		}
		return &inabav1.RawEvent{Method: "session/update", Params: v}
	}
	if items := fold([]*inabav1.Event{ev(1, raw("token_usage")), ev(2, raw("other"))}).Items(); len(items) != 1 || !strings.Contains(items[0].GetRaw().GetJson(), "other") {
		t.Fatalf("%v", items)
	}
}
