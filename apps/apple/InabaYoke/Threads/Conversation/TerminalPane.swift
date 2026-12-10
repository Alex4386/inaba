import GameController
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
    /// Shared with a thread's agent, a banner over it says who has it, with what this gives one who may take it back.
    var shareActions: ((Inaba_V1_TerminalShare) -> TerminalShareActions?)? = nil
    /// Hears the share as the stream says it: whether it is shared, and who has it; nil for a host from before sharing.
    var onShare: ((Inaba_V1_TerminalShare?) -> Void)? = nil
    /// Made once the view is up, not in init: the screen is built again on every change to the thread, and each
    /// session made and thrown away would keep its terminal view alive.
    @State private var session: TerminalSession?
    @AppStorage(TerminalTheme.key) private var theme = TerminalTheme.global
    /// The app's: yoke follows the system, so Follow Global and System are alike here today.
    @Environment(\.colorScheme) private var scheme

    private var dark: Bool {
        switch theme {
        case .global: scheme == .dark
        case .system: UITraitCollection.current.userInterfaceStyle == .dark
        case .light: false
        case .dark: true
        }
    }

    var body: some View {
        ZStack {
            if let session { TerminalHost(view: session.view).ignoresSafeArea(.container, edges: .bottom) }
            // Until output flows, and after a break while it attaches again.
            if session?.attached != true { ProgressView().tint(dark ? .white : .black) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(dark ? TerminalSession.background : .white))
        .safeAreaInset(edge: .top) {
            if let share = session?.share { TerminalShareBanner(share: share, actions: shareActions?(share)) }
        }
        .onChange(of: session?.share) { _, now in onShare?(now) }
        .task {
            let session = session ?? TerminalSession(io: io, onExit: onExit)
            session.watching = watching
            session.paint(dark: dark)
            self.session = session
            await session.run()
        }
        .onChange(of: watching) { _, now in session?.watching = now }
        .onChange(of: dark) { _, now in session?.paint(dark: now) }
    }
}

/// The terminals' colors, in Settings: as the app is (the default), the system, or always light or dark, as the web's.
enum TerminalTheme: String, CaseIterable {
    case global, system, light, dark
    static let key = "terminalTheme"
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
    /// Whether it is shared with a thread's agent, and who has it, as the stream last said: one naming no thread is not
    /// shared; nil is a host from before sharing, or a terminal that cannot be shared.
    private(set) var share: Inaba_V1_TerminalShare?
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
        view = KeyboardTerminalView(frame: .zero, font: UIFont.monospacedSystemFont(ofSize: 13, weight: .regular))
        super.init()
        view.terminalDelegate = self
        paint(dark: true)
    }

    /// Light or dark: the background, the text, and the 16 ANSI colors, as the web's terminal has them. Dark is
    /// SwiftTerm's own palette; light has its own, as its yellow, cyan and white are unreadable on white.
    func paint(dark: Bool) {
        view.nativeBackgroundColor = dark ? Self.background : .white
        view.nativeForegroundColor = dark ? .white : UIColor(red: 0x1f / 255, green: 0x23 / 255, blue: 0x28 / 255, alpha: 1)
        view.installColors((dark ? Self.darkANSI : Self.lightANSI).map { hex in
            SwiftTerm.Color(red: UInt16((hex >> 16) & 0xff) * 257, green: UInt16((hex >> 8) & 0xff) * 257, blue: UInt16(hex & 0xff) * 257)
        })
    }

    /// SwiftTerm's default (Terminal.app's), which it keeps to itself.
    private static let darkANSI: [UInt32] = [0x000000, 0xc23621, 0x25bc24, 0xadad27, 0x492ee1, 0xd338d3, 0x33bbc8, 0xcbcccd,
                                             0x818383, 0xfc391f, 0x31e722, 0xeaec23, 0x5833ff, 0xf935f8, 0x14f0f0, 0xe9ebeb]
    /// The web's light terminal's (web/src/Terminal.tsx).
    private static let lightANSI: [UInt32] = [0x24292f, 0xcf222e, 0x116329, 0x7d4e00, 0x0969da, 0x8250df, 0x1b7c83, 0x6e7781,
                                              0x57606a, 0xa40e26, 0x1a7f37, 0x633c01, 0x218bff, 0xa475f9, 0x3192aa, 0x8c959f]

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
                        if out.hasShare, out.share != share { share = out.share }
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
                // Its share ends with it, though the stream may close before saying so.
                if share != nil { share = Inaba_V1_TerminalShare() }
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
                // Only keys that were lost are said: a size refused is no input.
                let ok: Bool
                switch next {
                case .data(let data): ok = await io.write(data) == .ok
                case .size(let cols, let rows):
                    _ = await io.resize(cols, rows)
                    ok = true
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

/// SwiftTerm's view, with a hardware keyboard's keys sent as the web's terminal sends them (TerminalKeys) where
/// SwiftTerm's own differ or lack them: the F keys (its F10 sends F9's, F12 nothing), Page Up and Down (it scrolls its
/// own screen), and the arrows, Home, End, Delete and Backspace with Shift, Option or Control held. Taken as key
/// commands, ahead of the system's text editing (Shift with an arrow selecting, Option with Delete deleting a word).
/// Its row of keys over the keyboard shows only when no hardware keyboard is attached, which has them all.
final class KeyboardTerminalView: SwiftTerm.TerminalView {
    private var keyRow: UIView?

    override init(frame: CGRect, font: UIFont?) {
        super.init(frame: frame, font: font)
        keyRow = inputAccessoryView
        showKeyRow()
        for name in [NSNotification.Name.GCKeyboardDidConnect, .GCKeyboardDidDisconnect] {
            NotificationCenter.default.addObserver(self, selector: #selector(showKeyRow), name: name, object: nil)
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    @objc private func showKeyRow() {
        inputAccessoryView = GCKeyboard.coalesced == nil ? keyRow : nil
        if isFirstResponder { reloadInputViews() }
    }

    private static let inputs: [(input: String, key: TerminalKeys.Key)] = [
        (UIKeyCommand.inputUpArrow, .up), (UIKeyCommand.inputDownArrow, .down), (UIKeyCommand.inputLeftArrow, .left),
        (UIKeyCommand.inputRightArrow, .right), (UIKeyCommand.inputHome, .home), (UIKeyCommand.inputEnd, .end),
        (UIKeyCommand.inputPageUp, .pageUp), (UIKeyCommand.inputPageDown, .pageDown), (UIKeyCommand.inputDelete, .delete), ("\u{8}", .backspace),
    ] + [UIKeyCommand.inputF1, UIKeyCommand.inputF2, UIKeyCommand.inputF3, UIKeyCommand.inputF4, UIKeyCommand.inputF5, UIKeyCommand.inputF6,
         UIKeyCommand.inputF7, UIKeyCommand.inputF8, UIKeyCommand.inputF9, UIKeyCommand.inputF10, UIKeyCommand.inputF11, UIKeyCommand.inputF12]
        .enumerated().map { (input: $1, key: TerminalKeys.Key.f($0 + 1)) }

    private static let commands: [UIKeyCommand] = KeyboardTerminalView.inputs.flatMap { input, key in
        (0..<8).compactMap { raw -> UIKeyCommand? in
            let m = TerminalKeys.Modifiers(rawValue: raw)
            // Alone, the arrows, Home, End, Delete and Backspace are SwiftTerm's, sent as the web sends them and
            // repeated while held; Backspace through its text input, which keeps an input method's text in step.
            if m.isEmpty, !KeyboardTerminalView.takenAlone(key) { return nil }
            guard TerminalKeys.bytes(key, m, applicationCursor: false) != nil else { return nil }
            var flags: UIKeyModifierFlags = []
            if m.contains(.shift) { flags.insert(.shift) }
            if m.contains(.alt) { flags.insert(.alternate) }
            if m.contains(.control) { flags.insert(.control) }
            let command = UIKeyCommand(input: input, modifierFlags: flags, action: #selector(KeyboardTerminalView.pressed(_:)))
            command.wantsPriorityOverSystemBehavior = true
            return command
        }
    }

    private static func takenAlone(_ key: TerminalKeys.Key) -> Bool {
        if case .f = key { return true }
        return key == .pageUp || key == .pageDown
    }

    /// Not while an input method composes: its keys are its own, the arrows picking a candidate.
    override var keyCommands: [UIKeyCommand]? { markedTextRange == nil ? Self.commands : nil }

    @objc private func pressed(_ command: UIKeyCommand) {
        guard let key = Self.inputs.first(where: { $0.input == command.input })?.key else { return }
        let f = command.modifierFlags
        var m: TerminalKeys.Modifiers = []
        if f.contains(.shift) { m.insert(.shift) }
        if f.contains(.alternate) { m.insert(.alt) }
        if f.contains(.control) { m.insert(.control) }
        if let bytes = TerminalKeys.bytes(key, m, applicationCursor: getTerminal().applicationCursor) { send(bytes) }
    }
}

/// The shell beside a thread's conversation, in a sheet: closing it leaves the shell running on the host, to come
/// back to with its recent output; More › End Terminal ends it there. One that exited starts again on Restart.
struct ShellSheet: View {
    let io: TerminalIO
    let watching: Bool
    let end: () -> Void
    /// Hands the shell to a thread's agent; nil where it cannot be.
    var sharing: Sharing? = nil
    @Environment(\.dismiss) private var dismiss
    @State private var ending = false
    /// Whether it is handed to an agent, as its stream says; nil for a host from before sharing.
    @State private var share: Inaba_V1_TerminalShare?
    @State private var picking = false
    /// Counts starts, so Restart attaches anew, which starts the shell again.
    @State private var run = 0
    @State private var exited = false

    var body: some View {
        NavigationStack {
            TerminalPane(io: io, watching: watching, onExit: { exited = true },
                         shareActions: { share in watching ? nil : sharing?.actions(share) }, onShare: { share = $0 })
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
                            // Only the driver hands it over or takes it back, as the host holds it to.
                            if let sharing, let share, !watching, !exited {
                                if share.threadID.isEmpty {
                                    Button("Hand to This Thread's Agent", systemImage: "sparkles") { sharing.call(sharing.thread, false) }
                                    Button("Hand to Another Thread's Agent…", systemImage: "sparkles") { picking = true }
                                } else {
                                    let actions = sharing.actions(share)
                                    if share.holder == .person {
                                        Button("Give Back", systemImage: "sparkles", action: actions.giveBack)
                                    } else {
                                        Button("Take Back", systemImage: "hand.raised", action: actions.hold)
                                    }
                                    Button("Stop Sharing", systemImage: "xmark", action: actions.stop)
                                }
                                Divider()
                            }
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
                .sheet(isPresented: $picking) {
                    if let sharing { ShareThreadPicker(threads: sharing.threads) { sharing.call($0, false) } }
                }
        }
    }

    /// How a shell is handed to a thread's agent: the host's call, with the agent's thread (empty stops sharing) and
    /// whether the person takes it back; the shell's own thread; and the threads it can go to.
    struct Sharing {
        let thread: String
        let threads: [Inaba_V1_Thread]
        let call: (_ agentThread: String, _ hold: Bool) -> Void

        func actions(_ share: Inaba_V1_TerminalShare) -> TerminalShareActions {
            TerminalShareActions(hold: { call("", true) }, giveBack: { call(share.threadID.isEmpty ? thread : share.threadID, false) }, stop: { call("", false) })
        }
    }
}
