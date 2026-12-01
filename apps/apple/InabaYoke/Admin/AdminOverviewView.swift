import InabaAPI
import SwiftUI

/// The server at a glance: hosts up, threads running, accounts and how they sign in, and each host's load.
struct AdminOverviewView: View {
    @Environment(Session.self) private var session
    var onOpenHost: (Inaba_V1_Host) -> Void = { _ in }
    @State private var hosts: [Inaba_V1_Host]?
    @State private var users: [Inaba_V1_User] = []
    @State private var systems: [String: Inaba_V1_SystemInfo] = [:]
    @State private var error = ""

    var body: some View {
        List {
            if let hosts {
                let online = hosts.filter(\.online)
                let never = hosts.filter { !$0.online && !$0.hasLastSeen }.count
                let password = users.filter { !$0.oidc }
                Section {
                    LabeledContent("Hosts Online") { Text(verbatim: "\(online.count) / \(hosts.count)").monospacedDigit() }
                    LabeledContent("Threads Running") { Text(systems.values.reduce(0) { $0 + Int($1.threadsRunning) }, format: .number) }
                    NavigationLink { AccountsView(onOpenHost: onOpenHost) } label: {
                        LabeledContent("Accounts") { Text(users.count, format: .number) }
                    }
                    LabeledContent("Two-Step Sign-In") {
                        Text("\(password.filter(\.totp).count) of \(password.count) password accounts")
                            .foregroundStyle(password.contains { !$0.totp } ? .orange : .secondary)
                    }
                }
                Section("Fleet") {
                    LabeledContent("Online") { Text(online.count, format: .number) }
                    LabeledContent("Offline") { Text(hosts.count - online.count - never, format: .number) }
                    LabeledContent("Never Connected") { Text(never, format: .number) }
                }
                Section("Sign-In") {
                    LabeledContent("Two-Step") { Text(password.filter(\.totp).count, format: .number) }
                    LabeledContent("Single Sign-On") { Text(users.filter(\.oidc).count, format: .number) }
                    LabeledContent("Password Only") { Text(password.filter { !$0.totp }.count, format: .number) }
                }
                Section("Resources") {
                    // Offline first: those are the ones to look at.
                    ForEach(hosts.sorted { ($0.online ? 1 : 0, $0.name) < ($1.online ? 1 : 0, $1.name) }, id: \.id) { h in
                        NavigationLink { AdminHostDetailView(host: h, onOpenHost: onOpenHost) } label: { ResourceRow(host: h, info: systems[h.id]) }
                    }
                }
            }
        }
        .loading(hosts, error: error) { await load() }
        .navigationTitle("Overview")
        .refreshable { await load() }
        .task {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(5))
            }
        }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ListHostsRequest()
        req.all = true
        switch await inaba.hosts.listHosts(request: req).result {
        case .success(let r): (hosts, error) = (r.hosts, "")
        case .failure(let e): error = Problem.describe(e)
        }
        if let r = try? await inaba.admin.listUsers(request: Inaba_V1_ListUsersRequest()).value() { users = r.users }
        await withTaskGroup(of: (String, Inaba_V1_SystemInfo?).self) { group in
            for h in hosts ?? [] where h.online {
                group.addTask { (h.id, try? await inaba.host(h.id).system.getSystemInfo(request: Inaba_V1_GetSystemInfoRequest()).value()) }
            }
            // Afresh, so a host gone offline drops its last reading.
            var next: [String: Inaba_V1_SystemInfo] = [:]
            for await (id, info) in group { next[id] = info }
            systems = next
        }
    }
}

/// One host's load: CPU, memory and disk, threads working and uptime; when it was last seen if offline.
private struct ResourceRow: View {
    let host: Inaba_V1_Host
    let info: Inaba_V1_SystemInfo?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                HostIcon(host: host, size: 22)
                Text(verbatim: host.name).font(.body.weight(.medium))
                Spacer()
                if let info {
                    Text("\(info.threadsRunning) working · up \(Amount.uptime(info.uptimeSeconds))").font(.caption).foregroundStyle(.secondary)
                } else if host.hasLastSeen {
                    Text("Last seen \(host.lastSeen.date, format: .relative(presentation: .named))").font(.caption).foregroundStyle(.secondary)
                } else {
                    Text(host.online ? "Online" : "Never connected").font(.caption).foregroundStyle(.secondary)
                }
            }
            if let info {
                HStack(spacing: 10) {
                    meter("CPU", info.cpuPercent / 100)
                    meter("Memory", Amount.share(info.memoryUsed, of: info.memoryTotal) ?? 0)
                    meter("Disk", Amount.share(info.diskUsed, of: info.diskTotal) ?? 0)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func meter(_ title: LocalizedStringKey, _ share: Double) -> some View {
        Gauge(value: min(max(share, 0), 1)) {
            Text(title)
        } currentValueLabel: {
            Text(share, format: .percent.precision(.fractionLength(0)))
        }
        .gaugeStyle(.accessoryLinearCapacity)
        .font(.caption2)
        .tint(share > 0.9 ? .red : share > 0.75 ? .orange : .accentColor)
    }
}
