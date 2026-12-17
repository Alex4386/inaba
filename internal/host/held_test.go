package host

import (
	"slices"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A message logged for an agent that could not be started never reached its session, so catching
// up from the CLI skips one message fewer: the CLI's own messages are not taken for it.
func TestHeldTurnsLeaveOutWhatNeverReachedTheAgent(t *testing.T) {
	user := func(text string) *inabav1.Event {
		return &inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: text}}}
	}
	started := &inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}}
	ended := func(err string) *inabav1.Event {
		return &inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{Error: err}}}
	}
	answer := &inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "ok"}}}
	events := []*inabav1.Event{
		user("first"), started, answer, ended(""),
		// Reached the agent and failed there: its session has it.
		user("second"), started, ended("rate limited"),
		// The agent never started: its session does not.
		user(resumePrompt), started, ended("could not start claude: acp: start npx: exec: \"npx\": executable file not found in $PATH"),
	}
	if got, _ := heldTurns(events); len(got) != 2 {
		t.Fatalf("held %v, want 2", got)
	}
}

// A fork's agent session starts fresh, holding none of the turns copied in from the original.
func TestHeldTurnsLeaveOutAForksCopiedTurns(t *testing.T) {
	user := &inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "hi"}}}
	started := &inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}}
	copied := &inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{Copied: true}}}
	ended := &inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}}
	events := []*inabav1.Event{user, started, copied, user, started, copied, user, started, ended}
	if got, _ := heldTurns(events); len(got) != 1 {
		t.Fatalf("held %v, want 1", got)
	}
}

// A turn holds the agent's ids for its answers and tool calls; a rewind elsewhere takes back only the turns it
// did, where one here starts the session anew.
func TestHeldTurnsFollowRewinds(t *testing.T) {
	user := func(seq uint64, text string) *inabav1.Event {
		return &inabav1.Event{Seq: seq, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: text}}}
	}
	answer := func(seq uint64, id string) *inabav1.Event {
		return &inabav1.Event{Seq: seq, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "ok", MessageId: id}}}
	}
	tool := &inabav1.Event{Seq: 3, Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "t1"}}}
	rewound := func(seq, to uint64, elsewhere bool) *inabav1.Event {
		return &inabav1.Event{Seq: seq, Payload: &inabav1.Event_Rewound{Rewound: &inabav1.Rewound{ToSeq: to, Elsewhere: elsewhere}}}
	}
	events := []*inabav1.Event{user(1, "one"), answer(2, "a1"), tool, answer(4, ""), user(5, "two"), answer(6, "a2"), rewound(7, 5, true), user(8, "three")}
	held, seqs := heldTurns(events)
	if len(held) != 2 || held[0].Text != "one" || !slices.Equal(held[0].IDs, []string{"a1", "t1"}) || held[1].Text != "three" || !slices.Equal(seqs, []uint64{1, 8}) {
		t.Fatalf("held %+v at %v", held, seqs)
	}
	if held, _ := heldTurns(append(events, rewound(9, 8, false), user(10, "four"))); len(held) != 1 || held[0].Text != "four" {
		t.Fatalf("after a rewind here: %+v", held)
	}
}

// A session forked off the agent's own after a rewind has the turns kept, and those since, under ids of its own.
func TestHeldTurnsOfAForkedSession(t *testing.T) {
	user := func(seq uint64, text string) *inabav1.Event {
		return &inabav1.Event{Seq: seq, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: text}}}
	}
	answer := &inabav1.Event{Seq: 2, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "ok", MessageId: "a1"}}}
	copied := &inabav1.Event{Seq: 3, Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{Copied: true}}}
	rewound := &inabav1.Event{Seq: 6, Payload: &inabav1.Event_Rewound{Rewound: &inabav1.Rewound{ToSeq: 5}}}
	forked := &inabav1.Event{Seq: 7, Payload: &inabav1.Event_Forked{Forked: &inabav1.SessionCursor{SessionId: "s"}}}
	events := []*inabav1.Event{user(1, "one"), answer, copied, user(4, "two"), user(5, "three"), rewound, forked, user(8, "four")}
	held, seqs := heldTurns(events)
	if len(held) != 3 || held[0].Text != "one" || !slices.Equal(held[0].IDs, []string{"a1"}) || held[2].Text != "four" || !slices.Equal(seqs, []uint64{1, 4, 8}) {
		t.Fatalf("held %+v at %v", held, seqs)
	}
	// Without the fork, the rewind began the session anew.
	if held, _ := heldTurns(slices.Delete(slices.Clone(events), 6, 7)); len(held) != 1 || held[0].Text != "four" {
		t.Fatalf("with no fork: %+v", held)
	}
}
