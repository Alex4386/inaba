// Package termshare shares a terminal with a thread's agent: who has it, the agent's tools
// to read it, type into it and wait on it, and the share's state on a terminal's attach
// stream. The terminal module (host terminals) and the shell module (a thread's shells) each
// use it for their own terminals.
package termshare

import (
	"context"
	"regexp"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/ptyterm"
)

// Share is whether one terminal is shared with a thread's agent, and who types into it.
type Share struct {
	mu sync.Mutex
	// state is never nil; its ThreadId is empty while not shared.
	state *inabav1.TerminalShare
	// changed is closed, and replaced, whenever state changes.
	changed chan struct{}
	// mark is the stream offset where the agent last typed, or a wait last matched: what a
	// wait for text looks from.
	mark int64
}

func New() *Share { return &Share{state: &inabav1.TerminalShare{}, changed: make(chan struct{})} }

// update changes the state and tells its watchers; the caller holds s.mu.
func (s *Share) update(change func(*inabav1.TerminalShare)) {
	change(s.state)
	close(s.changed)
	s.changed = make(chan struct{})
}

// State is the share now, and what is closed when it next changes.
func (s *Share) State() (*inabav1.TerminalShare, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.Clone(s.state).(*inabav1.TerminalShare), s.changed
}

// Thread is the thread it is shared with, or empty.
func (s *Share) Thread() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.ThreadId
}

// Set shares it with thread's agent, or gives it back to that agent when it is already
// thread's. fresh is set when the thread did not have it: its agent needs the tools.
func (s *Share) Set(thread, title, owner string) (fresh bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh = s.state.ThreadId != thread
	s.update(func(st *inabav1.TerminalShare) {
		if fresh {
			*st = inabav1.TerminalShare{ThreadId: thread, ThreadTitle: title, OwnerId: owner, Seq: st.Seq}
			// The new agent's first wait looks from now, not from where the last one was.
			s.mark = 0
		}
		st.Holder = inabav1.TerminalHolder_TERMINAL_HOLDER_UNSPECIFIED
	})
	return fresh
}

// Stop ends sharing.
func (s *Share) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.ThreadId != "" {
		s.update(func(st *inabav1.TerminalShare) { *st = inabav1.TerminalShare{Seq: st.Seq} })
	}
}

// StopFor ends sharing if it is shared with thread, as that thread goes.
func (s *Share) StopFor(thread string) {
	s.mu.Lock()
	mine := s.state.ThreadId == thread
	s.mu.Unlock()
	if mine {
		s.Stop()
	}
}

// Hold is the person taking it back, keeping it shared: the agent waits until it is given back.
func (s *Share) Hold() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.ThreadId != "" && s.state.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON {
		s.update(func(st *inabav1.TerminalShare) { st.Holder = inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON })
	}
}

// PersonTyped is the person's client writing data: while the agent has it, a person typing
// takes it back, so the two never type over each other's command line. Their terminal
// emulator's own answers to the program (see reply) are not typing and leave it be.
func (s *Share) PersonTyped(data []byte) {
	if reply.Match(data) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Holder == inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT {
		s.update(func(st *inabav1.TerminalShare) { st.Holder = inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON })
	}
}

// AgentDone lets go of it for thread's agent, if it has it: its turn ended.
func (s *Share) AgentDone(thread string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.ThreadId == thread && s.state.Holder == inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT {
		s.update(func(st *inabav1.TerminalShare) { st.Holder = inabav1.TerminalHolder_TERMINAL_HOLDER_UNSPECIFIED })
	}
}

// reply is a write that is only what a terminal emulator sends by itself: answers to a
// program's queries (device attributes, cursor position, status, mode and window reports,
// OSC colours, DCS such as XTVERSION) and focus in/out.
var reply = regexp.MustCompile(`^(?:\x1b\[[?>=]?[0-9;]*\$?[cRnyt]|\x1b\[[IO]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1bP[^\x1b]*\x1b\\)+$`)

// errNotShared is what an agent acting on a terminal no longer shared with it is told.
type errNotShared struct{}

func (errNotShared) Error() string {
	return "This terminal is no longer shared with you. The user can share it with this thread again."
}

// agentActs is thread's agent about to type: it takes the terminal, or waits while the person
// has it. It fails when ctx ends first or the share ends.
func (s *Share) agentActs(ctx context.Context, thread string) error {
	for {
		s.mu.Lock()
		if s.state.ThreadId != thread {
			s.mu.Unlock()
			return errNotShared{}
		}
		if s.state.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON {
			if s.state.Holder != inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT {
				s.update(func(st *inabav1.TerminalShare) { st.Holder = inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT })
			}
			s.mu.Unlock()
			return nil
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// acted says what the agent did, for the people watching.
func (s *Share) acted(action string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.update(func(st *inabav1.TerminalShare) { st.AgentAction, st.Seq = action, st.Seq+1 })
}

func (s *Share) setMark(off int64) {
	s.mu.Lock()
	s.mark = off
	s.mu.Unlock()
}

func (s *Share) getMark() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mark
}

// EndWith stops sharing once term's process exits.
func (s *Share) EndWith(term *ptyterm.Terminal) {
	go func() {
		for {
			// Taken before looking, so an exit in between is not missed.
			changed := term.Changed()
			if term.Exited() {
				s.Stop()
				return
			}
			<-changed
		}
	}()
}

// Attach streams term's output to a viewer with the share's changes, the share with the first
// output. watch is, for a viewer who may see it only while it is shared with a thread, the
// thread that let them: the stream is refused unless it is still shared with it, and ends
// once it no longer is. It is empty for the terminal's own users.
func Attach(ctx context.Context, term *ptyterm.Terminal, share *Share, watch string, send func(*inabav1.TerminalOutput) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	locked := func(out *inabav1.TerminalOutput) error {
		mu.Lock()
		defer mu.Unlock()
		return send(out)
	}
	st, changed := share.State()
	watcher := watch != ""
	if watcher && st.ThreadId != watch {
		return connect.NewError(connect.CodeNotFound, "this terminal is no longer shared")
	}
	sent := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-sent:
		case <-ctx.Done():
			return
		}
		for {
			select {
			case <-changed:
			case <-ctx.Done():
				return
			}
			var now *inabav1.TerminalShare
			now, changed = share.State()
			if watcher && now.ThreadId != watch || locked(&inabav1.TerminalOutput{Share: now}) != nil {
				cancel()
				return
			}
		}
	}()
	first := st
	err := term.Stream(ctx, func(data []byte, cols, rows uint16) error {
		out := &inabav1.TerminalOutput{Data: data, Cols: uint32(cols), Rows: uint32(rows), Share: first}
		if first != nil {
			first = nil
			defer close(sent)
		}
		return locked(out)
	})
	// The stream may not be sent on once the handler returns.
	cancel()
	<-done
	return err
}
