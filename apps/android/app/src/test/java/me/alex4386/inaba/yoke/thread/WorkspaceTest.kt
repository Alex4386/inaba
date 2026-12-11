package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host
import inaba.v1.Server
import org.junit.Assert.assertEquals
import org.junit.Test

class WorkspaceTest {
    private fun at(s: Long) = Timestamp.newBuilder().setSeconds(s).build()
    private fun project(id: String, created: Long, pinned: Boolean = false, archived: Boolean = false) =
        Host.Project.newBuilder().setId(id).setName(id).setCreatedAt(at(created)).setPinned(pinned).setArchived(archived).build()
    private fun thread(id: String, project: String, updated: Long, vararg labels: String) =
        Host.Thread.newBuilder().setId(id).setProjectId(project).setUpdatedAt(at(updated)).putAllLabels(labels.associateWith { "1" }).build()

    private val projects = listOf(project("b", 1), project("a", 2), project("pin", 0, pinned = true), project("gone", 9, archived = true))
    private val threads = listOf(
        thread("t1", "b", 50), thread("t2", "b", 60, "pinned"), thread("t3", "b", 70), thread("t4", "b", 80, "archived"),
        thread("t5", "gone", 90), thread("t6", "nowhere", 10), thread("t7", "", 20),
    )

    @Test
    fun projectsArePinnedFirstThenInTheOrderChosen() {
        fun ids(by: ProjectSort) = sortProjects(projects.filterNot { it.archived }, threads, by).map { it.id }
        // b's threads moved last; a has none, so it goes by when it was added.
        assertEquals(listOf("pin", "b", "a"), ids(ProjectSort.RECENT))
        assertEquals(listOf("pin", "a", "b"), ids(ProjectSort.NAME))
        assertEquals(listOf("pin", "a", "b"), ids(ProjectSort.CREATED))
    }

    @Test
    fun aHostsListIsItsProjectsThenTheThreadsInNone() {
        val w = Workspace.of(projects, threads, ProjectSort.RECENT)
        // Archived projects and threads are left out; a project's pinned thread comes first, then the latest.
        assertEquals(listOf("pin", "b", "a"), w.projects.map { it.first.id })
        assertEquals(listOf("t2", "t3", "t1"), w.projects[1].second.map { it.id })
        // A thread of an archived project is not listed under Other, as its project is known; one of no project is.
        assertEquals(listOf("t7", "t6"), w.other.map { it.id })
    }

    @Test
    fun allProjectsAreByNameWithThePutAwayAndFiltered() {
        assertEquals(listOf("pin", "a", "b", "gone"), allProjects(projects, " ").map { it.id })
        assertEquals(listOf("gone"), allProjects(projects, "GO").map { it.id })
        val folder = projects + Host.Project.newBuilder().setId("z").setName("z").setCwd("/srv/Gopher").build()
        assertEquals(listOf("gone", "z"), allProjects(folder, "go").map { it.id })
    }

    @Test
    fun aProjectsThreadsAreAllOfThemPinnedFirstThenTheLatest() {
        assertEquals(listOf("t2", "t4", "t3", "t1"), projectThreads(threads, "b", "").map { it.id })
        val titled = threads + thread("t8", "b", 5).toBuilder().setTitle("Fix the Build").build()
        assertEquals(listOf("t8"), projectThreads(titled, "b", "build ").map { it.id })
    }

    @Test
    fun recentIsAsksThenWorkingThenTheLatestOfTheRest() {
        // The same case as InabaKit's testRecentPutsAsksThenWorkingThenTheLatestOfTheRest.
        val (a, b) = listOf("a", "b").map { Server.Host.newBuilder().setId(it).build() }
        val asks = thread("asks", "", 1).toBuilder().setStatus(Host.ThreadStatus.THREAD_STATUS_WAITING).build()
        val working = thread("working", "", 2).toBuilder().setStatus(Host.ThreadStatus.THREAD_STATUS_RUNNING).build()
        val waits = thread("waits", "", 3).toBuilder().addWaitingFor("Watch the build").build()
        val all = listOf(
            HostThread(a, asks), HostThread(b, working), HostThread(a, waits), HostThread(a, thread("archived", "", 9, "archived")),
            HostThread(a, thread("old", "", 4)), HostThread(b, thread("same", "", 5)), HostThread(a, thread("same", "", 5)),
        )
        val r = RecentThreads.of(all, 1)
        assertEquals(listOf("a/asks"), r.asks.map { it.id })
        assertEquals(listOf("a/waits", "b/working"), r.working.map { it.id })
        // The same moment on two hosts: by host, as the watch has always ordered them.
        assertEquals(listOf("a/same"), r.earlier.map { it.id })
        assertEquals(2, r.more)
        assertEquals(listOf("a/same", "b/same", "a/old"), RecentThreads.of(all, 10).earlier.map { it.id })
    }

    @Test
    fun aMachineIsNamedAsAPersonWould() {
        assertEquals("macOS · Apple silicon", platformName("darwin", "arm64"))
        assertEquals("Linux · x86-64", platformName("linux", "amd64"))
        assertEquals("", platformName("", ""))
        assertEquals(stableHue("abc"), ((('a'.code * 31 + 'b'.code) % 360) * 31 + 'c'.code) % 360)
    }

    @Test
    fun searchFindsThreadsByTitleAgentOrProjectAndProjectsByNameOrFolder() {
        val named = threads.map { if (it.id == "t1") it.toBuilder().setTitle("Fix the Parser").setProvider("claude").build() else it.toBuilder().setProvider("codex").build() }
        fun ids(q: String) = foundThreads(named, q, { if (it == "claude") "Claude Code" else it }) { id -> projects.find { it.id == id }?.name }.map { it.id }
        assertEquals(listOf("t1"), ids(" parser "))
        assertEquals(listOf("t1"), ids("claude code"))
        // A project the host does not have gives its threads no name to be found by.
        assertEquals(emptyList<String>(), ids("nowhere"))
        // By the project's name, the latest first; the archived thread is left out.
        assertEquals(listOf("t5"), ids("gone"))
        assertEquals(emptyList<String>(), ids("  "))
        // By the host's name, where Search over every host gives it: every thread that is not archived.
        val onHost = foundThreads(named, "studio", { it }, host = "Mac Studio") { null }
        assertEquals(named.filterNot { it.isArchived }.size, onHost.size)

        val folders = projects.map { it.toBuilder().setCwd("/home/me/src/${it.id}-repo").build() }
        assertEquals(listOf("pin"), foundProjects(folders, "PIN").map { it.id })
        // By its name alone: its folder would find nearly every project.
        assertEquals(emptyList<String>(), foundProjects(folders, "src/a-").map { it.id })
        // An archived project is not offered to start a thread in.
        assertEquals(emptyList<String>(), foundProjects(folders, "gone").map { it.id })
    }

    @Test
    fun aSearchIgnoresCaseAccentsAndWidth() {
        assert("Café Résumé".says("cafe res"))
        assert("ｃａｆｅ".says("CAFE"))
        assert("cafe".says("Café"))
        assert(!"cafe".says("coffee"))
        // A syllable is not found by its first letters, though the accents are dropped by taking the text apart.
        assert("한글".says("한"))
        assert(!"한글".says("하"))
    }

    @Test
    fun namesAreOrderedWithTheirNumbersCounted() {
        assertEquals(listOf("Project 2", "Project 10", "project 11", "Zeta"), listOf("Zeta", "project 11", "Project 10", "Project 2").sortedWith(::compareNames))
        assertEquals(listOf("a", "a1", "b"), listOf("b", "a1", "a").sortedWith(::compareNames))
    }

    @Test
    fun aHitsMatchIsCountedInUtf16() {
        // The emoji before the match is two code units, as the server counts it.
        val snippet = "\uD83D\uDE00 fix the parser"
        assertEquals("parser", snippet.substring(matchRange(snippet, 11, 17)!!))
        assertEquals(null, matchRange(snippet, 5, 5))
        assertEquals(null, matchRange(snippet, 11, 99))
    }

    @Test
    fun aCommandsArgumentsAreQuotedAsAShellTakesThem() {
        assertEquals("claude --resume 3f2a-9", listOf("claude", "--resume", "3f2a-9").joinToString(" ", transform = ::shellQuoted))
        assertEquals("'my folder'", shellQuoted("my folder"))
        assertEquals("'it'\\''s'", shellQuoted("it's"))
        assertEquals("''", shellQuoted(""))
    }

    @Test
    fun aSeatIsWatchedWhileOthersHaveTheThreadOpen() {
        val alone = Server.HeartbeatResponse.newBuilder().setDriver("me").build()
        assertEquals(false, Seat.of(alone, "me", "t", "u").watched)
        val watched = alone.toBuilder().addClients("other").build()
        assertEquals(Seat(mine = true, taken = true, byAnotherUser = false, driver = "me", watched = true), Seat.of(watched, "me", "t", "u"))
    }
}
