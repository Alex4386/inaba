import InabaAPI
import SwiftUI

/// Starting a thread on a host: its project, agent, model and options, worktree, and first message.
/// Owned by the Workspace work; the threads list presents it, and onCreated opens the new thread.
struct NewThreadView: View {
    let host: Inaba_V1_Host
    var projectID: String?
    var onCreated: (Inaba_V1_Thread) -> Void = { _ in }

    var body: some View {
        ContentUnavailableView("New Thread", systemImage: "square.and.pencil")
    }
}
