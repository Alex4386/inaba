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

/// One thread. shortcut: its title and state only; the conversation (ThreadService.Subscribe) is yoke's next part,
/// and the App Store needs it before submission.
struct ThreadView: View {
    let host: Inaba_V1_Host
    let thread: Inaba_V1_Thread

    var body: some View {
        ContentUnavailableView {
            Label { ThreadTitle(thread: thread) } icon: { Image(systemName: "bubble.left.and.text.bubble.right") }
        } description: {
            VStack(spacing: 4) {
                Text("\(thread.provider) on \(host.name)")
                // A path reads left to right in every language.
                Text(verbatim: thread.cwd).font(.footnote.monospaced()).environment(\.layoutDirection, .leftToRight)
            }
        } actions: {
            ThreadStatusLabel(status: thread.status)
        }
        .navigationTitle(thread.title.isEmpty ? String(localized: "New thread") : thread.title)
        .navigationBarTitleDisplayMode(.inline)
    }
}
