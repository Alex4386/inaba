package me.alex4386.inaba.yoke.thread

import inaba.v1.Server
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AdminTest {
    private fun user(id: String, name: String, display: String = "", admin: Boolean = false) =
        Server.User.newBuilder().setId(id).setName(name).setDisplayName(display).setAdmin(admin).build()

    private fun host(name: String, online: Boolean = false, owner: String = "", ownerName: String = "") =
        Server.Host.newBuilder().setId(name).setName(name).setOnline(online).setOwnerId(owner).setOwnerName(ownerName).build()

    @Test
    fun passwordsAreCountedInCodePoints() {
        assertFalse(validPassword("1234567"))
        assertTrue(validPassword("12345678"))
        // Seven emoji are fourteen chars, and still seven characters to the server.
        assertFalse(validPassword("😀".repeat(7)))
        assertTrue(validPassword("😀".repeat(8)))
    }

    @Test
    fun aMadePasswordIsTwentyUrlSafeLetters() {
        val made = randomPassword()
        assertTrue(Regex("[A-Za-z0-9_-]{20}").matches(made))
        assertTrue(validPassword(made))
        assertNotEquals(made, randomPassword())
    }

    @Test
    fun accountsAreFoundAndOrdered() {
        val users = listOf(user("1", "zoe", "Zoe"), user("2", "root", "Admin", admin = true), user("3", "bob"))
        val owned = mapOf("3" to 2, "1" to 1)
        assertEquals(listOf("2", "3", "1"), accountsListed(users, "", AccountSort.NAME, owned).map { it.id })
        assertEquals(listOf("2", "1", "3"), accountsListed(users, "", AccountSort.ROLE, owned).map { it.id })
        assertEquals(listOf("3", "1", "2"), accountsListed(users, "", AccountSort.HOSTS, owned).map { it.id })
        // By the name it signs in with or the one it shows, whatever the case.
        assertEquals(listOf("2"), accountsListed(users, " ROOT ", AccountSort.NAME, owned).map { it.id })
        assertEquals(listOf("2"), accountsMatching(users, "admin").map { it.id })
    }

    @Test
    fun hostsOwnedAreCountedByOwner() {
        val hosts = listOf(host("a", owner = "1"), host("b", owner = "1"), host("c"), host("d", owner = "2"))
        assertEquals(mapOf("1" to 2, "2" to 1), ownedHosts(hosts))
    }

    @Test
    fun everyHostIsListedOnlineFirstAndFoundByOwner() {
        val hosts = listOf(host("beta"), host("Alpha"), host("zed", online = true, ownerName = "Mina"))
        assertEquals(listOf("zed", "Alpha", "beta"), adminHostsListed(hosts, "").map { it.name })
        assertEquals(listOf("zed"), adminHostsListed(hosts, "mina").map { it.name })
        assertEquals(listOf("beta"), adminHostsListed(hosts, "BET").map { it.name })
    }

    @Test
    fun theChartKeepsTheLastMinute() {
        val full = (1..CPU_SAMPLES).map { it.toDouble() }
        val next = cpuSamples(full, 99.0)
        assertEquals(CPU_SAMPLES, next.size)
        assertEquals(2.0, next.first(), 0.0)
        assertEquals(99.0, next.last(), 0.0)
    }

    @Test
    fun aMeterTurnsOverThreeQuartersAndNineTenths() {
        assertEquals(MeterLevel.FINE, meterLevel(0.75))
        assertEquals(MeterLevel.HIGH, meterLevel(0.76))
        assertEquals(MeterLevel.HIGH, meterLevel(0.9))
        assertEquals(MeterLevel.FULL, meterLevel(0.91))
    }
}
