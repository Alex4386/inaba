package host

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// Auto-resume after a usage limit: a turn the agent's usage limit stopped goes on by itself once the limit
// resets, where the thread's, else its project's, else the host's setting says so. Each level is a row of
// host_settings: autoResumeKey for the host's, with ":p:" and a project id or ":t:" and a thread id after it.
const autoResumeKey = "auto_resume"

// limitResumePrompt is what the host sends, as the person would, once the limit has reset.
const limitResumePrompt = "continue"

// limitSlack is waited past the time the limit says it resets, which it gives to the minute.
const limitSlack = time.Minute

// limitPast is how long ago a reset read from the text may be and still be today's, as clocks differ.
const limitPast = time.Hour

// limitResets finds the reset time in Claude Code's usage-limit text: "· resets 3:30pm (Asia/Seoul)", "· resets
// 9am", "· resets Dec 18, 3pm" or "· resets Dec 18, 2027, 3:30 PM", the time zone optional.
var limitResets = regexp.MustCompile(`(?i)·\s*resets\s+(?:at\s+)?(?:([a-z]{3})[a-z]*\s+(\d{1,2}),?\s+(?:(\d{4}),?\s+)?(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*([ap]m)\b(?:\s*\(([^)]+)\))?`)

// limitReset is when to go on after a turn that ended in errText, as the agent's usage limit says it resets, a
// minute late: from the ACP error's data where it gives the time, else from the limit's text, raw or in that
// error's JSON (ACP v1 keeps the whole error). A time of day more than an hour past is tomorrow's, a date next
// year's; one just past (a host clock ahead of the agent's) is a minute from now. A time without a zone is the
// host's. False when errText is no usage limit.
func limitReset(errText string, now time.Time) (time.Time, bool) {
	var rpcErr struct {
		Message string
		Data    struct {
			ErrorKind string
			ResetsAt  string
			RateLimit struct {
				Status   string
				ResetsAt int64
			}
		}
	}
	if json.Unmarshal([]byte(errText), &rpcErr) == nil {
		if rpcErr.Data.ErrorKind == "rate_limit" {
			// Not before a minute from now, so an agent that keeps giving a time gone by is not sent "continue" on end.
			if at, err := time.Parse(time.RFC3339, rpcErr.Data.ResetsAt); err == nil {
				return later(at.Add(limitSlack), now.Add(limitSlack)), true
			}
			// The turn's latest rate_limit_event, whatever it said: only a rejected one is the limit that stopped it.
			if rl := rpcErr.Data.RateLimit; rl.Status == "rejected" && rl.ResetsAt > 0 {
				return later(time.Unix(rl.ResetsAt, 0).Add(limitSlack), now.Add(limitSlack)), true
			}
		}
		errText = rpcErr.Message
	}
	// Newer runtimes put a narrow no-break space before AM and PM.
	errText = strings.NewReplacer(" ", " ", " ", " ").Replace(errText)
	m := limitResets.FindStringSubmatch(errText)
	if m == nil {
		return time.Time{}, false
	}
	hour, _ := strconv.Atoi(m[4])
	minute, _ := strconv.Atoi(cmp.Or(m[5], "0"))
	if hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}, false
	}
	hour %= 12
	if strings.EqualFold(m[6], "pm") {
		hour += 12
	}
	// shortcut: a zone the host's zoneinfo lacks (Windows without Go's) is taken as the host's own; embed time/tzdata if agents run elsewhere.
	loc := now.Location()
	if m[7] != "" {
		if l, err := time.LoadLocation(strings.TrimSpace(m[7])); err == nil {
			loc = l
		}
	}
	today := now.In(loc)
	if m[1] == "" {
		at := time.Date(today.Year(), today.Month(), today.Day(), hour, minute, 0, 0, loc).Add(limitSlack)
		if at.Before(now.Add(-limitPast)) {
			at = at.AddDate(0, 0, 1)
		}
		return later(at, now.Add(limitSlack)), true
	}
	month, err := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
	day, _ := strconv.Atoi(m[2])
	if err != nil || day < 1 || day > 31 {
		return time.Time{}, false
	}
	year, _ := strconv.Atoi(cmp.Or(m[3], strconv.Itoa(today.Year())))
	at := time.Date(year, month.Month(), day, hour, minute, 0, 0, loc).Add(limitSlack)
	if m[3] == "" && at.Before(now.Add(-limitPast)) {
		at = at.AddDate(1, 0, 0)
	}
	return later(at, now.Add(limitSlack)), true
}

func later(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

// autoResumes is whether a turn of the thread stopped by a usage limit goes on by itself: the thread's setting,
// else its project's, else the host's; off when none is set.
func (h *Host) autoResumes(meta *inabav1.Thread) bool {
	keys := []string{autoResumeKey + ":t:" + meta.Id}
	if meta.ProjectId != "" {
		keys = append(keys, autoResumeKey+":p:"+meta.ProjectId)
	}
	for _, key := range append(keys, autoResumeKey) {
		if v := h.setting(key); v != "" {
			return v == "1"
		}
	}
	return false
}

func (h *Host) GetAutoResume(context.Context, *inabav1.GetAutoResumeRequest) (*inabav1.AutoResumes, error) {
	res := &inabav1.AutoResumes{Projects: map[string]bool{}, Threads: map[string]bool{}}
	if h.projects == nil || h.projects.db == nil {
		return res, nil
	}
	var rows []settingRow
	if err := h.projects.db.Where("key = ? OR key LIKE ?", autoResumeKey, autoResumeKey+":%").Find(&rows).Error; err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read the setting").WithCause(err)
	}
	for _, row := range rows {
		on := row.Value == "1"
		switch rest := strings.TrimPrefix(row.Key, autoResumeKey); {
		case rest == "":
			res.Host = on
		case strings.HasPrefix(rest, ":p:"):
			res.Projects[rest[3:]] = on
		case strings.HasPrefix(rest, ":t:"):
			res.Threads[rest[3:]] = on
		}
	}
	return res, nil
}

// SetAutoResume sets one level; a thread's is held to its seat by the API's interceptor (seated).
func (h *Host) SetAutoResume(ctx context.Context, req *inabav1.SetAutoResumeRequest) (*inabav1.AutoResumes, error) {
	key := autoResumeKey
	switch {
	case req.ThreadId != "" && req.ProjectId != "":
		return nil, connect.NewError(connect.CodeInvalidArgument, "set a thread's or a project's, not both")
	case req.ThreadId != "":
		if _, err := h.thread(req.ThreadId); err != nil {
			return nil, err
		}
		key += ":t:" + req.ThreadId
	case req.ProjectId != "":
		if err := may(ctx, rpc.PermProjects); err != nil {
			return nil, err
		}
		if h.projects == nil {
			return nil, errNoProjects
		}
		if p, _ := h.projects.Get(req.ProjectId); p == nil {
			return nil, connect.NewError(connect.CodeNotFound, "no project "+req.ProjectId)
		}
		key += ":p:" + req.ProjectId
	default:
		if err := may(ctx, rpc.PermHostSettings); err != nil {
			return nil, err
		}
	}
	var err error
	switch {
	case req.On == nil:
		err = h.dropSetting(key)
	case *req.On:
		err = h.saveSetting(key, "1")
	default:
		err = h.saveSetting(key, "0")
	}
	if err != nil {
		return nil, err
	}
	// Turned off somewhere, the resumes planned where it no longer holds are called off.
	h.mu.Lock()
	threads := slices.Collect(maps.Values(h.threads))
	h.mu.Unlock()
	for _, t := range threads {
		if meta := t.snapshot(); meta.ResumeAt != nil && !h.autoResumes(meta) {
			t.cancelResume()
		}
	}
	return h.GetAutoResume(ctx, nil)
}

// dropSetting forgets one of the host's settings, as for a thread or project deleted.
func (h *Host) dropSetting(key string) error {
	if h.projects == nil || h.projects.db == nil {
		return connect.NewError(connect.CodeFailedPrecondition, "this host keeps no settings")
	}
	if err := h.projects.db.Delete(&settingRow{Key: key}).Error; err != nil {
		return connect.NewError(connect.CodeInternal, "could not save the setting").WithCause(err)
	}
	return nil
}

func (h *Host) CancelResume(_ context.Context, req *inabav1.CancelResumeRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.cancelResume()
	return t.snapshot(), nil
}

// planResume plans a resume, as the turn that just ended in errText met the agent's usage limit and auto-resume
// is on for the thread. Its queue waits too, as it would only meet the limit again. The caller holds t.mu.
func (t *thread) planResume(errText string, now time.Time) {
	if t.copying || t.autoResume == nil || t.meta.Mode != inabav1.ThreadMode_THREAD_MODE_STRUCTURED {
		return
	}
	at, ok := limitReset(errText, now)
	if !ok || !t.autoResume(t.meta) {
		return
	}
	t.meta.ResumeAt = timestamppb.New(at)
	t.meta.QueuePaused = len(t.meta.Queue) > 0
	t.armResume()
}

// armResume sets the timer of the planned resume; one already due goes now. The caller holds t.mu.
func (t *thread) armResume() {
	if t.resumeTimer != nil {
		t.resumeTimer.Stop()
	}
	at := t.meta.ResumeAt.AsTime()
	t.resumeTimer = time.AfterFunc(time.Until(at), func() { t.resumeAfterLimit(at) })
}

// clearResume drops the planned resume, saying whether there was one. The caller holds t.mu and saves.
func (t *thread) clearResume() bool {
	if t.resumeTimer != nil {
		t.resumeTimer.Stop()
		t.resumeTimer = nil
	}
	was := t.meta.ResumeAt != nil
	t.meta.ResumeAt = nil
	return was
}

// cancelResume calls off the planned resume and tells everyone watching; the queue stays as it is.
func (t *thread) cancelResume() {
	t.mu.Lock()
	was := t.clearResume()
	if was {
		t.save.meta(t.meta)
	}
	t.mu.Unlock()
	if was {
		t.queueChanged()
	}
}

// resumeAfterLimit sends "continue" for the resume planned at at, if it still is and still wanted, with its queue
// let go after it; a thread not idle is tried again a minute later. A host closing keeps the plan for its next
// start (ResumeTurns).
func (t *thread) resumeAfterLimit(at time.Time) {
	t.op.Lock()
	defer t.op.Unlock()
	t.mu.Lock()
	if t.deleted || t.closing || t.closed || t.meta.ResumeAt == nil || !t.meta.ResumeAt.AsTime().Equal(at) {
		t.mu.Unlock()
		return
	}
	structured := t.meta.Mode == inabav1.ThreadMode_THREAD_MODE_STRUCTURED
	// Archived, or the setting no longer on where the thread is (its project deleted, say): called off.
	wanted := structured && t.meta.Labels["archived"] == "" && t.autoResume(t.meta)
	if wanted && t.meta.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE {
		// Busy with no turn of its own, as with a background agent's question open: tried again shortly.
		t.meta.ResumeAt = timestamppb.New(time.Now().Add(limitSlack))
		t.armResume()
		t.save.meta(t.meta)
		t.mu.Unlock()
		t.queueChanged()
		return
	}
	t.clearResume()
	if wanted {
		id := randomID()
		t.meta.Queue = append([]*inabav1.QueuedMessage{{Id: id, Text: limitResumePrompt}}, t.meta.Queue...)
		t.meta.QueuePaused = false
		// Sent as the person whose turn met the limit would have; none after a restart, as for any message queued then.
		if t.askers == nil {
			t.askers = map[string]func(string) bool{}
		}
		t.askers[id] = t.asker
	}
	t.save.meta(t.meta)
	t.mu.Unlock()
	if !wanted {
		t.queueChanged()
		return
	}
	t.runNext()
}
