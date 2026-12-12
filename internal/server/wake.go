package server

import (
	"log/slog"
	"sync"
	"time"

	"github.com/Alex4386/inaba/internal/push"
)

// After a start, the apps are woken wakeAfterHost after the first host is back, or wakeAtMost after
// the start with none back. Hosts a restart dropped try again 3 seconds on, doubling to a minute, so a
// quick restart has them back within seconds, together, and a long one within a minute of the server
// coming up: the wait lets the rest of that wave connect and open their alert streams, so the apps'
// reads of their threads find them there. Woken earlier, nothing is lost: an activity given again before
// its host is back is told its thread's state when the host's alert stream opens (liveThreads).
var (
	wakeAfterHost = 10 * time.Second
	wakeAtMost    = 2 * time.Minute
)

// WakeApps wakes, once, the app devices of every account after the server started, by a push that shows
// nothing, as a withdrawal is pushed: the server forgot the Live Activities they follow, and they give them
// again, so a turn that ends now still ends on the Lock Screen. Every device, as which have activities is
// what was forgotten; one push each, well within the relay's budget for a device. Run it once, for the
// server that serves.
func (s *Server) WakeApps() {
	s.spawn(func() {
		start := time.NewTimer(wakeAtMost)
		defer start.Stop()
		select {
		case <-s.hostBack:
		case <-start.C:
		case <-s.life.Done():
			return
		}
		select {
		case <-time.After(wakeAfterHost):
		case <-s.life.Done():
			return
		}
		s.wakeApps()
	})
}

func (s *Server) wakeApps() {
	users, err := s.store.Users()
	if err != nil {
		slog.Warn("could not read the accounts to wake their apps", "error", err)
		return
	}
	var wg sync.WaitGroup
	for _, u := range users {
		devices, err := s.store.Devices(u.ID)
		if err != nil {
			slog.Warn("could not read the account's devices", "user", u.ID, "error", err)
			continue
		}
		for _, d := range devices {
			// The apps', through the relay; a browser follows no activity. send skips a platform with no relay.
			if d.Platform != "apns" && d.Platform != "fcm" {
				continue
			}
			// A server closing stops the wake: Close waits for it.
			select {
			case s.pushSlots <- struct{}{}:
			case <-s.life.Done():
				wg.Wait()
				return
			}
			wg.Go(func() {
				defer func() { <-s.pushSlots }()
				_ = s.send(d, push.Message{Restarted: true})
			})
		}
	}
	wg.Wait()
}
