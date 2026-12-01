import InabaAPI
import SwiftUI
import UIKit

/// What can be done to a thread, the same wherever it is listed: swiping, and its context menu.
struct ThreadActions: ViewModifier {
    let workspace: HostWorkspace
    let thread: Inaba_V1_Thread
    /// The thread is on screen: it reads as read, and marking it unread would not last.
    var shown = false
    /// Goes to a thread, as to a fork once made.
    let onOpen: (String) -> Void
    /// Starts another thread in a project.
    var onNewThread: ((String) -> Void)?

    private var unread: Bool { !shown && thread.isUnread(marks: workspace.marks) }

    func body(content: Content) -> some View {
        content
            .swipeActions(edge: .leading) {
                if unread {
                    Button("Read", systemImage: "envelope.open") { Task { await workspace.markSeen(thread) } }.tint(.blue)
                } else if !shown, thread.activitySeq > 0 {
                    Button("Unread", systemImage: "envelope.badge") { workspace.markUnread(thread) }.tint(.blue)
                }
                Button(thread.isPinned ? "Unpin" : "Pin", systemImage: thread.isPinned ? "pin.slash" : "pin") {
                    Task { await workspace.setPinned(thread, !thread.isPinned) }
                }
                .tint(.yellow)
            }
            .swipeActions(edge: .trailing) {
                // Not the destructive role: that takes the row away before the end is confirmed.
                Button("End", systemImage: "trash") { workspace.ending = thread }.tint(.red)
                Button(thread.isArchived ? "Unarchive" : "Archive", systemImage: thread.isArchived ? "tray.and.arrow.up" : "archivebox") {
                    Task { await workspace.setArchived(thread, !thread.isArchived) }
                }
                .tint(.purple)
            }
            .contextMenu { ThreadRowMenu(workspace: workspace, thread: thread, unread: unread, shown: shown, onOpen: onOpen, onNewThread: onNewThread) }
    }
}

/// A thread's menu.
struct ThreadRowMenu: View {
    let workspace: HostWorkspace
    let thread: Inaba_V1_Thread
    let unread: Bool
    let shown: Bool
    let onOpen: (String) -> Void
    var onNewThread: ((String) -> Void)?

    var body: some View {
        if let onNewThread, workspace.project(thread.projectID) != nil {
            Button("New Thread", systemImage: "square.and.pencil") { onNewThread(thread.projectID) }
        }
        Button(thread.isPinned ? "Unpin" : "Pin to Top", systemImage: thread.isPinned ? "pin.slash" : "pin") {
            Task { await workspace.setPinned(thread, !thread.isPinned) }
        }
        Button(thread.isArchived ? "Unarchive" : "Archive", systemImage: thread.isArchived ? "tray.and.arrow.up" : "archivebox") {
            Task { await workspace.setArchived(thread, !thread.isArchived) }
        }
        SnoozeMenu(own: workspace.snoozes.thread(thread.id), byProject: thread.projectID.isEmpty ? nil : workspace.snoozes.project(thread.projectID),
                   set: { p in Task { await workspace.snooze(.thread, thread.id, p) } },
                   clear: { Task { await workspace.unsnooze(.thread, thread.id) } })
        if !shown, !unread, thread.activitySeq > 0 {
            Button("Mark as Unread", systemImage: "envelope.badge") { workspace.markUnread(thread) }
        }
        Divider()
        Button("Rename…", systemImage: "pencil") { workspace.renaming = thread }
        Button("Fork", systemImage: "arrow.triangle.branch") {
            Task { if let f = await workspace.fork(thread) { onOpen(f.id) } }
        }
        .disabled(thread.isWorking || workspace.forking)
        Menu("Copy", systemImage: "doc.on.doc") {
            Button("Thread ID") { UIPasteboard.general.string = thread.id }
            Button("Folder Path") { UIPasteboard.general.string = thread.cwd }
            if !thread.nativeSessionID.isEmpty {
                Button("Agent's Session ID") { UIPasteboard.general.string = thread.nativeSessionID }
            }
        }
        Divider()
        Button("End Thread…", systemImage: "trash", role: .destructive) { workspace.ending = thread }
    }
}

/// Snoozing a thread or project: the presets, or unsnoozing what is snoozed.
struct SnoozeMenu: View {
    let own: Muted?
    var byProject: Muted?
    let set: (SnoozePreset) -> Void
    let clear: () -> Void

    var body: some View {
        if let own {
            Button(action: clear) {
                if let until = own.until {
                    Label("Unmute (until \(wakeTime(until)))", systemImage: "bell")
                } else {
                    Label("Unmute", systemImage: "bell")
                }
            }
        } else if byProject != nil {
            Button("Muted by Project", systemImage: "bell.slash") {}.disabled(true)
        } else {
            Menu("Mute", systemImage: "bell.slash") {
                Button("For 1 Hour") { set(.hour) }
                Button("Until Tomorrow 9:00") { set(.tomorrow) }
                Button("For 1 Week") { set(.week) }
                Button("Until I Unmute") { set(.forever) }
            }
        }
    }
}

/// A project's menu.
struct ProjectMenu: View {
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    let project: Inaba_V1_Project
    let onNewThread: () -> Void
    /// Lists all its threads; absent on that list.
    var onThreads: (() -> Void)?
    var onSettings: (() -> Void)?

    var body: some View {
        Button("New Thread", systemImage: "square.and.pencil", action: onNewThread)
        if let onThreads {
            Button("All Threads", systemImage: "list.bullet", action: onThreads)
        }
        SnoozeMenu(own: workspace.snoozes.project(project.id),
                   set: { p in Task { await workspace.snooze(.project, project.id, p) } },
                   clear: { Task { await workspace.unsnooze(.project, project.id) } })
        if let onSettings, host.may(.hostSettings) {
            Button("Project Settings…", systemImage: "gearshape", action: onSettings)
        }
        if host.may(.manageProjects) {
            Button(project.pinned ? "Unpin" : "Pin to Top", systemImage: project.pinned ? "pin.slash" : "pin") {
                Task { await workspace.setPinned(project, !project.pinned) }
            }
            Button(project.archived ? "Unarchive Project" : "Archive Project", systemImage: project.archived ? "tray.and.arrow.up" : "archivebox") {
                Task { await workspace.setArchived(project, !project.archived) }
            }
            Divider()
            Button("Remove Project…", systemImage: "trash", role: .destructive) { workspace.removing = project }
        }
    }
}

/// Renaming and ending threads, removing projects, and what went wrong, asked over the list. Only the
/// view in front asks (enabled), as two can watch the same workspace while a sheet is up.
struct WorkspaceDialogs: ViewModifier {
    @Bindable var workspace: HostWorkspace
    let enabled: Bool
    var onEnded: (Inaba_V1_Thread) -> Void = { _ in }
    @State private var title = ""

    func body(content: Content) -> some View {
        content
            .alert("Rename Thread", isPresented: shown(\.renaming), presenting: workspace.renaming) { t in
                TextField("Title", text: $title)
                Button("Cancel", role: .cancel) {}
                Button("Rename") { Task { await workspace.rename(t, to: title.trimmingCharacters(in: .whitespacesAndNewlines)) } }
            }
            .onChange(of: workspace.renaming?.id) { title = workspace.renaming?.title ?? "" }
            .confirmationDialog(Text("End \(workspace.ending.map(name) ?? "")?"), isPresented: shown(\.ending), titleVisibility: .visible, presenting: workspace.ending) { t in
                Button("End Thread", role: .destructive) {
                    onEnded(t)
                    Task { await workspace.end(t) }
                }
                Button("Keep It", role: .cancel) {}
            } message: { _ in
                Text("Its process is stopped and the thread is removed from this host. Files it changed stay as they are.")
            }
            .confirmationDialog(Text("Remove \(workspace.removing?.name ?? "")?"), isPresented: shown(\.removing), titleVisibility: .visible, presenting: workspace.removing) { p in
                Button("Remove Project", role: .destructive) { Task { await workspace.remove(p) } }
                Button("Keep It", role: .cancel) {}
            } message: { _ in
                Text("The folder and its files are not touched. Threads running in it keep running and move to Other Threads.")
            }
            .alert("Something Went Wrong", isPresented: shown(\.problem), presenting: workspace.problem) { _ in
                Button("OK") {}
            } message: { Text(verbatim: $0) }
    }

    private func name(_ t: Inaba_V1_Thread) -> String { t.title.isEmpty ? t.provider : t.title }

    private func shown<T>(_ key: ReferenceWritableKeyPath<HostWorkspace, T?>) -> Binding<Bool> {
        Binding(get: { enabled && workspace[keyPath: key] != nil }, set: { if !$0 { workspace[keyPath: key] = nil } })
    }
}

/// A project's picture, or its initial on a colour made from its id, the same everywhere.
struct ProjectIcon: View {
    let project: Inaba_V1_Project
    @ScaledMetric(relativeTo: .body) private var size = 22.0
    private static let pictures = NSCache<NSString, UIImage>()

    var body: some View {
        Group {
            if let picture = Self.picture(project.icon) {
                Image(uiImage: picture).resizable().scaledToFill()
            } else {
                Text(verbatim: project.name.first.map { String($0).uppercased() } ?? "?")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.stable(project.id))
            }
        }
        .frame(width: size, height: size)
        .clipShape(.rect(cornerRadius: size / 4))
        .accessibilityHidden(true)
    }

    /// The picture a data: URL holds, decoded once.
    private static func picture(_ url: String) -> UIImage? {
        guard url.hasPrefix("data:"), let comma = url.firstIndex(of: ",") else { return nil }
        if let kept = pictures.object(forKey: url as NSString) { return kept }
        guard let data = Data(base64Encoded: String(url[url.index(after: comma)...])), let image = UIImage(data: data) else { return nil }
        pictures.setObject(image, forKey: url as NSString)
        return image
    }
}

extension Color {
    /// A colour made from an id, the same on every launch and as the web UI picks it.
    static func stable(_ id: String) -> Color {
        let hue = id.unicodeScalars.reduce(0) { ($0 * 31 + Int($1.value)) % 360 }
        return Color(hue: Double(hue) / 360, saturation: 0.55, brightness: 0.65)
    }
}
