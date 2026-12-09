package me.alex4386.inaba.yoke.notify

import java.security.SecureRandom
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.Store

/**
 * This device's X25519 key for its notifications, kept as yoke keeps it on iOS: the 32 bytes, sealed in the app's
 * store with a key the Android Keystore holds. libinaba opens what the server sealed to it.
 */
object PushKey {
    fun key(store: Store): ByteArray = store.pushKey ?: ByteArray(32).also { SecureRandom().nextBytes(it); store.pushKey = it }

    fun publicKey(store: Store): ByteArray = Libinaba.pushPublicKey(key(store))

    fun open(store: Store, sealed: ByteArray): ByteArray = Libinaba.pushOpen(key(store), sealed)
}
