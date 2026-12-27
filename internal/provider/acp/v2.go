package acp

import (
	"bufio"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/proc"
	"github.com/Alex4386/inaba/pkg/provider"
)

// ACP v2 holds no turn open: session/prompt answers once the message is in the conversation, and the
// session's state_update says when its work starts and ends. Work the agent goes on with in the
// background, a command, a tool call or a subagent, is listed on each state, and a subagent is a child
// session of its own. In v1 Claude's adapter held a turn's answer back while its background subagents
// ran, so the thread stayed at work and every message queued behind them.

// v2state is a session's ACP v2 side. Past conn, init and caps, which are set once, it is under the
// session's mu.
type v2state struct {
	conn *sdk.Connection
	init initialize2Response
	caps sessionCaps2

	// state is the root session's foreground state as it last said: idle until it says otherwise.
	state string
	// wait is the prompt in flight, waiting for the end of its turn.
	wait *turnWait
	// own is set while a turn the agent started itself runs, with no message of the person's.
	own bool
	// usage is the tokens of the running turn's model calls so far, from an agent that reports them one by one.
	usage *inabav1.TurnUsage
	// bring is what a resume that replays brings in, until the replay is complete.
	bring *provider.Config
	// children are the subagents' sessions, each shown as a tool call by the child's session id, with what each
	// did (child2.go), for the session's life.
	children map[string]*child2
	// background is what the root session lists as going on in the background, by the call it shows as.
	background map[string]backgroundWork2
	// terminals is the tool call each terminal shows in; output is each call's command output so far.
	terminals map[string]string
	output    map[string]string
	// titles is each tool call's latest title, for what its background work is.
	titles map[string]string
	// shown is when each call's output was last emitted; due marks one whose newer output is to be, shortly.
	shown map[string]time.Time
	due   map[string]bool
}

func newV2state(init initialize2Response) *v2state {
	return &v2state{init: init, state: "idle", children: map[string]*child2{}, background: map[string]backgroundWork2{},
		terminals: map[string]string{}, output: map[string]string{}, titles: map[string]string{}, shown: map[string]time.Time{}, due: map[string]bool{}}
}

// outputEvery is how often a command's streaming output is emitted at most: each event saves all of it so far.
var outputEvery = 500 * time.Millisecond

// handshakeWait is how long the agent has to answer the introduction, its first start (npx fetching it) included.
const handshakeWait = 2 * time.Minute

// turnWait is a prompt waiting for its turn's end: the first idle after the message went in, once the work
// ran, or one that says how it ended, so an idle of work before it, or a repeated one, is not taken.
type turnWait struct {
	inserted, ran bool
	done          chan turnEnd2
	// The fork point the agent marked before a message while the prompt went in, and that message's id: kept
	// only if the prompt's answer names the same message, so a cursor is never filed under another message.
	cursor   *inabav1.SessionCursor
	cursorOf string
}

type turnEnd2 struct {
	stop  string
	usage *inabav1.TurnUsage
	err   string
}

// session2 is a session in ACP v2: what differs from v1 is here, the rest is session's.
type session2 struct{ *session }

// handshake2 introduces inaba in ACP v2, writing and reading the agent's first line itself, before any
// connection has its output, and connects the session in v2 if the agent answers in it. v1 is whether to try
// the agent in v1 instead: it answered in v1, refused v2, could not read the introduction, or said nothing.
func (s *session) handshake2(ctx context.Context, stdout io.Reader) (v1 bool, err error) {
	caps := clientCaps2{Elicitation: &elicitationCaps2{Form: &struct{}{}, Url: &struct{}{}}}
	if !s.noSuggestions {
		caps.Session = &clientSessionCaps2{PromptSuggestions: &struct{}{}}
	}
	params, err := json.Marshal(initialize2Request{ProtocolVersion: protocolV2, Info: sdk.Implementation{Name: "inaba", Version: "0"}, Capabilities: caps})
	if err != nil {
		return false, err
	}
	// An integer id, as v2 asks; the connection's own start at 1.
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": json.RawMessage(params)})
	if _, err := s.stdin.Write(append(line, '\n')); err != nil {
		return true, err
	}
	type reply struct {
		res    initialize2Response
		rpcErr *sdk.RequestError
		err    error
		// gone is set when its output ended, as when it exits at v2's introduction.
		gone bool
	}
	br := bufio.NewReader(stdout)
	got := make(chan reply, 1)
	go func() {
		for {
			line, err := br.ReadBytes('\n')
			if err != nil {
				got <- reply{err: err, gone: true}
				return
			}
			var m struct {
				ID     json.RawMessage   `json:"id"`
				Method string            `json:"method"`
				Result json.RawMessage   `json:"result"`
				Error  *sdk.RequestError `json:"error"`
			}
			// An error with no id is the agent failing to read the introduction.
			if json.Unmarshal(line, &m) != nil || m.Method != "" || !(string(m.ID) == "0" || (m.Error != nil && (m.ID == nil || string(m.ID) == "null"))) {
				continue
			}
			r := reply{rpcErr: m.Error}
			if m.Error == nil {
				r.err = json.Unmarshal(m.Result, &r.res)
			}
			got <- r
			return
		}
	}()
	var r reply
	select {
	case r = <-got:
	case <-time.After(handshakeWait):
		return true, errors.New("the agent did not answer")
	case <-ctx.Done():
		return false, ctx.Err()
	}
	switch {
	case r.rpcErr != nil:
		// Only an error over the version, or the request's shape, says it does not speak v2: another is the
		// agent failing to start, as it would in v1 too.
		code := r.rpcErr.Code
		return code == -32022 || code == -32602 || code == -32600 || code == -32700, r.rpcErr
	case r.err != nil:
		return r.gone, r.err
	case r.res.ProtocolVersion != protocolV2:
		return true, fmt.Errorf("the agent speaks ACP v%d", r.res.ProtocolVersion)
	}
	s.v2 = newV2state(r.res)
	if has(r.res.Capabilities.Session) {
		_ = json.Unmarshal(r.res.Capabilities.Session, &s.v2.caps)
	}
	out := s.updatesOut(br)
	s.v2.conn = sdk.NewConnection(s.handle2, s.stdin, out)
	go func() {
		<-s.v2.conn.Done()
		out.CloseWithError(io.ErrClosedPipe)
		s.lost2()
	}()
	return true, nil
}

// lost2 ends what ran in the agent's process, which is gone: its own turn and its background work.
func (s *session) lost2() {
	s.mu.Lock()
	own, left := s.v2.own, s.v2.background
	s.v2.own, s.v2.background = false, map[string]backgroundWork2{}
	s.mu.Unlock()
	for _, id := range sortedIDs(left) {
		s.emit(backgroundEvent(id, ""))
	}
	if own {
		s.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{Error: "the agent stopped before finishing this turn"}}})
	}
}

func (s *session) start2(ctx context.Context, cfg provider.Config) error {
	v := s.v2
	s.images = has(v.caps.Prompt.Image)
	req := session2Request{Meta: sessionMeta(), Cwd: cfg.Cwd, McpServers: mcpServers2(mcpServers(cfg.MCPServers, sdk.McpCapabilities{Http: has(v.caps.Mcp.Http)}))}
	if has(v.caps.SystemPrompt) {
		req.SystemPrompt = systemPrompt(cfg.Language, cfg.Instructions)
	}
	if cfg.ForkSessionID != "" && !cfg.Replay && !cfg.CatchUp && has(v.caps.Fork) {
		fork := req
		fork.SessionId, fork.CursorId = cfg.ForkSessionID, cfg.ForkCursorID
		res, err := sdk.SendRequest[session2Response](v.conn, ctx, "session/fork", fork)
		if err == nil {
			s.mu.Lock()
			s.id, s.forked = sdk.SessionId(res.SessionId), true
			s.mu.Unlock()
			s.setup2(res)
			return nil
		}
		// A cursor the agent no longer has, or a session gone: the host hands the conversation over as text.
		slog.Info("acp: session/fork failed; starting the session as without it", "session", cfg.ForkSessionID, "cursor", cfg.ForkCursorID, "err", err)
	}
	if cfg.NativeSessionID != "" {
		resume := req
		resume.SessionId = cfg.NativeSessionID
		s.mu.Lock()
		s.id = sdk.SessionId(cfg.NativeSessionID)
		if cfg.Replay || cfg.CatchUp {
			resume.ReplayFrom = &replayFrom2{Type: "start"}
			s.importing, s.replay, v.bring = true, nil, &cfg
		}
		s.mu.Unlock()
		res, err := sdk.SendRequest[session2Response](v.conn, ctx, "session/resume", resume)
		if err == nil {
			// An agent that said no replay_complete has sent its replay all the same.
			s.replayComplete()
			s.setup2(res)
			return nil
		}
		s.mu.Lock()
		s.id, s.importing, s.replay, v.bring = "", false, nil, nil
		s.mu.Unlock()
		var rpcErr *sdk.RequestError
		// Taking it up was the point: a new session in its place would be a different conversation.
		if !errors.As(err, &rpcErr) || cfg.Replay {
			return fmt.Errorf("acp: session/resume: %w", err)
		}
	}
	res, err := sdk.SendRequest[session2Response](v.conn, ctx, "session/new", req)
	if err != nil {
		return fmt.Errorf("acp: session/new: %w", err)
	}
	s.mu.Lock()
	s.id = sdk.SessionId(res.SessionId)
	s.mu.Unlock()
	s.setup2(res)
	return nil
}

// replayComplete brings in what a resume replayed, once.
func (s *session) replayComplete() {
	s.mu.Lock()
	cfg, replay := s.v2.bring, s.replay
	s.v2.bring, s.importing, s.replay = nil, false, nil
	s.mu.Unlock()
	if cfg != nil {
		s.bringIn(*cfg, replay)
	}
}

func (s *session) setup2(res session2Response) {
	s.setup(v1ConfigOptions(res.ConfigOptions), nil)
	if cmds := v1Commands(res.AvailableCommands); cmds != nil {
		s.onUpdate(sdk.SessionUpdate{AvailableCommandsUpdate: &sdk.SessionAvailableCommandsUpdate{SessionUpdate: "available_commands_update", AvailableCommands: cmds}})
	}
}

// mcpServers2 says the MCP servers in v2's terms: a server the agent starts is marked as such and named by
// its absolute path, as v2 asks; one not found is left out rather than failing the session.
func mcpServers2(servers []sdk.McpServer) []json.RawMessage {
	out := []json.RawMessage{}
	for _, m := range servers {
		if m.Stdio == nil {
			data, err := json.Marshal(m)
			if err == nil {
				out = append(out, data)
			}
			continue
		}
		stdio := *m.Stdio
		if !filepath.IsAbs(stdio.Command) {
			found, err := exec.LookPath(stdio.Command)
			if err == nil {
				found, err = filepath.Abs(found)
			}
			if err != nil {
				slog.Warn("the agent takes MCP servers by absolute path, and this one's command is not found; leaving it out", "server", stdio.Name, "command", stdio.Command)
				continue
			}
			stdio.Command = found
		}
		var fields map[string]json.RawMessage
		data, err := json.Marshal(stdio)
		if err != nil || json.Unmarshal(data, &fields) != nil {
			continue
		}
		fields["type"] = json.RawMessage(`"stdio"`)
		data, _ = json.Marshal(fields)
		out = append(out, data)
	}
	return out
}

// v1ConfigOptions reads v2's config options as v1's, which name an option's id id rather than configId, and
// a group's group rather than groupId; one that does not read is left out.
func v1ConfigOptions(raw json.RawMessage) []sdk.SessionConfigOption {
	var options []map[string]any
	if json.Unmarshal(raw, &options) != nil {
		return nil
	}
	rename := func(m map[string]any, from, to string) {
		if v, ok := m[from]; ok {
			m[to] = v
			delete(m, from)
		}
	}
	var out []sdk.SessionConfigOption
	for _, o := range options {
		rename(o, "configId", "id")
		if choices, ok := o["options"].([]any); ok {
			for _, c := range choices {
				if g, ok := c.(map[string]any); ok {
					rename(g, "groupId", "group")
				}
			}
		}
		data, _ := json.Marshal(o)
		var opt sdk.SessionConfigOption
		if json.Unmarshal(data, &opt) == nil {
			out = append(out, opt)
		}
	}
	return out
}

// v1Commands reads v2's commands as v1's, which do without v2's type marks; nil for none given.
func v1Commands(raw json.RawMessage) []sdk.AvailableCommand {
	if !has(raw) {
		return nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	out := []sdk.AvailableCommand{}
	for _, c := range list {
		var cmd sdk.AvailableCommand
		if json.Unmarshal(c, &cmd) == nil {
			out = append(out, cmd)
		}
	}
	return out
}

// handle2 answers what the agent asks of inaba: permissions and forms. inaba offers no file system or
// terminals of its own; v2 has none to offer.
func (s *session) handle2(ctx context.Context, method string, params json.RawMessage) (any, *sdk.RequestError) {
	switch method {
	case "session/request_permission":
		var req permission2Request
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, sdk.NewInvalidParams(err.Error())
		}
		return s.askPermission(ctx, req.Title, req.Options, provider.JSONValue(params)), nil
	case "elicitation/create":
		var req sdk.CreateElicitationRequest
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, sdk.NewInvalidParams(err.Error())
		}
		res, err := client{s}.CreateElicitation(ctx, req)
		if err != nil {
			var rpcErr *sdk.RequestError
			if errors.As(err, &rpcErr) {
				return nil, rpcErr
			}
			return nil, sdk.NewInternalError(err.Error())
		}
		return res, nil
	case "session/update", "elicitation/complete":
		// Updates are read as they come (updatesOut); a page the agent says was done with needs nothing.
		return nil, nil
	}
	return nil, sdk.NewMethodNotFound(method)
}

// onLine2 handles a line of the agent's that is a session update, and reports whether it was one. Of the
// answers, which go on to the connection, it notes the one that says a prompt went in.
func (s *session) onLine2(line []byte) bool {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			SessionId string          `json:"sessionId"`
			Update    json.RawMessage `json:"update"`
		} `json:"params"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(line, &m) != nil {
		return false
	}
	if m.Method == "" {
		// Only session/prompt answers with a message id.
		var res prompt2Response
		if m.ID != nil && json.Unmarshal(m.Result, &res) == nil && res.MessageId != "" {
			var cursor *inabav1.SessionCursor
			s.mu.Lock()
			if w := s.v2.wait; w != nil && !w.inserted {
				w.inserted, w.ran = true, s.v2.state != "idle"
				if w.cursorOf == res.MessageId {
					cursor = w.cursor
				}
			}
			s.mu.Unlock()
			if cursor != nil {
				s.emit(&inabav1.Event{Payload: &inabav1.Event_SessionCursor{SessionCursor: cursor}})
			}
		}
		return false
	}
	if m.ID != nil || m.Method != "session/update" || !has(m.Params.Update) {
		return false
	}
	s.update2(m.Params.SessionId, m.Params.Update)
	return true
}

// update2 handles one session update: v2's own here, the rest as v1's (onUpdate), which they are shaped as.
// A subagent's session gives the thread its tool calls and plans, as v1 did, not its words; all of it is kept as its steps (child2.go).
func (s *session) update2(sid string, raw json.RawMessage) {
	var k struct {
		Kind string `json:"sessionUpdate"`
	}
	_ = json.Unmarshal(raw, &k)
	s.mu.Lock()
	root := s.id == "" || string(s.id) == sid
	importing := s.importing
	s.mu.Unlock()
	// A subagent's work is kept as its steps for its sheet, and its tool calls still show in the thread, as v1's
	// did; its words do not, which would run into the parent's answer.
	if !root && s.childUpdate(sid, k.Kind, raw) && (k.Kind == "agent_message_chunk" || k.Kind == "tool_call_content_chunk") {
		return
	}
	switch k.Kind {
	case "state_update":
		var st stateUpdate2
		if root && json.Unmarshal(raw, &st) == nil {
			s.onState2(st)
		}
		return
	case "replay_complete":
		if root {
			s.replayComplete()
		}
		return
	case "user_message_chunk":
		// The person's words come back only in a replay; live, they are the thread's own.
		if !importing {
			return
		}
	case "user_message", "agent_message", "agent_thought", "session_message_chunk":
		// Whole messages clear what a replay sends again, or echo the person's; the parts come as chunks.
		// shortcut: an agent that sends its answers whole rather than in chunks shows none; read them if one does.
		return
	case "cursor_update":
		// Where a fork may start from, kept only for a fork before the message this session's prompt put in,
		// which a rewind to it or a fork of the thread there starts from; the id is the agent's, never read.
		// Others (the end, reading, a replay's, another client's message) are nothing inaba forks from, nor
		// anything to show. It goes out with the prompt's answer, once that names the same message (onLine2).
		var c struct {
			CursorId     string `json:"cursorId"`
			Capabilities struct {
				Fork json.RawMessage `json:"fork"`
			} `json:"capabilities"`
			Anchor struct {
				Type      string `json:"type"`
				MessageId string `json:"messageId"`
				Position  string `json:"position"`
			} `json:"anchor"`
		}
		if root && !importing && json.Unmarshal(raw, &c) == nil && c.CursorId != "" && has(c.Capabilities.Fork) &&
			c.Anchor.Type == "user_message" && c.Anchor.Position == "before" && c.Anchor.MessageId != "" {
			s.mu.Lock()
			if w := s.v2.wait; w != nil && !w.inserted {
				w.cursor, w.cursorOf = &inabav1.SessionCursor{SessionId: sid, CursorId: c.CursorId}, c.Anchor.MessageId
			}
			s.mu.Unlock()
		}
		return
	case "token_usage":
		// One model call's tokens, summed for the turn's end. A subagent's own are not the turn's, as before.
		var tu struct {
			Usage sdk.Usage `json:"usage"`
		}
		if root && !importing && json.Unmarshal(raw, &tu) == nil {
			s.mu.Lock()
			s.v2.addCall(turnUsage(&tu.Usage))
			s.mu.Unlock()
		}
		return
	case "tool_call_content_chunk":
		// shortcut: a tool call's content in pieces is not folded into its output; do so if an agent sends it so.
		if !importing {
			s.emitRaw(sid, raw)
		}
		return
	case "tool_call", "tool_call_update":
		if root {
			if raw = s.quietWorkflow(raw, k.Kind); raw == nil {
				return
			}
		}
	}
	// What follows is news of the moment, not the conversation a replay brings in; a replayed subagent's is kept
	// all the same, for its steps.
	if importing && (k.Kind == "terminal_update" || k.Kind == "terminal_output_chunk") {
		return
	}
	switch k.Kind {
	case "subagent_update":
		var su subagentUpdate2
		if json.Unmarshal(raw, &su) == nil {
			s.onSubagent2(su, importing)
		}
		return
	case "session_message":
		var sm sessionMessage2
		if json.Unmarshal(raw, &sm) == nil {
			s.onSessionMessage2(sm, importing)
		}
		return
	case "terminal_update", "terminal_output_chunk":
		var t terminal2
		if json.Unmarshal(raw, &t) == nil {
			s.onTerminal2(t, k.Kind == "terminal_update")
		}
		return
	case "config_option_update":
		var c struct {
			ConfigOptions json.RawMessage `json:"configOptions"`
		}
		if root && json.Unmarshal(raw, &c) == nil {
			s.reportConfig(v1ConfigOptions(c.ConfigOptions))
		}
		return
	case "tool_call_update":
		raw = s.noteToolCall2(raw)
	case "plan_update", "plan_removed":
		if !root {
			raw = childPlan(sid, raw)
		}
	default:
		if !root {
			return
		}
	}
	var n sdk.SessionNotification
	if json.Unmarshal([]byte(`{"sessionId":`+quote(sid)+`,"update":`+string(raw)+`}`), &n) != nil || n.Validate() != nil {
		s.emitRaw(sid, raw)
		return
	}
	s.onUpdate(n.Update)
}

// addCall adds a model call's tokens to the running turn's. Its input counts the cached tokens, which TurnUsage
// has apart. The session's mu is held.
func (v *v2state) addCall(u *inabav1.TurnUsage) {
	if v.usage == nil {
		v.usage = &inabav1.TurnUsage{}
	}
	t := v.usage
	t.InputTokens += u.InputTokens - min(u.InputTokens, u.CachedReadTokens+u.CachedWriteTokens)
	t.OutputTokens += u.OutputTokens
	t.CachedReadTokens += u.CachedReadTokens
	t.CachedWriteTokens += u.CachedWriteTokens
	t.ThoughtTokens += u.ThoughtTokens
	t.TotalTokens += u.TotalTokens
}

// childPlan names a subagent's plan apart from its parent's: the adapter gives each session's checklist the
// same id ("plan"), so a child's would replace the parent's.
func childPlan(sid string, raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	at := m
	if plan, ok := m["plan"].(map[string]any); ok {
		at = plan
	}
	id, ok := at["planId"].(string)
	if !ok {
		return raw
	}
	at["planId"] = sid + ":" + id
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (s *session) emitRaw(sid string, raw json.RawMessage) {
	s.emit(&inabav1.Event{Payload: &inabav1.Event_Raw{Raw: &inabav1.RawEvent{Method: "session/update", Params: rawValue(map[string]any{"sessionId": sid, "update": raw})}}})
}

// noteToolCall2 notes a tool call's title and the terminal it shows, and gives it back with only the content
// v1's reading takes: text and images. v2's diffs and terminals are not v1's.
func (s *session) noteToolCall2(raw json.RawMessage) json.RawMessage {
	var tc toolCall2
	if json.Unmarshal(raw, &tc) != nil {
		return raw
	}
	var kept []json.RawMessage
	s.mu.Lock()
	if tc.Title != nil && *tc.Title != "" {
		s.v2.titles[tc.ToolCallId] = *tc.Title
	}
	// A command's output is its terminal's, once that has some; its raw output is the same as JSON.
	_, ran := s.v2.output[tc.ToolCallId]
	for _, c := range tc.Content {
		var item toolContent2
		_ = json.Unmarshal(c, &item)
		switch item.Type {
		case "content":
			kept = append(kept, c)
		case "terminal":
			s.v2.terminals[item.TerminalId] = tc.ToolCallId
		}
	}
	s.mu.Unlock()
	var fields map[string]json.RawMessage
	if (tc.Content == nil && !ran) || json.Unmarshal(raw, &fields) != nil {
		return raw
	}
	if ran {
		delete(fields, "rawOutput")
	}
	if tc.Content != nil {
		if kept == nil {
			kept = []json.RawMessage{}
		}
		fields["content"], _ = json.Marshal(kept)
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	return out
}

// onState2 follows the root session's state: the end of the prompt in flight, a turn the agent starts and
// ends itself, and what goes on in the background.
func (s *session) onState2(st stateUpdate2) {
	var bg, turn []*inabav1.Event
	s.mu.Lock()
	v := s.v2
	was := v.state
	if st.State != "" {
		v.state = st.State
	}
	switch st.State {
	case "running", "requires_action":
		switch {
		case v.wait != nil:
			if v.wait.inserted {
				v.wait.ran = true
			}
		case !v.own:
			v.own = true
			turn = append(turn, &inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
		}
	case "idle":
		// The turn's tokens come with its end, or as the sum of its model calls' (token_usage).
		end := turnEnd2{stop: st.StopReason, usage: cmp.Or(turnUsage(st.Usage), v.usage)}
		if st.Error != nil {
			end.err = cmp.Or(st.Error.Message, "the agent failed this turn")
		}
		// A repeated idle, with no stop reason, only says the background work changed.
		ended := was != "idle" || st.StopReason != ""
		switch w := v.wait; {
		case w != nil && w.inserted && (w.ran || st.StopReason != ""):
			v.wait, v.usage = nil, nil
			w.done <- end
		case v.own && ended:
			v.own, v.usage = false, nil
			turn = append(turn, &inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{StopReason: end.stop, Usage: end.usage, Error: end.err}}})
		}
	}
	if st.Background != nil {
		bg = s.backgroundChanged(*st.Background)
	}
	if v.state == "idle" {
		s.forget2()
	}
	s.mu.Unlock()
	for _, e := range append(bg, turn...) {
		s.emit(e)
	}
}

// forget2 drops what is kept of calls that are done, at an idle: no foreground work runs, and what is not in
// the background has ended. A call whose output is yet to be emitted is kept until the next. s.mu is held.
func (s *session) forget2() {
	v := s.v2
	done := func(id string) bool { _, bg := v.background[id]; return !bg && !v.due[id] }
	for _, m := range []map[string]string{v.output, v.titles} {
		maps.DeleteFunc(m, func(id, _ string) bool { return done(id) })
	}
	maps.DeleteFunc(v.terminals, func(_, id string) bool { return done(id) })
	maps.DeleteFunc(v.shown, func(id string, _ time.Time) bool { return done(id) })
}

// backgroundChanged marks the calls whose work the list adds as going on in the background, and those it
// drops as done. A workflow's call is left to its watch, which shows its agents. s.mu is held.
func (s *session) backgroundChanged(items []backgroundWork2) []*inabav1.Event {
	v := s.v2
	now := map[string]backgroundWork2{}
	for _, it := range items {
		var id string
		switch it.Type {
		case "terminal":
			id = cmp.Or(v.terminals[it.TerminalId], it.TerminalId)
		case "tool_call":
			id = it.ToolCallId
			// A call going on in the background may have launched a workflow: the transcript says now.
			s.nudge()
		case "subagent":
			id = it.SessionId
		}
		if id != "" && !s.watching[id] {
			now[id] = it
		}
	}
	var out []*inabav1.Event
	for _, id := range sortedIDs(now) {
		if _, was := v.background[id]; was {
			continue
		}
		what := cmp.Or(s.described[id], v.titles[id])
		if c := v.children[id]; c != nil {
			// A child's title is its task, as v1's Agent call described it; its description is only its role.
			what = cmp.Or(c.title, what)
		}
		out = append(out, backgroundEvent(id, cmp.Or(what, "background work")))
	}
	for _, id := range sortedIDs(v.background) {
		if _, still := now[id]; !still {
			out = append(out, backgroundEvent(id, ""))
		}
	}
	v.background = now
	return out
}

func backgroundEvent(id, what string) *inabav1.Event {
	return &inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Background: &what}}}
}

func sortedIDs[V any](m map[string]V) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// onSubagent2 shows a subagent's session as a tool call of its own, by the session's id, as v1 showed its
// Agent call, which v2 no longer sends: running while it works, then done, or failed when it ended with
// an error or was stopped. Replayed (quiet), it is only kept.
func (s *session) onSubagent2(su subagentUpdate2, quiet bool) {
	if su.SessionId == "" {
		return
	}
	s.mu.Lock()
	c := s.child(su.SessionId)
	call := &inabav1.ToolCall{Id: su.SessionId}
	if !c.shown && !quiet {
		c.shown = true
		call.Kind = "think"
	}
	if su.Title != nil && *su.Title != "" && *su.Title != c.title {
		c.title = *su.Title
		call.Title = c.title
	}
	if su.Description != nil && *su.Description != "" {
		if s.described == nil {
			s.described = map[string]string{}
		}
		s.described[su.SessionId] = *su.Description
	}
	status := c.status
	if su.State != nil {
		switch su.State.State {
		case "running", "requires_action":
			status = "in_progress"
		case "idle":
			status = "completed"
			if su.State.StopReason == "error" || su.State.StopReason == "cancelled" {
				status = "failed"
			}
		}
	}
	if status == "" {
		status = "in_progress"
	}
	if status != c.status {
		c.status, call.Status = status, status
		// A child's turn may end and another start, as when its background command finishes: it ends with the last.
		c.endedAt = nil
		if status != "in_progress" {
			c.endedAt = timestamppb.Now()
		}
	}
	if call.Kind != "" && call.Title == "" {
		call.Title = cmp.Or(s.described[su.SessionId], "Subagent")
	}
	s.mu.Unlock()
	if !quiet && (call.Kind != "" || call.Title != "" || call.Status != "") {
		s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: call}})
	}
}

// onSessionMessage2 shows a subagent's task as its call's input, and its first step, and its report as the
// output. Replayed (quiet), they are only kept.
func (s *session) onSessionMessage2(sm sessionMessage2, quiet bool) {
	var text strings.Builder
	for _, b := range sm.Content {
		if b.Text != nil {
			text.WriteString(b.Text.Text)
		}
	}
	said := clip(text.String())
	s.mu.Lock()
	call := &inabav1.ToolCall{}
	if c := s.v2.children[sm.RecipientSessionId]; c != nil && sm.SenderSessionId != sm.RecipientSessionId {
		if c.input != said {
			c.input, call.Id, call.Input = said, sm.RecipientSessionId, said
			c.add(&inabav1.WorkflowStep{Kind: "prompt", Text: said})
			c.said = ""
		}
	} else if c := s.v2.children[sm.SenderSessionId]; c != nil {
		if c.output != said {
			c.output, call.Id, call.Output = said, sm.SenderSessionId, said
		}
	}
	s.mu.Unlock()
	if call.Id != "" && !quiet {
		s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: call}})
	}
}

// onTerminal2 adds a command's output, whole or more of it, to the tool call it shows in.
func (s *session) onTerminal2(t terminal2, whole bool) {
	data := t.Data
	if whole {
		if t.Output == nil {
			return
		}
		data = t.Output.Data
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return
	}
	// The agent writes a terminal's line ends; the output is read as text. It is held as the command wrote it
	// and made UTF-8 when shown (proc.Text), for a character the pieces split to be whole by the next showing.
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	s.mu.Lock()
	v := s.v2
	id := cmp.Or(v.terminals[t.TerminalId], t.TerminalId)
	held := v.output[id]
	if whole {
		held = text
	} else if len(held) <= maxToolOutput {
		held += text
	}
	v.output[id] = held
	// A chatty command's pieces are emitted together, at most every outputEvery, the last ones too.
	if wait := outputEvery - time.Since(v.shown[id]); !whole && (v.due[id] || wait > 0) {
		if !v.due[id] {
			v.due[id] = true
			time.AfterFunc(wait, func() { s.showOutput(id) })
		}
		s.mu.Unlock()
		return
	}
	v.shown[id] = time.Now()
	s.mu.Unlock()
	s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Output: clip(proc.Text(held))}}})
}

// showOutput emits a call's output held back since it was last emitted.
func (s *session) showOutput(id string) {
	s.mu.Lock()
	held := s.v2.output[id]
	delete(s.v2.due, id)
	s.v2.shown[id] = time.Now()
	s.mu.Unlock()
	s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Output: clip(proc.Text(held))}}})
}

func (s *session2) Prompt(ctx context.Context, p provider.Prompt) (string, error) {
	blocks, err := s.promptBlocks(p)
	if err != nil {
		return "", err
	}
	w := &turnWait{done: make(chan turnEnd2, 1)}
	s.mu.Lock()
	// A turn the agent started itself takes the message in: it ends here, the host's turn going on in its place.
	own := s.v2.own
	s.v2.wait, s.v2.own = w, false
	id := string(s.id)
	s.mu.Unlock()
	if own {
		s.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}})
	}
	_, err = sdk.SendRequest[prompt2Response](s.v2.conn, ctx, "session/prompt", prompt2Request{SessionId: id, Prompt: blocks})
	if err != nil {
		s.mu.Lock()
		if s.v2.wait == w {
			s.v2.wait = nil
		}
		s.mu.Unlock()
		s.cancelPending()
		var rpcErr *sdk.RequestError
		switch {
		case errors.As(err, &rpcErr) && rpcErr.Code == -32800:
			// Stopped before it went in.
			return provider.StopCancelled, nil
		case errors.As(err, &rpcErr):
			return "", &provider.TurnError{Err: err}
		}
		return "", err
	}
	var end turnEnd2
	select {
	case end = <-w.done:
	case <-s.v2.conn.Done():
		return "", errors.New("acp: the agent's connection closed")
	case <-ctx.Done():
		return "", ctx.Err()
	}
	s.cancelPending()
	s.mu.Lock()
	s.turnUsage = end.usage
	s.mu.Unlock()
	if end.err != "" {
		return end.stop, &provider.TurnError{Err: errors.New(end.err)}
	}
	return end.stop, nil
}

// Interrupt stops the session's foreground work; its background work goes on, as v2 says.
func (s *session2) Interrupt(ctx context.Context) error {
	// ACP requires pending permission requests to be answered as cancelled.
	s.cancelPending()
	return s.v2.conn.SendNotification(ctx, "session/cancel", sessionTarget2{SessionId: string(s.id)})
}

// StopTask stops one piece of background work by the call it shows as: a subagent by cancelling its session,
// a command by its terminal, any other call, a workflow's among them, by itself.
func (s *session2) StopTask(ctx context.Context, callID string) error {
	s.mu.Lock()
	item, listed := s.v2.background[callID]
	_, child := s.v2.children[callID]
	root := string(s.id)
	s.mu.Unlock()
	conn := s.v2.conn
	switch {
	case child:
		return conn.SendNotification(ctx, "session/cancel", sessionTarget2{SessionId: callID})
	case listed && item.Type == "terminal":
		_, err := sdk.SendRequest[json.RawMessage](conn, ctx, "terminal/cancel", sessionTarget2{SessionId: root, TerminalId: item.TerminalId})
		return err
	}
	_, err := sdk.SendRequest[json.RawMessage](conn, ctx, "tool_call/cancel", sessionTarget2{SessionId: root, ToolCallId: callID})
	return err
}

func (s *session2) SetOption(ctx context.Context, id, value string) error {
	s.mu.Lock()
	boolean := s.booleans[id]
	s.mu.Unlock()
	req := setConfigOption2Request{SessionId: string(s.id), ConfigId: id, Type: "id", Value: value}
	if boolean {
		// An on/off option travels as a JSON boolean, marked as such.
		req.Type, req.Value = "boolean", value == "true"
	}
	res, err := sdk.SendRequest[setConfigOption2Response](s.v2.conn, ctx, "session/set_config_option", req)
	if err != nil {
		return err
	}
	// The answer is the full set: changing one option can change what others offer.
	if options := v1ConfigOptions(res.ConfigOptions); len(options) > 0 {
		s.reportConfig(options)
	}
	return nil
}

// Raw sends one of the agent's extension methods, as session's does in v1.
func (s *session2) Raw(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if !strings.HasPrefix(method, "_") {
		return nil, fmt.Errorf("acp: only extension methods, named with a leading _, pass through; %s is ACP's own", method)
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	return sdk.SendRequest[json.RawMessage](s.v2.conn, ctx, method, params)
}

// quietWorkflow drops the card v2's adapter writes of a workflow's progress over its call, a title ("Workflow:
// <step>") and a body that change at each step: its agents show that (watchWorkflow) and the call keeps the title
// it started with, as in v1. The call is known by its tool's name from its first update, so a card that comes
// before the run folder is found never reaches the thread. Its launch result and its end still come through.
func (s *session) quietWorkflow(raw json.RawMessage, kind string) json.RawMessage {
	var u struct {
		ToolCallId string  `json:"toolCallId"`
		Name       string  `json:"name"`
		Title      *string `json:"title"`
		Meta       struct {
			ClaudeCode struct {
				ToolName string `json:"toolName"`
			} `json:"claudeCode"`
		} `json:"_meta"`
	}
	if json.Unmarshal(raw, &u) != nil || u.ToolCallId == "" {
		return raw
	}
	s.mu.Lock()
	if cmp.Or(u.Name, u.Meta.ClaudeCode.ToolName) == "Workflow" {
		if s.workflowCalls == nil {
			s.workflowCalls = map[string]bool{}
		}
		s.workflowCalls[u.ToolCallId] = true
	}
	workflow := s.workflowCalls[u.ToolCallId] || s.watching[u.ToolCallId]
	s.mu.Unlock()
	// The card is a title of the adapter's own with a body; the call's first update names it plainly "Workflow".
	if !workflow || kind != "tool_call_update" || u.Title == nil || !strings.HasPrefix(*u.Title, "Workflow:") && !(*u.Title == "Workflow" && u.Name == "") {
		return raw
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	delete(m, "title")
	delete(m, "content")
	delete(m, "rawOutput")
	// A card alone, as each progress report is, says nothing more: kept, it would be an event that shows nothing,
	// hundreds of them in a workflow of a few minutes. The caller drops it.
	rest := maps.Clone(m)
	delete(rest, "sessionUpdate")
	delete(rest, "toolCallId")
	if len(rest) == 0 {
		return nil
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}
