import InabaClient
import InabaUI
import SwiftUI

/// Hosts, a host's threads, a thread: three columns on iPad, a stack on iPhone, as the split view
/// collapses by itself.
struct RootView: View {
    @Environment(Session.self) private var session
    @State private var host: Inaba_V1_Host?
    @State private var thread: Inaba_V1_Thread?
    @State private var account = false

    var body: some View {
        NavigationSplitView {
            HostsList(selection: $host)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Account", systemImage: "person.crop.circle") { account = true }
                    }
                }
        } content: {
            if let host {
                ThreadsList(host: host, selection: $thread)
            } else {
                ContentUnavailableView("No Host Selected", systemImage: "server.rack", description: Text("Pick a host to see its threads."))
            }
        } detail: {
            if let host, let thread {
                ThreadView(host: host, thread: thread)
            } else {
                ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
            }
        }
        .onChange(of: host?.id) { thread = nil }
        .sheet(isPresented: $account) { AccountView() }
    }
}

/// The server's hosts, those online first.
struct HostsList: View {
    @Environment(Session.self) private var session
    @Binding var selection: Inaba_V1_Host?
    @State private var hosts: [Inaba_V1_Host]?
    @State private var error = ""

    var body: some View {
        List(selection: Binding(get: { selection?.id }, set: { id in selection = hosts?.first { $0.id == id } })) {
            ForEach(hosts ?? [], id: \.id) { h in
                NavigationLink(value: h.id) {
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(h.name)
                            Text(h.shared ? "Shared by \(h.ownerName)" : [h.os, h.arch].filter { !$0.isEmpty }.joined(separator: " · "))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    } icon: {
                        Badge(symbol: "server.rack", on: h.online, size: 28)
                    }
                }
                .accessibilityValue(h.online ? "Online" : "Offline")
            }
        }
        .overlay {
            if let hosts, hosts.isEmpty {
                ContentUnavailableView("No Hosts", systemImage: "server.rack", description: Text("Run `inaba login` on a computer to add it as a host."))
            } else if hosts == nil, !error.isEmpty {
                ContentUnavailableView("Can't Reach the Server", systemImage: "wifi.exclamationmark", description: Text(error))
            } else if hosts == nil {
                ProgressView()
            }
        }
        .navigationTitle("Hosts")
        .refreshable { await load() }
        .task { await load() }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).result {
        case .success(let r):
            hosts = r.hosts.sorted { ($0.online ? 0 : 1, $0.name.localizedLowercase) < ($1.online ? 0 : 1, $1.name.localizedLowercase) }
            error = ""
        case .failure(let e):
            error = e.message ?? e.localizedDescription
        }
    }
}

/// A host's threads, the latest first.
struct ThreadsList: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @Binding var selection: Inaba_V1_Thread?
    @State private var threads: [Inaba_V1_Thread]?
    @State private var error = ""

    var body: some View {
        List(selection: Binding(get: { selection?.id }, set: { id in selection = threads?.first { $0.id == id } })) {
            ForEach(threads ?? [], id: \.id) { t in
                NavigationLink(value: t.id) {
                    VStack(alignment: .leading, spacing: 3) {
                        HStack {
                            Text(t.title.isEmpty ? "New thread" : t.title).lineLimit(1)
                            Spacer()
                            if t.hasUpdatedAt {
                                Text(t.updatedAt.date, format: .relative(presentation: .named)).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        HStack(spacing: 6) {
                            ThreadStatusLabel(status: t.status)
                            Text(t.provider).foregroundStyle(.secondary)
                        }
                        .font(.caption)
                    }
                }
            }
        }
        .overlay {
            if !host.online, threads == nil {
                ContentUnavailableView("\(host.name) Is Offline", systemImage: "moon.zzz", description: Text("Its threads show once it is back."))
            } else if let threads, threads.isEmpty {
                ContentUnavailableView("No Threads", systemImage: "bubble.left.and.text.bubble.right")
            } else if threads == nil, !error.isEmpty {
                ContentUnavailableView("Can't Reach \(host.name)", systemImage: "exclamationmark.triangle", description: Text(error))
            } else if threads == nil {
                ProgressView()
            }
        }
        .navigationTitle(host.name)
        .refreshable { await load() }
        .task(id: host.id) {
            threads = nil
            await load()
        }
    }

    private func load() async {
        guard let inaba = session.inaba, host.online else { return }
        switch await inaba.host(host.id).threads.listThreads(request: Inaba_V1_ListThreadsRequest()).result {
        case .success(let r):
            threads = r.threads.sorted { $0.updatedAt.date > $1.updatedAt.date }
            error = ""
        case .failure(let e):
            error = e.message ?? e.localizedDescription
        }
    }
}

/// What a thread is doing, in a word and a colour.
struct ThreadStatusLabel: View {
    let status: Inaba_V1_ThreadStatus

    var body: some View {
        switch status {
        case .running: Label("Working", systemImage: "circle.fill").foregroundStyle(.blue)
        case .waiting: Label("Needs you", systemImage: "exclamationmark.circle.fill").foregroundStyle(.orange)
        default: Label("Idle", systemImage: "circle").foregroundStyle(.secondary)
        }
    }
}

/// One thread. shortcut: its title and state only; the conversation (ThreadService.Subscribe) is yoke's next part.
struct ThreadView: View {
    let host: Inaba_V1_Host
    let thread: Inaba_V1_Thread

    var body: some View {
        ContentUnavailableView {
            Label(thread.title.isEmpty ? "New thread" : thread.title, systemImage: "bubble.left.and.text.bubble.right")
        } description: {
            Text("\(thread.provider) on \(host.name)\n\(thread.cwd)")
        } actions: {
            ThreadStatusLabel(status: thread.status)
        }
        .navigationTitle(thread.title.isEmpty ? "New thread" : thread.title)
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// Who is signed in where, and signing out.
struct AccountView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var confirm = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Name", value: session.user.map { $0.displayName.isEmpty ? $0.name : $0.displayName } ?? "…")
                    LabeledContent("Server", value: session.inaba?.server.host() ?? "")
                }
                Section {
                    Button("Sign Out", role: .destructive) { confirm = true }
                } footer: {
                    Text("This device's API token stays listed in the web UI until it is revoked there.")
                }
            }
            .navigationTitle("Account")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
            .confirmationDialog("Sign out of \(session.inaba?.server.host() ?? "the server")?", isPresented: $confirm, titleVisibility: .visible) {
                Button("Sign Out", role: .destructive) {
                    dismiss()
                    session.signOut()
                }
            }
        }
    }
}
