package host

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/ptyterm"
	"github.com/Alex4386/inaba/pkg/provider"
)

// terminalArgv returns the CLI to run for terminal mode: resuming the agent's session when it has a
// conversation to resume, the plain CLI otherwise.
func (t *thread) terminalArgv() ([]string, error) {
	resume := t.resumable()
	argv, err := t.terminalCommand(resume)
	if err != nil || resume == "" {
		return argv, err
	}
	if fresh, err := t.terminalCommand(""); err == nil {
		argv = resumeOrAnew(argv, fresh)
	}
	return argv, nil
}

// terminalCommand is the provider's CLI, resuming nativeID when one is given.
func (t *thread) terminalCommand(nativeID string) ([]string, error) {
	if tr, ok := t.prov.(provider.TerminalResumer); ok {
		if argv := tr.TerminalCommand(nativeID); len(argv) > 0 {
			return argv, nil
		}
	}
	return nil, connect.NewError(connect.CodeUnimplemented, "provider "+t.snapshot().Provider+" has no terminal mode")
}

// resumable is the agent session a terminal can go on with, if any: one where something was said. A
// session opened for a thread is named at once, before its first message, and an agent's CLI asked to
// resume one with no conversation gives up ("no conversation found"), leaving a dead terminal.
func (t *thread) resumable() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.meta.NativeSessionId == "" {
		return ""
	}
	for _, e := range t.events {
		if e.GetUserMessage() != nil {
			return t.meta.NativeSessionId
		}
	}
	return ""
}

// resumeOrAnew runs resume, and the plain CLI in the same terminal if resume gives up within a few
// seconds, as an agent's CLI does when it keeps no conversation under the session asked for: a terminal to
// work in rather than one that only says why not. One that ran a while and ended stays ended.
// shortcut: by sh, so not on Windows, where a session that cannot be resumed leaves the terminal ended.
func resumeOrAnew(resume, fresh []string) []string {
	if runtime.GOOS == "windows" {
		return resume
	}
	quote := func(argv []string) string {
		out := make([]string, len(argv))
		for i, a := range argv {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		return strings.Join(out, " ")
	}
	// On hang-up sh would die at once and leave the CLI still writing its session as the chat takes it up:
	// a trap (not an ignore, which the CLI would inherit) holds sh until the CLI has ended.
	return []string{"sh", "-c", `trap 'exit 1' HUP; started=$(date +%s); ` + quote(resume) + ` && exit 0; ` +
		`[ $(( $(date +%s) - started )) -lt 5 ] || exit 1; ` +
		`printf '\r\n[no conversation to resume: starting a new one]\r\n'; exec ` + quote(fresh)}
}

func (t *thread) startTerminal() error {
	argv, err := t.terminalArgv()
	if err != nil {
		return err
	}
	// The CLI keeps its sessions where the agent does, under the provider's own settings.
	var env []string
	if te, ok := t.prov.(provider.TerminalEnv); ok {
		env = te.TerminalEnv()
	}
	if t.env != nil {
		env = append(env, t.env(t.snapshot())...)
	}
	// The agent's CLI starts before anyone looks at it; a viewer's Attach gives it their size.
	started := time.Now()
	term, err := ptyterm.Start(argv, t.snapshot().Cwd, 0, 0, env...)
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, "could not start "+argv[0]+": "+err.Error())
	}
	t.mu.Lock()
	t.term = term
	t.termStarted = started
	t.meta.Mode = inabav1.ThreadMode_THREAD_MODE_TERMINAL
	t.save.meta(t.meta)
	t.mu.Unlock()
	return nil
}

// followTerminal readies a thread coming back from its agent's CLI to bring in what was said there. The CLI
// went on with the thread's session if it resumed it; one that started anew made a session of its own, which
// the thread takes: the newest written since, that no other thread has.
// shortcut: a session the CLI changed to after resuming (as by /clear) is not followed; nor, when two CLIs
// start anew in one folder at once, is it told which is whose.
func (h *Host) followTerminal(ctx context.Context, t *thread) {
	meta := t.snapshot()
	t.mu.Lock()
	since := t.termStarted
	t.mu.Unlock()
	id := meta.NativeSessionId
	if lister, ok := t.prov.(provider.SessionLister); ok && !since.IsZero() {
		if list, err := lister.Sessions(ctx, meta.Cwd); err == nil {
			ours := false
			var fresh string
			for _, s := range list {
				if s.UpdatedAt.Before(since) {
					continue
				}
				if s.ID == id {
					ours = true
				} else if fresh == "" && h.threadOf(meta.Provider, s.ID) == "" {
					fresh = s.ID
				}
			}
			if !ours && fresh != "" {
				id = fresh
			}
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.catchUp = id != ""
	t.holds = id == t.meta.NativeSessionId
	if id != t.meta.NativeSessionId {
		t.meta.NativeSessionId = id
		t.save.meta(t.meta)
	}
}

// heldTurns are the person's messages the thread's current agent session has had, with the agent's ids for
// them, their answers and tool calls, and the seq of each: those since it last began anew, as a rewind here or
// another provider makes it. A rewind in the session elsewhere only takes back the turns it did. A session
// forked off the agent's own (Forked) began with the conversation as it then stood.
func heldTurns(events []*inabav1.Event) ([]provider.HeldTurn, []uint64) {
	// held is what the session has; conv is the conversation as it stands, whichever sessions had it.
	var held, conv []provider.HeldTurn
	var seqs, convSeqs []uint64
	add := func(id string) {
		for _, turns := range [][]provider.HeldTurn{held, conv} {
			if n := len(turns); n > 0 && id != "" && !slices.Contains(turns[n-1].IDs, id) {
				turns[n-1].IDs = append(turns[n-1].IDs, id)
			}
		}
	}
	for i, e := range events {
		switch p := e.Payload.(type) {
		case *inabav1.Event_UserMessage:
			if !neverSent(events[i:]) {
				held = append(held, provider.HeldTurn{Text: p.UserMessage.Text})
				conv = append(conv, provider.HeldTurn{Text: p.UserMessage.Text})
				seqs = append(seqs, e.Seq)
				convSeqs = append(convSeqs, e.Seq)
				add(p.UserMessage.MessageId)
			}
		case *inabav1.Event_TextDelta:
			add(p.TextDelta.MessageId)
		case *inabav1.Event_ToolCall:
			add(p.ToolCall.Id)
		case *inabav1.Event_Rewound:
			n, _ := slices.BinarySearch(convSeqs, p.Rewound.ToSeq)
			conv, convSeqs = conv[:n], convSeqs[:n]
			if !p.Rewound.Elsewhere {
				held, seqs = nil, nil
				continue
			}
			n, _ = slices.BinarySearch(seqs, p.Rewound.ToSeq)
			held, seqs = held[:n], seqs[:n]
		case *inabav1.Event_ProviderChanged:
			held, seqs, conv, convSeqs = nil, nil, nil, nil
		case *inabav1.Event_Forked:
			// The fork has the agent's turns under ids of its own, so they are matched by their text.
			held, seqs = nil, slices.Clone(convSeqs)
			for _, turn := range conv {
				held = append(held, provider.HeldTurn{Text: turn.Text, IDs: slices.Clone(turn.IDs)})
			}
		case *inabav1.Event_TurnEnded:
			// A fork's copied turns are another thread's session's; its own began after the last of them.
			if p.TurnEnded.Copied {
				held, seqs = nil, nil
			}
		}
	}
	return held, seqs
}

// neverSent reports whether the message that starts events is one runNext logged for an agent that
// could not be started: the message, its turn's start and its end with that error, and nothing between.
// The agent never had it, so its session holds one message fewer than the log.
func neverSent(events []*inabav1.Event) bool {
	if len(events) < 3 || events[1].GetTurnStarted() == nil {
		return false
	}
	end := events[2].GetTurnEnded()
	return end != nil && strings.HasPrefix(end.Error, "could not start ")
}

func (h *Host) terminal(threadID string) (*ptyterm.Terminal, error) {
	t, err := h.thread(threadID)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.term == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			"thread has no terminal; switch it to terminal mode first")
	}
	return t.term, nil
}

func (h *Host) Attach(ctx context.Context, req *inabav1.AttachRequest, stream inabav1connect.TerminalServiceAttachServerStream) error {
	term, err := h.terminal(req.ThreadId)
	if err != nil {
		return err
	}
	// Someone else's driven thread is watched at the size its driver set, as Resize would refuse.
	if ptyterm.ValidSize(req.Cols, req.Rows) && h.seats.may(ctx, req.ThreadId) == nil {
		_ = term.Resize(uint16(req.Cols), uint16(req.Rows))
	}
	return term.Stream(ctx, func(data []byte, cols, rows uint16) error {
		return stream.Send(&inabav1.TerminalOutput{Data: data, Cols: uint32(cols), Rows: uint32(rows)})
	})
}

func (h *Host) Write(_ context.Context, req *inabav1.WriteRequest) (*inabav1.WriteResponse, error) {
	term, err := h.terminal(req.ThreadId)
	if err != nil {
		return nil, err
	}
	if err := term.Write(req.Data); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return &inabav1.WriteResponse{}, nil
}

func (h *Host) Resize(_ context.Context, req *inabav1.ResizeRequest) (*inabav1.ResizeResponse, error) {
	term, err := h.terminal(req.ThreadId)
	if err != nil {
		return nil, err
	}
	if !ptyterm.ValidSize(req.Cols, req.Rows) {
		return nil, connect.NewError(connect.CodeInvalidArgument, ptyterm.BadSize)
	}
	if err := term.Resize(uint16(req.Cols), uint16(req.Rows)); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return &inabav1.ResizeResponse{}, nil
}
