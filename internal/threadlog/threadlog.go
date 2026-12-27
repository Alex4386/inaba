// Package threadlog folds a thread's events into the conversation every client shows, once, on the
// host: the items (messages, tool calls, questions, notes), laid out in blocks, and sent to each
// viewer as what changed since the last it was sent. Ported case for case from yoke's
// InabaKit ThreadLog.swift, whose behaviour wins where the clients' copies differed.
package threadlog

import (
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

type item = inabav1.ThreadLogItem

// Log is a thread's log being folded, and what of it was last sent. Items are never changed in
// place: a change stores a new one, so an unchanged item is the same pointer as the one sent.
// Not safe for concurrent use: each viewer has its own.
type Log struct {
	items       []*item
	firstSeq    uint64
	lastSeq     uint64
	partial     bool
	suggestions []string // nil: none
	// Where each tool call, or the form standing in for it, is, and where the last turn is, so a
	// long thread folds without scans.
	tools map[string]int
	turn  int
	// asked is whether a message of the person's came since the last turn started: a turn started without
	// one is the agent's own.
	asked bool

	sent       []*item
	sentBlocks []*inabav1.ThreadLogBlock
}

func New() *Log { return &Log{tools: map[string]int{}, turn: -1} }

// Items is the log as it stands.
func (l *Log) Items() []*inabav1.ThreadLogItem { return l.items }

// Apply folds events that arrived together and answers what changed since the last delta; the
// first is the whole log. Events at or before the last folded are skipped, as a resumed stream
// sends some again.
func (l *Log) Apply(events []*inabav1.Event) *inabav1.ThreadLogDelta {
	for _, e := range events {
		l.fold(e)
	}
	return l.delta()
}

func (l *Log) locate() {
	clear(l.tools)
	l.turn = -1
	for i, it := range l.items {
		switch k := it.Kind.(type) {
		case *inabav1.ThreadLogItem_Tool_:
			l.tools[k.Tool.Id] = i
		case *inabav1.ThreadLogItem_Form_:
			if k.Form.ToolId != nil {
				l.tools[*k.Form.ToolId] = i
			}
		case *inabav1.ThreadLogItem_Turn_:
			l.turn = i
		}
	}
}

func (l *Log) add(it *item) int {
	l.items = append(l.items, it)
	return len(l.items) - 1
}

// continueTurn gives work the agent does after its turn ended a turn of its own, so it does not
// fold the ended turn's answer away among its steps.
// shortcut: the own turn shows as done while the agent still works, as nothing says when it stops; ACP v2
// agents say so, with a turn of their own (TurnStarted with no message before it).
func (l *Log) continueTurn(at *timestamppb.Timestamp, seq uint64) {
	if l.turn < 0 {
		return
	}
	t := l.items[l.turn].GetTurn()
	if t == nil || t.EndedAt == nil {
		return
	}
	if t.Own {
		n := proto.Clone(t).(*inabav1.ThreadLogItem_Turn)
		n.EndedAt = at
		l.items[l.turn] = turnItem(n)
		return
	}
	l.turn = l.add(turnItem(&inabav1.ThreadLogItem_Turn{Seq: seq, StartedAt: at, EndedAt: at, Own: true}))
}

func (l *Log) fold(e *inabav1.Event) {
	if e.Seq <= l.lastSeq {
		return
	}
	if l.lastSeq == 0 {
		l.partial = e.Seq > 1
		l.firstSeq = e.Seq
		// What came before a partial log is not known; its first turn is taken as the person's.
		l.asked = l.partial
	}
	l.lastSeq = e.Seq
	at := e.Time
	partial := l.partial
	switch p := e.Payload.(type) {
	case *inabav1.Event_UserMessage:
		m := p.UserMessage
		l.suggestions = nil
		l.asked = true
		switch {
		case m.Resume:
			l.add(&item{Kind: &inabav1.ThreadLogItem_Restarted_{Restarted: &inabav1.ThreadLogItem_Restarted{At: at}}})
		case m.StopTask != "":
			l.add(&item{Kind: &inabav1.ThreadLogItem_Note_{Note: &inabav1.ThreadLogItem_Note{Kind: inabav1.ThreadLogItem_Note_KIND_STOP_ASKED, To: m.StopTask}}})
		default:
			l.add(&item{Kind: &inabav1.ThreadLogItem_User_{User: &inabav1.ThreadLogItem_User{Text: m.Text, At: at, Seq: e.Seq, Attachments: m.Attachments, From: m.From}}})
		}
	case *inabav1.Event_Rewound:
		r := p.Rewound
		// Everything from the message rewound to onward is no longer part of the conversation.
		if i := slices.IndexFunc(l.items, func(it *item) bool { u := it.GetUser(); return u != nil && u.Seq == r.ToSeq }); i >= 0 {
			l.items = l.items[:i]
		} else if partial {
			// A message not read in yet is above all that is, so none of it stands.
			l.items = l.items[:0]
		}
		// One note for rewinds in a row, and none when no conversation is left above it.
		for n := len(l.items); n > 0 && isRewoundNote(l.items[n-1]); n = len(l.items) {
			l.items = l.items[:n-1]
		}
		if slices.ContainsFunc(l.items, func(it *item) bool { return it.GetUser() != nil }) {
			kind := inabav1.ThreadLogItem_Note_KIND_REWOUND
			if r.Elsewhere {
				kind = inabav1.ThreadLogItem_Note_KIND_REWOUND_ELSEWHERE
			}
			l.add(note(&inabav1.ThreadLogItem_Note{Kind: kind}))
		}
		l.suggestions = nil
		l.locate()
	case *inabav1.Event_ProviderChanged:
		l.add(note(&inabav1.ThreadLogItem_Note{Kind: inabav1.ThreadLogItem_Note_KIND_PROVIDER_CHANGED, From: p.ProviderChanged.From, To: p.ProviderChanged.Provider}))
	case *inabav1.Event_TextDelta:
		l.continueTurn(at, e.Seq)
		d := p.TextDelta
		thought := d.Kind == inabav1.TextDelta_KIND_THOUGHT
		// Consecutive chunks of the same kind are one message.
		n := len(l.items)
		var last *item
		if n > 0 {
			last = l.items[n-1]
		}
		switch {
		case thought && last.GetThought() != nil:
			t := last.GetThought()
			l.items[n-1] = &item{Kind: &inabav1.ThreadLogItem_Thought{Thought: &inabav1.ThreadLogItem_Text{Text: t.Text + d.Text, At: t.At}}}
		case !thought && last.GetAssistant() != nil:
			t := last.GetAssistant()
			l.items[n-1] = &item{Kind: &inabav1.ThreadLogItem_Assistant{Assistant: &inabav1.ThreadLogItem_Text{Text: t.Text + d.Text, At: t.At, Seq: t.Seq}}}
		case thought:
			l.add(&item{Kind: &inabav1.ThreadLogItem_Thought{Thought: &inabav1.ThreadLogItem_Text{Text: d.Text, At: at}}})
		default:
			l.add(&item{Kind: &inabav1.ThreadLogItem_Assistant{Assistant: &inabav1.ThreadLogItem_Text{Text: d.Text, At: at, Seq: e.Seq}}})
		}
	case *inabav1.Event_ToolCall:
		c := p.ToolCall
		index, found := l.tools[c.Id]
		var old *inabav1.ThreadLogItem_Tool
		if found {
			// A tool that asks through a form, such as AskUserQuestion, shows as the form alone.
			if l.items[index].GetForm() != nil {
				break
			}
			old = l.items[index].GetTool()
		}
		// A late update to a tool whose call is above where the log begins: it shows once that is read in.
		if partial && c.Title == "" && old == nil {
			break
		}
		// Late updates to a tool from an ended turn stay with it; only a new tool continues.
		if old == nil {
			l.continueTurn(at, e.Seq)
			old = &inabav1.ThreadLogItem_Tool{At: at}
		}
		// Updates carry only what changed.
		next := &inabav1.ThreadLogItem_Tool{
			Id: c.Id, Title: or(c.Title, old.Title), Kind: or(c.Kind, old.Kind), Status: or(c.Status, old.Status),
			Input: or(c.Input, old.Input), Output: or(c.Output, old.Output),
			Agents: old.Agents, Images: old.Images, ImagesSeq: old.ImagesSeq, At: old.At,
		}
		if next.EndedAt = old.EndedAt; next.EndedAt == nil && (next.Status == "completed" || next.Status == "failed") {
			next.EndedAt = at
		}
		if len(c.Agents) > 0 {
			next.Agents = c.Agents
		}
		if len(c.Images) > 0 {
			next.Images, next.ImagesSeq = c.Images, e.Seq
		}
		if found && l.items[index].GetTool() != nil {
			l.items[index] = &item{Kind: &inabav1.ThreadLogItem_Tool_{Tool: next}}
		} else {
			l.tools[c.Id] = l.add(&item{Kind: &inabav1.ThreadLogItem_Tool_{Tool: next}})
		}
	case *inabav1.Event_PermissionRequest:
		r := p.PermissionRequest
		l.add(&item{Kind: &inabav1.ThreadLogItem_Permission_{Permission: &inabav1.ThreadLogItem_Permission{RequestId: r.RequestId, Title: r.Title, Options: r.Options, Reach: r.Reach}}})
	case *inabav1.Event_FormRequest:
		r := p.FormRequest
		f := &inabav1.ThreadLogItem_Form{RequestId: r.RequestId, Message: r.Message, Schema: r.Schema, Fields: Fields(r.Schema)}
		if r.Url != "" {
			u := WebURL(r.Url)
			f.Url = &u
		}
		if r.ToolCallId != "" {
			f.ToolId = &r.ToolCallId
		}
		form := &item{Kind: &inabav1.ThreadLogItem_Form_{Form: f}}
		// In place of the tool that asks, so the question is shown once, where it was asked.
		if i, ok := l.tools[r.ToolCallId]; ok && r.ToolCallId != "" && l.items[i].GetTool() != nil {
			l.items[i] = form
		} else {
			i := l.add(form)
			if r.ToolCallId != "" {
				l.tools[r.ToolCallId] = i
			}
		}
	case *inabav1.Event_PermissionResolved:
		r := p.PermissionResolved
		answer := or(r.OptionId, "cancelled")
		i := slices.IndexFunc(l.items, func(it *item) bool {
			return it.GetPermission().GetRequestId() == r.RequestId && it.GetPermission() != nil ||
				it.GetForm().GetRequestId() == r.RequestId && it.GetForm() != nil
		})
		if i < 0 {
			break
		}
		if pm := l.items[i].GetPermission(); pm != nil {
			n := proto.Clone(pm).(*inabav1.ThreadLogItem_Permission)
			n.Answer = &answer
			l.items[i] = &item{Kind: &inabav1.ThreadLogItem_Permission_{Permission: n}}
		} else {
			n := proto.Clone(l.items[i].GetForm()).(*inabav1.ThreadLogItem_Form)
			n.Answer, n.Content = &answer, r.Content
			n.Pairs = Pairs(n.Message, n.Fields, n.Content)
			l.items[i] = &item{Kind: &inabav1.ThreadLogItem_Form_{Form: n}}
		}
	case *inabav1.Event_TurnStarted:
		// The agent's own, as an ACP v2 agent starts to report background work that ended, runs until it ends.
		l.turn = l.add(turnItem(&inabav1.ThreadLogItem_Turn{Seq: e.Seq, StartedAt: at, Own: !l.asked}))
		l.asked = false
	case *inabav1.Event_TurnEnded:
		if l.turn >= 0 {
			if t := l.items[l.turn].GetTurn(); t != nil {
				n := proto.Clone(t).(*inabav1.ThreadLogItem_Turn)
				n.EndedAt = at
				l.items[l.turn] = turnItem(n)
				// A compaction the agent never said the end of, as when it died, is over with the turn.
				for j := l.turn + 1; j < len(l.items); j++ {
					if c := l.items[j].GetCompaction(); c != nil && c.Status == "in_progress" {
						n := proto.Clone(c).(*inabav1.Compaction)
						n.Status = "cancelled"
						l.items[j] = &item{Kind: &inabav1.ThreadLogItem_Compaction{Compaction: n}}
					}
				}
			}
		}
		t := p.TurnEnded
		if t.Error != "" {
			l.add(&item{Kind: &inabav1.ThreadLogItem_Error{Error: &inabav1.ThreadLogItem_Text{Text: t.Error, At: at}}})
		} else if t.StopReason != "" && t.StopReason != "end_turn" && t.StopReason != "host_restarted" {
			// Cut short by the host's restart and going on: the next turn says so.
			l.add(note(&inabav1.ThreadLogItem_Note{Kind: inabav1.ThreadLogItem_Note_KIND_TURN_ENDED, Reason: t.StopReason}))
		}
	case *inabav1.Event_Plan:
		// A plan is sent whole each time it changes; the turn shows each of its plans once, as it stands.
		pl := p.Plan
		asked := lastIndex(l.items, func(it *item) bool { return it.GetUser() != nil })
		i := lastIndex(l.items, func(it *item) bool { x := it.GetPlan(); return x != nil && x.Id == pl.Id })
		plan := &inabav1.ThreadLogItem_PlanItem{Id: pl.Id, Entries: pl.Entries}
		if pl.Markdown != "" {
			plan.Markdown = &pl.Markdown
		}
		switch {
		case pl.Removed:
			if i > asked {
				l.items = slices.Delete(l.items, i, i+1)
				l.locate()
			}
		case i > asked:
			l.items[i] = &item{Kind: &inabav1.ThreadLogItem_Plan{Plan: plan}}
		default:
			l.add(&item{Kind: &inabav1.ThreadLogItem_Plan{Plan: plan}})
		}
	case *inabav1.Event_Notice:
		n := p.Notice
		l.add(&item{Kind: &inabav1.ThreadLogItem_Notice{Notice: &inabav1.Notice{Severity: n.Severity, Title: n.Title, Description: n.Description, SentTo: n.SentTo}}})
	case *inabav1.Event_Compaction:
		// Its end takes the place of its start.
		c := p.Compaction
		next := &item{Kind: &inabav1.ThreadLogItem_Compaction{Compaction: &inabav1.Compaction{Id: c.Id, Status: c.Status, Summary: c.Summary, Error: c.Error}}}
		if i := lastIndex(l.items, func(it *item) bool { x := it.GetCompaction(); return x != nil && x.Id == c.Id }); i >= 0 {
			l.items[i] = next
		} else {
			l.add(next)
		}
	case *inabav1.Event_PromptSuggestions:
		l.suggestions = nil
		if s := p.PromptSuggestions.Suggestions; len(s) > 0 {
			l.suggestions = s
		}
	case *inabav1.Event_TurnChanges:
		c := p.TurnChanges
		l.add(&item{Kind: &inabav1.ThreadLogItem_Changes{Changes: &inabav1.TurnChanges{Before: c.Before, After: c.After, Files: c.Files, Additions: c.Additions, Deletions: c.Deletions}}})
	case *inabav1.Event_ModeChanged:
		kind := inabav1.ThreadLogItem_Note_KIND_FROM_TERMINAL
		if p.ModeChanged.Mode == inabav1.ThreadMode_THREAD_MODE_TERMINAL {
			kind = inabav1.ThreadLogItem_Note_KIND_TO_TERMINAL
		}
		l.add(note(&inabav1.ThreadLogItem_Note{Kind: kind}))
	case *inabav1.Event_Raw:
		// Token counts are nothing to read; logs from before inaba knew them have one for each model call.
		if p.Raw.Params.GetStructValue().GetFields()["update"].GetStructValue().GetFields()["sessionUpdate"].GetStringValue() == "token_usage" {
			break
		}
		json := ""
		if p.Raw.Params != nil {
			json = Pretty(p.Raw.Params)
		}
		l.add(&item{Kind: &inabav1.ThreadLogItem_Raw_{Raw: &inabav1.ThreadLogItem_Raw{Method: p.Raw.Method, Json: json}}})
	}
}

func note(n *inabav1.ThreadLogItem_Note) *item {
	return &item{Kind: &inabav1.ThreadLogItem_Note_{Note: n}}
}

func turnItem(t *inabav1.ThreadLogItem_Turn) *item {
	return &item{Kind: &inabav1.ThreadLogItem_Turn_{Turn: t}}
}

func isRewoundNote(it *item) bool {
	k := it.GetNote().GetKind()
	return it.GetNote() != nil && (k == inabav1.ThreadLogItem_Note_KIND_REWOUND || k == inabav1.ThreadLogItem_Note_KIND_REWOUND_ELSEWHERE)
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func lastIndex(items []*item, f func(*item) bool) int {
	for i := len(items) - 1; i >= 0; i-- {
		if f(items[i]) {
			return i
		}
	}
	return -1
}

// SideForkSeq is where a side chat (/side) forks: the message that began the last turn to end, so a
// side chat works while the agent is still on the current one; 0 until a turn has ended.
func SideForkSeq(items []*inabav1.ThreadLogItem) uint64 {
	var seq, asked uint64
	for _, it := range items {
		if u := it.GetUser(); u != nil {
			asked = u.Seq
		} else if t := it.GetTurn(); t != nil && t.EndedAt != nil {
			seq = asked
		}
	}
	return seq
}

// delta is what changed since the last delta, and marks it sent: an index whose item or block is
// another now, by pointer first and then by value, and the counts.
func (l *Log) delta() *inabav1.ThreadLogDelta {
	d := &inabav1.ThreadLogDelta{
		ItemCount: uint32(len(l.items)), LastSeq: l.lastSeq, FirstSeq: l.firstSeq, Partial: l.partial,
		SideForkSeq: SideForkSeq(l.items),
	}
	if l.suggestions != nil {
		d.Suggestions = &inabav1.ThreadLogSuggestions{Texts: l.suggestions}
	}
	for i, it := range l.items {
		if i < len(l.sent) && (l.sent[i] == it || proto.Equal(l.sent[i], it)) {
			continue
		}
		d.Items = append(d.Items, &inabav1.ThreadLogEntry{Index: uint32(i), Item: it})
	}
	blocks := Blocks(l.items)
	d.BlockCount = uint32(len(blocks))
	for i, b := range blocks {
		if i < len(l.sentBlocks) && sameBlock(l.sentBlocks[i], b) {
			continue
		}
		d.Blocks = append(d.Blocks, &inabav1.ThreadLogBlockAt{Index: uint32(i), Block: b})
	}
	l.sent = slices.Clone(l.items)
	l.sentBlocks = blocks
	return d
}

// sameBlock is proto.Equal for blocks, without its reflection: a long log has thousands to compare
// each time a word comes in.
func sameBlock(a, b *inabav1.ThreadLogBlock) bool {
	if a.Key != b.Key {
		return false
	}
	if aw, bw := a.GetWork(), b.GetWork(); aw != nil || bw != nil {
		return aw != nil && bw != nil && aw.Turn == bw.Turn && slices.Equal(aw.Items, bw.Items)
	}
	return a.GetItem() == b.GetItem()
}

// Changed says whether a delta changes anything for one who applied the one before it.
func Changed(d, before *inabav1.ThreadLogDelta) bool {
	if len(d.Items) > 0 || len(d.Blocks) > 0 || before == nil {
		return true
	}
	return d.ItemCount != before.ItemCount || d.BlockCount != before.BlockCount || d.LastSeq != before.LastSeq ||
		d.Partial != before.Partial || d.SideForkSeq != before.SideForkSeq || d.FirstSeq != before.FirstSeq ||
		!proto.Equal(d.Suggestions, before.Suggestions)
}
