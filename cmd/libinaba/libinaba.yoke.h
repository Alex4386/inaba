// libinaba's yoke subset: the business routines yoke runs, written once in Go and shared with the
// host. Built alone with -tags yoke (make libinaba-yoke), it carries no host; the full libinaba
// (libinaba.h) is these and the host's functions.
//
// Everything passed either way is a serialized message of proto/inaba/v1/embed.proto or
// desktop.proto, unless a function says otherwise. Every function may be called from any thread.
// A function that returns bytes puts them in *out and their length in *out_len; free them with
// inaba_free. It returns 0 when it went well; otherwise *out is a serialized EmbedError.
#ifndef LIBINABA_YOKE_H
#define LIBINABA_YOKE_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// cgo declares the functions itself, without const, when it builds the library.
#ifndef LIBINABA_BUILDING

// Frees bytes a function of this library returned.
void inaba_free(uint8_t *data);

// Opens a notification the server sealed to this device (internal/pushseal): key is the device's
// 32-byte X25519 private key, sealed the bytes as sent. Answers the message as it was sealed, the
// JSON of internal/push.Message, rather than a proto: the notification extension decodes it alone.
int32_t inaba_push_open(const uint8_t *key, size_t key_len, const uint8_t *sealed, size_t len, uint8_t **out, size_t *out_len);

// Which shown notifications a withdrawal removes (internal/rules.Withdrawn): takes the JSON
// {"shown":[rules.Shown],"withdraw":[rules.Withdrawal]}, and answers the JSON array of the shown ones' indexes.
int32_t inaba_push_withdrawn(const uint8_t *in, size_t len, uint8_t **out, size_t *out_len);

// A server's address from what was typed or pasted (internal/rules.ServerURL), as the CLI and the
// host sign in with it. Takes and answers UTF-8 text.
int32_t inaba_server_url(const uint8_t *typed, size_t len, uint8_t **out, size_t *out_len);

// Fails unless id (UTF-8) can name an agent in a host's settings, as the host checks it.
int32_t inaba_provider_id_check(const uint8_t *id, size_t len, uint8_t **out, size_t *out_len);

// The version an agent's npx or uvx command is locked to (internal/rules.PackageVersion): takes the
// JSON array of the command, answers UTF-8 text, empty when it follows the newest; fails when the
// command runs no such package, so there is nothing to lock.
int32_t inaba_package_version(const uint8_t *command, size_t len, uint8_t **out, size_t *out_len);

// The command with its package locked to version, or at @latest for an empty one
// (internal/rules.WithPackageVersion): takes the JSON {"command":[…],"version":"…"}, answers the JSON array.
int32_t inaba_with_package_version(const uint8_t *in, size_t len, uint8_t **out, size_t *out_len);

// The fewest characters a password has, as the server checks it: returned, not put in *out.
int32_t inaba_password_min(void);

// Fails unless password (UTF-8) is long enough for the server.
int32_t inaba_password_check(const uint8_t *password, size_t len, uint8_t **out, size_t *out_len);

// The events a notification channel can be sent, as the server takes them: a ChannelEvents.
int32_t inaba_channel_events(uint8_t **out, size_t *out_len);

// The host's caps on a message's files (internal/rules): an AttachmentLimits.
int32_t inaba_attachment_limits(uint8_t **out, size_t *out_len);

// Why a file of size bytes and this MIME type (UTF-8) cannot join the attachments held, their count
// and bytes, by the host's caps: returns an AttachmentProblem, 0 when it can.
int32_t inaba_attachment_problem(int64_t size, const uint8_t *mime_type, size_t len, int64_t held_count, int64_t held_bytes);
// 1 when a file goes in its message itself, as an image the agent is shown, beside the inline_held bytes the
// message carries already (internal/rules.Inline); 0 when it is uploaded first (UploadAttachment).
int32_t inaba_attachment_inline(int64_t size, const uint8_t *mime_type, size_t len, int64_t inline_held);

// The tabs a thread's layout (Thread.layout, UTF-8) says its driver uses in windows of their own
// (internal/rules.PoppedOut): a PoppedOutTabs, empty for a layout that cannot be read.
int32_t inaba_layout_popouts(const uint8_t *layout, size_t len, uint8_t **out, size_t *out_len);

// A touch screen used as a trackpad over a remote desktop's picture (internal/rules.Trackpad): a handle
// for one picture's touches, given back with inaba_trackpad_free. inaba_trackpad_feed takes the JSON of
// a rules.TouchEvent, rather than a proto, and answers the JSON array of the rules.PointerAct to send.
int64_t inaba_trackpad_new(void);
void inaba_trackpad_free(int64_t pad);
int32_t inaba_trackpad_feed(int64_t pad, const uint8_t *event, size_t len, uint8_t **out, size_t *out_len);

// Direct connections to hosts (internal/peerlink), with -tags webrtc, as the app's build has it; built
// without, as its notification extension's is, there are none: inaba_peer_base fails, and calls go
// through the server's relay.

// Where the app sends a host's calls for server (UTF-8, the address the web UI opens at): a proxy on the
// loopback address, http://127.0.0.1:port, which serves /hosts/{id}/… over a direct connection to the host
// when one is up and through the server's relay otherwise. Started on the first call, listening again
// after iOS stopped it. Answers UTF-8 text.
int32_t inaba_peer_base(const uint8_t *server, size_t len, uint8_t **out, size_t *out_len);

// 1 when calls to host (UTF-8, its id) go straight to it now, 0 when through the relay.
int32_t inaba_peer_direct(const uint8_t *host, size_t len);

// Drops every direct connection, so calls go through the relay at once and connections are made again:
// for when the app comes back from the background, when one may be gone without having said so.
void inaba_peer_reset(void);

#endif // LIBINABA_BUILDING

#ifdef __cplusplus
}
#endif

#endif
