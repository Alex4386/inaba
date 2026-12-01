import InabaAPI
import SwiftTerm
import SwiftUI

/// How a terminal reaches its process on the host, as the web's TerminalIO: a thread's terminal, or one of the host's.
struct TerminalIO {
    enum Chunk { case output(Inaba_V1_TerminalOutput), ended(ok: Bool) }
    enum Sent { case ok, gone, failed }
    /// Attaches at a size: the recent output, then output as it comes, and how the stream ended; and its cancel.
    let attach: (_ cols: Int, _ rows: Int) throws -> (chunks: AsyncStream<Chunk>, cancel: () -> Void)
    let write: (Data) async -> Sent
    /// Sizing an exited terminal fails as a failed precondition: .gone. (The Connect code is the error's: a
    /// response's own is read from the HTTP status, which says internal.)
    let resize: (_ cols: Int, _ rows: Int) async -> Sent

    static func thread(_ terminals: Inaba_V1_TerminalServiceClient, _ id: String) -> TerminalIO {
        TerminalIO(attach: { cols, rows in
            let stream = terminals.attach()
            var req = Inaba_V1_AttachRequest()
            (req.threadID, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            try stream.send(req)
            return (AsyncStream { done in
                Task {
                    for await r in stream.results() {
                        switch r {
                        case .message(let out): done.yield(.output(out))
                        case .complete(let code, _, _): done.yield(.ended(ok: code == .ok))
                        case .headers: break
                        }
                    }
                    done.finish()
                }
            }, stream.cancel)
        }, write: { data in
            var req = Inaba_V1_WriteRequest()
            (req.threadID, req.data) = (id, data)
            let code = await terminals.write(request: req).error?.code
            return code == nil ? .ok : code == .failedPrecondition ? .gone : .failed
        }, resize: { cols, rows in
            var req = Inaba_V1_ResizeRequest()
            (req.threadID, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            let code = await terminals.resize(request: req).error?.code
            return code == nil ? .ok : code == .failedPrecondition ? .gone : .failed
        })
    }

    static func host(_ terminals: Inaba_V1_HostTerminalServiceClient, _ id: String) -> TerminalIO {
        TerminalIO(attach: { cols, rows in
            let stream = terminals.attachHostTerminal()
            var req = Inaba_V1_AttachHostTerminalRequest()
            (req.id, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            try stream.send(req)
            return (AsyncStream { done in
                Task {
                    for await r in stream.results() {
                        switch r {
                        case .message(let out): done.yield(.output(out))
                        case .complete(let code, _, _): done.yield(.ended(ok: code == .ok))
                        case .headers: break
                        }
                    }
                    done.finish()
                }
            }, stream.cancel)
        }, write: { data in
            var req = Inaba_V1_WriteHostTerminalRequest()
            (req.id, req.data) = (id, data)
            let code = await terminals.writeHostTerminal(request: req).error?.code
            return code == nil ? .ok : code == .failedPrecondition ? .gone : .failed
        }, resize: { cols, rows in
            var req = Inaba_V1_ResizeHostTerminalRequest()
            (req.id, req.cols, req.rows) = (id, UInt32(cols), UInt32(rows))
            let code = await terminals.resizeHostTerminal(request: req).error?.code
            return code == nil ? .ok : code == .failedPrecondition ? .gone : .failed
        })
    }
}

/// A terminal on the host: output streams in, and what is typed, and the screen's size, go back to it. A thread's
/// terminal (THREAD_MODE_TERMINAL, the web's terminal tab) or one of the host's own terminals.
// shortcut: yoke always drives (sizes and types), as its composer does; the web's driver seat is not taken or
// watched here, so a browser driving the same terminal and yoke each set the size. Take the seat once yoke has seats.
struct TerminalPane: View {
    let io: TerminalIO
    let onExit: () -> Void
    /// Made once the view is up, not in init: the screen is built again on every change to the thread, and each
    /// session made and thrown away would keep its terminal view alive.
    @State private var session: TerminalSession?

    var body: some View {
        ZStack {
            if let session { TerminalHost(view: session.view).ignoresSafeArea(.container, edges: .bottom) }
            // Until output flows, and after a break while it attaches again.
            if session?.attached != true { ProgressView().tint(.white) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(TerminalSession.background))
        .task {
            let session = session ?? TerminalSession(io: io, onExit: onExit)
            self.session = session
            await session.run()
        }
    }
}

/// SwiftTerm's view, made once by the session so attaching again keeps it, ending above the keyboard: SwiftTerm
/// sizes itself to its frame and does not mind the keyboard, so the rows hidden under it would count.
private struct TerminalHost: UIViewRepresentable {
    let view: SwiftTerm.TerminalView

    func makeUIView(context: Context) -> UIView {
        let box = UIView()
        view.translatesAutoresizingMaskIntoConstraints = false
        box.addSubview(view)
        NSLayoutConstraint.activate([
            view.leadingAnchor.constraint(equalTo: box.leadingAnchor),
            view.trailingAnchor.constraint(equalTo: box.trailingAnchor),
            view.topAnchor.constraint(equalTo: box.topAnchor),
            view.bottomAnchor.constraint(equalTo: box.keyboardLayoutGuide.topAnchor),
        ])
        return box
    }

    func updateUIView(_ box: UIView, context: Context) {}

    /// The view's display link keeps it alive until it is closed.
    static func dismantleUIView(_ box: UIView, coordinator: ()) {
        for case let view as SwiftTerm.TerminalView in box.subviews { view.updateUiClosed() }
    }
}

/// One attachment to a terminal and its view: attaches, follows the output, attaches again after a break,
/// and sends keys and sizes in the order made.
@MainActor @Observable
final class TerminalSession: NSObject, TerminalViewDelegate {
    /// The web's terminal background, so the two look alike.
    static let background = UIColor(red: 0x0b / 255, green: 0x0b / 255, blue: 0x0d / 255, alpha: 1)

    @ObservationIgnored let view: SwiftTerm.TerminalView
    private(set) var attached = false
    @ObservationIgnored private let io: TerminalIO
    @ObservationIgnored private let onExit: () -> Void

    /// What waits to go: keys typed together go as one write, so a slow link costs a round trip per burst.
    private enum Call { case data(Data), size(cols: Int, rows: Int) }
    @ObservationIgnored private var queued: [Call] = []
    @ObservationIgnored private var sending = false
    /// When input last failed, so a burst of lost keys leaves one marker rather than one each.
    @ObservationIgnored private var failed = Date.distantPast
    /// The process is gone: what is typed after has nowhere to go.
    @ObservationIgnored private var exited = false
    /// The screen's size as last laid out, and the size the process was last given.
    @ObservationIgnored private var size: (cols: Int, rows: Int)?
    @ObservationIgnored private var sent: (cols: Int, rows: Int)?

    init(io: TerminalIO, onExit: @escaping () -> Void) {
        (self.io, self.onExit) = (io, onExit)
        view = SwiftTerm.TerminalView(frame: .zero, font: UIFont.monospacedSystemFont(ofSize: 13, weight: .regular))
        super.init()
        view.nativeBackgroundColor = Self.background
        view.nativeForegroundColor = .white
        view.terminalDelegate = self
    }

    /// Follows the terminal until the process exits or the view goes, attaching again after each break.
    func run() async {
        var wait = 1.0
        // A view not on screen and laid out has no size to give (SwiftTerm says 2 by 1 until then): the program
        // starts at the width it is seen at. And only a view in a window takes the keyboard.
        while view.window == nil || view.bounds.width == 0, !Task.isCancelled { try? await Task.sleep(for: .milliseconds(50)) }
        view.becomeFirstResponder()
        while !Task.isCancelled {
            // Each attach replays the recent output, so it starts from a clean screen.
            view.getTerminal().resetToInitialState()
            attached = false
            let now = (cols: view.getTerminal().cols, rows: view.getTerminal().rows)
            sent = now
            var ended = false
            var cancel: () -> Void = {}
            do {
                let stream = try io.attach(now.cols, now.rows)
                cancel = stream.cancel
                for await chunk in stream.chunks {
                    switch chunk {
                    case .output(let out):
                        view.feed(byteArray: ArraySlice(out.data))
                        // Laid out again while attaching: the process takes the size as it is now.
                        if !attached, let size, sent.map({ $0 != size }) ?? true {
                            sent = size
                            enqueue(.size(cols: size.cols, rows: size.rows))
                        }
                        (attached, wait) = (true, 1)
                    case .ended(let ok):
                        ended = ok
                    }
                }
            } catch {}
            cancel()
            if Task.isCancelled { return }
            // A stream can also end cleanly when only the connection went; the process is gone only if the host
            // says so of it.
            if ended { ended = await isGone() }
            if ended {
                (attached, exited) = (true, true)
                view.feed(text: "\r\n\u{1b}[2m[\(String(localized: "The process exited."))]\u{1b}[0m\r\n")
                onExit()
                return
            }
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
    }

    /// Whether the process has exited: sizing an exited terminal fails as a failed precondition.
    private func isGone() async -> Bool {
        await io.resize(view.getTerminal().cols, view.getTerminal().rows) == .gone
    }

    private func enqueue(_ call: Call) {
        switch (queued.last, call) {
        case (.data(let a), .data(let b)): queued[queued.count - 1] = .data(a + b)
        case (.size, .size): queued[queued.count - 1] = call
        default: queued.append(call)
        }
        guard !sending else { return }
        sending = true
        Task {
            while !queued.isEmpty {
                let next = queued.removeFirst()
                let ok: Bool
                switch next {
                case .data(let data): ok = await io.write(data) == .ok
                case .size(let cols, let rows): ok = await io.resize(cols, rows) == .ok
                }
                if !ok, Date.now.timeIntervalSince(failed) > 2 {
                    failed = .now
                    view.feed(text: "\r\n\u{1b}[2m[\(String(localized: "Input not sent."))]\u{1b}[0m\r\n")
                }
            }
            sending = false
        }
    }

    // MARK: TerminalViewDelegate

    func send(source: SwiftTerm.TerminalView, data: ArraySlice<UInt8>) {
        guard !exited else { return }
        enqueue(.data(Data(data)))
    }

    func sizeChanged(source: SwiftTerm.TerminalView, newCols: Int, newRows: Int) {
        guard newCols > 0, newRows > 0 else { return }
        size = (newCols, newRows)
        // While attaching the size goes once output flows; after the exit, nowhere.
        guard attached, !exited else { return }
        sent = (newCols, newRows)
        enqueue(.size(cols: newCols, rows: newRows))
    }

    func requestOpenLink(source: SwiftTerm.TerminalView, link: String, params: [String: String]) {
        if let url = URL(string: link), url.scheme == "http" || url.scheme == "https" { UIApplication.shared.open(url) }
    }

    /// What the program copies (OSC 52), as a terminal app on the Mac would.
    func clipboardCopy(source: SwiftTerm.TerminalView, content: Data) {
        if let text = String(data: content, encoding: .utf8) { UIPasteboard.general.string = text }
    }

    func setTerminalTitle(source: SwiftTerm.TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: SwiftTerm.TerminalView, directory: String?) {}
    func scrolled(source: SwiftTerm.TerminalView, position: Double) {}
    func rangeChanged(source: SwiftTerm.TerminalView, startY: Int, endY: Int) {}
}
