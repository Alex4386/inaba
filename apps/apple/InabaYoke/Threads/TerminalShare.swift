import InabaAPI
import InabaUI
import SwiftUI

// A thread's shell handed to that thread's agent; its banner is AgentBanner. Host terminals are never handed to an agent:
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
