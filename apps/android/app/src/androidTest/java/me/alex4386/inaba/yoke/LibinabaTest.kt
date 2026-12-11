package me.alex4386.inaba.yoke

import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith

/** libinaba over JNI, on the device's own ABI. */
@RunWith(AndroidJUnit4::class)
class LibinabaTest {
    private fun hex(s: String) = s.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    @Test
    fun serverURL() {
        assertEquals("https://example.com/inaba", Libinaba.serverURL(" example.com/inaba/ui/hosts?x=1 "))
        assertEquals("server \"ftp://x\" is not an http(s) URL", runCatching { Libinaba.serverURL("ftp://x") }.exceptionOrNull()?.message)
    }

    /** Sealed by internal/pushseal.Seal to the key 01 02 … 20. */
    @Test
    fun pushOpen() {
        val key = ByteArray(32) { (it + 1).toByte() }
        assertArrayEquals(hex("07a37cbc142093c8b755dc1b10e86cb426374ad16aa853ed0bdfc0b2b86d1c7c"), Libinaba.pushPublicKey(key))
        val sealed = hex(
            "011ab4e4426b9833377b3f4c28aa2f837cc48969bc4d801259d14742421056fe430cc567481ac23762a1d2a931d77f7921f14528704531a940ef5d21589c845a3361242abb68f0da4747ff909f1852c48e61aea71b",
        )
        assertEquals("""{"title":"t","body":"b"}""", String(Libinaba.pushOpen(key, sealed)))
        sealed[sealed.size - 1] = (sealed.last() + 1).toByte()
        assert(runCatching { Libinaba.pushOpen(key, sealed) }.isFailure)
    }

    @Test
    fun pushWithdrawn() {
        val request = """{"shown":[{"tag":"t/input.needed","at":10},{"tag":"t/input.needed","at":30}],"withdraw":[{"tag":"t/input.needed","before":20}]}"""
        assertEquals("[0]", Libinaba.pushWithdrawn(request))
    }
}
