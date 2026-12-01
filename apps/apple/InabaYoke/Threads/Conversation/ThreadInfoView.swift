import InabaAPI
import SwiftUI
import UIKit

/// Where a thread runs, at a glance: the host, the agent, the folder, its git branch (switched here) and
/// changes, and the background agents running now.
struct ThreadInfoView: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.openPanel) private var openPanel
    @Environment(\.watching) private var watching
    @State private var branches: [String] = []
    @State private var switching: String?

    var body: some View {
        let thread = conversation.thread
        Form {
            Section {
                LabeledContent("Host") {
                    HStack(spacing: 6) {
                        Text(verbatim: conversation.host.name)
                        Text(conversation.host.online ? "Online" : "Offline").foregroundStyle(.secondary)
                    }
                }
                LabeledContent("Agent") { Text(verbatim: conversation.providerName(thread.provider)) }
                CopyRow(title: "Folder", value: thread.cwd)
            }
            if let git = conversation.git, git.repository {
                Section("Git") {
                    // Switched by its driver alone: a watcher sees the branch, as on the web.
                    if branches.isEmpty || watching {
                        LabeledContent("Branch") { Text(verbatim: git.branch.isEmpty ? String(localized: "detached") : git.branch) }
                    } else {
                        Picker(selection: Binding(get: { switching ?? git.branch }, set: checkout)) {
                            ForEach(branches, id: \.self) { Text(verbatim: $0).tag($0) }
                            if !branches.contains(git.branch) { Text(verbatim: git.branch.isEmpty ? String(localized: "detached") : git.branch).tag(git.branch) }
                        } label: {
                            HStack {
                                Text("Branch")
                                if switching != nil { ProgressView().controlSize(.small) }
                            }
                        }
                        .disabled(switching != nil)
                    }
                    Button {
                        openPanel(.changes(from: "", to: ""))
                    } label: {
                        HStack {
                            Text(git.files.isEmpty ? "No changes" : "\(git.files.count) changed files")
                            Spacer()
                            if !git.files.isEmpty { GitLineCounts(additions: Int(git.additions), deletions: Int(git.deletions)) }
                        }
                    }
                }
            }
            RunningAgentsSection()
        }
        .navigationTitle("Info")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: conversation.git?.branch) {
            var req = Inaba_V1_ListBranchesRequest()
            req.threadID = conversation.id
            branches = (try? await conversation.inaba.host(conversation.host.id).git.listBranches(request: req).value().branches) ?? []
        }
    }

    private func checkout(_ branch: String) {
        guard switching == nil, branch != conversation.git?.branch else { return }
        switching = branch
        Task {
            var req = Inaba_V1_GitCheckoutRequest()
            (req.threadID, req.branch) = (conversation.id, branch)
            do {
                _ = try await conversation.inaba.host(conversation.host.id).git.checkout(request: req).value()
            } catch {
                conversation.problem = Problem.describe(error)
            }
            await conversation.loadGit()
            switching = nil
        }
    }
}
