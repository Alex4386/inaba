package server

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"golang.org/x/time/rate"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
)

const (
	// pushSlots is how many pushes may be on their way at once, across every host.
	pushSlots = 8
	// channelSlots is how many channel deliveries, retries and all, may be on their way at once.
	channelSlots = 16
	pushTimeout  = 10 * time.Second
	maxLabel     = 64
	maxTargetID  = 64
	// A host may push this many alerts at once, then one every alertEvery: hosts are run by
	// ordinary users, and one sending in a loop must not flood every member or hog the slots.
	alertBurst = 30
	alertEvery = 2 * time.Second
)

// pushHosts are the push services a browser subscription may point at. Anything else is
// refused, or the server would POST to whatever URL a user hands it.
var pushHosts = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

// notifications serves NotificationService; a type of its own, since its method names
// would otherwise sit beside the server's other services' on Server.
type notifications struct {
	inabav1connect.UnimplementedNotificationServiceHandler
	s *Server
}

// PushRelaySecret is the key the push relay seals handles with, kept in the store, for a server
// that serves the relay (push.relay_enable).
func (s *Server) PushRelaySecret() ([]byte, error) { return s.store.PushRelaySecret() }

// origin is a URL's scheme://host[:port], lowercased, or "" for one that is not an http(s) URL.
func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// relayListed says whether a relay is one the operator named in push.relay.allow.
func (s *Server) relayListed(relay string) bool {
	o := origin(relay)
	return o != "" && slices.ContainsFunc(s.cfg.PushRelays, func(a string) bool { return origin(a) == o })
}

// acceptRelay checks the relay a device names: one of push.relay.allow when it is set, else any https one.
func (s *Server) acceptRelay(relay string) error {
	switch {
	case len(relay) > 512 || origin(relay) == "":
		return connect.NewError(connect.CodeInvalidArgument, "relay_url is not an http(s) URL")
	case len(s.cfg.PushRelays) > 0 && !s.relayListed(relay):
		return connect.NewError(connect.CodePermissionDenied, "this server sends only to the push relays its operator allows (push.relay.allow)")
	case len(s.cfg.PushRelays) == 0 && !strings.HasPrefix(strings.ToLower(relay), "https://"):
		return connect.NewError(connect.CodeInvalidArgument, "relay_url must be https")
	}
	return nil
}

// setUpPush makes the senders, with the VAPID keys made on first use and kept in the store.
func (s *Server) setUpPush() error {
	public, private, err := s.store.VAPIDKeys()
	if err != nil {
		return err
	}
	// How a push service can reach whoever runs the server: its https address, or a placeholder.
	subscriber := "admin@localhost"
	if strings.HasPrefix(s.cfg.PublicURL, "https://") {
		subscriber = s.cfg.PublicURL
	}
	s.vapidPublic = public
	s.senders = map[string]push.Sender{"web": push.NewWeb(public, private, subscriber)}
	// The apps only when the operator says so: nothing leaves for a relay otherwise.
	if s.cfg.PushRelay {
		key, err := s.store.PushSigningKey()
		if err != nil {
			return err
		}
		s.relayKey = base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
		relay := push.NewRelay(key, s.relayListed)
		s.senders["apns"], s.senders["fcm"] = relay, relay
	}
	s.channels = push.NewChannels(s.cfg.NotifyPrivate)
	s.pushSlots = make(chan struct{}, pushSlots)
	s.channelSlots = make(chan struct{}, channelSlots)
	return nil
}

// alertRetryMax is the longest wait before the host's alert stream is opened again.
const alertRetryMax = time.Minute

// watchAlerts follows what happens on a host that just connected and pushes it to the people
// who can see the host, until the tunnel closes. A stream that breaks while the tunnel stays up
// is opened again, after a wait that grows while it keeps breaking.
// shortcut: alerts are not queued while the tunnel is down or the stream is being opened again, so those go unpushed, and a thread deleted then keeps its snoozes, as a deleted project always does (only ids, and they mute nothing); add a host-side outbox when missed pushes matter.
func (s *Server) watchAlerts(hostID string, l *link) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-l.session.CloseChan():
		case <-ctx.Done():
		}
		cancel()
	}()
	conn, done := l.client()
	defer done()
	client := inabav1connect.NewAlertServiceClient(conn)
	wait := time.Second
	for {
		opened := time.Now()
		err := s.followAlerts(ctx, hostID, client)
		if ctx.Err() != nil {
			return
		}
		if connect.CodeOf(err) == connect.CodeUnimplemented {
			// An older host has no alert service; it works on, without pushes.
			slog.Info("the host sends no alerts", "host", hostID, "error", err)
			return
		}
		// A stream that held a while broke by chance: open it again soon.
		if time.Since(opened) > alertRetryMax {
			wait = time.Second
		}
		slog.Info("stopped hearing the host's alerts; listening again", "host", hostID, "error", err, "in", wait)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		wait = min(2*wait, alertRetryMax)
	}
}

// followAlerts pushes the alerts of one stream from the host, until it ends.
func (s *Server) followAlerts(ctx context.Context, hostID string, client inabav1connect.AlertServiceClient) error {
	stream, err := client.WatchAlerts(ctx, &inabav1.WatchAlertsRequest{Events: []string{rules.EventAgentNotified, rules.EventThreadState},
		Threads: s.liveThreads(hostID)})
	if err != nil {
		return err
	}
	defer stream.Close()
	// Whether the host tells threads' phases; one that does sends a phase before the alert of the
	// same event, so its alerts are not read as phases once it has.
	phases := false
	for {
		al, err := stream.Receive()
		if err != nil {
			return err
		}
		phases = phases || al.Event == rules.EventThreadState
		s.liveAlert(hostID, al, phases)
		// A thread no longer waiting on its person had its question answered, or withdrawn.
		if al.Event == rules.EventThreadState && al.Message != "" && al.Message != rules.PhaseNeedsYou {
			s.withdrawAnswered(hostID, al.ThreadId)
		}
		// A phase goes to Live Activities only, past the alert budget: it reaches only the activities
		// people started on the thread, and the relay paces each device.
		if al.Event == rules.EventThreadState {
			continue
		}
		if !s.admitAlert(hostID, al) {
			slog.Warn("the host sends too many alerts; dropped one", "host", hostID, "event", al.Event)
			continue
		}
		s.fanOut(hostID, al)
	}
}

// admitAlert says whether an alert from the host may go out. Every alert spends from the host's
// budget, but a question or a failure always goes: a blocked agent that stays silent stalls the
// work. Finished turns and thread deletions past the budget are dropped; a dropped deletion only
// leaves snoozes that mute nothing.
// shortcut: a host sending questions in a loop is only slowed by the push slots, not stopped; give urgent alerts a looser limiter of their own if that is ever abused.
func (s *Server) admitAlert(hostID string, al *inabav1.Alert) bool {
	s.mu.Lock()
	if s.alertLimits == nil {
		s.alertLimits = map[string]*rate.Limiter{}
	}
	limit := s.alertLimits[hostID]
	if limit == nil {
		limit = rate.NewLimiter(rate.Every(alertEvery), alertBurst)
		s.alertLimits[hostID] = limit
	}
	s.mu.Unlock()
	allowed := limit.Allow()
	return allowed || urgent(al)
}

// urgent is whether an alert waits on its person, so it gets past rate limits and snoozes.
func urgent(al *inabav1.Alert) bool {
	return al.Event == rules.EventInputNeeded || al.Event == rules.EventTurnFailed
}

// fanOut pushes an alert to the devices and channels of everyone who can see the host, but for those who
// snoozed the thread or its project, even to those looking at the thread right now. A snooze mutes
// finished turns; a question or a failure still gets through, since a blocked agent that
// stays silent stalls the work. It returns once every device push has gone or timed out;
// channel deliveries go on after it.
// shortcut: it runs in the host's receive loop and waits on slots shared by every host, so a slow push service holds back other hosts' alerts too; give each send its own queue if that shows up.
func (s *Server) fanOut(hostID string, al *inabav1.Alert) {
	if al.Event == rules.EventThreadDeleted {
		if err := s.store.DropSnoozes(hostID, "thread", al.ThreadId); err != nil {
			slog.Warn("could not drop a deleted thread's snoozes", "host", hostID, "thread", al.ThreadId, "error", err)
		}
		if err := s.store.DeleteAgentReach(hostID, reachScope("", al.ThreadId)); err != nil {
			slog.Warn("could not drop a deleted thread's access list", "host", hostID, "thread", al.ThreadId, "error", err)
		}
		return
	}
	users, err := s.store.UsersOf(hostID)
	if err != nil {
		slog.Warn("could not tell who to notify", "host", hostID, "error", err)
		return
	}
	msg := alertMessage(hostID, al)
	var wg sync.WaitGroup
	for _, u := range users {
		if !urgent(al) && s.snoozed(u, hostID, al) {
			continue
		}
		msg := msg
		msg.At = s.pushedTo(u, hostID, al, msg.Tag)
		s.tellWatchers(u, hostID, al, msg)
		devices, err := s.store.Devices(u)
		if err != nil {
			slog.Warn("could not read the account's devices", "user", u, "error", err)
			continue
		}
		for _, d := range devices {
			s.pushSlots <- struct{}{}
			wg.Go(func() {
				defer func() { <-s.pushSlots }()
				_ = s.send(d, msg)
			})
		}
		channels, err := s.store.Channels(u)
		if err != nil {
			slog.Warn("could not read the account's channels", "user", u, "error", err)
			continue
		}
		for _, c := range channels {
			if !c.Enabled || (len(c.Events) > 0 && !slices.Contains(c.Events, al.Event)) || (c.AutomationsOnly && !al.Automation) {
				continue
			}
			// Not waited for and on slots of their own: a channel's retries take up to 45 seconds,
			// and must not hold back devices or the host's next alert.
			s.deliveries.Go(func() {
				s.channelSlots <- struct{}{}
				defer func() { <-s.channelSlots }()
				_ = s.deliver(&c, hostID, al, msg)
			})
		}
	}
	wg.Wait()
}

// send pushes one message to one device, forgetting a device its push service says is gone. A
// withdrawal, or a restart's wake, goes to a sender that can take one back, as a push that shows nothing,
// and to no other.
func (s *Server) send(d store.PushDevice, msg push.Message) error {
	sender := s.senders[d.Platform]
	if sender == nil {
		return errors.New("no sender for " + d.Platform)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
	defer cancel()
	var err error
	switch w, ok := sender.(push.Withdrawer); {
	case len(msg.Withdraw) == 0 && !msg.Restarted:
		err = sender.Send(ctx, d, msg)
	case ok:
		err = w.Withdraw(ctx, d, msg)
	default:
		return nil
	}
	switch {
	case errors.Is(err, push.ErrGone):
		if err := s.store.DeleteDevice("", d.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			slog.Warn("could not forget a gone device", "device", d.ID, "error", err)
		}
	case err != nil:
		slog.Info("could not push to a device", "device", d.ID, "error", err)
	default:
		_ = s.store.TouchDevice(d.ID)
	}
	return err
}

func (s *Server) snoozed(userID, hostID string, al *inabav1.Alert) bool {
	snoozes, err := s.store.Snoozes(userID, hostID)
	if err != nil {
		return false
	}
	for _, z := range snoozes {
		if (z.Kind == "thread" && z.TargetID == al.ThreadId) || (z.Kind == "project" && al.ProjectId != "" && z.TargetID == al.ProjectId) {
			return true
		}
	}
	return false
}

// alertMessage is what a device shows for an alert.
// shortcut: the text is English, made here; send the event and let the service worker word it when a second language matters.
func alertMessage(hostID string, al *inabav1.Alert) push.Message {
	title := al.ThreadTitle
	if al.Event == rules.EventAgentNotified && al.Title != "" {
		title = al.Title
	}
	if title == "" {
		title = "Thread"
	}
	if al.ProjectName != "" {
		title = al.ProjectName + " · " + title
	}
	// One tag per thread and kind of event: a later "Finished" must not take the place of a
	// question still waiting on screen, or of one still queued at the push service.
	// The web UI's thread route (paths.thread in web/src/App.tsx) under its /ui base.
	m := push.Message{Title: title, Tag: al.ThreadId + "/" + al.Event, URL: "/ui/hosts/" + url.PathEscape(hostID) + "/threads/" + url.PathEscape(al.ThreadId)}
	switch al.Event {
	case rules.EventInputNeeded:
		m.Body, m.High = "Needs your input", true
		if al.Message != "" {
			m.Body += ": " + al.Message
		}
	case rules.EventTurnFailed:
		m.Body = "Failed: " + al.Error
	case rules.EventAgentNotified:
		m.Body = al.Message
	default:
		// What the agent said last, from a host that sends it; else only that it finished.
		m.Body = cmp.Or(al.Message, "Finished")
	}
	if al.Automation {
		m.Body = "Automation · " + m.Body
	}
	return m
}

// me is the signed-in caller's id; the control socket and webhooks have no devices.
func me(ctx context.Context) (string, error) {
	if id := userID(ctx); id != "" {
		return id, nil
	}
	return "", connect.NewError(connect.CodeUnauthenticated, "sign in to get notifications")
}

func (n notifications) GetPushConfig(ctx context.Context, _ *inabav1.GetPushConfigRequest) (*inabav1.GetPushConfigResponse, error) {
	if _, err := me(ctx); err != nil {
		return nil, err
	}
	return &inabav1.GetPushConfigResponse{VapidPublicKey: n.s.vapidPublic, RelayEnabled: n.s.cfg.PushRelay, RelayKey: n.s.relayKey}, nil
}

var platforms = map[string]inabav1.PushPlatform{"web": inabav1.PushPlatform_PUSH_PLATFORM_WEB, "apns": inabav1.PushPlatform_PUSH_PLATFORM_APNS, "fcm": inabav1.PushPlatform_PUSH_PLATFORM_FCM}

func deviceMessage(d *store.PushDevice) *inabav1.PushDevice {
	m := &inabav1.PushDevice{Id: d.ID, Platform: platforms[d.Platform], Label: d.Label, Endpoint: d.Endpoint, CreatedAt: timestamppb.New(d.CreatedAt)}
	if d.LastUsedAt != nil {
		m.LastUsedAt = timestamppb.New(*d.LastUsedAt)
	}
	return m
}

// validEndpoint says whether a web push endpoint is on a known push service, over https.
func validEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(endpoint) > 1024 {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, allowed := range pushHosts {
		if host == allowed || (strings.HasPrefix(allowed, ".") && strings.HasSuffix(host, allowed)) {
			return true
		}
	}
	return false
}

// keyBytes decodes a subscription key, base64url with or without padding, and checks its length.
func keyBytes(key string, n int) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key, "="))
	return err == nil && len(b) == n
}

// p256Key says whether key, base64url, is an uncompressed P-256 point a notification can be sealed to.
func p256Key(key string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key, "="))
	return err == nil && len(b) == 65 && pushseal.ValidKey(b)
}

func (n notifications) RegisterDevice(ctx context.Context, req *inabav1.RegisterDeviceRequest) (*inabav1.PushDevice, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	platform := ""
	switch req.Platform {
	case inabav1.PushPlatform_PUSH_PLATFORM_WEB:
		platform = "web"
		if !validEndpoint(req.Endpoint) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "the endpoint is not a known push service")
		}
		// An uncompressed P-256 point and a 16-byte secret, as RFC 8291 has them.
		if !keyBytes(req.P256Dh, 65) || !keyBytes(req.Auth, 16) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "the subscription's keys are not valid")
		}
	case inabav1.PushPlatform_PUSH_PLATFORM_APNS, inabav1.PushPlatform_PUSH_PLATFORM_FCM:
		platform = map[inabav1.PushPlatform]string{inabav1.PushPlatform_PUSH_PLATFORM_APNS: "apns", inabav1.PushPlatform_PUSH_PLATFORM_FCM: "fcm"}[req.Platform]
		if !n.s.cfg.PushRelay {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "this server sends the apps no notifications: push.relay.enable is off")
		}
		if err := n.s.acceptRelay(req.RelayUrl); err != nil {
			return nil, err
		}
		// The relay's handle, base64url; and the key the app's notifications are sealed to: X25519, or on an iPhone or
		// iPad a P-256 key in its Secure Enclave, which its Live Activity's widget can use (pushseal). An app refused
		// that one, by a server from before it, registers its X25519 key instead.
		if !relayHandle(req.Endpoint) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "the endpoint is not a push relay handle")
		}
		if !keyBytes(req.PublicKey, 32) && (platform != "apns" || !p256Key(req.PublicKey)) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "public_key is not an X25519 key")
		}
		req.P256Dh, req.Auth = req.PublicKey, ""
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "platform must be web, apns or fcm")
	}
	label := strings.TrimSpace(req.Label)
	if utf8.RuneCountInString(label) > maxLabel || !utf8.ValidString(label) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a label is at most 64 characters")
	}
	d := &store.PushDevice{UserID: uid, Platform: platform, Endpoint: req.Endpoint, P256dh: req.P256Dh, Auth: req.Auth, Label: label}
	// It goes with the sign-in that registered it: a revoked or expired sign-in stops its pushes.
	if p := currentUser(ctx); p.token != nil {
		d.TokenID = p.token.ID
	}
	if platform != "web" {
		d.Relay = req.RelayUrl
	}
	if err := n.s.store.RegisterDevice(d); errors.Is(err, store.ErrTooMany) {
		return nil, connect.NewError(connect.CodeResourceExhausted, "an account has at most 20 devices; remove one first")
	} else if err != nil {
		return nil, internal("could not save the device", err)
	}
	return deviceMessage(d), nil
}

func (n notifications) ListDevices(ctx context.Context, _ *inabav1.ListDevicesRequest) (*inabav1.ListDevicesResponse, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	devices, err := n.s.store.Devices(uid)
	if err != nil {
		return nil, internal("could not read the devices", err)
	}
	res := &inabav1.ListDevicesResponse{}
	for i := range devices {
		res.Devices = append(res.Devices, deviceMessage(&devices[i]))
	}
	return res, nil
}

func (n notifications) DeleteDevice(ctx context.Context, req *inabav1.DeleteDeviceRequest) (*inabav1.DeleteDeviceResponse, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	if err := n.s.store.DeleteDevice(uid, req.Id); errors.Is(err, store.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "no device "+req.Id)
	} else if err != nil {
		return nil, internal("could not remove the device", err)
	}
	return &inabav1.DeleteDeviceResponse{}, nil
}

func (n notifications) TestDevice(ctx context.Context, req *inabav1.TestDeviceRequest) (*inabav1.TestDeviceResponse, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	d, err := n.s.store.Device(uid, req.Id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "no device "+req.Id)
	} else if err != nil {
		return nil, internal("could not read the device", err)
	}
	if err := n.s.send(*d, push.Message{Title: "inaba", Body: "Test notification", URL: "/ui/", Tag: "test"}); errors.Is(err, push.ErrGone) {
		return nil, connect.NewError(connect.CodeNotFound, "the device unsubscribed; it was removed")
	} else if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "the push service did not take the notification")
	}
	return &inabav1.TestDeviceResponse{}, nil
}

var snoozeKinds = map[inabav1.SnoozeKind]string{inabav1.SnoozeKind_SNOOZE_KIND_PROJECT: "project", inabav1.SnoozeKind_SNOOZE_KIND_THREAD: "thread"}

// snoozeTarget checks what a snooze call names: a host the caller can see, a kind, and an id.
// The id itself is the host's, which the server does not check; a wrong one only mutes nothing.
func (n notifications) snoozeTarget(ctx context.Context, hostID string, kind inabav1.SnoozeKind, targetID string) (uid, kindName string, err error) {
	if uid, err = me(ctx); err != nil {
		return "", "", err
	}
	if _, err := n.s.reachable(ctx, hostID); err != nil {
		return "", "", err
	}
	if kindName = snoozeKinds[kind]; kindName == "" {
		return "", "", connect.NewError(connect.CodeInvalidArgument, "a snooze is of a project or a thread")
	}
	if targetID == "" || len(targetID) > maxTargetID {
		return "", "", connect.NewError(connect.CodeInvalidArgument, "a target id is 1 to 64 characters")
	}
	return uid, kindName, nil
}

func snoozeMessage(z *store.Snooze) *inabav1.Snooze {
	m := &inabav1.Snooze{HostId: z.HostID, TargetId: z.TargetID, Kind: inabav1.SnoozeKind_SNOOZE_KIND_THREAD}
	if z.Kind == "project" {
		m.Kind = inabav1.SnoozeKind_SNOOZE_KIND_PROJECT
	}
	if z.Until != nil {
		m.Until = timestamppb.New(*z.Until)
	}
	return m
}

func (n notifications) ListSnoozes(ctx context.Context, req *inabav1.ListSnoozesRequest) (*inabav1.ListSnoozesResponse, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := n.s.reachable(ctx, req.HostId); err != nil {
		return nil, err
	}
	snoozes, err := n.s.store.Snoozes(uid, req.HostId)
	if err != nil {
		return nil, internal("could not read the snoozes", err)
	}
	res := &inabav1.ListSnoozesResponse{}
	for i := range snoozes {
		res.Snoozes = append(res.Snoozes, snoozeMessage(&snoozes[i]))
	}
	return res, nil
}

func (n notifications) SetSnooze(ctx context.Context, req *inabav1.Snooze) (*inabav1.Snooze, error) {
	uid, kind, err := n.snoozeTarget(ctx, req.HostId, req.Kind, req.TargetId)
	if err != nil {
		return nil, err
	}
	z := &store.Snooze{UserID: uid, HostID: req.HostId, Kind: kind, TargetID: req.TargetId, CreatedAt: time.Now()}
	if req.Until != nil {
		until := req.Until.AsTime()
		if !until.After(time.Now()) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a snooze wakes in the future")
		}
		z.Until = &until
	}
	if err := n.s.store.SetSnooze(z); err != nil {
		return nil, internal("could not save the snooze", err)
	}
	return snoozeMessage(z), nil
}

func (n notifications) ClearSnooze(ctx context.Context, req *inabav1.ClearSnoozeRequest) (*inabav1.ClearSnoozeResponse, error) {
	uid, kind, err := n.snoozeTarget(ctx, req.HostId, req.Kind, req.TargetId)
	if err != nil {
		return nil, err
	}
	if err := n.s.store.ClearSnooze(uid, req.HostId, kind, req.TargetId); err != nil {
		return nil, internal("could not clear the snooze", err)
	}
	return &inabav1.ClearSnoozeResponse{}, nil
}
