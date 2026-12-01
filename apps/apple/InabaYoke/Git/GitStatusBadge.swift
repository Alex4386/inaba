import InabaAPI
import SwiftUI

/// The thread header's way to its changes: a branch glyph, and on a wide screen the branch and its
/// uncommitted +N −M; on a phone, a dot when there are changes. Nothing when the folder is not a git repository.
/// It pushes ChangesView, so it belongs in a NavigationStack, unless open is given to show the changes elsewhere
/// (the open thread's inspector).
struct GitStatusBadge: View {
    @Environment(Session.self) private var session
    @Environment(\.horizontalSizeClass) private var sizeClass
    let host: Inaba_V1_Host
    let threadID: String
    /// Bumped when a turn starts or ends, as that is when the status changes.
    var reload = 0
    var turns: [Inaba_V1_TurnChanges] = []
    /// Watching a thread someone else drives: the changes are the driver's to open.
    var readOnly = false
    var open: (() -> Void)?
    @State private var status: Inaba_V1_GitStatus?

    var body: some View {
        Group {
            if let status, status.repository {
                Group {
                    if let open {
                        Button(action: open) { label(status) }
                    } else {
                        NavigationLink {
                            ChangesView(host: host, threadID: threadID, turns: turns, readOnly: readOnly, reload: reload)
                        } label: {
                            label(status)
                        }
                    }
                }
                .disabled(readOnly)
                .accessibilityLabel(Text("Changes"))
                .accessibilityValue(status.files.isEmpty
                    ? Text("\(status.branch), no uncommitted changes")
                    : Text("\(status.branch), \(Int(status.additions)) added, \(Int(status.deletions)) removed"))
            }
        }
        .task(id: "\(host.id) \(threadID) \(reload)") { await load() }
    }

    private func label(_ status: Inaba_V1_GitStatus) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "arrow.triangle.branch")
                .overlay(alignment: .topTrailing) {
                    if sizeClass == .compact, !status.files.isEmpty {
                        Circle().fill(.tint).frame(width: 6, height: 6).offset(x: 3, y: -2)
                    }
                }
            if sizeClass == .regular {
                Text(verbatim: status.branch).lineLimit(1).frame(maxWidth: 140)
                if !status.files.isEmpty {
                    GitLineCounts(additions: Int(status.additions), deletions: Int(status.deletions))
                }
            }
        }
    }

    private func load() async {
        var req = Inaba_V1_GetGitStatusRequest()
        req.threadID = threadID
        if let s = try? await session.inaba?.host(host.id).git.getStatus(request: req).value() { status = s }
    }
}
