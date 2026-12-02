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
)

// ChannelEvents are the events a notification channel can be sent, in the order they are offered.
// A channel that names none is sent them all, and any added later.
var ChannelEvents = []string{EventTurnEnded, EventTurnFailed, EventInputNeeded, EventAgentNotified}
