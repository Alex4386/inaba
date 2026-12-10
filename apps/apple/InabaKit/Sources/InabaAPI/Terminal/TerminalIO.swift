import Connect
import Foundation
import InabaProto

/// How a terminal reaches its process on the host, as the web's TerminalIO (web/src/Terminal.tsx): a thread's
/// terminal, or one of the host's own. Each kind differs only in its requests; reading the stream and telling an
/// exited process apart are shared below.
public struct TerminalIO: Sendable {
    public enum Chunk: Sendable { case output(Inaba_V1_TerminalOutput), ended(ok: Bool) }
    public enum Sent: Sendable { case ok, gone, failed }
    /// Attaches at a size: the recent output, then output as it comes, and how the stream ended; and its cancel.
    public let attach: @Sendable (_ cols: Int, _ rows: Int) throws -> (chunks: AsyncStream<Chunk>, cancel: @Sendable () -> Void)
    public let write: @Sendable (Data) async -> Sent
    /// Sizing an exited terminal fails as a failed precondition: .gone.
    public let resize: @Sendable (_ cols: Int, _ rows: Int) async -> Sent

    public static func thread(_ terminals: Inaba_V1_TerminalServiceClient, _ id: String) -> TerminalIO {
        TerminalIO(attach: { cols, rows in
            var req = Inaba_V1_AttachRequest()
            (req.threadID, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            return try follow(terminals.attach(), req)
        }, write: { data in
            var req = Inaba_V1_WriteRequest()
            (req.threadID, req.data) = (id, data)
            return sent(await terminals.write(request: req).error)
        }, resize: { cols, rows in
            var req = Inaba_V1_ResizeRequest()
            (req.threadID, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            return sent(await terminals.resize(request: req).error)
        })
    }

    /// One of the shells beside a thread's conversation (the shell module), "" being the first: it starts on
    /// attaching, and again after it exits.
    public static func shell(_ shells: Inaba_V1_ShellServiceClient, thread: String, shell: String = "") -> TerminalIO {
        TerminalIO(attach: { cols, rows in
            var req = Inaba_V1_AttachShellRequest()
            (req.threadID, req.shellID, req.cols, req.rows) = (thread, shell, UInt32(cols), UInt32(rows))
            return try follow(shells.attachShell(), req)
        }, write: { data in
            var req = Inaba_V1_WriteShellRequest()
            (req.threadID, req.shellID, req.data) = (thread, shell, data)
            return sent(await shells.writeShell(request: req).error)
        }, resize: { cols, rows in
            var req = Inaba_V1_ResizeShellRequest()
            (req.threadID, req.shellID, req.cols, req.rows) = (thread, shell, UInt32(cols), UInt32(rows))
            return sent(await shells.resizeShell(request: req).error)
        })
    }

    public static func host(_ terminals: Inaba_V1_HostTerminalServiceClient, _ id: String) -> TerminalIO {
        TerminalIO(attach: { cols, rows in
            var req = Inaba_V1_AttachHostTerminalRequest()
            (req.id, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            // Not found ends it: a terminal watched while shared is refused once it no longer is, and that is its end.
            return try follow(terminals.attachHostTerminal(), req, notFoundEnds: true)
        }, write: { data in
            var req = Inaba_V1_WriteHostTerminalRequest()
            (req.id, req.data) = (id, data)
            return sent(await terminals.writeHostTerminal(request: req).error)
        }, resize: { cols, rows in
            var req = Inaba_V1_ResizeHostTerminalRequest()
            (req.id, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            return sent(await terminals.resizeHostTerminal(request: req).error)
        })
    }

    /// Sends the attach request and reads the stream as chunks, until it ends; with notFoundEnds, a not found is a
    /// clean end.
    private static func follow<Request>(_ stream: any ServerOnlyAsyncStreamInterface<Request, Inaba_V1_TerminalOutput>,
                                        _ req: Request, notFoundEnds: Bool = false) throws -> (chunks: AsyncStream<Chunk>, cancel: @Sendable () -> Void) {
        try stream.send(req)
        let chunks = AsyncStream<Chunk> { done in
            Task {
                for await r in stream.results() {
                    switch r {
                    case .message(let out): done.yield(.output(out))
                    case .complete(let code, let error, _):
                        let notFound = (error as? ConnectError)?.code == .notFound
                        done.yield(.ended(ok: code == .ok || notFoundEnds && notFound))
                    case .headers: break
                    }
                }
                done.finish()
            }
        }
        return (chunks, { stream.cancel() })
    }

    /// The Connect code is the error's: a response's own is read from the HTTP status, which says internal.
    private static func sent(_ error: ConnectError?) -> Sent {
        guard let error else { return .ok }
        return error.code == .failedPrecondition ? .gone : .failed
    }
}
