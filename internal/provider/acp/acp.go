// Package acp drives any agent that speaks the Agent Client Protocol on stdio, through
// github.com/coder/acp-go-sdk.
package acp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	sdk "github.com/coder/acp-go-sdk"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"google.golang.org/protobuf/types/known/structpb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/mcpbridge"
	"github.com/Alex4386/inaba/internal/proc"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/workflow"
	"github.com/Alex4386/inaba/pkg/provider"
)

type Provider struct {
	Name string
	// Command starts the agent in ACP mode.
	Command []string
	// Terminal starts the agent's interactive CLI; empty disables terminal mode.
	Terminal []string
	// TerminalResume continues a session interactively. "{session}" is replaced with
	// the native session id. Falls back to Terminal when empty.
	TerminalResume []string
	Env            []string
	// NoPromptSuggestions leaves the prompt suggestions capability out, so the agent predicts no next prompt.
	NoPromptSuggestions bool

	mu sync.Mutex
	// version is the ACP version the agent speaks, learnt at its first start (connect): 0 until then.
	version int
}

func (p *Provider) ID() string { return p.Name }

func (p *Provider) TerminalEnv() []string { return p.Env }

func (p *Provider) TerminalCommand(nativeSessionID string) []string {
	if nativeSessionID == "" || len(p.TerminalResume) == 0 {
		return p.Terminal
	}
	argv := make([]string, len(p.TerminalResume))
	for i, a := range p.TerminalResume {
		argv[i] = strings.ReplaceAll(a, "{session}", nativeSessionID)
	}
	return argv
}

type session struct {
	// began is when the agent's process started: background agents that wrote nothing since died with an earlier one.
	began time.Time
	// noSuggestions is the provider's NoPromptSuggestions, for initialize.
	noSuggestions bool
	cmd           *exec.Cmd
	group         *proc.Group
	stdin         io.WriteCloser
	conn          *sdk.ClientSideConnection
	// v2 is the session's ACP v2 side (v2.go), nil for an agent spoken to in v1.
	v2 *v2state
	// What the agent said of itself and what it can do, in v1.
	init1 sdk.InitializeResponse
	emit  provider.Emit
	id    sdk.SessionId

	mu sync.Mutex
	// Loading a session replays its history as updates the event log already holds.
	replaying bool
	// Loading one to bring in what it holds gathers its replay in replay, to be gone through once whole
	// (bringIn), as only then is it known where it parts from what the thread has.
	importing bool
	replay    []sdk.SessionUpdate
	// The session was opened as a fork of Config.ForkSessionID (v2 only).
	forked bool
	// The agent's id for the message the last text was part of, put on the first piece of each.
	textID  string
	pending map[string]chan answer
	// modes is set for an agent that offers session modes but no config options.
	modes *sdk.SessionModeState
	// booleans are the config options that are on/off switches, by id.
	booleans map[string]bool
	// The agent takes images in prompts.
	images bool
	// What the last turn used, as its PromptResponse said.
	turnUsage *inabav1.TurnUsage
	// The tool calls known to start a background workflow, and whether its agents are watched yet.
	watching map[string]bool
	// workflowCalls are the calls of the Workflow tool, by their first update, whose progress card v2 leaves out.
	workflowCalls map[string]bool
	// workflows are the agents of each watched workflow as they last stood, by its call.
	workflows map[string][]*inabav1.WorkflowAgent
	// over are the calls whose background task the transcript says ended (its task-notification), a workflow's included.
	over map[string]bool
	// The tool calls whose background task (a command, a subagent) is waited on, in v1.
	background map[string]bool
	// calls are this session's tool calls, by id, with their latest titles; acted those whose launch was taken up.
	calls map[string]string
	acted map[string]bool
	// root is Claude Code's config folder as the agent's process has it; files the session's transcript, read
	// for what its calls launched (background.go); nudged has it read now.
	root   string
	files  *workflow.Index
	nudged chan struct{}
	// What each tool call is for, as its input described it, for a task it starts.
	described map[string]string
	// The id Claude Code gave the background task each tool call started, a workflow's included, to stop it by.
	tasks map[string]string
	// The summaries of compactions in progress, as their chunks came, by id.
	summaries map[sdk.CompactionId]string

	// closed is closed with the session, ending what watches for it.
	closed    chan struct{}
	closeOnce sync.Once
}

func (p *Provider) Open(ctx context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	s, err := p.connect(ctx, cfg.Cwd, emit, cfg.Env...)
	if err != nil {
		return nil, err
	}
	if s.v2 != nil {
		if err := s.start2(ctx, cfg); err != nil {
			s.Close()
			return nil, err
		}
		go s.watchTranscript(s.root)
		return &session2{s}, nil
	}
	if err := s.start(ctx, cfg); err != nil {
		s.Close()
		return nil, err
	}
	go s.watchTranscript(s.root)
	return s, nil
}

// AgentRecords reads a closed session's background agents from Claude Code's files, as the agent's process
// would find them: with the host's environment, then the provider's, then the session's (provider.AgentRecords).
// Another agent's session has none there, and gives none.
func (p *Provider) AgentRecords(cfg provider.Config) provider.AgentReader {
	env := append(append(os.Environ(), p.Env...), cfg.Env...)
	if x := workflow.NewIndex(workflow.Root(env, cfg.Cwd), cfg.NativeSessionID); x != nil {
		return x
	}
	return nil
}

// Check starts the agent and introduces itself, without opening a session, to learn
// whether it runs and what it says it is.
func (p *Provider) Check(ctx context.Context) (provider.Check, error) {
	s, err := p.connect(ctx, os.TempDir(), func(*inabav1.Event) {})
	if err != nil {
		return provider.Check{}, err
	}
	defer s.Close()
	info := s.init1.AgentInfo
	if s.v2 != nil {
		info = s.v2.init.Info
	}
	var c provider.Check
	if info != nil {
		c.Name, c.Version = info.Name, info.Version
	}
	return c, nil
}

// connect starts the agent in dir and introduces inaba to it: in ACP v2 when the agent speaks it, in v1
// otherwise. Which one it speaks is learnt at its first start and kept: an agent without v2 is started
// again in v1 that once, as it read the v2 introduction and so did not get v1's capabilities. One that fails
// v2's introduction for another reason fails this start, and is tried in v2 again next time.
func (p *Provider) connect(ctx context.Context, dir string, emit provider.Emit, env ...string) (*session, error) {
	p.mu.Lock()
	version := p.version
	p.mu.Unlock()
	if version != 1 {
		s, out, err := p.spawn(dir, emit, env...)
		if err != nil {
			return nil, err
		}
		v1, err := s.handshake2(ctx, out)
		if err == nil {
			p.setVersion(2)
			return s, nil
		}
		s.Close()
		if !v1 || ctx.Err() != nil {
			return nil, fmt.Errorf("acp: initialize: %w", err)
		}
	}
	s, out, err := p.spawn(dir, emit, env...)
	if err != nil {
		return nil, err
	}
	s.connect1(out)
	if _, err := s.initialize(ctx); err != nil {
		s.Close()
		return nil, err
	}
	// It speaks v1, whatever it made of v2's introduction.
	p.setVersion(1)
	return s, nil
}

func (p *Provider) setVersion(v int) {
	p.mu.Lock()
	p.version = v
	p.mu.Unlock()
}

// spawn starts the agent's process in dir, with env on top of the host's and the provider's, and gives its
// output, not yet connected.
func (p *Provider) spawn(dir string, emit provider.Emit, env ...string) (*session, io.Reader, error) {
	if len(p.Command) == 0 {
		return nil, nil, errors.New("acp: no command configured")
	}
	cmd := exec.Command(p.Command[0], p.Command[1:]...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), p.Env...), env...)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	// A group of its own, so Close also reaches children a launcher such as npx spawns.
	group, err := proc.Start(cmd)
	if err != nil {
		return nil, nil, fmt.Errorf("acp: start %s: %w", p.Command[0], err)
	}
	s := &session{began: time.Now(), noSuggestions: p.NoPromptSuggestions, cmd: cmd, group: group, stdin: stdin, emit: emit, pending: map[string]chan answer{}, booleans: map[string]bool{}, watching: map[string]bool{}, summaries: map[sdk.CompactionId]string{}, closed: make(chan struct{}),
		root: workflow.Root(cmd.Env, dir), nudged: make(chan struct{}, 1)}
	return s, stdout, nil
}

// connect1 connects the session to the agent's output in ACP v1.
func (s *session) connect1(stdout io.Reader) {
	out := s.updatesOut(stdout)
	s.conn = sdk.NewClientSideConnection(client{s}, s.stdin, out)
	// The SDK stops reading for good on a line too long for it; the relay must not block writing to it.
	go func() { <-s.conn.Done(); out.CloseWithError(io.ErrClosedPipe) }()
}

func (s *session) initialize(ctx context.Context) (sdk.InitializeResponse, error) {
	init, err := s.conn.Initialize(ctx, sdk.InitializeRequest{
		ProtocolVersion: sdk.ProtocolVersionNumber,
		// No client-side fs or terminals: the agent uses its own tools.
		ClientCapabilities: sdk.ClientCapabilities{
			// On/off session options are sent only to clients that say they show them.
			// Notices and prompt suggestions get events of their own.
			Session: &sdk.ClientSessionCapabilities{
				ConfigOptions:     &sdk.SessionConfigOptionsCapabilities{Boolean: &sdk.BooleanConfigOptionCapabilities{}},
				Notices:           &sdk.NoticeCapabilities{},
				PromptSuggestions: suggestionsCapability(s.noSuggestions),
				// The agent compacting its context gets updates of its own, rather than a tool call.
				Compaction: &sdk.CompactionCapabilities{},
			},
			// Forms the agent asks the person to fill in, such as Claude's AskUserQuestion, and
			// pages to open, such as an MCP server's sign-in.
			Elicitation: &sdk.ElicitationCapabilities{Form: &sdk.ElicitationFormCapabilities{}, Url: &sdk.ElicitationUrlCapabilities{}},
			// Several plans by id, such as each subagent's checklist and the approved plan.
			Plan: &sdk.PlanCapabilities{},
		},
		ClientInfo: &sdk.Implementation{Name: "inaba", Version: "0"},
	})
	if err != nil {
		return init, fmt.Errorf("acp: initialize: %w", err)
	}
	s.init1 = init
	return init, nil
}

func (s *session) start(ctx context.Context, cfg provider.Config) error {
	init := s.init1
	s.images = init.AgentCapabilities.PromptCapabilities.Image
	servers := mcpServers(cfg.MCPServers, init.AgentCapabilities.McpCapabilities)
	// Only to an agent that takes instructions of the client's; others keep their own way.
	var instructions *sdk.SystemPrompt
	if init.AgentCapabilities.SessionCapabilities.SystemPrompt != nil {
		instructions = systemPrompt(cfg.Language, cfg.Instructions)
	}

	if cfg.Replay && !init.AgentCapabilities.LoadSession {
		return errors.New("acp: this agent cannot take up its sessions")
	}
	if cfg.NativeSessionID != "" && init.AgentCapabilities.LoadSession {
		s.mu.Lock()
		bring := cfg.Replay || cfg.CatchUp
		s.replaying, s.importing, s.replay = !bring, bring, nil
		s.mu.Unlock()
		loaded, err := s.conn.LoadSession(ctx, sdk.LoadSessionRequest{Meta: sessionMeta(), SessionId: sdk.SessionId(cfg.NativeSessionID), Cwd: cfg.Cwd, McpServers: servers, SystemPrompt: instructions})
		s.mu.Lock()
		replay := s.replay
		s.replaying, s.importing, s.replay = false, false, nil
		s.mu.Unlock()
		if err == nil {
			s.mu.Lock()
			s.id = sdk.SessionId(cfg.NativeSessionID)
			s.mu.Unlock()
			if bring {
				s.bringIn(cfg, replay)
			}
			s.setup(loaded.ConfigOptions, loaded.Modes)
			return nil
		}
		var rpcErr *sdk.RequestError
		// Taking it up was the point: a new session in its place would be a different conversation.
		if !errors.As(err, &rpcErr) || cfg.Replay {
			return fmt.Errorf("acp: session/load: %w", err)
		}
		// The agent no longer has the session; continue in a new one.
	}
	created, err := s.conn.NewSession(ctx, sdk.NewSessionRequest{Meta: sessionMeta(), Cwd: cfg.Cwd, McpServers: servers, SystemPrompt: instructions})
	if err != nil {
		return fmt.Errorf("acp: session/new: %w", err)
	}
	// Under mu: onUpdate, on the relay's goroutine, reads it.
	s.mu.Lock()
	s.id = created.SessionId
	s.mu.Unlock()
	s.setup(created.ConfigOptions, created.Modes)
	return nil
}

// sessionMeta asks Claude Code to spare its background subagents when a turn is stopped, as it does its
// commands: stopping the turn then stops only the turn, and stopping the background work too ends the agent's
// process (the host's Interrupt with background). In v1 its workflows still end with the turn, as the adapter
// stops them for a client that cannot stop one itself; v2 has the option on already. Other agents ignore what
// is not theirs in _meta.
func sessionMeta() sdk.Meta {
	return sdk.Meta{"claudeCode": json.RawMessage(`{"options":{"perTaskStopAffordance":true}}`)}
}

// systemPrompt is what an agent is told on top of its own instructions: the language it talks to
// people in, then the instructions of the host's modules; nil for neither.
func systemPrompt(tag, instructions string) *sdk.SystemPrompt {
	var content []sdk.ContentBlock
	if text := languagePrompt(tag); text != "" {
		content = append(content, sdk.TextBlock(text))
	}
	if instructions != "" {
		content = append(content, sdk.TextBlock(instructions))
	}
	if len(content) == 0 {
		return nil
	}
	return &sdk.SystemPrompt{Mode: sdk.SystemPromptModeAppend, Content: content}
}

// languagePrompt is what an agent is told of the language it talks to people in; empty for
// none. What it writes for the project itself follows the project.
func languagePrompt(tag string) string {
	if tag == "" {
		return ""
	}
	name := tag
	if t, err := language.Parse(tag); err == nil {
		if n := display.English.Tags().Name(t); n != "" {
			name = n + " (" + tag + ")"
		}
	}
	return "Talk to the user in " + name + ": your replies, questions, plans and the titles you give this session, " +
		"unless they ask for another language. Code, comments, commit messages and other files follow the project's own conventions."
}

// MCPBridge is the command that serves an HTTP MCP server on stdio, given its address
// as the last argument and its headers in mcpbridge.HeadersEnv: for agents that only
// start MCP servers as commands. Without it, such agents do without HTTP servers.
var MCPBridge []string

// mcpServers says the MCP servers in ACP's terms. One reached over HTTP goes through
// MCPBridge to an agent that cannot reach one that way.
func mcpServers(servers []provider.MCPServer, can sdk.McpCapabilities) []sdk.McpServer {
	out := []sdk.McpServer{}
	for _, m := range servers {
		if m.URL != "" && !can.Http {
			if len(MCPBridge) == 0 {
				slog.Warn("the agent cannot use MCP servers over HTTP; leaving one out", "server", m.Name)
				continue
			}
			headers, _ := json.Marshal(m.Headers)
			bridged := provider.MCPServer{Name: m.Name, Command: MCPBridge[0], Args: append(append([]string{}, MCPBridge[1:]...), m.URL)}
			if len(m.Headers) > 0 {
				bridged.Env = map[string]string{mcpbridge.HeadersEnv: string(headers)}
			}
			m = bridged
		}
		if m.URL != "" {
			headers := []sdk.HttpHeader{}
			for _, k := range sortedKeys(m.Headers) {
				headers = append(headers, sdk.HttpHeader{Name: k, Value: m.Headers[k]})
			}
			out = append(out, sdk.McpServer{Http: &sdk.McpServerHttpInline{Type: "http", Name: m.Name, Url: m.URL, Headers: headers}})
			continue
		}
		env := []sdk.EnvVariable{}
		for _, k := range sortedKeys(m.Env) {
			env = append(env, sdk.EnvVariable{Name: k, Value: m.Env[k]})
		}
		out = append(out, sdk.McpServer{Stdio: &sdk.McpServerStdio{Name: m.Name, Command: m.Command, Args: append([]string{}, m.Args...), Env: env}})
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Sessions lists the sessions the agent keeps for cwd, newest first, for a thread to take one up.
func (p *Provider) Sessions(ctx context.Context, cwd string) ([]provider.NativeSession, error) {
	s, err := p.connect(ctx, cwd, func(*inabav1.Event) {})
	if err != nil {
		return nil, err
	}
	defer s.Close()
	list := s.conn.ListSessions
	if s.v2 != nil {
		// v2's baseline, which any agent with sessions serves.
		if !has(s.v2.init.Capabilities.Session) {
			return nil, provider.ErrNoSessionList
		}
		list = func(ctx context.Context, req sdk.ListSessionsRequest) (sdk.ListSessionsResponse, error) {
			return sdk.SendRequest[sdk.ListSessionsResponse](s.v2.conn, ctx, "session/list", req)
		}
	} else if s.init1.AgentCapabilities.SessionCapabilities.List == nil {
		return nil, provider.ErrNoSessionList
	}
	var out []provider.NativeSession
	var cursor *string
	// shortcut: at most 20 pages; an agent with more sessions in one folder shows its newest.
	for range 20 {
		res, err := list(ctx, sdk.ListSessionsRequest{Cwd: &cwd, Cursor: cursor})
		if err != nil {
			return nil, fmt.Errorf("acp: session/list: %w", err)
		}
		for _, si := range res.Sessions {
			ns := provider.NativeSession{ID: string(si.SessionId), Cwd: si.Cwd}
			if si.Title != nil {
				ns.Title = *si.Title
			}
			if si.UpdatedAt != nil {
				ns.UpdatedAt, _ = time.Parse(time.RFC3339, *si.UpdatedAt)
			}
			out = append(out, ns)
		}
		if res.NextCursor == nil || *res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	slices.SortStableFunc(out, func(a, b provider.NativeSession) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return out, nil
}

func (s *session) NativeSessionID() string { return string(s.id) }

func (s *session) Forked() bool { return s.forked }

func (s *session) Prompt(ctx context.Context, p provider.Prompt) (string, error) {
	blocks, err := s.promptBlocks(p)
	if err != nil {
		return "", err
	}
	res, err := s.conn.Prompt(ctx, sdk.PromptRequest{SessionId: s.id, Prompt: blocks})
	s.cancelPending()
	s.mu.Lock()
	s.turnUsage = turnUsage(res.Usage)
	s.mu.Unlock()
	var rpcErr *sdk.RequestError
	if errors.As(err, &rpcErr) {
		return "", &provider.TurnError{Err: err}
	}
	return string(res.StopReason), err
}

// promptBlocks is the person's message as the agent takes it.
func (s *session) promptBlocks(p provider.Prompt) ([]sdk.ContentBlock, error) {
	if len(p.Images) > 0 && !s.images {
		return nil, &provider.TurnError{Err: errors.New("this agent does not take images")}
	}
	blocks := []sdk.ContentBlock{sdk.TextBlock(p.Text)}
	for _, img := range p.Images {
		blocks = append(blocks, sdk.ImageBlock(base64.StdEncoding.EncodeToString(img.Data), img.MimeType))
	}
	// Every agent must take links to files; it reads them with its own tools.
	for _, f := range p.Files {
		blocks = append(blocks, sdk.ResourceLinkBlock(filepath.Base(f), fileURI(f)))
	}
	return blocks, nil
}

func (s *session) LastTurnUsage() *inabav1.TurnUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turnUsage
}

// turnUsage converts the token counts a PromptResponse may carry. The field is unstable
// in ACP; its doc says it is this turn's usage, which is how inaba sums it.
func turnUsage(u *sdk.Usage) *inabav1.TurnUsage {
	if u == nil {
		return nil
	}
	n := func(v int64) uint64 { return uint64(max(0, v)) }
	p := func(v *int64) uint64 {
		if v == nil {
			return 0
		}
		return n(*v)
	}
	return &inabav1.TurnUsage{InputTokens: n(u.InputTokens), OutputTokens: n(u.OutputTokens), TotalTokens: n(u.TotalTokens),
		CachedReadTokens: p(u.CachedReadTokens), CachedWriteTokens: p(u.CachedWriteTokens), ThoughtTokens: p(u.ThoughtTokens)}
}

func (s *session) Interrupt(ctx context.Context) error {
	// ACP requires pending permission requests to be answered as cancelled.
	s.cancelPending()
	return s.conn.Cancel(ctx, sdk.CancelNotification{SessionId: s.id})
}

func (s *session) cancelPending() {
	s.mu.Lock()
	pending := s.pending
	s.pending = map[string]chan answer{}
	s.mu.Unlock()
	for _, ch := range pending {
		ch <- answer{}
	}
}

// answer is how the person answered a request: the option picked, and for a form what it was filled in with.
type answer struct {
	option  string
	content *structpb.Struct
}

func (s *session) Respond(ctx context.Context, requestID, optionID string) error {
	return s.AnswerForm(ctx, requestID, optionID, nil)
}

// AnswerForm answers a FormRequest, or with no content any request, as Respond does.
func (s *session) AnswerForm(_ context.Context, requestID, optionID string, content *structpb.Struct) error {
	s.mu.Lock()
	ch := s.pending[requestID]
	delete(s.pending, requestID)
	s.mu.Unlock()
	if ch == nil {
		return fmt.Errorf("acp: no pending request %q", requestID)
	}
	ch <- answer{optionID, content}
	return nil
}

// Raw sends one of the agent's extension methods, whose names start with "_". The
// protocol's own methods are what inaba's calls already send.
func (s *session) Raw(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if !strings.HasPrefix(method, "_") {
		return nil, fmt.Errorf("acp: only extension methods, named with a leading _, pass through; %s is ACP's own", method)
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	return s.conn.CallExtension(ctx, method, params)
}

func (s *session) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	s.group.Ask(s.stdin)
	defer time.AfterFunc(3*time.Second, s.group.Kill).Stop()
	_ = s.cmd.Wait()
	s.group.Release()
	return nil
}

// fileURI names a file on this machine, C:\x as file:///C:/x.
func fileURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// describesSession tells updates about the session from ones that replay its history.
func describesSession(u sdk.SessionUpdate) bool {
	return u.ConfigOptionUpdate != nil || u.CurrentModeUpdate != nil || u.AvailableCommandsUpdate != nil || u.UsageUpdate != nil
}

func (s *session) onUpdate(u sdk.SessionUpdate) {
	s.mu.Lock()
	if s.importing {
		s.replay = append(s.replay, u)
		s.mu.Unlock()
		return
	}
	replaying, id := s.replaying, s.id
	s.mu.Unlock()
	// A replay repeats the conversation the event log already holds; what the session
	// offers and how full it is are news all the same.
	if replaying && !describesSession(u) {
		return
	}
	text := func(kind inabav1.TextDelta_Kind, c sdk.ContentBlock, messageId *sdk.MessageId) {
		if c.Text == nil {
			return
		}
		d := &inabav1.TextDelta{Kind: kind, Text: c.Text.Text}
		s.mu.Lock()
		if id := messageID(messageId); id != s.textID {
			d.MessageId, s.textID = id, id
		}
		s.mu.Unlock()
		s.emit(&inabav1.Event{Payload: &inabav1.Event_TextDelta{TextDelta: d}})
	}
	switch {
	case u.AgentMessageChunk != nil:
		text(inabav1.TextDelta_KIND_MESSAGE, u.AgentMessageChunk.Content, u.AgentMessageChunk.MessageId)
	case u.AgentThoughtChunk != nil:
		text(inabav1.TextDelta_KIND_THOUGHT, u.AgentThoughtChunk.Content, u.AgentThoughtChunk.MessageId)
	case u.ToolCall != nil:
		t := u.ToolCall
		s.noteDescription(string(t.ToolCallId), t.RawInput)
		out, images := toolOutput(t.Content, t.RawOutput)
		s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{
			Id: string(t.ToolCallId), Title: t.Title, Kind: string(t.Kind), Status: string(t.Status), Raw: rawValue(u),
			Input: toolInput(t.RawInput), Output: out, Images: images,
		}}})
		s.seeCall(string(t.ToolCallId), t.Title)
	case u.ToolCallUpdate != nil:
		t := u.ToolCallUpdate
		title, _ := t.Title.Value()
		kind, _ := t.Kind.Value()
		status, _ := t.Status.Value()
		input, _ := t.RawInput.Value()
		content, _ := t.Content.Value()
		output, _ := t.RawOutput.Value()
		out, images := toolOutput(content, output)
		s.noteDescription(string(t.ToolCallId), input)
		s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{
			Id: string(t.ToolCallId), Title: title, Kind: string(kind), Status: string(status), Raw: rawValue(u),
			Input: toolInput(input), Output: out, Images: images,
		}}})
		s.seeCall(string(t.ToolCallId), title)
	case u.Plan != nil:
		s.emit(&inabav1.Event{Payload: &inabav1.Event_Plan{Plan: &inabav1.Plan{Entries: planEntries(u.Plan.Entries)}}})
	case u.PlanUpdate != nil:
		plan := &inabav1.Plan{}
		switch c := u.PlanUpdate.Plan; {
		case c.Items != nil:
			plan.Id, plan.Entries = string(c.Items.PlanId), planEntries(c.Items.Entries)
		case c.Markdown != nil:
			plan.Id, plan.Markdown = string(c.Markdown.PlanId), c.Markdown.Content
		}
		s.emit(&inabav1.Event{Payload: &inabav1.Event_Plan{Plan: plan}})
	case u.PlanRemoved != nil:
		s.emit(&inabav1.Event{Payload: &inabav1.Event_Plan{Plan: &inabav1.Plan{Id: string(u.PlanRemoved.PlanId), Removed: true}}})
	case u.CompactionSummaryChunk != nil:
		c := u.CompactionSummaryChunk
		if c.Content.Text != nil {
			s.mu.Lock()
			s.summaries[c.CompactionId] += c.Content.Text.Text
			s.mu.Unlock()
		}
	case u.CompactionUpdate != nil:
		c := u.CompactionUpdate
		ev := &inabav1.Compaction{Id: string(c.CompactionId), Status: string(c.Status)}
		ev.Error, _ = c.Error.Value()
		if c.Status != sdk.CompactionStatusInProgress {
			// The summary comes whole with the end, or only as the chunks before it.
			s.mu.Lock()
			ev.Summary = s.summaries[c.CompactionId]
			delete(s.summaries, c.CompactionId)
			s.mu.Unlock()
			if blocks, ok := c.Summary.Value(); ok {
				var text strings.Builder
				for _, b := range blocks {
					if b.Text != nil {
						text.WriteString(b.Text.Text)
					}
				}
				ev.Summary = text.String()
			}
		}
		s.emit(&inabav1.Event{Payload: &inabav1.Event_Compaction{Compaction: ev}})
	case u.Notice != nil:
		n := &inabav1.Notice{Severity: string(u.Notice.Severity), Title: u.Notice.Title}
		if u.Notice.Description != nil {
			n.Description = *u.Notice.Description
		}
		s.emit(&inabav1.Event{Payload: &inabav1.Event_Notice{Notice: n}})
	case u.AvailableCommandsUpdate != nil:
		ev := &inabav1.CommandsChanged{Commands: []*inabav1.Command{}}
		for _, c := range u.AvailableCommandsUpdate.AvailableCommands {
			cmd := &inabav1.Command{Name: c.Name, Description: c.Description}
			if c.Input != nil && c.Input.Unstructured != nil {
				cmd.Hint = c.Input.Unstructured.Hint
			}
			ev.Commands = append(ev.Commands, cmd)
		}
		s.emit(&inabav1.Event{Payload: &inabav1.Event_CommandsChanged{CommandsChanged: ev}})
	case u.UsageUpdate != nil:
		usage := &inabav1.Usage{Used: uint64(max(0, u.UsageUpdate.Used)), Size: uint64(max(0, u.UsageUpdate.Size))}
		if c := u.UsageUpdate.Cost; c != nil {
			usage.Cost, usage.Currency = c.Amount, c.Currency
		}
		s.emit(&inabav1.Event{Payload: &inabav1.Event_UsageChanged{UsageChanged: &inabav1.UsageChanged{Usage: usage}}})
	case u.ConfigOptionUpdate != nil:
		s.reportConfig(u.ConfigOptionUpdate.ConfigOptions)
	case u.CurrentModeUpdate != nil:
		s.reportMode(string(u.CurrentModeUpdate.CurrentModeId))
	case u.SessionInfoUpdate != nil:
		// The agent's name for the session; what else it says of itself is not news here.
		if title, ok := u.SessionInfoUpdate.Title.Value(); ok && strings.TrimSpace(title) != "" {
			s.emit(&inabav1.Event{Payload: &inabav1.Event_ThreadTitle{ThreadTitle: &inabav1.ThreadTitle{Title: title}}})
		}
	default:
		// Anything inaba has no event for still reaches clients.
		s.emit(&inabav1.Event{Payload: &inabav1.Event_Raw{Raw: &inabav1.RawEvent{Method: "session/update", Params: rawValue(map[string]any{"sessionId": id, "update": u})}}})
	}
}

// rawValue is a value of the agent's as the JSON events carry.
func rawValue(v any) *structpb.Value {
	data, err := json.Marshal(v)
	if err != nil {
		return structpb.NewNullValue()
	}
	return provider.JSONValue(data)
}

// await registers a request the person answers with Respond, under a new id.
func (s *session) await() (string, chan answer) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	ch := make(chan answer, 1)
	s.mu.Lock()
	s.pending[id] = ch
	s.mu.Unlock()
	return id, ch
}

// withdraw forgets a request once its handler returns, answered or not, so a late answer finds none.
func (s *session) withdraw(id string) {
	s.mu.Lock()
	delete(s.pending, id)
	s.mu.Unlock()
}

func (s *session) onPermission(ctx context.Context, req sdk.RequestPermissionRequest) sdk.RequestPermissionResponse {
	title, _ := req.ToolCall.Title.Value()
	return s.askPermission(ctx, title, req.Options, rawValue(req))
}

// askPermission shows the agent's permission request to the person and answers what they picked, or cancelled.
func (s *session) askPermission(ctx context.Context, title string, options []sdk.PermissionOption, raw *structpb.Value) sdk.RequestPermissionResponse {
	id, ch := s.await()
	defer s.withdraw(id)

	ev := &inabav1.PermissionRequest{RequestId: id, Title: title, Raw: raw}
	for _, o := range options {
		ev.Options = append(ev.Options, &inabav1.PermissionRequest_Option{Id: string(o.OptionId), Name: o.Name, Kind: string(o.Kind)})
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_PermissionRequest{PermissionRequest: ev}})

	var option string
	select {
	case a := <-ch:
		option = a.option
	case <-ctx.Done():
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_PermissionResolved{PermissionResolved: &inabav1.PermissionResolved{RequestId: id, OptionId: option}}})
	if option == "" || !slices.ContainsFunc(options, func(o sdk.PermissionOption) bool { return string(o.OptionId) == option }) {
		return sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeCancelled()}
	}
	return sdk.RequestPermissionResponse{Outcome: sdk.NewRequestPermissionOutcomeSelected(sdk.PermissionOptionId(option))}
}

// onForm shows the agent's form to the person, as a FormRequest, and returns what they answered.
func (s *session) onForm(ctx context.Context, f sdk.CreateElicitationForm) (sdk.CreateElicitationResponse, error) {
	id, ch := s.await()
	defer s.withdraw(id)
	schema, err := structOf(f.RequestedSchema)
	if err != nil {
		return sdk.CreateElicitationResponse{}, err
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_FormRequest{FormRequest: &inabav1.FormRequest{RequestId: id, Message: f.Message, Schema: schema, ToolCallId: scopedCall(f.Session)}}})
	var a answer
	select {
	case a = <-ch:
	case <-ctx.Done():
	}
	resolved := &inabav1.PermissionResolved{RequestId: id, OptionId: a.option}
	var res sdk.CreateElicitationResponse
	switch a.option {
	case "accept":
		content := map[string]sdk.ElicitationContentValue{}
		if a.content != nil {
			// The person's answers are checked against the schema's kinds of value by the SDK's own decoding.
			data, err := a.content.MarshalJSON()
			if err == nil {
				err = json.Unmarshal(data, &content)
			}
			if err != nil {
				return sdk.CreateElicitationResponse{}, sdk.NewInvalidParams(fmt.Sprintf("the answers do not fit the form: %v", err))
			}
		}
		resolved.Content = a.content
		res.Accept = &sdk.CreateElicitationAccept{Action: "accept", Content: content}
	case "decline":
		res.Decline = &sdk.CreateElicitationDecline{Action: "decline"}
	default:
		resolved.OptionId = ""
		res.Cancel = &sdk.CreateElicitationCancel{Action: "cancel"}
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_PermissionResolved{PermissionResolved: resolved}})
	return res, nil
}

// suggestionsCapability says the client takes prompt suggestions, unless the provider turned
// them off: an agent predicts only for a client that does, and each costs it a request.
func suggestionsCapability(off bool) *sdk.PromptSuggestionsCapabilities {
	if off {
		return nil
	}
	return &sdk.PromptSuggestionsCapabilities{}
}

// scopedCall is the tool call an elicitation belongs to, or "".
func scopedCall(scope *sdk.ElicitationSessionScope) string {
	if scope == nil || scope.ToolCallId == nil {
		return ""
	}
	return string(*scope.ToolCallId)
}

// onURL asks the person to open a page, as a FormRequest with its URL; accepting is their opening it.
func (s *session) onURL(ctx context.Context, u sdk.CreateElicitationUrl) (sdk.CreateElicitationResponse, error) {
	if p, err := url.Parse(u.Url); err != nil || (p.Scheme != "https" && p.Scheme != "http") {
		return sdk.CreateElicitationResponse{}, sdk.NewInvalidParams("only http and https pages are opened")
	}
	id, ch := s.await()
	defer s.withdraw(id)
	s.emit(&inabav1.Event{Payload: &inabav1.Event_FormRequest{FormRequest: &inabav1.FormRequest{RequestId: id, Message: u.Message, Url: u.Url, ToolCallId: scopedCall(u.Session)}}})
	var a answer
	select {
	case a = <-ch:
	case <-ctx.Done():
	}
	resolved := &inabav1.PermissionResolved{RequestId: id, OptionId: a.option}
	var res sdk.CreateElicitationResponse
	switch a.option {
	case "accept":
		res.Accept = &sdk.CreateElicitationAccept{Action: "accept"}
	case "decline":
		res.Decline = &sdk.CreateElicitationDecline{Action: "decline"}
	default:
		resolved.OptionId = ""
		res.Cancel = &sdk.CreateElicitationCancel{Action: "cancel"}
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_PermissionResolved{PermissionResolved: resolved}})
	return res, nil
}

func planEntries(entries []sdk.PlanEntry) []*inabav1.Plan_Entry {
	var out []*inabav1.Plan_Entry
	for _, e := range entries {
		out = append(out, &inabav1.Plan_Entry{Content: e.Content, Priority: string(e.Priority), Status: string(e.Status)})
	}
	return out
}

// structOf is v as a protobuf Struct, through its JSON.
func structOf(v any) (*structpb.Struct, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := &structpb.Struct{}
	return out, out.UnmarshalJSON(data)
}

// client is what the agent may call on inaba: session updates and permission requests.
// inaba offers no file system or terminals of its own; the agent uses its own tools.
type client struct{ s *session }

func (c client) SessionUpdate(_ context.Context, n sdk.SessionNotification) error {
	c.s.onUpdate(n.Update)
	return nil
}

func (c client) RequestPermission(ctx context.Context, req sdk.RequestPermissionRequest) (sdk.RequestPermissionResponse, error) {
	return c.s.onPermission(ctx, req), nil
}

func (client) CompleteElicitation(context.Context, sdk.CompleteElicitationNotification) error {
	return nil
}
func (c client) CreateElicitation(ctx context.Context, req sdk.CreateElicitationRequest) (sdk.CreateElicitationResponse, error) {
	switch {
	case req.Form != nil:
		return c.s.onForm(ctx, *req.Form)
	case req.Url != nil:
		return c.s.onURL(ctx, *req.Url)
	}
	return sdk.CreateElicitationResponse{}, sdk.NewInvalidParams("only form and url elicitations are taken")
}
func (client) ReadTextFile(context.Context, sdk.ReadTextFileRequest) (sdk.ReadTextFileResponse, error) {
	return sdk.ReadTextFileResponse{}, sdk.NewMethodNotFound("fs/read_text_file")
}
func (client) WriteTextFile(context.Context, sdk.WriteTextFileRequest) (sdk.WriteTextFileResponse, error) {
	return sdk.WriteTextFileResponse{}, sdk.NewMethodNotFound("fs/write_text_file")
}
func (client) CreateTerminal(context.Context, sdk.CreateTerminalRequest) (sdk.CreateTerminalResponse, error) {
	return sdk.CreateTerminalResponse{}, sdk.NewMethodNotFound("terminal/create")
}
func (client) KillTerminal(context.Context, sdk.KillTerminalRequest) (sdk.KillTerminalResponse, error) {
	return sdk.KillTerminalResponse{}, sdk.NewMethodNotFound("terminal/kill")
}
func (client) TerminalOutput(context.Context, sdk.TerminalOutputRequest) (sdk.TerminalOutputResponse, error) {
	return sdk.TerminalOutputResponse{}, sdk.NewMethodNotFound("terminal/output")
}
func (client) ReleaseTerminal(context.Context, sdk.ReleaseTerminalRequest) (sdk.ReleaseTerminalResponse, error) {
	return sdk.ReleaseTerminalResponse{}, sdk.NewMethodNotFound("terminal/release")
}
func (client) WaitForTerminalExit(context.Context, sdk.WaitForTerminalExitRequest) (sdk.WaitForTerminalExitResponse, error) {
	return sdk.WaitForTerminalExitResponse{}, sdk.NewMethodNotFound("terminal/wait_for_exit")
}

// maxToolOutput bounds what one tool call keeps in the event log.
const maxToolOutput = 64 << 10

// toolInput is a tool's input for a person: a command's command line, or the JSON.
func toolInput(raw json.RawMessage) string {
	if s := strings.TrimSpace(string(raw)); s == "" || s == "null" || s == "{}" {
		return ""
	}
	var cmd struct {
		Command any `json:"command"`
	}
	if json.Unmarshal(raw, &cmd) == nil {
		switch c := cmd.Command.(type) {
		case string:
			return c
		case []any:
			parts := make([]string, len(c))
			for i, p := range c {
				parts[i] = fmt.Sprint(p)
			}
			return strings.Join(parts, " ")
		}
	}
	return clip(compactJSON(raw))
}

// toolOutput is what a tool gave back: its text content, or failing that its raw output,
// a string as it is and anything else as JSON; and the images in either, apart from the
// text so they show as images rather than as base64.
func toolOutput(content []sdk.ToolCallContent, raw json.RawMessage) (string, []*inabav1.Attachment) {
	var b strings.Builder
	var images []*inabav1.Attachment
	for _, c := range content {
		switch {
		case c.Content == nil:
		case c.Content.Content.Text != nil:
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(c.Content.Content.Text.Text)
		case c.Content.Content.Image != nil:
			images = addImage(images, c.Content.Content.Image.MimeType, c.Content.Content.Image.Data)
		}
	}
	text, rawImages, blocks := rawBlocks(raw)
	// Agents may send the same image both ways; the content's are the ones meant for clients.
	if len(images) == 0 {
		images = rawImages
	}
	if b.Len() == 0 && len(raw) > 0 && string(raw) != "null" {
		var str string
		switch {
		case json.Unmarshal(raw, &str) == nil:
			b.WriteString(str)
		case blocks:
			b.WriteString(text)
		default:
			b.WriteString(compactJSON(raw))
		}
	}
	return clip(unfence(b.String())), images
}

// rawBlocks reads raw output made of content blocks as Claude's API writes them, one or a
// list of them: their text, and their base64 images. blocks is false for anything else,
// an image by URL among them, so that it shows as JSON rather than being lost.
func rawBlocks(raw json.RawMessage) (text string, images []*inabav1.Attachment, blocks bool) {
	type block struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source *struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	var list []block
	if json.Unmarshal(raw, &list) != nil {
		var one block
		if json.Unmarshal(raw, &one) != nil {
			return "", nil, false
		}
		list = []block{one}
	}
	var texts []string
	for _, b := range list {
		switch {
		case b.Type == "text":
			texts = append(texts, b.Text)
		case b.Type == "image" && b.Source != nil && b.Source.Type == "base64":
			images = addImage(images, b.Source.MediaType, b.Source.Data)
		default:
			return "", nil, false
		}
	}
	return strings.Join(texts, "\n"), images, true
}

// addImage adds an image a tool gave back as base64, within the caps on a message's images;
// one that is not an image, not base64 or over them is left out.
func addImage(images []*inabav1.Attachment, mimeType, data string) []*inabav1.Attachment {
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || !rules.IsImage(mimeType) {
		return images
	}
	held := 0
	for _, a := range images {
		held += len(a.Data)
	}
	if len(b) == 0 || len(images) >= rules.MaxAttachments || !rules.Inline(len(b), mimeType, held) {
		return images
	}
	return append(images, &inabav1.Attachment{MimeType: mimeType, Data: b})
}

// unfence takes a whole-text Markdown code block, as agents send a command's output,
// down to its contents.
func unfence(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") || !strings.HasSuffix(t, "```") || len(t) < 6 {
		return s
	}
	first := strings.IndexByte(t, '\n')
	if first < 0 {
		return s
	}
	return strings.TrimSuffix(strings.TrimSuffix(t[first+1:], "```"), "\n")
}

func compactJSON(raw json.RawMessage) string {
	var out bytes.Buffer
	if json.Indent(&out, raw, "", "  ") != nil {
		return string(raw)
	}
	return out.String()
}

// clip cuts text at maxToolOutput without splitting a character.
func clip(s string) string {
	if len(s) <= maxToolOutput {
		return s
	}
	cut := maxToolOutput
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…"
}

// noteDescription keeps what a tool call's input says it is for, for a background task it starts.
func (s *session) noteDescription(id string, input json.RawMessage) {
	if what := describe(input); what != "" {
		s.mu.Lock()
		if s.described == nil {
			s.described = map[string]string{}
		}
		s.described[id] = what
		s.mu.Unlock()
	}
}
