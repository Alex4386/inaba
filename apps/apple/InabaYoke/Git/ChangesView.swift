import InabaAPI
import SwiftUI

// Entry points of the Git area; the thread screen links here. Owned by the Git/Files work.

/// The changes of a thread's folder: uncommitted, or one turn's (from and to, a TurnChanges event's before and after).
struct ChangesView: View {
    let host: Inaba_V1_Host
    let threadID: String
    var from = ""
    var to = ""

    var body: some View {
        ContentUnavailableView("Changes", systemImage: "plusminus")
    }
}

/// Branches, fetch, pull, push, commit and pull requests for a thread's folder.
struct GitView: View {
    let host: Inaba_V1_Host
    let threadID: String

    var body: some View {
        ContentUnavailableView("Git", systemImage: "arrow.triangle.branch")
    }
}
