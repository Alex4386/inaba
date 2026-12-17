package acp

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"strings"

	sdk "github.com/coder/acp-go-sdk"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/proc"
	"github.com/Alex4386/inaba/internal/workflow"
)

// In ACP v2 a subagent is a child session, shown in the thread as one tool call (onSubagent2) with its task and
// report; its tool calls show in the thread too, as v1's did. What it does itself, its words and tool calls, is
// kept here as its steps, for the agent's own sheet (provider.AgentReader). What it asks the person (permissions, forms) is
// asked of the thread as any other's.

// maxChildSteps bounds what a child keeps: its newest steps, as a workflow agent's transcript is cut.
const maxChildSteps = 400

// child2 is a subagent's session as its tool call shows it, with its own conversation so far.
type child2 struct {
	title, status, input, output string
	// shown is set once its tool call is in the thread.
	shown bool
	steps []*inabav1.WorkflowStep
	// tools are its tool calls' steps by id; said is the message its last text step is part of.
	tools map[string]*inabav1.WorkflowStep
	said  string
	// terminals hold each terminal's output as the command wrote it, made UTF-8 whole (proc.Text) for its step,
	// so a character split between two pieces comes out whole.
	terminals map[string]string
	// named are the tool calls whose tool's name is known, so a later title does not take its place.
	named              map[string]bool
	startedAt, endedAt *timestamppb.Timestamp
}

// child is the child session sid, kept from its first word. s.mu is held.
func (s *session) child(sid string) *child2 {
	c := s.v2.children[sid]
	if c == nil {
		c = &child2{tools: map[string]*inabav1.WorkflowStep{}, terminals: map[string]string{}, named: map[string]bool{}, startedAt: timestamppb.Now()}
		s.v2.children[sid] = c
	}
	return c
}

func (c *child2) add(step *inabav1.WorkflowStep) {
	c.steps = append(c.steps, step)
	if len(c.steps) > maxChildSteps {
		c.steps = c.steps[len(c.steps)-maxChildSteps:]
	}
}

// childUpdate keeps what a child session says of its own work, its words and its tool calls, as its steps;
// false for any other update. update2 still shows its tool calls in the thread.
func (s *session) childUpdate(sid, kind string, raw json.RawMessage) bool {
	switch kind {
	case "agent_message_chunk":
		var m struct {
			MessageId string           `json:"messageId"`
			Content   sdk.ContentBlock `json:"content"`
		}
		if json.Unmarshal(raw, &m) != nil || m.Content.Text == nil {
			return true
		}
		s.mu.Lock()
		c := s.child(sid)
		if last := len(c.steps) - 1; last >= 0 && c.steps[last].Kind == "text" && c.said == m.MessageId {
			c.steps[last].Text += m.Content.Text.Text
		} else {
			c.add(&inabav1.WorkflowStep{Kind: "text", Text: m.Content.Text.Text})
			c.said = m.MessageId
		}
		s.mu.Unlock()
		return true
	case "tool_call", "tool_call_update":
		var tc struct {
			ToolCallId string            `json:"toolCallId"`
			Name       string            `json:"name"`
			Title      *string           `json:"title"`
			Kind       *string           `json:"kind"`
			Status     *string           `json:"status"`
			RawInput   json.RawMessage   `json:"rawInput"`
			RawOutput  json.RawMessage   `json:"rawOutput"`
			Content    []json.RawMessage `json:"content"`
			Meta       struct {
				ClaudeCode struct {
					ToolName string `json:"toolName"`
				} `json:"claudeCode"`
			} `json:"_meta"`
		}
		if json.Unmarshal(raw, &tc) != nil || tc.ToolCallId == "" {
			return true
		}
		// Only text and images read as v1's; a diff or a terminal is left out of the step's output.
		var content []sdk.ToolCallContent
		for _, item := range tc.Content {
			var one sdk.ToolCallContent
			if json.Unmarshal(item, &one) == nil {
				content = append(content, one)
			}
		}
		out, _ := toolOutput(content, tc.RawOutput)
		s.mu.Lock()
		c := s.child(sid)
		step := c.tools[tc.ToolCallId]
		if step == nil {
			step = &inabav1.WorkflowStep{Kind: "tool"}
			c.tools[tc.ToolCallId] = step
			c.add(step)
			c.said = ""
		}
		// Read as a workflow agent's step: the tool's name (sent with the call's first update), else its title, and
		// the brief of its input, not the title that already says it.
		if name := cmp.Or(tc.Name, tc.Meta.ClaudeCode.ToolName); name != "" {
			step.Tool, c.named[tc.ToolCallId] = name, true
			if step.ToolKind == "" {
				step.ToolKind = workflow.ToolKind(name)
			}
		} else if tc.Title != nil && *tc.Title != "" && !c.named[tc.ToolCallId] {
			step.Tool = *tc.Title
		}
		// The kind the agent gives the call, as the thread's own calls show it, over the one its name says.
		if tc.Kind != nil && *tc.Kind != "" {
			step.ToolKind = *tc.Kind
		}
		// A title already says the input; only a step named by its tool gets the brief beside it.
		var input map[string]any
		if json.Unmarshal(tc.RawInput, &input) == nil && input != nil && c.named[tc.ToolCallId] {
			step.Input = workflow.OneLine(workflow.Brief(input), 300)
		}
		if out != "" {
			step.Output = workflow.Shorten(out, 8<<10)
			c.terminals[tc.ToolCallId] = step.Output
		}
		if tc.Status != nil {
			step.Failed = *tc.Status == "failed"
		}
		s.mu.Unlock()
		return true
	case "terminal_update", "terminal_output_chunk":
		// A command's output, its terminal named after its tool call (Claude's adapter): the step's, not the thread's.
		var t terminal2
		if json.Unmarshal(raw, &t) != nil {
			return true
		}
		data := t.Data
		if kind == "terminal_update" {
			if t.Output == nil {
				return true
			}
			data = t.Output.Data
		}
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return true
		}
		text := strings.ReplaceAll(string(b), "\r\n", "\n")
		s.mu.Lock()
		c := s.child(sid)
		if step := c.tools[t.TerminalId]; step != nil {
			if kind == "terminal_update" {
				c.terminals[t.TerminalId] = text
				step.Output = workflow.Shorten(proc.Text(text), 8<<10)
			} else if held := c.terminals[t.TerminalId]; len(held) < 8<<10 {
				c.terminals[t.TerminalId] = held + text
				step.Output = proc.Text(held + text)
			}
		}
		s.mu.Unlock()
		return true
	case "tool_call_content_chunk":
		// Not folded, as for the thread's own (update2); kept out of the thread all the same.
		return true
	}
	return false
}

// group is the child as a group of background agents of one, by its session's id, which its tool call has.
// A child whose turn ended while the agent still lists it as background work (bg) waits on work of its own, as
// a command it ran in the background, and is not done. s.mu is held.
func (c *child2) group(id, title string, bg bool) *inabav1.AgentGroup {
	a := &inabav1.WorkflowAgent{Id: id, Label: title, StartedAt: c.startedAt}
	switch {
	case c.status == "completed" && !bg:
		a.Done, a.Result, a.EndedAt = true, workflow.OneLine(c.output, 300), c.endedAt
	case c.status == "failed":
		a.Stopped, a.EndedAt = true, c.endedAt
	default:
		for i := len(c.steps) - 1; i >= 0; i-- {
			if st := c.steps[i]; st.Kind == "tool" {
				a.Activity = workflow.OneLine(strings.TrimSuffix(st.Tool+": "+st.Input, ": "), 120)
				break
			}
		}
	}
	return &inabav1.AgentGroup{ToolCallId: id, Kind: inabav1.AgentGroup_KIND_SUBAGENT, Title: title, Agents: []*inabav1.WorkflowAgent{a}, Done: a.Done || a.Stopped}
}

func cloneSteps(steps []*inabav1.WorkflowStep) []*inabav1.WorkflowStep {
	out := make([]*inabav1.WorkflowStep, len(steps))
	for i, st := range steps {
		out[i] = proto.Clone(st).(*inabav1.WorkflowStep)
	}
	return out
}
