import InabaAPI
import SwiftUI

/// A first-run guide while a host has no projects: whether its agents can run, adding a project, starting a
/// thread. Shows nothing once a project exists or once dismissed on this device, so it can sit over an empty list.
/// onProviders and onAddProject are left out when the account may not do those.
struct HostWelcomeView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var onProviders: (() -> Void)?
    var onAddProject: (() -> Void)?
    @State private var empty: Bool?
    @State private var providers: [Inaba_V1_Provider]?
    @State private var failed = false
    @State private var dismissed = false

    private var key: String { "welcomeDismissed.\(host.id)" }

    var body: some View {
        Group {
            if empty == true, !dismissed {
                List {
                    Section {
                        VStack(alignment: .leading, spacing: 6) {
                            Text("Welcome to inaba").font(.title2.bold())
                            Text("This host has no projects yet. Three steps get you to your first thread.").foregroundStyle(.secondary)
                        }
                        .padding(.vertical, 4)
                    }
                    Section("1. Check Your Agents") { agents }
                    Section {
                        if let onAddProject {
                            Button("Add Project", systemImage: "folder.badge.plus", action: onAddProject)
                        } else {
                            Text("Your account cannot add projects on this host. Ask its owner to add one.").foregroundStyle(.secondary)
                        }
                    } header: {
                        Text("2. Add a Project")
                    } footer: {
                        Text("Pick a folder on this host for agents to work in.")
                    }
                    Section("3. Start a Thread") {
                        Text("Open a project's menu and choose New Thread, then type what you want done.").foregroundStyle(.secondary)
                    }
                    Section {
                        Button("Dismiss") {
                            UserDefaults.standard.set(true, forKey: key)
                            dismissed = true
                        }
                    }
                }
            }
        }
        .task(id: host.id) {
            dismissed = UserDefaults.standard.bool(forKey: key)
            await watch()
        }
    }

    @ViewBuilder private var agents: some View {
        if let providers, !providers.isEmpty {
            ForEach(providers, id: \.id) { p in
                LabeledContent {
                    Text(p.structured ? "Ready" : "Terminal Only").foregroundStyle(p.structured ? .green : .secondary)
                } label: {
                    Text(verbatim: p.displayName.isEmpty ? p.id : p.displayName)
                    Text(p.structured ? "Can run chat threads." : "Runs only as a terminal, without a chat view.")
                }
            }
        } else if failed {
            Text("Could not load this host's agents").foregroundStyle(.secondary)
        } else if providers != nil {
            Text(onProviders == nil
                ? "This host has no providers, so threads cannot start. Ask its owner to add one."
                : "This host has no providers, so threads cannot start. Add one in the host's settings.")
                .foregroundStyle(.secondary)
        } else {
            ProgressView()
        }
        if let onProviders {
            Button("Open Providers", systemImage: "cpu", action: onProviders)
        }
    }

    /// Asked again every few seconds until a project exists, so one added elsewhere hides the guide.
    private func watch() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        while !Task.isCancelled, !dismissed {
            if let r = try? await h.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value() {
                empty = r.projects.isEmpty
                if !r.projects.isEmpty { return }
                if providers == nil {
                    switch await h.threads.listProviders(request: Inaba_V1_ListProvidersRequest()).result {
                    case .success(let p): providers = p.providers
                    case .failure: failed = true
                    }
                }
            }
            try? await Task.sleep(for: .seconds(3))
        }
    }
}
