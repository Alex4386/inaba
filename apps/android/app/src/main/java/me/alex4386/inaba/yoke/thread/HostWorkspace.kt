package me.alex4386.inaba.yoke.thread

import android.widget.Toast
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.connectrpc.getOrThrow
import com.google.protobuf.Timestamp
import inaba.v1.Host
import inaba.v1.Server
import java.util.Calendar
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.isActive
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.LiveUpdates

// What the account keeps about a host's threads, as InabaKit's Workspace.swift has it (isUnread, SnoozePreset, Muted,
// Snoozes): a change to one is a change to the other.

/**
 * Unread when the conversation moved past the mark; a thread never opened is unread once it has any. Without the marks
 * (null, not read yet) nothing is unread, rather than everything.
 */
fun Host.Thread.isUnread(marks: Map<String, Long>?): Boolean = marks != null && activitySeq > (marks[id] ?: 0)

/** How long a snooze lasts, as the web UI offers it. */
enum class SnoozePreset {
    HOUR, TOMORROW, WEEK, FOREVER;

    /** When it wakes, in milliseconds, from now in local time; null for never. */
    fun until(now: Calendar = Calendar.getInstance()): Long? {
        val then = now.clone() as Calendar
        when (this) {
            HOUR -> then.add(Calendar.HOUR_OF_DAY, 1)
            // The next calendar day at 09:00 on the wall clock, across DST too.
            TOMORROW -> {
                then.add(Calendar.DAY_OF_YEAR, 1)
                then.set(Calendar.HOUR_OF_DAY, 9)
                then.set(Calendar.MINUTE, 0)
                then.set(Calendar.SECOND, 0)
                then.set(Calendar.MILLISECOND, 0)
            }
            WEEK -> then.add(Calendar.DAY_OF_YEAR, 7)
            FOREVER -> return null
        }
        return then.timeInMillis
    }
}

/** A snooze in force: when it wakes, in milliseconds; null for never. */
data class Muted(val until: Long?)

/** The account's snoozes on a host: a snoozed thread or project stays quiet about finished turns. */
class Snoozes(private val list: List<Server.Snooze> = emptyList()) {
    fun find(kind: Server.SnoozeKind, id: String, now: Long = System.currentTimeMillis()): Muted? {
        val wakes = { s: Server.Snooze -> s.until.seconds * 1000 + s.until.nanos / 1_000_000 }
        val s = list.firstOrNull { it.kind == kind && it.targetId == id && !(it.hasUntil() && wakes(it) <= now) } ?: return null
        return Muted(if (s.hasUntil()) wakes(s) else null)
    }

    fun thread(id: String) = find(Server.SnoozeKind.SNOOZE_KIND_THREAD, id)
    fun project(id: String) = find(Server.SnoozeKind.SNOOZE_KIND_PROJECT, id)
}

/**
 * Whether git would take a branch name, so a typo shows before the thread starts: validBranchName in InabaKit's
 * Workspace.swift and the web UI's NewThread.tsx. The host has the final say: it asks git, and answers with git's reason.
 * shortcut: a simplified `git check-ref-format --branch` written a third time; move it to libinaba's yoke subset when the Swift one moves.
 */
fun validBranchName(name: String): Boolean = name != "" && name != "@" && !BRANCH_CHARS.containsMatchIn(name) && !BRANCH_SHAPES.containsMatchIn(name)

private val BRANCH_CHARS = Regex("""[\s\p{Z}~^:?*\[\\\x00-\x1f\x7f]""")
private val BRANCH_SHAPES = Regex("""\.\.|@\{|//|/\.|^[-./]|[./]$|\.lock$|\.lock/""")

/** Whether the account may do this on the host, as the server granted it (Host.may in InabaKit's Amount.swift). */
fun Server.Host.may(p: Server.Permission): Boolean = p in grantsList

/**
 * One host's projects and threads, with what the account keeps about them (read marks, snoozes) and who else is there:
 * Inaba Yoke's HostWorkspace.swift, for the host's list. Changes show at once; the next read puts back what the host has.
 */
class HostWorkspace(private val app: YokeApp, private val inaba: Inaba, val hostId: String, private val clientId: String) : ViewModel() {
    /** Made for each call, as the proxy's address it carries may change when the proxy listens again (Inaba.resetDirect). */
    private val api get() = inaba.threads(hostId)

    /** The host's own terminals, for its list and a terminal's screen. */
    val terminals = HostTerminals(inaba, hostId, viewModelScope) { threads }.also { addCloseable(it.sessions) }

    /** The host as the server lists it, for its name and what the account may do on it; null until read. */
    var host by mutableStateOf<Server.Host?>(null)
        private set
    var threads by mutableStateOf<List<Host.Thread>?>(null)
        private set
    var projects by mutableStateOf<List<Host.Project>?>(null)
        private set
    var providers by mutableStateOf<List<Host.Provider>>(emptyList())
        private set

    /** Whether the agents were read: none before that is not yet "none configured". */
    var providersRead by mutableStateOf(false)
        private set

    /** Seen up to which event, by thread; null until read. */
    var marks by mutableStateOf<Map<String, Long>?>(null)
        private set
    var snoozes by mutableStateOf(Snoozes())
        private set

    /** Others on this host, from the list's heartbeat. */
    var people by mutableStateOf<List<Server.Presence>>(emptyList())
        private set

    /** Why the last read failed; null when it did not. */
    var error by mutableStateOf<String?>(null)
        private set

    /** Why an action failed, said once in a dialog. */
    var problem by mutableStateOf<String?>(null)

    // What the list's dialogs are about.
    var renaming by mutableStateOf<Host.Thread?>(null)
    var ending by mutableStateOf<Host.Thread?>(null)
    var removing by mutableStateOf<Host.Project?>(null)
    var forking by mutableStateOf(false)
        private set

    /** Projects opened or folded by hand, by id: kept here so that they stay so while a thread or another screen of the host is open. */
    val toggled = mutableStateMapOf<String, Boolean>()

    /** What the host's automatic update check found, while it is to be told. */
    var update by mutableStateOf<Host.UpdateCheck?>(null)

    /** Counts reads and changes, so a read that started before one and lands after it does not put back the list from before. */
    private var reads = 0

    /**
     * Reads in a row that failed. The first is read again before it is said: a call cut short while the network comes up
     * with the app, or by the direct connections' reset, is not the host being out of reach (HostWorkspace.swift).
     */
    private var failures = 0

    /** Changes on their way to the host: a read that lands meanwhile has the lists from before them, and is not taken. */
    private var acting = 0
    private var me: Server.User? = null

    /** Threads marked unread here: the server's marks only move forward, so reading them again must not undo these. */
    private val keptUnread = mutableSetOf<String>()

    fun project(id: String) = projects?.find { it.id == id }

    /** A thread can be started: there is a project, not archived, to start it in. */
    val canStart: Boolean get() = projects?.any { !it.archived } == true

    /** Whether the account may do this on the host; not until the host is read. */
    fun may(p: Server.Permission) = host?.may(p) == true
    fun agentName(provider: String) = providers.find { it.id == provider }?.displayName?.ifEmpty { null } ?: provider

    // Reading

    /** The threads and projects, unless a later read or a change began meanwhile: that one has what is newer. */
    suspend fun refresh() {
        val read = ++reads
        try {
            coroutineScope {
                val t = async { api.listThreads(Host.ListThreadsRequest.getDefaultInstance()).getOrThrow().threadsList }
                val p = async { inaba.projects(hostId).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList }
                val (listed, folders) = t.await() to p.await()
                if (read != reads || acting > 0) return@coroutineScope
                threads = listed
                projects = folders
                error = null
                val failed = failures > 0
                failures = 0
                // Each Live Update of the host moved to what its thread does now, and ended once its turn has (LiveActivities.update).
                LiveUpdates.sync(app, hostId, listed)
                // Read again after failing: the server may have restarted meanwhile, forgetting the threads it followed.
                if (failed) LiveUpdates.resume(app)
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (read == reads) {
                if (++failures > 1) {
                    error = Problem.describe(e)
                } else {
                    delay(1000)
                    if (read == reads) return refresh()
                }
            }
        }
        // Whether it is the host that dropped: asked while a read fails, and until it is back.
        if (failures > 0 || host?.online == false) refreshHost()
    }

    /** Changes made to the host from its settings, counted. */
    private var hostEdits = 0

    /** Whether the host was found among every host and not the account's own: an administrator looking at someone else's. */
    private var others = false

    /** The host as the server lists it now; why not, when it could not be asked. */
    suspend fun refreshHost(): String? {
        val edit = hostEdits
        try {
            val own = inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList.find { it.id == hostId }
            // Not among the account's own: someone else's, which an administrator opened from Settings (Go to Workspace).
            // It is among every host, which the server lists for administrators alone; anyone else is refused, and
            // has no host here, as before.
            val found = own ?: if (host == null || others) {
                runCatching { inaba.hosts.listHosts(Server.ListHostsRequest.newBuilder().setAll(true).build()).getOrThrow() }.getOrNull()?.hostsList?.find { it.id == hostId }
            } else {
                null
            }
            others = own == null && found != null
            // An answer older than a change made in its settings would put the change back.
            if (edit == hostEdits) found?.let { host = it }
            return null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            return Problem.describe(e)
        }
    }

    /** The host as its settings just changed it. The answer is the host as anyone sees it; the account's own place on it stays (HostAboutView.update). */
    fun hostChanged(updated: Server.Host) {
        hostEdits++
        host = host?.toBuilder()?.setName(updated.name)?.setIcon(updated.icon)?.setImage(updated.image)?.setOwnerTakesSeats(updated.ownerTakesSeats)?.build()
    }

    /** Messages that say what was typed; null when the host could not be asked, so what was found before stays. */
    suspend fun search(query: String): List<Host.SearchHit>? =
        runCatching { api.searchThreads(Host.SearchThreadsRequest.newBuilder().setQuery(query).build()).getOrThrow().hitsList }.getOrNull()

    /** The account's marks and snoozes, the host and its agents: read each time the list comes back. */
    suspend fun refreshAccount(): Unit = coroutineScope {
        launch {
            val seen = runCatching { inaba.presence.listThreadSeen(Server.ListThreadSeenRequest.newBuilder().setHostId(hostId).build()).getOrThrow() }.getOrNull() ?: return@launch
            val m = marks.orEmpty().toMutableMap()
            // A mark made here while the list was on its way is kept when newer.
            for (s in seen.threadsList) if (s.threadId !in keptUnread && s.seq > (m[s.threadId] ?: 0)) m[s.threadId] = s.seq
            marks = m
        }
        launch {
            runCatching { inaba.notifications.listSnoozes(Server.ListSnoozesRequest.newBuilder().setHostId(hostId).build()).getOrThrow() }
                .onSuccess { snoozes = Snoozes(it.snoozesList) }
        }
        // The agents' names are for show: a host that lists none still lists its threads.
        launch {
            runCatching { api.listProviders(Host.ListProvidersRequest.getDefaultInstance()).getOrThrow() }.onSuccess {
                providers = it.providersList
                providersRead = true
            }
        }
        launch { refreshHost() }
    }

    /** Says the list is on screen, on no thread, and takes who else is on the host from the answer. */
    suspend fun beat() {
        if (me == null) me = runCatching { inaba.auth.whoAmI(Server.WhoAmIRequest.getDefaultInstance()).getOrThrow() }.getOrNull()
        val req = Server.HeartbeatRequest.newBuilder().setClientId(clientId).setHostId(hostId).build()
        val r = runCatching { inaba.presence.heartbeat(req).getOrThrow() }.getOrNull() ?: return
        val present = r.presentList.filter { it.userId != me?.id }
        if (present != people) people = present
    }

    // Threads

    fun setPinned(t: Host.Thread, on: Boolean) = act {
        relabel(t.id, "pinned", on)
        update(t) { setPinned(on) }
    }

    fun setArchived(t: Host.Thread, on: Boolean) = act {
        relabel(t.id, "archived", on)
        update(t) { setArchived(on) }
    }

    fun rename(t: Host.Thread, title: String) = act { update(t) { setTitle(title) } }

    private suspend fun update(t: Host.Thread, change: Host.UpdateThreadRequest.Builder.() -> Unit) {
        api.updateThread(Host.UpdateThreadRequest.newBuilder().setThreadId(t.id).apply(change).build()).getOrThrow()
    }

    private fun relabel(id: String, label: String, on: Boolean) {
        reads++
        threads = threads?.map { t -> if (t.id != id) t else t.toBuilder().apply { if (on) putLabels(label, "true") else removeLabels(label) }.build() }
    }

    fun end(t: Host.Thread) = act {
        reads++
        threads = threads?.filterNot { it.id == t.id }
        // In the app's scope, as the open thread leaves at once: from a notification this workspace is its screen's
        // own, cleared as it goes, which would cancel the request; failing then, there is no list to say so but a toast.
        val mine = viewModelScope
        app.scope.async {
            try {
                api.deleteThread(Host.DeleteThreadRequest.newBuilder().setThreadId(t.id).build()).getOrThrow()
            } catch (e: Exception) {
                if (!mine.isActive) Toast.makeText(app, app.getString(R.string.end_failed, t.title.ifEmpty { app.getString(R.string.untitled) }, Problem.describe(e)), Toast.LENGTH_LONG).show()
                throw e
            }
        }.await()
    }

    /** A copy through the turn holding seq (the thread's latest event without), as a new thread, handed to made; nothing while another fork is on its way. */
    fun fork(t: Host.Thread, seq: Long = t.lastSeq, title: String = "", made: (Host.Thread) -> Unit) {
        viewModelScope.launch { forked(t, seq, title)?.let(made) }
    }

    /** The same, waited for: null when it failed, which problem says, or another fork is on its way (HostWorkspace.fork in HostWorkspace.swift). */
    suspend fun forked(t: Host.Thread, seq: Long = t.lastSeq, title: String = ""): Host.Thread? {
        if (forking) return null
        forking = true
        var made: Host.Thread? = null
        try {
            act { made = api.forkThread(Host.ForkThreadRequest.newBuilder().setThreadId(t.id).setSeq(seq).setTitle(title).build()).getOrThrow() }.join()
        } finally {
            forking = false
        }
        return made
    }

    /** Brings in what was said in the thread's agent session elsewhere, as its CLI resumed in another terminal. */
    fun catchUp(t: Host.Thread) = act { api.catchUp(Host.CatchUpRequest.newBuilder().setThreadId(t.id).build()).getOrThrow() }

    fun markSeen(t: Host.Thread) {
        if (!noteSeen(t)) return
        val seq = t.activitySeq
        viewModelScope.launch {
            runCatching { inaba.presence.markThreadSeen(Server.MarkThreadSeenRequest.newBuilder().setHostId(hostId).setThreadId(t.id).setSeq(seq).build()) }
        }
    }

    /**
     * The thread reads as read in the lists from now; whether that was news. The open thread says so once it has been on
     * screen a moment, and tells the server itself (Conversation.markSeenSoon).
     */
    fun noteSeen(t: Host.Thread): Boolean {
        keptUnread -= t.id
        val (seq, m) = t.activitySeq to (marks ?: return false)
        if (seq <= 0 || (m[t.id] ?: 0) >= seq) return false
        marks = m + (t.id to seq)
        return true
    }

    // shortcut: kept in this list only, as the web UI's and iOS's: the server's marks only move forward. Add a server reset when unread should last.
    fun markUnread(t: Host.Thread) {
        val m = marks ?: return
        if (t.activitySeq <= 0) return
        keptUnread += t.id
        marks = m + (t.id to t.activitySeq - 1)
    }

    // Projects

    fun setPinned(p: Host.Project, on: Boolean) = act {
        repatch(p.id) { setPinned(on) }
        update(p) { setPinned(on) }
    }

    fun setArchived(p: Host.Project, on: Boolean) = act {
        repatch(p.id) { setArchived(on) }
        update(p) { setArchived(on) }
    }

    /** Takes the project off the host; its folder stays, and its threads go on under Other Threads. */
    fun remove(p: Host.Project) = act {
        reads++
        projects = projects?.filterNot { it.id == p.id }
        inaba.projects(hostId).deleteProject(Host.DeleteProjectRequest.newBuilder().setProjectId(p.id).build()).getOrThrow()
    }

    private suspend fun update(p: Host.Project, change: Host.UpdateProjectRequest.Builder.() -> Unit) {
        inaba.projects(hostId).updateProject(Host.UpdateProjectRequest.newBuilder().setProjectId(p.id).apply(change).build()).getOrThrow()
    }

    private fun repatch(id: String, change: Host.Project.Builder.() -> Unit) {
        reads++
        projects = projects?.map { if (it.id != id) it else it.toBuilder().apply(change).build() }
    }

    // Snoozes

    fun snooze(kind: Server.SnoozeKind, id: String, preset: SnoozePreset) = act {
        val s = Server.Snooze.newBuilder().setHostId(hostId).setKind(kind).setTargetId(id)
        preset.until()?.let { s.setUntil(Timestamp.newBuilder().setSeconds(it / 1000)) }
        try {
            inaba.notifications.setSnooze(s.build()).getOrThrow()
        } finally {
            refreshAccount()
        }
    }

    fun unsnooze(kind: Server.SnoozeKind, id: String) = act {
        try {
            inaba.notifications.clearSnooze(Server.ClearSnoozeRequest.newBuilder().setHostId(hostId).setKind(kind).setTargetId(id).build()).getOrThrow()
        } finally {
            refreshAccount()
        }
    }

    // Updates

    /**
     * Asks the host whether it found a newer build. Only those who may update the host are told (removable is the same
     * permission); a host too old to check by itself answers Unimplemented, and so tells nothing.
     */
    suspend fun checkUpdate() {
        val h = host ?: return
        if (!h.removable || !h.online) return
        val c = runCatching { inaba.system(hostId).getUpdateCheck(Host.GetUpdateCheckRequest.getDefaultInstance()).getOrThrow() }.getOrNull()
        update = c?.takeIf { it.tell }
    }

    /** Ignored for this account on the host, so the web does not tell of it either, until a newer one. */
    fun ignoreUpdate() {
        val version = update?.latest ?: return
        update = null
        viewModelScope.launch { runCatching { inaba.system(hostId).ignoreUpdate(Host.IgnoreUpdateRequest.newBuilder().setVersion(version).build()) } }
    }

    /** Runs a change, says why it failed in the list's dialog, and reads the lists again either way. */
    private fun act(body: suspend () -> Unit): Job = viewModelScope.launch {
        acting++
        try {
            body()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = Problem.describe(e)
        } finally {
            acting--
        }
        refresh()
    }
}
