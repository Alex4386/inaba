package server

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/rules"
)

// maxWatchers is how many WatchNotifications calls one account keeps open at once; past it the call is refused.
const maxWatchers = 10

// watchBeat is how often an open WatchNotifications call is sent an empty notification.
const watchBeat = 30 * time.Second

// WatchNotifications streams the caller's notifications to an app that keeps its own connection
// in place of a push service: fanOut hands each one to the account's open calls, after its snoozes.
func (n notifications) WatchNotifications(ctx context.Context, _ *inabav1.WatchNotificationsRequest, stream inabav1connect.NotificationServiceWatchNotificationsServerStream) error {
	uid, err := me(ctx)
	if err != nil {
		return err
	}
	ch := make(chan *inabav1.Notification, 16)
	s := n.s
	// What was taken back lately comes right after the first, empty one: the app may have missed it while
	// its call was closed.
	if ws := s.withdrawnFor(uid); len(ws) > 0 {
		ch <- &inabav1.Notification{Withdraw: ws}
	}
	s.watchersMu.Lock()
	if len(s.watchers[uid]) >= maxWatchers {
		s.watchersMu.Unlock()
		return connect.NewError(connect.CodeResourceExhausted, "too many connections watching notifications")
	}
	if s.watchers == nil {
		s.watchers = map[string]map[chan *inabav1.Notification]struct{}{}
	}
	if s.watchers[uid] == nil {
		s.watchers[uid] = map[chan *inabav1.Notification]struct{}{}
	}
	s.watchers[uid][ch] = struct{}{}
	s.watchersMu.Unlock()
	defer func() {
		s.watchersMu.Lock()
		delete(s.watchers[uid], ch)
		delete(s.watchLive, ch)
		if len(s.watchers[uid]) == 0 {
			delete(s.watchers, uid)
		}
		s.watchersMu.Unlock()
	}()
	// An empty one at once says the call is open; then one every watchBeat keeps proxies from closing
	// it as idle, and lets the app tell a dead connection from a quiet one.
	beat := time.NewTicker(watchBeat)
	defer beat.Stop()
	m := &inabav1.Notification{}
	for {
		if err := stream.Send(m); err != nil {
			return err
		}
		// Live states held back while the call was behind go once the rest has, so after older ones.
		var held []*inabav1.Notification
		s.watchersMu.Lock()
		if len(ch) == 0 {
			for _, l := range s.watchLive[ch] {
				held = append(held, l)
			}
			delete(s.watchLive, ch)
		}
		s.watchersMu.Unlock()
		for _, l := range held {
			if err := stream.Send(l); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case m = <-ch:
		case <-beat.C:
			m = &inabav1.Notification{}
		}
	}
}

// tellWatchers hands a notification to the account's open WatchNotifications calls. One that is
// not keeping up loses it rather than holding back the others.
func (s *Server) tellWatchers(uid, hostID string, al *inabav1.Alert, m push.Message) {
	s.watchersMu.Lock()
	defer s.watchersMu.Unlock()
	for ch := range s.watchers[uid] {
		select {
		case ch <- &inabav1.Notification{Title: m.Title, Body: m.Body, Url: m.URL, Tag: m.Tag, High: m.High, HostId: hostID, ThreadId: al.ThreadId, Event: al.Event, At: timestamppb.New(time.UnixMilli(m.At))}:
		default:
		}
	}
}

// tellWatchersWithdraw hands withdrawals to the account's open WatchNotifications calls, as tellWatchers does.
func (s *Server) tellWatchersWithdraw(uid string, list []rules.Withdrawal) {
	m := &inabav1.Notification{}
	for _, w := range list {
		m.Withdraw = append(m.Withdraw, withdrawalMessage(w))
	}
	s.watchersMu.Lock()
	defer s.watchersMu.Unlock()
	for ch := range s.watchers[uid] {
		select {
		case ch <- m:
		default:
		}
	}
}

// tellWatchersLive tells the account's open WatchNotifications calls a followed turn's state
// (StartLiveActivity with no device). One that is not keeping up is not let lose it, as its end
// would leave the Live Update going: it is held, the latest of each thread, until the call catches up.
func (s *Server) tellWatchersLive(uid, hostID, threadID string, live *inabav1.LiveState) {
	s.watchersMu.Lock()
	defer s.watchersMu.Unlock()
	key := activityKey{hostID, threadID}
	for ch := range s.watchers[uid] {
		m := &inabav1.Notification{HostId: hostID, ThreadId: threadID, Live: live}
		// One held already goes after the rest: this goes in its place, not before it.
		if held := s.watchLive[ch]; held[key] != nil {
			held[key] = m
			continue
		}
		select {
		case ch <- m:
		default:
			if s.watchLive == nil {
				s.watchLive = map[chan *inabav1.Notification]map[activityKey]*inabav1.Notification{}
			}
			if s.watchLive[ch] == nil {
				s.watchLive[ch] = map[activityKey]*inabav1.Notification{}
			}
			s.watchLive[ch][key] = m
		}
	}
}
