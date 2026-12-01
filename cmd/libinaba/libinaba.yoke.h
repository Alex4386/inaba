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

#endif // LIBINABA_BUILDING

#ifdef __cplusplus
}
#endif

#endif
