import InabaAPI
import SwiftUI

/// One host's settings: about, usage, sharing, agents, modules, automations, housekeeping, archiving quiet threads, going on after a
/// usage limit, and removing it.
/// Pushed in a stack, or shown in SheetStack; onChanged tells the hosts list its name or look changed.
struct HostSettingsView: View {
    /// The host as the caller last read it; `host` is this screen's copy, which About edits.
    private let given: Inaba_V1_Host
    @State private var host: Inaba_V1_Host
    var onChanged: () -> Void = {}
    var onRemoved: () -> Void = {}
    var onOpenThread: (String) -> Void = { _ in }
    @State private var removing: Inaba_V1_Host?
    /// Software Update pushed at once, as the update alert's Update opens it.
    @State private var showingUpdate: Bool
    @Environment(Session.self) private var session
    /// The host's archive policy, nil until read or when it could not be.
    @State private var archiveDays: UInt32?
    /// The folder Clone Repository clones into, as saved and as typed; nil until read or when it could not be.
    @State private var cloneFolder: String?
    @State private var cloneFolderTyped = ""
    @State private var problem: String?

    init(host: Inaba_V1_Host, openUpdate: Bool = false, onChanged: @escaping () -> Void = {}, onRemoved: @escaping () -> Void = {}, onOpenThread: @escaping (String) -> Void = { _ in }) {
        (given, _host, _showingUpdate) = (host, State(initialValue: host), State(initialValue: openUpdate))
        (self.onChanged, self.onRemoved, self.onOpenThread) = (onChanged, onRemoved, onOpenThread)
    }

    private var platform: String { HostsList.platform(os: host.os, arch: host.arch) }

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    HostIcon(host: host, size: 52)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(verbatim: host.name).font(.title3.bold())
                        Group {
                            Text(host.online ? "Online" : "Offline") + Text(verbatim: " · ") + Text(host.shared ? "Shared" : "Personal")
                            if !platform.isEmpty { Text(verbatim: platform) }
                        }
                        .font(.subheadline).foregroundStyle(.secondary)
                    }
                }
                .accessibilityElement(children: .combine)
            }
            Section {
                NavigationLink { HostAboutView(host: $host, onChanged: onChanged) } label: { Label("About", systemImage: "info.circle") }
                NavigationLink { HostUsageView(host: host, onOpenThread: onOpenThread) } label: { Label("Usage", systemImage: "chart.bar") }
                    .disabled(!host.online)
                if host.canShare {
                    NavigationLink { HostSharingView(host: host) } label: { Label("Sharing", systemImage: "person.2") }
                }
            }
            Section {
                NavigationLink { ProvidersView(host: host) } label: { Label("Providers", systemImage: "cpu") }
                NavigationLink { ModulesView(host: host) } label: { Label("Modules", systemImage: "puzzlepiece.extension") }
                NavigationLink { AutomationsView(host: host, onOpenThread: onOpenThread) } label: { Label("Automations", systemImage: "clock.arrow.2.circlepath") }
                if host.online, host.may(.housekeeping) {
                    NavigationLink { HostHousekeepingView(host: host) } label: { Label("Housekeeping", systemImage: "trash.slash") }
                }
            } footer: {
                if !host.online { Text("\(host.name) is offline. Its settings show once it is back.") }
            }
            .disabled(!host.online)
            if host.online, let archiveDays {
                Section {
                    Picker("Archive Quiet Threads", selection: Binding(get: { archiveDays }, set: { d in Task { await setArchiveDays(d) } })) {
                        // A value set elsewhere that is not one of the choices still shows.
                        ForEach(Set(Self.archiveChoices + [archiveDays]).sorted(), id: \.self) { d in
                            (d == 0 ? Text("Never") : Text("After \(Int(d)) Days")).tag(d)
                        }
                    }
                } footer: {
                    Text("Threads nothing happened in for this long are archived by themselves, except pinned or working ones. Archiving can be undone.")
                }
            }
            if host.online {
                AutoResumeSection(host: host, disabled: !host.may(.hostSettings))
                AutoContinueSection(host: host, disabled: !host.may(.hostSettings))
            }
            if host.online, host.may(.hostSettings), let cloneFolder {
                Section {
                    TextField("Clone Folder", text: $cloneFolderTyped, prompt: Text(verbatim: "~"))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .font(.body.monospaced())
                        .submitLabel(.done)
                        .onSubmit { Task { await setCloneFolder() } }
                    if cloneFolderTyped != cloneFolder {
                        Button("Save") { Task { await setCloneFolder() } }
                    }
                } header: {
                    Text("Clone Folder")
                } footer: {
                    Text("Where Clone Repository puts a new clone unless given another path: an absolute path or ~/….")
                }
            }
            if host.removable {
                Section {
                    Button("Remove Host", role: .destructive) { removing = host }
                }
            }
        }
        .navigationTitle("Host Settings")
        .navigationBarTitleDisplayMode(.inline)
        .removeHostDialog($removing) { _ in onRemoved() }
        // The caller reads its hosts again every few seconds: one coming online opens its settings.
        .onChange(of: given) { _, h in host = h }
        .navigationDestination(isPresented: $showingUpdate) {
            // About's own update rows, on a page of their own, as Settings' General has Software Update: they sit at About's foot.
            Form { HostUpdateSection(host: host, current: host.system.updateChannel) }.navigationTitle("Software Update")
        }
        .task(id: host.online) {
            await loadArchiveDays()
            await loadCloneFolder()
        }
        .problemAlert($problem)
    }

    /// How long a thread may sit quiet before the host archives it, as the web offers; 0 never.
    private static let archiveChoices: [UInt32] = [0, 1, 3, 7, 14, 30, 90]

    private func loadArchiveDays() async {
        guard host.online, let inaba = session.inaba else { return }
        // An older host without the policy, or one that does not answer, simply has no row for it.
        archiveDays = try? await inaba.host(host.id).housekeeping.getArchivePolicy(request: Inaba_V1_GetArchivePolicyRequest()).value().afterDays
    }

    private func loadCloneFolder() async {
        guard host.online, host.may(.hostSettings), let inaba = session.inaba else { return }
        // An older host that cannot clone has no row for it.
        guard let folder = try? await inaba.host(host.id).projects.getCloneTarget(request: Inaba_V1_GetCloneTargetRequest()).value().folder else { return }
        (cloneFolder, cloneFolderTyped) = (folder, folder)
    }

    private func setCloneFolder() async {
        guard let inaba = session.inaba, cloneFolderTyped != cloneFolder else { return }
        var req = Inaba_V1_SetCloneFolderRequest()
        req.folder = cloneFolderTyped.trimmingCharacters(in: .whitespaces)
        do {
            let folder = try await inaba.host(host.id).projects.setCloneFolder(request: req).value().folder
            (cloneFolder, cloneFolderTyped) = (folder, folder)
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func setArchiveDays(_ days: UInt32) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ArchivePolicy()
        req.afterDays = days
        do {
            archiveDays = try await inaba.host(host.id).housekeeping.setArchivePolicy(request: req).value().afterDays
        } catch {
            problem = Problem.describe(error)
        }
    }
}

extension EnvironmentValues {
    /// Told the id of a host just removed, so the window showing it leaves it.
    @Entry var hostRemoved: (String) -> Void = { _ in }
    /// Opens a host's thread in this window, as if picked.
    @Entry var openThread = ThreadOpener()
}

/// Opens a host's thread in the window: one for the window's life, its action set anew at each drawing. A closure
/// made at each drawing was a new value each time the window was drawn, at each event of a running turn, and drew
/// again every view reading it, the open thread's among them.
final class ThreadOpener {
    private var open: (_ host: String, _ thread: String) -> Void = { _, _ in }

    func callAsFunction(_ host: String, _ thread: String) { open(host, thread) }

    /// The same opener, now doing what open does.
    func doing(_ open: @escaping (_ host: String, _ thread: String) -> Void) -> ThreadOpener {
        self.open = open
        return self
    }
}

extension View {
    /// Asks before removing a host, then removes it: from the settings, or a host row's menu.
    func removeHostDialog(_ host: Binding<Inaba_V1_Host?>, onRemoved: @escaping (Inaba_V1_Host) -> Void) -> some View {
        modifier(RemoveHostDialog(host: host, onRemoved: onRemoved))
    }
}

private struct RemoveHostDialog: ViewModifier {
    @Environment(Session.self) private var session
    @Environment(\.hostRemoved) private var hostRemoved
    @Binding var host: Inaba_V1_Host?
    let onRemoved: (Inaba_V1_Host) -> Void
    @State private var problem: String?

    func body(content: Content) -> some View {
        content
            .confirmationDialog(
                Text("Remove \(host?.name ?? "")?"),
                isPresented: Binding(get: { host != nil }, set: { if !$0 { host = nil } }),
                titleVisibility: .visible,
                presenting: host
            ) { h in
                Button("Remove Host", role: .destructive) { Task { await remove(h) } }
            } message: { h in
                Text(h.shared
                    ? "Nobody on this server can use it any more. The machine keeps its threads; run inaba login there to add it again."
                    : "It stops being your host. The machine keeps its threads; run inaba login there to add it again.")
            }
            .problemAlert($problem)
    }

    private func remove(_ h: Inaba_V1_Host) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteHostRequest()
        req.id = h.id
        do {
            _ = try await inaba.hosts.deleteHost(request: req).value()
            onRemoved(h)
            hostRemoved(h.id)
        } catch {
            problem = Problem.describe(error)
        }
    }
}
