import InabaAPI
import SwiftUI

/// What the server and each host keep that may be cleared: databases, expired sign-ins, worktrees and snapshots.
struct HousekeepingView: View {
    @Environment(Session.self) private var session
    @State private var server: Inaba_V1_ServerHousekeeping?
    @State private var hosts: [Inaba_V1_Host] = []
    @State private var hostID = ""
    @State private var kept: Inaba_V1_Housekeeping?
    @State private var busy = ""
    @State private var confirmWorktrees = false
    @State private var confirmSnapshots = false
    @State private var notice: String?
    @State private var problem: String?

    private var leftover: [Inaba_V1_Housekeeping.Worktree] { kept?.worktrees.filter { $0.threadID.isEmpty } ?? [] }

    var body: some View {
        Form {
            Section("Server") {
                if let s = server {
                    LabeledContent("Database") { Text(verbatim: Amount.bytes(s.databaseBytes)) }
                    action("Compact Database", id: "server-compact") { await cleanServer(compact: true) }
                    LabeledContent("Expired Sign-Ins and Tokens") { Text(s.expiredTokens, format: .number) }
                    LabeledContent("Active Browser Sign-Ins") { Text(s.activeSignIns, format: .number) }
                    action("Delete Expired", id: "server-expired") { await cleanServer(compact: false) }
                        .disabled(s.expiredTokens == 0)
                } else {
                    ProgressView()
                }
            }
            Section {
                Picker("Host", selection: $hostID) {
                    ForEach(hosts, id: \.id) { Text(verbatim: $0.name).tag($0.id) }
                }
                if let k = kept {
                    LabeledContent("Database") { Text(verbatim: Amount.bytes(k.databaseBytes)) }
                    action("Compact Database", id: "host-compact") { var r = Inaba_V1_CleanUpRequest(); r.compactDatabase = true; await cleanHost(r) }
                } else if !hostID.isEmpty {
                    ProgressView()
                }
            } header: {
                Text("Host")
            } footer: {
                if hosts.isEmpty { Text("No host is online.") }
            }
            if let k = kept {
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
            }
        }
        .navigationTitle("Housekeeping")
        .refreshable { await load(); await loadHost() }
        .task { await load() }
        .task(id: hostID) { await loadHost() }
        .confirmationDialog("Remove leftover worktrees?", isPresented: $confirmWorktrees, titleVisibility: .visible) {
            Button("Remove, Keeping Uncommitted Ones", role: .destructive) { Task { var r = Inaba_V1_CleanUpRequest(); r.leftoverWorktrees = true; await cleanHost(r) } }
            if leftover.contains(where: \.dirty) {
                Button("Remove All, Discarding Changes", role: .destructive) { Task { var r = Inaba_V1_CleanUpRequest(); (r.leftoverWorktrees, r.discardChanges) = (true, true); await cleanHost(r) } }
            }
        } message: {
            Text("Worktrees no thread uses are deleted from the host's disk. Their branches stay.")
        }
        // Restore points cannot be made again, and this is rare: asked first, as the worktrees are.
        .confirmationDialog("Remove leftover snapshots?", isPresented: $confirmSnapshots, titleVisibility: .visible) {
            Button("Remove", role: .destructive) { Task { var r = Inaba_V1_CleanUpRequest(); r.leftoverSnapshots = true; await cleanHost(r) } }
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
        switch await inaba.admin.getServerHousekeeping(request: Inaba_V1_GetServerHousekeepingRequest()).result {
        case .success(let s): server = s
        case .failure(let e): problem = Problem.describe(e)
        }
        var req = Inaba_V1_ListHostsRequest()
        req.all = true
        if let r = try? await inaba.hosts.listHosts(request: req).value() {
            hosts = r.hosts.filter(\.online).sorted { $0.name.localizedLowercase < $1.name.localizedLowercase }
            // Picking a host reads it, through the task on hostID.
            if !hosts.contains(where: { $0.id == hostID }) { hostID = hosts.first?.id ?? "" }
        }
    }

    private func loadHost() async {
        guard let inaba = session.inaba, !hostID.isEmpty else { kept = nil; return }
        switch await inaba.host(hostID).housekeeping.getHousekeeping(request: Inaba_V1_GetHousekeepingRequest()).result {
        case .success(let k): kept = k
        case .failure(let e): (kept, problem) = (nil, Problem.describe(e))
        }
    }

    private func cleanServer(compact: Bool) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_CleanUpServerRequest()
        (req.compactDatabase, req.expiredTokens) = (compact, !compact)
        switch await inaba.admin.cleanUpServer(request: req).result {
        case .success(let s): server = s
        case .failure(let e): problem = Problem.describe(e)
        }
    }

    private func cleanHost(_ req: Inaba_V1_CleanUpRequest) async {
        guard let inaba = session.inaba, !hostID.isEmpty else { return }
        switch await inaba.host(hostID).housekeeping.cleanUp(request: req).result {
        case .success(let r):
            kept = r.housekeeping
            if !r.kept.isEmpty { notice = r.kept.joined(separator: "\n") }
        case .failure(let e): problem = Problem.describe(e)
        }
    }
}
