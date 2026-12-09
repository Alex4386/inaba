package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.structuralEqualityPolicy
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.LiveUpdates
import kotlin.math.min
import kotlin.math.pow

/**
 * One open thread: the thread as the host last said, kept current by its event stream, the conversation folded from
 * those events (ThreadLog), and what the person does to it. As Inaba Yoke's Conversation.swift and the web's useThread.
 */
class Conversation(private val app: YokeApp, val hostId: String, val threadId: String, private val clientId: String) : ViewModel() {
    private val inaba = app.inaba.value!!
    private val threads = inaba.threads(hostId)

    /** The thread as read and kept current by its events; null until the host is first read. */
    var thread by mutableStateOf<Host.Thread?>(null)
        private set

    /**
     * The thread without what each event of a running turn moves (where it is in its events, what it does this moment,
     * when it last changed, its usage), so what reads it is not drawn again at each event.
     */
    val steady by derivedStateOf(structuralEqualityPolicy()) {
        thread?.toBuilder()?.setLastSeq(0)?.setActivitySeq(0)?.setActivity("")?.clearUpdatedAt()?.clearUsage()?.build()
    }
    var log by mutableStateOf(ThreadLog())
        private set
    var blocks by mutableStateOf<List<Pair<String, ThreadLog.Block>>>(emptyList())
        private set

    /** The first event read: a thread opens at its last turns, and 1 means nothing is left above. */
    var first by mutableStateOf<Long?>(null)
        private set

    /** How far the log went when the thread was opened: the replay up to there is drawn a few times a second. */
    var opened by mutableLongStateOf(0L)
        private set

    /** How much of that replay has arrived, for the loading screen. */
    var received by mutableLongStateOf(0L)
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

    /** What went wrong with something the person did, said once. */
    var problem by mutableStateOf<String?>(null)
    var seat by mutableStateOf<Seat?>(null)
        private set
    var host by mutableStateOf<Server.Host?>(null)
        private set
    var me by mutableStateOf<Server.User?>(null)
        private set
    var project by mutableStateOf<Host.Project?>(null)
        private set
    var providers by mutableStateOf<List<Host.Provider>>(emptyList())
        private set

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

    /** A message on its way; compared by identity, as the same text may be sent twice. */
    class Sending(val text: String)

    val busy get() = steady?.let { it.status != Host.ThreadStatus.THREAD_STATUS_IDLE } ?: false
    val replaying get() = log.lastSeq < opened
    val moreAbove get() = (first ?: 1) > 1

    /** Watching another driver: the composer and answers are held. Before presence answers, the seat is taken as one's own. */
    val watching get() = seat?.mine == false

    private var lastSeq = 0L
    private var folded = mutableListOf<Host.Event>()
    private var buffer = mutableListOf<Host.Event>()
    private var flushJob: Job? = null
    private var readSeq = 0L
    private var since = mutableListOf<Host.Event>()
    private var readSoon: Job? = null
    private var reading = 0
    private var fresh = false
    private var asks = 0
    private var draftJob: Job? = null
    private var seenJob: Job? = null
    /** Try again pressed: the stream reconnects now, not after its backoff. */
    private val poke = Channel<Unit>(Channel.CONFLATED)
    private val attachments = HashMap<String, Deferred<Host.Attachment>>()

    /** Everything the thread follows while it is on screen; ends when the screen stops. */
    suspend fun run() = coroutineScope {
        // Read first, so the replay that follows is known as one and drawn in batches.
        refresh()
        launch { readUntilFresh() }
        launch { follow() }
        launch { heartbeats() }
        launch { host = runCatching { inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList }.getOrNull()?.find { it.id == hostId } }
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
        reading++
        try {
            take(threads.getThread(Host.GetThreadRequest.newBuilder().setThreadId(threadId).build()).getOrThrow())
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            loadError = describe(e)
            failures++
        } finally {
            reading--
        }
    }

    /** Reads the thread again until it is read, the wait growing. */
    private suspend fun readUntilFresh() {
        while (!fresh) {
            delay((min(1.5 * 2.0.pow(maxOf(failures, 1) - 1), 30.0) * 1000).toLong())
            if (!fresh) refresh()
        }
    }

    fun retry() {
        loadError = null
        streamError = null
        failures = 0
        poke.trySend(Unit)
        viewModelScope.launch { refresh() }
    }

    /** The thread as read, with the events applied since put back: a read may have left before they happened. */
    private fun take(got: Host.Thread) {
        if (got.lastSeq < readSeq) return
        readSeq = got.lastSeq
        since = since.filterTo(mutableListOf()) { it.seq > got.lastSeq }
        val now = ThreadMeta.withEvents(got, since)
        thread = now
        LiveUpdates.sync(app, hostId, now)
        fresh = true
        loadError = null
        failures = 0
        if (now.lastSeq > opened && lastSeq < now.lastSeq) opened = now.lastSeq
    }

    /** What events say about the thread; the rest is read once, a second after. */
    private fun onEvents(events: List<Host.Event>) {
        val news = events.filter { it.seq > (thread?.lastSeq ?: 0) && it.seq > readSeq }
        if (news.isEmpty()) return
        since += news
        thread?.let { thread = ThreadMeta.withEvents(it, news) }
        if (!ThreadMeta.needsRead(news) || readSoon != null) return
        readSoon = viewModelScope.launch {
            do delay(1000) while (reading > 0)
            readSoon = null
            refresh()
        }
    }

    // The stream

    /** Follows the event log, resuming after the last event seen whenever the stream breaks. */
    private suspend fun follow() {
        var wait = 1000L
        while (true) {
            val stream = threads.subscribe(emptyMap())
            try {
                stream.sendAndClose(Host.SubscribeRequest.newBuilder().setThreadId(threadId).setAfterSeq(lastSeq).setTail(300).build())
                for (e in stream.responseChannel()) {
                    receive(e)
                    wait = 1000
                    streamError = null
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                streamError = describe(e)
            } finally {
                stream.receiveClose()
                if (buffer.isNotEmpty()) flush()
            }
            // Longer while the host is away, as while it restarts.
            withTimeoutOrNull(wait) { poke.receive() }
            wait = minOf(wait * 2, 30_000)
        }
    }

    private fun receive(e: Host.Event) {
        if (first == null) first = e.seq
        lastSeq = e.seq
        buffer += e
        when {
            // Drawn as it comes over a slow link, a few times a second, so the conversation is there before all of it is.
            e.seq < opened -> {
                received = e.seq
                schedule(250)
            }
            e.seq == opened -> flush()
            else -> schedule(30)
        }
    }

    private fun schedule(ms: Long) {
        if (flushJob != null) return
        flushJob = viewModelScope.launch {
            delay(ms)
            flush()
        }
    }

    private fun flush() {
        flushJob?.cancel()
        flushJob = null
        val events = buffer
        if (events.isEmpty()) return
        buffer = mutableListOf()
        folded += events
        show(log.applying(events))
        onEvents(events)
    }

    private fun show(next: ThreadLog) {
        log = next
        blocks = ThreadLog.keyed(ThreadLog.blocks(next.items))
        markSeenSoon()
    }

    /** Older turns, read in when the reader nears the top. One read at a time. */
    fun loadOlder() {
        val from = first ?: return
        if (loadingOlder || from <= 1 || lastSeq < opened) return
        loadingOlder = true
        viewModelScope.launch {
            try {
                val got = threads.listEvents(Host.ListEventsRequest.newBuilder().setThreadId(threadId).setBeforeSeq(from).setLimit(1000).build()).getOrThrow().eventsList
                folded = (got + folded).toMutableList()
                first = got.firstOrNull()?.seq ?: 1
                if (got.isNotEmpty()) show(ThreadLog().applying(folded))
                olderError = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                olderError = describe(e)
            } finally {
                loadingOlder = false
            }
        }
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
            beat(take = false)
            delay(10_000)
        }
    }

    /** One heartbeat, asking for the seat when take; a free seat it is alone on, it takes, as a web tab does. */
    private suspend fun beat(take: Boolean, from: String = ""): Boolean {
        // An answer to a beat sent before the latest take is older than that one's, and would undo it.
        if (take) asks++
        val asked = asks
        val req = Server.HeartbeatRequest.newBuilder().setClientId(clientId).setHostId(hostId).setThreadId(threadId).setTake(take).setFrom(from).build()
        var r = runCatching { inaba.presence.heartbeat(req).getOrThrow() }.getOrNull() ?: return false
        if (!take && r.driver.isEmpty() && r.clientsCount == 0 && me?.stealth != true) {
            runCatching { inaba.presence.heartbeat(req.toBuilder().setTake(true).build()).getOrThrow() }.getOrNull()?.let { r = it }
        }
        if (asked == asks) seat = Seat.of(r, clientId, threadId, me?.id)
        return true
    }

    /** Takes the seat from whoever holds it, where that is allowed; says so when it could not. */
    fun takeControl(): Job = viewModelScope.launch {
        beat(take = true, from = seat?.driver ?: "")
        if (seat?.mine != true) problem = app.getString(R.string.take_failed)
    }

    override fun onCleared() {
        app.store.setDraft(threadId, draft)
        // The seat goes at once rather than when presence forgets this screen, as a web tab closing does.
        val presence = inaba.presence
        val req = Server.HeartbeatRequest.newBuilder().setClientId(clientId).setHostId(hostId).build()
        app.released = app.scope.launch { runCatching { presence.heartbeat(req) } }
    }

    // Acting on the thread

    /** Runs a change and reads the thread again, saying what went wrong; joined by a control that shows it under way. */
    private fun act(call: suspend () -> Unit): Job = viewModelScope.launch {
        try {
            call()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = describe(e)
        }
        refresh()
    }

    /** Sends a message, shown as on its way until the host has it; if it never gets there, it goes back to the composer. */
    fun send(text: String, interrupt: Boolean) {
        val s = Sending(text)
        sending = sending + s
        val before = thread?.activitySeq ?: 0
        viewModelScope.launch {
            try {
                threads.startTurn(Host.StartTurnRequest.newBuilder().setThreadId(threadId).setText(text).setInterrupt(interrupt).build()).getOrThrow()
                // The turn goes on in the status bar and on the lock screen once the app is left, as on iOS.
                steady?.let { LiveUpdates.start(app, hostId, threadId, it.title.ifEmpty { it.provider }, before) }
                // Kept until the read, so the message does not vanish before the host's copy is drawn.
                refresh()
                sending = sending - s
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                sending = sending - s
                problem = describe(e)
                draft = if (draft.isEmpty()) text else text + "\n\n" + draft
            }
        }
    }

    /** The app leaves the screen while the agent is at it: it goes on as a Live Update, timed from when its turn began. */
    fun carry() {
        val t = steady ?: return
        val since = log.items.filterIsInstance<ThreadLog.Item.Turn>().lastOrNull { it.endedAt == null }?.startedAt
        LiveUpdates.carry(app, thread ?: t, hostId, t.title.ifEmpty { t.provider }, since)
    }

    fun respond(requestId: String, optionId: String, content: com.google.protobuf.Struct? = null) = act {
        threads.respond(
            Host.RespondRequest.newBuilder().setThreadId(threadId).setRequestId(requestId).setOptionId(optionId)
                .apply { if (content != null) setContent(content) }.build(),
        ).getOrThrow()
    }

    fun interrupt(force: Boolean) = act { threads.interrupt(Host.InterruptRequest.newBuilder().setThreadId(threadId).setForce(force).build()).getOrThrow() }

    fun resumeQueue() = act { take(threads.resumeQueue(Host.ResumeQueueRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()) }

    fun backToChat() = act {
        take(threads.setMode(Host.SetModeRequest.newBuilder().setThreadId(threadId).setMode(Host.ThreadMode.THREAD_MODE_STRUCTURED).build()).getOrThrow())
    }

    fun update(change: Host.UpdateThreadRequest.Builder.() -> Unit) = act {
        take(threads.updateThread(Host.UpdateThreadRequest.newBuilder().setThreadId(threadId).apply(change).build()).getOrThrow())
    }

    /** Ends the thread: its process stops and it leaves the host. Calls done once it is gone. */
    fun end(done: () -> Unit) = viewModelScope.launch {
        try {
            threads.deleteThread(Host.DeleteThreadRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
            done()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = describe(e)
        }
    }

    fun providerName(id: String) = providers.find { it.id == id }?.displayName?.ifEmpty { null } ?: id

    /** An image the event stream left out, fetched once per message and place; a failed one is tried again next time. */
    suspend fun attachment(seq: Long, index: Int): Host.Attachment {
        val key = "$seq/$index"
        val got = attachments.getOrPut(key) {
            viewModelScope.async {
                threads.getAttachment(Host.GetAttachmentRequest.newBuilder().setThreadId(threadId).setSeq(seq).setIndex(index).build()).getOrThrow()
            }
        }
        return try {
            got.await()
        } catch (e: Exception) {
            if (e !is CancellationException || got.isCancelled) attachments.remove(key)
            throw e
        }
    }

    companion object {
        fun describe(e: Throwable): String = e.message ?: e.toString()
    }
}
