package me.alex4386.inaba.yoke.thread

import inaba.v1.Server
import org.junit.Assert.assertEquals
import org.junit.Test

class HostsTest {
    private fun host(id: String, online: Boolean) = Server.Host.newBuilder().setId(id).setName(id).setOnline(online).build()

    @Test
    fun aHostIsOfflineOnlyAfterTwoReadsSaySo() {
        val read = listOf(host("b", false), host("a", false), host("C", true))
        // b was online a read ago: one missed beat does not show it offline, and it sorts with those online.
        assertEquals(listOf("b" to true, "C" to true, "a" to false), steadyHosts(read, setOf("b")).map { it.id to it.online })
        // The read after, which no longer remembers it online.
        assertEquals(listOf("C" to true, "a" to false, "b" to false), steadyHosts(read, setOf("C")).map { it.id to it.online })
    }
}
