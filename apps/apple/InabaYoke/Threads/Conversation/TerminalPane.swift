import InabaAPI
import SwiftTerm
import SwiftUI

/// A terminal on the host: output streams in, and what is typed, and the screen's size, go back to it. A thread's
/// terminal (THREAD_MODE_TERMINAL, the web's terminal tab) or one of the host's own terminals.
// shortcut: a host terminal's seat is not taken or watched here (a thread's is), so a browser driving the same host
// terminal and yoke each set its size; take that seat as the thread's is.
struct TerminalPane: View {
    let io: TerminalIO
    /// Someone else drives: the screen follows, and nothing typed or sized goes to the process.
    var watching = false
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
            session.watching = watching
            self.session = session
            await session.run()
        }
        .onChange(of: watching) { _, now in session?.watching = now }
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
    /// Someone else drives: nothing goes to the process, and the keyboard stays down. Taking over gives the
    /// process this screen's size.
    @ObservationIgnored var watching = false {
        didSet {
            guard watching != oldValue else { return }
            if watching {
                queued.removeAll()
                view.resignFirstResponder()
            } else {
                // The screen drew the driver's size while watching; it takes its own again, and gives it to the process.
                if let size { view.getTerminal().resize(cols: size.cols, rows: size.rows) }
                if attached, !exited, let size { sent = size; enqueue(.size(cols: size.cols, rows: size.rows)) }
                view.becomeFirstResponder()
            }
        }
    }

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
        if !watching { view.becomeFirstResponder() }
        while !Task.isCancelled {
            // Each attach replays the recent output, so it starts from a clean screen.
            view.getTerminal().resetToInitialState()
            attached = false
            let now = (cols: view.getTerminal().cols, rows: view.getTerminal().rows)
            // A watcher gives no size, so one that takes over before output flows still gives the process its own.
            sent = watching ? nil : now
            var ended = false
            var cancel: () -> Void = {}
            do {
                // A watcher attaches with no size (0 by 0), so the process keeps the driver's.
                let stream = try watching ? io.attach(0, 0) : io.attach(now.cols, now.rows)
                cancel = stream.cancel
                for await chunk in stream.chunks {
                    switch chunk {
                    case .output(let out):
                        // A watcher draws at the driver's size, as each chunk says it, as the web's does.
                        if watching, out.cols > 0, out.rows > 0 { view.getTerminal().resize(cols: Int(out.cols), rows: Int(out.rows)) }
                        view.feed(byteArray: ArraySlice(out.data))
                        // Laid out again while attaching: the process takes the size as it is now.
                        if !attached, !watching, let size, sent.map({ $0 != size }) ?? true {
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
            // says so of it. Asking sizes the terminal, which a watcher does not do: to it, as to the web's, a clean
            // end is the exit.
            if ended, !watching { ended = await isGone() }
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
        guard !watching else { return }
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

/// The shell beside a thread's conversation, in a sheet: closing it leaves the shell running on the host, to come
/// back to with its recent output; More › End Terminal ends it there. One that exited starts again on Restart.
struct ShellSheet: View {
    let io: TerminalIO
    let watching: Bool
    let end: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var ending = false
    /// Counts starts, so Restart attaches anew, which starts the shell again.
    @State private var run = 0
    @State private var exited = false

    var body: some View {
        NavigationStack {
            TerminalPane(io: io, watching: watching) { exited = true }
                .id(run)
                .navigationTitle("Terminal")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { CloseButton { dismiss() } }
                    if exited {
                        ToolbarItem(placement: .primaryAction) {
                            Button("Restart", systemImage: "arrow.clockwise") { (exited, run) = (false, run + 1) }.disabled(watching)
                        }
                    }
                    ToolbarItem(placement: .primaryAction) {
                        Menu {
                            Button("End Terminal", systemImage: "xmark.circle", role: .destructive) { ending = true }.disabled(watching)
                        } label: {
                            Label("More", systemImage: "ellipsis")
                        }
                    }
                }
                .confirmationDialog("End this terminal?", isPresented: $ending, titleVisibility: .visible) {
                    Button("End Terminal", role: .destructive) { end(); dismiss() }
                } message: {
                    Text("Its shell and anything still running in it are ended.")
                }
        }
    }
}
