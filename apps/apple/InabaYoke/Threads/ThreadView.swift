import InabaAPI
import SwiftUI

/// What a thread is doing: a word, with the colour on its symbol only, so the word stays readable.
struct ThreadStatusLabel: View {
    let status: Inaba_V1_ThreadStatus

    var body: some View {
        switch status {
        case .running: label("Working", "circle.fill", .blue)
        case .waiting: label("Needs you", "exclamationmark.circle.fill", .orange)
        default: label("Idle", "circle", .secondary)
        }
    }

    /// A symbol and its word side by side, close as text sits, not spaced as a list row's icon is.
    private func label(_ text: LocalizedStringKey, _ symbol: String, _ tint: Color) -> some View {
        HStack(spacing: 4) {
            Image(systemName: symbol).foregroundStyle(tint).imageScale(.small)
            Text(text)
        }
        .accessibilityElement(children: .combine)
    }
}

/// A thread's title as it was given, or "New thread" in the reader's language before it has one.
struct ThreadTitle: View {
    let thread: Inaba_V1_Thread

    var body: some View {
        if thread.title.isEmpty { Text("New thread") } else { Text(verbatim: thread.title) }
    }
}

/// One thread: its conversation, followed live, and the composer to answer it, with its changes, files, git and
/// settings beside it (ConversationScreen). onOpen shows another thread (a fork, /clear's new one) and onEnded
/// leaves an ended one; without onOpen, the window opens it as if picked. parent is set when it is a side chat.
struct ThreadView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openThread) private var openThread
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    let thread: Inaba_V1_Thread
    var onOpen: ((String) -> Void)? = nil
    var onEnded: (() -> Void)? = nil
    var parent: OpenPanel? = nil
    @State private var conversation: Conversation?

    var body: some View {
        Group {
            if let conversation, conversation.id == thread.id {
                ConversationScreen(conversation: conversation, parent: parent).environment(conversation)
            } else {
                ProgressView()
            }
        }
        .task(id: thread.id) {
            let c = Conversation(host: host, thread: thread, workspace: workspace)
            let hostID = host.id
            c.open = { [onOpen, openThread] id in
                if let onOpen { onOpen(id) } else { openThread(hostID, id) }
            }
            // shortcut: without onEnded, an ended thread is only popped off a stack; on iPad it stays shown until another is picked.
            c.ended = { [onEnded, dismiss] in
                if let onEnded { onEnded() } else { dismiss() }
            }
            conversation = c
            LiveActivities.viewed(hostID: hostID, threadID: thread.id)
            await c.run()
            c.saveDraft()
        }
    }
}
