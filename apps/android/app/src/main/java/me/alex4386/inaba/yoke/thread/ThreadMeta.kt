package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Server

/** What a thread is doing now, or how it was left (InabaKit's Workspace.swift). */
sealed interface ThreadState {
    data object Asks : ThreadState
    data class Working(val what: String) : ThreadState
    data class Waiting(val what: String, val more: Int) : ThreadState
    data class Background(val n: Int) : ThreadState
    data object Failed : ThreadState
    data object InTerminal : ThreadState
    data object Done : ThreadState
    data object NotStarted : ThreadState
}

/** In a turn, or with background agents or tasks it waits on still running after it. */
val Host.Thread.isWorking: Boolean
    get() = status == Host.ThreadStatus.THREAD_STATUS_RUNNING || backgroundAgents > 0 || waitingForCount > 0

/** The last turn ended in an error; a new turn clears it. */
val Host.Thread.hasFailed: Boolean get() = status == Host.ThreadStatus.THREAD_STATUS_IDLE && lastTurnFailed

// Labels are on when set to anything, as the web UI reads them.
val Host.Thread.isPinned: Boolean get() = labelsMap["pinned"].orEmpty().isNotEmpty()
val Host.Thread.isArchived: Boolean get() = labelsMap["archived"].orEmpty().isNotEmpty()

val Host.Thread.state: ThreadState
    get() = when {
        status == Host.ThreadStatus.THREAD_STATUS_WAITING -> ThreadState.Asks
        status == Host.ThreadStatus.THREAD_STATUS_RUNNING -> ThreadState.Working(activity)
        // What it waits on rather than done: the agent goes on once the task ends.
        waitingForCount > 0 -> ThreadState.Waiting(waitingForList[0], waitingForCount - 1)
        backgroundAgents > 0 -> ThreadState.Background(backgroundAgents)
        hasFailed -> ThreadState.Failed
        mode == Host.ThreadMode.THREAD_MODE_TERMINAL -> ThreadState.InTerminal
        activitySeq > 0 -> ThreadState.Done
        else -> ThreadState.NotStarted
    }

/** A thread's driver seat as presence says it (InabaKit's Seat.swift). */
data class Seat(
    val mine: Boolean, val taken: Boolean, val byAnotherUser: Boolean, val driver: String,
    /** Others are on the thread to take it, were it handed back. */
    val watched: Boolean = false,
) {
    /** A free seat or one's own is anyone's, another user's only for those the server says take seats. */
    fun mayTake(takesSeats: Boolean) = !byAnotherUser || takesSeats

    companion object {
        fun of(r: Server.HeartbeatResponse, client: String, thread: String, me: String?): Seat {
            val people = r.presentList.filter { it.userId != me }
            // Another user's, unless the driver is one of this account's own clients, as heldByOther in the web's presence.tsx.
            val other = r.driver.isNotEmpty() && r.driver != client &&
                (r.driver !in r.clientsList || people.any { it.threadId == thread && r.driver in it.clientsList })
            return Seat(mine = r.driver == client, taken = r.driver.isNotEmpty(), byAnotherUser = other, driver = r.driver, watched = r.clientsCount > 0)
        }
    }
}

/** An argument as a POSIX shell takes it, for a command to copy and paste (ThreadSettingsView.quoted in Inaba Yoke). */
fun shellQuoted(arg: String): String =
    if (arg.isEmpty() || arg.any { !(it.isLetterOrDigit() || it in "-_./=:@%+,") }) "'" + arg.replace("'", "'\\''") + "'" else arg

// A host's list, as yoke's on iOS draws it. These are InabaKit's Workspace.swift (lastActive, newest, pinnedFirst,
// sortProjects) and ThreadsList.swift's tree in Kotlin: a change to one is a change to the other.

/** When the conversation last moved, or when the thread was made, in seconds. */
val Host.Thread.lastActive: Long get() = if (hasUpdatedAt()) updatedAt.seconds else createdAt.seconds

/** Threads last active first, by id where that was the same moment. */
fun newest(threads: List<Host.Thread>): List<Host.Thread> =
    threads.sortedWith(compareByDescending<Host.Thread> { it.lastActive }.thenByDescending { it.id })

/** Pinned threads first, each part keeping its order. */
fun pinnedFirst(threads: List<Host.Thread>): List<Host.Thread> = threads.filter { it.isPinned } + threads.filterNot { it.isPinned }

enum class ProjectSort { RECENT, NAME, CREATED }

/**
 * Projects pinned first, then by the order chosen: recent puts the one whose threads were last active first, a project
 * with none by when it was added.
 */
fun sortProjects(projects: List<Host.Project>, threads: List<Host.Thread>, by: ProjectSort): List<Host.Project> {
    val last = if (by == ProjectSort.RECENT) threads.groupBy { it.projectId }.mapValues { (_, l) -> l.maxOf { it.lastActive } } else emptyMap()
    val key = { p: Host.Project -> if (by == ProjectSort.RECENT) last[p.id] ?: p.createdAt.seconds else p.createdAt.seconds }
    return projects.sortedWith { a, b ->
        when {
            a.pinned != b.pinned -> if (a.pinned) -1 else 1
            by == ProjectSort.NAME -> compareNames(a.name, b.name)
            key(a) != key(b) -> key(b).compareTo(key(a))
            else -> compareNames(a.name, b.name)
        }
    }
}

private val RUNS = Regex("""\d+|\D+""")

/**
 * Names in the order a file manager lists them: by the locale's alphabet, a number in a name by what it counts, so
 * "Project 2" comes before "Project 10". Swift's localizedStandardCompare, which the iPhone sorts projects by;
 * android.icu's numeric collation does the same, but only on a device, and this is tested off one.
 */
fun compareNames(a: String, b: String): Int {
    // The letters first, their case and accents only between names otherwise the same.
    val letters = java.text.Collator.getInstance().apply { strength = java.text.Collator.PRIMARY }
    val (x, y) = RUNS.findAll(a).map { it.value }.toList() to RUNS.findAll(b).map { it.value }.toList()
    for (i in 0 until minOf(x.size, y.size)) {
        val (p, q) = x[i] to y[i]
        val c = if (p[0].isDigit() && q[0].isDigit()) p.toBigInteger().compareTo(q.toBigInteger()) else letters.compare(p, q)
        if (c != 0) return c
    }
    return if (x.size != y.size) x.size.compareTo(y.size) else java.text.Collator.getInstance().compare(a, b)
}

private val MARKS = Regex("""\p{Mn}+""")

/** A text as a search reads it: without case, accents or width, so "cafe" is "Café" and "ｃａｆｅ". */
private fun folded(s: String): String =
    // Taken apart to drop the accents, then put together again, so a Hangul syllable is not found by its first letters.
    java.text.Normalizer.normalize(java.text.Normalizer.normalize(s, java.text.Normalizer.Form.NFKD).replace(MARKS, ""), java.text.Normalizer.Form.NFKC).lowercase()

/**
 * Whether a text says what was typed, as every search and filter of the lists asks: ignoring case, accents and width.
 * Swift's localizedStandardContains, which the iPhone's lists use.
 */
fun String.says(query: String): Boolean = folded(query) in folded(this)

/**
 * Every project of a host, put away or not, by name with the pinned first; with a filter, those whose name or folder
 * says it (ProjectsView.swift's projects).
 */
fun allProjects(projects: List<Host.Project>, filter: String): List<Host.Project> {
    val q = filter.trim()
    return sortProjects(projects, emptyList(), ProjectSort.NAME).filter { q.isEmpty() || it.name.says(q) || it.cwd.says(q) }
}

/**
 * One project's threads, archived ones too, pinned first then the latest; with a filter, those whose title says it
 * (ProjectThreadsView's threads).
 */
fun projectThreads(threads: List<Host.Thread>, projectId: String, filter: String): List<Host.Thread> {
    val q = filter.trim()
    return pinnedFirst(newest(threads.filter { it.projectId == projectId && (q.isEmpty() || it.title.says(q)) }))
}

// Search: Recent's, over every host or one (RecentList.swift's), and SearchHitRow's snippet.

/**
 * Threads whose title, agent or project says what was typed, or their host's name where given (Search over every host),
 * the latest first; archived ones are left out.
 */
fun foundThreads(threads: List<Host.Thread>, query: String, agent: (String) -> String, host: String = "", project: (String) -> String?): List<Host.Thread> {
    val q = query.trim()
    if (q.isEmpty()) return emptyList()
    return newest(threads).filter { t -> !t.isArchived && listOf(t.title, agent(t.provider), project(t.projectId).orEmpty(), host).any { it.says(q) } }
}

/** Projects, not put away, whose name says what was typed: each is offered to start a thread in, so its folder is not searched. */
fun foundProjects(projects: List<Host.Project>, query: String): List<Host.Project> {
    val q = query.trim()
    if (q.isEmpty()) return emptyList()
    return projects.filter { !it.archived && it.name.says(q) }
}

/**
 * Where a search hit's match is in its snippet, to draw it in bold. The server counts in UTF-16 code units, as a
 * String's indices are; null when it says no match, or one outside the snippet.
 */
fun matchRange(snippet: String, start: Int, end: Int): IntRange? = if (start in 0 until end && end <= snippet.length) start until end else null

/** A host's list: each project that is not put away with its threads, then the threads in no project it has. */
data class Workspace(val projects: List<Pair<Host.Project, List<Host.Thread>>>, val other: List<Host.Thread>) {
    companion object {
        fun of(projects: List<Host.Project>, threads: List<Host.Thread>, by: ProjectSort): Workspace {
            val shown = newest(threads).filterNot { it.isArchived }
            val known = projects.map { it.id }.toSet()
            return Workspace(
                sortProjects(projects.filterNot { it.archived }, threads, by).map { p -> p to pinnedFirst(shown.filter { it.projectId == p.id }) },
                shown.filter { it.projectId !in known },
            )
        }
    }
}

/** A thread of one of the account's hosts, in a list of every host's (HostThread in InabaKit's Workspace.swift). */
data class HostThread(val host: Server.Host, val thread: Host.Thread) {
    val id: String get() = host.id + "/" + thread.id
}

/**
 * Every host's threads in one list, as Recent draws them on the watch, the iPhone and here: those asking for an answer,
 * then those working, then the rest, each last active first, by host and thread where that was the same moment. Archived
 * ones are left out, and of the rest only the latest few, with how many more there are. InabaKit's RecentThreads in
 * Workspace.swift in Kotlin: a change to one is a change to the other.
 */
data class RecentThreads(val asks: List<HostThread>, val working: List<HostThread>, val earlier: List<HostThread>, val more: Int) {
    companion object {
        fun of(threads: List<HostThread>, limit: Int): RecentThreads {
            val list = threads.sortedWith(compareByDescending<HostThread> { it.thread.lastActive }.thenBy { it.id }).filterNot { it.thread.isArchived }
            val asking = { t: HostThread -> t.thread.status == Host.ThreadStatus.THREAD_STATUS_WAITING }
            val rest = list.filter { !asking(it) && !it.thread.isWorking }
            val earlier = rest.take(limit.coerceAtLeast(0))
            return RecentThreads(list.filter(asking), list.filter { !asking(it) && it.thread.isWorking }, earlier, rest.size - earlier.size)
        }
    }
}

/** What a person calls the machine, not what Go does: "macOS · Apple silicon", not "darwin · arm64" (HostsList.swift's platform). */
fun platformName(os: String, arch: String): String {
    val name = mapOf("darwin" to "macOS", "linux" to "Linux", "windows" to "Windows", "freebsd" to "FreeBSD")[os] ?: os
    val chip = when {
        os == "darwin" && arch == "arm64" -> "Apple silicon"
        os == "darwin" && arch == "amd64" -> "Intel"
        arch == "amd64" -> "x86-64"
        arch == "arm64" -> "ARM64"
        else -> arch
    }
    return listOf(name, chip).filter { it.isNotEmpty() }.joinToString(" · ")
}

/** The hue, of 360, made from an id: the same on every launch and as the web UI and iOS pick it (Color.stable). */
fun stableHue(id: String): Int = id.codePoints().toArray().fold(0) { h, c -> (h * 31 + c) % 360 }
