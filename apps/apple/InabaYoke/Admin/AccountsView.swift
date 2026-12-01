import InabaAPI
import SwiftUI

/// What an administrator can allow an account to do, with what each is called.
enum Permissions {
    static let all: [(Inaba_V1_Permission, LocalizedStringKey, LocalizedStringKey)] = [
        (.manageHosts, "Manage Hosts", "Add shared hosts, which everyone signed in can use."),
        (.manageProjects, "Manage Projects", "Add, change and remove projects on hosts."),
        (.threadsAnywhere, "Threads Anywhere", "Start threads in any folder of a host, outside its projects."),
        (.automations, "Automations", "Set up automations and their notifications."),
        (.hostSettings, "Host Settings", "Change a host's providers, modules, MCP servers and browser."),
        (.housekeeping, "Housekeeping", "Clear what inaba leaves on a host's disk."),
    ]
}

/// Every account on the server: who, their role, how they sign in, and the hosts they own.
struct AccountsView: View {
    @Environment(Session.self) private var session
    var onOpenHost: (Inaba_V1_Host) -> Void = { _ in }
    @State private var users: [Inaba_V1_User]?
    @State private var owned: [String: Int] = [:]
    @State private var error = ""
    @State private var query = ""
    @State private var sort = Sort.name
    @State private var adding = false
    @State private var settingPassword: Inaba_V1_User?
    @State private var removing: Inaba_V1_User?
    @State private var problem: String?

    enum Sort: Hashable { case name, role, hosts }

    private var listed: [Inaba_V1_User] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        let found = (users ?? []).filter { q.isEmpty || $0.name.lowercased().contains(q) || $0.displayName.lowercased().contains(q) }
        switch sort {
        case .name: return found.sorted { $0.shownName.localizedLowercase < $1.shownName.localizedLowercase }
        case .role: return found.sorted { ($0.admin ? 0 : 1, $0.shownName) < ($1.admin ? 0 : 1, $1.shownName) }
        case .hosts: return found.sorted { owned[$0.id, default: 0] > owned[$1.id, default: 0] }
        }
    }

    var body: some View {
        List {
            ForEach(listed, id: \.id) { u in
                NavigationLink { AccountDetailView(userID: u.id, onOpenHost: onOpenHost) { Task { await load() } } } label: {
                    AccountRow(user: u, you: u.id == session.user?.id, hosts: owned[u.id, default: 0])
                }
                .swipeActions {
                    if u.id != session.user?.id { Button("Remove", role: .destructive) { removing = u } }
                    if !u.oidc { Button("Set Password") { settingPassword = u }.tint(.blue) }
                }
                .contextMenu {
                    if !u.oidc { Button("Set Password…", systemImage: "key") { settingPassword = u } }
                    if u.id != session.user?.id { Button("Remove Account", systemImage: "person.badge.minus", role: .destructive) { removing = u } }
                }
            }
        }
        .loading(users, error: error) { await load() }
        .searchable(text: $query)
        .navigationTitle("Accounts")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add Account", systemImage: "plus") { adding = true }
            }
            ToolbarItem(placement: .secondaryAction) {
                Picker("Sort By", selection: $sort) {
                    Text("Name").tag(Sort.name)
                    Text("Role").tag(Sort.role)
                    Text("Hosts Owned").tag(Sort.hosts)
                }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(isPresented: $adding, onDismiss: { Task { await load() } }) { SheetStack { AddAccountView() } }
        .sheet(item: Binding(get: { settingPassword.map(Shown.init) }, set: { settingPassword = $0?.user })) { s in
            SheetStack { SetPasswordView(user: s.user) }.presentationDetents([.medium])
        }
        .removeAccountDialog($removing, owned: owned) { Task { await load() } }
        .problemAlert($problem)
    }

    struct Shown: Identifiable {
        let user: Inaba_V1_User
        var id: String { user.id }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.admin.listUsers(request: Inaba_V1_ListUsersRequest()).result {
        case .success(let r): (users, error) = (r.users, "")
        case .failure(let e): error = Problem.describe(e)
        }
        var req = Inaba_V1_ListHostsRequest()
        req.all = true
        if let r = try? await inaba.hosts.listHosts(request: req).value() {
            owned = Dictionary(grouping: r.hosts.filter { !$0.ownerID.isEmpty }, by: \.ownerID).mapValues(\.count)
        }
    }
}

private struct AccountRow: View {
    let user: Inaba_V1_User
    let you: Bool
    let hosts: Int

    var body: some View {
        HStack(spacing: 12) {
            Avatar(id: user.id, url: user.avatarURL, name: user.shownName, size: 34)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    Text(verbatim: user.shownName)
                    if you { Text("(You)").foregroundStyle(.secondary) }
                }
                Text(verbatim: "@\(user.name)").font(.caption).foregroundStyle(.secondary)
                HStack(spacing: 4) {
                    Text(user.admin ? "Admin" : "Member")
                    Text(verbatim: "·")
                    Text(user.oidc ? "Single sign-on" : "Password")
                    if user.totp { Text(verbatim: "·"); Text("Two-step") }
                    if hosts > 0 { Text(verbatim: "·"); Text("\(hosts) hosts") }
                }
                .font(.caption).foregroundStyle(.secondary)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

extension View {
    /// Asks before removing an account, saying which hosts go with it, then removes it.
    func removeAccountDialog(_ user: Binding<Inaba_V1_User?>, owned: [String: Int], onRemoved: @escaping () -> Void) -> some View {
        modifier(RemoveAccountDialog(user: user, owned: owned, onRemoved: onRemoved))
    }
}

private struct RemoveAccountDialog: ViewModifier {
    @Environment(Session.self) private var session
    @Binding var user: Inaba_V1_User?
    let owned: [String: Int]
    let onRemoved: () -> Void
    @State private var problem: String?

    func body(content: Content) -> some View {
        content
            .confirmationDialog(Text("Remove \(user?.shownName ?? "")?"), isPresented: Binding(get: { user != nil }, set: { if !$0 { user = nil } }), titleVisibility: .visible, presenting: user) { u in
                Button("Remove Account", role: .destructive) { Task { await remove(u) } }
            } message: { u in
                let n = owned[u.id, default: 0]
                Text(n > 0
                    ? "Its sign-ins and API tokens go with it, and so do the \(n) hosts it owns."
                    : "Its sign-ins and API tokens go with it.")
            }
            .problemAlert($problem)
    }

    private func remove(_ u: Inaba_V1_User) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteUserRequest()
        req.user = u.id
        do {
            _ = try await inaba.admin.deleteUser(request: req).value()
            onRemoved()
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// A new password account: its name, a password shown to pass on, and what it may do.
private struct AddAccountView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var password = HostAdmin.randomPassword()
    @State private var admin = false
    @State private var permissions: Set<Inaba_V1_Permission> = []
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                TextField("Username", text: $name).textInputAutocapitalization(.never).autocorrectionDisabled().textContentType(.username)
            }
            PasswordSection(password: $password)
            Section {
                Toggle("Administrator", isOn: $admin)
            } footer: {
                Text("An administrator has every permission and manages the other accounts.")
            }
            if !admin {
                Section("Permissions") {
                    ForEach(Permissions.all, id: \.0) { p in
                        Toggle(isOn: Binding(get: { permissions.contains(p.0) }, set: { if $0 { permissions.insert(p.0) } else { permissions.remove(p.0) } })) {
                            Text(p.1)
                            Text(p.2)
                        }
                    }
                }
            }
        }
        .navigationTitle("Add Account")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    ConfirmButton("Add") { Task { await add() } }.disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || !Password.valid(password))
                }
            }
        }
        .problemAlert($problem)
    }

    private func add() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_CreateUserRequest()
        (req.name, req.password, req.admin) = (name.trimmingCharacters(in: .whitespaces), password, admin)
        req.permissions = admin ? [] : Permissions.all.map(\.0).filter(permissions.contains)
        busy = true
        defer { busy = false }
        do {
            _ = try await inaba.admin.createUser(request: req).value()
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// A password set for someone else: shown, not masked, to pass on; with a generator.
struct PasswordSection: View {
    @Binding var password: String

    var body: some View {
        Section {
            HStack {
                TextField("Password", text: $password)
                    .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                Button("Generate", systemImage: "wand.and.stars") { password = HostAdmin.randomPassword() }
                    .labelStyle(.iconOnly).buttonStyle(.borderless)
                Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = password }
                    .labelStyle(.iconOnly).buttonStyle(.borderless)
            }
        } header: {
            Text("Password")
        } footer: {
            Text("At least \(Password.minimum) characters. Pass it on to its owner, who can change it after signing in.")
        }
    }
}

/// Setting a password account's password, which signs it out everywhere.
struct SetPasswordView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let user: Inaba_V1_User
    @State private var password = HostAdmin.randomPassword()
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            PasswordSection(password: $password)
            Section {
                Text("\(user.shownName) is signed out everywhere.").foregroundStyle(.secondary)
            }
        }
        .navigationTitle("Set Password")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else { ConfirmButton("Set") { Task { await set() } }.disabled(!Password.valid(password)) }
            }
        }
        .problemAlert($problem)
    }

    private func set() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetPasswordRequest()
        (req.user, req.password) = (user.id, password)
        busy = true
        defer { busy = false }
        do {
            _ = try await inaba.admin.setPassword(request: req).value()
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
