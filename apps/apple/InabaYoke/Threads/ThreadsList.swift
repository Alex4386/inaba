import InabaAPI
import SwiftUI

/// A host's threads, the latest first.
struct ThreadsList: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @Binding var selectedID: String
    @Binding var selected: Inaba_V1_Thread?
    let reload: Int
    @State private var threads: [Inaba_V1_Thread]?
    /// What each agent is called on this host, by provider id.
    @State private var agents: [String: String] = [:]
    @State private var error = ""

    var body: some View {
        List(selection: Binding(get: { selectedID.isEmpty ? nil : selectedID }, set: { pick($0 ?? "") })) {
            ForEach(threads ?? [], id: \.id) { t in
                NavigationLink(value: t.id) { ThreadRow(thread: t, agent: agents[t.provider] ?? t.provider) }
                    // The line between rows starts under the title, where the row does.
                    .alignmentGuide(.listRowSeparatorLeading) { _ in 0 }
            }
        }
        .overlay {
            if let threads, threads.isEmpty {
                ContentUnavailableView("No Threads", systemImage: "bubble.left.and.text.bubble.right")
            } else if threads == nil, !error.isEmpty {
                ContentUnavailableView {
                    if host.online {
                        Label("Can't Reach \(host.name)", systemImage: "exclamationmark.triangle")
                    } else {
                        Label("\(host.name) Is Offline", systemImage: "moon.zzz")
                    }
                } description: {
                    if host.online { Text(verbatim: error) } else { Text("Its threads show once it is back.") }
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else if threads == nil {
                ProgressView()
            }
        }
        .safeAreaInset(edge: .bottom) {
            if threads != nil, !error.isEmpty { ProblemBanner(text: error) }
        }
        .navigationTitle(host.name)
        .refreshable { await load() }
        .task(id: "\(host.id) \(reload)") { await load() }
        .onChange(of: host.id) { (threads, agents) = (nil, [:]) }
    }

    private func pick(_ id: String) {
        selectedID = id
        selected = threads?.first { $0.id == id }
    }

    private func load() async {
        // Asked even when the host looked offline: it may be back since the list was read.
        guard let inaba = session.inaba else { return }
        let service = inaba.host(host.id).threads
        if agents.isEmpty, let r = try? await service.listProviders(request: Inaba_V1_ListProvidersRequest()).value() {
            agents = Dictionary(r.providers.map { ($0.id, $0.displayName.isEmpty ? $0.id : $0.displayName) }, uniquingKeysWith: { a, _ in a })
        }
        switch await service.listThreads(request: Inaba_V1_ListThreadsRequest()).result {
        case .success(let r):
            threads = r.threads.sorted { $0.updatedAt.date > $1.updatedAt.date }
            error = ""
            // The picked thread as just read (or as the window last had it).
            selected = threads?.first { $0.id == selectedID }
        case .failure(let e):
            error = Problem.describe(e)
        }
    }
}

/// One thread in the list: its title and when it last moved, then what it is doing and its agent.
/// At the largest text sizes the date goes under the title rather than squeeze it.
struct ThreadRow: View {
    let thread: Inaba_V1_Thread
    let agent: String
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout())
            layout {
                ThreadTitle(thread: thread).lineLimit(2)
                if !typeSize.isAccessibilitySize { Spacer(minLength: 8) }
                if thread.hasUpdatedAt {
                    Text(thread.updatedAt.date, format: .relative(presentation: .named)).font(.caption).foregroundStyle(.secondary)
                }
            }
            HStack(spacing: 6) {
                ThreadStatusLabel(status: thread.status)
                Text(verbatim: "·").foregroundStyle(.tertiary).accessibilityHidden(true)
                Text(verbatim: agent).foregroundStyle(.secondary)
            }
            .font(.caption)
        }
    }
}
