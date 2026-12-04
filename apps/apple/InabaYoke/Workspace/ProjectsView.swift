import InabaAPI
import SwiftUI

/// Every project of a host, archived ones too, and each one's threads: where what was put away is found again.
struct ProjectsView: View {
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    let onOpen: (String) -> Void
    let onNewThread: (String) -> Void
    @Environment(\.dismiss) private var dismiss
    /// Handed to this view's sheets: on the Mac they do not inherit it from here.
    @Environment(Session.self) private var session
    @State private var filter = ""
    /// Where it opens: the list, or a project's threads.
    @State var path: [String] = []
    @State private var adding = false
    @State private var settingsFor: Inaba_V1_Project?

    var body: some View {
        NavigationStack(path: $path) {
            List {
                ForEach(projects, id: \.id) { p in
                    NavigationLink(value: p.id) { ProjectRow(project: p, threads: count(p), muted: workspace.snoozes.project(p.id)) }
                        .contextMenu { menu(p) }
                        .swipeActions(edge: .leading) {
                            if host.may(.manageProjects) {
                                Button(p.pinned ? "Unpin" : "Pin", systemImage: p.pinned ? "pin.slash" : "pin") {
                                    Task { await workspace.setPinned(p, !p.pinned) }
                                }
                                .tint(.yellow)
                            }
                        }
                        .swipeActions(edge: .trailing) {
                            if host.may(.manageProjects) {
                                Button("Remove", systemImage: "trash") { workspace.removing = p }.tint(.red)
                                Button(p.archived ? "Unarchive" : "Archive", systemImage: p.archived ? "tray.and.arrow.up" : "archivebox") {
                                    Task { await workspace.setArchived(p, !p.archived) }
                                }
                                .tint(.purple)
                            }
                        }
                }
            }
            .overlay {
                if workspace.projects == nil {
                    if workspace.error.isEmpty {
                        ProgressView()
                    } else {
                        ContentUnavailableView {
                            Label("Can't Reach \(host.name)", systemImage: "exclamationmark.triangle")
                        } description: {
                            Text(verbatim: workspace.error)
                        } actions: {
                            Button("Try Again") { Task { await workspace.refresh() } }
                        }
                    }
                } else if projects.isEmpty {
                    if filter.isEmpty { ContentUnavailableView("No Projects", systemImage: "folder") } else { ContentUnavailableView.search(text: filter) }
                }
            }
            .searchable(text: $filter, prompt: Text("Filter Projects"))
            .refreshable { await workspace.refresh() }
            .navigationTitle("Projects")
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: String.self) { id in
                ProjectThreadsView(host: host, workspace: workspace, projectID: id, onOpen: onOpen, onNewThread: onNewThread) { settingsFor = $0 }
            }
            .toolbar {
                ToolbarItem(placement: .close) { CloseButton { dismiss() } }
                if host.may(.manageProjects) {
                    ToolbarItem(placement: .primaryAction) { Button("Add Project", systemImage: "plus") { adding = true } }
                }
            }
            .sheet(isPresented: $adding) {
                AddProjectView(host: host) { p in
                    adding = false
                    Task { await workspace.refresh() }
                    onNewThread(p.id)
                }
                .environment(session)
            }
            .sheet(isPresented: Binding(get: { settingsFor != nil }, set: { if !$0 { settingsFor = nil } })) {
                if let p = settingsFor { SheetStack { ProjectSettingsView(host: host, workspace: workspace, project: p) }.environment(session) }
            }
            .modifier(WorkspaceDialogs(workspace: workspace, enabled: !adding && settingsFor == nil))
        }
    }

    private var projects: [Inaba_V1_Project] {
        let all = sortProjects(workspace.projects ?? [], threads: [], by: .name)
        let q = filter.trimmingCharacters(in: .whitespaces)
        return q.isEmpty ? all : all.filter { $0.name.localizedStandardContains(q) || $0.cwd.localizedStandardContains(q) }
    }

    private func count(_ p: Inaba_V1_Project) -> Int { (workspace.threads ?? []).count { $0.projectID == p.id } }

    @ViewBuilder private func menu(_ p: Inaba_V1_Project) -> some View {
        ProjectMenu(host: host, workspace: workspace, project: p, onNewThread: { onNewThread(p.id) },
                    onThreads: { path = [p.id] }, onSettings: { settingsFor = p })
    }
}

/// A project in the list of all: its name and marks, its folder, and how many threads it has.
struct ProjectRow: View {
    let project: Inaba_V1_Project
    let threads: Int
    let muted: Muted?

    var body: some View {
        LabeledContent {
            Text(threads, format: .number).monospacedDigit()
                .accessibilityLabel(Text("\(threads) threads"))
        } label: {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 4) {
                        Text(verbatim: project.name).foregroundStyle(project.archived ? .secondary : .primary)
                        if project.pinned { Image(systemName: "pin.fill").imageScale(.small).foregroundStyle(.secondary).accessibilityLabel("Pinned") }
                        if project.archived { Image(systemName: "archivebox").imageScale(.small).foregroundStyle(.secondary).accessibilityLabel("Archived") }
                        if let muted { MutedMark(muted: muted) }
                    }
                    // A path reads left to right in every language.
                    Text(verbatim: project.cwd).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1).truncationMode(.head)
                        .environment(\.layoutDirection, .leftToRight)
                }
            } icon: {
                ProjectIcon(project: project)
            }
        }
    }
}

/// One project's threads, archived ones too, pinned first then the latest.
struct ProjectThreadsView: View {
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    let projectID: String
    let onOpen: (String) -> Void
    let onNewThread: (String) -> Void
    let onSettings: (Inaba_V1_Project) -> Void
    @State private var filter = ""

    var body: some View {
        let project = workspace.project(projectID)
        List {
            ForEach(threads, id: \.id) { t in
                Button { onOpen(t.id) } label: {
                    ThreadRow(thread: t, agent: workspace.agentName(t.provider), unread: t.isUnread(marks: workspace.marks), muted: workspace.snoozes.thread(t.id))
                }
                .foregroundStyle(.primary)
                .modifier(ThreadActions(workspace: workspace, thread: t, onOpen: onOpen, onNewThread: onNewThread,
                                        onProjectSettings: host.may(.manageProjects) ? onSettings : nil))
            }
        }
        .overlay {
            if threads.isEmpty {
                if filter.isEmpty { ContentUnavailableView("No Threads", systemImage: "bubble.left.and.text.bubble.right") } else { ContentUnavailableView.search(text: filter) }
            }
        }
        .searchable(text: $filter, prompt: Text("Filter Threads"))
        .refreshable { await workspace.refresh() }
        .navigationTitle(project?.name ?? "")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New Thread", systemImage: "square.and.pencil") { onNewThread(projectID) }
            }
            if let project {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu("More", systemImage: moreSymbol) {
                        ProjectMenu(host: host, workspace: workspace, project: project, onNewThread: { onNewThread(projectID) }, onSettings: { onSettings(project) })
                    }
                }
            }
        }
    }

    private var threads: [Inaba_V1_Thread] {
        let all = pinnedFirst((workspace.threads ?? []).filter { $0.projectID == projectID })
        let q = filter.trimmingCharacters(in: .whitespaces)
        return q.isEmpty ? all : all.filter { $0.title.localizedStandardContains(q) }
    }
}
