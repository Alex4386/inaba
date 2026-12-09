package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Mcp

// What is worked out of a host's MCP servers: the sums of Inaba Yoke's HostSettings/McpServersView.swift.

/** What a server runs, or where it is, on one line (the row of McpServersView). */
fun mcpTarget(m: Mcp.McpServer): String = m.url.ifEmpty { (listOf(m.command) + m.argsList).joinToString(" ") }

/** The projects whose threads get a server, by name, or by id for one the list does not know; none for every thread (McpServersView.scope). */
fun mcpProjects(m: Mcp.McpServer, projects: List<Host.Project>): List<String> =
    m.projectIdsList.map { id -> projects.find { it.id == id }?.name ?: id }

/** Where a server's sign-in sends the browser back: the inaba server's own callback for the host (McpServersView.signIn). */
fun mcpRedirect(server: String, hostId: String): String = "$server/oauth/mcp/$hostId/callback"

/** Whether the host has yet to ask an address server if it wants a sign-in, so one look later shows the answer (McpServersView.save). */
fun mcpUnasked(servers: List<Mcp.McpServer>): Boolean = servers.any { it.url.isNotEmpty() && it.signIn == Mcp.McpSignIn.MCP_SIGN_IN_UNSPECIFIED }

/** A name the host has, or one of the same name picked already, cannot be added again (ImportMcpServersView.taken). */
fun mcpTaken(found: List<Mcp.McpServer>, have: List<Mcp.McpServer>, picked: List<Int>, i: Int): Boolean {
    val name = found.getOrNull(i)?.name ?: return true
    return have.any { it.name == name } || picked.any { it != i && found.getOrNull(it)?.name == name }
}

/**
 * A server as edited: what its editor's fields hold laid over what the host has. It is a command or an address, never
 * both, so the other kind's fields are emptied; an empty secret keeps the one the host has. Scoped ids the list does
 * not know (it failed to load, or the project is gone) are kept: none left would give the server to every thread
 * (McpServerEditor.submit).
 */
fun editedMcpServer(
    saved: Mcp.McpServer, name: String, enabled: Boolean, http: Boolean,
    command: String, args: String, env: String,
    url: String, headers: String, clientId: String, clientSecret: String, localSignIn: Boolean,
    scoped: Set<String>, known: List<String>,
): Mcp.McpServer {
    val added = known.filter { it in scoped && it !in saved.projectIdsList }
    val m = saved.toBuilder().setName(name.trim()).setEnabled(enabled)
        .clearProjectIds().addAllProjectIds(saved.projectIdsList.filter { it in scoped } + added)
        .clearArgs().clearEnv().clearHeaders()
    return if (http) {
        m.setUrl(url.trim()).putAllHeaders(pairs(headers, ":")).setCommand("")
            .setOauthClientId(clientId.trim()).setOauthClientSecret(clientSecret).setLocalSignIn(localSignIn).build()
    } else {
        m.setCommand(command.trim()).addAllArgs(nonEmptyLines(args)).putAllEnv(pairs(env, "=")).setUrl("")
            .setOauthClientId("").setOauthClientSecret("").setLocalSignIn(false).build()
    }
}
