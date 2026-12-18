import InabaAPI
import SwiftUI

/// What one host keeps that may be cleared: its database, worktrees and snapshots. For anyone the host grants housekeeping.
struct HostHousekeepingView: View {
    let host: Inaba_V1_Host
    @Environment(Session.self) private var session
    @State private var kept: Inaba_V1_Housekeeping?
    @State private var busy = ""
    @State private var confirmWorktrees = false
    @State private var confirmSnapshots = false
    @State private var notice: String?
    @State private var problem: String?

    private var leftover: [Inaba_V1_Housekeeping.Worktree] { kept?.worktrees.filter { $0.threadID.isEmpty } ?? [] }

    var body: some View {
        Form {
            if let k = kept {
                Section {
                    LabeledContent("Database") { Text(verbatim: Amount.bytes(k.databaseBytes)) }
                    action("Compact Database", id: "compact") { var r = Inaba_V1_CleanUpRequest(); r.compactDatabase = true; await clean(r) }
                }
                Section {
                    ForEach(k.worktrees, id: \.path) { w in
                        VStack(alignment: .leading, spacing: 3) {
                            Text(verbatim: w.threadTitle.isEmpty ? w.path : w.threadTitle).lineLimit(2)
                            HStack(spacing: 6) {
                                if !w.branch.isEmpty { Label { Text(verbatim: w.branch) } icon: { Image(systemName: "arrow.triangle.branch") } }
                                if w.threadID.isEmpty { Text("Leftover").foregroundStyle(.orange) }
                                if w.dirty { Text("Uncommitted changes").foregroundStyle(.red) }
                            }
                            .font(.caption).foregroundStyle(.secondary)
                        }
                        .accessibilityElement(children: .combine)
                    }
                    action("Remove Leftover Worktrees", id: "worktrees", role: .destructive) { confirmWorktrees = true }
                        .disabled(leftover.isEmpty)
                } header: {
                    Text("Worktrees")
                } footer: {
                    Text("Worktrees inaba made for threads. Leftover ones no thread uses any more; their branches are kept.")
                }
                Section("Snapshots") {
                    ForEach(k.snapshots, id: \.repository) { s in
                        LabeledContent {
                            Text("\(s.leftoverRefs) of \(s.refs) leftover")
                        } label: {
                            Text(verbatim: s.repository).font(.caption.monospaced()).lineLimit(2)
                        }
                    }
                    action("Remove Leftover Snapshots", id: "snapshots", role: .destructive) { confirmSnapshots = true }
                        .disabled(!k.snapshots.contains { $0.leftoverRefs > 0 })
                }
            } else {
                ProgressView()
            }
        }
        .navigationTitle("Housekeeping")
        .refreshable { await load() }
        .task { await load() }
        .confirmationDialog("Remove leftover worktrees?", isPresented: $confirmWorktrees, titleVisibility: .visible) {
            Button("Remove, Keeping Uncommitted Ones", role: .destructive) { Task { var r = Inaba_V1_CleanUpRequest(); r.leftoverWorktrees = true; await clean(r) } }
            if leftover.contains(where: \.dirty) {
                Button("Remove All, Discarding Changes", role: .destructive) { Task { var r = Inaba_V1_CleanUpRequest(); (r.leftoverWorktrees, r.discardChanges) = (true, true); await clean(r) } }
            }
        } message: {
            Text("Worktrees no thread uses are deleted from the host's disk. Their branches stay.")
        }
        // Restore points cannot be made again, and this is rare: asked first, as the worktrees are.
        .confirmationDialog("Remove leftover snapshots?", isPresented: $confirmSnapshots, titleVisibility: .visible) {
            Button("Remove", role: .destructive) { Task { var r = Inaba_V1_CleanUpRequest(); r.leftoverSnapshots = true; await clean(r) } }
        } message: {
            Text("The restore points of threads that have ended are deleted. They can't be brought back.")
        }
        .alert("Some Things Were Kept", isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(verbatim: notice ?? "")
        }
        .problemAlert($problem)
    }

    private func action(_ title: LocalizedStringKey, id: String, role: ButtonRole? = nil, _ run: @escaping () async -> Void) -> some View {
        Button(role: role) {
            Task {
                busy = id
                await run()
                busy = ""
            }
        } label: {
            HStack { Text(title); if busy == id { Spacer(); ProgressView() } }
        }
        .disabled(!busy.isEmpty)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).housekeeping.getHousekeeping(request: Inaba_V1_GetHousekeepingRequest()).result {
        case .success(let k): kept = k
        case .failure(let e): problem = Problem.describe(e)
        }
    }

    private func clean(_ req: Inaba_V1_CleanUpRequest) async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).housekeeping.cleanUp(request: req).result {
        case .success(let r):
            kept = r.housekeeping
            if !r.kept.isEmpty { notice = r.kept.joined(separator: "\n") }
        case .failure(let e): problem = Problem.describe(e)
        }
    }
}
