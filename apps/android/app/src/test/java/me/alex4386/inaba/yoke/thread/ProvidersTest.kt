package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The cases of InabaKit's HostAdminTests.swift that are about providers, and the sums of ProvidersView.swift. */
class ProvidersTest {
    @Test
    fun pairsReadAsEnvFilesAndComeBackSorted() {
        val env = pairs(" B=2 \n\nA = x=y\nFLAG\n", "=")
        assertEquals(mapOf("A" to "x=y", "B" to "2", "FLAG" to ""), env)
        assertEquals("A=x=y\nB=2\nFLAG=", pairLines(env, "="))
    }

    @Test
    fun aCommandIsSplitAtSpaces() {
        assertEquals(listOf("npx", "-y", "pkg"), words("  npx -y\tpkg \n"))
        assertEquals(emptyList<String>(), words("  "))
    }

    @Test
    fun anAgentIDFollowsTheHostsRule() {
        for (ok in listOf("claude", "claude-2", "my_agent", "0", "a".repeat(40))) assertTrue(ok, validProviderID(ok))
        for (bad in listOf("", "-claude", "Claude", "a b", "a".repeat(41), "claude\n")) assertFalse(bad, validProviderID(bad))
    }

    @Test
    fun theRegistryIconIsTheAgentTheCommandRuns() {
        var claude = Host.AcpAgent.newBuilder().setId("claude-acp").addAllCommand(listOf("npx", "-y", "@agentclientprotocol/claude-agent-acp@1.2.0")).setIcon("c.svg").build()
        assertEquals("c.svg", agentIcon("mine", listOf("npx", "@agentclientprotocol/claude-agent-acp"), "", listOf(claude)))
        // The host suggests claude-3 once claude and claude-2 are taken; any of them is still Claude.
        claude = claude.toBuilder().setProviderId("claude-3").build()
        assertEquals("c.svg", agentIcon("claude-2", listOf("x"), "", listOf(claude)))
        assertEquals("c.svg", agentIcon("claude", listOf("x"), "", listOf(claude)))
        assertNull(agentIcon("claudette", listOf("x"), "", listOf(claude)))
        assertEquals("data:own", agentIcon("x", emptyList(), "data:own", listOf(claude)))
        assertNull(agentIcon("x", listOf("y"), "", listOf(claude)))
        val uv = Host.AcpAgent.newBuilder().setId("u").addAllCommand(listOf("uvx", "tool==1.0")).setIcon("u.svg").build()
        assertEquals("u.svg", agentIcon("mine", listOf("uvx", "tool==2.0"), "", listOf(uv)))
    }

    private fun checked(id: String, at: Long?, enabled: Boolean = true, builtin: Boolean = false): Host.ProviderConfig {
        val status = Host.ProviderStatus.newBuilder()
        if (at != null) status.setCheckedAt(Timestamp.newBuilder().setSeconds(at / 1000))
        return Host.ProviderConfig.newBuilder().setId(id).setEnabled(enabled).setBuiltin(builtin).setStatus(status).build()
    }

    @Test
    fun anOfferedAgentIsCheckedAgainAfterTenMinutes() {
        val now = 10_000_000L
        assertFalse(providersStale(listOf(checked("a", now - 60_000)), now))
        assertTrue(providersStale(listOf(checked("a", now - 601_000)), now))
        assertTrue(providersStale(listOf(checked("a", null)), now))
        // One that is off, or built in, is never started to see.
        assertFalse(providersStale(listOf(checked("a", null, enabled = false), checked("sh", null, builtin = true)), now))
        assertEquals(9_000_000L, providersCheckedAt(listOf(checked("a", 8_000_000), checked("b", 9_000_000), checked("c", null))))
        assertNull(providersCheckedAt(listOf(checked("c", null))))
    }

    @Test
    fun anAgentOfTheRegistryIsAddedByTheIdTheHostSuggests() {
        val a = Host.AcpAgent.newBuilder().setId("claude-acp").setName("Claude").addCommand("npx").putEnv("K", "v").addTerminal("claude").addAllTerminalResume(listOf("claude", "--resume", "{session}"))
        val c = providerFrom(a.build())
        assertEquals("claude-acp", c.id)
        assertEquals("Claude", c.displayName)
        assertTrue(c.enabled)
        assertEquals(listOf("npx"), c.commandList)
        assertEquals(mapOf("K" to "v"), c.envMap)
        assertEquals(listOf("claude"), c.terminalList)
        assertEquals(3, c.terminalResumeCount)
        assertEquals("claude-2", providerFrom(a.setProviderId("claude-2").build()).id)
    }

    @Test
    fun listsAreNarrowedByWhatIsTyped() {
        val agents = listOf(
            Host.AcpAgent.newBuilder().setId("a").setName("Gemini").setDescription("Google's agent").build(),
            Host.AcpAgent.newBuilder().setId("b").setName("Codex").setDescription("OpenAI's").build(),
        )
        assertEquals(listOf("a"), agentsMatching(agents, " google ").map { it.id })
        assertEquals(2, agentsMatching(agents, " ").size)
        val models = listOf(
            Host.SessionOption.Choice.newBuilder().setValue("opus-5").setName("Opus").build(),
            Host.SessionOption.Choice.newBuilder().setValue("sonnet").setName("Sonnet").build(),
        )
        assertEquals(listOf("opus-5"), modelsMatching(models, "5").map { it.value })
        assertEquals(listOf("sonnet"), modelsMatching(models, "SON").map { it.value })
        val saved = Host.ProviderConfig.newBuilder().setId("p").addAllModels(models).addHiddenModels("gone").build()
        assertEquals(listOf("opus-5", "sonnet"), hidingModels(saved, setOf("sonnet", "opus-5", "gone")).hiddenModelsList)
    }

    @Test
    fun anEditedProviderKeepsWhatThePageDoesNotChange() {
        val saved = Host.ProviderConfig.newBuilder().setId("p").setEnabled(true).addAllCommand(listOf("npx", "-y", "pkg")).putEnv("A", "1").addHiddenModels("m").build()
        val same = editedProvider(saved, "", "", true, true, "npx -y pkg", "", "", listOf("A" to "1"))
        assertEquals(saved, same)
        val changed = editedProvider(saved, "data:x", "Mine", false, false, "run  it", "cli", "cli --resume {session}", listOf(" B " to "2", "" to "lost", "B" to "3"))
        assertEquals("data:x", changed.icon)
        assertEquals("Mine", changed.displayName)
        assertFalse(changed.enabled)
        assertTrue(changed.noPromptSuggestions)
        assertEquals(listOf("run", "it"), changed.commandList)
        assertEquals(listOf("cli"), changed.terminalList)
        assertEquals(listOf("cli", "--resume", "{session}"), changed.terminalResumeList)
        assertEquals(mapOf("B" to "3"), changed.envMap)
        assertEquals(listOf("m"), changed.hiddenModelsList)
        // A built-in one runs as inaba has it, whatever was typed.
        val builtin = editedProvider(saved.toBuilder().setBuiltin(true).build(), "", "Shell", true, false, "other", "", "", emptyList())
        assertEquals(listOf("npx", "-y", "pkg"), builtin.commandList)
        assertFalse(builtin.noPromptSuggestions)
        assertEquals("Shell", builtin.displayName)
    }
}
