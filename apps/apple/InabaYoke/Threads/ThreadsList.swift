import InabaAPI
import SwiftUI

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
            if !host.online, threads == nil, !error.isEmpty {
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
        // Asked even when the host looked offline: it may be back since the list was read.
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).threads.listThreads(request: Inaba_V1_ListThreadsRequest()).result {
        case .success(let r):
            threads = r.threads.sorted { $0.updatedAt.date > $1.updatedAt.date }
            error = ""
        case .failure(let e):
            error = e.message ?? e.localizedDescription
        }
    }
}
