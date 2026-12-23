//go:build cgo && android

package main

// The yoke subset for the Android app, over JNI: built with -tags yoke,webrtc -buildmode=c-shared for each of
// Android's ABIs (apps/android/app/build.gradle.kts), as libinaba.so, which me.alex4386.inaba.yoke.Libinaba
// loads. Text crosses as UTF-8 bytes, as the C functions take it; an error is thrown as an
// IllegalArgumentException with its message.

/*
#include <jni.h>
#include <stdlib.h>

static jsize inaba_jni_len(JNIEnv *env, jbyteArray a) { return a ? (*env)->GetArrayLength(env, a) : 0; }
static void inaba_jni_get(JNIEnv *env, jbyteArray a, jsize n, void *buf) { (*env)->GetByteArrayRegion(env, a, 0, n, buf); }
static jbyteArray inaba_jni_new(JNIEnv *env, const void *b, jsize n) {
	jbyteArray a = (*env)->NewByteArray(env, n);
	if (a && n > 0) (*env)->SetByteArrayRegion(env, a, 0, n, b);
	return a;
}
static void inaba_jni_throw(JNIEnv *env, const char *msg) {
	jclass c = (*env)->FindClass(env, "java/lang/IllegalArgumentException");
	if (c) (*env)->ThrowNew(env, c, msg);
}
*/
import "C"

import (
	"crypto/ecdh"
	"unsafe"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/rules"
)

// bytesOf copies a Java byte[] into Go.
func bytesOf(env *C.JNIEnv, a C.jbyteArray) []byte {
	n := C.inaba_jni_len(env, a)
	b := make([]byte, int(n))
	if n > 0 {
		C.inaba_jni_get(env, a, n, unsafe.Pointer(&b[0]))
	}
	return b
}

// reply is b as a Java byte[], or null with err thrown.
func reply(env *C.JNIEnv, b []byte, err error) C.jbyteArray {
	if err != nil {
		msg := C.CString(err.Error())
		defer C.free(unsafe.Pointer(msg))
		C.inaba_jni_throw(env, msg)
		return 0
	}
	var p unsafe.Pointer
	if len(b) > 0 {
		p = unsafe.Pointer(&b[0])
	}
	return C.inaba_jni_new(env, p, C.jsize(len(b)))
}

// See inaba_server_url.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_serverURL
func Java_me_alex4386_inaba_yoke_Libinaba_serverURL(env *C.JNIEnv, _ C.jclass, typed C.jbyteArray) C.jbyteArray {
	s, err := rules.ServerURL(string(bytesOf(env, typed)))
	return reply(env, []byte(s), err)
}

// See inaba_package_version.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_packageVersion
func Java_me_alex4386_inaba_yoke_Libinaba_packageVersion(env *C.JNIEnv, _ C.jclass, command C.jbyteArray) C.jbyteArray {
	b, err := packageVersion(bytesOf(env, command))
	return reply(env, b, err)
}

// See inaba_with_package_version.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_withPackageVersion
func Java_me_alex4386_inaba_yoke_Libinaba_withPackageVersion(env *C.JNIEnv, _ C.jclass, in C.jbyteArray) C.jbyteArray {
	b, err := withPackageVersion(bytesOf(env, in))
	return reply(env, b, err)
}

// See inaba_layout_popouts: a PoppedOutTabs.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_layoutPopouts
func Java_me_alex4386_inaba_yoke_Libinaba_layoutPopouts(env *C.JNIEnv, _ C.jclass, layout C.jbyteArray) C.jbyteArray {
	b, err := proto.Marshal(&inabav1.PoppedOutTabs{Tabs: rules.PoppedOut(string(bytesOf(env, layout)))})
	return reply(env, b, err)
}

// See inaba_trackpad_new.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_trackpadNew
func Java_me_alex4386_inaba_yoke_Libinaba_trackpadNew(env *C.JNIEnv, _ C.jclass) C.jlong {
	return C.jlong(trackpadNew())
}

// See inaba_trackpad_free.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_trackpadFree
func Java_me_alex4386_inaba_yoke_Libinaba_trackpadFree(env *C.JNIEnv, _ C.jclass, id C.jlong) {
	trackpads.Delete(int64(id))
}

// See inaba_trackpad_feed.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_trackpadFeed
func Java_me_alex4386_inaba_yoke_Libinaba_trackpadFeed(env *C.JNIEnv, _ C.jclass, id C.jlong, event C.jbyteArray) C.jbyteArray {
	b, err := trackpadFeed(int64(id), bytesOf(env, event))
	return reply(env, b, err)
}

// See inaba_push_withdrawn.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_pushWithdrawn
func Java_me_alex4386_inaba_yoke_Libinaba_pushWithdrawn(env *C.JNIEnv, _ C.jclass, in C.jbyteArray) C.jbyteArray {
	b, err := pushWithdrawn(bytesOf(env, in))
	return reply(env, b, err)
}

// See inaba_push_open.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_pushOpen
func Java_me_alex4386_inaba_yoke_Libinaba_pushOpen(env *C.JNIEnv, _ C.jclass, key, sealed C.jbyteArray) C.jbyteArray {
	k, err := ecdh.X25519().NewPrivateKey(bytesOf(env, key))
	if err != nil {
		return reply(env, nil, err)
	}
	b, err := pushseal.Open(k, bytesOf(env, sealed))
	return reply(env, b, err)
}

// The public half of a device's 32-byte X25519 private key, which the server seals its notifications to.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_pushPublicKey
func Java_me_alex4386_inaba_yoke_Libinaba_pushPublicKey(env *C.JNIEnv, _ C.jclass, key C.jbyteArray) C.jbyteArray {
	k, err := ecdh.X25519().NewPrivateKey(bytesOf(env, key))
	if err != nil {
		return reply(env, nil, err)
	}
	return reply(env, k.PublicKey().Bytes(), nil)
}

// See inaba_peer_base: where the app's proxy for the server serves, on the loopback address.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_peerBase
func Java_me_alex4386_inaba_yoke_Libinaba_peerBase(env *C.JNIEnv, _ C.jclass, server C.jbyteArray) C.jbyteArray {
	base, err := peerBase(string(bytesOf(env, server)))
	return reply(env, []byte(base), err)
}

// The certificates, as PEM, that the proxy trusts for the server in place of the system's (peerRoots).
//
//export Java_me_alex4386_inaba_yoke_Libinaba_peerRoots
func Java_me_alex4386_inaba_yoke_Libinaba_peerRoots(env *C.JNIEnv, _ C.jclass, pem C.jbyteArray) C.jbyteArray {
	return reply(env, nil, peerRoots(bytesOf(env, pem)))
}

// See inaba_peer_direct.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_peerDirect
func Java_me_alex4386_inaba_yoke_Libinaba_peerDirect(env *C.JNIEnv, _ C.jclass, host C.jbyteArray) C.jboolean {
	if peerDirect(string(bytesOf(env, host))) {
		return C.JNI_TRUE
	}
	return C.JNI_FALSE
}

// See inaba_peer_reset.
//
//export Java_me_alex4386_inaba_yoke_Libinaba_peerReset
func Java_me_alex4386_inaba_yoke_Libinaba_peerReset(env *C.JNIEnv, _ C.jclass) { peerReset() }
