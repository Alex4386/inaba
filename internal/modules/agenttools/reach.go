package agenttools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/turns"
	"github.com/Alex4386/inaba/pkg/module"
)

// Reaching past the thread's own (its children, its project, its host) goes through inaba-server's
// AgentLinkService, which holds each act to the access list in force for the thread and acts on the target
// host as whoever set that list. Each act is asked of the thread's people first, unless the list has auto
// mode on or they allowed that target for the thread before; reads are not asked.

// reachAllowedLabel is the thread's label listing the targets its people allowed for good ("Allow for … in
// this thread"), comma-separated: host/thread for a thread, host/p:project for new threads in a project.
const reachAllowedLabel = "reach-allowed"

// linkTo is the server's AgentLinkService for a host signed in to one; nil otherwise.
func linkTo(server module.Server) inabav1connect.AgentLinkServiceClient {
	if server.URL == "" || server.Client == nil {
		return nil
	}
	return inabav1connect.NewAgentLinkServiceClient(connect.NewClient(connecthttp.NewTransport(server.Client, server.URL)))
}

// here is whether a host a tool is given is this one.
func (t *tools) here(host string) bool { return host == "" || host == t.hostID }

func (t *tools) linked() error {
	if t.link == nil {
		return errors.New("this host is not signed in to an inaba-server, so its agents reach only threads of their own project and those they started")
	}
	return nil
}

// linkErr is the server's error as the agent reads it.
func linkErr(err error) error {
	if connect.CodeOf(err) == connect.CodeUnimplemented {
		return errors.New("this inaba-server cannot reach other threads yet; it has to be updated")
	}
	return errors.New(message(err))
}

// from is the calling thread, for the server.
func (t *tools) from(me *inabav1.Thread) *inabav1.ReachFrom {
	return &inabav1.ReachFrom{ThreadId: me.Id, ProjectId: me.ProjectId, ThreadTitle: me.Title, Hops: t.threads.SentFrom(me.Id).GetHops()}
}

// handOver is a message that hands the thread's work over, as a person sending its conversation does: what
// the agent there is told, then msg, with the conversation's record attached.
func (t *tools) handOver(msg string) (string, []*inabav1.Attachment, error) {
	rec, err := t.threads.GetTranscript(trusted(), &inabav1.GetTranscriptRequest{ThreadId: t.me})
	if err != nil {
		return "", nil, errors.New(message(err))
	}
	return rec.Note + "\n\n" + msg, []*inabav1.Attachment{{Name: rec.FileName, MimeType: "text/markdown", Data: []byte(rec.Transcript)}}, nil
}

// passOn is the context for a message to a thread of its own here. While the turn works on a message another
// thread's agent sent, the message keeps saying so, one hop on, so the hop limit holds through local threads too.
func (t *tools) passOn(me *inabav1.Thread, handOver bool) context.Context {
	src := t.threads.SentFrom(me.Id)
	if src == nil {
		return trusted()
	}
	return module.WithAgentFrom(trusted(), &inabav1.AgentFrom{HostId: t.hostID, ThreadId: me.Id, ThreadTitle: me.Title,
		UserId: src.UserId, UserName: src.UserName, Hops: src.Hops + 1, HandOver: handOver})
}

// noteSent says in the thread where its agent sent something.
func (t *tools) noteSent(to *inabav1.SentTo) {
	to.ByAgent = true
	// Clients link to the thread by its host, this one for a thread here.
	to.HostId = cmp.Or(to.HostId, t.hostID)
	_, _ = t.threads.NoteSent(trusted(), &inabav1.NoteSentRequest{ThreadId: t.me, To: to})
}

type place struct {
	HostID   string    `json:"host_id"`
	HostName string    `json:"host_name"`
	This     bool      `json:"this,omitempty" jsonschema:"the host you are on"`
	Projects []project `json:"projects"`
}

type project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (t *tools) listReach(ctx context.Context, me *inabav1.Thread, in listIn, out listOut) (*mcp.CallToolResult, listOut, error) {
	if err := t.linked(); err != nil {
		return nil, listOut{}, err
	}
	if in.Places {
		res, err := t.link.Reachable(ctx, &inabav1.ReachableRequest{From: t.from(me)})
		if err != nil {
			return nil, listOut{}, linkErr(err)
		}
		out.Places = []place{}
		for _, p := range res.Places {
			pl := place{HostID: p.HostId, HostName: p.HostName, This: p.This, Projects: []project{}}
			for _, pr := range p.Projects {
				pl.Projects = append(pl.Projects, project{ID: pr.Id, Name: pr.Name})
			}
			out.Places = append(out.Places, pl)
		}
	}
	if !t.here(in.Host) || in.Project != "" && in.Project != me.ProjectId {
		host := cmp.Or(in.Host, t.hostID)
		res, err := t.link.Reachable(ctx, &inabav1.ReachableRequest{From: t.from(me), HostId: host, ProjectId: in.Project})
		if err != nil {
			return nil, listOut{}, linkErr(err)
		}
		out.Threads = []thread{}
		for _, th := range res.Threads {
			out.Threads = append(out.Threads, t.there(th, host))
		}
	}
	return nil, out, nil
}

// there describes a thread on a host, which may not be this one.
func (t *tools) there(th *inabav1.Thread, host string) thread {
	d := t.describe(th)
	if !t.here(host) {
		d.HostID = host
	}
	return d
}

func (t *tools) startThere(ctx context.Context, me *inabav1.Thread, in startIn) (*mcp.CallToolResult, startOut, error) {
	if !t.here(in.Host) && in.Project == "" {
		return nil, startOut{}, errors.New("name a project on that host to start the thread in; list_threads with places lists those you may reach")
	}
	act := &inabav1.ReachActRequest{Act: "create", Target: &inabav1.ReachTargetRef{HostId: cmp.Or(in.Host, t.hostID), ProjectId: cmp.Or(in.Project, me.ProjectId)},
		Text: in.Message, HandOver: in.Conversation, Provider: cmp.Or(in.Provider, me.Provider), Title: in.Title, Worktree: in.Worktree, Language: me.Language}
	res, err := t.reach(ctx, me, act)
	if err != nil {
		return nil, startOut{}, err
	}
	out := startOut{ID: res.Thread.GetId()}
	if !t.here(res.HostId) {
		out.HostID = res.HostId
	}
	return nil, out, nil
}

func (t *tools) sendThere(ctx context.Context, in sendIn) (*mcp.CallToolResult, sendOut, error) {
	me, _, err := t.get("")
	if err != nil {
		return nil, sendOut{}, err
	}
	act := &inabav1.ReachActRequest{Act: "send", Target: &inabav1.ReachTargetRef{HostId: cmp.Or(in.Host, t.hostID), ThreadId: in.ID}, Text: in.Message, HandOver: in.Conversation}
	res, err := t.reach(ctx, me, act)
	if err != nil {
		return nil, sendOut{}, err
	}
	out := sendOut{Queued: res.Queued}
	if !t.here(res.HostId) {
		out.HostID = res.HostId
	}
	return nil, out, nil
}

// reach does an act through the server: checked, asked of the thread's people unless it need not be, done,
// and noted in the thread.
func (t *tools) reach(ctx context.Context, me *inabav1.Thread, act *inabav1.ReachActRequest) (*inabav1.ReachActResponse, error) {
	if err := t.linked(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(act.Text) == "" {
		return nil, errors.New("say something in message")
	}
	act.From = t.from(me)
	chk, err := t.link.CheckReach(ctx, &inabav1.CheckReachRequest{From: act.From, Act: act.Act, Target: act.Target})
	if err != nil {
		return nil, linkErr(err)
	}
	key := act.Target.HostId + "/" + act.Target.ThreadId
	if act.Act == "create" {
		key = act.Target.HostId + "/p:" + act.Target.ProjectId
	}
	if !chk.Auto && !slices.Contains(strings.Split(me.Labels[reachAllowedLabel], ","), key) {
		if act.ApprovedBy, err = t.ask(ctx, act, chk, key); err != nil {
			return nil, err
		}
	}
	if act.HandOver {
		if act.Text, act.Attachments, err = t.handOver(act.Text); err != nil {
			return nil, err
		}
	}
	res, err := t.link.ReachAct(ctx, act)
	if err != nil {
		return nil, linkErr(err)
	}
	t.noteSent(&inabav1.SentTo{HostId: res.HostId, HostName: res.HostName, ThreadId: res.Thread.GetId(), ThreadTitle: res.Thread.GetTitle(), MessageOnly: !act.HandOver})
	return res, nil
}

// ask asks the thread's people whether the act may go, and answers who allowed it.
func (t *tools) ask(ctx context.Context, act *inabav1.ReachActRequest, chk *inabav1.CheckReachResponse, key string) (string, error) {
	kind, title, target := act.Act, "", ""
	switch {
	case act.Act == "create":
		target = "new threads in " + chk.ProjectName + " on " + chk.HostName
		title = fmt.Sprintf("Let the agent start a thread in %s on %s?", chk.ProjectName, chk.HostName)
		if act.HandOver {
			title = fmt.Sprintf("Let the agent hand its work over to a new thread in %s on %s?", chk.ProjectName, chk.HostName)
		}
	default:
		target = fmt.Sprintf("%q on %s", chk.ThreadTitle, chk.HostName)
		title = fmt.Sprintf("Let the agent send a message to %q on %s?", chk.ThreadTitle, chk.HostName)
		if act.HandOver {
			title = fmt.Sprintf("Let the agent hand its work over to %q on %s?", chk.ThreadTitle, chk.HostName)
		}
	}
	if act.HandOver {
		kind = "hand_over"
	}
	req := &inabav1.PermissionRequest{
		Title: title,
		Options: []*inabav1.PermissionRequest_Option{
			{Id: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{Id: "allow_always", Name: "Allow for " + target + " in this thread", Kind: "allow_always"},
			{Id: "reject_once", Name: "Deny", Kind: "reject_once"},
		},
		// The whole text: the person allows what they read, not just its start.
		Reach: &inabav1.ReachAsk{Act: kind, HostId: act.Target.HostId, HostName: chk.HostName, ProjectName: chk.ProjectName, ThreadTitle: chk.ThreadTitle,
			ThreadId: act.Target.ThreadId, TextPreview: act.Text},
	}
	// As long as a wait for a thread may last; an MCP client that gives up sooner ends it then.
	ctx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()
	option, by, err := t.threads.Ask(ctx, t.me, req)
	switch {
	case err != nil:
		return "", errors.New("no one answered; carry on without it, or try again later")
	case option == "allow_always":
		if me, _, err := t.get(""); err == nil {
			allowed := slices.DeleteFunc(strings.Split(me.Labels[reachAllowedLabel], ","), func(k string) bool { return k == "" })
			_ = t.threads.SetLabel(t.me, reachAllowedLabel, strings.Join(append(allowed, key), ","))
		}
	case option != "allow_once":
		return "", errors.New("the person declined; do not do this unless they ask")
	}
	return by, nil
}

func (t *tools) waitThere(ctx context.Context, in waitIn, limit time.Duration) (*mcp.CallToolResult, waitOut, error) {
	me, _, err := t.get("")
	if err != nil {
		return nil, waitOut{}, err
	}
	if err := t.linked(); err != nil {
		return nil, waitOut{}, err
	}
	host := cmp.Or(in.Host, t.hostID)
	target := &inabav1.ReachTargetRef{HostId: host, ThreadId: in.ID}
	deadline := time.Now().Add(limit)
	for {
		res, err := t.link.ReachRead(ctx, &inabav1.ReachReadRequest{From: t.from(me), Target: target})
		if err != nil && connect.CodeOf(err) != connect.CodeResourceExhausted {
			return nil, waitOut{}, linkErr(err)
		}
		done := err == nil && res.Thread.Status != inabav1.ThreadStatus_THREAD_STATUS_RUNNING || time.Now().After(deadline)
		// The server takes a read every rules.ReachReadEvery, the last one included.
		select {
		case <-ctx.Done():
			return nil, waitOut{}, ctx.Err()
		case <-time.After(rules.ReachReadEvery):
		}
		if done {
			full, err := t.link.ReachRead(ctx, &inabav1.ReachReadRequest{From: t.from(me), Target: target, Events: true})
			if err != nil {
				return nil, waitOut{}, linkErr(err)
			}
			out := t.waited(full.Thread, turns.Of(full.Events, 1))
			out.thread = t.there(full.Thread, host)
			return nil, out, nil
		}
	}
}

func (t *tools) readThere(ctx context.Context, in readIn) (*mcp.CallToolResult, readOut, error) {
	me, _, err := t.get("")
	if err != nil {
		return nil, readOut{}, err
	}
	if err := t.linked(); err != nil {
		return nil, readOut{}, err
	}
	res, err := t.link.ReachRead(ctx, &inabav1.ReachReadRequest{From: t.from(me), Target: &inabav1.ReachTargetRef{HostId: cmp.Or(in.Host, t.hostID), ThreadId: in.ID}, Events: true})
	if err != nil {
		return nil, readOut{}, linkErr(err)
	}
	return nil, readOut{Turns: turns.Of(res.Events, max(1, min(in.Turns, 20)))}, nil
}
