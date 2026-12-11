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

/** Under a sign-in's name: when it was made, when it was last used, and where from, a line each, the lines not known left out. */
fun signInDetail(signedIn: String, lastUsed: String?, location: String, ip: String): String =
    listOfNotNull(signedIn, lastUsed, listOf(location, ip).filter { it.isNotEmpty() }.joinToString(" · ").ifEmpty { null }).joinToString("\n")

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

/** The languages inaba speaks, by tag, each named in itself. Mirrors AgentLanguage.languages in InabaKit's Account.swift. */
val AGENT_LANGUAGES = listOf("en" to "English", "ko" to "한국어", "ja" to "日本語", "zh-Hans" to "简体中文", "zh-Hant" to "繁體中文")

/**
 * The tag a new thread is made with for the Agent Language chosen in Settings ("interface", "auto" or a tag), given the
 * app's own language; empty leaves it to the agent. Mirrors AgentLanguage.tag in InabaKit's Account.swift.
 */
fun agentLanguageTag(choice: String, appLanguage: String): String = when (choice) {
    "", "interface" -> appLanguage
    "auto" -> ""
    else -> choice
}

/**
 * The events a notification channel can hear, as the server names them. Mirrors ChannelEvents in InabaKit's
 * Account.swift, which reads the list from libinaba (rules.ChannelEvents in internal/rules/events.go); libinaba's JNI
 * has no routine for it, so the four names are written again here: a change there is a change here, which AccountTest
 * holds it to. A list behind the server's still saves a channel as it was (wire's had).
 */
object ChannelEvents {
    /** In the order they are offered. */
    val all = listOf("turn.ended", "turn.failed", "input.needed", "agent.notified")

    /**
     * What is sent for the events chosen: all of them is none named, which also takes events added later. had is what
     * the channel named before: left as chosen it is sent as it was, and an event of it this build does not know stays.
     */
    fun wire(chosen: Set<String>, had: List<String> = emptyList()): List<String> = when {
        chosen == chosen(had) -> had
        chosen.containsAll(all) -> emptyList()
        else -> all.filter { it in chosen } + had.filter { it !in all && it in chosen }
    }

    /** The events a channel hears, as chosen: none named is all. */
    fun chosen(wire: List<String>): Set<String> = if (wire.isEmpty()) all.toSet() else wire.toSet()
}

/** The scopes of a token for MCP clients, as CreateTokenRequest in server.proto names them: one with none has the whole API. */
const val SCOPE_READ = "threads.read"
const val SCOPE_ACT = "threads.act"

/** The scopes the two boxes ask for, Act with Read, as Act brings it; none when neither is checked. */
fun tokenScopes(read: Boolean, act: Boolean): List<String> = listOfNotNull(SCOPE_READ.takeIf { read || act }, SCOPE_ACT.takeIf { act })
