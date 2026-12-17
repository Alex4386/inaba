// Package proc starts a program as the head of a group of its own, so that whatever it
// starts in turn, such as the agent behind npx, can be ended with it; and it reads what programs
// and files outside the host write as text (Text).
package proc
