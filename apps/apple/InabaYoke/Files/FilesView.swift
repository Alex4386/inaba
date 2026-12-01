import InabaAPI
import SwiftUI

/// A thread's folder: browse, search, view and edit files. Owned by the Git/Files work.
/// Folders push folders, files push their viewer; the search finds names and lines. It pushes, so it belongs in a NavigationStack.
struct FilesView: View {
    @Environment(\.horizontalSizeClass) private var sizeClass
    let host: Inaba_V1_Host
    let threadID: String
    /// Watching a thread someone else drives: files are read, not changed.
    var readOnly = false
    @State private var recents = FileRecents()
    @State private var search = FileSearch()
    @FocusState private var searchFocused: Bool

    var body: some View {
        FolderView(host: host, threadID: threadID, path: "", readOnly: readOnly)
            .overlay {
                if !search.query.trimmingCharacters(in: .whitespaces).isEmpty {
                    FileSearchResults(host: host, threadID: threadID, readOnly: readOnly, search: search)
                }
            }
            .searchable(text: $search.query, prompt: Text("Search in files"))
            .searchFocused($searchFocused)
            .searchScopes($search.scope) {
                Text("All").tag(FileSearch.Scope.all)
                Text("Names").tag(FileSearch.Scope.names)
                Text("Contents").tag(FileSearch.Scope.contents)
            }
            .toolbar {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    if search.scope != .names {
                        Menu("Search Options", systemImage: search.filtered ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle") {
                            Toggle("Match Case", isOn: $search.caseSensitive)
                            Toggle("Match Whole Word", isOn: $search.wholeWord)
                            Toggle("Use Regular Expression", isOn: $search.regex)
                        }
                    }
                    if sizeClass == .regular {
                        Button("Search in Files", systemImage: "magnifyingglass") { searchFocused = true }
                            .keyboardShortcut("f", modifiers: [.command, .shift])
                    }
                }
            }
            .environment(recents)
    }
}

/// The files opened lately in this thread's folder, the latest first, for the folder's top.
@MainActor @Observable
final class FileRecents {
    private(set) var paths: [String] = []

    func opened(_ path: String) {
        paths.removeAll { $0 == path }
        paths.insert(path, at: 0)
        if paths.count > 8 { paths.removeLast() }
    }
}

/// One folder of the thread's folder: its folders, then its files. The top one also lists the files opened lately.
struct FolderView: View {
    @Environment(Session.self) private var session
    @Environment(FileRecents.self) private var recents: FileRecents?
    let host: Inaba_V1_Host
    let threadID: String
    let path: String
    var readOnly = false
    @State private var entries: [Inaba_V1_ListFolderResponse.Entry]?
    @State private var error = ""

    var body: some View {
        List {
            if path.isEmpty, let recents, !recents.paths.isEmpty {
                Section("Recent") {
                    ForEach(recents.paths, id: \.self) { p in
                        NavigationLink { FileView(host: host, threadID: threadID, path: p, readOnly: readOnly).environment(recents) } label: {
                            Label { Text(verbatim: p).lineLimit(1).truncationMode(.head) } icon: { Image(systemName: "clock") }
                        }
                        .contextMenu { CopyPathButton(path: p) }
                    }
                }
            }
            Section {
                ForEach(entries ?? [], id: \.name) { e in row(e) }
            }
        }
        .overlay {
            if let entries, entries.isEmpty {
                ContentUnavailableView("Empty Folder", systemImage: "folder")
            } else if entries == nil, !error.isEmpty {
                ContentUnavailableView {
                    Label("Can't Open the Folder", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(verbatim: error)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else if entries == nil {
                ProgressView()
            }
        }
        .safeAreaInset(edge: .bottom) {
            if entries != nil, !error.isEmpty { ProblemBanner(text: error) }
        }
        .navigationTitle(path.isEmpty ? String(localized: "Files") : (path as NSString).lastPathComponent)
        .refreshable { await load() }
        // Read again each time it shows, so coming back to it does not leave it stale.
        .task { await load() }
    }

    @ViewBuilder
    private func row(_ e: Inaba_V1_ListFolderResponse.Entry) -> some View {
        let full = path.isEmpty ? e.name : "\(path)/\(e.name)"
        NavigationLink {
            Group {
                if e.folder {
                    FolderView(host: host, threadID: threadID, path: full, readOnly: readOnly)
                } else {
                    FileView(host: host, threadID: threadID, path: full, readOnly: readOnly)
                }
            }
            .environment(recents)
        } label: {
            Label {
                HStack {
                    Text(verbatim: e.name).lineLimit(1)
                    Spacer()
                    if !e.folder {
                        Text(Int64(e.size), format: .byteCount(style: .file)).font(.caption).foregroundStyle(.secondary)
                    }
                }
            } icon: {
                Image(systemName: e.folder ? "folder.fill" : "doc").foregroundStyle(e.folder ? Color.accentColor : .secondary)
            }
        }
        .contextMenu { CopyPathButton(path: full) }
    }

    private func load() async {
        guard let files = session.inaba?.host(host.id).files else { return }
        var req = Inaba_V1_ListFolderRequest()
        (req.threadID, req.path) = (threadID, path)
        switch await files.listFolder(request: req).result {
        case .success(let r):
            entries = r.entries
            error = ""
        case .failure(let e):
            if !Task.isCancelled { error = Problem.describe(e) }
        }
    }
}

struct CopyPathButton: View {
    let path: String

    var body: some View {
        Button("Copy Path", systemImage: "doc.on.doc") { UIPasteboard.general.string = path }
    }
}
