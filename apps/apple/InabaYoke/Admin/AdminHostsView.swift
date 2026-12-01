import Charts
import InabaAPI
import SwiftUI

/// Every host on the server, others' personal ones too.
struct AdminHostsView: View {
    @Environment(Session.self) private var session
    var onOpenHost: (Inaba_V1_Host) -> Void = { _ in }
    @State private var hosts: [Inaba_V1_Host]?
    @State private var error = ""
    @State private var query = ""
    @State private var adding = false

    private var listed: [Inaba_V1_Host] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return (hosts ?? [])
            .filter { q.isEmpty || $0.name.lowercased().contains(q) || $0.ownerName.lowercased().contains(q) }
            .sorted { ($0.online ? 0 : 1, $0.name.localizedLowercase) < ($1.online ? 0 : 1, $1.name.localizedLowercase) }
    }

    var body: some View {
        List(listed, id: \.id) { h in
            NavigationLink { AdminHostDetailView(host: h, onOpenHost: onOpenHost) } label: {
                HStack(spacing: 12) {
                    HostIcon(host: h, size: 28)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: h.name)
                        Text(owner(h)).font(.caption).foregroundStyle(.secondary)
                        Group {
                            if h.online {
                                Text("Online")
                            } else if h.hasLastSeen {
                                Text("Last seen \(h.lastSeen.date, format: .relative(presentation: .named))")
                            } else {
                                Text("Never connected")
                            }
                        }
                        .font(.caption).foregroundStyle(.secondary)
                    }
                }
                .accessibilityElement(children: .combine)
            }
        }
        .loading(hosts, error: error) { await load() }
        .searchable(text: $query)
        .navigationTitle("Hosts")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add Host", systemImage: "plus") { adding = true }.keyboardShortcut("n")
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(isPresented: $adding, onDismiss: { Task { await load() } }) {
            SheetStack { AddHostView { _ in adding = false } }
        }
    }

    private func owner(_ h: Inaba_V1_Host) -> String {
        let place = HostsList.platform(os: h.os, arch: h.arch)
        let whose = h.shared ? (h.restricted ? String(localized: "Shared, members only") : String(localized: "Shared")) : h.ownerName
        return [whose, place].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ListHostsRequest()
        req.all = true
        switch await inaba.hosts.listHosts(request: req).result {
        case .success(let r): (hosts, error) = (r.hosts, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }
}

/// One host, for an administrator: how it is doing, what it is, who may use it, and its invites.
struct AdminHostDetailView: View {
    @Environment(Session.self) private var session
    /// The host as the list last read it; `host` is this screen's copy, which Members Only changes.
    private let given: Inaba_V1_Host
    @State private var host: Inaba_V1_Host
    var onOpenHost: (Inaba_V1_Host) -> Void
    @State private var info: Inaba_V1_SystemInfo?
    @State private var cpu: [(Date, Double)] = []
    @State private var members: [Inaba_V1_HostMember]?
    @State private var adding = false
    @State private var problem: String?

    init(host: Inaba_V1_Host, onOpenHost: @escaping (Inaba_V1_Host) -> Void = { _ in }) {
        (given, _host) = (host, State(initialValue: host))
        self.onOpenHost = onOpenHost
    }

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    HostIcon(host: host, size: 44)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: host.name).font(.title3.bold())
                        Group {
                            if host.online { Text("Online") } else if host.hasLastSeen { Text("Last seen \(host.lastSeen.date, format: .relative(presentation: .named))") } else { Text("Never connected") }
                        }
                        .foregroundStyle(.secondary)
                    }
                }
                .accessibilityElement(children: .combine)
                Button("Go to Workspace", systemImage: "arrow.right.circle") { onOpenHost(host) }
            }
            if let info { status(info) }
            details
            membersSection
            if host.canShare || session.user?.admin == true { InvitesSection(host: host) }
        }
        .navigationTitle(Text(verbatim: host.name))
        .navigationBarTitleDisplayMode(.inline)
        .task(id: host.online) { await poll() }
        .onChange(of: given) { _, h in host = h }
        .task { await loadMembers() }
        .sheet(isPresented: $adding, onDismiss: { Task { await loadMembers() } }) {
            SheetStack { AddMemberView(host: host, taken: Set(members?.map(\.userID) ?? []).union([host.ownerID])) }
        }
        .problemAlert($problem)
    }

    private func status(_ i: Inaba_V1_SystemInfo) -> some View {
        Section("Status") {
            MeterRow(title: "CPU", value: i.cpuPercent.formatted(.number.precision(.fractionLength(0))) + "%", share: i.cpuPercent / 100)
            if cpu.count > 1 {
                Chart(cpu.indices, id: \.self) { n in
                    LineMark(x: .value("Time", cpu[n].0), y: .value("CPU", cpu[n].1))
                    AreaMark(x: .value("Time", cpu[n].0), y: .value("CPU", cpu[n].1)).opacity(0.15)
                }
                .chartYScale(domain: 0...100)
                .chartXAxis(.hidden)
                .frame(height: 70)
                .accessibilityLabel(Text("CPU over the last minute"))
            }
            MeterRow(title: "Memory", value: "\(Amount.bytes(i.memoryUsed)) / \(Amount.bytes(i.memoryTotal))", share: Amount.share(i.memoryUsed, of: i.memoryTotal))
            MeterRow(title: "Disk", value: "\(Amount.bytes(i.diskUsed)) / \(Amount.bytes(i.diskTotal))", share: Amount.share(i.diskUsed, of: i.diskTotal))
            LabeledContent("Threads Working") { Text(verbatim: "\(i.threadsRunning) / \(i.threads)").monospacedDigit() }
            LabeledContent("Load") { Text(verbatim: [i.load1, i.load5, i.load15].map { $0.formatted(.number.precision(.fractionLength(2))) }.joined(separator: " · ")).monospacedDigit() }
            LabeledContent("Uptime") { Text(verbatim: Amount.uptime(i.uptimeSeconds)) }
        }
    }

    private var details: some View {
        let s = info ?? host.system
        return Section("Details") {
            LabeledContent("ID") { Text(verbatim: host.id).font(.footnote.monospaced()).textSelection(.enabled) }
            LabeledContent("Owner") { Text(verbatim: host.shared ? String(localized: "Shared") : host.ownerName) }
            if !s.hostname.isEmpty { LabeledContent("Hostname") { Text(verbatim: s.hostname) } }
            if !s.platform.isEmpty { LabeledContent("System") { Text(verbatim: s.platform) } }
            if !s.kernel.isEmpty { LabeledContent("Kernel") { Text(verbatim: s.kernel) } }
            if !s.cpuModel.isEmpty { LabeledContent("CPU") { Text("\(s.cpuModel), \(s.cpuCores) cores") } }
            if s.memoryTotal > 0 { LabeledContent("Memory") { Text(verbatim: Amount.bytes(s.memoryTotal)) } }
            if s.diskTotal > 0 { LabeledContent("Disk") { Text(verbatim: Amount.bytes(s.diskTotal)) } }
            if !s.inabaVersion.isEmpty { LabeledContent("Version") { Text(verbatim: s.inabaVersion) } }
        }
    }

    private var membersSection: some View {
        Section {
            if host.shared {
                Toggle("Members Only", isOn: Binding(get: { host.restricted }, set: { on in Task { await restrict(on) } }))
            }
            ForEach(members ?? [], id: \.userID) { m in
                HStack(spacing: 12) {
                    Avatar(id: m.userID, url: m.avatarURL, name: m.name)
                    Text(verbatim: m.name)
                    Spacer()
                    Picker("Access", selection: Binding(get: { m.role }, set: { r in Task { await setRole(m.userID, r) } })) {
                        Text("Member").tag("member")
                        Text("Manager").tag("manager")
                    }
                    .labelsHidden()
                }
                .swipeActions {
                    Button("Remove Access", role: .destructive) { Task { await setRole(m.userID, "none") } }
                }
            }
            if members?.isEmpty == true { Text("No members").foregroundStyle(.secondary) }
            Button("Add Member…", systemImage: "person.badge.plus") { adding = true }
        } header: {
            Text("Members")
        } footer: {
            Text(!host.shared
                ? "Its owner and these accounts use this host, each using it fully. A manager also lets others in or out."
                : host.restricted
                    ? "Only these accounts use this host, each using it fully. A manager also lets others in or out."
                    : "Everyone uses this host; a member may also use it fully, and a manager also lets others in or out.")
        }
    }

    private func poll() async {
        guard host.online, let inaba = session.inaba else { return }
        let system = inaba.host(host.id).system
        while !Task.isCancelled {
            if let i = try? await system.getSystemInfo(request: Inaba_V1_GetSystemInfoRequest()).value() {
                info = i
                // The last minute, a sample every two seconds.
                cpu = Array((cpu + [(.now, i.cpuPercent)]).suffix(30))
            }
            try? await Task.sleep(for: .seconds(2))
        }
    }

    private func loadMembers() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ListHostMembersRequest()
        req.hostID = host.id
        switch await inaba.hosts.listHostMembers(request: req).result {
        case .success(let r): members = r.members
        case .failure(let e): problem = Problem.describe(e)
        }
    }

    private func setRole(_ user: String, _ role: String) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetHostMemberRequest()
        (req.hostID, req.userID, req.role) = (host.id, user, role)
        do {
            _ = try await inaba.hosts.setHostMember(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await loadMembers()
    }

    private func restrict(_ on: Bool) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_UpdateHostRequest()
        (req.id, req.restricted) = (host.id, on)
        do {
            host.restricted = try await inaba.hosts.updateHost(request: req).value().restricted
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// Picking an account to let into a host, as a member or manager.
private struct AddMemberView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let taken: Set<String>
    @State private var users: [Inaba_V1_User]?
    @State private var role = "member"
    @State private var query = ""
    @State private var error = ""
    @State private var problem: String?

    private var listed: [Inaba_V1_User] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return (users ?? []).filter { !taken.contains($0.id) && (q.isEmpty || $0.name.lowercased().contains(q) || $0.displayName.lowercased().contains(q)) }
    }

    var body: some View {
        List {
            Section {
                Picker("Role", selection: $role) {
                    Text("Member").tag("member")
                    Text("Manager").tag("manager")
                }
                .pickerStyle(.segmented)
            }
            Section {
                ForEach(listed, id: \.id) { u in
                    Button { Task { await add(u) } } label: {
                        HStack(spacing: 12) {
                            Avatar(id: u.id, url: u.avatarURL, name: u.shownName)
                            VStack(alignment: .leading) {
                                Text(verbatim: u.shownName).foregroundStyle(.primary)
                                Text(verbatim: "@\(u.name)").font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
        }
        .loading(users, error: error) { await load() }
        .searchable(text: $query)
        .navigationTitle("Add Member")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.admin.listUsers(request: Inaba_V1_ListUsersRequest()).result {
        case .success(let r): (users, error) = (r.users, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func add(_ u: Inaba_V1_User) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetHostMemberRequest()
        (req.hostID, req.userID, req.role) = (host.id, u.id, role)
        do {
            _ = try await inaba.hosts.setHostMember(request: req).value()
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
