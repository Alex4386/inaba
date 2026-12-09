package me.alex4386.inaba.yoke

/**
 * libinaba's yoke subset (cmd/libinaba, over JNI in jni.go): the business routines yoke shares with the host,
 * written once in Go. Each throws IllegalArgumentException with Go's message when it fails.
 */
object Libinaba {
    init {
        System.loadLibrary("inaba")
    }

    /** A server's address from what was typed (internal/rules.ServerURL). */
    fun serverURL(typed: String): String = String(serverURL(typed.toByteArray()))

    /** Opens a notification the server sealed to this device (internal/pushseal): its JSON. */
    external fun pushOpen(key: ByteArray, sealed: ByteArray): ByteArray

    /** The public half of the device's 32-byte X25519 private key. */
    external fun pushPublicKey(key: ByteArray): ByteArray

    private external fun serverURL(typed: ByteArray): ByteArray
}
