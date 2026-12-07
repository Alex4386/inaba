import InabaAPI
import SwiftUI
import WatchKit

/// A host's menu on the watch, from the ellipsis over its projects: how its machine is doing, and updating it.
/// Adding projects and opening terminals are left to the iPhone, where there is room for them.
struct HostMenu: View {
    let inaba: Inaba
    let host: Inaba_V1_Host

    var body: some View {
        NavigationStack {
            List {
                NavigationLink { HostInfo(inaba: inaba, host: host) } label: { Label("Info", systemImage: "info.circle") }
                if host.may(.hostSettings) {
                    NavigationLink { HostUpdate(inaba: inaba, host: host) } label: { Label("Software Update", systemImage: "arrow.down.circle") }
                }
            }
            .navigationTitle(Text(verbatim: host.name))
        }
    }
}

/// How the host's machine is doing, read every few seconds while on screen, as the iPhone's About shows it.
private struct HostInfo: View {
    let inaba: Inaba
    let host: Inaba_V1_Host
    @State private var info: Inaba_V1_SystemInfo?
    @State private var noInfo = false

    var body: some View {
        List {
            if let info {
                Section {
                    meter("CPU", info.cpuPercent / 100, String(localized: "\(info.cpuCores) cores"))
                    meter("Memory", Amount.share(info.memoryUsed, of: info.memoryTotal), "\(Amount.bytes(info.memoryUsed)) / \(Amount.bytes(info.memoryTotal))")
                    meter("Disk", Amount.share(info.diskUsed, of: info.diskTotal), "\(Amount.bytes(info.diskUsed)) / \(Amount.bytes(info.diskTotal))")
                    LabeledContent("Load") {
                        Text(verbatim: [info.load1, info.load5, info.load15].map { $0.formatted(.number.precision(.fractionLength(2))) }.joined(separator: " · ")).monospacedDigit()
                    }
                    .accessibilityHint("Over 1, 5 and 15 minutes")
                    LabeledContent("Uptime") { Text(verbatim: Amount.uptime(info.uptimeSeconds)) }
                    LabeledContent("Threads Working") { Text(verbatim: "\(info.threadsRunning) / \(info.threads)").monospacedDigit() }
                } footer: {
                    Text(verbatim: [info.hostname, info.platform].filter { !$0.isEmpty }.joined(separator: " · "))
                }
                Section {
                    // No direct connection on the watch, which has no libinaba: always through the server.
                    LabeledContent("Connection") { Text("Going through the server") }
                    LabeledContent("Version") { Text(verbatim: info.inabaVersion) }
                }
            } else if noInfo {
                Text("This host does not report its system yet; it may need updating.").foregroundStyle(.secondary)
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .navigationTitle("Info")
        .task { await poll() }
    }

    private func meter(_ title: LocalizedStringKey, _ share: Double?, _ detail: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            LabeledContent(title) {
                Text(verbatim: share.map { ($0 * 100).formatted(.number.precision(.fractionLength(0))) + "%" } ?? "—").monospacedDigit()
            }
            if let share { ProgressView(value: min(max(share, 0), 1)).accessibilityHidden(true) }
            Text(verbatim: detail).font(.caption2).foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
    }

    private func poll() async {
        let system = inaba.host(host.id).system
        while !Task.isCancelled {
            switch await system.getSystemInfo(request: Inaba_V1_GetSystemInfoRequest()).result {
            case .success(let i): (info, noInfo) = (i, false)
            case .failure: noInfo = info == nil
            }
            try? await Task.sleep(for: .seconds(3))
        }
    }
}

/// Updating the host's inaba from a channel, checked first, as the iPhone's Software Update does.
private struct HostUpdate: View {
    let inaba: Inaba
    let host: Inaba_V1_Host
    @State private var channel = "release"
    @State private var checked: Inaba_V1_CheckUpgradeResponse?
    @State private var busy = false
    @State private var askGh = false
    @State private var confirmUpgrade = false
    @State private var notice: String?
    @State private var problem: String?

    private static let channels: [(String, LocalizedStringKey)] = [("release", "Release"), ("pre-release", "Pre-release"), ("nightly", "Nightly")]

    var body: some View {
        List {
            Section {
                Picker("Channel", selection: $channel) {
                    ForEach(Self.channels, id: \.0) { Text($0.1).tag($0.0) }
                }
                .onChange(of: channel) { checked = nil }
                if let checked {
                    if checked.available {
                        if !checked.latest.isEmpty {
                            LabeledContent("Available") { Text(verbatim: checked.latest) }
                        } else {
                            Text("This host cannot check first; updating fetches the newest build.").foregroundStyle(.secondary)
                        }
                        Button("Update Now") { confirmUpgrade = true }.disabled(busy)
                    } else {
                        Label("\(host.name) runs the newest build already.", systemImage: "checkmark.circle").foregroundStyle(.secondary)
                    }
                } else {
                    Button {
                        if channel == "nightly" { askGh = true } else { Task { await check() } }
                    } label: {
                        if busy { ProgressView() } else { Text("Check for Update") }
                    }
                    .disabled(busy)
                }
            } footer: {
                Text("Fetches the newest build of a channel from GitHub and restarts onto it.")
            }
        }
        .navigationTitle("Software Update")
        .onAppear { if Self.channels.contains(where: { $0.0 == host.system.updateChannel }) { channel = host.system.updateChannel } }
        .confirmationDialog("Fetch nightly builds with gh?", isPresented: $askGh, titleVisibility: .visible) {
            Button("Use gh") { Task { await check() } }
        } message: {
            Text("Nightly builds are GitHub Actions artifacts: the host fetches them with the gh CLI, as the GitHub account signed in to it there.")
        }
        .confirmationDialog(Text("Update \(host.name)?"), isPresented: $confirmUpgrade, titleVisibility: .visible) {
            Button("Update", role: .destructive) { Task { await upgrade() } }
        } message: {
            Text("It fetches the newest build and restarts onto it. Turns that are running on it will end, for everyone using it.")
        }
        .alert(Text(verbatim: notice ?? problem ?? ""), isPresented: Binding(get: { notice != nil || problem != nil }, set: { if !$0 { (notice, problem) = (nil, nil) } })) {}
    }

    private var request: Inaba_V1_UpgradeHostRequest {
        var r = Inaba_V1_UpgradeHostRequest()
        (r.channel, r.useGh) = (channel, channel == "nightly")
        return r
    }

    private func check() async {
        busy = true
        defer { busy = false }
        switch await inaba.host(host.id).system.checkUpgrade(request: request).result {
        case .success(let r): checked = r
        case .failure(let e) where e.code == .unimplemented:
            // A host older than the check can still be updated, without knowing to what first.
            var r = Inaba_V1_CheckUpgradeResponse()
            r.available = true
            checked = r
        case .failure(let e): problem = e.localizedDescription
        }
    }

    private func upgrade() async {
        busy = true
        defer { (busy, checked) = (false, nil) }
        do {
            let r = try await inaba.host(host.id).system.upgradeHost(request: request).value()
            notice = r.updated
                ? String(localized: "\(host.name) is updated to \(r.to) and restarting.")
                : String(localized: "\(host.name) runs the newest build already.")
            WKInterfaceDevice.current().play(.success)
        } catch {
            problem = error.localizedDescription
        }
    }
}
