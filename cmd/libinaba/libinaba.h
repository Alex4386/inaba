// libinaba: the inaba host as a library, for an app that carries it. It is libinaba.yoke.h's
// routines, which say how values are passed and freed, and the host's functions below.
#ifndef LIBINABA_H
#define LIBINABA_H

#include "libinaba.yoke.h"

#ifdef __cplusplus
extern "C" {
#endif

// The library calls these from its own threads; they must not block for long and may call
// back into the library. ctx is what was registered with them.
typedef void (*inaba_bytes_fn)(void *ctx, const uint8_t *data, size_t len);
// A desktop call: answer it with inaba_desktop_reply(call, …), now or later, from any
// thread. op is one of the INABA_OP_ values; req is that operation's request.
typedef void (*inaba_desktop_fn)(void *ctx, uint64_t call, int32_t op, const uint8_t *req, size_t len);

enum {
  INABA_OP_DISPLAYS = 1,      // no request; answer DesktopDisplays
  INABA_OP_PERMISSIONS = 2,   // no request; answer DesktopPermissions
  INABA_OP_SCREENSHOT = 3,    // DesktopScreenshot; answer DesktopFrame
  INABA_OP_CAPTURE_START = 4, // DesktopCaptureStart; answer nothing, then send frames
  INABA_OP_CAPTURE_STOP = 5,  // DesktopCaptureStop; answer nothing
  INABA_OP_INPUT = 6,         // DesktopInput; answer nothing
  INABA_OP_POINTER = 7,       // DesktopPointer with the display's id; answer DesktopPointer, where the pointer is in its pixels
  INABA_OP_SHARE = 8,         // no request; a person asks to share the screen: answer nothing, or an error where nothing is asked
};

// cgo declares the functions itself, without const, when it builds the library.
#ifndef LIBINABA_BUILDING

// Sends the host's log to fn as EmbedLog lines instead of standard error. Call it first.
void inaba_set_log(inaba_bytes_fn fn, void *ctx);
// Calls fn with an EmbedStatus whenever the host's state changes: started, connected,
// stopped, failed, or stopped for a restart the app is to carry out.
void inaba_set_state(inaba_bytes_fn fn, void *ctx);

// Starts the host with an EmbedConfig and returns once it is under way.
int32_t inaba_start(const uint8_t *config, size_t len, uint8_t **out, size_t *out_len);
// Stops the host and waits until it has. Safe when it is not running.
void inaba_stop(void);
// The host's state now, as an EmbedStatus.
int32_t inaba_status(uint8_t **out, size_t *out_len);

// Begins signing this machine in with an EmbedLoginRequest; answers an EmbedLogin.
int32_t inaba_login_begin(const uint8_t *request, size_t len, uint8_t **out, size_t *out_len);
// Asks once whether the sign-in begun with device_code was approved; answers an
// EmbedLoginResult. An approved sign-in is saved for inaba_start.
int32_t inaba_login_poll(const char *device_code, uint8_t **out, size_t *out_len);

// Makes one RPC of the running host, procedure as "/inaba.v1.Service/Method", with a serialized
// request; answers the serialized response. Blocks until the host answers.
int32_t inaba_call(const char *procedure, const uint8_t *request, size_t len, uint8_t **out, size_t *out_len);

// Offers this machine's desktop to the host: fn is called for each desktop operation.
// A null fn takes the desktop away.
void inaba_register_desktop(inaba_desktop_fn fn, void *ctx);
// Answers desktop call `call` with its answer's bytes, or with error (a C string) when it
// failed; error is null when it went well. The bytes are copied.
void inaba_desktop_reply(uint64_t call, const uint8_t *data, size_t len, const char *error);
// Hands over one captured BGRA frame of a display: len bytes at data, rows of stride bytes.
// The bytes are read before this returns and not kept. timestamp_ns is the capture time.
void inaba_desktop_frame(uint32_t display_id, const uint8_t *data, size_t len, uint32_t width, uint32_t height, uint32_t stride, uint64_t timestamp_ns);
// Hands over the pointer of a display being captured with cursor_apart: a serialized DesktopCursor, its image only
// with a serial new to the capture. Sent whenever it changes, as frames come only when the picture does.
void inaba_desktop_cursor(uint32_t display_id, const uint8_t *msg, size_t len);

// The browser the host runs when none is set, found as the host finds it; answers its path as
// UTF-8 (no message), empty when there is none. It does not need the host running.
int32_t inaba_browser(uint8_t **out, size_t *out_len);

#endif // LIBINABA_BUILDING

#ifdef __cplusplus
}
#endif

#endif
