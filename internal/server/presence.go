package server

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
)

// presenceTTL is how long a browser counts as somewhere after its last heartbeat.
const presenceTTL = 30 * time.Second

// maxClientID bounds what a caller can make the server keep per heartbeat.
const maxClientID = 64

// shortcut: presence lives in this process's memory; a server restart forgets it for a
// heartbeat or two, and several servers behind one address would not share it.
type presence struct {
	userID, name, avatar, hostID, threadID, projectID, terminalID, clientID string
	seen                                                                    time.Time
	// passed is set once it hands back the thread's (or terminal's) driver seat, until it asks for it again
	// or goes elsewhere: it is not waiting for the seat, so a lone watcher besides it takes it.
	passed bool
	// stealth is an administrator others are not shown.
	stealth bool
	// visible is the page on screen at the last heartbeat; only then does it hold back pushes.
	visible bool
}

func (s *Server) Heartbeat(ctx context.Context, req *inabav1.HeartbeatRequest) (*inabav1.HeartbeatResponse, error) {
	p := currentUser(ctx)
	if p == nil || p.user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in to share where you are")
	}
	if req.ClientId == "" || len(req.ClientId) > maxClientID || len(req.ThreadId) > maxClientID || len(req.ProjectId) > maxClientID || len(req.TerminalId) > maxClientID {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a heartbeat needs a client id of at most 64 characters")
	}
	if req.TerminalId != "" && (req.ThreadId != "" || req.ProjectId != "") {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a terminal is a place of its own, apart from a thread or project")
	}
	if len(req.From) > maxClientID || len(req.GiveTo) > maxClientID {
		return nil, connect.NewError(connect.CodeInvalidArgument, "from is a client id of at most 64 characters")
	}
	// Only a host the caller can use: someone else's personal host shows no one, and takes no one.
	if req.HostId != "" {
		if _, err := s.reachable(ctx, req.HostId); err != nil {
			return nil, err
		}
	}
	now := time.Now()
	key := p.user.ID + "/" + req.ClientId
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.present == nil {
		s.present = map[string]*presence{}
	}
	for k, v := range s.present {
		if now.Sub(v.seen) > presenceTTL {
			delete(s.present, k)
		}
	}
	old := s.present[key]
	passed := (old != nil && old.passed && old.threadID == req.ThreadId && old.terminalID == req.TerminalId && !req.Take) || req.Release
	s.present[key] = &presence{passed: passed, stealth: p.user.Admin && p.user.Stealth, userID: p.user.ID, name: displayName(p.user), avatar: avatarURL(p.user), hostID: req.HostId, threadID: req.ThreadId, projectID: req.ProjectId, terminalID: req.TerminalId, clientID: req.ClientId, visible: req.Visible, seen: now}
	res := &inabav1.HeartbeatResponse{}
	if req.HostId == "" {
		return res, nil
	}
	if req.ThreadId != "" || req.TerminalId != "" {
		res.Driver = s.seat(req, p.user.ID, p.user.Admin, now)
	}
	// One entry per person and place, however many browser tabs show it.
	seen := map[[4]string]*inabav1.Presence{}
	for k, v := range s.present {
		if v.hostID != req.HostId {
			continue
		}
		// An administrator in stealth is not there for anyone else.
		if v.stealth && v.userID != p.user.ID {
			continue
		}
		// A terminal is its owner's alone: another account is never on it, nor shown where one is.
		if v.terminalID != "" && v.userID != p.user.ID {
			continue
		}
		if (req.ThreadId != "" || req.TerminalId != "") && v.threadID == req.ThreadId && v.terminalID == req.TerminalId && k != key && !v.passed {
			res.Clients = append(res.Clients, v.clientID)
		}
		// Others only: one's own tabs are not company.
		if v.userID == p.user.ID {
			continue
		}
		where := [4]string{v.userID, v.threadID, v.projectID, v.terminalID}
		if e := seen[where]; e != nil {
			e.Clients = append(e.Clients, v.clientID)
			continue
		}
		e := &inabav1.Presence{UserId: v.userID, Name: v.name, AvatarUrl: v.avatar, ThreadId: v.threadID, ProjectId: v.projectID, TerminalId: v.terminalID, SeenAt: timestamppb.New(v.seen), Clients: []string{v.clientID}}
		seen[where] = e
		res.Present = append(res.Present, e)
	}
	// By name, then place, so one person in two places comes in the same order every time.
	sort.Slice(res.Present, func(i, j int) bool {
		a, b := res.Present[i], res.Present[j]
		return a.Name+"\x00"+a.ThreadId+"\x00"+a.ProjectId+"\x00"+a.TerminalId < b.Name+"\x00"+b.ThreadId+"\x00"+b.ProjectId+"\x00"+b.TerminalId
	})
	return res, nil
}

// seat settles who drives the heartbeat's thread, or host terminal, and says who it is. A holder no longer on
// the thread, having gone elsewhere or gone quiet, lets it go. Called with s.mu held, after
// the caller's own presence is recorded.
// shortcut: seats of threads no one comes back to stay in memory; a handful of strings each, until the server restarts.
func (s *Server) seat(req *inabav1.HeartbeatRequest, userID string, admin bool, now time.Time) string {
	if s.seats == nil {
		s.seats = map[string]string{}
	}
	k := req.HostId + "/" + req.ThreadId
	if req.TerminalId != "" {
		// A thread's key starts with its host's id, a real one, never with a NUL; so no thread id makes this.
		// Keyed by the caller too: the terminal module shows a terminal only to its owner, so its seat moves among
		// the owner's tabs alone, and another account naming its id sits in a seat of its own.
		k = "\x00terminal/" + req.HostId + "/" + userID + "/" + req.TerminalId
	}
	// Who holds it: a key of present, the account with its client id, so another account naming the same client id
	// is not taken for the holder.
	me := userID + "/" + req.ClientId
	holder := s.seats[k]
	if req.TerminalId == "" {
		// The host holds changes to the thread to its driver: it hears of each new one.
		defer func(was string) {
			if s.seats[k] != was {
				s.tellSeats(req.HostId)
			}
		}(holder)
	}
	// Whether a present client is on this thread or terminal.
	here := func(v *presence) bool {
		return v != nil && v.hostID == req.HostId && v.threadID == req.ThreadId && v.terminalID == req.TerminalId && now.Sub(v.seen) <= presenceTTL
	}
	if holder != "" && !here(s.present[holder]) {
		holder = ""
		delete(s.seats, k)
	}
	if req.Release && holder == me {
		holder = ""
		delete(s.seats, k)
	}
	var held *presence
	if holder != "" {
		held = s.present[holder]
	}
	// From oneself in another tab, or by an administrator; someone else hands it over by releasing it.
	mayTake := held == nil || held.userID == userID || admin
	if req.Take && mayTake && (held == nil || held.clientID == req.From || holder == me) {
		holder, held = me, s.present[me]
		s.seats[k] = holder
	}
	if req.GiveTo != "" && admin && held != nil && held.clientID == req.From {
		for key, v := range s.present {
			if v.clientID == req.GiveTo && here(v) && (req.TerminalId == "" || v.userID == userID) {
				holder, held = key, v
				s.seats[k] = holder
				break
			}
		}
	}
	if held == nil {
		return ""
	}
	return held.clientID
}

// tellSeats tells the host who drives each of its threads now, for it to refuse changes from anyone else. Called
// with s.mu held, when a seat changes and when the host connects; a holder no longer present is left out.
// shortcut: a holder that goes quiet is let go here only at the next heartbeat on its thread, so until someone
// comes back to the thread the host still holds it to them; let seats go as presence is swept if that matters.
func (s *Server) tellSeats(hostID string) {
	l := s.links[hostID]
	if l == nil {
		return
	}
	now := time.Now()
	// Above any the host was told before a restart of this server, as the time is.
	s.seatSeq = max(s.seatSeq+1, uint64(now.UnixNano()))
	req := &inabav1.SetSeatsRequest{Seq: s.seatSeq, Drivers: map[string]string{}}
	for k, holder := range s.seats {
		thread, ok := strings.CutPrefix(k, hostID+"/")
		if v := s.present[holder]; ok && v != nil && v.hostID == hostID && v.threadID == thread && v.terminalID == "" && now.Sub(v.seen) <= presenceTTL {
			req.Drivers[thread] = v.userID
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return l.session.Open() }}
		defer transport.CloseIdleConnections()
		client := inabav1connect.NewAlertServiceClient(connect.NewClient(connecthttp.NewTransport(&http.Client{Transport: transport}, "http://host")))
		// A host from before SetSeats answers Unimplemented, and holds no one to a seat, as before.
		if _, err := client.SetSeats(ctx, req); err != nil && connect.CodeOf(err) != connect.CodeUnimplemented {
			slog.Info("could not tell a host who drives its threads", "host", hostID, "error", err)
		}
	}()
}
