package me.alex4386.inaba.yoke.thread

import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.ResponseMessage
import com.connectrpc.ServerOnlyStreamInterface
import com.connectrpc.getOrThrow
import com.google.protobuf.ByteString
import inaba.v1.Host
import inaba.v1.Shell
import inaba.v1.Terminal
import kotlinx.coroutines.CancellationException
import me.alex4386.inaba.yoke.Inaba

/**
 * How a terminal reaches its process on the host, as InabaKit's TerminalIO.swift and the web's TerminalIO: a thread's
 * terminal, a shell beside a thread, or one of the host's own. Each kind differs only in its requests.
 */
class TerminalIO(
    /**
     * Attaches at a size (0 by 0 leaves the process its own): the recent output, then output as it comes, each chunk
     * handed to each. Whether the stream ended cleanly, which is how a process that exited ends it.
     */
    val attach: suspend (cols: Int, rows: Int, each: (Host.TerminalOutput) -> Unit) -> Boolean,
    val write: suspend (ByteArray) -> Sent,
    /** Sizing an exited terminal fails as a failed precondition: GONE. */
    val resize: suspend (cols: Int, rows: Int) -> Sent,
) {
    enum class Sent { OK, GONE, FAILED }

    companion object {
        fun thread(inaba: Inaba, hostId: String, id: String): TerminalIO {
            val terminals = inaba.terminals(hostId)
            return TerminalIO(
                attach = { cols, rows, each -> follow(terminals.attach(emptyMap()), Host.AttachRequest.newBuilder().setThreadId(id).setCols(cols).setRows(rows).build(), each) },
                write = { data -> sent { terminals.write(Host.WriteRequest.newBuilder().setThreadId(id).setData(ByteString.copyFrom(data)).build()) } },
                resize = { cols, rows -> sent { terminals.resize(Host.ResizeRequest.newBuilder().setThreadId(id).setCols(cols).setRows(rows).build()) } },
            )
        }

        /** One of the shells beside a thread's conversation (the shell module), "" being the first: it starts on attaching, and again after it exits. */
        fun shell(inaba: Inaba, hostId: String, thread: String, shell: String): TerminalIO {
            val shells = inaba.shells(hostId)
            return TerminalIO(
                attach = { cols, rows, each -> follow(shells.attachShell(emptyMap()), Shell.AttachShellRequest.newBuilder().setThreadId(thread).setShellId(shell).setCols(cols).setRows(rows).build(), each) },
                write = { data -> sent { shells.writeShell(Shell.WriteShellRequest.newBuilder().setThreadId(thread).setShellId(shell).setData(ByteString.copyFrom(data)).build()) } },
                resize = { cols, rows -> sent { shells.resizeShell(Shell.ResizeShellRequest.newBuilder().setThreadId(thread).setShellId(shell).setCols(cols).setRows(rows).build()) } },
            )
        }

        fun host(inaba: Inaba, hostId: String, id: String): TerminalIO {
            val terminals = inaba.hostTerminals(hostId)
            return TerminalIO(
                // Not found ends it: a terminal watched while shared is refused once it no longer is, and that is its end.
                attach = { cols, rows, each -> follow(terminals.attachHostTerminal(emptyMap()), Terminal.AttachHostTerminalRequest.newBuilder().setId(id).setCols(cols).setRows(rows).build(), each, notFoundEnds = true) },
                write = { data -> sent { terminals.writeHostTerminal(Terminal.WriteHostTerminalRequest.newBuilder().setId(id).setData(ByteString.copyFrom(data)).build()) } },
                resize = { cols, rows -> sent { terminals.resizeHostTerminal(Terminal.ResizeHostTerminalRequest.newBuilder().setId(id).setCols(cols).setRows(rows).build()) } },
            )
        }

        /** Sends the attach request and reads the stream until it ends; with notFoundEnds, a not found is a clean end. */
        private suspend fun <Q> follow(stream: ServerOnlyStreamInterface<Q, Host.TerminalOutput>, request: Q, each: (Host.TerminalOutput) -> Unit, notFoundEnds: Boolean = false): Boolean = try {
            stream.sendAndClose(request)
            for (out in stream.responseChannel()) each(out)
            true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            notFoundEnds && (e as? ConnectException)?.code == Code.NOT_FOUND
        } finally {
            stream.receiveClose()
        }

        private suspend fun <T> sent(call: suspend () -> ResponseMessage<T>): Sent = try {
            call().getOrThrow()
            Sent.OK
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if ((e as? ConnectException)?.code == Code.FAILED_PRECONDITION) Sent.GONE else Sent.FAILED
        }
    }
}
