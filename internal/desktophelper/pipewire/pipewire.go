//go:build linux && !android && (amd64 || arm64)

// Package pipewire takes video from a PipeWire stream, the way a screen-sharing portal (GNOME, KDE, COSMIC) or GNOME's
// own screen cast hands a screen over. libpipewire-0.3 is loaded when first used, through purego: no cgo, so the
// program is still built with CGO_ENABLED=0, but it is linked to the system's C library, which purego needs. Only
// inaba-desktop-helper imports this; the host stays one static binary.
package pipewire

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/Alex4386/inaba/internal/desktop/spa"
)

// libpipewire's functions used, the few that are not inline in its headers.
var (
	pwInit              func(argc, argv unsafe.Pointer)
	mainLoopNew         func(props unsafe.Pointer) unsafe.Pointer
	mainLoopGetLoop     func(loop unsafe.Pointer) unsafe.Pointer
	mainLoopRun         func(loop unsafe.Pointer) int32
	mainLoopQuit        func(loop unsafe.Pointer) int32
	mainLoopDestroy     func(loop unsafe.Pointer)
	contextNew          func(loop, props unsafe.Pointer, size uintptr) unsafe.Pointer
	contextConnect      func(ctx, props unsafe.Pointer, size uintptr) unsafe.Pointer
	contextConnectFd    func(ctx unsafe.Pointer, fd int32, props unsafe.Pointer, size uintptr) unsafe.Pointer
	contextDestroy      func(ctx unsafe.Pointer)
	coreDisconnect      func(core unsafe.Pointer) int32
	propertiesNewString func(s string) unsafe.Pointer
	streamNew           func(core unsafe.Pointer, name string, props unsafe.Pointer) unsafe.Pointer
	streamAddListener   func(stream, hook, events unsafe.Pointer, data uintptr)
	streamConnect       func(stream unsafe.Pointer, direction, target, flags uint32, params unsafe.Pointer, n uint32) int32
	streamDequeue       func(stream unsafe.Pointer) unsafe.Pointer
	streamQueue         func(stream, buffer unsafe.Pointer) int32
	streamUpdateParams  func(stream, params unsafe.Pointer, n uint32) int32
	streamDestroy       func(stream unsafe.Pointer)
)

var (
	loaded  sync.Once
	loadErr error
	// The stream's events, made once: purego's callbacks are never freed. data is the stream's number in streams.
	events *streamEvents
)

// Load loads libpipewire, once; it fails where PipeWire is not installed.
func Load() error {
	loaded.Do(func() {
		lib, err := purego.Dlopen("libpipewire-0.3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = fmt.Errorf("PipeWire's library (libpipewire-0.3) could not be loaded: %w", err)
			return
		}
		for name, fn := range map[string]any{
			"pw_init": &pwInit, "pw_main_loop_new": &mainLoopNew, "pw_main_loop_get_loop": &mainLoopGetLoop,
			"pw_main_loop_run": &mainLoopRun, "pw_main_loop_quit": &mainLoopQuit, "pw_main_loop_destroy": &mainLoopDestroy,
			"pw_context_new": &contextNew, "pw_context_connect": &contextConnect, "pw_context_connect_fd": &contextConnectFd,
			"pw_context_destroy": &contextDestroy, "pw_core_disconnect": &coreDisconnect,
			"pw_properties_new_string": &propertiesNewString, "pw_stream_new": &streamNew,
			"pw_stream_add_listener": &streamAddListener, "pw_stream_connect": &streamConnect,
			"pw_stream_dequeue_buffer": &streamDequeue, "pw_stream_queue_buffer": &streamQueue,
			"pw_stream_update_params": &streamUpdateParams, "pw_stream_destroy": &streamDestroy,
		} {
			sym, err := purego.Dlsym(lib, name)
			if err != nil {
				loadErr = fmt.Errorf("libpipewire-0.3 has no %s: %w", name, err)
				return
			}
			purego.RegisterFunc(fn, sym)
		}
		pwInit(nil, nil)
		events = &streamEvents{
			version:      2,
			stateChanged: purego.NewCallback(onState),
			paramChanged: purego.NewCallback(onParam),
			process:      purego.NewCallback(onProcess),
		}
	})
	return loadErr
}

// streamEvents is struct pw_stream_events, version 2.
type streamEvents struct {
	version                                       uint32
	_                                             uint32
	destroy, stateChanged, controlInfo, ioChanged uintptr
	paramChanged, addBuffer, removeBuffer         uintptr
	process, drained, command, triggerDone        uintptr
}

// spaHook is struct spa_hook, which libpipewire fills in.
type spaHook [6]uintptr

// The buffers' structs, as spa/buffer/buffer.h and pipewire/stream.h lay them out on a 64-bit system.
type (
	pwBuffer struct {
		buffer *spaBuffer
	}
	spaBuffer struct {
		nMetas, nDatas uint32
		metas, datas   unsafe.Pointer
	}
	spaMeta struct {
		typ, size uint32
		data      unsafe.Pointer
	}
	spaData struct {
		typ, flags         uint32
		fd                 int64
		mapOffset, maxSize uint32
		data               unsafe.Pointer
		chunk              *spaChunk
	}
	spaChunk struct {
		offset, size  uint32
		stride, flags int32
	}
)

const (
	directionInput   = 0
	flagAutoconnect  = 1 << 0
	flagMapBuffers   = 1 << 2
	stateError       = -1
	stateUnconnected = 0
	chunkCorrupted   = 1 << 0
	// anyNode is PW_ID_ANY: the stream goes to whatever the session manager links it to.
	anyNode = 0xffffffff
)

// stream is one capture, run on its own thread with its own loop.
type stream struct {
	req    spa.Stream
	each   func(*spa.Buffer)
	loop   unsafe.Pointer
	handle unsafe.Pointer
	format spa.Format
	err    error
	// streamed is set once it streamed, so going back to unconnected after is the end, not the start.
	streamed bool
}

var (
	mu      sync.Mutex
	next    uintptr
	streams = map[uintptr]*stream{}
)

func find(data uintptr) *stream {
	mu.Lock()
	defer mu.Unlock()
	return streams[data]
}

// Stream hands each buffer of the stream to each, one at a time, until ctx ends or the stream does. A thread of its
// own runs the stream's loop, and the callbacks with it: never PipeWire's realtime thread, which Go cannot be called
// from.
func Stream(ctx context.Context, req spa.Stream, each func(*spa.Buffer)) error {
	if err := Load(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		done <- run(ctx, req, each)
	}()
	return <-done
}

func run(ctx context.Context, req spa.Stream, each func(*spa.Buffer)) error {
	s := &stream{req: req, each: each}
	mu.Lock()
	next++
	data := next
	streams[data] = s
	mu.Unlock()
	defer func() {
		mu.Lock()
		delete(streams, data)
		mu.Unlock()
	}()
	s.loop = mainLoopNew(nil)
	if s.loop == nil {
		return errors.New("PipeWire's loop could not be made")
	}
	defer mainLoopDestroy(s.loop)
	pctx := contextNew(mainLoopGetLoop(s.loop), nil, 0)
	if pctx == nil {
		return errors.New("PipeWire's context could not be made")
	}
	defer contextDestroy(pctx)
	var core unsafe.Pointer
	if req.Fd >= 0 {
		// PipeWire takes the fd it is given, and closes it.
		fd, err := syscall.Dup(req.Fd)
		if err != nil {
			return err
		}
		syscall.CloseOnExec(fd)
		if core = contextConnectFd(pctx, int32(fd), nil, 0); core == nil {
			syscall.Close(fd)
		}
	} else {
		core = contextConnect(pctx, nil, 0)
	}
	if core == nil {
		return errors.New("PipeWire could not be reached")
	}
	defer coreDisconnect(core)
	spec := "media.type=Video media.category=Capture media.role=Screen"
	if req.Target != "" {
		spec += " target.object=" + strconv.Quote(req.Target)
	}
	props := propertiesNewString(spec)
	s.handle = streamNew(core, "inaba", props)
	if s.handle == nil {
		return errors.New("PipeWire's stream could not be made")
	}
	defer streamDestroy(s.handle)
	var hook spaHook
	streamAddListener(s.handle, unsafe.Pointer(&hook), unsafe.Pointer(events), data)
	format := spa.EnumFormat(req.Width, req.Height)
	params := []unsafe.Pointer{unsafe.Pointer(&format[0])}
	target := req.Node
	if target == 0 {
		target = anyNode
	}
	if rc := streamConnect(s.handle, directionInput, target, flagAutoconnect|flagMapBuffers, unsafe.Pointer(&params[0]), 1); rc < 0 {
		return fmt.Errorf("PipeWire's stream did not connect: %w", syscall.Errno(-rc))
	}
	runtime.KeepAlive(format)
	stop := context.AfterFunc(ctx, func() { mainLoopQuit(s.loop) })
	defer stop()
	mainLoopRun(s.loop)
	runtime.KeepAlive(&hook)
	if s.err != nil {
		return s.err
	}
	return ctx.Err()
}

// fail ends the stream with err; on its loop's thread.
func (s *stream) fail(err error) {
	if s.err == nil {
		s.err = err
	}
	mainLoopQuit(s.loop)
}

func cString(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	var b []byte
	for i := 0; i < 1024; i++ {
		c := *(*byte)(unsafe.Add(p, i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}

func onState(data uintptr, old, state int32, msg unsafe.Pointer) {
	s := find(data)
	if s == nil {
		return
	}
	switch {
	case state == stateError:
		s.fail(fmt.Errorf("the screen's PipeWire stream failed: %s", cString(msg)))
	case state == stateUnconnected && s.streamed:
		s.fail(errors.New("the screen's PipeWire stream ended: the screen is no longer shared"))
	case state > stateUnconnected:
		s.streamed = true
	}
}

func onParam(data uintptr, id uint32, param unsafe.Pointer) {
	s := find(data)
	if s == nil || id != spa.ParamFormat || param == nil {
		return
	}
	size := *(*uint32)(param)
	f, err := spa.ParseFormat(unsafe.Slice((*byte)(param), 8+int(size)))
	if err != nil {
		s.fail(err)
		return
	}
	s.format = f
	pods := spa.Params(s.req.Cursor)
	ptrs := make([]unsafe.Pointer, len(pods))
	for i, p := range pods {
		ptrs[i] = unsafe.Pointer(&p[0])
	}
	streamUpdateParams(s.handle, unsafe.Pointer(&ptrs[0]), uint32(len(ptrs)))
	runtime.KeepAlive(pods)
}

func onProcess(data uintptr) {
	s := find(data)
	if s == nil {
		return
	}
	// The newest buffer only: those before it are handed back unread.
	var b *pwBuffer
	for {
		p := (*pwBuffer)(streamDequeue(s.handle))
		if p == nil {
			break
		}
		if b != nil {
			streamQueue(s.handle, unsafe.Pointer(b))
		}
		b = p
	}
	if b == nil {
		return
	}
	defer streamQueue(s.handle, unsafe.Pointer(b))
	if s.format.Width <= 0 {
		return
	}
	out := &spa.Buffer{Format: s.format.Video, Width: s.format.Width, Height: s.format.Height}
	sb := b.buffer
	for i := range sb.nMetas {
		m := (*spaMeta)(unsafe.Add(sb.metas, uintptr(i)*unsafe.Sizeof(spaMeta{})))
		if m.typ == 5 && m.data != nil && m.size >= 28 {
			out.Cursor = unsafe.Slice((*byte)(m.data), m.size)
		}
	}
	// A buffer with no picture may still bring the pointer: it is handed on, not dropped.
	if sb.nDatas > 0 {
		d := (*spaData)(sb.datas)
		if c := d.chunk; d.data != nil && c != nil && c.size > 0 && c.flags&chunkCorrupted == 0 {
			stride := int(c.stride)
			if stride <= 0 {
				stride = s.format.Width * 4
			}
			off := c.offset % max(d.maxSize, 1)
			if n := stride*(s.format.Height-1) + s.format.Width*4; int(off)+n <= int(d.maxSize) {
				out.Stride, out.Data = stride, unsafe.Slice((*byte)(unsafe.Add(d.data, off)), n)
			}
		}
	}
	if out.Data == nil && out.Cursor == nil {
		return
	}
	s.each(out)
}
