package host

import (
	"context"
	"sync"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
)

// seated are the procedures that change a thread, or act in its folder, for whoever calls: only the one who
// drives the thread may call them, by the thread_id in the request. Reading, watching, and forking (which makes
// a thread of one's own) are left to everyone on the host. UpdateThread is held field by field (UpdateThread).
var seated = map[string]bool{
	inabav1connect.ThreadServiceDeleteThreadProcedure:     true,
	inabav1connect.ThreadServiceStartTurnProcedure:        true,
	inabav1connect.ThreadServiceUploadAttachmentProcedure: true,
	inabav1connect.ThreadServiceInterruptProcedure:        true,
	inabav1connect.ThreadServiceStopBackgroundProcedure:   true,
	inabav1connect.ThreadServiceSetOptionProcedure:        true,
	inabav1connect.ThreadServiceCancelQueuedProcedure:     true,
	inabav1connect.ThreadServiceEditQueuedProcedure:       true,
	inabav1connect.ThreadServiceMoveQueuedProcedure:       true,
	inabav1connect.ThreadServiceSendQueuedNowProcedure:    true,
	inabav1connect.ThreadServiceResumeQueueProcedure:      true,
	inabav1connect.ThreadServiceCancelResumeProcedure:     true,
	// A thread's level only: the host's and a project's carry no thread_id, and are held to their permissions.
	inabav1connect.ThreadServiceSetAutoResumeProcedure:   true,
	inabav1connect.ThreadServiceSetAutoContinueProcedure: true,
	inabav1connect.ThreadServiceSendContinueNowProcedure: true,
	inabav1connect.ThreadServiceCancelContinueProcedure:  true,
	inabav1connect.ThreadServiceRespondProcedure:         true,
	inabav1connect.ThreadServiceSetModeProcedure:         true,
	inabav1connect.ThreadServiceRawProcedure:             true,
	inabav1connect.ThreadServiceRewindProcedure:          true,
	inabav1connect.ThreadServiceCatchUpProcedure:         true,
	inabav1connect.ThreadServiceNoteSentProcedure:        true,
	inabav1connect.ThreadServiceSetLayoutProcedure:       true,
	inabav1connect.TerminalServiceWriteProcedure:         true,
	inabav1connect.TerminalServiceResizeProcedure:        true,
	inabav1connect.ShellServiceWriteShellProcedure:       true,
	inabav1connect.ShellServiceResizeShellProcedure:      true,
	inabav1connect.ShellServiceCloseShellProcedure:       true,
	// Handing a thread's shell to its agent is its driver's; the module refuses any other thread's agent.
	inabav1connect.ShellServiceShareShellProcedure:          true,
	inabav1connect.FileServiceWriteFileProcedure:            true,
	inabav1connect.FileServiceCreateFileProcedure:           true,
	inabav1connect.FileServiceDeleteFileProcedure:           true,
	inabav1connect.FileServiceRenameFileProcedure:           true,
	inabav1connect.GitServiceCheckoutProcedure:              true,
	inabav1connect.GitServiceRestoreProcedure:               true,
	inabav1connect.GitServicePushProcedure:                  true,
	inabav1connect.GitServiceFetchProcedure:                 true,
	inabav1connect.GitServicePullProcedure:                  true,
	inabav1connect.GitServiceCreatePullRequestProcedure:     true,
	inabav1connect.GitServiceCommitProcedure:                true,
	inabav1connect.BrowserServiceOpenBrowserProcedure:       true,
	inabav1connect.BrowserServiceCloseBrowserProcedure:      true,
	inabav1connect.BrowserServiceInputProcedure:             true,
	inabav1connect.BrowserServiceNavigateProcedure:          true,
	inabav1connect.BrowserServiceSetBrowserControlProcedure: true,
	inabav1connect.BrowserServiceAnswerDialogProcedure:      true,
	inabav1connect.DevicesServiceOpenDeviceProcedure:        true,
	inabav1connect.DevicesServiceCloseDeviceProcedure:       true,
	inabav1connect.DevicesServiceSetDeviceControlProcedure:  true,
	// Acting on a thread's desktop, which with headless desktops shared per project or per thread is its own.
	inabav1connect.DesktopServiceSendDesktopInputProcedure:  true,
	inabav1connect.DesktopServiceSetDesktopControlProcedure: true,
	// An automation aimed at a thread sends to it later, on its own: setting one up is acting on that thread.
	inabav1connect.AutomationServiceCreateAutomationProcedure: true,
	inabav1connect.AutomationServiceUpdateAutomationProcedure: true,
}

// seats is who drives each thread, as inaba-server last said. A server from before SetSeats never says, so no
// thread has a driver and every call passes, as it did then.
type seats struct {
	mu      sync.Mutex
	seq     uint64
	drivers map[string]string
}

// set takes the server's word unless a newer one already came.
func (s *seats) set(req *inabav1.SetSeatsRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Seq < s.seq {
		return
	}
	s.seq, s.drivers = req.Seq, req.Drivers
}

// may fails when thread is driven by someone other than the caller, who is not an administrator. A call with no
// person behind it (a webhook, the agent's own tools, the machine's control socket) is not in anyone's seat.
func (s *seats) may(ctx context.Context, thread string) error {
	user, trusted := rpc.Caller(ctx)
	if trusted || user == "" || thread == "" || rpc.May(ctx, rpc.PermDriveAny) == nil {
		return nil
	}
	s.mu.Lock()
	driver := s.drivers[thread]
	s.mu.Unlock()
	// One's own other tabs and devices drive with it, as they may take the seat.
	if driver == "" || driver == user {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, "someone else is driving this thread; you can watch it until they let go")
}

// guard is the host API's interceptor that holds the seated procedures to the thread's driver.
func (s *seats) guard(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		if !seated[spec.Procedure] {
			return next(ctx, spec, stream)
		}
		return next(ctx, spec, seatedStream{stream, ctx, s})
	}
}

// seatedStream checks each request as it is read, where its thread is known.
type seatedStream struct {
	connect.ServerStream
	ctx   context.Context
	seats *seats
}

func (st seatedStream) Receive(msg any) error {
	if err := st.ServerStream.Receive(msg); err != nil {
		return err
	}
	m, ok := msg.(proto.Message)
	if !ok {
		return nil
	}
	r := m.ProtoReflect()
	f := r.Descriptor().Fields().ByName(protoreflect.Name("thread_id"))
	if f == nil || f.Kind() != protoreflect.StringKind {
		return nil
	}
	return st.seats.may(st.ctx, r.Get(f).String())
}

// MayDrive is the seat check, for a module acting on a thread for the person who called it.
func (h *Host) MayDrive(ctx context.Context, threadID string) error {
	return h.seats.may(ctx, threadID)
}

// SetSeats is the server telling who drives each thread now.
func (a alerts) SetSeats(_ context.Context, req *inabav1.SetSeatsRequest) (*inabav1.SetSeatsResponse, error) {
	a.h.seats.set(req)
	return &inabav1.SetSeatsResponse{}, nil
}
