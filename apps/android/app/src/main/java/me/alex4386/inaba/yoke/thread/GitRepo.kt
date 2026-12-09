package me.alex4386.inaba.yoke.thread

import android.os.SystemClock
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
 * The open thread's folder as git sees it: its status and branches, and what can be done to it. Each action takes the
 * status it answers with, says how it went in `notice`, and reads the status again when it fails. Inaba Yoke's
 * GitRepo.swift; the open thread's header follows the statuses read and answered here (Conversation.gitRead).
 */
class GitRepo(inaba: Inaba, private val conversation: Conversation) : ViewModel() {
    private val git = inaba.git(conversation.hostId)
    private val threadId = conversation.threadId

    var status by mutableStateOf<Host.GitStatus?>(null)
        private set
    var error by mutableStateOf("")
        private set

    /** The folder's local branches, to switch between. */
    var branches by mutableStateOf(emptyList<String>())
        private set

    /** The action running, so its control spins and the rest wait. */
    var busy by mutableStateOf<Action?>(null)
        private set
    var notice by mutableStateOf<Notice?>(null)

    /** Counts statuses an action answered with, so a read started before one does not put the older status back. */
    private var taken = 0

    enum class Action { Fetch, Pull, Push, Commit, CommitPush, Checkout, PullRequest, Restore }

    /**
     * What just happened: said in yoke's words (text, with what it counts in args) or the host's (message), with
     * something to do about it when there is: the snapshot that undoes it, or the pull request's address to view. It is
     * news for `span` from when it was made (`at`, on the clock that runs since boot), longer with something to do; an
     * action that ends with no screen open to say it is not said, nor its Undo offered, whenever one next opens.
     */
    class Notice(val text: Int = 0, val args: List<Any> = emptyList(), val message: String = "", val undo: String = "", val url: String = "") {
        val at = SystemClock.elapsedRealtime()
        val span get() = if (undo.isEmpty() && url.isEmpty()) 4_000L else 15_000L
    }

    /** A turn is under way, which a pull would move the files under. */
    val running: Boolean
        get() = conversation.steady?.status.let { it == Host.ThreadStatus.THREAD_STATUS_RUNNING || it == Host.ThreadStatus.THREAD_STATUS_WAITING }

    /** A turn's files may be put back: the folder is the thread's own and no turn is running. */
    val restorable: Boolean get() = conversation.steady?.let { it.worktree && it.status == Host.ThreadStatus.THREAD_STATUS_IDLE } ?: false

    /** On a branch, not a commit checked out by itself: its name is among the branches. */
    val onBranch: Boolean get() = status?.let { it.branch in branches } ?: false

    suspend fun load() {
        val before = taken
        // Read again with nothing shown yet (Try Again): loading, not the last failure.
        if (status == null) error = ""
        try {
            val s = git.getStatus(Host.GetGitStatusRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
            if (taken == before) show(s)
            error = ""
        } catch (e: CancellationException) {
            // A read cut short, as the screen reads again when the thread moves on, is no failure: the next is on its way.
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
        branches = conversation.branches()
    }

    private fun show(s: Host.GitStatus) {
        status = s
        conversation.gitRead(s)
    }

    /** The status an action answered with, and the branches again when it moved to another. */
    private suspend fun take(s: Host.GitStatus) {
        val branchChanged = s.branch != status?.branch
        taken++
        show(s)
        if (branchChanged) branches = conversation.branches().ifEmpty { branches }
    }

    /**
     * Runs one action at a time; a failure is said, and the status read again for where things stand. On the model's
     * own scope, so leaving the screen does not lose the answer. `done` is called when it went well.
     */
    private fun run(action: Action, done: () -> Unit = {}, body: suspend () -> Unit) {
        if (busy != null) return
        busy = action
        viewModelScope.launch {
            try {
                body()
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

    fun fetch() = run(Action.Fetch) {
        val s = git.fetch(Host.GitFetchRequest.newBuilder().setThreadId(threadId).build()).getOrThrow().status
        take(s)
        notice = Notice(R.string.fetched, listOf(s.ahead, s.behind))
    }

    fun pull() = run(Action.Pull) {
        take(git.pull(Host.GitPullBranchRequest.newBuilder().setThreadId(threadId).build()).getOrThrow().status)
        notice = Notice(R.string.pulled)
    }

    fun push() = run(Action.Push) {
        take(git.push(Host.GitPushRequest.newBuilder().setThreadId(threadId).build()).getOrThrow().status)
        notice = Notice(R.string.pushed)
    }

    /** Every uncommitted change goes in, as the web UI commits. */
    fun commit(message: String, push: Boolean, done: () -> Unit) = run(if (push) Action.CommitPush else Action.Commit, done) {
        take(git.commit(Host.GitCommitRequest.newBuilder().setThreadId(threadId).setMessage(message).setPush(push).build()).getOrThrow().status)
        notice = Notice(if (push) R.string.committed_and_pushed else R.string.committed)
    }

    /** Switches to a branch, or with `create` makes it from the current commit and switches to it. */
    fun checkout(branch: String, create: Boolean = false) {
        if (branch == status?.branch && !create) return
        run(Action.Checkout) {
            take(git.checkout(Host.GitCheckoutRequest.newBuilder().setThreadId(threadId).setBranch(branch).setCreate(create).build()).getOrThrow())
        }
    }

    /** Opens a pull request for the current branch with gh on the host, which pushes the branch first when needed. */
    fun pullRequest(title: String, body: String, base: String, draft: Boolean, done: () -> Unit) = run(Action.PullRequest, done) {
        val r = git.createPullRequest(
            Host.GitPullRequestRequest.newBuilder().setThreadId(threadId).setTitle(title).setBody(body).setBase(base).setDraft(draft).build(),
        ).getOrThrow()
        take(r.status)
        notice = Notice(if (r.existing) R.string.pull_request_existing else R.string.pull_request_opened, url = r.url)
    }

    /** The uncommitted changes, or what lies between two snapshots, each file read from git's patch; and whether the host cut it short. */
    suspend fun diff(from: String, to: String, ignoreWhitespace: Boolean): Pair<List<DiffFile>, Boolean> {
        val r = git.getDiff(Host.GetGitDiffRequest.newBuilder().setThreadId(threadId).setFrom(from).setTo(to).setIgnoreWhitespace(ignoreWhitespace).build()).getOrThrow()
        // A large diff takes a while to read; not on the main thread.
        return withContext(Dispatchers.Default) { Diff.parse(r.diff) } to r.truncated
    }

    /** Puts the files back as they were at `commit`, offering the way back while it is fresh. */
    fun restore(commit: String, undoing: Boolean = false, done: () -> Unit = {}) = run(Action.Restore, done) {
        val r = git.restore(Host.GitRestoreRequest.newBuilder().setThreadId(threadId).setCommit(commit).build()).getOrThrow()
        take(r.status)
        notice = if (undoing) Notice(R.string.restore_undone) else Notice(R.string.files_restored, undo = r.undo)
    }
}
