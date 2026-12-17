import InabaAPI
import InabaUI
import SwiftUI

/// Adding a project: a folder already on the host, browsed from its home or typed, or a repository cloned to the host.
struct AddProjectView: View {
    let host: Inaba_V1_Host
    let onAdded: (Inaba_V1_Project) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var path: [AddProjectRoute] = []
    /// The folder Browse… picked for the clone, kept here as its pages come and go; empty is the host's clone folder.
    @State private var cloneParent = ""

    var body: some View {
        NavigationStack(path: $path) {
            List {
                Button { path.append(.folder("")) } label: { Label("Local Directory", systemImage: "folder") }
                Button { path.append(.clone) } label: { Label("Clone Repository", systemImage: "square.and.arrow.down") }
            }
            .foregroundStyle(.primary)
            .navigationTitle("Add Project")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { CancelButton { dismiss() } }
            }
            .navigationDestination(for: AddProjectRoute.self) { route in
                switch route {
                case .folder(let p):
                    ProjectFolderPicker(host: host, path: p, go: { path.append(.folder($0)) }, up: up, onAdded: onAdded)
                case .clone:
                    CloneProjectForm(host: host, parent: cloneParent, browse: { path.append(.pick("")) }, onAdded: onAdded)
                case .pick(let p):
                    ProjectFolderPicker(host: host, path: p, go: { path.append(.pick($0)) }, up: up, onAdded: onAdded, choose: { folder in
                        cloneParent = folder
                        // Back to the form, past the folders browsed on the way.
                        if let i = path.firstIndex(of: .clone) { path.removeSubrange((i + 1)...) }
                    })
                }
            }
        }
    }

    /// The enclosing folder: back to it when it was the one before, else in place of this one, so going up never deepens the stack.
    private func up(_ parent: String) {
        guard let last = path.last else { return }
        let to: AddProjectRoute = if case .pick = last { .pick(parent) } else { .folder(parent) }
        if path.dropLast().last == to {
            path.removeLast()
        } else {
            path[path.count - 1] = to
        }
    }
}

/// A page of Add Project: a folder of the host's, the clone's form, or a folder browsed for the clone.
enum AddProjectRoute: Hashable {
    case folder(String)
    case clone
    case pick(String)
}

/// Clone Repository: the repository's git URL and the path it is cloned to on the host, which follows the URL into the
/// host's clone folder, or the folder Browse… picked, until it is edited. The host clones it and adds it as a project.
struct CloneProjectForm: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    /// The folder Browse… picked; empty is the host's clone folder.
    let parent: String
    let browse: () -> Void
    let onAdded: (Inaba_V1_Project) -> Void
    @State private var url = ""
    @State private var target = ""
    @State private var edited = false
    @State private var cloning = false
    @State private var problem: String?

    var body: some View {
        Form {
            Section("Git URL") {
                TextField("Git URL", text: $url, prompt: Text("https://… or git@…"))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                    .textContentType(.URL)
            }
            Section("Path") {
                TextField("Path", text: Binding(get: { target }, set: { (target, edited) = ($0, true) }))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .font(.body.monospaced())
                Button("Browse…", systemImage: "folder", action: browse)
            }
        }
        .bottomBar {
            Button {
                Task { await clone() }
            } label: {
                if cloning { ProgressView().frame(maxWidth: .infinity) } else { Text("Clone").frame(maxWidth: .infinity) }
            }
            .prominentGlassButton()
            .controlSize(.large)
            .disabled(cloning || url.trimmingCharacters(in: .whitespaces).isEmpty || target.trimmingCharacters(in: .whitespaces).isEmpty)
            .padding()
        }
        .navigationTitle("Clone Repository")
        .navigationBarTitleDisplayMode(.inline)
        // The repository's name is the host's to read from the URL; a folder picked takes the path back from an edit.
        .onChange(of: parent) { edited = false }
        .task(id: [url, parent, edited ? "edited" : ""]) {
            guard !edited, let service else { return }
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled,
                  let got = try? await service.projects.getCloneTarget(request: .with { ($0.url, $0.folder) = (url, parent) }).value(),
                  !Task.isCancelled, !edited
            else { return }
            target = got.path
        }
        .interactiveDismissDisabled(cloning)
        .alert("Can't Clone This Repository", isPresented: Binding(get: { problem != nil }, set: { if !$0 { problem = nil } }), presenting: problem) { _ in
            Button("OK") {}
        } message: { Text(verbatim: $0) }
    }

    private var service: InabaHost? { session.inaba?.host(host.id) }

    private func clone() async {
        guard let service else { return }
        cloning = true
        defer { cloning = false }
        do {
            onAdded(try await service.projects.cloneProject(request: .with { ($0.url, $0.path) = (url.trimmingCharacters(in: .whitespaces), target) }).value())
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// One folder on the host: the folders in it, and using it as a project.
struct ProjectFolderPicker: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    /// Absolute, or ~ for the home folder; empty is the home folder.
    let path: String
    let go: (String) -> Void
    let up: (String) -> Void
    let onAdded: (Inaba_V1_Project) -> Void
    /// Set when the folder is picked for a clone: its button chooses the folder rather than adding it as a project.
    var choose: ((String) -> Void)?
    @State private var listing: Inaba_V1_ListDirectoryResponse?
    @State private var error = ""
    @State private var typed = ""
    @State private var adding = false
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                TextField("Go to Folder", text: $typed, prompt: Text(verbatim: "/path/to/folder"))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .font(.body.monospaced())
                    .submitLabel(.go)
                    .onSubmit {
                        let p = typed.trimmingCharacters(in: .whitespaces)
                        if !p.isEmpty { go(p) }
                    }
            } footer: {
                if let listing { Text(verbatim: listing.path).font(.caption.monospaced()).environment(\.layoutDirection, .leftToRight) }
            }
            if let listing {
                Section {
                    if !listing.parent.isEmpty {
                        Button { up(listing.parent) } label: { Label("Enclosing Folder", systemImage: "arrow.turn.left.up") }
                    }
                    ForEach(listing.entries, id: \.name) { e in
                        Button { go(join(listing.path, e.name)) } label: {
                            Label { Text(verbatim: e.name) } icon: { Image(systemName: e.git ? "arrow.triangle.branch" : "folder") }
                        }
                        .accessibilityValue(e.git ? Text("Git repository") : Text(verbatim: ""))
                    }
                }
            }
        }
        .foregroundStyle(.primary)
        .overlay {
            if listing == nil {
                if error.isEmpty {
                    ProgressView()
                } else {
                    ContentUnavailableView {
                        Label("Can't Open This Folder", systemImage: "folder.badge.questionmark")
                    } description: {
                        Text(verbatim: error)
                    } actions: {
                        Button("Try Again") { Task { await load() } }
                    }
                }
            }
        }
        .bottomBar {
            Button {
                if let choose, let listing { choose(listing.path) } else { Task { await add() } }
            } label: {
                if adding { ProgressView().frame(maxWidth: .infinity) } else { Text(choose == nil ? "Use This Folder" : "Choose This Folder").frame(maxWidth: .infinity) }
            }
            .prominentGlassButton()
            .controlSize(.large)
            .disabled(listing == nil || adding)
            .padding()
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .task(id: path) { await load() }
        .alert("Can't Add This Folder", isPresented: Binding(get: { problem != nil }, set: { if !$0 { problem = nil } }), presenting: problem) { _ in
            Button("OK") {}
        } message: { Text(verbatim: $0) }
    }

    private var title: String {
        guard let p = listing?.path else { return String(localized: "Add Project") }
        return p.split(whereSeparator: { $0 == "/" || $0 == "\\" }).last.map(String.init) ?? p
    }

    private var service: InabaHost? { session.inaba?.host(host.id) }

    private func load() async {
        guard let service else { return }
        var p = path
        // ~ is the home folder, which only the host knows: an empty path lists it.
        if p == "~" || p.hasPrefix("~/") {
            guard let home = try? await service.projects.listDirectory(request: .init()).value() else { return error = String(localized: "Can't open this folder.") }
            p = p == "~" ? home.path : join(home.path, String(p.dropFirst(2)))
        }
        do {
            listing = try await service.projects.listDirectory(request: .with { $0.path = p }).value()
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func add() async {
        guard let service, let listing else { return }
        adding = true
        defer { adding = false }
        do {
            onAdded(try await service.projects.createProject(request: .with { $0.cwd = listing.path }).value())
        } catch {
            problem = Problem.describe(error)
        }
    }

    /// A folder inside another, with the separator the host uses.
    private func join(_ base: String, _ name: String) -> String {
        let sep = base.contains("\\") && !base.contains("/") ? "\\" : "/"
        return base.hasSuffix(sep) ? base + name : base + sep + name
    }
}
