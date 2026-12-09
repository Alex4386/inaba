package me.alex4386.inaba.yoke.thread

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ProjectsTest {
    @Test
    fun aFolderIsJoinedWithTheHostsSeparator() {
        assertEquals("/home/me/code", joinPath("/home/me", "code"))
        assertEquals("/code", joinPath("/", "code"))
        assertEquals("C:\\Users\\me\\code", joinPath("C:\\Users\\me", "code"))
        assertEquals("C:\\code", joinPath("C:\\", "code"))
        assertEquals("code", folderName("/home/me/code/"))
        assertEquals("me", folderName("C:\\Users\\me"))
        assertEquals("/", folderName("/"))
    }

    @Test
    fun aTypedPathStartsAtHome() {
        assertEquals(true, fromHome("~"))
        assertEquals(true, fromHome("~/code"))
        assertEquals(false, fromHome("~me"))
        assertEquals("/home/me", underHome("~", "/home/me"))
        assertEquals("/home/me/code/x", underHome("~/code/x", "/home/me"))
    }

    @Test
    fun goingUpNeverDeepensTheWayBack() {
        // From the home folder, the first one listed: its parent comes after it.
        assertEquals(listOf("/home"), upFolder(emptyList(), "/home"))
        // The enclosing folder was the one before: back to it.
        assertEquals(listOf("/a"), upFolder(listOf("/a", "/a/b"), "/a"))
        // Reached by typing: the parent takes its place.
        assertEquals(listOf("/a", "/x"), upFolder(listOf("/a", "/x/y"), "/x"))
    }

    @Test
    fun aProjectsBrowserEntryGoesWhenItHasNothing() {
        assertNull(projectBrowserEntry("", emptyList()))
        assertEquals("work", projectBrowserEntry("work", emptyList())?.profile)
        assertEquals(listOf("--lang=ko", "x"), projectBrowserEntry("", nonEmptyLines(" --lang=ko \n\n\tx\r\n"))?.flagsList)
        assertEquals("--lang=ko\n--x", showFlags(listOf("lang=ko", "x")))
        assertEquals(listOf("a", "b"), toggled(listOf("a"), "b", false))
        assertEquals(listOf("a"), toggled(listOf("a", "b"), "b", true))
    }
}
