import InabaAPI
import SwiftUI

/// The host's own terminals (its terminal module), as the web's sidebar lists them: read with the threads list, each
/// opened, renamed and closed from here. A host without the module answers unimplemented, which reads as off.
@MainActor @Observable
final class HostTerminals {
    let client: Inaba_V1_HostTerminalServiceClient
    private(set) var list: [Inaba_V1_HostTerminal] = []
    /// The terminal module is off, or not known to be on yet: no terminals, and none to open.
    private(set) var off = true
    var problem: String?
    /// The terminal whose thread to share it with is being picked.
    var sharing: Inaba_V1_HostTerminal?
    /// The host's threads, for one to share a terminal with.
    private let threads: () -> [Inaba_V1_Thread]?

    init(client: Inaba_V1_HostTerminalServiceClient, threads: @escaping () -> [Inaba_V1_Thread]?) { (self.client, self.threads) = (client, threads) }

    /// The threads a terminal can be shared with.
    var shareable: [Inaba_V1_Thread] { shareableThreads(threads()) }

    /// What a terminal is called: the name someone gave it, else the title its shell set, else its folder.
    static func name(_ t: Inaba_V1_HostTerminal) -> String { !t.name.isEmpty ? t.name : !t.title.isEmpty ? t.title : t.cwd }

    func load() async {
        let r = await client.listHostTerminals(request: .init())
        if let error = r.error {
            // The host being away is said elsewhere; the last list stays.
            if error.code == .unimplemented { (off, list) = (true, []) }
            return
        }
        (off, list) = (false, r.message?.terminals ?? [])
    }

    /// Starts a terminal in the host's home folder.
    func open() async -> Inaba_V1_HostTerminal? {
        let r = await client.openHostTerminal(request: .init())
        if let error = r.error { problem = Problem.describe(error); return nil }
        await load()
        return r.message
    }

    /// An empty name goes back to the shell's title.
    func rename(_ t: Inaba_V1_HostTerminal, _ name: String) async {
        var req = Inaba_V1_RenameHostTerminalRequest()
        (req.id, req.name) = (t.id, name)
        if let error = await client.renameHostTerminal(request: req).error { problem = Problem.describe(error) }
        await load()
    }

    /// Shares one's terminal with a thread's agent, or gives it back to the agent it is shared with; an empty thread
    /// stops sharing; hold takes it back. The host holds it to threads one may drive.
    func share(_ id: String, with thread: String, hold: Bool = false) async {
        if let error = await client.shareHostTerminal(request: .with { ($0.id, $0.threadID, $0.hold) = (id, thread, hold) }).error { problem = Problem.describe(error) }
        await load()
    }

    /// What its owner does to a terminal shared with thread.
    func shareActions(_ id: String, thread: String) -> TerminalShareActions {
        TerminalShareActions(hold: { Task { await self.share(id, with: "", hold: true) } },
                             giveBack: { Task { await self.share(id, with: thread) } },
                             stop: { Task { await self.share(id, with: "") } })
    }

    func close(_ t: Inaba_V1_HostTerminal) async {
        var req = Inaba_V1_CloseHostTerminalRequest()
        req.id = t.id
        if let error = await client.closeHostTerminal(request: req).error { problem = Problem.describe(error) }
        await load()
    }
}

/// A terminal's menu items: in its row's menu and its screen's.
struct HostTerminalMenu: View {
    let terminals: HostTerminals
    let terminal: Inaba_V1_HostTerminal
    let rename: () -> Void
    let close: () -> Void

    var body: some View {
        Button("Rename…", systemImage: "pencil", action: rename)
        if !terminal.name.isEmpty {
            Button("Use the Shell's Title", systemImage: "arrow.uturn.backward") { Task { await terminals.rename(terminal, "") } }
        }
        if !terminal.exited {
            Button("Share with Agent…", systemImage: "sparkles") { terminals.sharing = terminal }
        }
        if terminal.hasShare {
            Button("Stop Sharing", systemImage: "xmark") { Task { await terminals.share(terminal.id, with: "") } }
        }
        Button("Close Terminal", systemImage: "xmark", role: .destructive, action: close)
    }
}

/// Asks for a terminal's new name, and before ending one whose shell still runs; an exited one closes at once.
struct HostTerminalDialogs: ViewModifier {
    let terminals: HostTerminals
    @Binding var renaming: Inaba_V1_HostTerminal?
    @Binding var closing: Inaba_V1_HostTerminal?
    var onClosed: () -> Void = {}
    @State private var name = ""

    func body(content: Content) -> some View {
        content
            .alert("Rename Terminal", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } }), presenting: renaming) { t in
                TextField("Name", text: $name)
                Button("Rename") { Task { await terminals.rename(t, name.trimmingCharacters(in: .whitespacesAndNewlines)) } }
                Button("Cancel", role: .cancel) {}
            }
            .onChange(of: renaming) { _, t in if let t { name = HostTerminals.name(t) } }
            .confirmationDialog("Close this terminal?", isPresented: Binding(get: { closing.map { !$0.exited } ?? false }, set: { if !$0 { closing = nil } }),
                                titleVisibility: .visible, presenting: closing) { t in
                Button("Close Terminal", role: .destructive) { Task { await terminals.close(t); onClosed() } }
                Button("Keep", role: .cancel) {}
            } message: { _ in
                Text("Its shell and anything still running in it are ended.")
            }
            .onChange(of: closing) { _, t in
                guard let t, t.exited else { return }
                closing = nil
                Task { await terminals.close(t); onClosed() }
            }
            .sheet(isPresented: Binding(get: { terminals.sharing != nil }, set: { if !$0 { terminals.sharing = nil } })) {
                if let t = terminals.sharing { ShareThreadPicker(threads: terminals.shareable) { thread in Task { await terminals.share(t.id, with: thread) } } }
            }
            .alert("Something Went Wrong", isPresented: Binding(get: { terminals.problem != nil }, set: { if !$0 { terminals.problem = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(verbatim: terminals.problem ?? "")
            }
    }
}

/// One of the host's terminals, filling the screen. Leaving it leaves the shell running; coming back attaches again
/// and replays the recent output.
struct HostTerminalScreen: View {
    let terminals: HostTerminals
    let terminal: Inaba_V1_HostTerminal
    @Environment(\.dismiss) private var dismiss
    @State private var renaming: Inaba_V1_HostTerminal?
    @State private var closing: Inaba_V1_HostTerminal?

    /// As the list last read it: its name and whether it exited change while it is open.
    private var current: Inaba_V1_HostTerminal { terminals.list.first { $0.id == terminal.id } ?? terminal }

    var body: some View {
        TerminalPane(io: .host(terminals.client, terminal.id), onExit: {}, shareActions: { terminals.shareActions(terminal.id, thread: $0.threadID) })
            .navigationTitle(Text(verbatim: HostTerminals.name(current)))
            .navigationBarTitleDisplayMode(.inline)
            // Light on the terminal's dark screen, which the bar floats over.
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    Menu("More", systemImage: "ellipsis") {
                        HostTerminalMenu(terminals: terminals, terminal: current, rename: { renaming = current }, close: { closing = current })
                    }
                }
            }
            .modifier(HostTerminalDialogs(terminals: terminals, renaming: $renaming, closing: $closing, onClosed: { dismiss() }))
    }
}
