package host

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/selfupdate"
	"github.com/Alex4386/inaba/internal/version"
)

const (
	updateHoursKey = "update_check_hours"
	// Followed by the account id: each person ignores a version for themselves.
	updateIgnoredKey = "update_ignored:"
)

// updateEvery is the hours an automatic check may be set to; 0 is off.
var updateEvery = []uint32{0, 1, 6, 24, 168}

// latestBuild finds the newest build of a channel for how this host is installed; tests
// put a fake in its place so they do not ask GitHub.
var latestBuild = func(ctx context.Context, channel string) (*selfupdate.Build, error) {
	t, err := selfupdate.Here()
	if err != nil {
		return nil, err
	}
	if why := t.Refusal(); why != "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, why)
	}
	return selfupdate.Latest(ctx, channel, t.Kind)
}

// foundUpdate is the newest build of the running build's channel, as last found.
// shortcut: kept in memory, so a restarted host asks GitHub again before it can tell; persist it if hosts restart often.
type foundUpdate struct {
	latest    string
	available bool
	checked   time.Time
}

// setting reads one of the host's settings, "" when it was never set.
func (h *Host) setting(key string) string {
	if h.projects == nil || h.projects.db == nil {
		return ""
	}
	var row settingRow
	if err := h.projects.db.Limit(1).Find(&row, "key = ?", key).Error; err != nil {
		return ""
	}
	return row.Value
}

func (h *Host) saveSetting(key, value string) error {
	if h.projects == nil || h.projects.db == nil {
		return connect.NewError(connect.CodeFailedPrecondition, "this host keeps no settings")
	}
	if err := h.projects.db.Save(&settingRow{Key: key, Value: value}).Error; err != nil {
		return connect.NewError(connect.CodeInternal, "could not save the setting").WithCause(err)
	}
	return nil
}

func (h *Host) updateHours() uint32 {
	n, _ := strconv.ParseUint(h.setting(updateHoursKey), 10, 32)
	return uint32(n)
}

// noteLatest remembers what a check of the running build's channel found.
func (h *Host) noteLatest(channel string, b *selfupdate.Build, at time.Time) {
	now := version.String()
	if channel != selfupdate.ChannelOf(now) {
		return
	}
	h.mu.Lock()
	h.found = foundUpdate{latest: b.Version, available: !b.Current(now), checked: at}
	h.mu.Unlock()
}

// checkForUpdate asks GitHub for a newer build when the automatic check is on and it is
// time. A nightly is left alone: it is fetched with the gh sign-in, which is asked for each time.
func (h *Host) checkForUpdate(now time.Time) {
	h.checking.Lock()
	defer h.checking.Unlock()
	every := time.Duration(h.updateHours()) * time.Hour
	channel := selfupdate.ChannelOf(version.String())
	h.mu.Lock()
	last := h.found.checked
	h.mu.Unlock()
	if every == 0 || channel == selfupdate.Nightly || now.Sub(last) < every {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := latestBuild(ctx, channel)
	if err != nil {
		slog.Warn("could not check for an update", "error", err)
		return
	}
	// The tick's time, not the clock's after GitHub answered, so an hourly check is not put off to the next tick.
	h.noteLatest(channel, b, now)
}

// updateCheck is what GetUpdateCheck answers the caller.
func (h *Host) updateCheck(ctx context.Context) *inabav1.UpdateCheck {
	now := version.String()
	h.mu.Lock()
	f := h.found
	h.mu.Unlock()
	res := &inabav1.UpdateCheck{EveryHours: h.updateHours(), Current: now, Channel: selfupdate.ChannelOf(now), Latest: f.latest, Available: f.available}
	if !f.checked.IsZero() {
		res.CheckedAt = timestamppb.New(f.checked)
	}
	if user, _ := rpc.Caller(ctx); user != "" {
		res.Ignored = h.setting(updateIgnoredKey + user)
	}
	res.Tell = res.EveryHours > 0 && res.Available && res.Latest != res.Ignored
	return res
}

func (h *Host) GetUpdateCheck(ctx context.Context, _ *inabav1.GetUpdateCheckRequest) (*inabav1.UpdateCheck, error) {
	if may(ctx, rpc.PermRestart) != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, "only the host's owner or an administrator can update it")
	}
	return h.updateCheck(ctx), nil
}

func (h *Host) SetUpdateCheck(ctx context.Context, req *inabav1.UpdateCheck) (*inabav1.UpdateCheck, error) {
	if may(ctx, rpc.PermRestart) != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, "only the host's owner or an administrator can update it")
	}
	if !slices.Contains(updateEvery, req.EveryHours) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "check every 1, 6, 24 or 168 hours, or 0 for never")
	}
	if err := h.saveSetting(updateHoursKey, strconv.FormatUint(uint64(req.EveryHours), 10)); err != nil {
		return nil, err
	}
	// Turned on, or due sooner, it checks now rather than at the loop's next tick an hour off,
	// and before answering, so the caller's next ask already hears what it found.
	h.checkForUpdate(time.Now())
	return h.updateCheck(ctx), nil
}

func (h *Host) IgnoreUpdate(ctx context.Context, req *inabav1.IgnoreUpdateRequest) (*inabav1.UpdateCheck, error) {
	if may(ctx, rpc.PermRestart) != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, "only the host's owner or an administrator can update it")
	}
	if len(req.Version) > 200 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "that is no version")
	}
	// The machine's own socket is nobody in particular, so there is no one to remember it for.
	if user, _ := rpc.Caller(ctx); user != "" {
		if err := h.saveSetting(updateIgnoredKey+user, req.Version); err != nil {
			return nil, err
		}
	}
	return h.updateCheck(ctx), nil
}
