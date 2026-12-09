package me.alex4386.inaba.yoke.notify

import org.junit.Assert.assertEquals
import org.junit.Test

class PushKeyTest {
    private fun hex(s: String) = s.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    /** RFC 5869's first test case: its output's first 32 bytes. */
    @Test
    fun hkdf() {
        val okm = PushKey.hkdf(hex("0b".repeat(22)), salt = hex("000102030405060708090a0b0c"), info = hex("f0f1f2f3f4f5f6f7f8f9"))
        assertEquals("3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf", okm.joinToString("") { "%02x".format(it) })
    }
}
