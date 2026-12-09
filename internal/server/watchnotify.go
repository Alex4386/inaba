package server

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/push"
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
		case ch <- &inabav1.Notification{Title: m.Title, Body: m.Body, Url: m.URL, Tag: m.Tag, High: m.High, HostId: hostID, ThreadId: al.ThreadId, Event: al.Event}:
		default:
		}
	}
}

// tellWatchersLive tells the account's open WatchNotifications calls a followed turn's state
// (StartLiveActivity with no device). One that is not keeping up loses it, as a notification.
func (s *Server) tellWatchersLive(uid, hostID, threadID string, live *inabav1.LiveState) {
	s.watchersMu.Lock()
	defer s.watchersMu.Unlock()
	for ch := range s.watchers[uid] {
		select {
		case ch <- &inabav1.Notification{HostId: hostID, ThreadId: threadID, Live: live}:
		default:
		}
	}
}
