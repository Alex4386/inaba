package me.alex4386.inaba.yoke.notify

import androidx.test.ext.junit.runners.AndroidJUnit4
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.SecureRandom
import java.security.spec.X509EncodedKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith

/** The Keystore's X25519 key opens what is sealed to it as internal/pushseal seals. */
@RunWith(AndroidJUnit4::class)
class PushKeyDeviceTest {
    @Test
    fun opensWhatIsSealedToIt() {
        val recipient = PushKey.publicKey()
        val prefix = byteArrayOf(0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x03, 0x21, 0x00)
        val to = KeyFactory.getInstance("XDH").generatePublic(X509EncodedKeySpec(prefix + recipient))
        val eph = KeyPairGenerator.getInstance("XDH").generateKeyPair()
        val ephRaw = eph.public.encoded.takeLast(32).toByteArray()
        val shared = KeyAgreement.getInstance("XDH").run { init(eph.private); doPhase(to, true); generateSecret() }
        val key = PushKey.hkdf(shared, ephRaw + recipient, "inaba push v1".toByteArray())
        val nonce = ByteArray(12).also { SecureRandom().nextBytes(it) }
        val box = Cipher.getInstance("AES/GCM/NoPadding").run {
            init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, nonce))
            doFinal("""{"title":"t"}""".toByteArray())
        }
        val sealed = byteArrayOf(1) + ephRaw + nonce + box
        assertEquals("""{"title":"t"}""", String(PushKey.open(sealed)))
    }
}
