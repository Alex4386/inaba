import InabaAPI
import SwiftUI
import UIKit

/// What shows beside the conversation: an inspector column on iPad and the Mac, a sheet on iPhone.
enum Panel: Hashable {
    /// The changes of the folder: uncommitted with both empty, or one turn's.
    case changes(from: String, to: String)
    case git
    case files
    case info
}

/// Opens a panel beside the conversation, from anywhere in it.
struct OpenPanel {
    var go: (Panel) -> Void = { _ in }
    func callAsFunction(_ panel: Panel) { go(panel) }
}

extension EnvironmentValues {
    @Entry var openPanel = OpenPanel()
}

/// The thread's menu: what to look at beside it, pinning, archiving, snoozing, renaming, settings, forking,
/// copying its ids, and ending it.
struct ThreadMenu: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.openPanel) private var openPanel
    @Binding var renaming: Bool
    @Binding var ending: Bool
    @Binding var settings: Bool

    var body: some View {
        let thread = conversation.thread
        let pinned = !(thread.labels["pinned"] ?? "").isEmpty
        let archived = !(thread.labels["archived"] ?? "").isEmpty
        Section {
            Button("Where It Runs", systemImage: "info.circle") { openPanel(.info) }
            if conversation.git?.repository == true {
                Button("Git", systemImage: "arrow.triangle.branch") { openPanel(.git) }
            }
            if conversation.filesModule {
                Button("Files", systemImage: "folder") { openPanel(.files) }
            }
        }
        Section {
            Button(pinned ? "Unpin" : "Pin to Top", systemImage: pinned ? "pin.slash" : "pin") {
                Task { _ = await conversation.update { $0.pinned = !pinned } }
            }
            Button(archived ? "Unarchive" : "Archive", systemImage: archived ? "archivebox.fill" : "archivebox") {
                Task { _ = await conversation.update { $0.archived = !archived } }
            }
            snooze
        }
        Section {
            Button("Rename…", systemImage: "pencil") { renaming = true }
            Button("Thread Settings…", systemImage: "gearshape") { settings = true }
            Button("Fork Thread", systemImage: "arrow.triangle.branch") {
                Task { await conversation.fork(at: thread.lastSeq) }
            }
            .disabled(conversation.working)
            Menu("Copy", systemImage: "doc.on.doc") {
                Button("Thread ID") { UIPasteboard.general.string = thread.id }
                Button("Folder Path") { UIPasteboard.general.string = thread.cwd }
                if !thread.nativeSessionID.isEmpty {
                    Button("Agent's Session ID") { UIPasteboard.general.string = thread.nativeSessionID }
                }
            }
        }
        Section {
            Button("End Thread", systemImage: "trash", role: .destructive) { ending = true }
        }
    }

    @ViewBuilder private var snooze: some View {
        if let own = conversation.snooze(.thread, conversation.id) {
            Button {
                Task { await conversation.clearSnooze() }
            } label: {
                Label {
                    if own.hasUntil { Text("Unsnooze (until \(own.until.date.formatted(date: .abbreviated, time: .shortened)))") } else { Text("Unsnooze") }
                } icon: {
                    Image(systemName: "bell")
                }
            }
        } else if !conversation.thread.projectID.isEmpty, conversation.snooze(.project, conversation.thread.projectID) != nil {
            Button("Muted by Project", systemImage: "bell.slash") {}.disabled(true)
        } else {
            Menu("Snooze Notifications", systemImage: "bell.slash") {
                Button("For 1 Hour") { snooze(Date.now.addingTimeInterval(3600)) }
                Button("Until Tomorrow 09:00") {
                    let cal = Calendar.current
                    snooze(cal.date(bySettingHour: 9, minute: 0, second: 0, of: cal.date(byAdding: .day, value: 1, to: .now) ?? .now))
                }
                Button("For 1 Week") { snooze(Calendar.current.date(byAdding: .day, value: 7, to: .now)) }
                Button("Until I Unsnooze") { snooze(nil) }
            }
        }
    }

    private func snooze(_ until: Date?) {
        Task { await conversation.setSnooze(until: until) }
    }
}

/// Renaming: an alert with the name to change.
struct RenameAlert: ViewModifier {
    @Environment(Conversation.self) private var conversation
    @Binding var isPresented: Bool
    @State private var name = ""

    func body(content: Content) -> some View {
        content
            .alert("Rename Thread", isPresented: $isPresented) {
                TextField("Name", text: $name)
                Button("Cancel", role: .cancel) {}
                Button("Rename") {
                    let title = name.trimmingCharacters(in: .whitespacesAndNewlines)
                    Task { _ = await conversation.update { $0.title = title } }
                }
            }
            .onChange(of: isPresented) { _, open in if open { name = conversation.name } }
    }
}
