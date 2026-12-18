package rules

// The events of an Alert, as a host sends them in Alert.event and channels store them.
// They are stored values too, so renaming one needs a migration.
const (
	EventTurnEnded   = "turn.ended"
	EventTurnFailed  = "turn.failed"
	EventInputNeeded = "input.needed"
	// EventAgentNotified is the agent telling its people something with inaba's notify_user tool.
	EventAgentNotified = "agent.notified"
	// EventThreadDeleted only tells the server to forget the thread's snoozes.
	EventThreadDeleted = "thread.deleted"
	// EventThreadState is a thread's phase or its background agents' counts changing, the alert's message
	// being the phase (Phase…) and its time when the phase began (the thread's phase and phase_since, which the
	// host decides), for the server's Live Activities; sent
	// only to a server that asks, and never to channels.
	EventThreadState = "thread.state"
)

// A thread's phase, as its people's clients show it (threadState on the web, ThreadState in the
// apps): its agent at work in a turn, waiting on a background task it started, asking its person,
// or left done or failed.
const (
	PhaseWorking  = "working"
	PhaseWaiting  = "waiting"
	PhaseNeedsYou = "needsYou"
	PhaseDone     = "done"
	PhaseFailed   = "failed"
)

// What a thread.state tells the host will do by itself (Alert.planned), with when (Alert.until): go on once the
// agent's usage limit resets (the thread's resume_at), or send its suggestion (continue_at).
const (
	PlannedResume   = "resume"
	PlannedContinue = "continue"
)

// ChannelEvents are the events a notification channel can be sent, in the order they are offered.
// A channel that names none is sent them all, and any added later.
var ChannelEvents = []string{EventTurnEnded, EventTurnFailed, EventInputNeeded, EventAgentNotified}

// Activity is what a thread.state tells the agent is doing, by the thread's phase: its activity while
// working, what it waits on first while waiting, as the threads list shows them.
func Activity(phase, activity string, waitingFor []string) string {
	switch phase {
	case PhaseWorking:
		return activity
	case PhaseWaiting:
		if len(waitingFor) > 0 {
			return waitingFor[0]
		}
	}
	return ""
}
