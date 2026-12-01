import InabaAPI
import SwiftUI

/// The open thread's screen: its header, the conversation and the composer, and what opens from them.
struct ConversationScreen: View {
    @Bindable var conversation: Conversation
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var panel: Panel?
    @State private var renaming = false
    @State private var ending = false
    @State private var settings = false
    @State private var finding = false
    @State private var page: WebPage?

    var body: some View {
        content
            .safeAreaInset(edge: .top, spacing: 0) {
                // The list's copy is shown, but the host keeps failing to say more.
                if !conversation.fresh, conversation.failures > 1, let error = conversation.loadError {
                    HStack {
                        Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle.fill") }
                            .font(.footnote)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Button("Try Again") { conversation.retry() }.buttonStyle(.bordered).controlSize(.small)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)
                    .background(.regularMaterial)
                }
            }
            .navigationTitle(Text(verbatim: conversation.name))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .searchable(text: $conversation.findQuery, isPresented: $finding, placement: .toolbar, prompt: Text("Find in Conversation"))
            .onSubmit(of: .search) { conversation.findStep(1) }
            .inspector(isPresented: Binding(get: { panel != nil }, set: { if !$0 { panel = nil } })) {
                NavigationStack {
                    panelContent
                        .toolbar {
                            ToolbarItem(placement: .confirmationAction) { Button("Done") { panel = nil } }
                        }
                }
                .inspectorColumnWidth(min: 320, ideal: 440)
            }
            .sheet(isPresented: $settings) { ThreadSettingsView() }
            .sheet(item: $page) { SafariView(url: $0.url).ignoresSafeArea() }
            .alert("Something Went Wrong", isPresented: Binding(get: { conversation.problem != nil }, set: { if !$0 { conversation.problem = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(verbatim: conversation.problem ?? "")
            }
            .confirmationDialog(Text("End \(conversation.name)?"), isPresented: $ending, titleVisibility: .visible) {
                Button("End Thread", role: .destructive) { Task { await conversation.end() } }
            } message: {
                Text("Its process is stopped and the thread is removed from this host. Files it changed stay as they are.")
            }
            .modifier(RenameAlert(isPresented: $renaming))
            .environment(\.openPanel, OpenPanel { panel = $0 })
            .environment(\.findQuery, finding ? conversation.findQuery : "")
            .environment(\.openURL, OpenURLAction { url in
                #if targetEnvironment(macCatalyst)
                return .systemAction
                #else
                guard FormSchema.webURL(url.absoluteString) != nil else { return .systemAction }
                page = WebPage(url: url)
                return .handled
                #endif
            })
            .onChange(of: scenePhase, initial: true) { _, phase in conversation.active = phase == .active }
            .onChange(of: finding) { _, now in if !now { conversation.findQuery = "" } }
    }

    @ViewBuilder private var content: some View {
        if conversation.thread.mode == .terminal {
            ContentUnavailableView("In the Terminal", systemImage: "terminal", description: Text("This thread runs in its agent's terminal, which yoke does not show yet."))
        } else {
            Transcript()
                .safeAreaInset(edge: .bottom, spacing: 0) { Composer().background(.bar) }
        }
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .principal) { header }
        ToolbarItemGroup(placement: .primaryAction) {
            if finding {
                let total = conversation.findHits.reduce(0) { $0 + $1.count }
                let at = total == 0 ? 0 : min(conversation.findIndex, total - 1) + 1
                Text(verbatim: "\(at)/\(total)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .accessibilityLabel(Text("Match \(at) of \(total)"))
                Button("Previous Match", systemImage: "chevron.up") { conversation.findStep(-1) }
                    .keyboardShortcut("g", modifiers: [.command, .shift])
                    .disabled(total == 0)
                Button("Next Match", systemImage: "chevron.down") { conversation.findStep(1) }
                    .keyboardShortcut("g", modifiers: .command)
                    .disabled(total == 0)
            }
            if let status = conversation.git, status.repository { changesButton(status) }
            Button("Find in Conversation", systemImage: "magnifyingglass") { finding = true }
                .keyboardShortcut("f", modifiers: .command)
            Menu {
                ThreadMenu(renaming: $renaming, ending: $ending, settings: $settings)
            } label: {
                Label("More", systemImage: "ellipsis.circle")
            }
        }
    }

    private var header: some View {
        VStack(spacing: 0) {
            HStack(spacing: 5) {
                if conversation.working {
                    ProgressView().controlSize(.mini)
                } else if conversation.failed {
                    Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.red).imageScale(.small)
                }
                Text(verbatim: conversation.name).font(.headline).lineLimit(1)
            }
            Text(verbatim: [conversation.project?.name, state].compactMap { $0 }.joined(separator: " · "))
                .font(.caption)
                .foregroundStyle(conversation.failed ? .red : .secondary)
                .lineLimit(1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }

    /// One line on what the thread is doing now, or how it was left.
    private var state: String {
        let t = conversation.thread
        if t.status == .waiting { return String(localized: "Waiting for your answer") }
        if t.status == .running { return t.activity.isEmpty ? String(localized: "Working…") : t.activity }
        if t.backgroundAgents > 0 { return String(localized: "\(t.backgroundAgents) background tasks running…") }
        if conversation.failed { return String(localized: "Failed") }
        if t.mode == .terminal { return String(localized: "In the terminal") }
        return t.activitySeq > 0 ? String(localized: "Done") : String(localized: "Not started")
    }

    /// The folder's changes: the branch and line counts where there is room, an icon with a dot where there is not.
    private func changesButton(_ status: Inaba_V1_GitStatus) -> some View {
        Button {
            panel = panel == .changes(from: "", to: "") ? nil : .changes(from: "", to: "")
        } label: {
            if sizeClass == .compact {
                Image(systemName: "arrow.triangle.branch")
                    .overlay(alignment: .topTrailing) {
                        if !status.files.isEmpty { Circle().fill(.tint).frame(width: 6, height: 6).offset(x: 3, y: -2) }
                    }
            } else {
                HStack(spacing: 6) {
                    Image(systemName: "arrow.triangle.branch")
                    Text(verbatim: status.branch).lineLimit(1).frame(maxWidth: 140)
                    if !status.files.isEmpty { LineCounts(additions: status.additions, deletions: status.deletions) }
                }
            }
        }
        .accessibilityLabel(Text("Changes"))
        .accessibilityValue(Text("\(status.files.count) changed files"))
    }

    @ViewBuilder private var panelContent: some View {
        let host = conversation.host
        switch panel {
        case .changes(let from, let to): ChangesView(host: host, threadID: conversation.id, from: from, to: to)
        case .git: GitView(host: host, threadID: conversation.id)
        case .files: FilesView(host: host, threadID: conversation.id)
        case .info: ThreadInfoView()
        case nil: EmptyView()
        }
    }
}
