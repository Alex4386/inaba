package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import com.connectrpc.getOrThrow
import com.google.protobuf.ByteString
import inaba.v1.Files
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import java.io.File

/**
 * The open thread's folder, or a project's own where there is no thread yet, browsed: the folders and files gone into, the files opened lately, what is searched for,
 * and the host's file calls. Kept with the thread's screen, so a rotation and closing the panel lose none of it. Inaba
 * Yoke's FilesView.swift (its navigation stack, FileRecents) and FileSearch.swift's FileSearch.
 */
class ThreadFiles(private val inaba: Inaba, private val hostId: String, private val threadId: String = "", private val projectId: String = "") : ViewModel() {
    private val client get() = inaba.files(hostId)

    /** A folder or a file on screen, by its path from the thread's folder; a file may open at a line a search found. */
    data class Page(val path: String, val file: Boolean, val line: Int? = null)

    /** Where the person went, the thread's folder first; the last is on screen. */
    val stack = mutableStateListOf(Page("", file = false))

    /** Each folder as last read, shown at once on coming back to it while it is read again. */
    val folders = mutableStateMapOf<String, List<Files.ListFolderResponse.Entry>>()

    /** The files opened lately, the latest first, for the top folder. */
    var recents by mutableStateOf(emptyList<String>())
        private set

    enum class Scope { All, Names, Contents }

    var searching by mutableStateOf(false)
    var query by mutableStateOf("")
    var scope by mutableStateOf(Scope.All)
    var caseSensitive by mutableStateOf(false)
    var wholeWord by mutableStateOf(false)
    var regex by mutableStateOf(false)

    /**
     * What a search found, each half as its call answers: names come at once, lines can take seconds. Kept, so coming
     * back from a file it led to finds it still there.
     */
    data class Found(
        val key: List<Any>,
        val names: List<String>? = null,
        val matches: List<Files.GrepFilesResponse.Match>? = null,
        val truncated: Boolean = false,
        val error: String = "",
        val done: Boolean = false,
    )

    var found by mutableStateOf<Found?>(null)
        private set

    /** Searches for what is typed, unless that is what was last found (FileSearchResults.run). */
    suspend fun search() {
        val key = listOf(query, scope, caseSensitive, wholeWord, regex)
        if (found?.let { it.key == key && it.done } == true) return
        found = Found(key)
        // Typed letters wait for the next before asking.
        delay(250)
        val (asked, within) = query to scope
        suspend fun half(block: suspend () -> Unit) {
            try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                found = found?.copy(error = Problem.describe(e))
            }
        }
        coroutineScope {
            if (within != Scope.Contents) launch { half { names(asked).let { found = found?.copy(names = if (within == Scope.All) it.take(5) else it) } } }
            if (within != Scope.Names) launch { half { grep(asked).let { found = found?.copy(matches = it.matchesList, truncated = it.truncated) } } }
        }
        found = found?.copy(done = true)
    }

    /** Long lines wrap in the viewer rather than scroll sideways; one's own taste, for as long as the thread is open. */
    var wrap by mutableStateOf(false)

    /**
     * A file on screen as far as editing it goes: its text as last read or saved and the version that is at, what the
     * editor holds while editing, and whether a save was refused as the file changed meanwhile. Kept here, not with the
     * screen: Android makes the screen again on a rotation, and what was typed must not go with it.
     */
    class Edit {
        var text by mutableStateOf<String?>(null)
        var version by mutableStateOf("")
        var draft by mutableStateOf<String?>(null)
        var stale by mutableStateOf(false)
    }

    private val edits = HashMap<Page, Edit>()

    /** The page's edit, for as long as the page is gone into. */
    fun edit(page: Page): Edit = edits.getOrPut(page) { Edit() }

    fun open(path: String, line: Int? = null) {
        stack.add(Page(path, file = true, line = line))
    }

    fun openFolder(path: String) {
        stack.add(Page(path, file = false))
    }

    /** Back a step; false at the thread's folder, where there is none to take. */
    fun back(): Boolean {
        if (stack.size <= 1) return false
        edits.remove(stack.removeAt(stack.size - 1))
        return true
    }

    suspend fun list(path: String) {
        folders[path] = client.listFolder(Files.ListFolderRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setPath(path).build()).getOrThrow().entriesList
    }

    suspend fun read(path: String): Files.ReadFileResponse =
        client.readFile(Files.ReadFileRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setPath(path).build()).getOrThrow().also {
            // The recents are the thread's folder's, as the host says a file is in it.
            if (!it.outside) recents = FileText.opened(recents, path)
        }

    /** Saves the text over the version it was read at, and answers with the version it now is; refused (ABORTED) when the file changed meanwhile. */
    suspend fun write(path: String, text: String, baseVersion: String): String =
        client.writeFile(Files.WriteFileRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setPath(path).setData(ByteString.copyFromUtf8(text)).setBaseVersion(baseVersion).build()).getOrThrow().version

    suspend fun create(path: String, folder: Boolean) {
        client.createFile(Files.CreateFileRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setPath(path).setFolder(folder).build()).getOrThrow()
    }

    /** Renames a file or folder, never over another. */
    suspend fun rename(path: String, newPath: String) {
        client.renameFile(Files.RenameFileRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setPath(path).setNewPath(newPath).build()).getOrThrow()
        recents = FileText.forgotten(recents, path)
    }

    suspend fun delete(path: String) {
        client.deleteFile(Files.DeleteFileRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setPath(path).build()).getOrThrow()
        recents = FileText.forgotten(recents, path)
    }

    private suspend fun names(query: String): List<String> =
        client.searchFiles(Files.SearchFilesRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setQuery(query).build()).getOrThrow().pathsList

    private suspend fun grep(query: String): Files.GrepFilesResponse = client.grepFiles(
        Files.GrepFilesRequest.newBuilder().setThreadId(threadId).setProjectId(projectId).setQuery(query).setCaseSensitive(caseSensitive).setWholeWord(wholeWord).setRegex(regex).build(),
    ).getOrThrow()

    /** The whole file, however large, written to a file here. */
    suspend fun download(path: String, to: File) = inaba.download(hostId, if (threadId.isEmpty()) "projects/$projectId" else "threads/$threadId", path, to)
}
