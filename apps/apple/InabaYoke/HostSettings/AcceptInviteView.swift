import InabaAPI
import InabaUI
import SwiftUI

/// An invite to a host (/ui/invite/{token}), opened: what it leads to and grants, and joining it.
/// Without a token it asks for the link or code first. onJoined gets the host, to open it.
struct AcceptInviteView: View {
    @Environment(Session.self) private var session
    @State private var typed: String
    var onJoined: (Inaba_V1_Host) -> Void = { _ in }
    @State private var invite: Inaba_V1_HostInvite?
    @State private var token = ""
    /// The caller's role on the host now, when it is listed: a member opening a manager's invite is raised.
    @State private var current = ""
    @State private var busy = false
    @State private var error = ""

    init(token: String = "", onJoined: @escaping (Inaba_V1_Host) -> Void = { _ in }) {
        _typed = State(initialValue: token)
        self.onJoined = onJoined
    }

    private var raises: Bool { invite?.joined == true && invite?.role == "manager" && current == "member" }

    var body: some View {
        Form {
            if let invite {
                Section {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Join \(invite.hostName)").font(.title2.bold())
                        Text(description(invite)).foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 4)
                    if !invite.joined {
                        Text(invite.role == "manager"
                            ? "You join as a manager: everything a member may, and you also let others in or out."
                            : "You join as a member: you may use the host fully, its terminal and settings included; only its owner renames or removes it.")
                    }
                }
                Section {
                    Button { Task { await join() } } label: {
                        HStack {
                            Text(raises ? "Become Manager" : invite.joined ? "Open" : "Join")
                            if busy { Spacer(); ProgressView() }
                        }
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(busy)
                }
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            } else {
                Section {
                    TextField("Invite Link or Code", text: $typed)
                        .keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .onSubmit { Task { await look() } }
                } footer: {
                    Text("Paste the invite link someone sent you.")
                }
                Section {
                    Button { Task { await look() } } label: {
                        HStack { Text("Continue"); if busy { Spacer(); ProgressView() } }
                    }
                    .disabled(busy || HostAdmin.inviteToken(typed) == nil)
                }
            }
            if !error.isEmpty {
                Section { Label { Text(verbatim: error) } icon: { Image(systemName: "exclamationmark.triangle.fill") }.foregroundStyle(.red) }
            }
        }
        .navigationTitle("Invite")
        .navigationBarTitleDisplayMode(.inline)
        .task { if HostAdmin.inviteToken(typed) != nil { await look() } }
    }

    private func description(_ i: Inaba_V1_HostInvite) -> LocalizedStringKey {
        if raises { return "You use this host as a member already; accepting makes you a manager, who also lets others in or out." }
        if i.joined { return "You have the access this invite gives already." }
        return i.ownerName.isEmpty ? "You were invited to use this host." : "\(i.ownerName) invited you to use this host."
    }

    private func look() async {
        guard let inaba = session.inaba, let t = HostAdmin.inviteToken(typed) else { return }
        (busy, error) = (true, "")
        defer { busy = false }
        var req = Inaba_V1_GetHostInviteRequest()
        req.token = t
        switch await inaba.hosts.getHostInvite(request: req).result {
        case .success(let i):
            (invite, token) = (i, t)
            let hosts = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value()
            current = hosts?.hosts.first { $0.id == i.hostID }?.role ?? ""
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func join() async {
        guard let inaba = session.inaba else { return }
        (busy, error) = (true, "")
        defer { busy = false }
        var req = Inaba_V1_AcceptHostInviteRequest()
        req.token = token
        switch await inaba.hosts.acceptHostInvite(request: req).result {
        case .success(let h): onJoined(h)
        case .failure(let e): error = Problem.describe(e)
        }
    }
}
