import InabaClient
import SwiftUI

/// What a thread is doing, in a word and a colour.
struct ThreadStatusLabel: View {
    let status: Inaba_V1_ThreadStatus

    var body: some View {
        switch status {
        case .running: Label("Working", systemImage: "circle.fill").foregroundStyle(.blue)
        case .waiting: Label("Needs you", systemImage: "exclamationmark.circle.fill").foregroundStyle(.orange)
        default: Label("Idle", systemImage: "circle").foregroundStyle(.secondary)
        }
    }
}

/// One thread. shortcut: its title and state only; the conversation (ThreadService.Subscribe) is yoke's next part.
struct ThreadView: View {
    let host: Inaba_V1_Host
    let thread: Inaba_V1_Thread

    var body: some View {
        ContentUnavailableView {
            Label(thread.title.isEmpty ? "New thread" : thread.title, systemImage: "bubble.left.and.text.bubble.right")
        } description: {
            Text("\(thread.provider) on \(host.name)\n\(thread.cwd)")
        } actions: {
            ThreadStatusLabel(status: thread.status)
        }
        .navigationTitle(thread.title.isEmpty ? "New thread" : thread.title)
        .navigationBarTitleDisplayMode(.inline)
    }
}
