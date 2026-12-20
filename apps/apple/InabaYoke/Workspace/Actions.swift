import InabaAPI
import InabaUI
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
    /// Opens the settings of the thread's project; absent where the account may not change them.
    var onProjectSettings: ((Inaba_V1_Project) -> Void)?

    private var unread: Bool { !shown && thread.isUnread(marks: workspace.marks) }

    func body(content: Content) -> some View {
        content
            .swipeActions(edge: .leading) { leading }
            .swipeActions(edge: .trailing) { trailing }
            .contextMenu { menu }
    }

    /// Swiped from the leading edge: read or unread, and pin. Also a sidebar's thread tab's (RootView).
    @ViewBuilder var leading: some View {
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

    /// Swiped from the trailing edge: end, and archive.
    @ViewBuilder var trailing: some View {
        // Not the destructive role: that takes the row away before the end is confirmed.
        Button("End", systemImage: "trash") { workspace.ending = thread }.tint(.red)
        Button(thread.isArchived ? "Unarchive" : "Archive", systemImage: thread.isArchived ? "tray.and.arrow.up" : "archivebox") {
            Task { await workspace.setArchived(thread, !thread.isArchived) }
        }
        .tint(.purple)
    }

    var menu: some View {
        ThreadMenu(workspace: workspace, thread: thread, rename: { workspace.renaming = thread }, end: { workspace.ending = thread }, onOpen: onOpen,
                   inContextMenu: true, markUnread: !shown && !unread && thread.activitySeq > 0, onNewThread: onNewThread,
                   onProjectSettings: onProjectSettings)
    }
}

/// A thread's menu, the same over the lists (a row's context menu) and the open thread (its More menu): pinning,
/// archiving, muting, renaming, forking, copying its ids and ending it, through the host's workspace. What only one
/// place has comes as an option.
struct ThreadMenu: View {
    @Environment(\.openPanel) private var openPanel
    /// Someone else drives the open thread: what changes its work is off; renaming, pinning and archiving are anyone's.
    @Environment(\.watching) private var watching
    @Environment(Session.self) private var session
    let workspace: HostWorkspace
    let thread: Inaba_V1_Thread
    /// Ask for a new title, and whether to end it, in the asker's own dialogs.
    let rename: () -> Void
    let end: () -> Void
    /// Goes to a thread, as to a fork once made.
    let onOpen: (String) -> Void
    /// The open thread: what lies beside it is offered, a failure is said over it, and it is read again after a change.
    var conversation: Conversation?
    var settings: (() -> Void)?
    /// A row's context menu, which leaves out what cannot be done now rather than dimming it, as context menus do;
    /// the More menu dims it, so it can be found.
    var inContextMenu = false
    /// Offers Mark as Unread: the thread has moved on and is not on screen.
    var markUnread = false
    /// Starts another thread in a project.
    var onNewThread: ((String) -> Void)?
    /// Opens the settings of the thread's project, a way there from the thread itself; absent where the account
    /// may not change them.
    var onProjectSettings: ((Inaba_V1_Project) -> Void)?
    @Environment(\.supportsMultipleWindows) private var supportsMultipleWindows

    var body: some View {
        // The whole thread in a window of its own, beside this one, where windows can be had (iPad, the Mac): it drives
        // as this window does, each window being its own client with its own sidebar (RootView).
        if supportsMultipleWindows {
            OpenWindowButton(id: "thread", value: ThreadLink(host: workspace.hostID, thread: thread.id))
            // ⌥⌘O, as Finder's Open in New Window; the menu bar's Thread menu has it for the thread in front.
            .keyboardShortcut("o", modifiers: [.command, .option])
        }
        // The commonest, as a row of icons over the rest, as Mail's message menu has.
        ControlGroup {
            Button(thread.isPinned ? "Unpin" : "Pin to Top", systemImage: thread.isPinned ? "pin.slash" : "pin") {
                act { await workspace.setPinned(thread, !thread.isPinned, report: $0) }
            }
            Button(thread.isArchived ? "Unarchive" : "Archive", systemImage: thread.isArchived ? "tray.and.arrow.up" : "archivebox") {
                act { await workspace.setArchived(thread, !thread.isArchived, report: $0) }
            }
            Button("Rename…", systemImage: "pencil", action: rename)
        }
        Section {
            if let conversation {
                // What the driver has in a window of their own on the web stays here to open, and says so.
                let popped = conversation.poppedOut
                Button("Info", systemImage: "info.circle") { openPanel(.info) }
                if conversation.git?.repository == true {
                    Button { openPanel(.git) } label: {
                        Label { Text("Git"); if popped.has("changes") { Text("In a window on the driver's screen") } } icon: { Image(systemName: "arrow.triangle.branch") }
                    }
                }
                if conversation.filesModule {
                    Button { openPanel(.files) } label: {
                        Label { Text("Files"); if popped.has("files") { Text("In a window on the driver's screen") } } icon: { Image(systemName: "folder") }
                    }
                }
                if conversation.shellModule {
                    Menu("Terminal", systemImage: "terminal") {
                        ForEach(Array(conversation.shellIDs.enumerated()), id: \.element) { i, id in
                            Button { conversation.shownShell = id } label: {
                                Text("Terminal \(i + 1)")
                                if popped.has("shell", target: id) { Text("In a window on the driver's screen") }
                            }
                        }
                        Divider()
                        Button("New Terminal", systemImage: "plus") {
                            let id = UUID().uuidString.lowercased()
                            conversation.shellIDs.append(id)
                            conversation.shownShell = id
                        }
                    }
                }
                if conversation.browserModule {
                    Menu("Browser", systemImage: "globe") {
                        ForEach(conversation.browserPages, id: \.id) { page in
                            Button {
                                conversation.browserTab = page.id
                                openPanel(.browser)
                            } label: {
                                Label {
                                    Text(verbatim: !page.title.isEmpty ? page.title : page.url.isEmpty || page.url == "about:blank" ? String(localized: "Untitled") : page.url)
                                    if popped.has("browser", target: page.id) { Text("In a window on the driver's screen") }
                                } icon: { Image(systemName: "globe") }
                            }
                        }
                        Divider()
                        Button("New Browser", systemImage: "plus") {
                            conversation.browserTab = "new"
                            openPanel(.browser)
                        }
                    }
                }
                if conversation.desktopModule {
                    Button("Desktop", systemImage: "display") { openPanel(.desktop) }
                }
                if conversation.devicesModule {
                    Button("Devices", systemImage: "iphone") { openPanel(.devices) }
                }
                if let seat = workspace.seat, seat.thread == thread.id {
                    // The driver hands it back for someone watching to take.
                    if seat.mine, seat.watched {
                        Button("Hand Back Control", systemImage: "hand.raised") { Task { await workspace.askSeat(.release) } }
                    }
                    let here = workspace.people.filter { $0.threadID == thread.id && !$0.clients.isEmpty }
                    // Or admin: a server older than takes_seats leaves it false, yet still lets administrators.
                    if conversation.host.takesSeats || session.user?.admin == true, !here.isEmpty {
                        Menu("Give Control To", systemImage: "person.2") {
                            ForEach(here, id: \.userID) { p in
                                Button(p.name) { Task { await workspace.askSeat(.give(to: p.clients[0])) } }
                                    .disabled(p.clients.contains(seat.driver))
                            }
                        }
                    }
                }
            }
        }
        Section {
            SnoozeMenu(own: workspace.snoozes.thread(thread.id), byProject: thread.projectID.isEmpty ? nil : workspace.snoozes.project(thread.projectID),
                       inContextMenu: inContextMenu,
                       set: { p in act { await workspace.snooze(.thread, thread.id, p, report: $0) } },
                       clear: { act { await workspace.unsnooze(.thread, thread.id, report: $0) } })
            if markUnread {
                Button("Mark as Unread", systemImage: "envelope.badge") { workspace.markUnread(thread) }
            }
        }
        Section {
            if let project = workspace.project(thread.projectID), onNewThread != nil || onProjectSettings != nil {
                Menu("Project", systemImage: "folder") {
                    if let onNewThread {
                        Button("New Thread", systemImage: "square.and.pencil") { onNewThread(thread.projectID) }
                    }
                    if let onProjectSettings {
                        Button("Project Settings…", systemImage: "gearshape") { onProjectSettings(project) }
                    }
                }
            }
            // What is changed or done now and then, out of the way.
            Menu("Thread", systemImage: "ellipsis.bubble") {
                if let settings {
                    Button("Thread Settings…", systemImage: "gearshape", action: settings)
                }
                if let conversation, conversation.canSwitchMode(thread.provider) {
                    if thread.mode == .terminal {
                        Button("Back to Chat", systemImage: "bubble.left.and.text.bubble.right") { Task { await conversation.setMode(.structured) } }
                            .disabled(thread.status != .idle || conversation.switching || watching)
                    } else {
                        // Asks first: the agent restarts in its terminal.
                        Button("Open in Terminal", systemImage: "apple.terminal") { conversation.confirmingTerminal = true }
                            .disabled(thread.status != .idle || conversation.switching || watching)
                    }
                }
                if !inContextMenu || !(thread.isWorking || workspace.forking) {
                    Button("Fork Thread", systemImage: "arrow.triangle.branch") {
                        act { if let f = await workspace.fork(thread, report: $0) { onOpen(f.id) } }
                    }
                    .disabled(thread.isWorking || workspace.forking)
                }
                if thread.mode == .structured, !thread.nativeSessionID.isEmpty, !inContextMenu || !(thread.isWorking || watching) {
                    Button("Bring In from Agent's Session", systemImage: "clock.arrow.circlepath") {
                        act { await workspace.catchUp(thread, report: $0) }
                    }
                    .disabled(thread.isWorking || watching)
                }
                Menu("Copy", systemImage: "doc.on.doc") {
                    Button("Thread ID") { UIPasteboard.general.string = thread.id }
                    Button("Folder Path") { UIPasteboard.general.string = thread.cwd }
                    if !thread.nativeSessionID.isEmpty {
                        Button("Agent's Session ID") { UIPasteboard.general.string = thread.nativeSessionID }
                    }
                }
            }
        }
        if !inContextMenu || !watching {
            Section {
                Button("End Thread…", systemImage: "trash", role: .destructive, action: end)
                    .disabled(watching)
            }
        }
    }

    /// Runs an action, saying a failure over the open thread when there is one, which is then read again.
    private func act(_ body: @escaping (HostWorkspace.Report?) async -> Void) {
        Task {
            await body(conversation?.report)
            await conversation?.refresh()
        }
    }
}

/// Open in New Window, reading openWindow itself: the environment hands that a new value whenever a view above is
/// drawn again, at each event of a running turn, and the thread's screen and More menu, reading it, were drawn again
/// with it.
struct OpenWindowButton<Value: Codable & Hashable>: View {
    @Environment(\.openWindow) private var openWindow
    let id: String
    let value: Value

    var body: some View {
        Button("Open in New Window", systemImage: "macwindow.badge.plus") { openWindow(id: id, value: value) }
    }
}

/// Asks for a thread's new title, and whether to end it: the same over the lists and the open thread.
struct ThreadDialogs: ViewModifier {
    @Binding var renaming: Inaba_V1_Thread?
    @Binding var ending: Inaba_V1_Thread?
    let rename: (Inaba_V1_Thread, String) -> Void
    let end: (Inaba_V1_Thread) -> Void
    @State private var title = ""

    func body(content: Content) -> some View {
        content
            .alert("Rename Thread", isPresented: shown($renaming), presenting: renaming) { t in
                TextField("Title", text: $title)
                Button("Cancel", role: .cancel) {}
                Button("Rename") { rename(t, title.trimmingCharacters(in: .whitespacesAndNewlines)) }
            }
            .onChange(of: renaming?.id) { title = renaming?.title ?? "" }
            .confirmationDialog(Text("End \(ending.map(name) ?? "")?"), isPresented: shown($ending), titleVisibility: .visible, presenting: ending) { t in
                Button("End Thread", role: .destructive) { end(t) }
                Button("Keep It", role: .cancel) {}
            } message: { _ in
                Text("Its process is stopped and the thread is removed from this host. Files it changed stay as they are.")
            }
    }

    private func name(_ t: Inaba_V1_Thread) -> String { t.title.isEmpty ? t.provider : t.title }

    private func shown(_ value: Binding<Inaba_V1_Thread?>) -> Binding<Bool> {
        Binding(get: { value.wrappedValue != nil }, set: { if !$0 { value.wrappedValue = nil } })
    }
}

/// Snoozing a thread or project: the presets, or unsnoozing what is snoozed.
struct SnoozeMenu: View {
    let own: Muted?
    var byProject: Muted?
    /// Leaves out Muted by Project, which cannot be pressed, as a context menu does.
    var inContextMenu = false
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
            if !inContextMenu { Button("Muted by Project", systemImage: "bell.slash") {}.disabled(true) }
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
        if host.may(.manageProjects) {
            if let onSettings {
                Button("Project Settings…", systemImage: "gearshape", action: onSettings)
            }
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
    func body(content: Content) -> some View {
        content
            .modifier(ThreadDialogs(renaming: gated(\.renaming), ending: gated(\.ending),
                                    rename: { t, title in Task { await workspace.rename(t, to: title) } },
                                    end: { t in
                                        onEnded(t)
                                        Task { await workspace.end(t) }
                                    }))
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

    private func gated<T>(_ key: ReferenceWritableKeyPath<HostWorkspace, T?>) -> Binding<T?> {
        Binding(get: { enabled ? workspace[keyPath: key] : nil }, set: { workspace[keyPath: key] = $0 })
    }

    private func shown<T>(_ key: ReferenceWritableKeyPath<HostWorkspace, T?>) -> Binding<Bool> {
        Binding(get: { enabled && workspace[keyPath: key] != nil }, set: { if !$0 { workspace[keyPath: key] = nil } })
    }
}

/// A project's picture, or its initial on a colour made from its id, the same everywhere.
struct ProjectIcon: View {
    let project: Inaba_V1_Project
    @ScaledMetric private var metric: CGFloat
    private var size: CGFloat { metric * idiomScale }

    /// size is at the default text size, and grows with the text's.
    init(project: Inaba_V1_Project, size: CGFloat = 22) {
        self.project = project
        _metric = ScaledMetric(wrappedValue: size, relativeTo: .body)
    }
    private static let pictures = NSCache<NSString, UIImage>()

    var body: some View {
        Group {
            if let picture = Self.picture(project.icon) {
                Image(uiImage: picture).resizable().scaledToFill()
            } else {
                Text(verbatim: project.name.first.map { String($0).uppercased() } ?? "?")
                    .font(.system(size: size * 0.55, weight: .semibold))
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
        if let kept = pictures.object(forKey: url as NSString) { return kept }
        guard let data = Data(dataURL: url), let image = UIImage(data: data) else { return nil }
        pictures.setObject(image, forKey: url as NSString)
        return image
    }
}
