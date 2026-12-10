import InabaAPI
import SwiftUI

// Entry points of the Git area; the thread screen links here. Owned by the Git/Files work.

/// The changes of a thread's folder: uncommitted, or one turn's (from and to, a TurnChanges event's before and after).
/// Every changed file in one scroll, each folding on its own, with committing, branches and the remote in the toolbar.
struct ChangesView: View {
    @Environment(Session.self) private var session
    @Environment(Conversation.self) private var conversation: Conversation?
    @Environment(\.horizontalSizeClass) private var sizeClass
    let host: Inaba_V1_Host
    let threadID: String
    var from = ""
    var to = ""
    /// The thread's turns that changed files, oldest first, to pick one from.
    var turns: [Inaba_V1_TurnChanges] = []
    /// Watching a thread someone else drives: its changes are read, not committed.
    var readOnly = false
    /// Bumped when a turn starts or ends, to read the status again.
    var reload = 0

    @State private var repo: GitRepo?
    /// The turn shown, by its after snapshot; empty shows what is not committed.
    @State private var scope: String?
    @State private var diff: (files: [DiffFile], truncated: Bool)?
    @State private var diffError = ""
    @State private var folded: Set<String> = []
    /// Large files shown on asking.
    @State private var shownLarge: Set<String> = []
    @State private var committing = false
    @State private var restoring = false
    @State private var naming = false
    @State private var branchName = ""
    @State private var refreshes = 0
    // How diffs are laid out is one's own taste, kept on this device.
    @AppStorage("diff.split") private var split = false
    @AppStorage("diff.wrap") private var wrap = false
    @AppStorage("diff.hideTests") private var hideTests = false
    @AppStorage("diff.ignoreWhitespace") private var ignoreWhitespace = false

    /// The turns to pick from: those given, and the one asked for even when it is not among them.
    private var allTurns: [Inaba_V1_TurnChanges] {
        guard !to.isEmpty, !turns.contains(where: { $0.after == to }) else { return turns }
        var t = Inaba_V1_TurnChanges()
        (t.before, t.after) = (from, to)
        return turns + [t]
    }
    private var shownScope: String { scope ?? to }
    private var turn: Inaba_V1_TurnChanges? { allTurns.first { $0.after == shownScope } }
    private var files: [DiffFile] { (diff?.files ?? []).filter { !hideTests || !Diff.isTest($0.path) } }

    var body: some View {
        Group {
            if let repo { content(repo) } else { ProgressView() }
        }
        .navigationTitle(repo?.status?.branch ?? String(localized: "Changes"))
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if repo == nil { repo = GitRepo(host: host, threadID: threadID, inaba: session.inaba, conversation: conversation) }
        }
        .task(id: "\(reload) \(refreshes) \(repo == nil)") { await repo?.load() }
        .task(id: "\(shownScope) \(ignoreWhitespace) \(refreshes) \(signature)") { await loadDiff() }
        // The inspector keeps this view when another turn's changes are opened in it: show that turn.
        .onChange(of: to) { scope = nil }
        .onChange(of: shownScope) { (diff, diffError, folded, shownLarge) = (nil, "", [], []) }
        .onChange(of: ignoreWhitespace) { (diff, diffError) = (nil, "") }
    }

    /// What the status says changed, so a status read again with the same files reads the diff no more.
    private var signature: String {
        guard let s = repo?.status else { return "" }
        return ([s.branch] + s.files.map { "\($0.path) \($0.state) \($0.additions) \($0.deletions)" }).joined(separator: "\n")
    }

    @ViewBuilder
    private func content(_ repo: GitRepo) -> some View {
        if let status = repo.status, !status.repository {
            ContentUnavailableView("Not a Git Repository", systemImage: "arrow.triangle.branch", description: Text("This thread's folder is not in a git repository."))
        } else if repo.status == nil, !repo.error.isEmpty {
            ContentUnavailableView {
                Label("Can't Read Changes", systemImage: "exclamationmark.triangle")
            } description: {
                Text(verbatim: repo.error)
            } actions: {
                Button("Try Again") { refreshes += 1 }
            }
        } else if let status = repo.status {
            changes(repo, status)
                .toolbar { toolbar(repo, status) }
                .toolbarTitleMenu { if !readOnly { BranchMenu(repo: repo) { naming = true } } }
                .newBranchAlert(isPresented: $naming, name: $branchName, repo: repo)
                .sheet(isPresented: $committing) { CommitSheet(repo: repo) }
                .confirmationDialog("Put the files back as they were before this turn?", isPresented: $restoring, titleVisibility: .visible) {
                    Button("Restore Files", role: .destructive) {
                        guard let before = turn?.before else { return }
                        Task { if await repo.restore(to: before) { scope = "" } }
                    }
                    Button("Keep", role: .cancel) {}
                } message: {
                    Text("Everything in this thread's folder goes back to how it was then, including changes made since. The conversation stays as it is. You can undo this right after.")
                }
                .edgeBar(.bottom) {
                    GitNoticeBanner(notice: Binding(get: { repo.notice }, set: { repo.notice = $0 }))
                }
                .animation(.default, value: repo.notice?.id)
        } else {
            ProgressView()
        }
    }

    private func changes(_ repo: GitRepo, _ status: Inaba_V1_GitStatus) -> some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0, pinnedViews: .sectionHeaders) {
                    summary(repo, status)
                    if turn == nil, status.files.isEmpty {
                        ContentUnavailableView("No Uncommitted Changes", systemImage: "checkmark.circle")
                    } else if diff == nil, diffError.isEmpty {
                        pending(turn == nil ? status.files : [])
                    } else if !diffError.isEmpty {
                        Label(diffError, systemImage: "exclamationmark.triangle").font(.footnote).padding()
                    } else if files.isEmpty {
                        Text("Nothing to show.").font(.footnote).foregroundStyle(.secondary).padding()
                    }
                    ForEach(files) { file in
                        Section {
                            if !folded.contains(file.path) {
                                if file.large, !shownLarge.contains(file.path) {
                                    Button { shownLarge.insert(file.path) } label: {
                                        Label("Large change. Show it", systemImage: "eye")
                                    }
                                    .font(.footnote)
                                    .padding()
                                } else {
                                    // Wrapped, a large file's rows are built as they scroll near, not all at once.
                                    DiffBody(file: file, split: split && sizeClass == .regular, wrap: wrap || file.large)
                                }
                                Divider()
                            }
                        } header: {
                            DiffFileHeader(file: file, folded: folded.contains(file.path)) { fold(file.path) }
                        }
                        .id(file.path)
                    }
                    if diff?.truncated == true {
                        Text("The diff is longer than can be shown here; this is its beginning.")
                            .font(.footnote).foregroundStyle(.secondary).padding()
                    }
                }
            }
            .refreshable {
                await repo.load()
                await loadDiff()
            }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) { viewOptions(proxy) }
            }
        }
    }

    /// What is shown, how much it changed, and where the branch stands against its upstream.
    private func summary(_ repo: GitRepo, _ status: Inaba_V1_GitStatus) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Group {
                    if let turn {
                        Text(turnName(turn))
                    } else {
                        Text("Uncommitted changes (\(status.files.count))")
                    }
                }
                .font(.subheadline.weight(.semibold))
                Spacer()
                if let turn, turn.files > 0 {
                    GitLineCounts(additions: Int(turn.additions), deletions: Int(turn.deletions))
                } else if turn == nil {
                    GitLineCounts(additions: Int(status.additions), deletions: Int(status.deletions))
                }
                GitAheadBehind(status: status)
            }
            if hideTests, let all = diff?.files.count, all > files.count {
                Text("\(all - files.count) test files hidden").font(.caption).foregroundStyle(.secondary)
            }
            if turn != nil, repo.restorable, !readOnly {
                Button("Restore Files to Before This Turn…", systemImage: "arrow.uturn.backward", role: .destructive) { restoring = true }
                    .font(.subheadline)
                    .disabled(repo.busy != nil)
            }
        }
        .padding(12)
    }

    private func turnName(_ t: Inaba_V1_TurnChanges) -> LocalizedStringKey {
        let n = (allTurns.firstIndex { $0.after == t.after } ?? 0) + 1
        if t.files == 0 { return "Turn \(n)" }
        return n == allTurns.count ? "Latest turn (\(n)) · \(Int(t.files)) files" : "Turn \(n) · \(Int(t.files)) files"
    }

    /// The files the status names, while their diff is on its way: on a slow link they are there long before it.
    private func pending(_ files: [Inaba_V1_GitStatus.File]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ProgressView().frame(maxWidth: .infinity).padding()
            ForEach(files, id: \.path) { f in
                HStack {
                    Text(verbatim: f.state.trimmingCharacters(in: .whitespaces)).font(.caption.monospaced()).foregroundStyle(.secondary)
                    Text(verbatim: f.path).font(.footnote.monospaced()).lineLimit(1).truncationMode(.middle)
                    Spacer()
                    GitLineCounts(additions: Int(f.additions), deletions: Int(f.deletions))
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
            }
        }
    }

    @ToolbarContentBuilder
    private func toolbar(_ repo: GitRepo, _ status: Inaba_V1_GitStatus) -> some ToolbarContent {
        if !readOnly {
            ToolbarItem(placement: .topBarTrailing) { GitActionsMenu(repo: repo) }
            if turn == nil, !status.files.isEmpty {
                if #available(iOS 26, macCatalyst 26, *) { ToolbarSpacer(.fixed, placement: .primaryAction) }
                ToolbarItem(placement: .primaryAction) {
                    // In words: no symbol says commit, and the system's checkmark says only "done".
                    Button("Commit…") { committing = true }
                        .prominentInBar()
                        .disabled(repo.busy != nil)
                }
            }
        }
    }

    /// What is shown and how: the scope, the layout, and a jump to each file.
    private func viewOptions(_ proxy: ScrollViewProxy) -> some View {
        Menu("View Options", systemImage: barSymbol("line.3.horizontal.decrease")) {
            if !allTurns.isEmpty {
                Picker("Changes Shown", selection: Binding(get: { shownScope }, set: { scope = $0 })) {
                    Text("Uncommitted Changes").tag("")
                    ForEach(allTurns.reversed(), id: \.after) { t in Text(turnName(t)).tag(t.after) }
                }
                .pickerStyle(.menu)
            }
            if sizeClass == .regular {
                Picker("Layout", selection: $split) {
                    Label("Unified", systemImage: "rectangle.split.1x2").tag(false)
                    Label("Side by Side", systemImage: "rectangle.split.2x1").tag(true)
                }
            }
            Section {
                Toggle("Wrap Lines", systemImage: "text.word.spacing", isOn: $wrap)
                Toggle("Hide Test Files", systemImage: "testtube.2", isOn: $hideTests)
                Toggle("Ignore Whitespace", systemImage: "space", isOn: $ignoreWhitespace)
            }
            Section {
                Button(folded.isEmpty ? "Collapse All" : "Expand All", systemImage: folded.isEmpty ? "rectangle.compress.vertical" : "rectangle.expand.vertical") {
                    folded = folded.isEmpty ? Set(files.map(\.path)) : []
                }
                if !files.isEmpty {
                    Menu("Go to File", systemImage: "list.bullet") {
                        ForEach(files) { f in
                            Button(f.path) {
                                folded.remove(f.path)
                                withAnimation { proxy.scrollTo(f.path, anchor: .top) }
                            }
                        }
                    }
                }
            }
        }
    }

    private func fold(_ path: String) {
        if folded.remove(path) == nil { folded.insert(path) }
    }

    private func loadDiff() async {
        guard let git = session.inaba?.host(host.id).git, repo?.status?.repository == true else { return }
        var req = Inaba_V1_GetGitDiffRequest()
        req.threadID = threadID
        req.ignoreWhitespace = ignoreWhitespace
        if let turn { (req.from, req.to) = (turn.before, turn.after) }
        switch await git.getDiff(request: req).result {
        case .success(let r):
            // A large diff takes a while to parse; not on the main actor.
            let files = await Task.detached { Diff.parse(r.diff) }.value
            guard !Task.isCancelled else { return }
            diff = (files, r.truncated)
            diffError = ""
        case .failure(let e):
            if !Task.isCancelled { diffError = Problem.describe(e) }
        }
    }
}

/// Branches, fetch, pull, push, commit and pull requests for a thread's folder.
struct GitView: View {
    @Environment(Session.self) private var session
    @Environment(Conversation.self) private var conversation: Conversation?
    let host: Inaba_V1_Host
    let threadID: String
    var readOnly = false
    /// Bumped when a turn starts or ends, to read the status again.
    var reload = 0
    @State private var repo: GitRepo?

    var body: some View {
        Group {
            if let repo, let status = repo.status, status.repository {
                GitForm(repo: repo, status: status, host: host, readOnly: readOnly)
            } else if let repo, repo.status?.repository == false {
                ContentUnavailableView("Not a Git Repository", systemImage: "arrow.triangle.branch", description: Text("This thread's folder is not in a git repository."))
            } else if let repo, !repo.error.isEmpty {
                ContentUnavailableView {
                    Label("Can't Read Git Status", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(verbatim: repo.error)
                } actions: {
                    Button("Try Again") { Task { await repo.load() } }
                }
            } else {
                ProgressView()
            }
        }
        .navigationTitle("Git")
        .task(id: reload) {
            if repo == nil { repo = GitRepo(host: host, threadID: threadID, inaba: session.inaba, conversation: conversation) }
            await repo?.load()
        }
    }
}
