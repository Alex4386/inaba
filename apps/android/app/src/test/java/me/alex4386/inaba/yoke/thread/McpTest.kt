package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Mcp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The sums of Inaba Yoke's McpServersView.swift. */
class McpTest {
    private fun server(name: String) = Mcp.McpServer.newBuilder().setName(name).build()

    @Test
    fun aServerIsShownByItsCommandOrItsAddress() {
        assertEquals("npx -y pkg", mcpTarget(Mcp.McpServer.newBuilder().setCommand("npx").addArgs("-y").addArgs("pkg").build()))
        assertEquals("https://example.com/mcp", mcpTarget(Mcp.McpServer.newBuilder().setUrl("https://example.com/mcp").setCommand("x").build()))
    }

    @Test
    fun itsProjectsAreNamedAndAnUnknownOneKeepsItsId() {
        val projects = listOf(Host.Project.newBuilder().setId("p1").setName("One").build())
        assertEquals(listOf("One", "gone"), mcpProjects(Mcp.McpServer.newBuilder().addProjectIds("p1").addProjectIds("gone").build(), projects))
        assertEquals(emptyList<String>(), mcpProjects(server("a"), projects))
    }

    @Test
    fun theSignInComesBackToTheServersCallbackForTheHost() {
        assertEquals("https://inaba.example/oauth/mcp/h1/callback", mcpRedirect("https://inaba.example", "h1"))
    }

    @Test
    fun onlyAnAddressNotAskedYetIsLookedAtAgain() {
        val asked = Mcp.McpServer.newBuilder().setUrl("https://a").setSignIn(Mcp.McpSignIn.MCP_SIGN_IN_SIGNED_OUT).build()
        assertFalse(mcpUnasked(listOf(asked, Mcp.McpServer.newBuilder().setCommand("npx").build())))
        assertTrue(mcpUnasked(listOf(asked, Mcp.McpServer.newBuilder().setUrl("https://b").build())))
    }

    @Test
    fun aNameTheHostHasOrOnePickedAlreadyIsTaken() {
        val found = listOf(server("a"), server("b"), server("b"))
        assertTrue(mcpTaken(found, listOf(server("a")), emptyList(), 0))
        assertFalse(mcpTaken(found, emptyList(), emptyList(), 1))
        assertTrue(mcpTaken(found, emptyList(), listOf(1), 2))
        // The one picked can still be let go.
        assertFalse(mcpTaken(found, emptyList(), listOf(1), 1))
        assertTrue(mcpTaken(found, emptyList(), emptyList(), 9))
    }

    @Test
    fun anEditedServerIsACommandOrAnAddressNeverBoth() {
        val saved = Mcp.McpServer.newBuilder().setId("m1").setUrl("https://old").putHeaders("A", "b").setOauthClientId("id")
            .setLocalSignIn(true).addProjectIds("gone").addProjectIds("p1").build()
        val command = editedMcpServer(saved, " files ", true, false, " npx ", "-y\n\n pkg ", "KEY=value", "https://typed", "X: y", "id", "secret", true, setOf("gone", "p2"), listOf("p1", "p2"))
        assertEquals("files", command.name)
        assertEquals("npx", command.command)
        assertEquals(listOf("-y", "pkg"), command.argsList)
        assertEquals(mapOf("KEY" to "value"), command.envMap)
        assertEquals("", command.url)
        assertEquals(emptyMap<String, String>(), command.headersMap)
        assertEquals("", command.oauthClientId)
        assertEquals("", command.oauthClientSecret)
        assertFalse(command.localSignIn)
        // The unknown project stays, the unticked one goes, the newly ticked one is added after.
        assertEquals(listOf("gone", "p2"), command.projectIdsList)

        val address = editedMcpServer(command, "files", false, true, "npx", "-y", "KEY=value", " https://new ", "Authorization: Bearer a:b", " id ", "", true, emptySet(), emptyList())
        assertEquals("https://new", address.url)
        assertEquals(mapOf("Authorization" to "Bearer a:b"), address.headersMap)
        assertEquals("", address.command)
        assertEquals(emptyList<String>(), address.argsList)
        assertEquals(emptyMap<String, String>(), address.envMap)
        assertEquals("id", address.oauthClientId)
        assertTrue(address.localSignIn)
        assertFalse(address.enabled)
        assertEquals(emptyList<String>(), address.projectIdsList)
    }
}
