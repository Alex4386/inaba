import InabaAPI
import SwiftUI

/// A thread's folder: browse, search, view and edit files. Owned by the Git/Files work.
struct FilesView: View {
    let host: Inaba_V1_Host
    let threadID: String

    var body: some View {
        ContentUnavailableView("Files", systemImage: "folder")
    }
}
