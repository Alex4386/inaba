package acp

import (
	"encoding/json"

	sdk "github.com/coder/acp-go-sdk"
)

// ACP v2's messages, as far as inaba reads or sends them, written by hand against the TypeScript SDK's
// schema/v2/schema.unstable.json (sdk 2.12.0, beta.4): acp-go-sdk speaks only v1, and its generator is
// not shipped. Where v2 has v1's shape (Usage, PermissionOption, content blocks, MCP headers and
// variables, the list of sessions) the SDK's v1 types are used. Fields not listed are ignored as they
// come, so a later beta that adds some degrades rather than fails.

// protocolV2 is the version this file speaks.
const protocolV2 = 2

// initialize2Request introduces inaba. Plans, notices and compaction need no capability in v2.
type initialize2Request struct {
	ProtocolVersion int                `json:"protocolVersion"`
	Info            sdk.Implementation `json:"info"`
	Capabilities    clientCaps2        `json:"capabilities"`
}

type clientCaps2 struct {
	Elicitation *elicitationCaps2   `json:"elicitation,omitempty"`
	Session     *clientSessionCaps2 `json:"session,omitempty"`
}

type elicitationCaps2 struct {
	Form *struct{} `json:"form,omitempty"`
	Url  *struct{} `json:"url,omitempty"`
}

type clientSessionCaps2 struct {
	PromptSuggestions *struct{} `json:"promptSuggestions,omitempty"`
}

// initialize2Response is what the agent says of itself. A capability is there when its object is.
type initialize2Response struct {
	ProtocolVersion int                 `json:"protocolVersion"`
	Info            *sdk.Implementation `json:"info"`
	Capabilities    struct {
		Session json.RawMessage `json:"session"`
	} `json:"capabilities"`
}

// sessionCaps2 is what the agent can do with sessions.
type sessionCaps2 struct {
	Prompt struct {
		Image json.RawMessage `json:"image"`
	} `json:"prompt"`
	Mcp struct {
		Http json.RawMessage `json:"http"`
	} `json:"mcp"`
	SystemPrompt json.RawMessage `json:"systemPrompt"`
	Fork         json.RawMessage `json:"fork"`
}

// has reports whether an optional object was given: present and not null.
func has(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// session2Request is session/new's, session/resume's with sessionId and replayFrom, and session/fork's with
// sessionId and cursorId.
type session2Request struct {
	Meta         sdk.Meta          `json:"_meta,omitempty"`
	SessionId    string            `json:"sessionId,omitempty"`
	Cwd          string            `json:"cwd"`
	McpServers   []json.RawMessage `json:"mcpServers"`
	SystemPrompt *sdk.SystemPrompt `json:"systemPrompt,omitempty"`
	ReplayFrom   *replayFrom2      `json:"replayFrom,omitempty"`
	CursorId     string            `json:"cursorId,omitempty"`
}

type replayFrom2 struct {
	Type string `json:"type"`
}

// session2Response is session/new's, session/resume's and session/fork's answer; the options and commands are in v2's
// shape, which v1ConfigOptions and v1Commands read.
type session2Response struct {
	SessionId         string          `json:"sessionId"`
	ConfigOptions     json.RawMessage `json:"configOptions"`
	AvailableCommands json.RawMessage `json:"availableCommands"`
}

type prompt2Request struct {
	SessionId string             `json:"sessionId"`
	Prompt    []sdk.ContentBlock `json:"prompt"`
}

// prompt2Response says the message is in the conversation; the turn ends with a state_update.
type prompt2Response struct {
	MessageId string `json:"messageId"`
}

type sessionTarget2 struct {
	SessionId  string `json:"sessionId"`
	TerminalId string `json:"terminalId,omitempty"`
	ToolCallId string `json:"toolCallId,omitempty"`
}

type setConfigOption2Request struct {
	SessionId string `json:"sessionId"`
	ConfigId  string `json:"configId"`
	Type      string `json:"type"`
	Value     any    `json:"value"`
}

type setConfigOption2Response struct {
	ConfigOptions json.RawMessage `json:"configOptions"`
}

// permission2Request is session/request_permission; its subject is kept only in the event's raw copy.
type permission2Request struct {
	SessionId string                 `json:"sessionId"`
	Title     string                 `json:"title"`
	Options   []sdk.PermissionOption `json:"options"`
}

// The session updates of v2's own; the others have v1's shape and are read as v1's.

// stateUpdate2 is a session's foreground state: running, requires_action, or idle with how the last run
// ended; with what of its work goes on in the background.
type stateUpdate2 struct {
	State      string `json:"state"`
	StopReason string `json:"stopReason"`
	Error      *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Usage      *sdk.Usage         `json:"usage"`
	Background *[]backgroundWork2 `json:"background"`
}

// backgroundWork2 is one piece of a session's background work: a terminal, a tool call or a subagent.
type backgroundWork2 struct {
	Type       string `json:"type"`
	TerminalId string `json:"terminalId"`
	ToolCallId string `json:"toolCallId"`
	SessionId  string `json:"sessionId"`
}

// subagentUpdate2 announces a child session, a subagent, or tells of its state.
type subagentUpdate2 struct {
	SessionId   string        `json:"sessionId"`
	Title       *string       `json:"title"`
	Description *string       `json:"description"`
	State       *stateUpdate2 `json:"state"`
}

// sessionMessage2 is a message between two sessions: a subagent's task, or its report.
type sessionMessage2 struct {
	SenderSessionId    string             `json:"senderSessionId"`
	RecipientSessionId string             `json:"recipientSessionId"`
	Content            []sdk.ContentBlock `json:"content"`
}

// terminal2 is terminal_update, its output whole, and terminal_output_chunk, more of it; both base64.
type terminal2 struct {
	TerminalId string `json:"terminalId"`
	Data       string `json:"data"`
	Output     *struct {
		Data string `json:"data"`
	} `json:"output"`
}

// toolCall2 is what v2.go reads of a tool_call_update before passing it on as v1's.
type toolCall2 struct {
	ToolCallId string            `json:"toolCallId"`
	Title      *string           `json:"title"`
	Content    []json.RawMessage `json:"content"`
}

type toolContent2 struct {
	Type       string `json:"type"`
	TerminalId string `json:"terminalId"`
}
