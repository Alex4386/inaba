package me.alex4386.inaba.yoke.notify

import android.security.keystore.KeyGenParameterSpec
import androidx.annotation.RequiresApi
import android.security.keystore.KeyProperties
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.PublicKey
import java.security.spec.ECGenParameterSpec
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * This device's X25519 key for its notifications, held by the Android Keystore, which never lets the private
 * half out; and opening what the server sealed to it (internal/pushseal):
 * 0x01 | ephemeral public key (32) | nonce (12) | AES-256-GCM, keyed by
 * HKDF-SHA256(X25519(ephemeral, recipient), salt = ephemeral | recipient, info = "inaba push v1").
 * shortcut: pushseal's opening in Kotlin, as yoke's Sealed.open is in Swift; take it from libinaba once linked.
 */
@RequiresApi(31)
object PushKey {
    private const val ALIAS = "yoke.push"

    /** An X25519 public key as X.509 carries it: this prefix, then its 32 bytes. */
    private val X509 = byteArrayOf(0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x03, 0x21, 0x00)

    private fun keyStore() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    /** The key's public half, 32 bytes, made on first use. */
    fun publicKey(): ByteArray {
        val ks = keyStore()
        val cert = ks.getCertificate(ALIAS) ?: run {
            // The Keystore makes X25519 keys as EC keys on the curve "x25519" (Android 12 on).
            KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore").apply {
                initialize(KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_AGREE_KEY).setAlgorithmParameterSpec(ECGenParameterSpec("x25519")).build())
            }.generateKeyPair()
            ks.getCertificate(ALIAS)
        }
        return cert.publicKey.encoded.takeLast(32).toByteArray()
    }

    fun remove() = keyStore().deleteEntry(ALIAS)

    fun open(sealed: ByteArray): ByteArray {
        require(sealed.size >= 1 + 32 + 12 + 16 && sealed[0] == 1.toByte()) { "not sealed" }
        val eph = sealed.copyOfRange(1, 33)
        val private = keyStore().getKey(ALIAS, null) as PrivateKey
        val shared = KeyAgreement.getInstance("XDH", "AndroidKeyStore").run {
            init(private)
            doPhase(raw(eph), true)
            generateSecret()
        }
        val key = hkdf(shared, salt = eph + publicKey(), info = "inaba push v1".toByteArray())
        return Cipher.getInstance("AES/GCM/NoPadding").run {
            init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, sealed, 33, 12))
            doFinal(sealed, 45, sealed.size - 45)
        }
    }

    /** A peer's raw key as the Keystore takes it: it reads the X.509 encoding alone. */
    private fun raw(key: ByteArray) = object : PublicKey {
        override fun getAlgorithm() = "XDH"
        override fun getFormat() = "X.509"
        override fun getEncoded() = X509 + key
    }

    /** HKDF-SHA256 (RFC 5869) for one block: the 32 bytes AES-256 takes. */
    fun hkdf(secret: ByteArray, salt: ByteArray, info: ByteArray): ByteArray {
        val prk = Mac.getInstance("HmacSHA256").run { init(SecretKeySpec(salt, "HmacSHA256")); doFinal(secret) }
        return Mac.getInstance("HmacSHA256").run { init(SecretKeySpec(prk, "HmacSHA256")); doFinal(info + 1) }
    }
}
