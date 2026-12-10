import InabaAPI
import InabaUI
import SwiftUI

/// The server's hosts, those online first, read again every few seconds while the window is up, under Recent, every
/// host's threads in one list, on iPad and the Mac. The last host used opens again, and a lone host opens by itself.
struct HostsList: View {
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.openThread) private var openThread
    @Binding var selectedID: String
    @Binding var selected: Inaba_V1_Host?
    /// The server has no host for this account, as the last read said.
    @Binding var empty: Bool
    /// Recent is picked, in place of a host.
    @Binding var recent: Bool
    let reload: Int
    /// Which of the two was picked last on this device, for the next launch.
    @AppStorage("recentThreads") private var recentMode = false
    @State private var hosts: [Inaba_V1_Host]?
    @State private var error = ""
    /// Hosts the last read said were online: one counts as offline only once two reads say so.
    @State private var wasOnline: Set<String> = []
    @State private var adding = false
    @State private var settingsFor: Inaba_V1_Host?

    var body: some View {
        List(selection: Binding(get: { recent ? Self.recentTag : selectedID.isEmpty ? nil : selectedID }, set: { id in
            if id == Self.recentTag {
                (recent, recentMode) = (true, true)
                return
            }
            recent = false
            // None, as going back to this list on iPhone: what was picked last stays the one to open with.
            if id != nil { recentMode = false }
            pick(id ?? "")
        })) {
            // On iPhone, Recent is a tab of the bar at the foot instead (RootView).
            if hosts?.isEmpty == false, UIDevice.current.userInterfaceIdiom != .phone {
                Section {
                    NavigationLink(value: Self.recentTag) { Label("Recent", systemImage: "clock") }
                }
            }
            Section {
                ForEach(hosts ?? [], id: \.id) { h in
                    NavigationLink(value: h.id) {
                        Label {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: h.name)
                                subtitle(h).font(.caption).foregroundStyle(.secondary)
                            }
                        } icon: {
                            HostIcon(host: h)
                        }
                    }
                    .accessibilityValue(h.online ? Text("Online") : Text("Offline"))
                    .contextMenu { actions(h) }
                    .swipeActions(edge: .trailing) { actions(h) }
                }
            }
        }
        .overlay {
            if let hosts, hosts.isEmpty {
                ContentUnavailableView {
                    Label("No Hosts", systemImage: "server.rack")
                } description: {
                    Text("Add a computer with the Inaba app, or `inaba login` in a terminal.")
                } actions: {
                    Button("Add Host") { adding = true }.buttonStyle(.borderedProminent)
                }
            } else if hosts == nil, !error.isEmpty {
                ContentUnavailableView {
                    Label("Can't Reach the Server", systemImage: "wifi.exclamationmark")
                } description: {
                    Text(verbatim: error)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else if hosts == nil {
                ProgressView()
            }
        }
        .safeAreaInset(edge: .bottom) {
            if hosts != nil, !error.isEmpty { ProblemBanner(text: error) }
        }
        .navigationTitle("Hosts")
        // On the Mac beside the sidebar's toggle, as Notes' New Folder.
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("Add Host", systemImage: "plus") { adding = true }
            }
        }
        .focusedSceneValue(\.addHost) { adding = true }
        .refreshable { await load() }
        // Picked elsewhere (a link, a notification, Add Host): the host it names, as far as the list knows it.
        .onChange(of: selectedID) { _, id in
            let now = hosts?.first { $0.id == id }
            if now != selected { selected = now }
        }
        .task(id: "\(reload) \(scenePhase != .background)") {
            guard scenePhase != .background else { return }
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(5))
            }
        }
        // Given the account outright: on the Mac a sheet from a split view's column does not inherit it.
        .sheet(isPresented: $adding) { SheetStack { AddHostView { host in adding = false; selectedID = host.id } }.environment(session) }
        .sheet(isPresented: Binding(get: { settingsFor != nil }, set: { if !$0 { settingsFor = nil } })) {
            if let h = settingsFor {
                SheetStack {
                    HostSettingsView(host: hosts?.first { $0.id == h.id } ?? h, onChanged: { Task { await load() } }, onRemoved: {
                        settingsFor = nil
                        if selectedID == h.id { selectedID = "" }
                        Task { await load() }
                    }, onOpenThread: { id in
                        settingsFor = nil
                        openThread(h.id, id)
                    })
                }
                .environment(session)
            }
        }
    }

    /// Recent's row in the list's selection: no host has it as its id, which the server makes of hex digits.
    private static let recentTag = " recent"

    @ViewBuilder private func actions(_ h: Inaba_V1_Host) -> some View {
        if h.may(.hostSettings) {
            Button("Host Settings", systemImage: "gearshape") { settingsFor = h }
        }
    }

    /// Where it runs and whose it is; an offline host says so in words, not by colour alone.
    private func subtitle(_ h: Inaba_V1_Host) -> Text {
        let place = Self.platform(os: h.os, arch: h.arch)
        let what = h.shared ? Text("Shared by \(h.ownerName)") : Text(verbatim: place)
        return h.online ? what : Text("Offline") + Text(verbatim: place.isEmpty && !h.shared ? "" : " · ") + what
    }

    /// What a person calls the machine, not what Go does: "macOS · Apple silicon", not "darwin · arm64".
    static func platform(os: String, arch: String) -> String {
        let name = ["darwin": "macOS", "linux": "Linux", "windows": "Windows", "freebsd": "FreeBSD"][os] ?? os
        let chip: String = switch (os, arch) {
        case ("darwin", "arm64"): "Apple silicon"
        case ("darwin", "amd64"): "Intel"
        case (_, "amd64"): "x86-64"
        case (_, "arm64"): "ARM64"
        default: arch
        }
        return [name, chip].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func pick(_ id: String) {
        selectedID = id
        selected = hosts?.first { $0.id == id }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).result {
        case .success(let r):
            var list = r.hosts
            for i in list.indices where !list[i].online && wasOnline.contains(list[i].id) { list[i].online = true }
            wasOnline = Set(r.hosts.filter(\.online).map(\.id))
            list.sort { ($0.online ? 0 : 1, $0.name.localizedLowercase) < ($1.online ? 0 : 1, $1.name.localizedLowercase) }
            if list != hosts { hosts = list }
            empty = list.isEmpty
            error = ""
            // The picked host as just read (or as the window last had it), so its state is current.
            let now = list.first { $0.id == selectedID }
            if now != selected { selected = now }
        case .failure(let e):
            // Cancelled, as the list was read again: nothing failed.
            if !Task.isCancelled { error = Problem.describe(e) }
        }
    }
}
