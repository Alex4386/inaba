import InabaAPI
import PhotosUI
import SwiftUI

/// A host's name and look, what its machine is and how busy, how it connects, and restarting or updating it.
struct HostAboutView: View {
    @Environment(Session.self) private var session
    @Binding var host: Inaba_V1_Host
    var onChanged: () -> Void = {}
    @State private var name = ""
    @State private var info: Inaba_V1_SystemInfo?
    @State private var noInfo = false
    /// Calls reach the host straight, not through the server (Inaba.isDirect), as last looked.
    @State private var direct = false
    @State private var photo: PhotosPickerItem?
    @State private var saving = false
    @State private var problem: String?

    var body: some View {
        Form {
            if host.online { live } else { lastKnown }
            Section {
                TextField("Name", text: $name)
                    .disabled(!host.removable)
                    .submitLabel(.done)
                    .onSubmit { Task { await rename() } }
                if host.removable, name.trimmingCharacters(in: .whitespaces) != host.name, !name.trimmingCharacters(in: .whitespaces).isEmpty {
                    Button("Save Name") { Task { await rename() } }.disabled(saving)
                }
            } header: {
                Text("Name")
            } footer: {
                Text("What everyone who can use this host sees.")
            }
            Section {
                iconPicker
                PhotosPicker(selection: $photo, matching: .images) {
                    Label(host.image.isEmpty ? "Use a Picture" : "Change Picture", systemImage: "photo")
                }
                if !host.image.isEmpty {
                    Button("Remove Picture", role: .destructive) { Task { await update { $0.image = "" } } }
                }
            } header: {
                Text("Icon")
            } footer: {
                Text("How the host is shown in the hosts list. The first follows its system.")
            }
            .disabled(saving)
            // Only a personal host has an owner; the server lets its owner and administrators change this (removable).
            if !host.shared {
                Section {
                    Toggle("Owner Can Take Over Threads", isOn: Binding(get: { host.ownerTakesSeats }, set: { on in Task { await update { $0.ownerTakesSeats = on } } }))
                        .disabled(!host.removable || saving)
                } footer: {
                    Text("Lets the owner take control of a thread someone else is using, as administrators can. When off, whoever is using it keeps control until they hand it back.")
                }
            }
            Section {
                LabeledContent("Connection") {
                    if !host.online { Text("Offline") } else if direct { Text("Connected straight to the host") } else { Text("Going through the server") }
                }
                LabeledContent("Version") { Text(verbatim: info?.inabaVersion ?? (host.system.inabaVersion.isEmpty ? "—" : host.system.inabaVersion)) }
                LabeledContent("ID") { Text(verbatim: host.id).font(.footnote.monospaced()).textSelection(.enabled) }
            }
            if host.removable, host.online {
                HostUpdateSection(host: host, current: info?.updateChannel ?? host.system.updateChannel)
            }
        }
        .navigationTitle("About")
        .onAppear { name = host.name }
        .onChange(of: photo) { _, item in Task { await usePhoto(item) } }
        .task(id: host.online) { await poll() }
        .problemAlert($problem)
    }

    @ViewBuilder private var live: some View {
        if let info {
            Section {
                MeterRow(title: "CPU", value: info.cpuPercent.formatted(.number.precision(.fractionLength(0))) + "%",
                         detail: [String(localized: "\(info.cpuCores) cores"), info.cpuModel].filter { !$0.isEmpty }.joined(separator: " · "),
                         share: info.cpuPercent / 100)
                MeterRow(title: "Memory", value: percent(info.memoryUsed, info.memoryTotal),
                         detail: "\(Amount.bytes(info.memoryUsed)) / \(Amount.bytes(info.memoryTotal))", share: Amount.share(info.memoryUsed, of: info.memoryTotal))
                MeterRow(title: "Disk", value: percent(info.diskUsed, info.diskTotal),
                         detail: "\(Amount.bytes(info.diskUsed)) / \(Amount.bytes(info.diskTotal))", share: Amount.share(info.diskUsed, of: info.diskTotal))
                LabeledContent("Load") {
                    Text(verbatim: [info.load1, info.load5, info.load15].map { $0.formatted(.number.precision(.fractionLength(2))) }.joined(separator: " · ")).monospacedDigit()
                }
                .accessibilityHint("Over 1, 5 and 15 minutes")
                LabeledContent("Uptime") { Text(verbatim: Amount.uptime(info.uptimeSeconds)) }
                LabeledContent("Threads Working") { Text(verbatim: "\(info.threadsRunning) / \(info.threads)").monospacedDigit() }
            } header: {
                Text("System")
            } footer: {
                Text(verbatim: [info.hostname, info.platform, info.kernel].filter { !$0.isEmpty }.joined(separator: " · "))
            }
        } else if noInfo {
            Section("System") { Text("This host does not report its system yet; it may need updating.").foregroundStyle(.secondary) }
        } else {
            Section("System") { ProgressView().frame(maxWidth: .infinity) }
        }
    }

    @ViewBuilder private var lastKnown: some View {
        Section {
            LabeledContent("Last Seen") {
                if host.hasLastSeen { Text(host.lastSeen.date, format: .relative(presentation: .named)) } else { Text("Never connected") }
            }
            if host.hasSystem {
                let s = host.system
                LabeledContent("CPU") { Text("\(s.cpuCores) cores") }
                if !s.cpuModel.isEmpty { LabeledContent("Model") { Text(verbatim: s.cpuModel) } }
                LabeledContent("Memory") { Text(verbatim: Amount.bytes(s.memoryTotal)) }
                LabeledContent("Disk") { Text("\(Amount.bytes(s.diskTotal)), \(Amount.bytes(s.diskUsed)) used then") }
            }
        } header: {
            Text("Last Known System")
        } footer: {
            if host.hasSystem { Text(verbatim: [host.system.hostname, host.system.platform, host.system.kernel].filter { !$0.isEmpty }.joined(separator: " · ")) }
        }
    }

    private var iconPicker: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 10) {
                iconChoice("", symbol: HostIcon.systemSymbol(os: host.os), label: "Its System")
                ForEach(HostIcon.icons, id: \.name) { iconChoice($0.name, symbol: $0.symbol, label: $0.label) }
            }
            .padding(.vertical, 4)
        }
    }

    private func iconChoice(_ icon: String, symbol: String, label: LocalizedStringKey) -> some View {
        let on = host.image.isEmpty && host.icon == icon
        return Button {
            Task { await update { ($0.icon, $0.image) = (icon, "") } }
        } label: {
            Image(systemName: symbol)
                .font(.title3)
                .frame(width: 44, height: 44)
                .background(on ? AnyShapeStyle(Color.accentColor.opacity(0.18)) : AnyShapeStyle(.quaternary), in: .rect(cornerRadius: 10))
                .overlay { if on { RoundedRectangle(cornerRadius: 10).stroke(Color.accentColor, lineWidth: 2) } }
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(label))
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func percent(_ used: UInt64, _ total: UInt64) -> String {
        Amount.share(used, of: total).map { ($0 * 100).formatted(.number.precision(.fractionLength(0))) + "%" } ?? "—"
    }

    private func poll() async {
        guard host.online, let inaba = session.inaba else { return }
        let system = inaba.host(host.id).system
        while !Task.isCancelled {
            switch await system.getSystemInfo(request: Inaba_V1_GetSystemInfoRequest()).result {
            case .success(let i): (info, noInfo) = (i, false)
            case .failure: noInfo = info == nil
            }
            direct = inaba.isDirect(host.id)
            try? await Task.sleep(for: .seconds(3))
        }
    }

    private func rename() async {
        let n = name.trimmingCharacters(in: .whitespaces)
        guard host.removable, !n.isEmpty, n != host.name else { return }
        await update { $0.name = n }
    }

    private func usePhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        photo = nil
        do {
            guard let data = try await item.loadTransferable(type: Data.self), let url = Picture.dataURL(data) else { return }
            guard url.utf8.count <= 256 << 10 else { problem = String(localized: "That picture is too large even when shrunk."); return }
            await update { $0.image = url }
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func update(_ change: (inout Inaba_V1_UpdateHostRequest) -> Void) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_UpdateHostRequest()
        req.id = host.id
        change(&req)
        saving = true
        defer { saving = false }
        do {
            let updated = try await inaba.hosts.updateHost(request: req).value()
            // The answer is the host as anyone sees it; the caller's own place on it stays.
            (host.name, host.icon, host.image, host.ownerTakesSeats) = (updated.name, updated.icon, updated.image, updated.ownerTakesSeats)
            name = host.name
            onChanged()
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// Updating the host's inaba from a channel, checked first, and restarting it, as iOS Settings has Software Update.
struct HostUpdateSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let current: String
    @State private var channel = "release"
    @State private var checked: Inaba_V1_CheckUpgradeResponse?
    @State private var busy = false
    @State private var askGh = false
    @State private var confirmUpgrade = false
    @State private var confirmRestart = false
    @State private var notice: String?
    @State private var problem: String?
    /// How often the host checks by itself, nil until it says, and left so by a host too old to.
    @State private var checkEvery: UInt32?

    private static let channels: [(String, LocalizedStringKey)] = [("release", "Release"), ("pre-release", "Pre-release"), ("nightly", "Nightly")]

    /// The hours the host's automatic check may be set to (the host's updateEvery); 0 never.
    private static let checkChoices: [(UInt32, LocalizedStringKey)] = [(0, "Never"), (1, "Every Hour"), (6, "Every 6 Hours"), (24, "Every Day"), (168, "Every Week")]

    var body: some View {
        Section {
            Picker("Channel", selection: $channel) {
                ForEach(Self.channels, id: \.0) { Text($0.1).tag($0.0) }
            }
            .onChange(of: channel) { checked = nil }
            if let checked {
                if checked.available {
                    if !checked.latest.isEmpty { LabeledContent("Available") { Text(verbatim: checked.latest) } } else { Text("This host cannot check first; updating fetches the newest build.").foregroundStyle(.secondary) }
                    Button("Update Now") { confirmUpgrade = true }.disabled(busy)
                } else {
                    Label("\(host.name) runs the newest build already.", systemImage: "checkmark.circle").foregroundStyle(.secondary)
                }
            } else {
                Button {
                    if channel == "nightly" { askGh = true } else { Task { await check() } }
                } label: {
                    HStack {
                        Text("Check for Update")
                        if busy { Spacer(); ProgressView() }
                    }
                }
                .disabled(busy)
            }
        } header: {
            Text("Software Update")
        } footer: {
            Text("Fetches the newest build of a channel from GitHub and restarts onto it.")
        }
        .task { checkEvery = try? await session.inaba?.host(host.id).system.getUpdateCheck(request: Inaba_V1_GetUpdateCheckRequest()).value().everyHours }
        .onAppear { if Self.channels.contains(where: { $0.0 == current }) { channel = current } }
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
        if let checkEvery {
            Section {
                Picker("Check Automatically", selection: Binding(get: { checkEvery }, set: { h in Task { await setCheckEvery(h) } })) {
                    ForEach(Self.checkChoices, id: \.0) { Text($0.1).tag($0.0) }
                }
            } footer: {
                Text("The host asks GitHub for a newer build of its channel this often, which lets GitHub see its IP address. Nightly builds are not checked.")
            }
        }
        Section {
            Button("Restart Host", role: .destructive) { confirmRestart = true }
                .confirmationDialog(Text("Restart \(host.name)?"), isPresented: $confirmRestart, titleVisibility: .visible) {
                    Button("Restart", role: .destructive) { Task { await restart() } }
                } message: {
                    Text("Turns that are running on it will end, for everyone using it. It is back in a few seconds.")
                }
        } footer: {
            Text("Stops its agents and terminals and starts it again, reading its settings and its inaba afresh.")
        }
        .alert(Text(verbatim: notice ?? ""), isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } })) {
            Button("OK", role: .cancel) {}
        }
        .problemAlert($problem)
    }

    private var request: Inaba_V1_UpgradeHostRequest {
        var r = Inaba_V1_UpgradeHostRequest()
        (r.channel, r.useGh) = (channel, channel == "nightly")
        return r
    }

    private func setCheckEvery(_ hours: UInt32) async {
        guard let inaba = session.inaba else { return }
        do {
            checkEvery = try await inaba.host(host.id).system.setUpdateCheck(request: .with { $0.everyHours = hours }).value().everyHours
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func check() async {
        guard let inaba = session.inaba else { return }
        busy = true
        defer { busy = false }
        switch await inaba.host(host.id).system.checkUpgrade(request: request).result {
        case .success(let r): checked = r
        case .failure(let e) where e.code == .unimplemented:
            // A host older than the check can still be updated, without knowing to what first.
            var r = Inaba_V1_CheckUpgradeResponse()
            r.available = true
            checked = r
        case .failure(let e): problem = Problem.describe(e)
        }
    }

    private func upgrade() async {
        guard let inaba = session.inaba else { return }
        busy = true
        defer { (busy, checked) = (false, nil) }
        do {
            let r = try await inaba.host(host.id).system.upgradeHost(request: request).value()
            notice = r.updated
                ? String(localized: "\(host.name) is updated to \(r.to) and restarting.")
                : String(localized: "\(host.name) runs the newest build already.")
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func restart() async {
        guard let inaba = session.inaba else { return }
        do {
            _ = try await inaba.host(host.id).system.restartHost(request: Inaba_V1_RestartHostRequest()).value()
            notice = String(localized: "\(host.name) is restarting.")
        } catch {
            problem = Problem.describe(error)
        }
    }
}
