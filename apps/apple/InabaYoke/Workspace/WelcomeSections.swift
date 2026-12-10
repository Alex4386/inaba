import InabaAPI
import SwiftUI

/// The first-run guide, while a host has no projects: whether its agents can run, adding a project,
/// and starting a thread. Dismissed per host on this device.
struct WelcomeSections: View {
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    let onAddProject: () -> Void
    /// Opens the host's settings; nil when the account may not change them.
    let onProviders: (() -> Void)?
    let onDismiss: () -> Void

    var body: some View {
        Section {
            VStack(alignment: .leading, spacing: 6) {
                Text("Welcome to inaba").font(.title2.bold())
                Text("This host has no projects yet. Three steps get you to your first thread.").foregroundStyle(.secondary)
            }
            .padding(.vertical, 4)
        }
        Section("1. Check Your Agents") {
            if let providers = workspace.providers {
                if providers.isEmpty {
                    agent(Text("No agents configured"),
                          onProviders == nil ? Text("This host has no providers, so threads cannot start. Ask its owner to add one.")
                              : Text("This host has no providers, so threads cannot start. Add one in the host's settings."),
                          ready: nil)
                }
                ForEach(providers, id: \.id) { p in
                    agent(Text(verbatim: p.shownName),
                          p.structured ? Text("Can run chat threads.") : Text("Runs only as a terminal, without a chat view."),
                          ready: p.structured)
                }
            } else {
                ProgressView()
            }
            if let onProviders {
                Button("Open Host Settings", systemImage: "gearshape", action: onProviders)
            }
        }
        Section("2. Add a Project") {
            if host.may(.manageProjects) {
                Button("Add Project…", systemImage: "folder.badge.plus", action: onAddProject)
            } else {
                Text("Your account cannot add projects on this host. Ask its owner to add one.").foregroundStyle(.secondary)
            }
        }
        Section("3. Start a Thread") {
            Label("Tap New Thread and say what you want done.", systemImage: "square.and.pencil").foregroundStyle(.secondary)
        }
        Section {
            Button("Dismiss Guide", role: .cancel, action: onDismiss)
        }
    }

    /// An agent and whether it is ready; nil is "not ready".
    private func agent(_ name: Text, _ detail: Text, ready: Bool?) -> some View {
        LabeledContent {
            switch ready {
            case true?: Label("Ready", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
            case false?: Label("Terminal Only", systemImage: "apple.terminal").foregroundStyle(.blue)
            case nil: Label("Not Ready", systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            }
        } label: {
            name
            detail
        }
        .labelStyle(.titleAndIcon)
    }
}

/// A host with no thread open: its latest threads, to go back to.
struct HostHome: View {
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    @Binding var threadID: String

    var body: some View {
        let recent = Array((workspace.threads ?? []).filter { !$0.isArchived }.prefix(6))
        if workspace.threads == nil {
            ProgressView()
        } else if recent.isEmpty {
            ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
        } else {
            List {
                Section("Recent") {
                    ForEach(recent, id: \.id) { t in
                        Button { threadID = t.id } label: {
                            ThreadRow(thread: t, agent: workspace.agentName(t.provider),
                                      unread: t.isUnread(marks: workspace.marks), muted: workspace.snoozes.thread(t.id),
                                      project: workspace.project(t.projectID)?.name)
                        }
                        .foregroundStyle(.primary)
                    }
                }
            }
            .navigationTitle(host.name)
            .navigationBarTitleDisplayMode(.inline)
        }
    }
}
