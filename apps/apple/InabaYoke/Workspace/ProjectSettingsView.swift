import InabaAPI
import PhotosUI
import SwiftUI
import UIKit

/// One project's own settings, as the web UI's: its name and picture, pinning and archiving it, its folder, what its new
/// threads start with, and its browser; and removing it. Each change is saved as it is made, for everyone on the host.
struct ProjectSettingsView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    /// As changed here, ahead of the host's answer, so a control does not snap back meanwhile.
    @State var project: Inaba_V1_Project
    @State private var name = ""
    @State private var photo: PhotosPickerItem?
    @State private var problem: String?
    @State private var removing = false

    private var service: InabaHost? { session.inaba?.host(host.id) }
    private var defaults: Inaba_V1_NewThreadDefaults { project.newThread }
    private var provider: Inaba_V1_Provider? { workspace.providers?.first { $0.id == defaults.provider } }
    private var newName: String { name.trimmingCharacters(in: .whitespaces) }

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name)
                    .submitLabel(.done)
                    .onSubmit(rename)
                if !newName.isEmpty, newName != project.name {
                    Button("Save Name", action: rename)
                }
            } header: {
                Text("Name")
            } footer: {
                Text("What the threads list calls it, for everyone.")
            }
            Section {
                LabeledContent("Icon") { ProjectIcon(project: project) }
                PhotosPicker(selection: $photo, matching: .images) {
                    Label(project.icon.isEmpty ? "Use a Picture" : "Change Picture", systemImage: "photo")
                }
                if !project.icon.isEmpty {
                    Button("Remove Picture", role: .destructive) { change({ $0.icon = "" }) { $0.icon = "" } }
                }
            } footer: {
                Text("Without a picture, its initial on a color of its own.")
            }
            Section {
                Toggle("Pin to Top", isOn: Binding(get: { project.pinned }, set: { on in change({ $0.pinned = on }) { $0.pinned = on } }))
                Toggle("Archived", isOn: Binding(get: { project.archived }, set: { on in change({ $0.archived = on }) { $0.archived = on } }))
            } footer: {
                Text("Pinned projects come first in the threads list, for everyone. Archived ones are left out of it; All Projects still lists them.")
            }
            Section {
                LabeledContent("Folder") {
                    Text(verbatim: project.cwd).font(.callout.monospaced()).textSelection(.enabled).environment(\.layoutDirection, .leftToRight)
                }
                Button("Copy Path", systemImage: "doc.on.doc") { UIPasteboard.general.string = project.cwd }
            }
            Section {
                Picker("Agent", selection: Binding(get: { defaults.provider }, set: { id in setDefaults { ($0.provider, $0.options) = (id, [:]) } })) {
                    Text("Pick Each Time").tag("")
                    ForEach(workspace.providers ?? [], id: \.id) { p in Text(verbatim: p.shownName).tag(p.id) }
                }
                if let provider {
                    SessionOptionRows(options: provider.options, chosen: Binding(get: { defaults.options }, set: { o in setDefaults { $0.options = o } }))
                }
                Picker("Start In", selection: Binding(get: { defaults.worktree }, set: { on in setDefaults { $0.worktree = on } })) {
                    Text("The Project's Folder").tag(false)
                    Text("New Worktree").tag(true)
                }
            } header: {
                Text("New Threads")
            } footer: {
                Text("What a new thread here starts with; each can still be changed when starting it.")
            }
            if host.may(.hostSettings) {
                ProjectBrowserSection(host: host, projectID: project.id)
            }
            Section {
                Button("Remove Project…", systemImage: "trash", role: .destructive) { removing = true }
                    // On the button, so from iOS 26 it comes from what asked for it.
                    .confirmationDialog(Text("Remove \(project.name)?"), isPresented: $removing, titleVisibility: .visible) {
                        Button("Remove Project", role: .destructive) {
                            let p = project
                            dismiss()
                            Task { await workspace.remove(p) }
                        }
                        Button("Keep It", role: .cancel) {}
                    } message: {
                        Text("The folder and its files are not touched. Threads running in it keep running and move to Other Threads.")
                    }
            }
        }
        .navigationTitle(Text(verbatim: project.name))
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { name = project.name }
        .onChange(of: photo) { _, item in Task { await usePhoto(item) } }
        .task { if workspace.providers == nil { await workspace.refreshAccount() } }
        .problemAlert($problem)
    }

    private func rename() {
        let n = newName
        guard !n.isEmpty, n != project.name else { return }
        change({ $0.name = n }) { $0.name = n }
    }

    private func setDefaults(_ edit: (inout Inaba_V1_NewThreadDefaults) -> Void) {
        var d = defaults
        edit(&d)
        change({ $0.newThread = d }) { $0.newThread = d }
    }

    private func usePhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        photo = nil
        do {
            guard let data = try await item.loadTransferable(type: Data.self), let url = Picture.dataURL(data) else { return }
            guard url.utf8.count <= 256 << 10 else { problem = String(localized: "That picture is too large even when shrunk."); return }
            change({ $0.icon = url }) { $0.icon = url }
        } catch {
            problem = Problem.describe(error)
        }
    }

    /// Shows a change at once and saves it; a failure is said, and the project goes back to what the host has.
    private func change(_ local: (inout Inaba_V1_Project) -> Void, _ request: @escaping (inout Inaba_V1_UpdateProjectRequest) -> Void) {
        local(&project)
        let id = project.id
        Task {
            guard let service else { return }
            var req = Inaba_V1_UpdateProjectRequest()
            req.projectID = id
            request(&req)
            do {
                _ = try await service.projects.updateProject(request: req).value()
                await workspace.refresh()
            } catch {
                problem = Problem.describe(error)
                await workspace.refresh()
                if let p = workspace.project(id) { (project, name) = (p, p.name) }
            }
        }
    }
}

/// Whose browser profile a project's threads use and their Chrome switches, kept in the host's browser settings; shown
/// only where the host has the browser module.
private struct ProjectBrowserSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let projectID: String
    @State private var model = ModuleSettings<Inaba_V1_BrowserSettings>()
    @State private var mode = ProjectBrowserMode.host
    @State private var name = ""
    @State private var flags = ""
    @State private var resetting: Inaba_V1_DeleteBrowserProfileRequest?

    var body: some View {
        Group {
            if let s = model.value {
                Section {
                    // Keyed apart from the person's Profile: a browser profile is プロファイル/配置文件, a person's プロフィール/个人资料.
                    Picker(String(localized: "projectBrowser.profile", defaultValue: "Profile"), selection: Binding(get: { mode }, set: { m in
                        mode = m
                        // A named profile waits for its name; the others apply at once.
                        if m != .named { Task { await store() } }
                    })) {
                        Text("As the Host's Settings").tag(ProjectBrowserMode.host)
                        Text("This Project's Own").tag(ProjectBrowserMode.own)
                        Text("A Named Profile").tag(ProjectBrowserMode.named)
                        Text("Each Thread Its Own").tag(ProjectBrowserMode.thread)
                    }
                    if mode == .named {
                        TextField("Profile Name", text: $name, prompt: Text(verbatim: "main"))
                            .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                        if !s.profiles.isEmpty {
                            Menu("Choose a Profile") {
                                ForEach(s.profiles, id: \.self) { p in Button(p) { name = p } }
                            }
                        }
                    }
                    TextField("Chrome Switches", text: $flags, prompt: Text(verbatim: "--proxy-server=http://127.0.0.1:8080"), axis: .vertical)
                        .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .lineLimit(2...6)
                    Button("Save") { Task { await store() } }
                        .disabled(mode == .named && name.trimmingCharacters(in: .whitespaces).isEmpty)
                    if let target = browserResetTarget(s, project: projectID) {
                        Button("Reset Profile", role: .destructive) { resetting = target }
                    }
                } header: {
                    Text("Browser")
                } footer: {
                    Text("Whose logins this project's threads use; a named profile is shared with every project that names it. Switches go one per line, used instead of the host's of the same name.")
                }
                .disabled(model.saving)
            }
        }
        .task { await load() }
        .confirmationDialog(Text("Reset \(resetting.map { $0.profile.isEmpty ? String(localized: "this project's profile") : $0.profile } ?? "")?"),
                            isPresented: Binding(get: { resetting != nil }, set: { if !$0 { resetting = nil } }), titleVisibility: .visible, presenting: resetting) { target in
            Button("Reset", role: .destructive) { Task { await reset(target) } }
        } message: { _ in
            Text("Its browser stops, and its cookies, logins and storage are deleted. The next browser to use it starts empty.")
        }
        .problemAlert($model.problem)
    }

    private func take() {
        let own = model.value?.projects[projectID]
        mode = ProjectBrowserMode(own)
        name = own?.profile ?? ""
        flags = HostAdmin.showFlags(own?.flags ?? [])
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let b = inaba.host(host.id).browser
        await model.load { await b.getBrowserSettings(request: Inaba_V1_GetBrowserSettingsRequest()) }
        take()
    }

    private func store() async {
        guard let inaba = session.inaba, var next = model.value else { return }
        let b = inaba.host(host.id).browser
        next.projects[projectID] = mode.profile(name: name, flags: HostAdmin.nonEmptyLines(flags))
        await model.save { [next] in await b.saveBrowserSettings(request: next) }
        take()
    }

    private func reset(_ target: Inaba_V1_DeleteBrowserProfileRequest) async {
        guard let inaba = session.inaba else { return }
        let b = inaba.host(host.id).browser
        await model.save { await b.deleteBrowserProfile(request: target) }
    }
}
