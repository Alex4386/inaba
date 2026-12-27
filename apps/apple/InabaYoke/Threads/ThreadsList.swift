import InabaAPI
import InabaUI
import SwiftUI

/// What the Host menu asks of a host's list (ThreadsList) while it is not in front.
enum HostCommand { case newThread, search, addProject, allProjects, newTerminal, settings }

/// A host's projects, each with its threads, then the threads outside any project: read again every few
/// seconds while the window is up, as the web UI's sidebar is. Searching looks through threads, the
/// messages in them, and projects; on iPhone the tab bar's Search does, for this host. The host's own terminals are
/// the other side of a segmented control, Projects and Terminals, while the host has its terminal module on.
struct ThreadsList: View {
    @Environment(\.scenePhase) private var scenePhase
    /// Compact where the split view is one stack, as on iPhone, rather than columns side by side.
    @Environment(\.horizontalSizeClass) private var sizeClass
    /// Handed to this list's sheets: on the Mac they do not inherit it from here, and opening one crashed the app.
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    @Binding var selectedID: String
    let reload: Int
    /// A project to start a thread in, as a link asks, or "" for none picked; taken and cleared here.
    @Binding var openProject: String?
    /// A project whose threads to list, as a link asks; taken and cleared here.
    @Binding var openProjectThreads: String?
    /// A Host menu command given while this list was not in front (RootView, iPad and the Mac); done and cleared here.
    @Binding var command: HostCommand?
    /// It is the screen in front, which puts up its own rename and end dialogs and gives the menu bar its commands: off
    /// while another tab is, whose screen, or RootView, does (iPad and the Mac).
    var inFront = true
    @AppStorage("projectSort") private var sort = ProjectSort.recent
    @AppStorage("terminalSort") private var terminalSort = TerminalSort.oldest
    /// Projects opened or folded by hand; the others open while a thread of theirs works, asks, or is open.
    @State private var toggled: [String: Bool] = [:]
    @State private var query = ""
    @FocusState private var searching: Bool
    @State private var hits: [Inaba_V1_SearchHit] = []
    @State private var composing: Compose?
    @State private var addingProject = false
    @State private var allProjects = false
    /// Where the projects sheet opens: the list, or one project's threads.
    @State private var projectsPath: [String] = []
    @State private var projectSettings: Inaba_V1_Project?
    @State private var hostSettings = false
    /// Whether host settings open at Software Update, as the update alert's Update asks.
    @State private var hostSettingsUpdate = false
    /// Bumped as host settings close, where the automatic check may have been turned on, so the update alert asks again at once.
    @State private var updateAsks = 0
    /// What the host's automatic update check found, while it is to be told.
    @State private var update: Inaba_V1_UpdateCheck?
    /// What to open once the sheet in the way has gone.
    @State private var next: Compose?
    @AppStorage("welcomeDismissed") private var dismissedWelcome = ""
    /// The host's own terminals, read with the lists; the one open, and the one being renamed or closed.
    @State private var terminals: HostTerminals?
    @State private var openTerminal: Inaba_V1_HostTerminal?
    @State private var renamingTerminal: Inaba_V1_HostTerminal?
    @State private var closingTerminal: Inaba_V1_HostTerminal?
    /// Terminals was the tab last picked, on this device, for every host.
    @AppStorage("hostTerminalsShown") private var terminalsShown = false

    /// Terminals is the tab shown: picked, and the host has them.
    private var showsTerminals: Bool { terminalsShown && terminals?.off == false }

    private var threads: [Inaba_V1_Thread] { workspace.threads ?? [] }
    private var mayManage: Bool { host.may(.manageProjects) }
    /// A thread is started in a project, so there has to be one.
    private var canStart: Bool { workspace.canStart }

    var body: some View {
        tabs
        .navigationTitle(host.name)
        // On iPhone, the tab bar's Search looks through this host instead (RootView).
        .hostSearch(UIDevice.current.userInterfaceIdiom != .phone, text: $query, prompt: showsTerminals ? Text("Terminals") : Text("Threads, Messages and Projects"))
        .searchFocused($searching)
        .toolbar { toolbar }
        .windowCommand(\.newThread, inFront && canStart ? { composing = Compose(projectID: nil) } : nil)
        .windowCommand(\.search, inFront ? { searching = true } : nil)
        .windowCommand(\.hostCommands, !inFront ? nil : HostCommands(
            addProject: mayManage ? { addingProject = true } : nil,
            allProjects: { showProjects() },
            newTerminal: terminals.flatMap { t in t.off ? nil : { newTerminal() } },
            settings: host.may(.hostSettings) ? { hostSettings = true } : nil))
        .refreshable { await workspace.refresh() }
        .task(id: "\(workspace.hostID) \(reload) \(scenePhase != .background)") { await live() }
        .task(id: query) { await search() }
        .onChange(of: openProject, initial: true) { _, id in
            guard let id else { return }
            composing = Compose(projectID: id.isEmpty ? nil : id)
            openProject = nil
        }
        .onChange(of: command, initial: true) { _, c in
            guard let c else { return }
            command = nil
            switch c {
            case .newThread: composing = Compose(projectID: nil)
            case .search: Task { @MainActor in searching = true }
            case .addProject: addingProject = true
            case .allProjects: showProjects()
            case .newTerminal:
                if terminals == nil { terminals = HostTerminals(client: workspace.inaba.host(workspace.hostID).hostTerminals) }
                newTerminal()
            case .settings: hostSettings = true
            }
        }
        .onChange(of: openProjectThreads, initial: true) { _, id in
            guard let id else { return }
            showProjects(id)
            openProjectThreads = nil
        }
        .sheet(item: $composing) { c in
            NewThreadView(host: host, projectID: c.projectID) { t in
                composing = nil
                selectedID = t.id
                Task { await workspace.refresh() }
            }
            .environment(session)
        }
        .sheet(isPresented: $addingProject, onDismiss: openNext) {
            AddProjectView(host: host) { p in
                next = Compose(projectID: p.id)
                addingProject = false
                Task { await workspace.refresh() }
            }
            .environment(session)
        }
        .sheet(isPresented: $allProjects, onDismiss: openNext) {
            ProjectsView(host: host, workspace: workspace, onOpen: { id in
                selectedID = id
                allProjects = false
            }, onNewThread: { id in
                next = Compose(projectID: id)
                allProjects = false
            }, path: projectsPath)
            .environment(session)
        }
        .sheet(isPresented: $hostSettings, onDismiss: { hostSettingsUpdate = false; updateAsks += 1 }) {
            SheetStack { HostSettingsView(host: host, openUpdate: hostSettingsUpdate, onOpenThread: { id in hostSettings = false; selectedID = id }) }.environment(session)
        }
        // Only those who may update the host are told (removable is the same permission); a host too old to
        // check by itself answers Unimplemented, and so tells nothing. Asked hourly, as the web does, since a Mac
        // window can stay in the foreground for days.
        .task(id: "\(host.id) \(host.removable) \(host.online) \(scenePhase != .background) \(updateAsks)") {
            guard host.removable, host.online, scenePhase != .background else { return }
            while !Task.isCancelled {
                let c = try? await workspace.inaba.host(host.id).system.getUpdateCheck(request: Inaba_V1_GetUpdateCheckRequest()).value()
                update = c?.tell == true ? c : nil
                try? await Task.sleep(for: .seconds(60 * 60))
            }
        }
        .alert("Update Available", isPresented: Binding(get: { update != nil }, set: { if !$0 { update = nil } }), presenting: update) { u in
            Button("Ignore", role: .cancel) {
                // Ignored for this account on the host, so the web does not tell of it either, until a newer one.
                Task { _ = try? await workspace.inaba.host(host.id).system.ignoreUpdate(request: .with { $0.version = u.latest }).value() }
            }
            Button("Update") {
                hostSettingsUpdate = true
                hostSettings = true
            }
        } message: { u in
            Text("\(host.name) can be updated to \(u.latest).")
        }
        .sheet(isPresented: Binding(get: { projectSettings != nil }, set: { if !$0 { projectSettings = nil } })) {
            if let p = projectSettings { SheetStack { ProjectSettingsView(host: host, workspace: workspace, project: p) }.environment(session) }
        }
        .navigationDestination(item: $openTerminal) { t in
            // The terminal fills the screen on iPhone: no tab bar under it, as under a thread.
            if let terminals { HostTerminalScreen(terminals: terminals, terminal: t).toolbar(sizeClass == .compact ? .hidden : .automatic, for: .tabBar) }
        }
        .modifier(HostTerminalDialogs(terminals: terminals ?? HostTerminals(client: workspace.inaba.host(workspace.hostID).hostTerminals),
                                      renaming: $renamingTerminal, closing: $closingTerminal))
        .modifier(WorkspaceDialogs(workspace: workspace, enabled: inFront && !allProjects && projectSettings == nil) { t in
            if t.id == selectedID { selectedID = "" }
        })
    }

    /// Projects and Terminals, each list on its own, switched between by a segmented control: the list's first row on
    /// iPhone, so it moves with the list as it scrolls and stretches past its top; at the column's foot in a sidebar
    /// (iPad, the Mac). Not a tab bar on iPhone: the app's own is at the foot.
    @ViewBuilder private var tabs: some View {
        Group {
            if showsTerminals { banners(terminalsList) } else { banners(threadsList) }
        }
        .edgeBar(.bottom) {
            if sizeClass != .compact, terminals?.off == false {
                switcher
                    .padding(8)
                    .background { Rectangle().fill(.bar) }
            }
        }
    }

    /// The Projects and Terminals control itself, while the host has terminals.
    @ViewBuilder private var switcher: some View {
        if terminals?.off == false {
            Picker("View", selection: $terminalsShown) {
                Text("Projects").tag(false)
                Text("Terminals").tag(true)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
        }
    }

    /// On iPhone, the switch as a list's first row: no background, no separator, not a row to select. A section of its
    /// own, so the rows under it keep their group's rounded top.
    @ViewBuilder private var switcherRow: some View {
        if sizeClass == .compact, terminals?.off == false {
            Section {
                switcher
                    .listRowBackground(Color.clear)
                    .listRowSeparator(.hidden)
                    .listRowInsets(EdgeInsets(top: 0, leading: 16, bottom: 0, trailing: 16))
                    .selectionDisabled()
            }
        }
    }

    /// The host's projects and their threads, or what the search found.
    private var threadsList: some View {
        List(selection: Binding(get: { selectedID.isEmpty ? nil : selectedID }, set: { selectedID = $0 ?? "" })) {
            switcherRow
            if !query.isEmpty {
                searchResults
            } else if let projects = workspace.projects {
                if projects.isEmpty, workspace.threads != nil, !dismissedWelcome.split(separator: " ").contains(Substring(host.id)) {
                    WelcomeSections(host: host, workspace: workspace, onAddProject: { addingProject = true }, onProviders: host.may(.hostSettings) ? { hostSettings = true } : nil) {
                        dismissedWelcome += " \(host.id)"
                    }
                }
                tree(projects)
            }
        }
        .listStyle(.sidebar)
        .overlay { overlay }
    }

    /// The host's own terminals, those whose name says what was searched for.
    private var terminalsList: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        let list = terminalSort.sorted((terminals?.list ?? []).filter { q.isEmpty || HostTerminals.name($0).localizedStandardContains(q) })
        return List {
            switcherRow
            if let terminals {
                Section {
                    ForEach(list, id: \.id) { t in
                        Button { openTerminal = t } label: {
                            Label { Text(verbatim: HostTerminals.name(t)).foregroundStyle(t.exited ? .secondary : .primary) } icon: { Image(systemName: "apple.terminal") }
                        }
                        .accessibilityValue(t.exited ? Text("Exited") : Text(verbatim: ""))
                        .contextMenu {
                            HostTerminalMenu(terminals: terminals, terminal: t, rename: { renamingTerminal = t }, close: { closingTerminal = t })
                        }
                    }
                }
            }
        }
        .listStyle(.sidebar)
        .overlay {
            if !q.isEmpty, list.isEmpty {
                ContentUnavailableView.search(text: q)
            } else if list.isEmpty {
                ContentUnavailableView {
                    Label("No Terminals", systemImage: "apple.terminal")
                } description: {
                    Text("Terminals opened on this host show here.")
                } actions: {
                    Button("New Terminal") { newTerminal() }
                }
            }
        }
    }

    /// Either tab's list, under a host that dropped saying it is coming back, over another failed read saying why.
    private func banners(_ list: some View) -> some View {
        list
            .edgeBar(.top) {
                if !host.online, workspace.threads != nil { ReconnectingBanner(name: host.name) }
            }
            .edgeBar(.bottom) {
                if host.online, workspace.threads != nil, !workspace.error.isEmpty { ProblemBanner(text: workspace.error) }
            }
    }

    /// Starts a terminal in the host's home folder and opens it.
    private func newTerminal() {
        Task { if let t = await terminals?.open() { openTerminal = t } }
    }

    @ViewBuilder private func tree(_ projects: [Inaba_V1_Project]) -> some View {
        ForEach(sortProjects(projects.filter { !$0.archived }, threads: threads, by: sort), id: \.id) { p in
            let list = pinnedFirst(threads.filter { $0.projectID == p.id && !$0.isArchived })
            let auto = list.contains { $0.id == selectedID || $0.isWorking || $0.status == .waiting }
            Section(isExpanded: Binding(get: { toggled[p.id] ?? auto }, set: { toggled[p.id] = $0 })) {
                // Neither is a thread to select: tapped as a row of the selectable list, it picked nothing, and on iPhone
                // that pushed the host's home, the Recent list, as the column shown with no thread.
                if !threads.contains(where: { $0.projectID == p.id }) {
                    UnderTitles { Text("No threads yet").font(.subheadline).foregroundStyle(.secondary) }.selectionDisabled()
                }
                ForEach(list, id: \.id) { row($0) }
                if threads.contains(where: { $0.projectID == p.id && $0.isArchived }) {
                    Button { showProjects(p.id) } label: {
                        UnderTitles { Text("See Archived \(Image(systemName: "arrow.forward"))").font(.subheadline).foregroundStyle(.secondary) }
                    }
                    .selectionDisabled()
                }
            } header: {
                HStack(spacing: 4) {
                    ProjectHeader(project: p, working: list.contains(where: \.isWorking), muted: workspace.snoozes.project(p.id),
                                  people: workspace.people.filter { $0.projectID == p.id && $0.threadID.isEmpty })
                    // Held down, a collapsible section's header on iPhone gives no menu: so it is a button here too,
                    // where it can be seen.
                    Menu { projectMenu(p) } label: { Label("More", systemImage: "ellipsis.circle").labelStyle(.iconOnly) }
                        .buttonStyle(.borderless)
                }
                .contextMenu { projectMenu(p) }
            }
        }
        let known = Set(projects.map(\.id))
        let floating = threads.filter { !known.contains($0.projectID) && !$0.isArchived }
        if !floating.isEmpty {
            Section("Other Threads") { ForEach(floating, id: \.id) { row($0) } }
        }
    }

    private func projectMenu(_ p: Inaba_V1_Project) -> some View {
        ProjectMenu(host: host, workspace: workspace, project: p, onNewThread: { composing = Compose(projectID: p.id) },
                    onThreads: { showProjects(p.id) }, onSettings: { projectSettings = p })
    }

    private func row(_ t: Inaba_V1_Thread, project: Bool = false) -> some View {
        NavigationLink(value: t.id) {
            ThreadRow(thread: t, agent: workspace.agentName(t.provider),
                      unread: t.id != selectedID && t.isUnread(marks: workspace.marks),
                      muted: workspace.snoozes.thread(t.id),
                      people: workspace.people.filter { $0.threadID == t.id },
                      project: project ? workspace.project(t.projectID)?.name : nil,
                      selected: t.id == selectedID)
        }
        .modifier(ThreadActions(workspace: workspace, thread: t, shown: t.id == selectedID, onOpen: { selectedID = $0 },
                                onNewThread: { composing = Compose(projectID: $0) },
                                onProjectSettings: host.may(.manageProjects) ? { projectSettings = $0 } : nil))
    }

    /// Threads whose title, agent or project says what was typed.
    private var found: [Inaba_V1_Thread] {
        let q = query.trimmingCharacters(in: .whitespaces)
        return threads.filter { t in
            !t.isArchived && [t.title, workspace.agentName(t.provider), workspace.project(t.projectID)?.name ?? ""]
                .contains { $0.localizedStandardContains(q) }
        }
    }

    private var foundProjects: [Inaba_V1_Project] {
        let q = query.trimmingCharacters(in: .whitespaces)
        return (workspace.projects ?? []).filter { !$0.archived && $0.name.localizedStandardContains(q) }
    }

    @ViewBuilder private var searchResults: some View {
        let found = found
        if !found.isEmpty {
            Section("Threads") { ForEach(found, id: \.id) { row($0, project: true) } }
        }
        if !hits.isEmpty {
            Section("Messages") {
                ForEach(hits, id: \.self) { hit in
                    NavigationLink(value: hit.threadID) {
                        SearchHitRow(hit: hit, thread: threads.first { $0.id == hit.threadID })
                    }
                }
            }
        }
        let projects = foundProjects
        if !projects.isEmpty {
            Section("Projects") {
                ForEach(projects, id: \.id) { p in
                    Button { composing = Compose(projectID: p.id) } label: {
                        Label { Text("New Thread in \(p.name)") } icon: { ProjectIcon(project: p) }
                    }
                }
            }
        }
    }

    @ViewBuilder private var overlay: some View {
        if !query.isEmpty {
            if hits.isEmpty, found.isEmpty, foundProjects.isEmpty {
                ContentUnavailableView.search(text: query)
            }
        } else if workspace.threads == nil, !workspace.error.isEmpty {
            ContentUnavailableView {
                if host.online {
                    Label("Can't Reach \(host.name)", systemImage: "exclamationmark.triangle")
                } else {
                    Label("\(host.name) Is Offline", systemImage: "moon.zzz")
                }
            } description: {
                if host.online { Text(verbatim: workspace.error) } else { Text("Its threads show once it is back.") }
            } actions: {
                Button("Try Again") { Task { await workspace.refresh() } }
            }
        } else if workspace.threads == nil || workspace.projects == nil {
            ProgressView()
        } else if workspace.projects?.isEmpty == true, threads.isEmpty, dismissedWelcome.split(separator: " ").contains(Substring(host.id)) {
            ContentUnavailableView {
                Label("No Projects", systemImage: "folder")
            } description: {
                mayManage ? Text("Add a folder on this host for agents to work in.") : Text("Ask an administrator to add one, or to allow you to.")
            } actions: {
                if mayManage { Button("Add Project") { addingProject = true } }
            }
        }
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        // The shown list's own order, a button of its own before the menu, as Files' sort is.
        ToolbarItem(placement: .primaryAction) {
            Menu(showsTerminals ? "Sort Terminals" : "Sort Projects", systemImage: "arrow.up.arrow.down") {
                Group {
                    if showsTerminals { SortTerminalsPicker(sort: $terminalSort) } else { SortProjectsPicker(sort: $sort) }
                }
                .pickerStyle(.inline)
            }
        }
        ToolbarItem(placement: .primaryAction) {
            Menu("More", systemImage: moreSymbol) {
                // What is about the shown list only: projects, under Projects.
                if !showsTerminals {
                    if mayManage {
                        Button("Add Project…", systemImage: "folder.badge.plus") { addingProject = true }
                    }
                    Button("All Projects", systemImage: "folder") { showProjects() }
                }
                // Here, on the host's own screen, and not only in the hosts list's row menu, where few look.
                if host.may(.hostSettings) {
                    if !showsTerminals { Divider() }
                    Button("Host Settings", systemImage: "gearshape") { hostSettings = true }
                }
            }
        }
        ToolbarItem(placement: .primaryAction) {
            // The tab's own kind: one button, its words changed, so the Mac's toolbar is not given a new one disabled.
            Button(showsTerminals ? LocalizedStringKey("New Terminal") : "New Thread", systemImage: showsTerminals ? "apple.terminal" : "square.and.pencil") {
                if showsTerminals { newTerminal() } else { composing = Compose(projectID: nil) }
            }
                // Not while the projects are still being read, which its sheet does for itself: on the Mac, AppKit
                // throws adding a toolbar button to a split view disabled (NSToolbarItemGroupLayoutWrapper).
                .disabled(!showsTerminals && workspace.projects != nil && !canStart)
                .prominentGlassButton()
        }
    }

    /// Reads the lists every few seconds while the window is up; the account's marks and snoozes each time it comes back.
    private func live() async {
        guard scenePhase != .background else { return }
        async let account: Void = workspace.refreshAccount()
        if terminals == nil { terminals = HostTerminals(client: workspace.inaba.host(workspace.hostID).hostTerminals) }
        while !Task.isCancelled {
            await workspace.refresh()
            await terminals?.load()
            try? await Task.sleep(for: .seconds(3))
        }
        await account
    }

    /// Messages that say what was typed, asked once typing pauses.
    private func search() async {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard q.count >= 2 else { return hits = [] }
        try? await Task.sleep(for: .milliseconds(200))
        guard !Task.isCancelled else { return }
        if let r = try? await workspace.inaba.host(workspace.hostID).threads.searchThreads(request: .with { $0.query = q }).value() {
            hits = r.hits
        }
    }

    /// The projects sheet, at a project's threads when one is given.
    private func showProjects(_ id: String? = nil) {
        projectsPath = id.map { [$0] } ?? []
        allProjects = true
    }

    private func openNext() {
        composing = next
        next = nil
    }
}

/// How the projects are ordered: in the threads list's sort button and the Host menu.
struct SortProjectsPicker: View {
    @Binding var sort: ProjectSort

    var body: some View {
        Picker(selection: $sort) {
            Text("Most Recent").tag(ProjectSort.recent)
            Text("Name").tag(ProjectSort.name)
            Text("Date Added").tag(ProjectSort.created)
        } label: {
            Label("Sort Projects", systemImage: "arrow.up.arrow.down")
        }
    }
}

/// How the host's terminals are ordered.
@MainActor enum TerminalSort: String {
    case oldest, newest, name

    func sorted(_ list: [Inaba_V1_HostTerminal]) -> [Inaba_V1_HostTerminal] {
        switch self {
        // The host lists them oldest first.
        case .oldest: list
        case .newest: list.reversed()
        case .name: list.sorted { HostTerminals.name($0).localizedStandardCompare(HostTerminals.name($1)) == .orderedAscending }
        }
    }
}

/// How the terminals are ordered, in the threads list's sort button while Terminals is shown.
struct SortTerminalsPicker: View {
    @Binding var sort: TerminalSort

    var body: some View {
        Picker(selection: $sort) {
            Text("Oldest First").tag(TerminalSort.oldest)
            Text("Newest First").tag(TerminalSort.newest)
            Text("Name").tag(TerminalSort.name)
        } label: {
            Label("Sort Terminals", systemImage: "arrow.up.arrow.down")
        }
    }
}

/// A new thread to start, in a project or in one to pick.
struct Compose: Identifiable {
    let projectID: String?
    var id: String { projectID ?? "" }
}

/// A project's heading in the threads column: its picture, name and marks. A thread starts in it from its menu, or
/// from New Thread at the top.
struct ProjectHeader: View {
    let project: Inaba_V1_Project
    let working: Bool
    let muted: Muted?
    let people: [Inaba_V1_Presence]

    var body: some View {
        HStack(spacing: 8) {
            ProjectIcon(project: project)
            Text(verbatim: project.name).lineLimit(1)
            if project.pinned {
                Image(systemName: "pin.fill").imageScale(.small).foregroundStyle(.secondary).accessibilityLabel("Pinned")
            }
            if let muted { MutedMark(muted: muted) }
            Spacer(minLength: 4)
            PeopleStack(people: people)
            if working { ProgressView().controlSize(.small).accessibilityLabel("Working") }
        }
    }
}

/// One thread: what it is doing at a glance, its title, when it last moved, then what it is doing in
/// words and its agent. At the largest text sizes the date goes under the title rather than squeeze it.
struct ThreadRow: View {
    let thread: Inaba_V1_Thread
    let agent: String
    var unread = false
    var muted: Muted?
    var people: [Inaba_V1_Presence] = []
    /// The project's name, where the list mixes projects.
    var project: String?
    /// Its picture beside its name, where the list mixes projects.
    var projectIcon: Inaba_V1_Project?
    /// The thread open beside the list (iPad, Mac): its long title scrolls, as the open thread's does; others are cut.
    var selected = false
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            // Mail's unread dot, in the margin before the row's symbol.
            Circle().fill(unread ? Color.accentColor : .clear).frame(width: 8, height: 8).accessibilityHidden(true)
            ThreadGlyph(thread: thread)
            VStack(alignment: .leading, spacing: 3) {
                let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout())
                layout {
                    HStack(spacing: 4) {
                        Group {
                            if selected && !thread.title.isEmpty {
                                MarqueeText(text: thread.title, font: .body)
                            } else {
                                ThreadTitle(thread: thread).lineLimit(1)
                            }
                        }
                        .fontWeight(unread ? .semibold : nil)
                        if thread.isPinned { mark("pin.fill") }
                        if thread.isArchived { mark("archivebox") }
                        if let muted { MutedMark(muted: muted) }
                    }
                    if !typeSize.isAccessibilitySize { Spacer(minLength: 8) }
                    PeopleStack(people: people)
                    Text(thread.lastActive, format: .relative(presentation: .named)).font(.caption).foregroundStyle(.secondary)
                }
                HStack(spacing: 6) {
                    ThreadStateText(state: thread.state)
                    Text(verbatim: "·").foregroundStyle(.tertiary).accessibilityHidden(true)
                    if let projectIcon { ProjectIcon(project: projectIcon, size: 14) }
                    Text(verbatim: project ?? agent).foregroundStyle(.secondary)
                }
                .font(.caption)
                .lineLimit(1)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue(accessibility)
    }

    private func mark(_ symbol: String) -> some View {
        Image(systemName: symbol).imageScale(.small).foregroundStyle(.secondary).accessibilityHidden(true)
    }

    /// What the marks say, for VoiceOver.
    private var accessibility: String {
        [unread ? String(localized: "Unread") : nil,
         thread.isPinned ? String(localized: "Pinned") : nil,
         thread.isArchived ? String(localized: "Archived") : nil,
         muted != nil ? String(localized: "Muted") : nil].compactMap { $0 }.joined(separator: ", ")
    }
}

/// A row among threads that is not one, starting where their titles do: past the room of ThreadRow's dot and symbol.
private struct UnderTitles<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Color.clear.frame(width: 8, height: 8)
            ThreadGlyph(thread: Inaba_V1_Thread()).hidden()
            content
        }
    }
}

/// What a thread is at a glance: working, asking, failed, or its kind.
struct ThreadGlyph: View {
    let thread: Inaba_V1_Thread

    var body: some View {
        // In the room of the usual symbol, so titles start at one line whatever each thread is at.
        Image(systemName: "text.bubble").hidden().overlay {
            if thread.isWorking {
                ProgressView().controlSize(.small)
            } else {
                Image(systemName: Self.symbol(thread))
                    .foregroundStyle(thread.status == .waiting ? AnyShapeStyle(.blue) : thread.hasFailed ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
            }
        }
        .imageScale(.medium)
        .accessibilityHidden(true)
    }

    /// The same as a symbol alone, where a spinner cannot stand (a sidebar's tab, RootView).
    static func symbol(_ thread: Inaba_V1_Thread) -> String {
        if thread.isWorking {
            "progress.indicator"
        } else if thread.status == .waiting {
            "questionmark.circle.fill"
        } else if thread.hasFailed {
            "exclamationmark.circle.fill"
        } else if thread.mode == .terminal {
            "apple.terminal"
        } else {
            "text.bubble"
        }
    }
}

/// A thread's state in words: asking and failing in their colours, the rest quiet.
struct ThreadStateText: View {
    let state: ThreadState

    var body: some View {
        switch state {
        case .asks: Text("Needs you").foregroundStyle(.blue).fontWeight(.medium)
        case .working(let what): what.isEmpty ? Text("Working…").foregroundStyle(.secondary) : Text(verbatim: what).foregroundStyle(.secondary)
        case .waiting(let what, let more): (more > 0 ? Text("Waiting: \(what) and \(more) more…") : Text("Waiting: \(what)…")).foregroundStyle(.secondary).lineLimit(1)
        case .background(let n): Text("\(Int(n)) background agents").foregroundStyle(.secondary)
        case .failed: Text("Failed").foregroundStyle(.red)
        case .inTerminal: Text("In the terminal").foregroundStyle(.secondary)
        case .done: Text("Done").foregroundStyle(.secondary)
        case .notStarted: Text("Not started").foregroundStyle(.secondary)
        }
    }
}

/// A muted bell after a snoozed name, saying until when to VoiceOver.
struct MutedMark: View {
    let muted: Muted

    var body: some View {
        Image(systemName: "bell.slash.fill")
            .imageScale(.small)
            .foregroundStyle(.secondary)
            .accessibilityLabel(muted.until.map { Text("Muted until \(wakeTime($0))") } ?? Text("Muted"))
    }
}

/// When a snooze wakes: a weekday and time, and the date once it is more than a day away.
func wakeTime(_ date: Date) -> String {
    date.timeIntervalSinceNow > 86_400
        ? date.formatted(.dateTime.month(.abbreviated).day().weekday(.abbreviated).hour().minute())
        : date.formatted(.dateTime.weekday(.abbreviated).hour().minute())
}

/// A message that matched the search: who wrote it, the thread, and the words around the match.
struct SearchHitRow: View {
    let hit: Inaba_V1_SearchHit
    let thread: Inaba_V1_Thread?

    var body: some View {
        Label {
            VStack(alignment: .leading, spacing: 2) {
                if let thread { ThreadTitle(thread: thread).font(.subheadline.weight(.medium)) }
                Text(snippet).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            }
        } icon: {
            Image(systemName: hit.kind == "user" ? "person" : "sparkles")
                .accessibilityLabel(hit.kind == "user" ? Text("You") : Text("Agent"))
        }
    }

    /// The match in bold; its place is counted in UTF-16, as the server says it.
    private var snippet: AttributedString {
        var a = AttributedString(hit.snippet)
        let range = NSRange(location: Int(hit.matchStart), length: Int(hit.matchEnd) - Int(hit.matchStart))
        if hit.matchEnd > hit.matchStart, let r = Range(range, in: a) {
            a[r].inlinePresentationIntent = .stronglyEmphasized
            a[r].foregroundColor = .primary
        }
        return a
    }
}

/// Who else is here: up to three initials, then how many more.
struct PeopleStack: View {
    let people: [Inaba_V1_Presence]
    @ScaledMetric(relativeTo: .caption) private var metric = 18.0
    private var size: CGFloat { metric * idiomScale }

    var body: some View {
        // One circle a person, however many tabs they have open.
        let unique = people.reduce(into: [Inaba_V1_Presence]()) { all, p in if !all.contains(where: { $0.userID == p.userID }) { all.append(p) } }
        if !unique.isEmpty {
            HStack(spacing: -size / 3) {
                ForEach(unique.prefix(3), id: \.userID) { p in
                    Avatar(id: p.userID, url: p.avatarURL, name: p.name, size: 18)
                        .overlay(Circle().stroke(Color(uiColor: .systemBackground), lineWidth: 1.5))
                }
                if unique.count > 3 {
                    Text(verbatim: "+\(unique.count - 3)").font(.caption2).foregroundStyle(.secondary).padding(.leading, size / 2)
                }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("Here: \(unique.map(\.name).formatted(.list(type: .and)))"))
        }
    }
}

/// The host dropped while open: what is on screen stays, and this says it is coming back.
struct ReconnectingBanner: View {
    let name: String

    var body: some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.small)
            Text("Reconnecting to \(name)…").font(.footnote)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glass(in: .capsule)
        .padding(.top, 4)
        .accessibilityElement(children: .combine)
    }
}

private extension View {
    /// The list's own search field, where it has one.
    @ViewBuilder func hostSearch(_ on: Bool, text: Binding<String>, prompt: Text) -> some View {
        if on { searchable(text: text, prompt: prompt) } else { self }
    }
}
