import InabaAPI
import SwiftUI

/// A thread of one of the account's hosts, as the watch lists it.
struct WatchThread: Identifiable, Hashable {
    let host: Inaba_V1_Host
    var thread: Inaba_V1_Thread
    var id: String { host.id + "/" + thread.id }
}

/// Every online host's threads in one list: those asking for an answer first, then those working, then the
/// rest, last active first. Read again every few seconds while it is on screen.
struct ThreadsView: View {
    @Environment(WatchSession.self) private var session
    let inaba: Inaba
    @State private var threads: [WatchThread]?
    @State private var error = ""
    @State private var path: [WatchThread] = []

    /// How many of the quiet ones are listed: the watch is for what is going on now.
    private static let recent = 20

    var body: some View {
        NavigationStack(path: $path) {
            List {
                let all = threads ?? []
                let asks = all.filter { $0.thread.status == .waiting }
                let working = all.filter { $0.thread.status != .waiting && $0.thread.isWorking }
                let rest = all.filter { $0.thread.status != .waiting && !$0.thread.isWorking }.prefix(Self.recent)
                section("Needs you", asks)
                section("Working", working)
                section("Recent", Array(rest))
            }
            .overlay {
                if threads == nil {
                    if error.isEmpty { ProgressView() } else { Text(error).font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.center) }
                } else if threads?.isEmpty == true {
                    ContentUnavailableView("No Threads", systemImage: "text.bubble")
                }
            }
            .navigationTitle(Text(verbatim: "Inaba Yoke"))
            .navigationDestination(for: WatchThread.self) { t in
                ThreadScreen(inaba: inaba, item: t)
            }
        }
        .task {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(10))
            }
        }
        .onChange(of: session.opened, initial: true) { _, route in
            guard let route, let thread = route.thread else { return }
            session.opened = nil
            Task { await open(host: route.host, thread: thread) }
        }
    }

    @ViewBuilder private func section(_ title: LocalizedStringKey, _ items: [WatchThread]) -> some View {
        if !items.isEmpty {
            Section(title) {
                ForEach(items) { t in
                    NavigationLink(value: t) { ThreadRow(item: t) }
                }
            }
        }
    }

    private func load() async {
        do {
            let hosts = try await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value().hosts.filter(\.online)
            let found = await withTaskGroup(of: [WatchThread].self) { group in
                for host in hosts {
                    group.addTask {
                        let threads = (try? await inaba.host(host.id).threads.listThreads(request: Inaba_V1_ListThreadsRequest()).value().threads) ?? []
                        return threads.filter { !$0.isArchived }.map { WatchThread(host: host, thread: $0) }
                    }
                }
                return await group.reduce(into: []) { $0 += $1 }
            }
            threads = found.sorted { ($0.thread.lastActive, $1.id) > ($1.thread.lastActive, $0.id) }
            error = ""
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// A notification's thread: opened from the list, or read on its own when the list does not have it yet.
    private func open(host: String, thread: String) async {
        if threads == nil { await load() }
        if let t = threads?.first(where: { $0.host.id == host && $0.thread.id == thread }) {
            path = [t]
            return
        }
        guard let h = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value().hosts.first(where: { $0.id == host }),
              let t = try? await inaba.host(host).threads.getThread(request: .with { $0.threadID = thread }).value()
        else { return }
        path = [WatchThread(host: h, thread: t)]
    }
}

/// A thread's title, its host, and what it is doing.
struct ThreadRow: View {
    let item: WatchThread

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 4) {
                if item.thread.isWorking { ProgressView().controlSize(.mini).frame(width: 14, height: 14) }
                if item.thread.title.isEmpty { Text("New thread").lineLimit(2) } else { Text(verbatim: item.thread.title).lineLimit(2) }
            }
            StateText(state: item.thread.state, at: item.thread.lastActive).font(.footnote)
            Text(verbatim: item.host.name).font(.footnote).foregroundStyle(.secondary).lineLimit(1)
        }
    }
}

/// A thread's state in words, as Inaba Yoke says it on the iPhone.
struct StateText: View {
    let state: ThreadState
    let at: Date

    var body: some View {
        switch state {
        case .asks: Text("Needs you").foregroundStyle(.blue).fontWeight(.medium)
        case .working(let what): (what.isEmpty ? Text("Working…") : Text(verbatim: what)).foregroundStyle(.secondary).lineLimit(1)
        case .background(let n): Text("\(Int(n)) background agents").foregroundStyle(.secondary)
        case .failed: Text("Failed").foregroundStyle(.red)
        case .inTerminal: Text("In the terminal").foregroundStyle(.secondary)
        case .done, .notStarted: Text(at, style: .relative).foregroundStyle(.secondary)
        }
    }
}
