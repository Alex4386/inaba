package rules

import "time"

// MaxReachHops is how many agents in a row a message may pass through by the agent tools' reach to other
// threads: one sent on a person's message is 1, and each agent relaying it on adds one. Past it the
// server refuses, so two agents cannot keep each other going.
const MaxReachHops = 3

// ReachReadEvery is how often a thread's agent may read a thread elsewhere: the server refuses faster
// reads, and the agent tools wait this long between looks.
const ReachReadEvery = 2 * time.Second
