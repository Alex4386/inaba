package acp

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"time"
)

// fakeAgent2 is the agent the v2 tests drive: the test binary, run with INABA_FAKE_ACP=2, speaking ACP v2 as
// Claude's adapter does (beta.4), line by line, so that what it sends goes in the order a test needs. What it
// does depends on the prompt.
type fakeAgent2Impl struct {
	wmu     sync.Mutex
	pmu     sync.Mutex
	next    int
	pending map[string]chan json.RawMessage
	// The sessions cancelled and the terminals and tool calls stopped, as they come.
	cancelled chan string
	stopped   chan string
	// What the client gave the last session, for prompts that report it; fork, the last session/fork's params.
	mcp, meta, fork string
}

type msg2 struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

func fakeAgent2() {
	a := &fakeAgent2Impl{pending: map[string]chan json.RawMessage{}, cancelled: make(chan string, 8), stopped: make(chan string, 8)}
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var m msg2
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		switch {
		case m.Method == "":
			a.pmu.Lock()
			ch := a.pending[string(m.ID)]
			a.pmu.Unlock()
			if ch != nil {
				ch <- m.Result
			}
		case m.ID == nil:
			if m.Method == "session/cancel" {
				var p struct{ SessionId string }
				_ = json.Unmarshal(m.Params, &p)
				a.cancelled <- p.SessionId
			}
		default:
			go a.handle(m)
		}
	}
}

func (a *fakeAgent2Impl) write(v any) {
	b, _ := json.Marshal(v)
	a.wmu.Lock()
	_, _ = os.Stdout.Write(append(b, '\n'))
	a.wmu.Unlock()
}

func (a *fakeAgent2Impl) reply(id json.RawMessage, result any) {
	r, _ := json.Marshal(result)
	a.write(msg2{ID: id, Result: r})
}

func (a *fakeAgent2Impl) fail(id json.RawMessage, code int, message string) {
	e, _ := json.Marshal(map[string]any{"code": code, "message": message})
	a.write(map[string]any{"jsonrpc": "2.0", "id": id, "error": json.RawMessage(e)})
}

func (a *fakeAgent2Impl) update(sid string, u map[string]any) {
	a.write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
}

func (a *fakeAgent2Impl) state(sid, state string, more map[string]any) {
	u := map[string]any{"sessionUpdate": "state_update", "state": state}
	for k, v := range more {
		u[k] = v
	}
	a.update(sid, u)
}

func (a *fakeAgent2Impl) say(sid, id, text string) {
	a.update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": id, "content": map[string]any{"type": "text", "text": text}})
}

// request asks the client and waits for its answer.
func (a *fakeAgent2Impl) request(method string, params any) json.RawMessage {
	a.pmu.Lock()
	a.next++
	id := strconv.Itoa(a.next)
	ch := make(chan json.RawMessage, 1)
	a.pending[id] = ch
	a.pmu.Unlock()
	a.write(map[string]any{"jsonrpc": "2.0", "id": a.next, "method": method, "params": params})
	return <-ch
}

func (a *fakeAgent2Impl) handle(m msg2) {
	const sid = "s2"
	switch m.Method {
	case "initialize":
		if os.Getenv("INABA_FAKE_INIT_FAIL") != "" {
			a.fail(m.ID, -32603, "no credentials")
			return
		}
		a.reply(m.ID, map[string]any{"protocolVersion": 2, "info": map[string]any{"name": "fake-agent-2", "version": "2.0.0"},
			"capabilities": map[string]any{"session": map[string]any{"prompt": map[string]any{"image": map[string]any{}}, "mcp": map[string]any{"http": map[string]any{}}, "systemPrompt": map[string]any{"mode": map[string]any{}}, "fork": map[string]any{}}}})
	case "session/new":
		var p struct {
			McpServers []json.RawMessage `json:"mcpServers"`
			Meta       json.RawMessage   `json:"_meta"`
		}
		_ = json.Unmarshal(m.Params, &p)
		servers, _ := json.Marshal(p.McpServers)
		a.mcp, a.meta = string(servers), string(p.Meta)
		a.reply(m.ID, map[string]any{"sessionId": sid, "configOptions": []any{
			map[string]any{"type": "select", "configId": "model", "name": "Model", "category": "model", "currentValue": "opus",
				"options": []any{map[string]any{"groupId": "big", "name": "Big", "options": []any{map[string]any{"value": "opus", "name": "Opus"}}}}},
			map[string]any{"type": "boolean", "configId": "fast", "name": "Fast", "currentValue": false},
		}, "availableCommands": []any{map[string]any{"type": "command", "name": "review", "description": "Review", "input": map[string]any{"type": "text", "hint": "what"}}}})
	case "session/resume":
		var p struct {
			SessionId  string          `json:"sessionId"`
			ReplayFrom json.RawMessage `json:"replayFrom"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if p.SessionId == "gone" {
			a.fail(m.ID, -32002, "no such session")
			return
		}
		if p.ReplayFrom != nil {
			a.update(p.SessionId, map[string]any{"sessionUpdate": "user_message", "messageId": "u1", "content": []any{}})
			a.update(p.SessionId, map[string]any{"sessionUpdate": "user_message_chunk", "messageId": "u1", "content": map[string]any{"type": "text", "text": "old question"}})
			a.say(p.SessionId, "a1", "old history")
			a.update(p.SessionId, map[string]any{"sessionUpdate": "replay_complete"})
		}
		a.state(p.SessionId, "idle", nil)
		a.reply(m.ID, map[string]any{})
	case "session/fork":
		var p struct {
			CursorId string `json:"cursorId"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if p.CursorId == "bad" {
			a.fail(m.ID, -32602, "no such cursor")
			return
		}
		a.fork = string(m.Params)
		a.reply(m.ID, map[string]any{"sessionId": "f2"})
	case "session/list":
		a.reply(m.ID, map[string]any{"sessions": []any{map[string]any{"sessionId": "s-v2", "cwd": "/w", "title": "A v2 session", "updatedAt": "2026-11-20T10:00:00Z"}}})
	case "session/set_config_option":
		var p struct {
			Type  string `json:"type"`
			Value any    `json:"value"`
		}
		_ = json.Unmarshal(m.Params, &p)
		model, fast := "opus", false
		if p.Type == "boolean" {
			fast, _ = p.Value.(bool)
		} else {
			model, _ = p.Value.(string)
		}
		a.reply(m.ID, map[string]any{"configOptions": []any{
			map[string]any{"type": "select", "configId": "model", "name": "Model", "currentValue": model, "options": []any{map[string]any{"value": model, "name": model}}},
			map[string]any{"type": "boolean", "configId": "fast", "name": "Fast", "currentValue": fast},
		}})
	case "terminal/cancel", "tool_call/cancel":
		var p struct{ TerminalId, ToolCallId string }
		_ = json.Unmarshal(m.Params, &p)
		a.reply(m.ID, map[string]any{})
		a.stopped <- p.TerminalId + p.ToolCallId
	case "session/prompt":
		a.prompt(m)
	default:
		a.fail(m.ID, -32601, "no "+m.Method)
	}
}

func (a *fakeAgent2Impl) prompt(m msg2) {
	var p struct {
		SessionId string                  `json:"sessionId"`
		Prompt    []struct{ Text string } `json:"prompt"`
	}
	_ = json.Unmarshal(m.Params, &p)
	sid := p.SessionId
	text := ""
	if len(p.Prompt) > 0 {
		text = p.Prompt[0].Text
	}
	idle := func(more map[string]any) {
		if more == nil {
			more = map[string]any{}
		}
		more["stopReason"] = "end_turn"
		a.state(sid, "idle", more)
	}
	subagent := map[string]any{"type": "subagent", "sessionId": "c1"}
	if text == "reject" {
		a.fail(m.ID, -32602, "empty prompt")
		return
	}
	if text == "stale" {
		// The end of work from before, which comes before the message is in.
		idle(nil)
	}
	// A fork point before the message, as Claude's adapter marks one while its prompt runs; an end cursor, one
	// that cannot fork, and ("stray") one before another message, which are no fork points before this one.
	anchor := "m-" + text
	if text == "stray" {
		anchor = "m-elsewhere"
	}
	a.update(sid, map[string]any{"sessionUpdate": "cursor_update", "cursorId": "before:" + anchor, "capabilities": map[string]any{"fork": map[string]any{}},
		"anchor": map[string]any{"type": "user_message", "messageId": anchor, "position": "before"}})
	a.update(sid, map[string]any{"sessionUpdate": "cursor_update", "cursorId": "after:m-" + text, "capabilities": map[string]any{"fork": map[string]any{}},
		"anchor": map[string]any{"type": "user_message", "messageId": "m-" + text, "position": "after"}})
	a.update(sid, map[string]any{"sessionUpdate": "cursor_update", "cursorId": "read:m-" + text, "capabilities": map[string]any{},
		"anchor": map[string]any{"type": "user_message", "messageId": "m-" + text, "position": "before"}})
	a.reply(m.ID, map[string]any{"messageId": "m-" + text})
	switch text {
	case "stale":
		// The background list changing, an idle that ends nothing, then the turn.
		a.state(sid, "idle", map[string]any{"background": []any{}})
		a.state(sid, "running", nil)
		a.say(sid, "r1", "fresh")
		idle(nil)
	case "subagent", "subagent-wait":
		// A subagent in the background: the turn ends at once while it works, and it reports when done.
		a.state(sid, "running", nil)
		a.update(sid, map[string]any{"sessionUpdate": "subagent_update", "sessionId": "c1", "title": "Review the diff", "description": "general-purpose", "state": map[string]any{"state": "running"}})
		a.update(sid, map[string]any{"sessionUpdate": "session_message", "messageId": "toolu_1", "senderSessionId": sid, "recipientSessionId": "c1", "content": []any{map[string]any{"type": "text", "text": "look at the diff"}}})
		a.say("c1", "c1m", "the child thinks aloud")
		a.update("c1", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1t", "title": "Read a.go", "kind": "read", "status": "completed"})
		a.say(sid, "r1", "Started a reviewer.")
		idle(map[string]any{"usage": map[string]any{"inputTokens": 10, "outputTokens": 2, "totalTokens": 12}, "background": []any{subagent}})
		wait := 300 * time.Millisecond
		if text == "subagent-wait" {
			wait = 5 * time.Second
		}
		select {
		case c := <-a.cancelled:
			a.update(sid, map[string]any{"sessionUpdate": "subagent_update", "sessionId": c, "state": map[string]any{"state": "idle", "stopReason": "cancelled"}})
			a.state(sid, "idle", map[string]any{"background": []any{}})
			return
		case <-time.After(wait):
		}
		a.update(sid, map[string]any{"sessionUpdate": "session_message", "messageId": "toolu_1:reply", "senderSessionId": "c1", "recipientSessionId": sid, "content": []any{map[string]any{"type": "text", "text": "all good"}}})
		a.update(sid, map[string]any{"sessionUpdate": "subagent_update", "sessionId": "c1", "state": map[string]any{"state": "idle", "stopReason": "end_turn"}})
		a.state(sid, "idle", map[string]any{"background": []any{}})
		// The agent takes up the report in a turn of its own.
		a.state(sid, "running", map[string]any{"background": []any{}})
		a.say(sid, "r2", "The reviewer found nothing.")
		idle(map[string]any{"background": []any{}})
	case "bash":
		// A command whose output streams to its terminal, then goes on in the background until stopped.
		a.state(sid, "running", nil)
		a.update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "b1", "title": "sleep 60", "kind": "execute", "status": "in_progress",
			"rawInput": map[string]any{"command": "sleep 60", "description": "Wait a minute"}, "content": []any{map[string]any{"type": "terminal", "terminalId": "b1t"}}})
		a.update(sid, map[string]any{"sessionUpdate": "terminal_update", "terminalId": "b1t", "output": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("one\r\n"))}})
		a.update(sid, map[string]any{"sessionUpdate": "terminal_output_chunk", "terminalId": "b1t", "data": base64.StdEncoding.EncodeToString([]byte("two\r\n"))})
		idle(map[string]any{"background": []any{map[string]any{"type": "terminal", "terminalId": "b1t"}}})
		if <-a.stopped == "b1t" {
			a.state(sid, "idle", map[string]any{"background": []any{}})
		}
	case "hang":
		a.state(sid, "running", nil)
		<-a.cancelled
		a.state(sid, "idle", map[string]any{"stopReason": "cancelled"})
	case "fail":
		a.state(sid, "running", nil)
		a.state(sid, "idle", map[string]any{"stopReason": "error", "error": map[string]any{"code": -32603, "message": "boom"}})
	case "child-asks":
		// A subagent asks for a permission and fills in a form, as its own session.
		a.state(sid, "running", nil)
		a.update(sid, map[string]any{"sessionUpdate": "subagent_update", "sessionId": "c1", "title": "Helper", "state": map[string]any{"state": "running"}})
		perm := a.request("session/request_permission", map[string]any{"sessionId": "c1", "title": "Run ls in the helper",
			"subject": map[string]any{"type": "command", "command": "ls", "cwd": "/w"},
			"options": []any{map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"}}})
		form := a.request("elicitation/create", map[string]any{"mode": "form", "sessionId": "c1", "message": "Which one?",
			"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{"pick": map[string]any{"type": "string"}}}})
		a.say(sid, "r1", string(perm)+";"+string(form))
		idle(nil)
	case "calls":
		// Two model calls, each with its tokens, and a subagent's: the end has none, as Claude's adapter since 0.120.
		a.state(sid, "running", nil)
		call := func(sid string) {
			a.update(sid, map[string]any{"sessionUpdate": "token_usage", "model": "m", "usage": map[string]any{
				"inputTokens": 100, "cachedReadTokens": 60, "cachedWriteTokens": 30, "outputTokens": 5, "thoughtTokens": 2, "totalTokens": 105}})
		}
		call(sid)
		a.say(sid, "r1", "hello")
		call("c9")
		call(sid)
		idle(nil)
	case "mcp":
		a.state(sid, "running", nil)
		a.say(sid, "r1", a.mcp+"|"+a.meta)
		idle(nil)
	case "fork":
		a.state(sid, "running", nil)
		a.say(sid, "r1", a.fork)
		idle(nil)
	default:
		a.state(sid, "running", nil)
		a.say(sid, "r1", "hello")
		idle(map[string]any{"usage": map[string]any{"inputTokens": 120, "outputTokens": 30, "totalTokens": 150}})
	}
}
