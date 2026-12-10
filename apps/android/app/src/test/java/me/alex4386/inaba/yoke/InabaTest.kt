package me.alex4386.inaba.yoke

import org.junit.Assert.assertEquals
import org.junit.Test

class InabaTest {
    @Test
    fun aHostIsReachedThroughTheProxyWhenThereIsOne() {
        assertEquals("http://127.0.0.1:41234/hosts/h1", hostURL("http://127.0.0.1:41234", "https://example.com", "h1"))
        // Without libinaba, through the server's relay, under its path too (InabaTests.swift).
        assertEquals("https://example.com/hosts/h1", hostURL(null, "https://example.com", "h1"))
        assertEquals("https://example.com/inaba/hosts/h1", hostURL(null, "https://example.com/inaba", "h1"))
    }
}
