import InabaAPI
import InabaUI
import SwiftUI

// A terminal shared with a thread's agent: the banner over it, the thread picker, and a thread's banner for the host
// terminals shared with it. The web's terminal-share.tsx; Inaba Yoke for Android's ui/TerminalShare.kt.

/// What a shared terminal's owner does to its share: the host's calls for a host terminal or a thread's shell.
struct TerminalShareActions {
    /// Takes it back from the agent, keeping it shared.
    let hold: () -> Void
    /// Gives it back to the agent it is shared with.
    let giveBack: () -> Void
    let stop: () -> Void
}

/// Who has a terminal shared with an agent, for its banner: its agent acting, its agent between turns, or the person
/// who took it back. None while it is not shared, as a share that names no thread says.
enum TerminalShareMode {
    case agent, idle, person

    init?(_ share: Inaba_V1_TerminalShare?) {
        guard let share, !share.threadID.isEmpty else { return nil }
        switch share.holder {
        case .person: self = .person
        case .agent: self = .agent
        default: self = .idle
        }
    }
}

/// The threads a terminal can be shared with: ones whose agent holds a conversation, as the tools are its, the latest
/// first; not except.
func shareableThreads(_ threads: [Inaba_V1_Thread]?, except: String? = nil) -> [Inaba_V1_Thread] {
    Array((threads ?? []).filter { !$0.isArchived && $0.mode == .structured && $0.id != except }
        .sorted { $0.lastActive > $1.lastActive }.prefix(50))
}

/// Over a terminal shared with an agent: who has it, what the agent last did, and, for one who may, taking it back.
struct TerminalShareBanner: View {
    let share: Inaba_V1_TerminalShare
    let actions: TerminalShareActions?

    var body: some View {
        if let mode = TerminalShareMode(share) {
            let thread = share.threadTitle.isEmpty ? String(localized: "this thread") : share.threadTitle
            HStack {
                // Not a Label: it puts the icon on the first line, not beside a wrapped message's middle.
                HStack {
                    Image(systemName: mode == .person ? "hand.raised" : "sparkles")
                    VStack(alignment: .leading, spacing: 2) {
                        switch mode {
                        case .agent: Text("\(thread)'s agent has this terminal")
                        case .idle: Text("Shared with \(thread)'s agent")
                        case .person: Text("You have it back from \(thread)'s agent")
                        }
                        if mode != .person, !share.agentAction.isEmpty {
                            Text(verbatim: share.agentAction).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
                        }
                    }
                }
                .font(.footnote)
                .frame(maxWidth: .infinity, alignment: .leading)
                if let actions {
                    Menu {
                        if mode == .person {
                            Button("Give Back", systemImage: "sparkles", action: actions.giveBack)
                        } else {
                            Button("Take Back", systemImage: "hand.raised", action: actions.hold)
                        }
                        Button("Stop Sharing", systemImage: "xmark", role: .destructive, action: actions.stop)
                    } label: {
                        Text(mode == .person ? "Give Back" : "Take Back")
                    } primaryAction: {
                        mode == .person ? actions.giveBack() : actions.hold()
                    }
                    .buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.small)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glass(in: .rect(cornerRadius: 12))
            .padding(.horizontal)
            .padding(.top, 4)
        }
    }
}

/// Picks a thread on the host to share a terminal with: one whose agent holds a conversation. One someone else drives
/// is refused by the host, which says so.
struct ShareThreadPicker: View {
    let threads: [Inaba_V1_Thread]
    let pick: (String) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(threads, id: \.id) { t in
                        Button {
                            dismiss()
                            pick(t.id)
                        } label: {
                            Label { Text(verbatim: t.title.isEmpty ? t.provider : t.title).lineLimit(1) } icon: { Image(systemName: "sparkles") }
                        }
                    }
                } footer: {
                    Text(threads.isEmpty ? "This host has no thread with an agent to share it with."
                         : "Its agent can read this terminal, type into it and wait for output. You see what it does, and typing takes it back. People on that thread can watch it.")
                }
            }
            .navigationTitle("Share with a Thread's Agent")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel", role: .cancel) { dismiss() } } }
        }
    }
}

/// The host terminals shared with the thread's agent. They are their owners' own windows, outside the thread, so the
/// thread says they are there: their owner opens or stops one, anyone else watches it, drawn at its owner's size.
struct SharedTerminalsBanner: View {
    let conversation: Conversation
    @Environment(Session.self) private var session
    @State private var shared: [Inaba_V1_HostTerminal] = []
    @State private var open: Inaba_V1_HostTerminal?

    private var client: Inaba_V1_HostTerminalServiceClient { conversation.inaba.host(conversation.host.id).hostTerminals }

    var body: some View {
        // A stack, so it reads the list while it lists none.
        VStack(spacing: 0) { rows }
            // Again every few seconds while the thread is on screen; none from a host without the terminal module or
            // from before sharing.
            .task(id: conversation.id) {
                while !Task.isCancelled {
                    let r = await client.listHostTerminals(request: .with { $0.threadID = conversation.id })
                    let now = r.message?.terminals ?? []
                    if now != shared { shared = now }
                    try? await Task.sleep(for: .seconds(10))
                }
            }
    }

    private var rows: some View {
        ForEach(shared, id: \.id) { term in
            let name = HostTerminals.name(term)
            let mine = session.user?.id == term.share.ownerID
            let owner = conversation.workspace.people.first { $0.userID == term.share.ownerID }?.name
            HStack {
                HStack {
                    Image(systemName: "apple.terminal")
                    if mine {
                        Text("Your terminal “\(name)” is shared with this thread's agent")
                    } else if let owner {
                        Text("\(owner)'s terminal “\(name)” is shared with this thread's agent, open in their own window")
                    } else {
                        Text("Someone's terminal “\(name)” is shared with this thread's agent, open in their own window")
                    }
                }
                .font(.footnote)
                .frame(maxWidth: .infinity, alignment: .leading)
                if mine {
                    Menu {
                        Button("Stop Sharing", systemImage: "xmark", role: .destructive) { stop(term) }
                    } label: {
                        Text("Open")
                    } primaryAction: {
                        open = term
                    }
                    .buttonStyle(.bordered).buttonBorderShape(.capsule).controlSize(.small)
                } else {
                    Button("Watch") { open = term }.buttonStyle(.bordered).buttonBorderShape(.capsule).controlSize(.small)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glass(in: .rect(cornerRadius: 12))
            .padding(.horizontal)
            .padding(.top, 4)
            .sheet(item: Binding(get: { open.flatMap { $0.id == term.id ? Watched(terminal: $0, mine: mine) : nil } }, set: { if $0 == nil { open = nil } })) { w in
                WatchTerminalSheet(client: client, terminal: w.terminal, watching: !w.mine)
            }
        }
    }

    private func stop(_ term: Inaba_V1_HostTerminal) {
        Task {
            if let error = await client.shareHostTerminal(request: .with { $0.id = term.id }).error { conversation.problem = Problem.describe(error) }
            shared.removeAll { $0.id == term.id }
        }
    }

    struct Watched: Identifiable {
        let terminal: Inaba_V1_HostTerminal
        let mine: Bool
        var id: String { terminal.id }
    }
}

/// A host terminal shared with the thread, in a sheet: watched at its owner's size, which the pane draws and fits; or,
/// for its owner, used as on its own screen.
struct WatchTerminalSheet: View {
    let client: Inaba_V1_HostTerminalServiceClient
    let terminal: Inaba_V1_HostTerminal
    let watching: Bool
    @Environment(\.dismiss) private var dismiss
    @State private var ended = false

    var body: some View {
        NavigationStack {
            Group {
                if ended {
                    ContentUnavailableView("This terminal is no longer shared with the thread.", systemImage: "apple.terminal")
                } else {
                    TerminalPane(io: .host(client, terminal.id), watching: watching, onExit: { if watching { ended = true } })
                }
            }
            .navigationTitle(Text(verbatim: HostTerminals.name(terminal)))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CloseButton { dismiss() } } }
        }
        // As large as the system gives a sheet: on an iPad and a Mac, the owner's screen wants the room.
        .presentationSizing(.page)
    }
}
