package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.connectrpc.getOrThrow
import inaba.v1.Host
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R

/**
 * The open thread's folder as git sees it: its status, and what can be done to it. Each action takes the status it
 * answers with, says how it went in `notice`, and reads the status again when it fails. Inaba Yoke's GitRepo.swift;
 * the open thread's header follows the statuses read and answered here (Conversation.gitRead).
 */
class GitRepo(inaba: Inaba, private val conversation: Conversation) : ViewModel() {
    private val git = inaba.git(conversation.hostId)
    private val threadId = conversation.threadId

    var status by mutableStateOf<Host.GitStatus?>(null)
        private set
    var error by mutableStateOf("")
        private set

    /** The action running, so its control waits and the rest with it. */
    var busy by mutableStateOf<Action?>(null)
        private set
    var notice by mutableStateOf<Notice?>(null)

    /** Counts statuses an action answered with, so a read started before one does not put the older status back. */
    private var taken = 0

    enum class Action { Restore }

    /** What just happened: said in yoke's words (text) or the host's (message), with the snapshot that undoes it when there is one. */
    class Notice(val text: Int = 0, val message: String = "", val undo: String = "")

    /** A turn's files may be put back: the folder is the thread's own and no turn is running. */
    val restorable: Boolean get() = conversation.steady?.let { it.worktree && it.status == Host.ThreadStatus.THREAD_STATUS_IDLE } ?: false

    suspend fun load() {
        val before = taken
        // Read again with nothing shown yet (Try Again): loading, not the last failure.
        if (status == null) error = ""
        try {
            val s = git.getStatus(Host.GetGitStatusRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
            if (taken == before) take(s)
            error = ""
        } catch (e: CancellationException) {
            // A read cut short, as the screen reads again when the thread moves on, is no failure: the next is on its way.
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }

    private fun take(s: Host.GitStatus) {
        status = s
        conversation.gitRead(s)
    }

    /** The uncommitted changes, or what lies between two snapshots, each file read from git's patch; and whether the host cut it short. */
    suspend fun diff(from: String, to: String, ignoreWhitespace: Boolean): Pair<List<DiffFile>, Boolean> {
        val r = git.getDiff(Host.GetGitDiffRequest.newBuilder().setThreadId(threadId).setFrom(from).setTo(to).setIgnoreWhitespace(ignoreWhitespace).build()).getOrThrow()
        // A large diff takes a while to read; not on the main thread.
        return withContext(Dispatchers.Default) { Diff.parse(r.diff) } to r.truncated
    }

    /**
     * Puts the files back as they were at `commit`, offering the way back while it is fresh. On the model's own scope,
     * so leaving the screen does not lose the answer that holds the way back.
     */
    fun restore(commit: String, undoing: Boolean = false, done: () -> Unit = {}) {
        if (busy != null) return
        busy = Action.Restore
        viewModelScope.launch {
            try {
                val r = git.restore(Host.GitRestoreRequest.newBuilder().setThreadId(threadId).setCommit(commit).build()).getOrThrow()
                taken++
                take(r.status)
                notice = if (undoing) Notice(R.string.restore_undone) else Notice(R.string.files_restored, undo = r.undo)
                done()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notice = Notice(message = Problem.describe(e))
                load()
            } finally {
                busy = null
            }
        }
    }
}
