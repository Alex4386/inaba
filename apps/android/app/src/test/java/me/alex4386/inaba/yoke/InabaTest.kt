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

class UserAgentTest {
    @Test
    fun theUserAgentNamesTheDeviceAsTheServerReadsIt() {
        assertEquals("InabaYoke/0.0.1-alpha.37 (Google; Pixel 9; Android 15; API 35)", userAgent("0.0.1-alpha.37", "Google", "Pixel 9", "15", 35))
        // What would end a part early is left out of it.
        assertEquals("InabaYoke/1.0 (odd maker; Model  X; Android 16; API 36)", userAgent("1.0", "odd;maker", "Model (X)", "16", 36))
        // So is anything OkHttp would refuse in a header.
        assertEquals("InabaYoke/1.0 (Xiaomi; 15 Pro; Android 16; API 36)", userAgent("1.0", "Xiaomi", "\u5c0f\u7c73 15\tPro", "16", 36))
    }
}
