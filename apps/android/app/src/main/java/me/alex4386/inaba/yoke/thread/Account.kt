package me.alex4386.inaba.yoke.thread

import java.net.URI

/** A browser as people name it, from the user agent it signed in with: "Safari · macOS". Mirrors browserName in InabaKit's Account.swift. */
fun browserName(agent: String): String {
    val has = { s: String -> s in agent }
    val browser = if (has("Edg/")) "Edge" else if (has("Chrome/")) "Chrome" else if (has("Firefox/")) "Firefox" else if (has("Safari/")) "Safari" else ""
    val os = if (has("Mac OS X") && !has("iPhone") && !has("iPad")) "macOS" else if (has("Windows")) "Windows" else if (has("Android")) "Android"
    else if (has("iPhone") || has("iPad")) "iOS" else if (has("Linux")) "Linux" else ""
    return listOf(browser, os).filter { it.isNotEmpty() }.joinToString(" · ").ifEmpty { agent.ifEmpty { "—" } }
}

/** The most a display name has, as the server counts it. */
const val DISPLAY_NAME_MAX = 64

/** At most max code points of what was typed: the server counts code points, not chars (ProfileView.swift's name field). */
fun capped(typed: String, max: Int = DISPLAY_NAME_MAX): String =
    if (typed.codePointCount(0, typed.length) > max) typed.substring(0, typed.offsetByCodePoints(0, max)) else typed

/** A server as Settings and the sign-in name it: its port too, which tells two servers on one machine apart (SettingsView.server). */
fun serverName(address: String): String {
    val url = runCatching { URI(address) }.getOrNull()
    return listOfNotNull(url?.host, url?.port?.takeIf { it >= 0 }?.toString()).joinToString(":").ifEmpty { address }
}
