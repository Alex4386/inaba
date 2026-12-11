package acp

import (
	"slices"
	"strings"

	sdk "github.com/coder/acp-go-sdk"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/pkg/provider"
)

// turn is one of the person's messages in a replayed session, with what followed it until the next: where
// it starts in the replay, what was said, and the agent's ids for it, its answers and their tool calls.
type turn struct {
	start int
	text  string
	ids   []string
}

// turns splits a replay at the person's messages: one starts at their text after anything else, or where
// the agent's id for it changes.
func turns(replay []sdk.SessionUpdate) []turn {
	var out []turn
	said, saidID := false, ""
	for i, u := range replay {
		if c := u.UserMessageChunk; c != nil {
			id := messageID(c.MessageId)
			if !said || (id != "" && saidID != "" && id != saidID) {
				out = append(out, turn{start: i})
			}
			said, saidID = true, id
			t := &out[len(out)-1]
			if c.Content.Text != nil {
				t.text += c.Content.Text.Text
			}
			t.ids = addID(t.ids, id)
			continue
		}
		said = false
		if len(out) == 0 {
			continue
		}
		t := &out[len(out)-1]
		switch {
		case u.AgentMessageChunk != nil:
			t.ids = addID(t.ids, messageID(u.AgentMessageChunk.MessageId))
		case u.AgentThoughtChunk != nil:
			t.ids = addID(t.ids, messageID(u.AgentThoughtChunk.MessageId))
		case u.ToolCall != nil:
			t.ids = addID(t.ids, string(u.ToolCall.ToolCallId))
		case u.ToolCallUpdate != nil:
			// v2 starts a tool call with an update.
			t.ids = addID(t.ids, string(u.ToolCallUpdate.ToolCallId))
		}
	}
	return out
}

// same reports whether a replayed turn is the one the thread holds: an id of the agent's both know, or
// else the same words.
// shortcut: words alone take a message sent again after a rewind elsewhere, unchanged, for the one taken
// back, keeping its old answer; tell them apart by the person's message id once agents give it live.
func same(held provider.HeldTurn, t turn) bool {
	if slices.ContainsFunc(t.ids, func(id string) bool { return slices.Contains(held.IDs, id) }) {
		return true
	}
	return strings.TrimSpace(held.Text) == strings.TrimSpace(t.text)
}

// bringIn goes through a session's replay, past the turns the thread holds. Where the session parts from
// them, as when it was taken back elsewhere, cfg.Rewind is told before the rest comes in.
func (s *session) bringIn(cfg provider.Config, replay []sdk.SessionUpdate) {
	ts := turns(replay)
	// An agent that replays none of the person's messages cannot be told apart from an emptied session:
	// what the thread has stays.
	if len(ts) == 0 && len(cfg.Held) > 0 {
		return
	}
	k := 0
	for k < len(cfg.Held) && k < len(ts) && same(cfg.Held[k], ts[k]) {
		k++
	}
	if k < len(cfg.Held) && cfg.Rewind != nil {
		cfg.Rewind(k)
	}
	from := len(replay)
	if k < len(ts) {
		from = ts[k].start
	}
	var said strings.Builder
	saidID := ""
	flush := func() {
		if strings.TrimSpace(said.String()) != "" {
			s.emit(&inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: said.String(), MessageId: saidID}}})
		}
		said.Reset()
		saidID = ""
	}
	for i, u := range replay {
		// What the thread has already; what the session offers and how full it is are news all the same.
		if i < from {
			if describesSession(u) {
				s.onUpdate(u)
			}
			continue
		}
		if c := u.UserMessageChunk; c != nil {
			if id := messageID(c.MessageId); id != saidID {
				if saidID != "" {
					flush()
				}
				saidID = id
			}
			if c.Content.Text != nil {
				said.WriteString(c.Content.Text.Text)
			}
			continue
		}
		// A message of the person's ends where the answer to it begins.
		flush()
		s.onUpdate(u)
	}
	flush()
}

func messageID(id *sdk.MessageId) string {
	if id == nil {
		return ""
	}
	return string(*id)
}

func addID(ids []string, id string) []string {
	if id == "" || slices.Contains(ids, id) {
		return ids
	}
	return append(ids, id)
}
