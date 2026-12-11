package me.alex4386.inaba.yoke.thread

import org.junit.Assert.assertEquals
import org.junit.Test

class AccountTest {
    /** The cases of InabaKit's AccountTests. */
    @Test
    fun aBrowserIsNamedFromItsUserAgent() {
        assertEquals("Safari · macOS", browserName("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"))
        assertEquals("Safari · iOS", browserName("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1"))
        assertEquals("Edge · Windows", browserName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36 Edg/120.0"))
        assertEquals("curl/8.0", browserName("curl/8.0"))
        assertEquals("—", browserName(""))
    }

    @Test
    fun aSignInSaysWhenAndWhereALineEach() {
        assertEquals("Signed in today\nLast used now\nSeoul · 203.0.113.7", signInDetail("Signed in today", "Last used now", "Seoul", "203.0.113.7"))
        assertEquals("Signed in today\n203.0.113.7", signInDetail("Signed in today", null, "", "203.0.113.7"))
        assertEquals("Signed in today", signInDetail("Signed in today", null, "", ""))
    }

    @Test
    fun aDisplayNameIsCutByCodePoints() {
        assertEquals("abc", capped("abc"))
        assertEquals("a".repeat(64), capped("a".repeat(70)))
        // An emoji is two chars and one code point: 64 of them stay whole.
        assertEquals("😀".repeat(64), capped("😀".repeat(65)))
    }

    @Test
    fun aServerIsNamedByHostAndPort() {
        assertEquals("inaba.example.com", serverName("https://inaba.example.com"))
        assertEquals("localhost:8080", serverName("https://localhost:8080/"))
        assertEquals("not an address", serverName("not an address"))
    }

    @Test
    fun theAgentLanguageIsTheAppsOwnTheAgentsChoiceOrTheOnePicked() {
        assertEquals("ko", agentLanguageTag("interface", "ko"))
        assertEquals("ko", agentLanguageTag("", "ko"))
        assertEquals("", agentLanguageTag("auto", "ko"))
        assertEquals("zh-Hant", agentLanguageTag("zh-Hant", "ko"))
    }

    @Test
    fun everyChannelEventIsSentAsNoneNamed() {
        assertEquals(emptyList<String>(), ChannelEvents.wire(ChannelEvents.all.toSet()))
        assertEquals(emptyList<String>(), ChannelEvents.wire(ChannelEvents.all.toSet() + "one.added.later"))
        // In the server's order, whatever order they were chosen in.
        assertEquals(listOf("turn.ended", "input.needed"), ChannelEvents.wire(setOf("input.needed", "turn.ended")))
        assertEquals(ChannelEvents.all.toSet(), ChannelEvents.chosen(emptyList()))
        assertEquals(setOf("turn.failed"), ChannelEvents.chosen(listOf("turn.failed")))
    }

    @Test
    fun aChannelNamingEventsThisBuildDoesNotKnowKeepsThem() {
        // Every event known here but not one added since: saved untouched, it does not become every event.
        assertEquals(ChannelEvents.all, ChannelEvents.wire(ChannelEvents.chosen(ChannelEvents.all), ChannelEvents.all))
        val had = listOf("turn.ended", "one.added.later")
        assertEquals(had, ChannelEvents.wire(ChannelEvents.chosen(had), had))
        assertEquals(listOf("turn.ended", "turn.failed", "one.added.later"), ChannelEvents.wire(ChannelEvents.chosen(had) + "turn.failed", had))
        assertEquals(listOf("one.added.later"), ChannelEvents.wire(setOf("one.added.later"), had))
        assertEquals(emptyList<String>(), ChannelEvents.wire(ChannelEvents.all.toSet() + "one.added.later", had))
    }

    @Test
    fun theChannelEventsAreTheServers() {
        // The list is libinaba's (rules.ChannelEvents), written again in Kotlin: read from the Go to hold the copy to it.
        val go = java.io.File("../../../internal/rules/events.go").readText()
        val named = Regex("""(\w+)\s*=\s*"([^"]+)"""").findAll(go).associate { it.groupValues[1] to it.groupValues[2] }
        val listed = Regex("""ChannelEvents = \[]string\{([^}]*)}""").find(go)!!.groupValues[1].split(',').map { named.getValue(it.trim()) }
        assertEquals(listed, ChannelEvents.all)
    }

    @Test
    fun actBringsReadAndNoBoxAsksForNothing() {
        assertEquals(listOf(SCOPE_READ), tokenScopes(read = true, act = false))
        assertEquals(listOf(SCOPE_READ, SCOPE_ACT), tokenScopes(read = false, act = true))
        assertEquals(listOf(SCOPE_READ, SCOPE_ACT), tokenScopes(read = true, act = true))
        assertEquals(emptyList<String>(), tokenScopes(read = false, act = false))
    }
}
