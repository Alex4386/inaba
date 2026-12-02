import InabaAPI
import SwiftUI

/// Who a host is shared with: the people invited, and the invite links still waiting. For its owner and managers.
struct HostSharingView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var members: [Inaba_V1_HostMember]?
    @State private var error = ""
    @State private var removing: Inaba_V1_HostMember?
    @State private var problem: String?
    @State private var reload = 0

    var body: some View {
        List {
            Section {
                ForEach(members ?? [], id: \.userID) { m in
                    HStack(spacing: 12) {
                        Avatar(id: m.userID, url: m.avatarURL, name: m.name)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: m.name)
                            Text(HostRole.label(m.role)).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .accessibilityElement(children: .combine)
                    .swipeActions {
                        Button("Remove", role: .destructive) { removing = m }
                    }
                    .contextMenu {
                        Button("Remove \(m.name)", systemImage: "person.badge.minus", role: .destructive) { removing = m }
                    }
                }
                if members?.isEmpty == true { Text("No one yet.").foregroundStyle(.secondary) }
                if members == nil, !error.isEmpty {
                    Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle") }
                    Button("Try Again") { Task { await load() } }
                }
            } header: {
                Text("People Invited")
            } footer: {
                Text(host.shared
                    ? "Share an invite link to let someone in with a role: a member may use the host fully, and a manager also looks after who else is let in."
                    : "A personal host is yours alone. Share an invite link to let someone use it: a member may use the host fully, and a manager also looks after who else is let in.")
            }
            InvitesSection(host: host, reload: reload)
        }
        .navigationTitle("Sharing")
        .refreshable { reload += 1; await load() }
        .task { await load() }
        .confirmationDialog(Text("Remove \(removing?.name ?? "")?"), isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), titleVisibility: .visible, presenting: removing) { m in
            Button("Remove", role: .destructive) { Task { await remove(m) } }
        } message: { _ in
            Text("They can no longer use this host.")
        }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ListHostMembersRequest()
        req.hostID = host.id
        switch await inaba.hosts.listHostMembers(request: req).result {
        case .success(let r): (members, error) = (r.members, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func remove(_ m: Inaba_V1_HostMember) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_RemoveHostMemberRequest()
        (req.hostID, req.userID) = (host.id, m.userID)
        do {
            _ = try await inaba.hosts.removeHostMember(request: req).value()
            members?.removeAll { $0.userID == m.userID }
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// A host's pending invite links, with revoking one or all, and making a new one.
struct InvitesSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var reload = 0
    @State private var invites: [Inaba_V1_PendingHostInvite]?
    @State private var creating = false
    @State private var revoking: Inaba_V1_PendingHostInvite?
    @State private var revokingAll = false
    @State private var problem: String?

    var body: some View {
        Section {
            ForEach(invites ?? [], id: \.id) { i in
                VStack(alignment: .leading, spacing: 3) {
                    HStack {
                        Text(HostRole.label(i.role)).font(.subheadline.weight(.semibold))
                        if !i.note.isEmpty { Text(verbatim: i.note).foregroundStyle(.secondary).lineLimit(1) }
                    }
                    HStack(spacing: 4) {
                        if !i.createdBy.isEmpty { Text("Made by \(i.createdBy)") + Text(verbatim: " · ") }
                        Text("Expires \(i.expiresAt.date, format: .relative(presentation: .named))")
                    }
                    .font(.caption).foregroundStyle(.secondary)
                }
                .accessibilityElement(children: .combine)
                // Keyed apart from the tokens' Revoke: Korean cancels an invite (취소) but revokes a token (폐기).
                .swipeActions {
                    Button(String(localized: "invites.revoke", defaultValue: "Revoke"), role: .destructive) { revoking = i }
                }
                .contextMenu {
                    Button(String(localized: "invites.revoke", defaultValue: "Revoke"), systemImage: "trash", role: .destructive) { revoking = i }
                }
            }
            Button("Invite…", systemImage: "plus") { creating = true }
            if let invites, invites.count > 1 {
                Button("Revoke All (\(invites.count))", role: .destructive) { revokingAll = true }
            }
        } header: {
            Text("Invite Links")
        } footer: {
            if invites?.isEmpty == true { Text("No pending invites") }
        }
        .task(id: reload) { await load() }
        .sheet(isPresented: $creating, onDismiss: { Task { await load() } }) {
            SheetStack { CreateInviteView(host: host) }.presentationDetents([.medium, .large])
        }
        .confirmationDialog("Revoke this invite?", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), titleVisibility: .visible, presenting: revoking) { i in
            Button(String(localized: "invites.revoke", defaultValue: "Revoke"), role: .destructive) { Task { await revoke(i) } }
        } message: { _ in
            Text("The link stops working. Anyone who already joined stays.")
        }
        .confirmationDialog("Revoke every invite?", isPresented: $revokingAll, titleVisibility: .visible) {
            Button("Revoke All", role: .destructive) { Task { await revoke(nil) } }
        } message: {
            Text("The links stop working. Anyone who already joined stays.")
        }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ListHostInvitesRequest()
        req.hostID = host.id
        switch await inaba.hosts.listHostInvites(request: req).result {
        case .success(let r): invites = r.invites
        case .failure(let e): problem = Problem.describe(e)
        }
    }

    private func revoke(_ i: Inaba_V1_PendingHostInvite?) async {
        guard let inaba = session.inaba else { return }
        do {
            if let i {
                var req = Inaba_V1_RevokeHostInviteRequest()
                (req.hostID, req.id) = (host.id, i.id)
                _ = try await inaba.hosts.revokeHostInvite(request: req).value()
            } else {
                var req = Inaba_V1_RevokeHostInvitesRequest()
                req.hostID = host.id
                _ = try await inaba.hosts.revokeHostInvites(request: req).value()
            }
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }
}

/// Making an invite link: the role it gives and a note, then the link, shown once, to share.
struct CreateInviteView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var role = "member"
    @State private var note = ""
    @State private var link: URL?
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            if let link {
                Section {
                    Text(verbatim: link.absoluteString).font(.footnote.monospaced()).textSelection(.enabled)
                    ShareLink(item: link) { Label("Share Link", systemImage: "square.and.arrow.up") }
                    Button("Copy Link", systemImage: "doc.on.doc") { UIPasteboard.general.url = link }
                } footer: {
                    Text("Shown only now, and works for a week. Anyone with it can join; revoke the link to stop that.")
                }
            } else {
                Section {
                    Picker("Role", selection: $role) {
                        Text("Member").tag("member")
                        Text("Manager").tag("manager")
                    }
                    TextField("Note", text: $note, prompt: Text("Whom it is for (optional)"))
                        .onChange(of: note) { _, n in if n.count > 200 { note = String(n.prefix(200)) } }
                } footer: {
                    Text(host.shared && !host.restricted
                        ? "Everyone uses this host already, so an invite matters most to make someone a manager."
                        : "Make a link that lets whoever signs in and opens it use this host with the role you pick.")
                }
            }
        }
        .navigationTitle(Text("Invite to \(host.name)"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if link == nil {
                ToolbarItem(placement: .confirmationAction) {
                    ConfirmButton("Create") { Task { await create() } }.disabled(busy)
                }
            }
        }
        .onAppear { if host.shared && !host.restricted { role = "manager" } }
        .problemAlert($problem)
    }

    private func create() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_CreateHostInviteRequest()
        (req.hostID, req.role, req.note) = (host.id, role, note.trimmingCharacters(in: .whitespaces))
        busy = true
        defer { busy = false }
        do {
            let r = try await inaba.hosts.createHostInvite(request: req).value()
            link = HostAdmin.inviteURL(server: inaba.server, token: r.token)
        } catch {
            problem = Problem.describe(error)
        }
    }
}
