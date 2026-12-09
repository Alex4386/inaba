package me.alex4386.inaba.yoke

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** internal/rules/serverurl_test.go's cases, which the Go original is held to. */
class InabaTest {
    @Test
    fun serverURL() {
        mapOf(
            "inaba.example.com" to "https://inaba.example.com",
            " https://inaba.example.com/ \n" to "https://inaba.example.com",
            "https://inaba.example.com/ui" to "https://inaba.example.com",
            "https://inaba.example.com/ui/hosts/h1/threads/t1?x=1#y" to "https://inaba.example.com",
            "http://nas.local:8080/ui/" to "http://nas.local:8080",
            "HTTP://nas.local:8080" to "http://nas.local:8080",
            "localhost:8080" to "https://localhost:8080",
            "https://example.com/inaba/ui/hosts" to "https://example.com/inaba",
            "https://example.com/uikit" to "https://example.com/uikit",
            "https://example.com/a%20b/ui" to "https://example.com/a%20b",
        ).forEach { (typed, want) -> assertEquals(typed, want, Inaba.serverURL(typed)) }
        listOf("", "  ", "ftp://x", "https://", "not a url at all://", "https://a b").forEach { assertNull(it, Inaba.serverURL(it)) }
    }
}
