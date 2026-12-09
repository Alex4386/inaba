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
    val names = java.text.Collator.getInstance()
    val key = { p: Host.Project -> if (by == ProjectSort.RECENT) last[p.id] ?: p.createdAt.seconds else p.createdAt.seconds }
    return projects.sortedWith { a, b ->
        when {
            a.pinned != b.pinned -> if (a.pinned) -1 else 1
            by == ProjectSort.NAME -> names.compare(a.name, b.name)
            key(a) != key(b) -> key(b).compareTo(key(a))
            else -> names.compare(a.name, b.name)
        }
    }
}

/**
 * Every project of a host, put away or not, by name with the pinned first; with a filter, those whose name or folder
 * says it (ProjectsView.swift's projects).
 */
fun allProjects(projects: List<Host.Project>, filter: String): List<Host.Project> {
    val q = filter.trim()
    return sortProjects(projects, emptyList(), ProjectSort.NAME).filter { q.isEmpty() || it.name.contains(q, true) || it.cwd.contains(q, true) }
}

/**
 * One project's threads, archived ones too, pinned first then the latest; with a filter, those whose title says it
 * (ProjectThreadsView's threads).
 */
fun projectThreads(threads: List<Host.Thread>, projectId: String, filter: String): List<Host.Thread> {
    val q = filter.trim()
    return pinnedFirst(newest(threads.filter { it.projectId == projectId && (q.isEmpty() || it.title.contains(q, true)) }))
}

// Search on a host's list (ThreadsList.swift's found, foundProjects and SearchHitRow's snippet).

/** Threads whose title, agent or project says what was typed, the latest first; archived ones are left out. */
fun foundThreads(threads: List<Host.Thread>, query: String, agent: (String) -> String, project: (String) -> String?): List<Host.Thread> {
    val q = query.trim()
    if (q.isEmpty()) return emptyList()
    return newest(threads).filter { t -> !t.isArchived && listOf(t.title, agent(t.provider), project(t.projectId).orEmpty()).any { it.contains(q, true) } }
}

/** Projects, not put away, whose name or folder says what was typed. */
fun foundProjects(projects: List<Host.Project>, query: String): List<Host.Project> {
    val q = query.trim()
    if (q.isEmpty()) return emptyList()
    return projects.filter { !it.archived && (it.name.contains(q, true) || it.cwd.contains(q, true)) }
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
