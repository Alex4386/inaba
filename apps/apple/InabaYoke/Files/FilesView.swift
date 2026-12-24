import InabaAPI
import SwiftUI

/// Whose folder is shown: a thread's, or a project's own where there is no thread yet.
enum FolderOf: Hashable {
    case thread(String)
    case project(String)

    /// Names it in a request.
    func name(_ req: inout some FolderRequest) {
        switch self {
        case .thread(let id): req.threadID = id
        case .project(let id): req.projectID = id
        }
    }

    /// Where it is under the host's REST API.
    var address: String {
        switch self {
        case .thread(let id): "/v1/threads/\(id)"
        case .project(let id): "/v1/projects/\(id)"
        }
    }
}

/// A files request, which names a folder by thread or by project.
protocol FolderRequest {
    var threadID: String { get set }
    var projectID: String { get set }
}
extension Inaba_V1_SearchFilesRequest: FolderRequest {}
extension Inaba_V1_GrepFilesRequest: FolderRequest {}
extension Inaba_V1_ListFolderRequest: FolderRequest {}
extension Inaba_V1_ReadFileRequest: FolderRequest {}
extension Inaba_V1_WriteFileRequest: FolderRequest {}
extension Inaba_V1_CreateFileRequest: FolderRequest {}
extension Inaba_V1_DeleteFileRequest: FolderRequest {}
extension Inaba_V1_RenameFileRequest: FolderRequest {}

/// A thread's folder, or a project's: browse, search, view and edit files. Owned by the Git/Files work.
/// Folders push folders, files push their viewer; the search finds names and lines. It pushes, so it belongs in a NavigationStack.
struct FilesView: View {
    @Environment(\.horizontalSizeClass) private var sizeClass
    let host: Inaba_V1_Host
    let folder: FolderOf
    /// Watching a thread someone else drives: files are read, not changed.
    var readOnly = false
    /// A file to open over the folder, as a link in the conversation named it.
    var opening: FileLink?
    @State private var opened: FileLink?
    @State private var recents = FileRecents()
    @State private var search = FileSearch()
    @FocusState private var searchFocused: Bool

    var body: some View {
        FolderView(host: host, folder: folder, path: "", readOnly: readOnly)
            .overlay {
                if !search.query.trimmingCharacters(in: .whitespaces).isEmpty {
                    FileSearchResults(host: host, folder: folder, readOnly: readOnly, search: search)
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
                        Menu("Search Options", systemImage: barSymbol("line.3.horizontal.decrease", filled: search.filtered)) {
                            Toggle("Match Case", isOn: $search.caseSensitive)
                            Toggle("Match Whole Word", isOn: $search.wholeWord)
                            Toggle("Use Regular Expression", isOn: $search.regex)
                        }
                        // From iOS 26 the symbol stays bare, so an option on shows in the tint, as Mail's filter.
                        .tint(search.filtered ? .accentColor : nil)
                    }
                    if sizeClass == .regular {
                        if #available(iOS 26, macCatalyst 26, *) {} else {
                            Button("Search in Files", systemImage: "magnifyingglass") { searchFocused = true }
                                .keyboardShortcut("f", modifiers: [.command, .shift])
                        }
                    }
                }
            }
            // From iOS 26 the search's own control is in the bar, so ⌘⇧F is kept without a second magnifying glass.
            .background {
                if #available(iOS 26, macCatalyst 26, *) {
                    Button("Search in Files") { searchFocused = true }
                        .keyboardShortcut("f", modifiers: [.command, .shift])
                        .opacity(0)
                        .accessibilityHidden(true)
                }
            }
            .navigationDestination(item: $opened) { f in
                if f.folder {
                    FolderView(host: host, folder: folder, path: f.path, readOnly: readOnly).environment(recents)
                } else {
                    FileView(host: host, folder: folder, path: f.path, line: f.line, readOnly: readOnly).environment(recents)
                }
            }
            .onChange(of: opening, initial: true) { opened = opening }
            .environment(recents)
    }
}

/// A file a link names, relative to the thread's folder or in full outside it, and its line; or a folder in the
/// thread's folder. Each link followed is one of its own, so following the same link again opens it again.
struct FileLink: Hashable {
    var path: String
    var line: Int?
    var folder = false
    private let asked = UUID()

    init(path: String, line: Int?, folder: Bool = false) { (self.path, self.line, self.folder) = (path, line, folder) }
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

    /// Leaves out a path deleted or renamed, and what was under it.
    func forget(_ path: String) {
        paths.removeAll { $0 == path || $0.hasPrefix(path + "/") }
    }
}

/// One folder of the thread's folder: its folders, then its files. The top one also lists the files opened lately.
struct FolderView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(Session.self) private var session
    @Environment(FileRecents.self) private var recents: FileRecents?
    let host: Inaba_V1_Host
    let folder: FolderOf
    let path: String
    var readOnly = false
    @State private var entries: [Inaba_V1_ListFolderResponse.Entry]?
    @State private var error = ""
    /// A new file or folder being named, and the folder it goes in.
    @State private var creating: NewEntry?
    @State private var newName = ""
    /// A file just made, opened as VS Code does.
    @State private var made: String?
    /// The file or folder being renamed; its new name is typed in newName.
    @State private var renaming: String?
    @State private var deleting: DeletedEntry?

    var body: some View {
        List {
            if path.isEmpty, let recents, !recents.paths.isEmpty {
                Section("Recent") {
                    ForEach(recents.paths, id: \.self) { p in
                        NavigationLink { FileView(host: host, folder: folder, path: p, readOnly: readOnly).environment(recents) } label: {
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
        .edgeBar(.bottom) {
            if entries != nil, !error.isEmpty { ProblemBanner(text: error) }
        }
        .navigationTitle(path.isEmpty ? String(localized: "Files") : (path as NSString).lastPathComponent)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu("More", systemImage: moreSymbol) { moreMenu }
            }
        }
        .alert(creating?.folder == true ? LocalizedStringKey("New Folder") : LocalizedStringKey("New File"), isPresented: Binding(get: { creating != nil }, set: { if !$0 { creating = nil } }), presenting: creating) { c in
            TextField("Name", text: $newName)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button("Create") { Task { await create(c) } }
            Button("Cancel", role: .cancel) {}
        }
        .alert("Rename", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } }), presenting: renaming) { p in
            TextField("Name", text: $newName)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button("Rename") { Task { await rename(p) } }
            Button("Cancel", role: .cancel) {}
        }
        .deleteConfirmation($deleting, host: host, folder: folder) { deleted, problem in
            if let problem { error = problem } else if deleted.path == path { dismiss() } else { Task { await load() } }
        }
        .navigationDestination(item: $made) { p in
            FileView(host: host, folder: folder, path: p, readOnly: readOnly).environment(recents)
        }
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
                    FolderView(host: host, folder: folder, path: full, readOnly: readOnly)
                } else {
                    FileView(host: host, folder: folder, path: full, readOnly: readOnly)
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
        .contextMenu {
            actions(in: e.folder ? full : path, copying: full)
            if !readOnly {
                Divider()
                Button("Rename…", systemImage: "pencil") { (renaming, newName) = (full, e.name) }
                Button("Delete…", systemImage: "trash", role: .destructive) { deleting = DeletedEntry(path: full, folder: e.folder) }
            }
        }
    }

    /// The toolbar's: the folder's actions, and deleting the folder on screen, as an open file's More menu deletes the
    /// file; the top of the thread's folder is not one to delete.
    @ViewBuilder
    private var moreMenu: some View {
        actions(in: path, copying: path.isEmpty ? nil : path)
        if !readOnly, !path.isEmpty {
            Divider()
            Button("Delete…", systemImage: "trash", role: .destructive) { deleting = DeletedEntry(path: path, folder: true) }
        }
    }

    /// A row's menu and the toolbar's, as VS Code's file tree has: making a file or folder in a folder, reading this one again, copying a path.
    @ViewBuilder
    private func actions(in folder: String, copying copied: String?) -> some View {
        if !readOnly {
            Button("New File…", systemImage: "doc.badge.plus") { (creating, newName) = (NewEntry(parent: folder, folder: false), "") }
            Button("New Folder…", systemImage: "folder.badge.plus") { (creating, newName) = (NewEntry(parent: folder, folder: true), "") }
        }
        Button("Refresh", systemImage: "arrow.clockwise") { Task { await load() } }
        if let copied { CopyPathButton(path: copied) }
    }

    /// Makes the file or folder named; one already there, or any failure, shows below the list.
    private func create(_ c: NewEntry) async {
        let name = newName.trimmingCharacters(in: .whitespaces)
        guard !name.isEmpty, let files = session.inaba?.host(host.id).files else { return }
        var req = Inaba_V1_CreateFileRequest()
        folder.name(&req)
        (req.path, req.folder) = (c.parent.isEmpty ? name : "\(c.parent)/\(name)", c.folder)
        switch await files.createFile(request: req).result {
        case .success:
            await load()
            if !c.folder { made = req.path }
        case .failure(let e):
            error = Problem.describe(e)
        }
    }

    /// Renames a file or folder of this folder, never over another; a name already there, or any failure, shows below the list.
    private func rename(_ from: String) async {
        let name = newName.trimmingCharacters(in: .whitespaces)
        guard !name.isEmpty, name != (from as NSString).lastPathComponent, let files = session.inaba?.host(host.id).files else { return }
        var req = Inaba_V1_RenameFileRequest()
        folder.name(&req)
        (req.path, req.newPath) = (from, path.isEmpty ? name : "\(path)/\(name)")
        switch await files.renameFile(request: req).result {
        case .success:
            recents?.forget(from)
            await load()
        case .failure(let e):
            error = Problem.describe(e)
        }
    }

    private func load() async {
        guard let files = session.inaba?.host(host.id).files else { return }
        var req = Inaba_V1_ListFolderRequest()
        folder.name(&req)
        req.path = path
        switch await files.listFolder(request: req).result {
        case .success(let r):
            entries = r.entries
            error = ""
        case .failure(let e):
            if !Task.isCancelled { error = Problem.describe(e) }
        }
    }
}

struct NewEntry {
    let parent: String
    let folder: Bool
}

/// A file or folder of the thread's folder waiting for a yes to be deleted.
struct DeletedEntry {
    let path: String
    let folder: Bool
}

extension View {
    /// Asks before deleting a file or folder for good, naming it, then deletes it; done gets why it could not be, or nil once it is gone.
    func deleteConfirmation(_ entry: Binding<DeletedEntry?>, host: Inaba_V1_Host, folder: FolderOf, done: @escaping (DeletedEntry, String?) -> Void) -> some View {
        modifier(DeleteConfirmation(entry: entry, host: host, folder: folder, done: done))
    }
}

private struct DeleteConfirmation: ViewModifier {
    @Environment(Session.self) private var session
    @Environment(FileRecents.self) private var recents: FileRecents?
    @Binding var entry: DeletedEntry?
    let host: Inaba_V1_Host
    let folder: FolderOf
    let done: (DeletedEntry, String?) -> Void
    private var name: String { ((entry?.path ?? "") as NSString).lastPathComponent }

    func body(content: Content) -> some View {
        content.confirmationDialog(Text("Delete \(name)?"), isPresented: Binding(get: { entry != nil }, set: { if !$0 { entry = nil } }), titleVisibility: .visible, presenting: entry) { e in
            Button("Delete", role: .destructive) { Task { await delete(e) } }
            Button("Cancel", role: .cancel) {}
        } message: { e in
            e.folder
                ? Text("The folder and everything in it are deleted for good, not moved to the trash. This can't be undone.")
                : Text("The file is deleted for good, not moved to the trash. This can't be undone.")
        }
    }

    private func delete(_ e: DeletedEntry) async {
        guard let files = session.inaba?.host(host.id).files else { return }
        var req = Inaba_V1_DeleteFileRequest()
        folder.name(&req)
        req.path = e.path
        switch await files.deleteFile(request: req).result {
        case .success:
            recents?.forget(e.path)
            done(e, nil)
        case .failure(let err):
            done(e, Problem.describe(err))
        }
    }
}

struct CopyPathButton: View {
    let path: String

    var body: some View {
        Button("Copy Path", systemImage: "doc.on.doc") { UIPasteboard.general.string = path }
    }
}
