import InabaAPI
import InabaUI
import SwiftUI

// A thread's shell handed to that thread's agent, the banner over it. Host terminals are never handed to an agent:
// they are the person's own, outside any thread. The web's terminal-share.tsx; Inaba Yoke for Android's ui/TerminalShare.kt.

/// What the shell's driver does to its share: the host's calls.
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
