package host

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/rules"
)

// Auto-continue: a turn that ends offering suggestions (PromptSuggestions) sends the first one by itself after a
// wait, where the thread's, else its project's, else the host's setting says so. Each level is a row of
// host_settings, as auto-resume's: autoContinueKey for the host's, with ":p:" and a project id or ":t:" and a
// thread id after it, its value "1" or "0" for on or off and ":" and the minutes to wait, 0 following the level below.
const autoContinueKey = "auto_continue"

// continueWait is the wait when no level sets one.
const continueWait = 10 * time.Minute

func formatAutoContinue(c *inabav1.AutoContinue) string {
	on := "0"
	if c.On {
		on = "1"
	}
	return fmt.Sprintf("%s:%d", on, c.WaitMinutes)
}

func parseAutoContinue(v string) *inabav1.AutoContinue {
	on, minutes, _ := strings.Cut(v, ":")
	m, _ := strconv.ParseUint(minutes, 10, 32)
	return &inabav1.AutoContinue{On: on == "1", WaitMinutes: uint32(m)}
}

// autoContinues is whether the thread sends its first suggestion by itself, and after how long: on from the
// narrowest level set, the wait from the narrowest that sets one. Off when none is set.
func (h *Host) autoContinues(meta *inabav1.Thread) (bool, time.Duration) {
	keys := []string{autoContinueKey + ":t:" + meta.Id}
	if meta.ProjectId != "" {
		keys = append(keys, autoContinueKey+":p:"+meta.ProjectId)
	}
	var on *bool
	wait := time.Duration(0)
	for _, key := range append(keys, autoContinueKey) {
		v := h.setting(key)
		if v == "" {
			continue
		}
		c := parseAutoContinue(v)
		if on == nil {
			on = &c.On
		}
		if wait == 0 && c.WaitMinutes > 0 {
			wait = time.Duration(c.WaitMinutes) * time.Minute
		}
	}
	if wait == 0 {
		wait = continueWait
	}
	return on != nil && *on, wait
}

func (h *Host) GetAutoContinue(context.Context, *inabav1.GetAutoContinueRequest) (*inabav1.AutoContinues, error) {
	res := &inabav1.AutoContinues{Host: &inabav1.AutoContinue{}, Projects: map[string]*inabav1.AutoContinue{}, Threads: map[string]*inabav1.AutoContinue{}}
	if h.projects == nil || h.projects.db == nil {
		return res, nil
	}
	var rows []settingRow
	if err := h.projects.db.Where("key = ? OR key LIKE ?", autoContinueKey, autoContinueKey+":%").Find(&rows).Error; err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not read the setting").WithCause(err)
	}
	for _, row := range rows {
		c := parseAutoContinue(row.Value)
		switch rest := strings.TrimPrefix(row.Key, autoContinueKey); {
		case rest == "":
			res.Host = c
		case strings.HasPrefix(rest, ":p:"):
			res.Projects[rest[3:]] = c
		case strings.HasPrefix(rest, ":t:"):
			res.Threads[rest[3:]] = c
		}
	}
	return res, nil
}

// SetAutoContinue sets one level; a thread's is held to its seat by the API's interceptor (seated).
func (h *Host) SetAutoContinue(ctx context.Context, req *inabav1.SetAutoContinueRequest) (*inabav1.AutoContinues, error) {
	key := autoContinueKey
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
	case req.Setting == nil && key != autoContinueKey:
		err = h.dropSetting(key)
	case req.Setting == nil:
		err = h.saveSetting(key, "0:0")
	default:
		err = h.saveSetting(key, formatAutoContinue(req.Setting))
	}
	if err != nil {
		return nil, err
	}
	// Turned off somewhere, the sends planned where it no longer holds are called off.
	h.mu.Lock()
	threads := slices.Collect(maps.Values(h.threads))
	h.mu.Unlock()
	for _, t := range threads {
		if meta := t.snapshot(); meta.ContinueAt != nil {
			if on, _ := h.autoContinues(meta); !on {
				t.cancelContinue()
			}
		}
	}
	return h.GetAutoContinue(ctx, nil)
}

func (h *Host) SendContinueNow(_ context.Context, req *inabav1.SendContinueNowRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	at := t.meta.ContinueAt
	t.mu.Unlock()
	if at == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "nothing is planned to be sent")
	}
	t.continueAfterWait(at.AsTime())
	return t.snapshot(), nil
}

func (h *Host) CancelContinue(_ context.Context, req *inabav1.CancelContinueRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.cancelContinue()
	return t.snapshot(), nil
}

// planContinue plans to send the agent's first suggestion, once its turn has ended well, nothing waits in its
// queue nor on a resume, and auto-continue is on for the thread. The caller holds t.mu.
func (t *thread) planContinue(now time.Time) {
	if t.copying || t.autoContinue == nil || t.meta.Mode != inabav1.ThreadMode_THREAD_MODE_STRUCTURED || len(t.suggested) == 0 ||
		phaseOf(t.meta) != rules.PhaseDone || len(t.meta.Queue) > 0 || t.meta.ResumeAt != nil || t.meta.Labels["archived"] != "" {
		return
	}
	on, wait := t.autoContinue(t.meta)
	if !on {
		return
	}
	t.meta.ContinueAt, t.meta.ContinueText = timestamppb.New(now.Add(wait)), t.suggested[0]
	t.armContinue()
}

// armContinue sets the timer of the planned send; one already due goes now. The caller holds t.mu.
func (t *thread) armContinue() {
	if t.continueTimer != nil {
		t.continueTimer.Stop()
	}
	at := t.meta.ContinueAt.AsTime()
	t.continueTimer = time.AfterFunc(time.Until(at), func() { t.continueAfterWait(at) })
}

// clearContinue drops the planned send, saying whether there was one. The caller holds t.mu and saves.
func (t *thread) clearContinue() bool {
	if t.continueTimer != nil {
		t.continueTimer.Stop()
		t.continueTimer = nil
	}
	was := t.meta.ContinueAt != nil
	t.meta.ContinueAt, t.meta.ContinueText = nil, ""
	return was
}

// cancelContinue calls off the planned send and tells everyone watching.
func (t *thread) cancelContinue() {
	t.mu.Lock()
	was := t.clearContinue()
	if was {
		t.save.meta(t.meta)
	}
	t.mu.Unlock()
	if was {
		t.queueChanged()
	}
}

// continueAfterWait sends the planned suggestion for the send planned at at, if it still is and still wanted:
// the thread idle, not archived, the setting still on. Else the plan is dropped, as someone has moved the thread
// on meanwhile. A host closing keeps the plan for its next start (ResumeTurns).
func (t *thread) continueAfterWait(at time.Time) {
	t.op.Lock()
	defer t.op.Unlock()
	t.mu.Lock()
	if t.deleted || t.closing || t.closed || t.meta.ContinueAt == nil || !t.meta.ContinueAt.AsTime().Equal(at) {
		t.mu.Unlock()
		return
	}
	text := t.meta.ContinueText
	on, _ := t.autoContinue(t.meta)
	wanted := on && text != "" && t.meta.Mode == inabav1.ThreadMode_THREAD_MODE_STRUCTURED && t.meta.Labels["archived"] == "" &&
		t.meta.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE
	t.clearContinue()
	if wanted {
		id := randomID()
		t.meta.Queue = append([]*inabav1.QueuedMessage{{Id: id, Text: text}}, t.meta.Queue...)
		t.meta.QueuePaused = false
		// Sent as the person whose turn offered it would have; none after a restart, as for any message queued then.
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
