import InabaAPI
import SwiftUI

/// A panel of a thread opened in a window of its own, on iPad and the Mac: what the window is restored to.
struct PaneLink: Codable, Hashable {
    enum Kind: String, Codable { case browser, files, changes, git }
    var host: String
    var thread: String
    var kind: Kind
    /// The browser's tab, by its page's id; empty for the others.
    var page = ""

    /// The panel's link, for those a window of their own can show.
    init?(host: String, thread: String, panel: Panel?, page: String = "") {
        switch panel {
        case .browser: kind = .browser
        case .files, .file: kind = .files
        case .git: kind = .git
        case .changes(let from, let to) where from.isEmpty && to.isEmpty: kind = .changes
        default: return nil
        }
        (self.host, self.thread, self.page) = (host, thread, page)
    }
}

/// A thread's panel alone in a window: it watches what the thread shows and changes nothing, as a tab the web opens
/// in a window of its own does; the window the thread is open in keeps its seat. It reads the host and the panel
/// through the account, as any window does.
struct PaneWindow: View {
    @Environment(Session.self) private var session
    let link: PaneLink
    @State private var host: Inaba_V1_Host?

    var body: some View {
        NavigationStack {
            Group {
                if let host, let inaba = session.inaba {
                    pane(host, inaba)
                } else {
                    ProgressView()
                }
            }
            .navigationBarTitleDisplayMode(.inline)
        }
        .task(id: "\(link.host) \(session.inaba?.token ?? "")") {
            guard let inaba = session.inaba, let r = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value() else { return }
            host = r.hosts.first { $0.id == link.host }
        }
    }

    @ViewBuilder private func pane(_ host: Inaba_V1_Host, _ inaba: Inaba) -> some View {
        switch link.kind {
        case .browser:
            BrowserPane(browser: inaba.host(host.id).browser, threadID: link.thread, driving: false, report: { _ in }, tab: link.page.isEmpty ? nil : link.page)
        case .files: FilesView(host: host, folder: .thread(link.thread), readOnly: true)
        case .changes: ChangesView(host: host, threadID: link.thread, readOnly: true)
        case .git: GitView(host: host, threadID: link.thread, readOnly: true)
        }
    }
}
