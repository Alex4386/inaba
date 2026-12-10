package embed

import "github.com/Alex4386/inaba/internal/desktop"

// Remote is the desktop the program carrying the library provides; it lives in internal/desktop,
// which inaba-desktop-helper shares without the host.
type Remote = desktop.Remote

// The operations a desktop provider is called with: libinaba.h's INABA_OP_ values, which
// cmd/libinaba checks these against when it compiles.
const (
	OpDisplays     = desktop.OpDisplays
	OpPermissions  = desktop.OpPermissions
	OpScreenshot   = desktop.OpScreenshot
	OpCaptureStart = desktop.OpCaptureStart
	OpCaptureStop  = desktop.OpCaptureStop
	OpInput        = desktop.OpInput
	OpPointer      = desktop.OpPointer
	OpShare        = desktop.OpShare
)
