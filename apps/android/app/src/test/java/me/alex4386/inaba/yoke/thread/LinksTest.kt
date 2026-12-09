package me.alex4386.inaba.yoke.thread

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The cases of HostAdminTests.swift and WorkspaceTests.swift, and RootView's order between them. */
class LinksTest {
    @Test
    fun deviceCodes() {
        assertEquals("BCDF-GHJK", deviceCode("bcdf ghjk"))
        assertEquals("BCDF-GHJK", deviceCode("BCDF-GHJK"))
        assertNull(deviceCode("BCDF-GHJ"))
        assertNull(deviceCode("BCDF-GHJKL"))
        assertEquals(Link.Approve("BCDF-GHJK"), link("https://x/ui/device?code=BCDF-GHJK"))
        assertEquals(Link.Approve(""), link("https://x/ui/device"))
        assertEquals(Link.Approve("BCDF-GHJK"), link("me.alex4386.inaba://ui/device?code=BCDF-GHJK"))
    }

    @Test
    fun inviteTokens() {
        assertEquals("abc123", inviteToken("https://x/inaba/ui/invite/abc123"))
        assertEquals("abc123", inviteToken(" abc123 "))
        assertNull(inviteToken("https://x/ui/device?code=A"))
        assertNull(inviteToken("https://x/ui/invite"))
        assertNull(inviteToken("not a token"))
        assertNull(inviteToken(""))
        assertEquals(Link.Join("t"), link("https://x/ui/invite/t"))
        assertEquals(Link.Join("t"), link("me.alex4386.inaba://ui/invite/t"))
        // The link made for an invite is one that is read back.
        assertEquals("https://x/inaba/ui/invite/abc123", inviteURL("https://x/inaba/", "abc123"))
        assertEquals("abc123", inviteToken(inviteURL("https://x", "abc123")))
    }

    @Test
    fun places() {
        assertEquals(Link.Place("h1", thread = "t1"), link("https://s.example/ui/hosts/h1/threads/t1"))
        assertEquals(Link.Place("h1", project = "p1", projectThreads = true), link("https://s.example/ui/hosts/h1/projects/p1/threads"))
        assertEquals(Link.Place("h1", project = "p1"), link("https://s.example/ui/hosts/h1/projects/p1"))
        assertEquals(Link.Place("h1"), link("https://s.example/ui/hosts/h1"))
        assertEquals(Link.Place("h2", thread = "t2"), link("me.alex4386.inaba://hosts/h2/threads/t2"))
        assertEquals(Link.Place("h2"), link("me.alex4386.inaba://hosts/h2"))
        assertNull(link("https://s.example/ui/admin"))
        assertNull(link("me.alex4386.inaba://auth-callback?code=x"))
        assertNull(link("not a link"))
    }
}
