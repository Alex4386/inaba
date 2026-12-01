import InabaAPI
import SwiftUI

/// The branch picker, and a new branch from a name: the title menu of the changes screen.
struct BranchMenu: View {
    let repo: GitRepo
    /// Asks for the new branch's name; a menu's own alert would go with the menu.
    let newBranch: () -> Void

    var body: some View {
        if repo.onBranch, let status = repo.status {
            Picker("Branch", selection: Binding(get: { status.branch }, set: { b in Task { await repo.checkout(b) } })) {
                ForEach(repo.branches, id: \.self) { Text(verbatim: $0).tag($0) }
            }
            .disabled(repo.busy != nil)
        }
        Button("New Branch…", systemImage: "plus", action: newBranch)
            .disabled(repo.busy != nil)
    }
}

extension View {
    /// Asks for a branch name, then creates the branch from the current commit and switches to it.
    func newBranchAlert(isPresented: Binding<Bool>, name: Binding<String>, repo: GitRepo) -> some View {
        alert("New Branch", isPresented: isPresented) {
            TextField("Branch name", text: name)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button("Create") {
                let branch = name.wrappedValue.trimmingCharacters(in: .whitespaces)
                name.wrappedValue = ""
                guard !branch.isEmpty else { return }
                Task { await repo.checkout(branch, create: true) }
            }
            Button("Cancel", role: .cancel) { name.wrappedValue = "" }
        } message: {
            Text("Made from the current commit, and checked out.")
        }
    }
}

/// Fetch, pull and push, and opening a pull request: the remote, in one menu.
struct GitActionsMenu: View {
    let repo: GitRepo
    @State private var openingPR = false
    @State private var naming = false
    @State private var name = ""

    var body: some View {
        Menu {
            if let status = repo.status {
                Section {
                    Button("Fetch", systemImage: "arrow.triangle.2.circlepath") { Task { await repo.fetch() } }
                    // Fast-forward only on the host, so nothing is merged and no confirm is needed.
                    if !status.upstream.isEmpty {
                        Button("Pull", systemImage: "arrow.down.circle") { Task { await repo.pull() } }
                            .disabled(repo.running || status.behind == 0)
                    }
                    // Commits the remote does not have yet, or a branch it has never seen.
                    if status.ahead > 0 || status.upstream.isEmpty {
                        Button("Push", systemImage: "arrow.up.circle") { Task { await repo.push() } }
                    }
                }
                Section {
                    if repo.onBranch {
                        Button("Open a Pull Request…", systemImage: "arrow.triangle.pull") { openingPR = true }
                    }
                    Button("New Branch…", systemImage: "plus") { naming = true }
                }
            }
        } label: {
            if repo.busy != nil {
                ProgressView()
            } else {
                Label("Git", systemImage: "ellipsis.circle")
            }
        }
        .disabled(repo.busy != nil)
        .sheet(isPresented: $openingPR) { PullRequestSheet(repo: repo) }
        .newBranchAlert(isPresented: $naming, name: $name, repo: repo)
    }
}

/// A message, then Commit or Commit & Push: every uncommitted change goes in, as the web UI commits.
struct CommitSheet: View {
    let repo: GitRepo
    @Environment(\.dismiss) private var dismiss
    @State private var message = ""
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Commit message", text: $message, axis: .vertical)
                        .lineLimit(3...10)
                        .focused($focused)
                } footer: {
                    if let s = repo.status {
                        Text("Commits all \(s.files.count) changed files.")
                    }
                }
                Section {
                    button("Commit", action: .commit, push: false)
                        .keyboardShortcut(.return, modifiers: .command)
                    button("Commit & Push", action: .commitPush, push: true)
                        .keyboardShortcut(.return, modifiers: [.command, .shift])
                }
            }
            .navigationTitle("Commit")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
            }
            .onAppear { focused = true }
            // The view behind has its own, but the sheet covers it: a failure is said here.
            .safeAreaInset(edge: .bottom) {
                GitNoticeBanner(notice: Binding(get: { repo.notice }, set: { repo.notice = $0 }))
            }
            .animation(.default, value: repo.notice?.id)
        }
        .presentationDetents([.medium, .large])
        .interactiveDismissDisabled(repo.busy != nil)
    }

    private func button(_ title: LocalizedStringKey, action: GitRepo.Action, push: Bool) -> some View {
        Button {
            Task { if await repo.commit(message: message, push: push) { dismiss() } }
        } label: {
            HStack {
                Text(title)
                Spacer()
                if repo.busy == action { ProgressView() }
            }
        }
        .disabled(message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || repo.busy != nil)
    }
}

/// Opens a pull request for the current branch with gh on the host, which pushes the branch first when needed.
struct PullRequestSheet: View {
    let repo: GitRepo
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var title = ""
    @State private var text = ""
    /// Empty for the repository's default branch.
    @State private var base = ""
    @State private var draft = false

    var body: some View {
        let branch = repo.status?.branch ?? ""
        NavigationStack {
            Form {
                Section {
                    TextField("Title", text: $title)
                    TextField("Description", text: $text, axis: .vertical).lineLimit(4...12)
                } footer: {
                    Text("Leave the title empty to take the title and description from the commits.")
                }
                Section {
                    Picker("Base Branch", selection: $base) {
                        Text("Repository Default").tag("")
                        ForEach(repo.branches.filter { $0 != branch }, id: \.self) { Text(verbatim: $0).tag($0) }
                    }
                    Toggle("Open as a Draft", isOn: $draft)
                } footer: {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("From \(branch), into the base branch. The branch is pushed first if needed. Uses the GitHub CLI (gh) on the host.")
                        if let n = repo.status?.files.count, n > 0 {
                            Text("\(n) uncommitted files are not included. Commit them first to add them.").foregroundStyle(.orange)
                        }
                    }
                }
            }
            .navigationTitle("Pull Request")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if repo.busy == .pullRequest {
                        ProgressView()
                    } else {
                        Button("Open") {
                            Task {
                                let ok = await repo.pullRequest(title: title, body: text, base: base, draft: draft) { openURL($0) }
                                if ok { dismiss() }
                            }
                        }
                        .disabled(repo.busy != nil)
                    }
                }
            }
            // The view behind has its own, but the sheet covers it: a failure is said here.
            .safeAreaInset(edge: .bottom) {
                GitNoticeBanner(notice: Binding(get: { repo.notice }, set: { repo.notice = $0 }))
            }
            .animation(.default, value: repo.notice?.id)
        }
        .interactiveDismissDisabled(repo.busy != nil)
    }
}

/// The folder's git, as a form: its branch, its remote, its changes and pull requests.
struct GitForm: View {
    let repo: GitRepo
    let status: Inaba_V1_GitStatus
    let host: Inaba_V1_Host
    let readOnly: Bool
    @State private var naming = false
    @State private var name = ""
    @State private var committing = false
    @State private var openingPR = false

    var body: some View {
        Form {
            Section("Branch") {
                if repo.onBranch {
                    Picker("Branch", selection: Binding(get: { status.branch }, set: { b in Task { await repo.checkout(b) } })) {
                        ForEach(repo.branches, id: \.self) { Text(verbatim: $0).tag($0) }
                    }
                } else {
                    LabeledContent("Detached") { Text(verbatim: status.branch).monospaced() }
                }
                Button("New Branch…", systemImage: "plus") { naming = true }
            }
            .disabled(readOnly || repo.busy != nil)
            Section {
                LabeledContent("Upstream") {
                    if status.upstream.isEmpty { Text("None") } else { Text(verbatim: status.upstream) }
                }
                if !status.upstream.isEmpty {
                    LabeledContent("Ahead") { Text(verbatim: "\(status.ahead)") }
                    LabeledContent("Behind") { Text(verbatim: "\(status.behind)") }
                }
                action("Fetch", .fetch) { await repo.fetch() }
                if !status.upstream.isEmpty {
                    action("Pull", .pull) { await repo.pull() }.disabled(repo.running || status.behind == 0)
                }
                if status.ahead > 0 || status.upstream.isEmpty {
                    action("Push", .push) { await repo.push() }
                }
            } header: {
                Text("Remote")
            } footer: {
                Text("Pull only fast-forwards; nothing is merged.")
            }
            .disabled(readOnly || repo.busy != nil)
            Section("Changes") {
                NavigationLink {
                    ChangesView(host: host, threadID: repo.threadID, readOnly: readOnly)
                } label: {
                    HStack {
                        Text("Uncommitted changes (\(status.files.count))")
                        Spacer()
                        GitLineCounts(additions: Int(status.additions), deletions: Int(status.deletions))
                    }
                }
                if !readOnly, !status.files.isEmpty {
                    Button("Commit…", systemImage: "checkmark.circle") { committing = true }.disabled(repo.busy != nil)
                }
                if !readOnly, repo.onBranch {
                    Button("Open a Pull Request…", systemImage: "arrow.triangle.pull") { openingPR = true }.disabled(repo.busy != nil)
                }
            }
        }
        .refreshable { await repo.load() }
        .newBranchAlert(isPresented: $naming, name: $name, repo: repo)
        .sheet(isPresented: $committing) { CommitSheet(repo: repo) }
        .sheet(isPresented: $openingPR) { PullRequestSheet(repo: repo) }
        .safeAreaInset(edge: .bottom) {
            GitNoticeBanner(notice: Binding(get: { repo.notice }, set: { repo.notice = $0 }))
        }
        .animation(.default, value: repo.notice?.id)
    }

    private func action(_ title: LocalizedStringKey, _ kind: GitRepo.Action, run: @escaping () async -> Void) -> some View {
        Button { Task { await run() } } label: {
            HStack {
                Text(title)
                Spacer()
                if repo.busy == kind { ProgressView() }
            }
        }
    }
}
