package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sdk "github.com/coder/acp-go-sdk"
)

// fakeAgent is the agent the tests drive: the test binary, run with INABA_FAKE_ACP=1,
// speaking ACP through the SDK's agent side. What it does depends on the prompt.
type fakeAgentImpl struct {
	conn      *sdk.AgentSideConnection
	cancelled chan struct{}
	mu        sync.Mutex
	// The MCP servers the last session was given, as name=command or name=url.
	mcp []string
	// The instructions the client added to the session's, if any.
	system string
	// Whether the client said it fills in forms.
	forms bool
	// The Claude Code options the client gave the last session in _meta.
	claudeCode string
}

func fakeAgent() {
	a := &fakeAgentImpl{cancelled: make(chan struct{}, 1)}
	a.conn = sdk.NewAgentSideConnection(a, os.Stdout, os.Stdin)
	<-a.conn.Done()
}

func (a *fakeAgentImpl) update(u sdk.SessionUpdate) {
	_ = a.conn.SessionUpdate(context.Background(), sdk.SessionNotification{SessionId: "s1", Update: u})
}

func fakeOptions(model string, fast bool) []sdk.SessionConfigOption {
	cat := sdk.SessionConfigOptionCategoryModel
	groups := sdk.SessionConfigSelectOptionsGrouped{
		{Group: "big", Name: "Big", Options: []sdk.SessionConfigSelectOption{{Value: "opus", Name: "Opus"}}},
		{Group: "small", Name: "Small", Options: []sdk.SessionConfigSelectOption{{Value: "haiku", Name: "Haiku"}}},
	}
	return []sdk.SessionConfigOption{
		{Select: &sdk.SessionConfigOptionSelect{Id: "model", Name: "Model", Category: &cat, Type: "select", CurrentValue: sdk.SessionConfigValueId(model), Options: sdk.SessionConfigSelectOptions{Grouped: &groups}}},
		{Boolean: &sdk.SessionConfigOptionBoolean{Id: "fast", Name: "Fast", Type: "boolean", CurrentValue: fast}},
	}
}

func (a *fakeAgentImpl) Initialize(_ context.Context, req sdk.InitializeRequest) (sdk.InitializeResponse, error) {
	a.forms = req.ClientCapabilities.Elicitation != nil && req.ClientCapabilities.Elicitation.Form != nil
	return sdk.InitializeResponse{
		ProtocolVersion:   sdk.ProtocolVersionNumber,
		AgentCapabilities: sdk.AgentCapabilities{LoadSession: true, PromptCapabilities: sdk.PromptCapabilities{Image: true}, McpCapabilities: sdk.McpCapabilities{Http: true}, SessionCapabilities: sdk.SessionCapabilities{SystemPrompt: &sdk.SessionSystemPromptCapabilities{}, List: &sdk.SessionListCapabilities{}}},
		AuthMethods:       []sdk.AuthMethod{},
		AgentInfo:         &sdk.Implementation{Name: "fake-agent", Version: "1.2.3"},
	}, nil
}

func (a *fakeAgentImpl) NewSession(_ context.Context, req sdk.NewSessionRequest) (sdk.NewSessionResponse, error) {
	var got []string
	for _, m := range req.McpServers {
		switch {
		case m.Stdio != nil:
			entry := m.Stdio.Name + "=" + m.Stdio.Command + " " + strings.Join(m.Stdio.Args, " ")
			for _, e := range m.Stdio.Env {
				entry += " " + e.Name + "=" + e.Value
			}
			got = append(got, entry)
		case m.Http != nil:
			got = append(got, m.Http.Name+"="+m.Http.Url)
		}
	}
	a.mu.Lock()
	a.mcp = got
	a.claudeCode = string(req.Meta["claudeCode"])
	a.system = ""
	if p := req.SystemPrompt; p != nil && p.Mode == sdk.SystemPromptModeAppend {
		var parts []string
		for _, c := range p.Content {
			if c.Text != nil {
				parts = append(parts, c.Text.Text)
			}
		}
		a.system = strings.Join(parts, "|")
	}
	a.mu.Unlock()
	// Commands come after the session exists, as a notification.
	go func() {
		time.Sleep(10 * time.Millisecond)
		a.update(sdk.SessionUpdate{AvailableCommandsUpdate: &sdk.SessionAvailableCommandsUpdate{SessionUpdate: "available_commands_update", AvailableCommands: []sdk.AvailableCommand{
			{Name: "review", Description: "Review the branch", Input: &sdk.AvailableCommandInput{Unstructured: &sdk.UnstructuredCommandInput{Hint: "what to look at"}}},
			{Name: "compact", Description: "Shorten the history"},
		}}})
	}()
	return sdk.NewSessionResponse{SessionId: "s1", ConfigOptions: fakeOptions("opus", false)}, nil
}

func (a *fakeAgentImpl) LoadSession(_ context.Context, req sdk.LoadSessionRequest) (sdk.LoadSessionResponse, error) {
	// What was said before, in two pieces as an agent sends a message with more than one block.
	a.update(sdk.UpdateUserMessageText("old "))
	a.update(sdk.UpdateUserMessageText("question"))
	// The answer with the agent's id for it, as it gave it live.
	answer, id := sdk.UpdateAgentMessageText("old history"), sdk.MessageId("a1")
	answer.AgentMessageChunk.MessageId = &id
	a.update(answer)
	// And what followed in the agent's own CLI.
	a.update(sdk.UpdateUserMessageText("later question"))
	a.update(sdk.UpdateAgentMessageText("later answer"))
	return sdk.LoadSessionResponse{}, nil
}

func (a *fakeAgentImpl) SetSessionConfigOption(_ context.Context, req sdk.SetSessionConfigOptionRequest) (sdk.SetSessionConfigOptionResponse, error) {
	if req.Boolean != nil {
		return sdk.SetSessionConfigOptionResponse{ConfigOptions: fakeOptions("opus", req.Boolean.Value)}, nil
	}
	return sdk.SetSessionConfigOptionResponse{ConfigOptions: fakeOptions(string(req.ValueId.Value), false)}, nil
}

func (a *fakeAgentImpl) Cancel(context.Context, sdk.CancelNotification) error {
	select {
	case a.cancelled <- struct{}{}:
	default:
	}
	return nil
}

func (a *fakeAgentImpl) HandleExtensionMethod(_ context.Context, method string, params json.RawMessage) (any, error) {
	if method == "_inaba/echo" {
		return params, nil
	}
	return nil, sdk.NewMethodNotFound(method)
}

func (a *fakeAgentImpl) Prompt(ctx context.Context, req sdk.PromptRequest) (sdk.PromptResponse, error) {
	first := ""
	if len(req.Prompt) > 0 && req.Prompt[0].Text != nil {
		first = req.Prompt[0].Text.Text
	}
	done := sdk.PromptResponse{StopReason: sdk.StopReasonEndTurn}
	switch first {
	case "edit":
		// Stands in for an agent changing files; it runs in the session's folder.
		_ = os.WriteFile("written-by-agent.txt", []byte("the agent was here\n"), 0o644)
		a.update(sdk.UpdateAgentMessageText("Wrote a file."))
		return done, nil
	case "flood":
		// A line longer than the SDK reads, and one after it for the client's relay to pass on.
		_, _ = os.Stdout.Write(append(bytes.Repeat([]byte("x"), 11<<20), '\n'))
		_, _ = os.Stdout.Write([]byte("{}\n"))
		return done, nil
	case "claude":
		a.mu.Lock()
		a.update(sdk.UpdateAgentMessageText("claude: " + a.claudeCode))
		a.mu.Unlock()
		return done, nil
	case "background":
		// A command sent to the background, as Claude Code records one in the session's transcript.
		dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "p")
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"bg1"}]},"toolUseResult":{"backgroundTaskId":"task7"}}`+"\n"), 0o600)
		a.update(sdk.UpdateToolCall("bg1", sdk.WithUpdateTitle("sleep 60"), sdk.WithUpdateKind(sdk.ToolKindExecute)))
		return done, nil
	case "hang":
		<-a.cancelled
		return sdk.PromptResponse{StopReason: sdk.StopReasonCancelled}, nil
	case "system":
		a.mu.Lock()
		a.update(sdk.UpdateAgentMessageText("system: " + a.system))
		a.mu.Unlock()
		return done, nil
	case "mcp":
		a.mu.Lock()
		a.update(sdk.UpdateAgentMessageText("mcp: " + strings.Join(a.mcp, "; ")))
		a.mu.Unlock()
		return done, nil
	case "ask":
		// Asks as the Claude adapter asks AskUserQuestion, and says what came back.
		if !a.forms {
			a.update(sdk.UpdateAgentMessageText("no forms"))
			return done, nil
		}
		var form sdk.CreateElicitationForm
		if err := json.Unmarshal([]byte(`{"mode":"form","sessionId":"s1","message":"Which one?","requestedSchema":{"type":"object","properties":{"question_0":{"type":"string","oneOf":[{"const":"A","title":"A"},{"const":"B","title":"B"}]},"question_0_custom":{"type":"string","title":"Other"}}}}`), &form); err != nil {
			return sdk.PromptResponse{}, err
		}
		for _, want := range []string{"accept", "decline", "cancel"} {
			res, err := a.conn.CreateElicitation(ctx, sdk.CreateElicitationRequest{Form: &form})
			if err != nil {
				return sdk.PromptResponse{}, err
			}
			got, _ := json.Marshal(res)
			a.update(sdk.UpdateAgentMessageText(want + "=" + string(got) + ";"))
		}
		return done, nil
	case "extras":
		// Several plans by id, one written as text and one taken down, a notice, and a page to open.
		desc := "about to run out"
		a.update(sdk.SessionUpdate{PlanUpdate: &sdk.SessionPlanUpdate{SessionUpdate: "plan_update", Plan: sdk.PlanUpdateContent{Items: &sdk.PlanUpdateContentItems{Type: "items", PlanId: "plan", Entries: []sdk.PlanEntry{{Content: "one", Priority: sdk.PlanEntryPriorityHigh, Status: sdk.PlanEntryStatusPending}}}}}})
		a.update(sdk.SessionUpdate{PlanUpdate: &sdk.SessionPlanUpdate{SessionUpdate: "plan_update", Plan: sdk.PlanUpdateContent{Markdown: &sdk.PlanUpdateContentMarkdown{Type: "markdown", PlanId: "approved", Content: "# Do it"}}}})
		a.update(sdk.SessionUpdate{PlanRemoved: &sdk.SessionUpdatePlanRemoved{SessionUpdate: "plan_removed", PlanId: "plan"}})
		a.update(sdk.SessionUpdate{Notice: &sdk.SessionUpdateNotice{SessionUpdate: "notice", Severity: sdk.NoticeSeverityWarning, Title: "Limit", Description: &desc}})
		res, err := a.conn.CreateElicitation(ctx, sdk.CreateElicitationRequest{Url: &sdk.CreateElicitationUrl{Mode: "url", ElicitationId: "e1", Message: "Sign in", Url: "https://example.com/auth", Session: &sdk.ElicitationSessionScope{SessionId: "s1"}}})
		if err != nil {
			return sdk.PromptResponse{}, err
		}
		got, _ := json.Marshal(res)
		a.update(sdk.UpdateAgentMessageText(string(got)))
		return done, nil
	case "plan":
		step := func(first, second sdk.PlanEntryStatus) {
			a.update(sdk.UpdatePlan(
				sdk.PlanEntry{Content: "Read the code", Priority: sdk.PlanEntryPriorityHigh, Status: first},
				sdk.PlanEntry{Content: "Write the fix", Priority: sdk.PlanEntryPriorityMedium, Status: second},
			))
		}
		step(sdk.PlanEntryStatusInProgress, sdk.PlanEntryStatusPending)
		time.Sleep(300 * time.Millisecond)
		step(sdk.PlanEntryStatusCompleted, sdk.PlanEntryStatusInProgress)
		time.Sleep(300 * time.Millisecond)
		step(sdk.PlanEntryStatusCompleted, sdk.PlanEntryStatusCompleted)
		a.update(sdk.UpdateAgentMessageText("Planned and done."))
		cached := int64(7)
		done.Usage = &sdk.Usage{InputTokens: 120, OutputTokens: 30, TotalTokens: 157, CachedReadTokens: &cached}
		return done, nil
	case "look":
		// Says what it got besides the text, and how full its context is.
		var got []string
		for _, b := range req.Prompt[1:] {
			switch {
			case b.Image != nil:
				got = append(got, "image:"+b.Image.MimeType+b.Image.Data)
			case b.ResourceLink != nil:
				got = append(got, "resource_link:"+b.ResourceLink.Uri)
			}
		}
		a.update(sdk.SessionUpdate{UsageUpdate: &sdk.SessionUsageUpdate{SessionUpdate: "usage_update", Used: 1200, Size: 200000, Cost: &sdk.Cost{Amount: 0.25, Currency: "USD"}}})
		a.update(sdk.UpdateAgentMessageText(strings.Join(got, " ")))
		return done, nil
	}
	a.update(sdk.UpdateAgentMessageText("hello"))
	a.update(sdk.StartToolCall("t1", "Run ls", sdk.WithStartKind(sdk.ToolKindExecute), sdk.WithStartStatus(sdk.ToolCallStatusPending)))
	perm, err := a.conn.RequestPermission(ctx, sdk.RequestPermissionRequest{
		SessionId: "s1",
		ToolCall:  sdk.ToolCallUpdate{ToolCallId: "t1", Title: sdk.PatchSet("Run ls")},
		Options:   []sdk.PermissionOption{{OptionId: "yes", Name: "Allow", Kind: sdk.PermissionOptionKindAllowOnce}},
	})
	if err != nil {
		return sdk.PromptResponse{}, err
	}
	answer := "cancelled:"
	if perm.Outcome.Selected != nil {
		answer = "selected:" + string(perm.Outcome.Selected.OptionId)
	}
	a.update(sdk.UpdateAgentMessageText(answer))
	// An update inaba has no event of its own for.
	a.update(sdk.UpdateUserMessageText("echoed back"))
	return done, nil
}

func (a *fakeAgentImpl) Authenticate(context.Context, sdk.AuthenticateRequest) (sdk.AuthenticateResponse, error) {
	return sdk.AuthenticateResponse{}, nil
}
func (a *fakeAgentImpl) Logout(context.Context, sdk.LogoutRequest) (sdk.LogoutResponse, error) {
	return sdk.LogoutResponse{}, nil
}
func (a *fakeAgentImpl) CloseSession(context.Context, sdk.CloseSessionRequest) (sdk.CloseSessionResponse, error) {
	return sdk.CloseSessionResponse{}, nil
}
func (a *fakeAgentImpl) DeleteSession(context.Context, sdk.DeleteSessionRequest) (sdk.DeleteSessionResponse, error) {
	return sdk.DeleteSessionResponse{}, nil
}
func (a *fakeAgentImpl) ListSessions(_ context.Context, req sdk.ListSessionsRequest) (sdk.ListSessionsResponse, error) {
	cwd := ""
	if req.Cwd != nil {
		cwd = *req.Cwd
	}
	// Two pages, oldest first, so the client is seen to follow the cursor and sort.
	if req.Cursor == nil {
		next := "2"
		return sdk.ListSessionsResponse{NextCursor: &next, Sessions: []sdk.SessionInfo{{SessionId: "s-old", Cwd: cwd, Title: ptrTo("Fix the build"), UpdatedAt: ptrTo("2026-11-01T10:00:00Z")}}}, nil
	}
	return sdk.ListSessionsResponse{Sessions: []sdk.SessionInfo{{SessionId: "s-new", Cwd: cwd, UpdatedAt: ptrTo("2026-11-20T10:00:00Z")}}}, nil
}

func ptrTo[T any](v T) *T { return &v }
func (a *fakeAgentImpl) ResumeSession(context.Context, sdk.ResumeSessionRequest) (sdk.ResumeSessionResponse, error) {
	return sdk.ResumeSessionResponse{}, sdk.NewMethodNotFound("session/resume")
}
func (a *fakeAgentImpl) SetSessionMode(context.Context, sdk.SetSessionModeRequest) (sdk.SetSessionModeResponse, error) {
	return sdk.SetSessionModeResponse{}, sdk.NewMethodNotFound("session/set_mode")
}
