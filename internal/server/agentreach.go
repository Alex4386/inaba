package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/turns"
)

// How much an agent may do through its reach: acts (a message sent, a thread started) per thread and per grantor
// in a window. Reads are paced by rules.ReachReadEvery.
// shortcut: counted in memory, so a restart of the server starts them over; keep them in the store if that is abused.
const (
	reachThreadActs, reachThreadWindow   = 10, 10 * time.Minute
	reachGrantorActs, reachGrantorWindow = 60, time.Hour
	// Bounds on an access list as saved.
	maxReachTargets, maxReachProjects, maxReachID = 64, 256, 128
)

// The acts a thread's agent asks for.
const (
	actSend   = "send"
	actCreate = "create"
)

// hostKey carries the calling host's id, for AgentLinkService, which hosts call with their own token.
type hostKey struct{}

// callingHost is the host whose token made the call, "" for anyone else.
func callingHost(ctx context.Context) string {
	id, _ := ctx.Value(hostKey{}).(string)
	return id
}

func reachScope(projectID, threadID string) string {
	switch {
	case threadID != "":
		return "t:" + threadID
	case projectID != "":
		return "p:" + projectID
	}
	return ""
}

// reachFor is the access list in force for a thread: its own, else its project's, else its host's; nil for none.
func reachFor(rows []store.AgentReach, projectID, threadID string) *store.AgentReach {
	scopes := []string{""}
	if projectID != "" {
		scopes = append([]string{reachScope(projectID, "")}, scopes...)
	}
	if threadID != "" {
		scopes = append([]string{reachScope("", threadID)}, scopes...)
	}
	for _, scope := range scopes {
		if i := slices.IndexFunc(rows, func(r store.AgentReach) bool { return r.Scope == scope }); i >= 0 {
			return &rows[i]
		}
	}
	return nil
}

type reachTarget struct {
	HostID     string   `json:"host_id"`
	ProjectIDs []string `json:"project_ids,omitempty"`
}

func reachTargets(r *store.AgentReach) []reachTarget {
	var ts []reachTarget
	_ = json.Unmarshal([]byte(r.Targets), &ts)
	return ts
}

// allowsHost is whether the list names the host, or every host.
func allowsHost(r *store.AgentReach, hostID string) bool {
	return r.AnyHost || slices.ContainsFunc(reachTargets(r), func(t reachTarget) bool { return t.HostID == hostID })
}

// allowsProject is whether the list reaches a project of a host it names; "" is a thread outside any project,
// which only a host reached whole lets in.
func allowsProject(r *store.AgentReach, hostID, projectID string) bool {
	if r.AnyHost {
		return true
	}
	for _, t := range reachTargets(r) {
		if t.HostID == hostID {
			return len(t.ProjectIDs) == 0 || projectID != "" && slices.Contains(t.ProjectIDs, projectID)
		}
	}
	return false
}

// asUser is ctx with u as the caller, to ask what u may do (placeOf, grantsOn).
func asUser(ctx context.Context, u *store.User) context.Context {
	return context.WithValue(ctx, ctxKey{}, &principal{user: u})
}

// drivenByOther is whether someone other than userID drives the thread now.
func (s *Server) drivenByOther(hostID, threadID, userID string) bool {
	d := s.driver(hostID, threadID)
	return d != "" && d != userID
}

// driver is the account that drives the thread now, "" for none.
func (s *Server) driver(hostID, threadID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.present[s.seats[hostID+"/"+threadID]]
	if v != nil && v.hostID == hostID && v.threadID == threadID && v.terminalID == "" && time.Since(v.seen) <= presenceTTL {
		return v.userID
	}
	return ""
}

// agentReach is AgentReachService.
type agentReach struct{ s *Server }

func (a agentReach) GetAgentReach(ctx context.Context, req *inabav1.GetAgentReachRequest) (*inabav1.AgentReaches, error) {
	h, err := a.s.reachable(ctx, req.HostId)
	if err != nil {
		return nil, err
	}
	return a.s.agentReaches(ctx, h.ID)
}

func (s *Server) agentReaches(ctx context.Context, hostID string) (*inabav1.AgentReaches, error) {
	rows, err := s.store.AgentReaches(hostID)
	if err != nil {
		return nil, internal("could not read the access lists", err)
	}
	res := &inabav1.AgentReaches{Projects: map[string]*inabav1.AgentReach{}, Threads: map[string]*inabav1.AgentReach{}}
	for i := range rows {
		m := s.reachMessage(ctx, &rows[i])
		switch scope := rows[i].Scope; {
		case strings.HasPrefix(scope, "t:"):
			res.Threads[scope[2:]] = m
		case strings.HasPrefix(scope, "p:"):
			res.Projects[scope[2:]] = m
		default:
			res.Host = m
		}
	}
	return res, nil
}

func (s *Server) reachMessage(ctx context.Context, r *store.AgentReach) *inabav1.AgentReach {
	m := &inabav1.AgentReach{SetBy: r.SetBy, AnyHost: r.AnyHost, Auto: r.Auto, UpdatedAt: timestamppb.New(r.UpdatedAt)}
	u, _ := s.store.User(r.SetBy)
	if u != nil {
		m.SetByName = displayName(u)
	}
	for _, t := range reachTargets(r) {
		m.Targets = append(m.Targets, &inabav1.ReachTarget{HostId: t.HostID, ProjectIds: t.ProjectIDs})
		if h, err := s.store.Host(t.HostID); u == nil || err != nil || s.placeOf(asUser(ctx, u), h) == "" {
			m.LostHosts = append(m.LostHosts, t.HostID)
		}
	}
	return m
}

func (a agentReach) SetAgentReach(ctx context.Context, req *inabav1.SetAgentReachRequest) (*inabav1.AgentReaches, error) {
	h, err := a.s.reachable(ctx, req.HostId)
	if err != nil {
		return nil, err
	}
	me := currentUser(ctx)
	if me == nil || me.user == nil {
		return nil, connect.NewError(connect.CodePermissionDenied, "an access list is set by an account, which the agents act as")
	}
	if req.ProjectId != "" && req.ThreadId != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "set a project's access list or a thread's, not both")
	}
	if len(req.ProjectId) > maxReachID || len(req.ThreadId) > maxReachID {
		return nil, connect.NewError(connect.CodeInvalidArgument, "that id is too long")
	}
	grants := a.s.grantsOn(ctx, h, me.user)
	switch {
	case req.ThreadId != "":
		// The seat rule, as for any change to a thread.
		if a.s.drivenByOther(h.ID, req.ThreadId, me.user.ID) && !slices.Contains(grants, rpc.PermDriveAny) {
			return nil, connect.NewError(connect.CodePermissionDenied, "someone else is driving this thread; you can watch it until they let go")
		}
	case req.ProjectId != "":
		if !slices.Contains(grants, rpc.PermProjects) {
			return nil, connect.NewError(connect.CodePermissionDenied, "an administrator has to allow your account to manage "+rpc.PermProjects)
		}
	default:
		if !slices.Contains(grants, rpc.PermHostSettings) {
			return nil, connect.NewError(connect.CodePermissionDenied, "you may not change this host's settings")
		}
	}
	scope := reachScope(req.ProjectId, req.ThreadId)
	if req.Reach == nil {
		if err := a.s.store.DeleteAgentReach(h.ID, scope); err != nil {
			return nil, internal("could not save the change", err)
		}
		slog.Info("agent reach cleared", "host", h.ID, "scope", scope, "by", me.user.ID)
		return a.s.agentReaches(ctx, h.ID)
	}
	if len(req.Reach.Targets) > maxReachTargets {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("an access list names at most %d hosts", maxReachTargets))
	}
	var targets []reachTarget
	for _, t := range req.Reach.Targets {
		if slices.ContainsFunc(targets, func(have reachTarget) bool { return have.HostID == t.HostId }) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a host is named twice")
		}
		// Only hosts the editor can use: a grant never goes past its grantor's own access.
		if _, err := a.s.reachable(ctx, t.HostId); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "you cannot use the host "+t.HostId+" yourself, so you cannot let agents reach it")
		}
		if len(t.ProjectIds) > maxReachProjects || slices.ContainsFunc(t.ProjectIds, func(id string) bool { return id == "" || len(id) > maxReachID }) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "the projects of a host are named by their ids")
		}
		targets = append(targets, reachTarget{HostID: t.HostId, ProjectIDs: t.ProjectIds})
	}
	raw, _ := json.Marshal(targets)
	row := &store.AgentReach{HostID: h.ID, Scope: scope, Targets: string(raw), AnyHost: req.Reach.AnyHost, Auto: req.Reach.Auto, SetBy: me.user.ID}
	if err := a.s.store.SetAgentReach(row); err != nil {
		return nil, internal("could not save the change", err)
	}
	slog.Info("agent reach set", "host", h.ID, "scope", scope, "by", me.user.ID, "any_host", row.AnyHost, "targets", row.Targets, "auto", row.Auto)
	return a.s.agentReaches(ctx, h.ID)
}

// agentLink is AgentLinkService, for hosts.
type agentLink struct{ s *Server }

// reachCall is one call of a thread's agent tools, as checked so far.
type reachCall struct {
	s       *Server
	from    *inabav1.ReachFrom
	host    *store.Host
	reach   *store.AgentReach
	grantor *store.User
	// gctx is the call's context with the grantor as the caller.
	gctx context.Context
}

// refuse logs a refusal and gives it back as the error the agent sees.
func (c *reachCall) refuse(code connect.Code, why string) error {
	slog.Info("agent reach refused", "host", c.host.ID, "thread", c.from.GetThreadId(), "why", why)
	return connect.NewError(code, why)
}

// begin finds the access list in force for the calling thread, and whom it acts as.
func (l agentLink) begin(ctx context.Context, from *inabav1.ReachFrom) (*reachCall, error) {
	hostID := callingHost(ctx)
	if hostID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "only a host calls this, with its own token")
	}
	h, err := l.s.store.Host(hostID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "unknown host")
	}
	c := &reachCall{s: l.s, from: from, host: h}
	if from.GetThreadId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "name the thread acting")
	}
	rows, err := l.s.store.AgentReaches(hostID)
	if err != nil {
		return nil, internal("could not read the access lists", err)
	}
	c.reach = reachFor(rows, from.ProjectId, from.ThreadId)
	if c.reach == nil || !c.reach.AnyHost && len(reachTargets(c.reach)) == 0 {
		return nil, c.refuse(connect.CodePermissionDenied, "this thread may not reach other threads: someone has to allow it in the agent tools' settings, for the host, the project or the thread")
	}
	if c.grantor, err = l.s.store.User(c.reach.SetBy); err != nil {
		return nil, c.refuse(connect.CodePermissionDenied, "whoever allowed this thread to reach others no longer has an account here; someone has to allow it again")
	}
	c.gctx = asUser(ctx, c.grantor)
	if l.s.placeOf(c.gctx, h) == "" {
		return nil, c.refuse(connect.CodePermissionDenied, displayName(c.grantor)+", who allowed this thread to reach others, can no longer use this host")
	}
	return c, nil
}

// target is a host the thread may reach: named by its list, and one the grantor can use now.
func (c *reachCall) target(hostID string) (*store.Host, error) {
	h, err := c.s.store.Host(hostID)
	if err != nil || !allowsHost(c.reach, hostID) || c.s.placeOf(c.gctx, h) == "" {
		return nil, c.refuse(connect.CodePermissionDenied, "this thread may not reach the host "+hostID)
	}
	return h, nil
}

// hostCalls are a host's own services, as on calls them.
type hostCalls struct {
	threads  inabav1connect.ThreadServiceClient
	projects inabav1connect.ProjectServiceClient
	system   inabav1connect.SystemServiceClient
	usage    inabav1connect.UsageServiceClient
}

// on calls a host's own services over its link, as the grantor with no permissions, and with from when set.
func (c *reachCall) on(ctx context.Context, h *store.Host, from *inabav1.AgentFrom) (context.Context, hostCalls, func(), error) {
	// None: the host still holds the grantor to its seats, and nothing that needs a permission goes through.
	return c.s.callHost(ctx, h, c.grantor.ID, nil, "", from)
}

// callHost calls a host's own services over its link as the account user, with only the permissions
// granted and the sign-in token (its id) the call came with, and from when set.
func (s *Server) callHost(ctx context.Context, h *store.Host, user string, granted []string, token string, from *inabav1.AgentFrom) (context.Context, hostCalls, func(), error) {
	s.mu.Lock()
	l := s.links[h.ID]
	s.mu.Unlock()
	if l == nil {
		return nil, hostCalls{}, nil, connect.NewError(connect.CodeUnavailable, h.Name+" is not connected")
	}
	conn, done := l.client()
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set(rpc.UserHeader, user)
	info.RequestHeader().Set(rpc.PermissionsHeader, strings.Join(granted, ","))
	info.RequestHeader().Set(rpc.TokenHeader, token)
	if from != nil {
		b, _ := proto.Marshal(from)
		info.RequestHeader().Set(rpc.AgentFromHeader, base64.StdEncoding.EncodeToString(b))
	}
	return ctx, hostCalls{inabav1connect.NewThreadServiceClient(conn), inabav1connect.NewProjectServiceClient(conn), inabav1connect.NewSystemServiceClient(conn), inabav1connect.NewUsageServiceClient(conn)}, done, nil
}

// checked is a target as check found it.
type checked struct {
	host    *store.Host
	project *inabav1.Project
	thread  *inabav1.Thread
}

// check is everything CheckReach and ReachAct hold an act to before it goes.
func (l agentLink) check(ctx context.Context, from *inabav1.ReachFrom, act string, ref *inabav1.ReachTargetRef) (*reachCall, *checked, error) {
	c, err := l.begin(ctx, from)
	if err != nil {
		return nil, nil, err
	}
	if from.Hops+1 > rules.MaxReachHops {
		return nil, nil, c.refuse(connect.CodePermissionDenied, fmt.Sprintf("this message has passed through %d agents already; a person has to send the next one", from.Hops))
	}
	if act == actSend && ref.GetHostId() == c.host.ID && ref.GetThreadId() == from.ThreadId {
		return nil, nil, c.refuse(connect.CodeInvalidArgument, "a thread does not send to itself")
	}
	b, err := c.target(ref.GetHostId())
	if err != nil {
		return nil, nil, err
	}
	ctx, on, done, err := c.on(ctx, b, nil)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	threads, projects := on.threads, on.projects
	// An older host would keep the message as the grantor's own: its agent would take it for theirs.
	if sys, err := on.system.GetSystemInfo(ctx, &inabav1.GetSystemInfoRequest{}); err != nil || !sys.TakesAgentFrom {
		return nil, nil, c.refuse(connect.CodeFailedPrecondition, b.Name+" runs an inaba too old to take messages from agents; it has to be updated")
	}
	out := &checked{host: b}
	projectID := ref.GetProjectId()
	switch act {
	case actSend:
		if ref.ThreadId == "" {
			return nil, nil, connect.NewError(connect.CodeInvalidArgument, "name the thread to send to")
		}
		if out.thread, err = threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: ref.ThreadId}); err != nil {
			return nil, nil, c.refuse(connect.CodeNotFound, "no thread "+ref.ThreadId+" on "+b.Name+" that this thread may reach")
		}
		projectID = out.thread.ProjectId
	case actCreate:
		if projectID == "" {
			return nil, nil, connect.NewError(connect.CodeInvalidArgument, "name a project on "+b.Name+" to start the thread in")
		}
	default:
		return nil, nil, connect.NewError(connect.CodeInvalidArgument, "the act is send or create")
	}
	if !allowsProject(c.reach, b.ID, projectID) {
		return nil, nil, c.refuse(connect.CodePermissionDenied, "this thread may not reach that project on "+b.Name)
	}
	if projectID != "" {
		ps, err := projects.ListProjects(ctx, &inabav1.ListProjectsRequest{})
		if err != nil {
			return nil, nil, connect.NewError(connect.CodeOf(err), rpc.ErrorMessage(err))
		}
		i := slices.IndexFunc(ps.Projects, func(p *inabav1.Project) bool { return p.Id == projectID })
		if i < 0 {
			return nil, nil, connect.NewError(connect.CodeNotFound, "no project "+projectID+" on "+b.Name)
		}
		out.project = ps.Projects[i]
	}
	return c, out, nil
}

func (l agentLink) CheckReach(ctx context.Context, req *inabav1.CheckReachRequest) (*inabav1.CheckReachResponse, error) {
	c, t, err := l.check(ctx, req.From, req.Act, req.Target)
	if err != nil {
		return nil, err
	}
	res := &inabav1.CheckReachResponse{Auto: c.reach.Auto, HostName: t.host.Name, ProjectName: t.project.GetName(), ProjectId: t.project.GetId()}
	if t.thread != nil {
		res.ThreadTitle = t.thread.Title
	}
	return res, nil
}

func (l agentLink) ReachAct(ctx context.Context, req *inabav1.ReachActRequest) (*inabav1.ReachActResponse, error) {
	c, t, err := l.check(ctx, req.From, req.Act, req.Target)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Text) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "say something in the message")
	}
	if err := l.s.reachActs.take(c.host.ID+"/"+req.From.ThreadId, c.grantor.ID); err != nil {
		return nil, c.refuse(connect.CodeResourceExhausted, err.Error())
	}
	from := &inabav1.AgentFrom{HostId: c.host.ID, HostName: c.host.Name, ThreadId: req.From.ThreadId, ThreadTitle: req.From.ThreadTitle,
		UserId: c.grantor.ID, UserName: displayName(c.grantor), Hops: req.From.Hops + 1, HandOver: req.HandOver}
	ctx, on, done, err := c.on(ctx, t.host, from)
	if err != nil {
		return nil, err
	}
	defer done()
	threads := on.threads
	th := t.thread
	if req.Act == actCreate {
		create := &inabav1.CreateThreadRequest{ProjectId: t.project.Id, Provider: req.Provider, Title: req.Title, Language: req.Language}
		if req.Worktree {
			create.Worktree = &inabav1.Worktree{}
		}
		if th, err = threads.CreateThread(ctx, create); err != nil {
			return nil, connect.NewError(connect.CodeOf(err), rpc.ErrorMessage(err))
		}
	}
	started, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: req.Text, Attachments: req.Attachments})
	if err != nil {
		return nil, connect.NewError(connect.CodeOf(err), rpc.ErrorMessage(err))
	}
	// The audit record, with the notes the two threads keep. approved_by is the calling host's word.
	slog.Info("agent reach", "act", req.Act, "hand_over", req.HandOver, "host", c.host.ID, "thread", req.From.ThreadId, "as", c.grantor.ID,
		// No approver with auto mode off: allowed there for the thread before, or answered at the machine itself.
		"approved_by", req.ApprovedBy, "auto", c.reach.Auto, "to_host", t.host.ID, "to_thread", th.Id, "hops", from.Hops)
	brief := &inabav1.Thread{Id: th.Id, Title: th.Title, Status: th.Status, Provider: th.Provider, ProjectId: th.ProjectId}
	return &inabav1.ReachActResponse{HostId: t.host.ID, HostName: t.host.Name, Thread: brief, Queued: started.QueuedId != ""}, nil
}

func (l agentLink) ReachRead(ctx context.Context, req *inabav1.ReachReadRequest) (*inabav1.ReachReadResponse, error) {
	c, err := l.begin(ctx, req.From)
	if err != nil {
		return nil, err
	}
	b, err := c.target(req.Target.GetHostId())
	if err != nil {
		return nil, err
	}
	if !l.s.reachActs.read(c.host.ID + "/" + req.From.ThreadId) {
		return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Sprintf("read another host's threads at most once every %s", rules.ReachReadEvery))
	}
	ctx, on, done, err := c.on(ctx, b, nil)
	if err != nil {
		return nil, err
	}
	defer done()
	threads := on.threads
	th, err := threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: req.Target.ThreadId})
	if err != nil || !allowsProject(c.reach, b.ID, th.ProjectId) {
		return nil, c.refuse(connect.CodeNotFound, "no thread "+req.Target.ThreadId+" on "+b.Name+" that this thread may reach")
	}
	res := &inabav1.ReachReadResponse{Thread: th}
	if req.Events {
		evs, err := threads.ListEvents(ctx, turns.Recent(th.Id))
		if err != nil {
			return nil, connect.NewError(connect.CodeOf(err), rpc.ErrorMessage(err))
		}
		res.Events = evs.Events
	}
	return res, nil
}

func (l agentLink) Reachable(ctx context.Context, req *inabav1.ReachableRequest) (*inabav1.ReachableResponse, error) {
	c, err := l.begin(ctx, req.From)
	if err != nil {
		return nil, err
	}
	res := &inabav1.ReachableResponse{}
	if req.HostId != "" {
		b, err := c.target(req.HostId)
		if err != nil {
			return nil, err
		}
		cctx, on, done, err := c.on(ctx, b, nil)
		if err != nil {
			return nil, err
		}
		defer done()
		all, err := on.threads.ListThreads(cctx, &inabav1.ListThreadsRequest{})
		if err != nil {
			return nil, connect.NewError(connect.CodeOf(err), rpc.ErrorMessage(err))
		}
		for _, th := range all.Threads {
			if allowsProject(c.reach, b.ID, th.ProjectId) && (req.ProjectId == "" || th.ProjectId == req.ProjectId) {
				res.Threads = append(res.Threads, &inabav1.Thread{Id: th.Id, Title: th.Title, Status: th.Status, Provider: th.Provider, ProjectId: th.ProjectId})
			}
		}
		return res, nil
	}
	hosts, err := l.s.store.Hosts()
	if err != nil {
		return nil, internal("could not read the hosts", err)
	}
	for i := range hosts {
		b := &hosts[i]
		if !allowsHost(c.reach, b.ID) || l.s.placeOf(c.gctx, b) == "" {
			continue
		}
		cctx, on, done, err := c.on(ctx, b, nil)
		if err != nil {
			continue // not connected: nothing to reach there now
		}
		ps, err := on.projects.ListProjects(cctx, &inabav1.ListProjectsRequest{})
		done()
		if err != nil {
			continue
		}
		place := &inabav1.ReachPlace{HostId: b.ID, HostName: b.Name, This: b.ID == c.host.ID}
		for _, p := range ps.Projects {
			if allowsProject(c.reach, b.ID, p.Id) {
				place.Projects = append(place.Projects, &inabav1.Project{Id: p.Id, Name: p.Name})
			}
		}
		res.Places = append(res.Places, place)
	}
	return res, nil
}

// reachLimits counts what agents do through their reach, by calling thread and by grantor.
// shortcut: a key stays until it is next used, a few strings and times per thread that ever reached; sweep them if that grows.
type reachLimits struct {
	mu    sync.Mutex
	acts  map[string][]time.Time
	reads map[string]time.Time
}

// take counts an act by thread (host/thread id) for grantor, or says which limit it is past.
func (r *reachLimits) take(thread, grantor string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.acts == nil {
		r.acts = map[string][]time.Time{}
	}
	now := time.Now()
	recent := func(key string, window time.Duration) []time.Time {
		return slices.DeleteFunc(r.acts[key], func(t time.Time) bool { return now.Sub(t) > window })
	}
	t, g := recent("t:"+thread, reachThreadWindow), recent("u:"+grantor, reachGrantorWindow)
	r.acts["t:"+thread], r.acts["u:"+grantor] = t, g
	switch {
	case len(t) >= reachThreadActs:
		return fmt.Errorf("this thread has reached other threads %d times in %s; wait a while", reachThreadActs, reachThreadWindow)
	case len(g) >= reachGrantorActs:
		return fmt.Errorf("agents acting as %s have reached other threads %d times in %s; wait a while", grantor, reachGrantorActs, reachGrantorWindow)
	}
	r.acts["t:"+thread], r.acts["u:"+grantor] = append(t, now), append(g, now)
	return nil
}

// read is whether a thread may read elsewhere now, counting it if so.
func (r *reachLimits) read(thread string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reads == nil {
		r.reads = map[string]time.Time{}
	}
	now := time.Now()
	// A little early is let through: the tools wait the interval between looks, and a call takes time to arrive.
	if last, ok := r.reads[thread]; ok && now.Sub(last) < rules.ReachReadEvery-200*time.Millisecond {
		return false
	}
	r.reads[thread] = now
	return true
}
