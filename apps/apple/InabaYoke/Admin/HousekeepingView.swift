import InabaAPI
import SwiftUI

/// What the server keeps that may be cleared: its database and expired sign-ins. Each host's own is in its Host Settings.
struct HousekeepingView: View {
    @Environment(Session.self) private var session
    @State private var server: Inaba_V1_ServerHousekeeping?
    @State private var busy = ""
    @State private var problem: String?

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
        }
        .navigationTitle("Housekeeping")
        .refreshable { await load() }
        .task { await load() }
        .problemAlert($problem)
    }

    private func action(_ title: LocalizedStringKey, id: String, _ run: @escaping () async -> Void) -> some View {
        Button {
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
}
