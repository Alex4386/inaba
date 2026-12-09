package me.alex4386.inaba.yoke.thread

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LocalNetworkTest {
    @Test
    fun local() {
        for (h in listOf(
            "192.168.1.10", "10.0.0.2", "172.16.0.1", "172.31.255.255", "127.0.0.1", "169.254.3.4", "100.64.0.1", "100.100.1.2",
            "mini.local", "Mini.Local.", "localhost", "nas", "::1", "[::1]", "fe80::1", "fd12:3456::1",
        )) assertTrue(h, onLocalNetwork(h))
    }

    @Test
    fun outside() {
        for (h in listOf(
            "inaba.example.com", "8.8.8.8", "172.32.0.1", "172.15.0.1", "192.169.1.1", "100.128.0.1", "11.0.0.1", "",
            "local.example.com", "2001:db8::1", "2130706433", "0x7f000001", "10.0.0.256", "1.2.3",
        )) assertFalse(h, onLocalNetwork(h))
    }
}
