package browser

import (
	"context"
	"encoding/base64"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A page's sound, for a viewer to hear it: the headless browser plays it to no one, and its screencast carries
// none. The page captures its own tab's sound (getDisplayMedia with preferCurrentTab, accepted without asking by
// --auto-accept-this-tab-capture, which the browser starts with), in a world of its own the page's scripts do not
// see, and hands it over as PCM through a binding only that world has. It is captured while anyone listens, and
// again after each navigation, as a new document ends the last one's capture.
//
// shortcut: getDisplayMedia is only in a secure context, so a page over plain http (not localhost) is silent;
// a capture from a page of our own (file:) picking the tab would reach those too, if they matter.

const (
	// audioWorld is the isolated world the capture runs in, and audioBinding what it calls with each stretch.
	audioWorld   = "inaba-audio"
	audioBinding = "inabaAudio"
	// The stretches a slow listener may fall behind by before the newest are dropped.
	audioBacklog = 16
)

// captureJS captures the tab's sound and calls the binding with each stretch that is not silent, as
// "rate,channels,base64 of 16-bit little-endian PCM". It answers "on", or why it is not.
const captureJS = `(async () => {
  if (globalThis.__inabaAudioStop) return "on";
  const md = navigator.mediaDevices;
  if (!md || !md.getDisplayMedia) return "no capture here (not a secure context)";
  const s = await md.getDisplayMedia({video: true, audio: true, preferCurrentTab: true, selfBrowserSurface: "include", surfaceSwitching: "exclude", systemAudio: "exclude"});
  s.getVideoTracks().forEach((t) => t.stop());
  const tracks = s.getAudioTracks();
  if (!tracks.length) return "no sound track";
  const c = new AudioContext({sampleRate: 48000});
  const src = c.createMediaStreamSource(new MediaStream(tracks));
  // A script processor rather than a worklet, whose module a page's CSP can refuse.
  const n = c.createScriptProcessor(2048, 2, 2);
  const mute = c.createGain();
  mute.gain.value = 0;
  src.connect(n); n.connect(mute); mute.connect(c.destination);
  n.onaudioprocess = (e) => {
    const b = e.inputBuffer, l = b.getChannelData(0), r = b.numberOfChannels > 1 ? b.getChannelData(1) : l;
    let peak = 0;
    for (let i = 0; i < l.length; i++) peak = Math.max(peak, Math.abs(l[i]), Math.abs(r[i]));
    if (peak < 1e-4) return;
    const out = new Int16Array(l.length * 2);
    for (let i = 0; i < l.length; i++) {
      out[2 * i] = Math.max(-1, Math.min(1, l[i])) * 32767;
      out[2 * i + 1] = Math.max(-1, Math.min(1, r[i])) * 32767;
    }
    const bytes = new Uint8Array(out.buffer);
    let str = "";
    for (let i = 0; i < bytes.length; i += 0x8000) str += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    globalThis.` + audioBinding + `(c.sampleRate + ",2," + btoa(str));
  };
  globalThis.__inabaAudioStop = () => { tracks.forEach((t) => t.stop()); c.close(); delete globalThis.__inabaAudioStop; };
  return "on";
})()`

// listening is one page's sound, heard by everyone listening to it.
type listening struct {
	subs map[chan *inabav1.PageAudio]struct{}
	stop context.CancelFunc
}

// listen joins the page's sound, capturing it for the first listener; leave lets go, and the last to leave stops it.
func (s *service) listen(p *rod.Page) (sound <-chan *inabav1.PageAudio, leave func()) {
	id := string(p.TargetID)
	sub := make(chan *inabav1.PageAudio, audioBacklog)
	s.mu.Lock()
	l := s.listens[id]
	if l == nil {
		ctx, stop := context.WithCancel(context.Background())
		l = &listening{subs: map[chan *inabav1.PageAudio]struct{}{}, stop: stop}
		s.listens[id] = l
		go s.capture(ctx, l, p)
	}
	l.subs[sub] = struct{}{}
	s.mu.Unlock()
	return sub, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(l.subs, sub)
		if len(l.subs) == 0 {
			l.stop()
			if s.listens[id] == l {
				delete(s.listens, id)
			}
		}
	}
}

// capture captures the page's sound for its listeners until none is left or the page goes.
func (s *service) capture(ctx context.Context, l *listening, p *rod.Page) {
	id := string(p.TargetID)
	defer func() {
		s.mu.Lock()
		if s.listens[id] == l {
			delete(s.listens, id)
		}
		s.mu.Unlock()
	}()
	p = p.Context(ctx)
	// world is the capture's world in the page's document now, to stop it in.
	var mu sync.Mutex
	world := proto.RuntimeExecutionContextID(0)
	arm := func(frame proto.PageFrameID) {
		w, err := proto.PageCreateIsolatedWorld{FrameID: frame, WorldName: audioWorld}.Call(p)
		if err != nil {
			return
		}
		mu.Lock()
		world = w.ExecutionContextID
		mu.Unlock()
		// The user's gesture is what getDisplayMedia asks for; the page gets one, as from a click.
		r, err := proto.RuntimeEvaluate{Expression: captureJS, ContextID: w.ExecutionContextID, AwaitPromise: true, UserGesture: true, ReturnByValue: true}.Call(p)
		switch {
		case err != nil:
			slog.Debug("browser: no sound", "page", id, "err", err)
		case r.ExceptionDetails != nil:
			slog.Debug("browser: no sound", "page", id, "err", r.ExceptionDetails.Text)
		case r.Result.Value.Str() != "on":
			slog.Debug("browser: no sound", "page", id, "why", r.Result.Value.Str())
		}
	}
	if err := (proto.RuntimeAddBinding{Name: audioBinding, ExecutionContextName: audioWorld}).Call(p); err != nil {
		return
	}
	wait := p.EachEvent(func(e *proto.RuntimeBindingCalled) bool {
		if e.Name != audioBinding {
			return false
		}
		a := pageAudio(e.Payload)
		if a == nil {
			return false
		}
		s.mu.Lock()
		for sub := range l.subs {
			// One who falls behind loses the newest, rather than holding up the rest.
			select {
			case sub <- a:
			default:
			}
		}
		s.mu.Unlock()
		return false
	}, func(e *proto.PageFrameNavigated) bool {
		if e.Frame.ParentID == "" {
			go arm(e.Frame.ID)
		}
		return false
	}, func(e *proto.TargetTargetDestroyed) bool {
		return e.TargetID == p.TargetID
	})
	go arm(p.FrameID)
	wait()
	// No one listens any more: the capture stops, if the page is still there to hear it.
	done := p.Context(context.Background()).Timeout(2 * time.Second)
	mu.Lock()
	w := world
	mu.Unlock()
	if w != 0 {
		_, _ = proto.RuntimeEvaluate{Expression: "globalThis.__inabaAudioStop?.()", ContextID: w}.Call(done)
	}
	_ = proto.RuntimeRemoveBinding{Name: audioBinding}.Call(done)
}

// pageAudio reads what the capture hands over: "rate,channels,base64"; nil for what is not that.
func pageAudio(payload string) *inabav1.PageAudio {
	parts := strings.SplitN(payload, ",", 3)
	if len(parts) != 3 {
		return nil
	}
	rate, err1 := strconv.ParseUint(parts[0], 10, 32)
	channels, err2 := strconv.ParseUint(parts[1], 10, 32)
	pcm, err3 := base64.StdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || rate == 0 || channels == 0 || len(pcm)%int(2*channels) != 0 {
		return nil
	}
	return &inabav1.PageAudio{Pcm: pcm, SampleRate: uint32(rate), Channels: uint32(channels)}
}
