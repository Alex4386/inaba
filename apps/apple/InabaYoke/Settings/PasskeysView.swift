import InabaAPI
import SwiftUI

/// The account's passkeys, to remove. They are added in the web UI: an app makes passkeys only for
/// domains associated with it, and each self-hosted server is its own domain.
struct PasskeysView: View {
    @Environment(Session.self) private var session
    @State private var passkeys: [Inaba_V1_Passkey]?
    @State private var error = ""
    @State private var removing: Inaba_V1_Passkey?
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(passkeys ?? [], id: \.id) { k in
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: k.name)
                            Text("Added \(k.createdAt.date.formatted(date: .abbreviated, time: .shortened))")
                                .font(.caption).foregroundStyle(.secondary)
                            if k.hasLastUsedAt {
                                Text("Last used \(k.lastUsedAt.date.formatted(.relative(presentation: .named)))")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    } icon: {
                        Image(systemName: "person.badge.key")
                    }
                    .swipeActions {
                        Button("Remove", systemImage: "trash", role: .destructive) { removing = k }
                    }
                    .contextMenu {
                        Button("Remove", systemImage: "trash", role: .destructive) { removing = k }
                    }
                }
            } footer: {
                if passkeys?.isEmpty == false {
                    Text("Passkeys sign you in with your device's lock instead of a password. Add one in the web UI: yoke can make passkeys only for servers whose domain is associated with the app.")
                }
            }
        }
        .overlay {
            if let passkeys, passkeys.isEmpty {
                ContentUnavailableView("No Passkeys", systemImage: "person.badge.key", description: Text("Add one in the web UI: yoke can make passkeys only for servers whose domain is associated with the app."))
            } else {
                LoadingOverlay(loaded: passkeys != nil, error: error, retry: load)
            }
        }
        .navigationTitle("Passkeys")
        .refreshable { await load() }
        .task { await load() }
        .confirmationDialog(Text(verbatim: removing?.name ?? ""), isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), titleVisibility: .visible, presenting: removing) { k in
            Button("Remove Passkey", role: .destructive) { Task { await remove(k) } }
        } message: { _ in
            Text("It will no longer sign you in. Remove it from the device too.")
        }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            passkeys = try await inaba.auth.listPasskeys(request: Inaba_V1_ListPasskeysRequest()).value().passkeys
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func remove(_ k: Inaba_V1_Passkey) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeletePasskeyRequest()
        req.id = k.id
        do {
            _ = try await inaba.auth.deletePasskey(request: req).value()
            passkeys?.removeAll { $0.id == k.id }
        } catch {
            problem = Problem.describe(error)
        }
    }
}
