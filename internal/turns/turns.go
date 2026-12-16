// Package turns folds a thread's events into its turns as MCP tools report them: the agent
// tools a thread's agent has (internal/modules/agenttools) and inaba-server's /mcp alike.
package turns

import (
	"math"
	"strings"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Turn is one turn of a thread: what it was asked, and what it said and asked back.
type Turn struct {
	Asked    string `json:"asked"`
	Answer   string `json:"answer,omitempty"`
	Question string `json:"question,omitempty" jsonschema:"a question it asked that is still open"`
	Error    string `json:"error,omitempty"`
}

// Recent asks for a thread's newest events, back to where a turn began, which its latest turns are in: a
// ListEvents without it reads from the start, so a long thread's latest turns were not among them.
func Recent(threadID string) *inabav1.ListEventsRequest {
	return &inabav1.ListEventsRequest{ThreadId: threadID, BeforeSeq: math.MaxUint64}
}

// Of folds a thread's events into its latest n turns.
// shortcut: turns taken back by a rewind still show; filter on Rewound events if agents trip on them.
func Of(events []*inabav1.Event, n int) []Turn {
	var out []Turn
	open := map[string]bool{}
	for _, e := range events {
		switch p := e.Payload.(type) {
		case *inabav1.Event_UserMessage:
			out = append(out, Turn{Asked: p.UserMessage.Text})
		case *inabav1.Event_TextDelta:
			if len(out) > 0 && p.TextDelta.Kind != inabav1.TextDelta_KIND_THOUGHT {
				out[len(out)-1].Answer += p.TextDelta.Text
			}
		case *inabav1.Event_PermissionRequest:
			open[p.PermissionRequest.RequestId] = true
			if len(out) > 0 {
				out[len(out)-1].Question = p.PermissionRequest.Title
			}
		case *inabav1.Event_FormRequest:
			open[p.FormRequest.RequestId] = true
			if len(out) > 0 {
				out[len(out)-1].Question = p.FormRequest.Message
			}
		case *inabav1.Event_PermissionResolved:
			delete(open, p.PermissionResolved.RequestId)
			if len(out) > 0 && len(open) == 0 {
				out[len(out)-1].Question = ""
			}
		case *inabav1.Event_TurnEnded:
			if len(out) > 0 {
				out[len(out)-1].Error = p.TurnEnded.Error
			}
		}
	}
	return out[max(0, len(out)-n):]
}

// Status is a thread's status as the tools say it: idle, running or waiting.
func Status(s inabav1.ThreadStatus) string {
	return strings.ToLower(strings.TrimPrefix(s.String(), "THREAD_STATUS_"))
}
