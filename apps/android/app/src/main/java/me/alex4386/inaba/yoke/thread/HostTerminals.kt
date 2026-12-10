package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Terminal
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem

/**
 * The host's own terminals (its terminal module), as the web's sidebar lists them: read with the threads list, each
 * opened, renamed and closed from here. A host without the module answers unimplemented, which reads as off.
 * Inaba Yoke's HostTerminals.swift; kept by the host's workspace, whose scope its changes run in, so one outlives the screen that asked.
 */
class HostTerminals(private val inaba: Inaba, private val hostId: String, private val scope: CoroutineScope, private val threads: () -> List<Host.Thread>?) {
    private val client get() = inaba.hostTerminals(hostId)

    var list by mutableStateOf<List<Terminal.HostTerminal>>(emptyList())
        private set

    /** The terminal module is off, or not known to be on yet: no terminals, and none to open. */
    var off by mutableStateOf(true)
        private set
    var problem by mutableStateOf<String?>(null)

    /** The terminal whose thread to share it with is being picked. */
    var sharing by mutableStateOf<Terminal.HostTerminal?>(null)

    /** The host's threads a terminal can be shared with. */
    val shareable get() = shareable(threads())

    fun io(id: String) = TerminalIO.host(inaba, hostId, id)

    /** The terminals opened here, by id, each kept with what it drew until it is closed or the workspace goes. */
    val sessions = TerminalSessions<TerminalSession>(scope)

    suspend fun load() {
        try {
            val got = client.listHostTerminals(Terminal.ListHostTerminalsRequest.getDefaultInstance()).getOrThrow().terminalsList
            if (got != list) list = got
            off = false
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // The host being away is said elsewhere; the last list stays.
            if ((e as? ConnectException)?.code == Code.UNIMPLEMENTED) {
                off = true
                list = emptyList()
            }
        }
    }

    /** Starts a terminal in the host's home folder; null, with the problem said, when it could not. */
    suspend fun open(): Terminal.HostTerminal? = try {
        client.openHostTerminal(Terminal.OpenHostTerminalRequest.getDefaultInstance()).getOrThrow().also { load() }
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        problem = Problem.describe(e)
        null
    }

    /** An empty name goes back to the shell's title. */
    fun rename(t: Terminal.HostTerminal, name: String): Job = change { client.renameHostTerminal(Terminal.RenameHostTerminalRequest.newBuilder().setId(t.id).setName(name).build()).getOrThrow() }

    fun close(t: Terminal.HostTerminal): Job = change {
        sessions.close(t.id)
        client.closeHostTerminal(Terminal.CloseHostTerminalRequest.newBuilder().setId(t.id).build()).getOrThrow()
    }

    /**
     * Shares one's terminal with a thread's agent, or gives it back to the agent it is shared with; an empty thread stops
     * sharing. The host holds it to threads one may drive.
     */
    fun share(id: String, thread: String): Job = change { client.shareHostTerminal(Terminal.ShareHostTerminalRequest.newBuilder().setId(id).setThreadId(thread).build()).getOrThrow() }

    /** What its owner does to a terminal shared with thread. */
    fun shareActions(id: String, thread: String) = ShareActions(
        hold = { change { client.shareHostTerminal(Terminal.ShareHostTerminalRequest.newBuilder().setId(id).setHold(true).build()).getOrThrow() } },
        giveBack = { share(id, thread) },
        stop = { share(id, "") },
    )

    private fun change(call: suspend () -> Unit): Job = scope.launch {
        try {
            call()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = Problem.describe(e)
        }
        load()
    }
}
