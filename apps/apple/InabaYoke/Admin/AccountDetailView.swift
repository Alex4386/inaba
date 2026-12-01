import InabaAPI
import SwiftUI

/// One account in full: who it is, what it may do, its place on every host, and how it signs in.
struct AccountDetailView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let userID: String
    var onOpenHost: (Inaba_V1_Host) -> Void = { _ in }
    var onChanged: () -> Void = {}
    @State private var detail: Inaba_V1_UserDetail?
    @State private var error = ""
    @State private var settingPassword = false
    @State private var confirmTotp = false
    @State private var confirmSignOut = false
    @State private var removing: Inaba_V1_User?
    @State private var notice: String?
    @State private var problem: String?
    /// While access is being saved: each save sends the whole set, so a second one waits for the first.
    @State private var saving = false

    private var you: Bool { userID == session.user?.id }

    /// iOS 26's toolbar draws the circle in glass, so its More is the bare ellipsis, as Apple's apps have it.
    private static var moreSymbol: String {
        if #available(iOS 26.0, *) { return "ellipsis" }
        return "ellipsis.circle"
    }

    var body: some View {
        Form {
            if let d = detail {
                let u = d.user
                Section {
                    HStack(spacing: 14) {
                        Avatar(id: u.id, url: u.avatarURL, name: u.shownName, size: 52)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: u.shownName).font(.title3.bold())
                            Text(verbatim: "@\(u.name)").foregroundStyle(.secondary)
                        }
                    }
                    .accessibilityElement(children: .combine)
                    LabeledContent("Role") { Text(u.admin ? "Administrator" : "Member") }
                    LabeledContent("Hosts Usable") { Text(d.hosts.filter { !$0.role.isEmpty }.count, format: .number) }
                    if d.hasCreatedAt { LabeledContent("Created") { Text(d.createdAt.date, format: .dateTime.year().month().day()) } }
                }
                Section("Access") {
                    ForEach(["owner", "manager", "member", "everyone", ""], id: \.self) { role in
                        let n = d.hosts.filter { $0.role == role }.count
                        if n > 0 { LabeledContent { Text(n, format: .number) } label: { Text(HostRole.label(role)) } }
                    }
                }
                Section {
                    ForEach(Permissions.all, id: \.0) { p in
                        Toggle(isOn: Binding(get: { u.admin || u.permissions.contains(p.0) }, set: { on in Task { await setPermission(p.0, on) } })) {
                            Text(p.1)
                            Text(p.2)
                        }
                        .disabled(u.admin || saving)
                    }
                } header: {
                    Text("Permissions")
                } footer: {
                    if u.admin { Text("An administrator has every permission.") }
                }
                Section {
                    NavigationLink { AccountHostsView(user: u, hosts: d.hosts, onOpenHost: onOpenHost) { await load() } } label: {
                        LabeledContent("Hosts") { Text(d.hosts.count, format: .number) }
                    }
                }
                Section("Security") {
                    LabeledContent("Signs In With") { Text(u.oidc ? "Single sign-on" : "Password") }
                    if !u.oidc { Button("Set Password…") { settingPassword = true } }
                    LabeledContent("Two-Step Sign-In") { Text(u.totp ? "On" : "Off") }
                    if u.totp { Button("Turn Off Two-Step Sign-In", role: .destructive) { confirmTotp = true } }
                    LabeledContent("Passkeys") { Text(d.passkeys, format: .number) }
                    LabeledContent("Browsers Signed In") { Text(d.sessions, format: .number) }
                    if d.sessions > 0 { Button("Sign Out Everywhere", role: .destructive) { confirmSignOut = true } }
                }
            }
        }
        .loading(detail, error: error) { await load() }
        .navigationTitle(Text(verbatim: detail?.user.shownName ?? ""))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let u = detail?.user, !you {
                ToolbarItem(placement: .primaryAction) {
                    Menu("Actions", systemImage: Self.moreSymbol) {
                        Button(u.admin ? "Revoke Administrator" : "Make Administrator", systemImage: "person.badge.shield.checkmark") { Task { await setAdmin(!u.admin) } }
                            .disabled(saving)
                        Button("Remove Account", systemImage: "person.badge.minus", role: .destructive) { removing = u }
                    }
                }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(isPresented: $settingPassword) {
            if let u = detail?.user { SheetStack { SetPasswordView(user: u) }.presentationDetents([.medium]) }
        }
        .confirmationDialog("Turn off two-step sign-in?", isPresented: $confirmTotp, titleVisibility: .visible) {
            Button("Turn Off", role: .destructive) { Task { await act { inaba, id in var r = Inaba_V1_DisableUserTotpRequest(); r.user = id; _ = try await inaba.admin.disableUserTotp(request: r).value() } } }
        } message: {
            Text("As when its authenticator is lost: the account signs in with its password alone until it is set up again.")
        }
        .confirmationDialog("Sign out everywhere?", isPresented: $confirmSignOut, titleVisibility: .visible) {
            Button("Sign Out Everywhere", role: .destructive) {
                Task {
                    await act { inaba, id in var r = Inaba_V1_EndUserSessionsRequest(); r.user = id; _ = try await inaba.admin.endUserSessions(request: r).value() }
                    notice = String(localized: "Every browser of this account is signed out.")
                }
            }
        } message: {
            Text("Every browser it is signed in on has to sign in again. Its API tokens keep working.")
        }
        .removeAccountDialog($removing, owned: [userID: detail?.hosts.filter { $0.role == "owner" }.count ?? 0]) {
            onChanged()
            dismiss()
        }
        .alert(Text(verbatim: notice ?? ""), isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })) {
            Button("OK", role: .cancel) {}
        }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_GetUserDetailRequest()
        req.user = userID
        switch await inaba.admin.getUserDetail(request: req).result {
        case .success(let d): (detail, error) = (d, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func act(_ call: (Inaba, String) async throws -> Void) async {
        guard let inaba = session.inaba else { return }
        do {
            try await call(inaba, userID)
            onChanged()
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }

    private func setAccess(admin: Bool, permissions: [Inaba_V1_Permission]) async {
        saving = true
        defer { saving = false }
        await act { inaba, id in
            var r = Inaba_V1_SetAccessRequest()
            (r.user, r.admin, r.permissions) = (id, admin, permissions)
            _ = try await inaba.admin.setAccess(request: r).value()
        }
    }

    private func setPermission(_ p: Inaba_V1_Permission, _ on: Bool) async {
        guard let u = detail?.user else { return }
        var set = Set(u.permissions)
        if on { set.insert(p) } else { set.remove(p) }
        await setAccess(admin: u.admin, permissions: Permissions.all.map(\.0).filter(set.contains))
    }

    private func setAdmin(_ on: Bool) async {
        guard let u = detail?.user else { return }
        await setAccess(admin: on, permissions: u.permissions)
    }
}

/// An account's place on every host: none, member or manager, picked per host; its own hosts shown fixed.
private struct AccountHostsView: View {
    @Environment(Session.self) private var session
    let user: Inaba_V1_User
    let hosts: [Inaba_V1_HostAccess]
    var onOpenHost: (Inaba_V1_Host) -> Void
    let onChanged: () async -> Void
    @State private var query = ""
    @State private var problem: String?

    private var listed: [Inaba_V1_HostAccess] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return hosts.filter { q.isEmpty || $0.host.name.lowercased().contains(q) }.sorted { $0.host.name.localizedLowercase < $1.host.name.localizedLowercase }
    }

    var body: some View {
        List {
            ForEach(listed, id: \.host.id) { a in
                HStack(spacing: 12) {
                    HostIcon(host: a.host, size: 26)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: a.host.name)
                        Text(a.host.shared ? (a.host.restricted ? "Shared, members only" : "Shared") : "Personal").font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    if a.role == "owner" {
                        Text(HostRole.label(a.role)).foregroundStyle(.secondary)
                    } else {
                        Picker("Access", selection: Binding(get: { a.role.isEmpty || a.role == "everyone" ? "none" : a.role }, set: { r in Task { await set(a.host, r) } })) {
                            // On an open shared host, no place of its own still lets it in.
                            Text(HostRole.label(a.host.shared && !a.host.restricted ? "everyone" : "")).tag("none")
                            Text("Member").tag("member")
                            Text("Manager").tag("manager")
                        }
                        .labelsHidden()
                    }
                }
                .contextMenu {
                    Button("Go to Workspace", systemImage: "arrow.right.circle") { onOpenHost(a.host) }
                    if a.role == "member" || a.role == "manager" {
                        Button("Remove Access", systemImage: "person.badge.minus", role: .destructive) { Task { await set(a.host, "none") } }
                    }
                }
            }
        }
        .searchable(text: $query)
        .navigationTitle("Hosts")
        .problemAlert($problem)
    }

    private func set(_ host: Inaba_V1_Host, _ role: String) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetHostMemberRequest()
        (req.hostID, req.userID, req.role) = (host.id, user.id, role)
        do {
            _ = try await inaba.hosts.setHostMember(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await onChanged()
    }
}
