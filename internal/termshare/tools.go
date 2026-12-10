package termshare

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/ptyterm"
)

// CallBudget is how long a tool waits before answering: MCP clients give up on a call after
// about a minute, and a person may hold the terminal for longer. As the desktop tools'.
var CallBudget = 45 * time.Second

// Shared is a terminal shared with a thread, as its agent's tools see it.
type Shared struct {
	// ID names it to the agent, unique among what is shared with the thread.
	ID string
	// Name is what a person called it, or where it is, for the agent to tell them apart.
	Name  string
	Cwd   string
	Term  *ptyterm.Terminal
	Share *Share
}

// Server is one module's terminal tools for one call, acting for thread's agent: named
// prefix_list, prefix_read, prefix_type and prefix_wait. shared is what is shared with a
// thread now.
func Server(prefix, thread string, shared func(thread string) []Shared) *mcp.Server {
	t := &tools{prefix: prefix, thread: thread, shared: shared}
	server := mcp.NewServer(&mcp.Implementation{Name: prefix, Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: prefix + "_list", Description: "List the terminals the user has shared with you: you can read their screen, type into them and wait for their output. The user watches what you do and can take a terminal back at any time."}, t.list)
	mcp.AddTool(server, &mcp.Tool{Name: prefix + "_read", Description: "Read a shared terminal's screen as text, with its cursor and size, and optionally the last lines of its output before."}, t.read)
	mcp.AddTool(server, &mcp.Tool{Name: prefix + "_type", Description: "Type into a shared terminal: text as it is, then keys by name, then Enter if asked. If the user has taken the terminal back, this waits for them to give it back and may answer waiting; nothing was typed then. Follow with " + prefix + "_wait to see what happened."}, t.typ)
	mcp.AddTool(server, &mcp.Tool{Name: prefix + "_wait", Description: "Wait on a shared terminal until its output matches a regular expression (in what came since you last typed), or, with none, until it has been quiet for a while; then read its screen. Waits at most 45 seconds a call."}, t.wait)
	return server
}

type tools struct {
	prefix, thread string
	shared         func(thread string) []Shared
}

// pick is the terminal the agent named, or the only one shared with it.
func (t *tools) pick(id string) (Shared, error) {
	all := t.shared(t.thread)
	if id == "" {
		switch len(all) {
		case 0:
			return Shared{}, errors.New("Nothing is shared with you now. The user can share a terminal with this thread again.")
		case 1:
			return all[0], nil
		}
		ids := make([]string, len(all))
		for i, s := range all {
			ids[i] = s.ID
		}
		return Shared{}, fmt.Errorf("More than one terminal is shared with you; name one: %s.", strings.Join(ids, ", "))
	}
	for _, s := range all {
		if s.ID == id {
			return s, nil
		}
	}
	return Shared{}, fmt.Errorf("Terminal %q is not shared with you, or no longer. Call %s_list for what is; the user can share it with this thread again.", id, t.prefix)
}

func holder(st *inabav1.TerminalShare) string {
	switch st.Holder {
	case inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT:
		return "you"
	case inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON:
		return "user"
	}
	return "nobody"
}

type listIn struct{}
type listEntry struct {
	Terminal string `json:"terminal" jsonschema:"its id, for the other tools"`
	Name     string `json:"name,omitempty"`
	Title    string `json:"title,omitempty" jsonschema:"the window title its program set"`
	Cwd      string `json:"cwd,omitempty" jsonschema:"the folder it started in"`
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
	Exited   bool   `json:"exited,omitempty"`
	Holder   string `json:"holder" jsonschema:"who types into it: you, user (wait for them), or nobody"`
}
type listOut struct {
	Terminals []listEntry `json:"terminals"`
}

func (t *tools) list(_ context.Context, _ *mcp.CallToolRequest, _ listIn) (*mcp.CallToolResult, listOut, error) {
	out := listOut{Terminals: []listEntry{}}
	for _, s := range t.shared(t.thread) {
		_, cols, rows, _ := s.Term.Snapshot()
		st, _ := s.Share.State()
		out.Terminals = append(out.Terminals, listEntry{Terminal: s.ID, Name: s.Name, Title: s.Term.Title(), Cwd: s.Cwd, Cols: int(cols), Rows: int(rows), Exited: s.Term.Exited(), Holder: holder(st)})
	}
	return nil, out, nil
}

// maxScrollback bounds the lines of earlier output one read gives.
const maxScrollback = 2000

type readIn struct {
	Terminal   string `json:"terminal,omitempty" jsonschema:"id from the list; may be left out when one terminal is shared"`
	Scrollback int    `json:"scrollback,omitempty" jsonschema:"also give this many last lines of its output as plain text, up to 2000"`
}
type cursor struct {
	Row int `json:"row"`
	Col int `json:"col"`
}
type readOut struct {
	Terminal   string `json:"terminal"`
	Title      string `json:"title,omitempty"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
	Cursor     cursor `json:"cursor" jsonschema:"from 0"`
	Screen     string `json:"screen"`
	Scrollback string `json:"scrollback,omitempty"`
	Exited     bool   `json:"exited,omitempty"`
	Holder     string `json:"holder"`
}

// look is the terminal's screen now.
func look(s Shared, scrollback int) readOut {
	buf, cols, rows, _ := s.Term.Snapshot()
	screen, row, col := Screen(buf, int(cols), int(rows))
	st, _ := s.Share.State()
	out := readOut{Terminal: s.ID, Title: s.Term.Title(), Cols: int(cols), Rows: int(rows), Cursor: cursor{row, col}, Screen: screen, Exited: s.Term.Exited(), Holder: holder(st)}
	if scrollback > 0 {
		out.Scrollback = lastLines(Plain(buf), min(scrollback, maxScrollback))
	}
	return out
}

func (t *tools) read(_ context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
	s, err := t.pick(in.Terminal)
	if err != nil {
		return nil, readOut{}, err
	}
	return nil, look(s, in.Scrollback), nil
}

// keys are the named keys an agent presses, as an xterm sends them in its normal modes; and
// how a person reads each.
// shortcut: arrows are sent as in normal cursor mode, which full-screen programs in
// application mode accept too in practice; reading the mode from the screen would be exact.
var keys = map[string]struct{ seq, shown string }{
	"enter": {"\r", "⏎"}, "tab": {"\t", "⇥"}, "esc": {"\x1b", "Esc"}, "escape": {"\x1b", "Esc"},
	"backspace": {"\x7f", "⌫"}, "space": {" ", "␣"}, "delete": {"\x1b[3~", "Del"},
	"up": {"\x1b[A", "↑"}, "down": {"\x1b[B", "↓"}, "right": {"\x1b[C", "→"}, "left": {"\x1b[D", "←"},
	"home": {"\x1b[H", "Home"}, "end": {"\x1b[F", "End"}, "pageup": {"\x1b[5~", "PgUp"}, "pagedown": {"\x1b[6~", "PgDn"},
	"f1": {"\x1bOP", "F1"}, "f2": {"\x1bOQ", "F2"}, "f3": {"\x1bOR", "F3"}, "f4": {"\x1bOS", "F4"},
	"f5": {"\x1b[15~", "F5"}, "f6": {"\x1b[17~", "F6"}, "f7": {"\x1b[18~", "F7"}, "f8": {"\x1b[19~", "F8"},
	"f9": {"\x1b[20~", "F9"}, "f10": {"\x1b[21~", "F10"}, "f11": {"\x1b[23~", "F11"}, "f12": {"\x1b[24~", "F12"},
}

// key is what a named key sends, and how a person reads it: a name from keys, C-x for
// Control and M-x for Alt (Meta) with a character.
func key(name string) (seq, shown string, err error) {
	if k, ok := keys[strings.ToLower(name)]; ok {
		return k.seq, k.shown, nil
	}
	if len(name) == 3 && name[1] == '-' {
		c := name[2]
		switch name[0] {
		case 'C', 'c':
			// Control clears the top bits of @, a letter and the few after Z.
			if u := c &^ 0x20; u >= '@' && u <= '_' {
				return string(u & 0x1f), "^" + string(u), nil
			}
			if c == '?' {
				return "\x7f", "^?", nil
			}
		case 'M', 'm':
			return "\x1b" + string(c), "M-" + string(c), nil
		}
	}
	return "", "", fmt.Errorf("No key %q: Enter, Tab, Esc, Backspace, Space, Delete, Up, Down, Left, Right, Home, End, PageUp, PageDown, F1 to F12, C-<char> for Control, M-<char> for Alt.", name)
}

// maxType bounds what one call types.
const maxType = 16 << 10

type typeIn struct {
	Terminal string   `json:"terminal,omitempty" jsonschema:"id from the list; may be left out when one terminal is shared"`
	Text     string   `json:"text,omitempty" jsonschema:"typed as it is, before the keys"`
	Keys     []string `json:"keys,omitempty" jsonschema:"pressed in order after the text: Enter, Tab, Esc, Backspace, Space, Delete, Up, Down, Left, Right, Home, End, PageUp, PageDown, F1 to F12, C-c (Control-C), M-x (Alt-X)"`
	Enter    bool     `json:"enter,omitempty" jsonschema:"press Enter at the end, to run a command line"`
}
type typeOut struct {
	// Waiting is set when the user has the terminal and the call gave up waiting.
	Waiting bool   `json:"waiting,omitempty"`
	Note    string `json:"note,omitempty"`
}

// input is what a type call sends, and how a person reads it.
func input(in typeIn) (data []byte, shown string, err error) {
	var seen []string
	if in.Text != "" {
		data = append(data, in.Text...)
		seen = append(seen, strings.TrimSpace(in.Text))
	}
	for _, k := range in.Keys {
		seq, s, err := key(k)
		if err != nil {
			return nil, "", err
		}
		data = append(data, seq...)
		seen = append(seen, s)
	}
	if in.Enter {
		data = append(data, '\r')
		seen = append(seen, keys["enter"].shown)
	}
	if len(data) == 0 {
		return nil, "", errors.New("Nothing to type: give text, keys or enter.")
	}
	if len(data) > maxType {
		return nil, "", fmt.Errorf("At most %d bytes a call.", maxType)
	}
	return data, strings.Join(seen, " "), nil
}

func (t *tools) typ(ctx context.Context, _ *mcp.CallToolRequest, in typeIn) (*mcp.CallToolResult, typeOut, error) {
	s, err := t.pick(in.Terminal)
	if err != nil {
		return nil, typeOut{}, err
	}
	data, shown, err := input(in)
	if err != nil {
		return nil, typeOut{}, err
	}
	if s.Term.Exited() {
		return nil, typeOut{}, errors.New("Its program has exited; there is nothing to type into.")
	}
	ctx, cancel := context.WithTimeout(ctx, CallBudget)
	defer cancel()
	// A person who took the terminal keeps it; the call answers before its client gives up.
	if err := s.Share.agentActs(ctx, t.thread); err != nil {
		if errors.As(err, new(errNotShared)) {
			return nil, typeOut{}, err
		}
		return nil, typeOut{Waiting: true, Note: "The user has taken the terminal back and has not given it back yet. Nothing was typed. Call " + t.prefix + "_type again to keep waiting, or tell the user you are waiting."}, nil
	}
	buf, _, _, base := s.Term.Snapshot()
	s.Share.setMark(base + int64(len(buf)))
	if err := s.Term.Write(data); err != nil {
		return nil, typeOut{}, err
	}
	s.Share.acted(shown)
	return nil, typeOut{}, nil
}

type waitIn struct {
	Terminal string `json:"terminal,omitempty" jsonschema:"id from the list; may be left out when one terminal is shared"`
	For      string `json:"for,omitempty" jsonschema:"a regular expression (Go syntax) to wait for in the output that came since you last typed, as plain text, such as a prompt"`
	QuietMs  int    `json:"quiet_ms,omitempty" jsonschema:"with no for: how long the output must be still, in milliseconds; default 800"`
	TimeoutS int    `json:"timeout_s,omitempty" jsonschema:"the most to wait, in seconds, up to 45; default 30"`
}
type waitOut struct {
	readOut
	Matched  bool `json:"matched,omitempty" jsonschema:"for was found"`
	TimedOut bool `json:"timedOut,omitempty" jsonschema:"the time ran out first; the program may still be working"`
}

func (t *tools) wait(ctx context.Context, _ *mcp.CallToolRequest, in waitIn) (*mcp.CallToolResult, waitOut, error) {
	s, err := t.pick(in.Terminal)
	if err != nil {
		return nil, waitOut{}, err
	}
	var re *regexp.Regexp
	if in.For != "" {
		if re, err = regexp.Compile(in.For); err != nil {
			return nil, waitOut{}, fmt.Errorf("for is not a regular expression: %s", err)
		}
	}
	quiet := time.Duration(in.QuietMs) * time.Millisecond
	if quiet <= 0 {
		quiet = 800 * time.Millisecond
	}
	quiet = min(quiet, CallBudget)
	timeout := time.Duration(in.TimeoutS) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.NewTimer(min(timeout, CallBudget))
	defer deadline.Stop()
	if re != nil {
		s.Share.acted("… /" + in.For + "/")
	}
	from := s.Share.getMark()
	if from == 0 {
		buf, _, _, base := s.Term.Snapshot()
		from = base + int64(len(buf))
	}
	out := waitOut{}
	for {
		// Taken before looking, so output in between wakes the wait.
		changed := s.Term.Changed()
		if re != nil {
			buf, _, _, base := s.Term.Snapshot()
			end := base + int64(len(buf))
			if re.MatchString(Plain(buf[max(from, base)-base:])) {
				// The next wait looks past this match.
				s.Share.setMark(end)
				out.Matched = true
				break
			}
		}
		if s.Term.Exited() {
			break
		}
		var still <-chan time.Time
		if re == nil {
			still = time.After(quiet)
		}
		select {
		case <-changed:
			continue
		case <-still:
		case <-deadline.C:
			out.TimedOut = true
		case <-ctx.Done():
			return nil, waitOut{}, ctx.Err()
		}
		break
	}
	out.readOut = look(s, 0)
	return nil, out, nil
}
