package me.alex4386.inaba.yoke.thread

import inaba.v1.Server
import java.security.SecureRandom

// What the server's administration works out before it draws: Inaba Yoke's Admin/*.swift, and the password rule and
// generator of InabaKit.

/** What to call a person: the name they sign in with when they gave no other (shownName in Workspace.swift). */
val Server.User.shownName: String get() = displayName.ifEmpty { name }

/**
 * The fewest characters a password has. Mirrors Password.minimum in InabaKit's Account.swift, which reads it from
 * libinaba (rules.MinPassword in internal/rules/password.go); libinaba's JNI has no routine for it, so the number is
 * written again here: a change there is a change here. The server still refuses a short one.
 */
const val MIN_PASSWORD = 8

/** Whether the server would take it: counted as the server counts, in code points (Password.valid, rules.CheckPassword). */
fun validPassword(password: String): Boolean = password.codePointCount(0, password.length) >= MIN_PASSWORD

/**
 * A password for someone else to sign in with once: long, random, and easy to copy. Mirrors HostAdmin.randomPassword
 * in InabaKit: 15 random bytes as URL-safe base64 there, which is these 20 letters of its alphabet, each as likely.
 */
fun randomPassword(random: SecureRandom = SecureRandom()): String = buildString { repeat(20) { append(PASSWORD_LETTERS[random.nextInt(PASSWORD_LETTERS.length)]) } }

private const val PASSWORD_LETTERS = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

/** How Accounts is ordered (AccountsView.Sort). */
enum class AccountSort { NAME, ROLE, HOSTS }

/** How many hosts each account owns, by its id, of every host on the server (AccountsView.load). */
fun ownedHosts(hosts: List<Server.Host>): Map<String, Int> = hosts.filter { it.ownerId.isNotEmpty() }.groupingBy { it.ownerId }.eachCount()

/** The accounts whose sign-in or display name has what was typed (AccountsView.listed, AddMemberView.listed). */
fun accountsMatching(users: List<Server.User>, query: String): List<Server.User> {
    val q = query.trim().lowercase()
    return users.filter { q.isEmpty() || q in it.name.lowercase() || q in it.displayName.lowercase() }
}

/** Accounts as their list shows them: those that match, by name, administrators first, or the most hosts owned first (AccountsView.listed). */
fun accountsListed(users: List<Server.User>, query: String, sort: AccountSort, owned: Map<String, Int>): List<Server.User> {
    val found = accountsMatching(users, query)
    return when (sort) {
        AccountSort.NAME -> found.sortedBy { it.shownName.lowercase() }
        AccountSort.ROLE -> found.sortedWith(compareBy({ !it.admin }, { it.shownName }))
        AccountSort.HOSTS -> found.sortedByDescending { owned[it.id] ?: 0 }
    }
}

/** Every host of the server as its list shows them: those whose name or owner has what was typed, online first, then by name (AdminHostsView.listed). */
fun adminHostsListed(hosts: List<Server.Host>, query: String): List<Server.Host> {
    val q = query.trim().lowercase()
    return hosts.filter { q.isEmpty() || q in it.name.lowercase() || q in it.ownerName.lowercase() }
        .sortedWith(compareBy({ !it.online }, { it.name.lowercase() }))
}

/** How many CPU readings the chart keeps: the last minute, one every two seconds (AdminHostDetailView.poll). */
const val CPU_SAMPLES = 30

/** The chart's readings with one more, the oldest dropped past a minute. */
fun cpuSamples(had: List<Double>, next: Double): List<Double> = (had + next).takeLast(CPU_SAMPLES)

/** How full a meter is, as Overview colours it: fine, worth a look over three quarters, and nearly out over nine tenths (ResourceRow.meter). */
enum class MeterLevel { FINE, HIGH, FULL }

fun meterLevel(share: Double): MeterLevel = if (share > 0.9) MeterLevel.FULL else if (share > 0.75) MeterLevel.HIGH else MeterLevel.FINE
