package host

import (
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A message logged for an agent that could not be started never reached its session, so catching
// up from the CLI skips one message fewer: the CLI's own messages are not taken for it.
func TestHeldMessagesLeaveOutWhatNeverReachedTheAgent(t *testing.T) {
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
	if got := heldMessages(events); got != 2 {
		t.Fatalf("held %d, want 2", got)
	}
}
