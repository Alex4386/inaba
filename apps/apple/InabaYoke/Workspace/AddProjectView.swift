import InabaAPI
import SwiftUI

/// Adding a project: browsing the host's folders, from its home, or going straight to a path typed.
struct AddProjectView: View {
    let host: Inaba_V1_Host
    let onAdded: (Inaba_V1_Project) -> Void
    @State private var path: [String] = []

    var body: some View {
        NavigationStack(path: $path) {
            ProjectFolderPicker(host: host, path: "", go: { path.append($0) }, up: up, onAdded: onAdded)
                .navigationDestination(for: String.self) { p in
                    ProjectFolderPicker(host: host, path: p, go: { path.append($0) }, up: up, onAdded: onAdded)
                }
        }
    }

    /// The enclosing folder: back to it when it was the one before, else in place of this one, so going up never deepens the stack.
    private func up(_ parent: String) {
        if path.dropLast().last == parent {
            path.removeLast()
        } else if path.isEmpty {
            path.append(parent)
        } else {
            path[path.count - 1] = parent
        }
    }
}

/// One folder on the host: the folders in it, and using it as a project.
struct ProjectFolderPicker: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    /// Absolute, or ~ for the home folder; empty is the home folder.
    let path: String
    let go: (String) -> Void
    let up: (String) -> Void
    let onAdded: (Inaba_V1_Project) -> Void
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
        .safeAreaInset(edge: .bottom) {
            Button {
                Task { await add() }
            } label: {
                if adding { ProgressView().frame(maxWidth: .infinity) } else { Text("Use This Folder").frame(maxWidth: .infinity) }
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(listing == nil || adding)
            .padding()
            .background(.bar)
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
        }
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
