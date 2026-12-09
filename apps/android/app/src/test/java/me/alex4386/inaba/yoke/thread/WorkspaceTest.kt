package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host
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
    fun aMachineIsNamedAsAPersonWould() {
        assertEquals("macOS · Apple silicon", platformName("darwin", "arm64"))
        assertEquals("Linux · x86-64", platformName("linux", "amd64"))
        assertEquals("", platformName("", ""))
        assertEquals(stableHue("abc"), ((('a'.code * 31 + 'b'.code) % 360) * 31 + 'c'.code) % 360)
    }
}
