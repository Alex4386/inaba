package me.alex4386.inaba.yoke.thread

import android.os.SystemClock
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.structuralEqualityPolicy
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.viewModelScope
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.ServerOnlyStreamInterface
import com.connectrpc.getOrThrow
import inaba.v1.Browser
import inaba.v1.Files
import inaba.v1.Host
import inaba.v1.Server
import inaba.v1.Shell
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.LiveUpdates

/**
 * One open thread: the thread and its conversation as the host folds them and streams them (SubscribeLog), and what the
 * person does to it. As Inaba Yoke's Conversation.swift and the web's useThread.
 */
/** watchOnly: never takes a free seat by itself, as a pane's own window (PaneActivity) and the web's tab window do. */
class Conversation(private val app: YokeApp, private val workspace: HostWorkspace, val threadId: String, val clientId: String, private val watchOnly: Boolean = false) : ViewModel() {
    val hostId = workspace.hostId
    internal val inaba = app.inaba.value!!
    private val threads get() = inaba.threads(hostId)

    /**
     * The thread as the host last said, or the host's list's copy until it has, so the screen has its title, menu and
     * composer at once, the host away too; null while neither has it.
     */
    var thread by mutableStateOf(workspace.threads?.find { it.id == threadId })
        private set

    /** The host has been read, not only the list's copy. */
    var fresh by mutableStateOf(false)
        private set

    /**
     * The thread without what each event of a running turn moves (where it is in its events, what it does this moment,
     * when it last changed, its usage), so what reads it is not drawn again at each event.
     */
    val steady by derivedStateOf(structuralEqualityPolicy()) {
        thread?.toBuilder()?.setLastSeq(0)?.setActivitySeq(0)?.setActivity("")?.clearUpdatedAt()?.clearUsage()
            // A workflow agent's step changes its activity; the running work's rows read it from thread instead.
            ?.apply { for (i in 0 until backgroundTasksCount) setBackgroundTasks(i, getBackgroundTasks(i).toBuilder().setActivity("")) }
            ?.build()
    }
    /**
     * The tabs the thread's driver uses in windows of their own on the web, as its shared layout says: still listed and
     * opened here, said to be in the driver's window. None without libinaba, as in unit tests, and none unless someone
     * else holds the seat: a driver who closed their browser leaves the layout as it was, their windows gone with it.
     */
    val poppedOut by derivedStateOf { steady?.layout?.takeIf { seat?.let { it.taken && !it.mine } == true }?.takeIf { it.isNotEmpty() }?.let { runCatching { Libinaba.layoutPopouts(it) }.getOrNull() }.orEmpty() }
    var log by mutableStateOf(ThreadLog())
        private set

    /** The stream's first message is in: until then there is nothing to draw. */
    var loaded by mutableStateOf(false)
        private set

    /** The host's inaba is older than SubscribeLog, so it cannot send the conversation. */
    var outdated by mutableStateOf(false)
        private set
    var streamError by mutableStateOf<String?>(null)
        private set
    var loadError by mutableStateOf<String?>(null)
        private set
    var failures by mutableIntStateOf(0)
        private set
    var olderError by mutableStateOf<String?>(null)
        private set
    var loadingOlder by mutableStateOf(false)
        private set

    /** Messages on their way to the host, shown at once rather than when the host has them. */
    var sending by mutableStateOf<List<Sending>>(emptyList())
        private set

    /** Messages the host took from here: after the first, the screen asks to allow notifications, as iOS does (Pusher.ask). */
    var sent by mutableIntStateOf(0)
        private set

    /** What went wrong with something the person did, said once. */
    var problem by mutableStateOf<String?>(null)
    var seat by mutableStateOf<Seat?>(null)
        private set

    /** Others on this thread now, to hand its seat to. */
    var people by mutableStateOf<List<Server.Presence>>(emptyList())
        private set

    /** The folder's git state, read as the thread opens and whenever it comes to rest; null outside a host that says. */
    var git by mutableStateOf<Host.GitStatus?>(null)
        private set
    var host by mutableStateOf<Server.Host?>(null)
        private set
    var me by mutableStateOf<Server.User?>(null)
        private set
    var project by mutableStateOf<Host.Project?>(null)
        private set
    var providers by mutableStateOf<List<Host.Provider>>(emptyList())
        private set

    /**
     * What the thread is felt as, with Haptic Feedback on and the screen in front: none for history, and no ticks while
     * the reader is away from the newest (following), none while a side chat covers it. The screen plays them (Haptics).
     */
    val feels = MutableSharedFlow<Feel>(extraBufferCapacity = 4, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /** The reader is at the newest, where the answer coming in is felt. */
    var following by mutableStateOf(true)

    /** Counts the presses of Jump to Latest, which the transcript scrolls for. */
    var jumps by mutableIntStateOf(0)
    private val rhythm = Rhythm()

    private fun feel(f: Feel?) {
        if (f == null || !active || side != null || !app.store.hapticFeedback || (f is Feel.Tick && !following)) return
        feels.tryEmit(f)
    }

    /** The screen is in front, so what arrives counts as read. */
    var active = false
        set(v) {
            field = v
            markSeenSoon()
        }

    /** What the composer holds, kept per thread. */
    private val draftState = mutableStateOf(app.store.draft(threadId))
    var draft: String
        get() = draftState.value
        set(v) {
            draftState.value = v
            draftJob?.cancel()
            // Writing on every key would be wasted work on long texts; a pause is enough.
            draftJob = viewModelScope.launch {
                delay(300)
                app.store.setDraft(threadId, v)
            }
        }

    /** Appends a passage as a markdown blockquote, for the reply to follow. */
    fun quote(passage: String) {
        draft = ThreadText.quoted(draft, passage)
    }

    /** A side chat (/side): a fork followed beside this thread, until it is closed. */
    var side by mutableStateOf<Host.Thread?>(null)

    // Find in the conversation: the text looked for, and which match is current.

    var findQuery by mutableStateOf("")
        private set
    var findIndex by mutableIntStateOf(0)
        private set

    /** The blocks holding what is looked for, with how many times each. */
    val findHits by derivedStateOf { ThreadText.hits(findQuery, log) }

    /** The block holding the current match, to scroll to and open. */
    val findTarget get() = ThreadText.target(findHits, findIndex)

    fun find(query: String) {
        findQuery = query
        findIndex = 0
    }

    fun findStep(by: Int) {
        findIndex = ThreadText.step(findHits, findIndex, by)
    }

    /** The files going with the next message. */
    var attachments by mutableStateOf<List<Host.Attachment>>(emptyList())

    /** Files being read for it, and those left out of the last ones added, with why. */
    val reading = Reading(viewModelScope)
    var refused by mutableStateOf(emptyList<String>())

    /** The answers typed so far in the form that is open, kept here so a rotation does not lose them. */
    val formAnswers = mutableStateMapOf<String, FormSchema.Answer>()

    /** The host has its files module on, so @ can search the folder. */
    var filesModule by mutableStateOf(false)
        private set

    /** The host runs the shell module: a terminal in the thread's folder, beside the conversation. */
    var shellModule by mutableStateOf(false)
        private set

    /** The host runs the browser module: a browser of the thread's own, beside the conversation. */
    var browserModule by mutableStateOf(false)
        private set

    /** The host runs the desktop module: the thread's desktop, to watch and use. */
    var desktopModule by mutableStateOf(false)
        private set

    /** The host runs the devices module: its simulators and emulators, to open, watch and use. */
    var devicesModule by mutableStateOf(false)
        private set

    /**
     * Counts the times the agent was just seen using its browser (a browser tool, or an MCP sign-in, which opens there),
     * for the screen to show it.
     */
    var agentBrowsed by mutableIntStateOf(0)
        private set

    /** The thread's browser on the host, as its panel shows it and the menu lists its tabs. */
    val browser by lazy { BrowserSession(inaba.browser(hostId), threadId, viewModelScope) { problem = it } }

    /** The thread's desktop on the host, and the host's devices, as their screens show them. */
    val desktop by lazy { DesktopSession(inaba.desktop(hostId), threadId, viewModelScope) { problem = it } }
    val devices by lazy { DevicesSession(inaba, hostId, threadId, viewModelScope) { problem = it } }

    /**
     * The terminals beside the conversation opened from this app, by shell id ("" the thread's first), oldest first: the
     * host keeps no list of them, so the web's and these are each their own.
     */
    val shellIds = mutableStateListOf("")

    /** The terminal shown over the conversation, by its shell id. */
    var shownShell by mutableStateOf<String?>(null)

    /** The thread's terminal and the shells beside it as shown here, each kept with what it drew until it ends or the screen goes. */
    val terminals = TerminalSessions<TerminalSession>(viewModelScope).also(::addCloseable)

    /** Moving between the chat and the agent's terminal. */
    var switching by mutableStateOf(false)
        private set

    /** The terminal's process has exited, so it may be started again. */
    var terminalExited by mutableStateOf(false)

    /** Asking before the thread moves to its terminal, which restarts the agent. */
    var confirmingTerminal by mutableStateOf(false)

    /** Shows the terminal anew, attached again: one shown has ended, and the new one says whether the process exited. */
    fun attachTerminal() {
        terminalExited = false
        terminals.restart(TERMINAL)
    }

    /** An agent can move between its chat and its own terminal; a plain terminal cannot. */
    fun canSwitchMode(providerId: String) = providers.find { it.id == providerId }?.let { it.structured && it.terminal } ?: false

    /** A new terminal beside the conversation, shown at once. */
    fun newShell() {
        val id = UUID.randomUUID().toString()
        shellIds += id
        shownShell = id
    }

    /** Ends a shell and what runs in it; it leaves the menu, but for the thread's first, which a new one takes the place of. */
    fun endShell(id: String) {
        if (id.isNotEmpty()) shellIds -= id
        terminals.close(shellKey(id))
        viewModelScope.launch { runCatching { inaba.shells(hostId).closeShell(Shell.CloseShellRequest.newBuilder().setThreadId(threadId).setShellId(id).build()) } }
    }

    /** How the thread's own terminal, and a shell beside it, reach their processes. */
    val terminalIO by lazy { TerminalIO.thread(inaba, hostId, threadId) }
    fun shellIO(id: String) = TerminalIO.shell(inaba, hostId, threadId, id)

    /**
     * Hands a shell to this thread's agent or gives it back (to), takes it back (hold), or stops sharing it (neither).
     * Only the driver may, and only to this thread's own agent: the host refuses any other, as a shell is the thread's.
     */
    fun shareShell(shell: String, to: Boolean = false, hold: Boolean = false): Job = viewModelScope.launch {
        try {
            inaba.shells(hostId).shareShell(Shell.ShareShellRequest.newBuilder().setThreadId(threadId).setShellId(shell).setAgentThreadId(if (to) threadId else "").setHold(hold).build()).getOrThrow()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = Problem.describe(e)
        }
    }

    /** What the driver does to a shell handed to this thread's agent. */
    fun shellShareActions(shell: String) = ShareActions(
        hold = { shareShell(shell, hold = true) },
        giveBack = { shareShell(shell, to = true) },
        stop = { shareShell(shell) },
    )

    /** A message on its way, with how much of each file going up ahead of it the host has; compared by identity, as the same text may be sent twice. */
    class Sending(val text: String, val attachments: List<Host.Attachment>) {
        val progress = mutableStateMapOf<Int, Float>()
    }

    val busy get() = steady?.let { it.status != Host.ThreadStatus.THREAD_STATUS_IDLE } ?: false
    val moreAbove get() = log.firstSeq > 1

    /** Watching another driver: the composer and answers are held. Before presence answers, the seat is taken as one's own. */
    val watching get() = seat?.mine == false

    /** Where the log starts: the last turns, then further back as the reader asks; a reconnect asks the same again. */
    private var request = Host.SubscribeLogRequest.newBuilder().setThreadId(threadId).setTail(300).build()
    private var stream: ServerOnlyStreamInterface<Host.SubscribeLogRequest, Host.SubscribeLogResponse>? = null
    private var asks = 0
    private var draftJob: Job? = null
    private var seenJob: Job? = null
    /** Try again pressed: the stream reconnects now, not after its backoff. */
    private val poke = Channel<Unit>(Channel.CONFLATED)
    private val fetched = HashMap<String, Deferred<Host.Attachment>>()

    /** Everything the thread follows while it is on screen; ends when the screen stops. */
    suspend fun run() = coroutineScope {
        launch { follow() }
        launch { followBrowser() }
        launch { followAgentGroups() }
        // Opened before the host's list was read, as from a notification: its copy, once there is one.
        if (thread == null) launch { snapshotFlow { workspace.threads }.filterNotNull().first().find { it.id == threadId }?.let { if (thread == null) thread = it } }
        launch { heartbeats() }
        // Until it is read: a first call as the app launches may fail, and the host's name and whether it is online are said from it.
        launch {
            while (true) {
                val hosts = runCatching { inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList }.getOrNull()
                if (hosts != null) {
                    host = hosts.find { it.id == hostId }
                    break
                }
                delay(2000)
            }
        }
        // What changed in the folder is worth another look whenever the thread starts or comes to rest.
        launch { snapshotFlow { steady?.status }.filterNotNull().collect { loadGit() } }
        launch {
            runCatching { inaba.modules(hostId).listModules(Host.ListModulesRequest.getDefaultInstance()).getOrThrow() }.getOrNull()
                ?.let { r ->
                    filesModule = r.modulesList.any { it.name == "files" && it.enabled }
                    shellModule = r.modulesList.any { it.name == "shell" && it.enabled }
                    browserModule = r.modulesList.any { it.name == "browser" && it.enabled }
                    desktopModule = r.modulesList.any { it.name == "desktop" && it.enabled }
                    devicesModule = r.modulesList.any { it.name == "devices" && it.enabled }
                }
        }
        launch { runCatching { threads.listProviders(Host.ListProvidersRequest.getDefaultInstance()).getOrThrow() }.getOrNull()?.let { providers = it.providersList } }
        launch {
            val id = snapshotFlow { thread?.projectId }.filterNotNull().first()
            if (id.isNotEmpty()) {
                project = runCatching { inaba.projects(hostId).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow() }
                    .getOrNull()?.projectsList?.find { it.id == id }
            }
        }
    }

    // The thread

    suspend fun refresh() {
        try {
            take(threads.getThread(Host.GetThreadRequest.newBuilder().setThreadId(threadId).build()).getOrThrow())
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            loadError = describe(e)
            failures++
        }
    }

    fun retry() {
        loadError = null
        streamError = null
        failures = 0
        poke.trySend(Unit)
        viewModelScope.launch { refresh() }
    }

    /** The thread as read after a change; one read before the log's newest event is older than what the stream said. */
    private fun take(got: Host.Thread) {
        if (got.lastSeq < log.lastSeq) return
        show(got)
        loadError = null
        failures = 0
    }

    private fun show(t: Host.Thread) {
        thread = t
        fresh = true
        if (t.mode != Host.ThreadMode.THREAD_MODE_TERMINAL) {
            terminalExited = false
            terminals.close(TERMINAL)
        }
        LiveUpdates.sync(app, hostId, t)
    }

    // The stream

    /**
     * Follows the thread's browser's pages and who has it, as the host tells them the moment they change: the menu and
     * the browser screen list the agent's pages as it opens them, for everyone in the thread, and this thread's agent
     * taking the browser counts as its using it (Conversation.followBrowser in Conversation.swift). Ends on a host
     * before WatchBrowser, or without the module, where the screen's own looking and the agent's tool calls still do.
     */
    private suspend fun followBrowser() {
        var wait = 1000L
        var last: Browser.BrowserState? = null
        while (true) {
            val s = inaba.browser(hostId).watchBrowser(emptyMap())
            try {
                s.sendAndClose(Browser.WatchBrowserRequest.newBuilder().setThreadId(threadId).build())
                for (st in s.responseChannel()) {
                    wait = 1000
                    if (st == last) continue
                    if (BrowserRules.agentTook(last, st, threadId)) agentBrowsed++
                    last = st
                    browser.listed(st)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if ((e as? ConnectException)?.code == Code.UNIMPLEMENTED) return
            } finally {
                s.receiveClose()
            }
            delay(wait)
            wait = minOf(wait * 2, 30_000)
        }
    }

    /**
     * The thread's background agents, workflows' and subagents', by the tool call row each belongs to, as the host reads
     * them from its agent: followed while work runs, in a turn or in the background, read once otherwise. Stays empty on a host before
     * ListAgentGroups, where rows draw the log's Tool.agents as before.
     */
    var agentGroups by mutableStateOf<Map<String, Host.AgentGroup>>(emptyMap())
        private set

    private suspend fun followAgentGroups() {
        val req = Host.ListAgentGroupsRequest.newBuilder().setThreadId(threadId).build()
        var older = false
        snapshotFlow { busy || (steady?.backgroundTasksCount ?: 0) > 0 }.collectLatest { running ->
            if (older) return@collectLatest
            if (!running) {
                try {
                    agentGroups = threads.listAgentGroups(req).getOrThrow().groupsList.associateBy { it.toolCallId }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if ((e as? ConnectException)?.code == Code.UNIMPLEMENTED) older = true
                }
                return@collectLatest
            }
            var wait = 1000L
            while (true) {
                val s = threads.watchAgentGroups(emptyMap())
                try {
                    s.sendAndClose(req)
                    for (r in s.responseChannel()) {
                        wait = 1000
                        agentGroups = r.groupsList.associateBy { it.toolCallId }
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if ((e as? ConnectException)?.code == Code.UNIMPLEMENTED) {
                        older = true
                        return@collectLatest
                    }
                } finally {
                    s.receiveClose()
                }
                delay(wait)
                wait = minOf(wait * 2, 30_000)
            }
        }
    }

    /** Follows the folded log, opening it again whenever the stream breaks, or at once when the reader asks for more. */
    private suspend fun follow() {
        var wait = 1000L
        while (true) {
            var req = request
            val s = threads.subscribeLog(emptyMap())
            stream = s
            var whole = true
            try {
                s.sendAndClose(req)
                // Each first message is the whole log, so one from a new stream lays over what the old one left.
                for (r in s.responseChannel()) {
                    // loadOlder asked for another span meanwhile: what this stream says is no longer wanted.
                    if (req !== request) break
                    if (r.hasThread()) show(r.thread)
                    val first = !loaded || loadingOlder || outdated
                    val had = log.items.size
                    val before = log.items
                    log = log.applying(r.log)
                    // A stream's first message is the log read whole: history, not felt.
                    if (!first && !whole) feel(rhythm.read(before, log.items, SystemClock.uptimeMillis()))
                    // The terminal was started again, here or from another client: the one shown has ended. As the web does.
                    if (!first && r.log.itemsList.any { it.index >= had && it.item.note.kind == Host.ThreadLogItem.Note.Kind.KIND_TO_TERMINAL }) attachTerminal()
                    if (!first && browserModule) agentBrowsed += r.log.itemsList.count { it.index >= had && it.item.hasTool() && BrowserRules.isBrowserTool(it.item.tool.title) }
                    if (first) {
                        // A reconnect starts where this log does, so what the reader has stays, however much was added below.
                        req = Host.SubscribeLogRequest.newBuilder().setThreadId(threadId).apply {
                            if (log.firstSeq > 1) setBeforeSeq(log.firstSeq + 1).setTail(1)
                        }.build()
                        request = req
                    }
                    loaded = true
                    outdated = false
                    loadingOlder = false
                    olderError = null
                    wait = 1000
                    streamError = null
                    markSeenSoon()
                    whole = false
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (req === request) {
                    val code = (e as? ConnectException)?.code
                    // Through the server, an older host's refusal comes as UNKNOWN, which the host is asked about.
                    if (code == Code.UNIMPLEMENTED || (code == Code.UNKNOWN && whole && inaba.lacksSubscribeLog(hostId))) {
                        // The thread is still read, for its title and composer, and the stream tried again, for a host updated meanwhile.
                        outdated = true
                        refresh()
                    } else {
                        val broke = describe(e)
                        // Said from the second break in a row: the first is opened again a second later, as a stream cut
                        // while the network comes up with the app, or by the direct connections' reset, is not the host
                        // being out of reach (Conversation.swift).
                        if (wait > 1000) streamError = broke
                        if (loadingOlder) olderError = broke
                    }
                    loadingOlder = false
                }
            } finally {
                s.receiveClose()
            }
            if (req !== request) {
                // loadOlder's poke is answered by opening its span now; left queued, it would skip the next backoff.
                poke.tryReceive()
                continue
            }
            // Longer while the host is away, as while it restarts.
            withTimeoutOrNull(wait) { poke.receive() }
            wait = minOf(wait * 2, 30_000)
        }
    }

    /**
     * Older turns, read in when the reader nears the top: a new stream from further back, whose first message takes the
     * place of the log, as SubscribeLog has no way to ask an open stream for more. One read at a time.
     */
    fun loadOlder() {
        val from = log.firstSeq
        // None while finding: matches are counted from the top, so what comes in above would move the current one.
        if (loadingOlder || !loaded || from <= 1 || findQuery.isNotEmpty()) return
        loadingOlder = true
        request = request.toBuilder().setBeforeSeq(from).setTail(1000).build()
        val s = stream
        viewModelScope.launch { s?.receiveClose() }
        poke.trySend(Unit)
    }

    fun retryOlder() {
        olderError = null
        loadOlder()
    }

    /** Opening the thread marks it read; newer events mark it as they arrive, a moment after they settle. */
    private fun markSeenSoon() {
        seenJob?.cancel()
        val seq = log.lastSeq
        if (!active || seq <= 0) return
        seenJob = viewModelScope.launch {
            delay(1000)
            runCatching { inaba.presence.markThreadSeen(Server.MarkThreadSeenRequest.newBuilder().setHostId(hostId).setThreadId(threadId).setSeq(seq).build()) }
        }
    }

    // The driver seat

    /** Says where this screen is every ten seconds, so others see it there and the seat it drives stays held. */
    private suspend fun heartbeats() {
        // A thread closed before this one opened releases the window's seat; that must land before this one's beat.
        app.released?.join()
        if (me == null) me = runCatching { inaba.auth.whoAmI(Server.WhoAmIRequest.getDefaultInstance()).getOrThrow() }.getOrNull()
        while (true) {
            beat()
            delay(10_000)
        }
    }

    /** One heartbeat, asking of the seat what ask says (to take it, hand it back, or give it); a free seat it is alone on, it takes, as a web tab does. */
    private suspend fun beat(ask: (Server.HeartbeatRequest.Builder.() -> Unit)? = null): Boolean {
        // An answer to a beat sent before the latest ask is older than that one's, and would undo it.
        if (ask != null) asks++
        val asked = asks
        val req = Server.HeartbeatRequest.newBuilder().setClientId(clientId).setHostId(hostId).setThreadId(threadId).apply { ask?.invoke(this) }.build()
        var r = runCatching { inaba.presence.heartbeat(req).getOrThrow() }.getOrNull() ?: return false
        if (ask == null && !watchOnly && r.driver.isEmpty() && r.clientsCount == 0 && me?.stealth != true) {
            runCatching { inaba.presence.heartbeat(req.toBuilder().setTake(true).build()).getOrThrow() }.getOrNull()?.let { r = it }
        }
        if (asked == asks) {
            seat = Seat.of(r, clientId, threadId, me?.id)
            // Set only when it differs: the More menu reads it, and would be drawn again at each beat.
            val here = r.presentList.filter { it.userId != me?.id && it.threadId == threadId && it.clientsCount > 0 }
            if (here != people) people = here
        }
        return true
    }

    /** Takes the seat from whoever holds it, where that is allowed; says so when it could not. */
    fun takeControl(): Job = viewModelScope.launch {
        beat { setTake(true).setFrom(seat?.driver ?: "") }
        if (seat?.mine != true) problem = app.getString(R.string.take_failed)
    }

    /** The driver gives the seat up, for someone watching to take. */
    fun handBack(): Job = viewModelScope.launch { beat { setRelease(true) } }

    /** Hands the seat to another client on the thread, where the server lets this account. */
    fun giveControl(to: String): Job = viewModelScope.launch { beat { setGiveTo(to).setFrom(seat?.driver ?: "") } }

    private var sideStore: Pair<String, ViewModelStore>? = null

    /** Where a side chat's own view model lives: one store a fork, the one before cleared as another fork takes its place. */
    fun sideStore(forkId: String): ViewModelStore {
        sideStore?.takeIf { it.first == forkId }?.let { return it.second }
        sideStore?.second?.clear()
        return ViewModelStore().also { sideStore = forkId to it }
    }

    /** The side chat of this fork was closed: its stream stops and its seat is let go. */
    fun closeSideStore(forkId: String) {
        if (sideStore?.first != forkId) return
        sideStore?.second?.clear()
        sideStore = null
    }

    override fun onCleared() {
        sideStore?.second?.clear()
        app.store.setDraft(threadId, draft)
        // The seat goes at once rather than when presence forgets this screen, as a web tab closing does.
        val presence = inaba.presence
        val req = Server.HeartbeatRequest.newBuilder().setClientId(clientId).setHostId(hostId).build()
        app.released = app.scope.launch { runCatching { presence.heartbeat(req) } }
    }

    // Acting on the thread

    /** Runs a change and reads the thread again, saying what went wrong; whether it went through (Conversation.swift's run). */
    suspend fun run(call: suspend () -> Unit): Boolean {
        val ok = try {
            call()
            true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = describe(e)
            false
        }
        refresh()
        return ok
    }

    /** A change run on its own; joined by a control that shows it under way. */
    private fun act(call: suspend () -> Unit): Job = viewModelScope.launch { run(call) }

    /** Sends a message, shown as on its way until the host has it; if it never gets there, it goes back to the composer. */
    fun send(text: String, attachments: List<Host.Attachment>, interrupt: Boolean) {
        val s = Sending(text, attachments)
        sending = sending + s
        feel(Feel.Sent)
        val before = thread?.activitySeq ?: 0
        viewModelScope.launch {
            try {
                val files = Upload.prepare(app, threads, threadId, attachments, 0, s.progress)
                threads.startTurn(Host.StartTurnRequest.newBuilder().setThreadId(threadId).setText(text).addAllAttachments(files).setInterrupt(interrupt).build()).getOrThrow()
                // The turn goes on in the status bar and on the lock screen once the app is left, as on iOS.
                steady?.let { LiveUpdates.start(app, hostId, threadId, it.title.ifEmpty { it.provider }, before) }
                sent++
                // Kept until the read, so the message does not vanish before the host's copy is drawn.
                refresh()
                sending = sending - s
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                sending = sending - s
                problem = describe(e)
                // Files named by path are named in the text, and are found in it again.
                restore(text, attachments.filter { !it.data.isEmpty || Upload.local(it) })
            }
        }
    }

    /** A message that failed to send comes back ahead of whatever was typed since, which stays. */
    private fun restore(text: String, files: List<Host.Attachment>) {
        draft = if (draft.isEmpty()) text else text + "\n\n" + draft
        attachments = files + attachments
    }

    private var starting = false

    /**
     * inaba's own commands, which the agent never sees (Conversation.command in Conversation.swift). A failed one puts
     * what was typed back. open shows the thread /clear made.
     */
    fun command(name: String, arg: String, open: (String) -> Unit): Job = viewModelScope.launch {
        when (name) {
            "clear" -> {
                // A new thread beside this one: same project, agent and settings, none of the conversation. One at a time.
                val t = thread ?: return@launch
                if (starting) return@launch
                starting = true
                try {
                    val next = threads.createThread(
                        Host.CreateThreadRequest.newBuilder().setProvider(t.provider).setProjectId(t.projectId).setCwd(if (t.projectId.isEmpty()) t.cwd else "")
                            .setLanguage(t.language).putAllOptions(startOptions(t.optionsList, emptyMap())).build(),
                    ).getOrThrow()
                    ask(next.id, arg)
                    open(next.id)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = describe(e)
                    if (arg.isNotEmpty()) restore("/clear $arg", emptyList())
                } finally {
                    starting = false
                }
            }
            "side" -> {
                val t = thread ?: return@launch
                val typed = "/side $arg"
                // Forked through the last turn that ended, so a side chat works while the agent is still on the current one.
                val seq = log.sideForkSeq
                if (seq == 0L) {
                    problem = app.getString(R.string.side_needs_turn)
                    if (arg.isNotEmpty()) restore(typed, emptyList())
                    return@launch
                }
                val title = app.getString(R.string.side_title, if (arg.isEmpty()) t.title.ifEmpty { t.provider } else arg.take(40))
                // Through the host's workspace, as the list's Fork Thread: one fork at a time, and the list shows it.
                val made = workspace.forked(t, seq, title)
                if (made == null) {
                    if (arg.isNotEmpty()) restore(typed, emptyList())
                    return@launch
                }
                try {
                    ask(made.id, arg)
                    side = made
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = describe(e)
                    if (arg.isNotEmpty()) restore(typed, emptyList())
                }
            }
            "compact" -> {
                // shortcut: only agents with their own /compact compact.
                if (thread?.commandsList.orEmpty().none { it.name == "compact" }) {
                    problem = app.getString(R.string.no_compaction)
                    return@launch
                }
                val text = if (arg.isEmpty()) "/compact" else "/compact $arg"
                val ok = this@Conversation.run { threads.startTurn(Host.StartTurnRequest.newBuilder().setThreadId(threadId).setText(text).build()).getOrThrow() }
                if (!ok && arg.isNotEmpty()) restore(text, emptyList())
            }
        }
    }

    /** Takes back a message and everything after it; with restoreFiles, the folder's files too (a worktree's only). */
    fun rewind(seq: Long, restoreFiles: Boolean): Job = viewModelScope.launch {
        try {
            val res = threads.rewind(Host.RewindRequest.newBuilder().setThreadId(threadId).setSeq(seq).setRestoreFiles(restoreFiles).build()).getOrThrow()
            // The message taken back returns to the composer for editing.
            draft = res.message.text
            attachments = res.message.attachmentsList.filter { !it.data.isEmpty }
            if (restoreFiles) loadGit()
            refresh()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = describe(e)
        }
    }

    /** A new thread carrying this one's conversation through the turn holding seq, then opened; made through the host's workspace, as the list's. */
    fun fork(seq: Long, title: String, open: (String) -> Unit) {
        val t = thread ?: return
        workspace.fork(t, seq, title) { open(it.id) }
    }

    /**
     * One background agent's own conversation, a workflow's or a subagent's, sent again whenever it grows until the agent
     * is done; why it stopped following is thrown.
     */
    suspend fun watchAgent(toolCallId: String, agentId: String, steps: (List<Host.WorkflowStep>) -> Unit) {
        val s = threads.watchWorkflowAgent(emptyMap())
        try {
            s.sendAndClose(Host.GetWorkflowAgentRequest.newBuilder().setThreadId(threadId).setToolCallId(toolCallId).setAgentId(agentId).build())
            for (r in s.responseChannel()) steps(r.stepsList)
        } finally {
            s.receiveClose()
        }
    }

    /** Sends a thread just made its first message, if there is one; a thread that never got it is dropped. */
    private suspend fun ask(id: String, text: String) {
        if (text.isEmpty()) return
        try {
            threads.startTurn(Host.StartTurnRequest.newBuilder().setThreadId(id).setText(text).build()).getOrThrow()
        } catch (e: Exception) {
            runCatching { threads.deleteThread(Host.DeleteThreadRequest.newBuilder().setThreadId(id).build()) }
            throw e
        }
    }

    /** Answers as the host's FindFileLinks linked the paths in them that name files (as FILE_LINK<n>), by their text. */
    private val linked = HashMap<String, Files.FindFileLinksResponse.Text>()

    /** The host's inaba is older than FindFileLinks: answers show as they are. */
    private var linksUnknown = false

    /** An answer as it was linked last, if it has been. */
    fun linkedFiles(text: String): Files.FindFileLinksResponse.Text? = linked[text]

    /** An answer as the host linked the paths in it that name files; null while the host cannot say, when it is shown as it is. */
    suspend fun linkFiles(text: String): Files.FindFileLinksResponse.Text? {
        linked[text]?.let { return it }
        if (linksUnknown || !filesModule) return null
        return try {
            val r = inaba.files(hostId).findFileLinks(Files.FindFileLinksRequest.newBuilder().setThreadId(threadId).addTexts(text).build()).getOrThrow()
            // A streaming answer leaves a text at each pause: past this many, they are let go, to be asked again if shown.
            if (linked.size >= 500) linked.clear()
            (r.textsList.firstOrNull() ?: Files.FindFileLinksResponse.Text.getDefaultInstance()).also { linked[text] = it }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if ((e as? ConnectException)?.code == Code.UNIMPLEMENTED) linksUnknown = true
            null
        }
    }

    /** The folder's files whose path says what was typed after @, best first; null when the host could not be asked. */
    suspend fun searchFiles(query: String): List<String>? =
        runCatching { inaba.files(hostId).searchFiles(Files.SearchFilesRequest.newBuilder().setThreadId(threadId).setQuery(query).build()).getOrThrow().pathsList }.getOrNull()

    /** The app leaves the screen while the agent is at it: it goes on as a Live Update, timed from when the host says its phase began. */
    fun carry() {
        val t = steady ?: return
        LiveUpdates.carry(app, thread ?: t, hostId, t.title.ifEmpty { t.provider })
    }

    fun respond(requestId: String, optionId: String, content: com.google.protobuf.Struct? = null) = act {
        threads.respond(
            Host.RespondRequest.newBuilder().setThreadId(threadId).setRequestId(requestId).setOptionId(optionId)
                .apply { if (content != null) setContent(content) }.build(),
        ).getOrThrow()
    }

    /**
     * Asks the agent to stop, or ends its process; with background, its background work too (Thread.background_tasks).
     * Whether the host took the request, so Stop offers to force only then.
     */
    suspend fun interrupt(force: Boolean, background: Boolean = false): Boolean = run {
        threads.interrupt(Host.InterruptRequest.newBuilder().setThreadId(threadId).setForce(force).setBackground(background).build()).getOrThrow()
    }

    /** Stops one piece of background work as the host says it stops: alone through the agent, or only with all of it. */
    suspend fun stopBackground(task: Host.BackgroundTask): Boolean = if (task.stop == Host.BackgroundTask.Stop.STOP_ALL_ONLY) {
        interrupt(force = false, background = true)
    } else {
        run { threads.stopBackground(Host.StopBackgroundRequest.newBuilder().setThreadId(threadId).setToolCallId(task.toolCallId).build()).getOrThrow() }
    }

    // Go to a tool call in the conversation (the running work's Go to Agent)

    /** The tool call looked for, and the event that first carried it, until it is read in and shown. */
    var goingTo by mutableStateOf<Pair<String, Long>?>(null)
        private set

    /** The block Go to brought into view, to scroll to and open. */
    var goTarget by mutableStateOf<String?>(null)
        private set

    /** The tool call Go to brought into view, marked for a moment. */
    var flashCall by mutableStateOf<String?>(null)
        private set

    fun goTo(callId: String, seq: Long) {
        goingTo = callId to seq
    }

    /** The block holding a tool call, once it is read in. */
    fun blockOf(callId: String): String? = log.blocks.firstOrNull { b ->
        (if (b.hasWork()) b.work.itemsList else listOf(b.item)).any { log.items.getOrNull(it)?.let { i -> i.hasTool() && i.tool.id == callId } == true }
    }?.key

    /** Go to has its call in view, or gave up on it (null block): the mark goes after a moment. */
    fun arrived(block: String?) {
        val call = goingTo?.first
        goingTo = null
        if (block == null) return
        goTarget = block
        flashCall = call
        viewModelScope.launch {
            delay(1500)
            if (flashCall == call) flashCall = null
            if (goTarget == block) goTarget = null
        }
    }

    // The queue

    suspend fun moveQueued(id: String, to: Int): Boolean = run {
        take(threads.moveQueued(Host.MoveQueuedRequest.newBuilder().setThreadId(threadId).setQueuedId(id).setToIndex(maxOf(0, to)).build()).getOrThrow())
    }

    /** Runs a waiting message next, stopping the running turn. */
    suspend fun sendQueuedNow(id: String): Boolean = run {
        take(threads.sendQueuedNow(Host.SendQueuedNowRequest.newBuilder().setThreadId(threadId).setQueuedId(id).build()).getOrThrow())
    }

    suspend fun cancelQueued(id: String): Boolean = run {
        take(threads.cancelQueued(Host.CancelQueuedRequest.newBuilder().setThreadId(threadId).setQueuedId(id).build()).getOrThrow())
    }

    /**
     * A waiting message's new text, and its attachments when they changed: those it keeps (by their place) and those added,
     * with how much of each added file going up the host has in progress.
     */
    suspend fun editQueued(q: Host.QueuedMessage, text: String, kept: List<Int>, added: List<Host.Attachment>, progress: MutableMap<Int, Float>): Boolean = run {
        val req = Host.EditQueuedRequest.newBuilder().setThreadId(threadId).setQueuedId(q.id).setText(text)
        if (added.isNotEmpty() || kept.size != q.attachmentsCount) {
            val files = Upload.prepare(app, threads, threadId, added, kept.sumOf { q.getAttachments(it).data.size().toLong() }, progress)
            req.setAttachments(Host.QueuedAttachmentsEdit.newBuilder().addAllKeep(kept.sorted()).addAllAdd(files).addAllSeen(q.attachmentsList.map { it.name }))
        }
        take(threads.editQueued(req.build()).getOrThrow())
    }

    // The agent's options

    /** What was just picked shows at once, until the agent has taken it, so the control does not snap back meanwhile. */
    var pendingOptions by mutableStateOf<Map<String, String>>(emptyMap())
        private set
    var switchingProvider by mutableStateOf<String?>(null)
        private set

    /** The model and options sheet is open. */
    var showingOptions by mutableStateOf(false)

    /** The agent's options as they are shown: the thread's, with what is on its way to the agent laid over. */
    val options: List<Host.SessionOption> by derivedStateOf(structuralEqualityPolicy()) {
        val pending = pendingOptions
        steady?.optionsList.orEmpty().map { o -> pending[o.id]?.let { o.toBuilder().setValue(it).build() } ?: o }
    }

    fun pick(optionId: String, value: String) {
        pendingOptions = pendingOptions + (optionId to value)
        viewModelScope.launch {
            // Named: inside launch a bare run is Kotlin's own, which catches nothing and reads nothing again.
            this@Conversation.run { take(threads.setOption(Host.SetOptionRequest.newBuilder().setThreadId(threadId).setOptionId(optionId).setValue(value).build()).getOrThrow()) }
            // A later pick of the same option is still on its way, and keeps showing.
            if (pendingOptions[optionId] == value) pendingOptions = pendingOptions - optionId
        }
    }

    /** Hands the conversation over to another provider's agent, between turns. */
    fun switchProvider(id: String) {
        switchingProvider = id
        viewModelScope.launch {
            this@Conversation.run { take(threads.updateThread(Host.UpdateThreadRequest.newBuilder().setThreadId(threadId).setProvider(id).build()).getOrThrow()) }
            switchingProvider = null
        }
    }

    fun resumeQueue() = act { take(threads.resumeQueue(Host.ResumeQueueRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()) }

    /** Calls off the "continue" the host planned for once the agent's usage limit resets; the queue stays paused. */
    fun cancelResume() = act { take(threads.cancelResume(Host.CancelResumeRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()) }

    /** Sends now the suggestion the host planned to send by itself (auto-continue). */
    fun sendContinueNow() = act { take(threads.sendContinueNow(Host.SendContinueNowRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()) }

    /** Calls off the suggestion the host planned to send by itself; it stays offered. */
    fun cancelContinue() = act { take(threads.cancelContinue(Host.CancelContinueRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()) }

    /** Moves the thread to its terminal, or back to the chat; to the terminal again starts an exited one over. */
    fun setMode(mode: Host.ThreadMode) {
        if (switching) return
        switching = true
        viewModelScope.launch {
            try {
                this@Conversation.run {
                    take(threads.setMode(Host.SetModeRequest.newBuilder().setThreadId(threadId).setMode(mode).build()).getOrThrow())
                    attachTerminal()
                }
            } finally {
                switching = false
            }
        }
    }

    fun update(change: Host.UpdateThreadRequest.Builder.() -> Unit) = act {
        take(threads.updateThread(Host.UpdateThreadRequest.newBuilder().setThreadId(threadId).apply(change).build()).getOrThrow())
    }

    /** The thread read again once a change made elsewhere (the host's workspace, as the lists make it) is done. */
    fun after(change: Job) {
        viewModelScope.launch {
            change.join()
            refresh()
        }
    }

    /** The thread as GetThread alone says it, with how to resume its session at a terminal; null when it could not be read. */
    suspend fun read(): Host.Thread? = runCatching { threads.getThread(Host.GetThreadRequest.newBuilder().setThreadId(threadId).build()).getOrThrow() }.getOrNull()

    // Git

    suspend fun loadGit() {
        val status = runCatching { inaba.git(hostId).getStatus(Host.GetGitStatusRequest.newBuilder().setThreadId(threadId).build()).getOrThrow() }.getOrNull()
        if (status != git) git = status
    }

    /** A status the git screens just read or an action answered with, so the header shows it without reading again. */
    fun gitRead(status: Host.GitStatus) {
        if (status != git) git = status
    }

    /** The folder's local branches, to switch between; none when they could not be read. */
    suspend fun branches(): List<String> =
        runCatching { inaba.git(hostId).listBranches(Host.ListBranchesRequest.newBuilder().setThreadId(threadId).build()).getOrThrow().branchesList }.getOrDefault(emptyList())

    /** Switches the folder to another branch, saying why when git would not. */
    suspend fun checkout(branch: String) {
        try {
            inaba.git(hostId).checkout(Host.GitCheckoutRequest.newBuilder().setThreadId(threadId).setBranch(branch).build()).getOrThrow()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = describe(e)
        }
        loadGit()
    }

    fun providerName(id: String) = providers.find { it.id == id }?.displayName?.ifEmpty { null } ?: id

    /** An image the event stream left out, fetched once per message and place; a failed one is tried again next time. */
    suspend fun attachment(seq: Long, index: Int): Host.Attachment {
        val key = "$seq/$index"
        val got = fetched.getOrPut(key) {
            viewModelScope.async {
                threads.getAttachment(Host.GetAttachmentRequest.newBuilder().setThreadId(threadId).setSeq(seq).setIndex(index).build()).getOrThrow()
            }
        }
        return try {
            got.await()
        } catch (e: Exception) {
            if (e !is CancellationException || got.isCancelled) fetched.remove(key)
            throw e
        }
    }

    companion object {
        /** The scheme of the links the host's FindFileLinks writes, before the link's place in its list. */
        const val FILE_LINK = "inaba-file:"

        /** What the thread's own terminal, and a shell beside it, are kept under in terminals. */
        const val TERMINAL = "thread"
        fun shellKey(id: String) = "shell:$id"

        fun describe(e: Throwable): String = Problem.describe(e)
    }
}

/**
 * The thread's background work, or, from a host older than Thread.backgroundTasks that only counts its workflow agents,
 * those running in the log, which such a host cannot stop one by one (stop unspecified).
 */
internal fun backgroundTasks(thread: Host.Thread, log: ThreadLog): List<Host.BackgroundTask> {
    if (thread.backgroundTasksCount > 0 || thread.backgroundAgents == 0) return thread.backgroundTasksList
    return log.items.filter { it.hasTool() }.flatMap { i ->
        i.tool.agentsList.filter { !it.done && !it.stopped }.map { a ->
            Host.BackgroundTask.newBuilder().setToolCallId(i.tool.id).setAgentId(a.id).setWhat(a.label).setActivity(a.activity)
                .setKind(if (a.command) Host.BackgroundTask.Kind.KIND_COMMAND else Host.BackgroundTask.Kind.KIND_WORKFLOW_AGENT)
                .also { if (a.hasStartedAt()) it.setStartedAt(a.startedAt) }.build()
        }
    }
}
