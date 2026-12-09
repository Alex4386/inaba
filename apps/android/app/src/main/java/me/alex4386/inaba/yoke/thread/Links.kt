package me.alex4386.inaba.yoke.thread

import java.net.URI

/** Where an address opened in the app leads: what RootView.swift's onOpenURL tells apart. */
sealed interface Link {
    /** A machine's code to approve (…/ui/device?code=…); empty when the link carried none, to be typed. */
    data class Approve(val code: String) : Link

    /** An invite to a host (…/ui/invite/{token}). */
    data class Join(val token: String) : Link

    /**
     * A place in a host: the host alone, a thread, or a project, to start a thread in or, with projectThreads, to list
     * the threads of. Mirrors WorkspaceRoute in InabaKit's Workspace.swift.
     */
    data class Place(val host: String, val thread: String? = null, val project: String? = null, val projectThreads: Boolean = false) : Link
}

/** A link's address taken apart, or null when it is not one. */
private fun uri(s: String): URI? = runCatching { URI(s) }.getOrNull()?.takeIf { it.scheme != null }

private fun segments(u: URI): List<String> = u.path.orEmpty().split('/').filter { it.isNotEmpty() }

/**
 * A web UI address, the server's own or yoke's (me.alex4386.inaba://hosts/…), as where it leads; null for one the app
 * has no place for. Mirrors RootView.swift's onOpenURL, in its order.
 */
fun link(address: String): Link? {
    val u = uri(address.trim()) ?: return null
    deviceCodeIn(u)?.let { return Link.Approve(it) }
    val parts = segments(u)
    if ("invite" in parts) inviteToken(address)?.let { return Link.Join(it) }
    // The custom scheme's first part is where a web address has its host.
    val all = listOfNotNull(u.host) + parts
    val h = all.indexOf("hosts")
    if (h < 0 || all.size <= h + 1) return null
    val rest = all.drop(h + 2)
    return when (rest.takeIf { it.size >= 2 }?.get(0)) {
        "threads" -> Link.Place(all[h + 1], thread = rest[1])
        "projects" -> Link.Place(all[h + 1], project = rest[1], projectThreads = rest.getOrNull(2) == "threads")
        else -> Link.Place(all[h + 1])
    }
}

/**
 * The code `inaba login` shows, as BCDF-GHJK, from what was typed; null until it has its eight letters. Mirrors
 * HostAdmin.deviceCode(_:) in InabaKit's HostAdmin.swift.
 */
fun deviceCode(typed: String): String? {
    val letters = typed.uppercase().filter { it in 'A'..'Z' }
    return if (letters.length == 8) "${letters.take(4)}-${letters.takeLast(4)}" else null
}

/** The code in the link `inaba login` opens, …/ui/device?code=…; null for any other link. Mirrors HostAdmin.deviceCode(in:). */
private fun deviceCodeIn(u: URI): String? {
    if (!u.path.orEmpty().endsWith("/device")) return null
    return u.query.orEmpty().split('&').firstOrNull { it.startsWith("code=") }?.removePrefix("code=") ?: ""
}

/**
 * The token of an invite, from its link (…/ui/invite/{token}) or the token pasted alone; null when it is neither.
 * Mirrors HostAdmin.inviteToken in InabaKit's HostAdmin.swift.
 */
fun inviteToken(typed: String): String? {
    val s = typed.trim()
    uri(s)?.let { u ->
        val parts = segments(u)
        val at = parts.lastIndexOf("invite")
        return if (at >= 0) parts.getOrNull(at + 1) else null
    }
    return s.takeUnless { it.isEmpty() || '/' in it || it.any(Char::isWhitespace) }
}

/** Where an invite leads, for passing on: the web UI's page for it. Mirrors HostAdmin.inviteURL in InabaKit's HostAdmin.swift. */
fun inviteURL(server: String, token: String): String = "${server.trimEnd('/')}/ui/invite/$token"
