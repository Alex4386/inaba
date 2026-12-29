import InabaAPI
import PhotosUI
import SwiftUI
import UniformTypeIdentifiers

/// Starting a thread on a host: its project, agent, model and options, worktree, and first message.
/// Owned by the Workspace work; the threads list presents it, and onCreated opens the new thread.
struct NewThreadView: View {
    let host: Inaba_V1_Host
    var projectID: String?
    var onCreated: (Inaba_V1_Thread) -> Void = { _ in }

    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var projects: [Inaba_V1_Project]?
    @State private var pickedProject = ""
    @State private var providers: [Inaba_V1_Provider]?
    @State private var providerID = ""
    @State private var recent: [String: String] = [:]
    /// Option values changed here, by option id, for the agent picked.
    @State private var chosen: [String: String] = [:]
    @State private var terminalMode = false
    @State private var text = ""
    @State private var attachments: [Inaba_V1_Attachment] = []
    /// Files still being read: a message sent now would go without them.
    @State private var reading = 0
    @State private var git: Inaba_V1_GitStatus?
    @State private var worktree = false
    @State private var branch = ""
    @State private var base = ""
    @State private var branches: [String] = []
    @State private var starting = false
    /// The share of each file going up ahead of the first message the host has, by its index in attachments.
    @State private var uploaded: [Int: Double] = [:]
    /// The thread a send made before its first message failed, so sending again uses it rather than making another.
    @State private var made: Inaba_V1_Thread?
    @State private var problem: String?
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingFiles = false
    @State private var importing = false
    @State private var info = false
    @State private var browsing = false
    /// The project whose files the host shows: not one with the files module off, nor one of before files by project.
    @State private var filesOf: String?
    @State private var discarding = false
    @FocusState private var focused: Bool

    private var project: Inaba_V1_Project? { projects?.first { $0.id == pickedProject } }
    private var provider: Inaba_V1_Provider? {
        guard let providers else { return nil }
        return providers.first { $0.id == providerID } ?? providers.first(where: \.structured) ?? providers.first
    }
    private var recentKey: String { "recentThreadChoice.\(host.id)" }
    private var chosenOptions: [String: String] {
        guard project?.newThread.provider == "", let provider, provider.id == recent["provider"],
              let model = recent["model"],
              let option = provider.options.first(where: { $0.category == "model" && $0.choices.contains { $0.value == model } }),
              chosen[option.id] == nil else { return chosen }
        var options = chosen
        options[option.id] = model
        return options
    }
    /// A chat rather than a terminal; offered as one until the agents are in, so typing need not wait.
    private var structured: Bool { (provider?.structured ?? true) && !(terminalMode && provider?.terminal == true) }
    private var branchInvalid: Bool {
        let b = branch.trimmingCharacters(in: .whitespaces)
        return !b.isEmpty && !validBranchName(b)
    }
    private var canStart: Bool {
        project != nil && provider != nil && !starting && reading == 0 && !(worktree && branchInvalid)
            && (!structured || !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !attachments.isEmpty)
    }
    private var service: InabaHost? { session.inaba?.host(host.id) }

    var body: some View {
        NavigationStack {
            Form {
                if projectID == nil, let projects {
                    Picker("Project", selection: $pickedProject) {
                        ForEach(projects.filter { !$0.archived }, id: \.id) { p in Text(verbatim: p.name).tag(p.id) }
                    }
                }
                message
                Section("Agent") {
                    if let providers, !providers.isEmpty {
                        AgentOptions(providers: providers, providerID: $providerID, chosen: Binding(get: { chosenOptions }, set: { chosen = $0 }), terminalMode: $terminalMode,
                                     provider: provider, inTerminal: !structured)
                    } else if providers != nil {
                        Text("This host has no agents. Add one in the host's settings.").foregroundStyle(.secondary)
                    } else {
                        ProgressView()
                    }
                }
                if git?.repository == true { worktreeSection }
            }
            .navigationTitle("New Thread")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
            .task { await load() }
            .task(id: pickedProject) { await readProject() }
            .task(id: worktree && git?.repository == true) { await readBranches() }
            .onChange(of: photos) { _, items in
                photos = []
                Task { await add(items) }
            }
            .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                if case .success(let urls) = result { Task { await add(urls) } }
            }
            .sheet(isPresented: $info) {
                if let project {
                    WhereCard(host: host, cwd: project.cwd, git: git)
                        .presentationDetents([.medium, .large])
                }
            }
            .sheet(isPresented: $browsing) {
                if let project {
                    NavigationStack {
                        FilesView(host: host, folder: .project(project.id))
                            .toolbar { ToolbarItem(placement: .close) { CloseButton { browsing = false } } }
                    }
                }
            }
            .sheet(isPresented: $importing) {
                if let provider, let project {
                    ImportSessionsView(host: host, provider: provider, project: project) { t in
                        importing = false
                        onCreated(t)
                    }
                }
            }
            .alert("Can't Start the Thread", isPresented: Binding(get: { problem != nil }, set: { if !$0 { problem = nil } }), presenting: problem) { _ in
                Button("OK") {}
            } message: { Text(verbatim: $0) }
        }
        .interactiveDismissDisabled(!text.isEmpty || !attachments.isEmpty)
    }

    private var message: some View {
        Section {
            if structured {
                TextField("Message", text: $text, prompt: Text("Ask for anything"), axis: .vertical)
                    .lineLimit(4...12)
                    .focused($focused)
                    .disabled(starting)
                if !attachments.isEmpty || reading > 0 {
                    NewThreadAttachments(attachments: $attachments, reading: reading, uploaded: uploaded, disabled: starting)
                }
                HStack(spacing: 16) {
                    PhotosPicker(selection: $photos, maxSelectionCount: ComposerInput.maxAttachments, matching: .images, preferredItemEncoding: .compatible) {
                        Label("Photos", systemImage: "photo.on.rectangle")
                    }
                    Button("Files", systemImage: "paperclip") { pickingFiles = true }
                    PasteButton(supportedContentTypes: [.image, .fileURL]) { items in Task { await paste(items) } }
                        .labelStyle(.iconOnly)
                    Spacer()
                }
                .labelStyle(.iconOnly)
                .buttonStyle(.borderless)
                .disabled(starting)
            } else {
                Text("The agent starts in its own terminal in the project folder, and keeps running when you close it.")
                    .foregroundStyle(.secondary)
            }
        } header: {
            if let project {
                VStack(alignment: .leading, spacing: 4) {
                    Text("What should we work on in \(project.name)?").font(.headline).foregroundStyle(.primary)
                    Text(verbatim: project.cwd).font(.caption.monospaced()).lineLimit(1).truncationMode(.head)
                        .environment(\.layoutDirection, .leftToRight)
                }
                .textCase(nil)
                .padding(.bottom, 4)
            }
        }
    }

    private var worktreeSection: some View {
        Section {
            Toggle("New Worktree", isOn: $worktree)
            if worktree {
                TextField("Branch", text: $branch, prompt: Text("Branch name (optional)"))
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .font(.body.monospaced())
                if !branches.isEmpty {
                    Picker("From", selection: $base) {
                        ForEach(branches.contains(base) ? branches : [base] + branches, id: \.self) { b in Text(verbatim: b).tag(b) }
                    }
                }
            }
        } footer: {
            if worktree && branchInvalid {
                Text("Git does not allow this branch name: avoid spaces, \"..\", ~ ^ : ? * [ \\, and a leading \"-\" or trailing \"/\", \".\" or \".lock\".")
                    .foregroundStyle(.red)
            } else {
                Text("A folder and branch of its own, so its changes stay apart from other threads'.")
            }
        }
    }

    @ToolbarContentBuilder private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            CancelButton {
                if text.isEmpty && attachments.isEmpty { dismiss() } else { discarding = true }
            }
            .confirmationDialog("Discard this message?", isPresented: $discarding, titleVisibility: .visible) {
                Button("Discard", role: .destructive) { dismiss() }
                Button("Keep Editing", role: .cancel) {}
            }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button {
                Task { await start() }
            } label: {
                if starting {
                    ProgressView()
                } else if structured {
                    // From iOS 26 the tinted glass is the circle, as on Mail's send.
                    if #available(iOS 26, macCatalyst 26, *) {
                        Label("Start", systemImage: "arrow.up")
                    } else {
                        Label("Start", systemImage: "arrow.up.circle.fill")
                    }
                } else {
                    Label("Open Terminal", systemImage: "apple.terminal")
                }
            }
            .keyboardShortcut(.return, modifiers: .command)
            .prominentInBar()
            .disabled(!canStart)
        }
        ToolbarItemGroup(placement: .secondaryAction) {
            if let project, filesOf == project.id {
                Button("Files", systemImage: "folder") { browsing = true }
            }
            Button("Import a Session…", systemImage: "clock.arrow.circlepath") { importing = true }
                .disabled(provider?.structured != true || project == nil)
            Button("Info", systemImage: "info.circle") { info = true }
                .disabled(project == nil)
        }
    }

    // MARK: Reading

    private func load() async {
        guard let service else { return }
        recent = UserDefaults.standard.dictionary(forKey: recentKey) as? [String: String] ?? [:]
        async let p = service.projects.listProjects(request: .init()).result
        async let a = service.threads.listProviders(request: .init()).result
        switch await p {
        case .success(let r):
            projects = r.projects
            if pickedProject.isEmpty { pickedProject = projectID ?? r.projects.first { !$0.archived }?.id ?? "" }
        case .failure(let e): problem = Problem.describe(e)
        }
        switch await a {
        case .success(let r): providers = r.providers
        case .failure(let e):
            providers = []
            problem = Problem.describe(e)
        }
        focused = true
    }

    /// The project's defaults, then whether it is a git repository.
    private func readProject() async {
        guard let project, let service else { return }
        let defaults = project.newThread
        // Pick Each Time starts from the last thread made on this host on this device.
        providerID = defaults.provider.isEmpty ? (recent["provider"] ?? "") : defaults.provider
        (chosen, worktree, made) = (defaults.options, defaults.worktree, nil)
        // The last project's repository says nothing about this one's.
        (git, base, branch, branches) = (nil, "", "", [])
        async let listed = service.files.listFolder(request: .with { $0.projectID = project.id }).result
        git = try? await service.git.getStatus(request: .with { $0.projectID = project.id }).value()
        if case .success = await listed { filesOf = project.id }
    }

    /// Read once a worktree is wanted; the current branch is the base unless another is picked.
    private func readBranches() async {
        guard worktree, git?.repository == true, let project, let service else { return }
        guard let r = try? await service.git.listBranches(request: .with { $0.projectID = project.id }).value() else { return branches = [] }
        branches = r.branches
        // A detached HEAD has no current branch; HEAD names that commit to git.
        if base.isEmpty { base = r.current.isEmpty ? "HEAD" : r.current }
    }

    // MARK: Starting

    private func start() async {
        guard canStart, let project, let provider, let service else { return }
        let message = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if message.count > ComposerInput.maxPromptChars {
            problem = String(localized: "The message is too long: at most \(ComposerInput.maxPromptChars) characters.")
            return
        }
        starting = true
        defer { (starting, uploaded) = (false, [:]) }
        do {
            let thread: Inaba_V1_Thread
            if let made {
                thread = made
            } else {
                var req = Inaba_V1_CreateThreadRequest()
                (req.provider, req.projectID, req.mode) = (provider.id, project.id, structured ? .structured : .terminal)
                // What the form shows is what the thread starts with: the values offered, as changed here.
                req.options = Dictionary(provider.options.map { ($0.id, $0.value) }, uniquingKeysWith: { a, _ in a }).merging(chosenOptions) { _, new in new }
                // The worktree toggle only shows in a repository, so a project's default cannot ask for one elsewhere.
                if worktree, git?.repository == true {
                    req.worktree = .with { ($0.branch, $0.base) = (branch.trimmingCharacters(in: .whitespaces), base) }
                }
                req.language = AgentLanguageSetting.tag
                thread = try await service.threads.createThread(request: req).value()
                made = thread
                var choice = ["provider": thread.provider]
                choice["model"] = thread.options.first { $0.category == "model" }?.value
                UserDefaults.standard.set(choice, forKey: recentKey)
            }
            if structured, !message.isEmpty || !attachments.isEmpty {
                var turn = Inaba_V1_StartTurnRequest()
                (turn.threadID, turn.text) = (thread.id, message)
                turn.attachments = try await service.threads.upload(attachments, threadID: thread.id) { uploaded[$0] = $1 }
                _ = try await service.threads.startTurn(request: turn).value()
                LiveActivities.start(host: host, threadID: thread.id, title: thread.title.isEmpty ? provider.shownName : thread.title, seq: thread.activitySeq)
            }
            Task { await Pusher.shared.ask() }
            onCreated(thread)
        } catch {
            problem = Problem.describe(error)
        }
    }

    // MARK: Attachments

    private func add(_ items: [PhotosPickerItem]) async {
        reading += items.count
        for item in items {
            defer { reading -= 1 }
            guard let data = try? await item.loadTransferable(type: Data.self) else { continue }
            let picked = item.supportedContentTypes.first(where: { $0.conforms(to: .image) }) ?? .jpeg
            let (bytes, type) = await Task.detached { agentReadyImage(data, type: picked) }.value
            take(bytes, name: "image.\(type.preferredFilenameExtension ?? "jpg")", type: type)
        }
    }

    private func add(_ urls: [URL]) async {
        reading += urls.count
        for url in urls {
            defer { reading -= 1 }
            // Off the main thread: a file on a slow volume, or not yet downloaded, would hold up the screen.
            let data = await Task.detached { () -> Data? in
                let scoped = url.startAccessingSecurityScopedResource()
                defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                return try? Data(contentsOf: url, options: .alwaysMapped)
            }.value
            guard let data else { continue }
            take(data, name: url.lastPathComponent, type: UTType(filenameExtension: url.pathExtension) ?? .data)
        }
    }

    private func paste(_ items: [NSItemProvider]) async {
        for p in await pasted(items) {
            switch p {
            case .file(let url): await add([url])
            case .image(let data, let type): take(data, name: "image.\(type.preferredFilenameExtension ?? "png")", type: type)
            }
        }
    }

    /// Takes a file when it fits the host's caps beside those held, or says why not.
    private func take(_ data: Data, name: String, type: UTType) {
        let mime = type.preferredMIMEType ?? "application/octet-stream"
        if let refused = ComposerInput.problem(size: data.count, mimeType: mime, heldCount: attachments.count, heldBytes: ComposerInput.bytes(attachments)) {
            problem = refused.message(name)
            return
        }
        var a = Inaba_V1_Attachment()
        (a.name, a.mimeType, a.data) = (name, mime, data)
        attachments.append(a)
    }
}

/// The files going with the first message: images as thumbnails, other files by name, each removable, and each
/// uploaded with how far it has gone.
struct NewThreadAttachments: View {
    @Binding var attachments: [Inaba_V1_Attachment]
    let reading: Int
    /// How far each file going up has gone, by index.
    let uploaded: [Int: Double]
    let disabled: Bool
    @ScaledMetric(relativeTo: .body) private var size = 56.0

    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 10) {
                ForEach(Array(attachments.enumerated()), id: \.offset) { i, a in
                    AttachmentPreview(attachment: a, side: size)
                        .frame(width: size, height: size)
                        .clipShape(.rect(cornerRadius: 10))
                        .overlay(alignment: .bottom) {
                            if let share = uploaded[i] { ProgressView(value: share).padding(6) }
                        }
                        .contextMenu {
                            Button("Remove", systemImage: "trash", role: .destructive) { attachments.remove(at: i) }.disabled(disabled)
                        }
                        .overlay(alignment: .topTrailing) {
                            Button("Remove \(a.name)", systemImage: "xmark.circle.fill") { attachments.remove(at: i) }
                                .labelStyle(.iconOnly)
                                .symbolRenderingMode(.palette)
                                .foregroundStyle(.white, .black.opacity(0.6))
                                .frame(width: 44, height: 44, alignment: .topTrailing)
                                .contentShape(.rect)
                                .buttonStyle(.borderless)
                                .disabled(disabled)
                        }
                }
                ForEach(0..<reading, id: \.self) { _ in
                    ProgressView().frame(width: size, height: size).background(.quaternary, in: .rect(cornerRadius: 10))
                }
            }
            .padding(.vertical, 8)
        }
        .scrollIndicators(.hidden)
    }
}

/// One file going with the message: an image as a thumbnail made once, not decoded again as the message is typed.
private struct AttachmentPreview: View {
    let attachment: Inaba_V1_Attachment
    let side: CGFloat
    @Environment(\.displayScale) private var scale
    @State private var thumbnail: UIImage?

    var body: some View {
        let a = attachment
        if a.mimeType.hasPrefix("image/") {
            Group {
                if let thumbnail { Image(uiImage: thumbnail).resizable().scaledToFill() } else { Color.secondary.opacity(0.15) }
            }
            .accessibilityLabel(Text(verbatim: a.name))
            .task(id: "\(a.name) \(a.data.count)") {
                let (data, px) = (a.data, side * scale)
                thumbnail = await Task.detached { UIImage(data: data)?.preparingThumbnail(of: CGSize(width: px, height: px)) }.value
            }
        } else {
            VStack(spacing: 2) {
                Image(systemName: "doc")
                Text(verbatim: a.name).font(.caption2).lineLimit(2).multilineTextAlignment(.center)
            }
            .padding(4)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(.quaternary)
        }
    }
}

/// What a PasteButton handed over, the new thread's or a thread's composer: a copied file, or a copied image.
enum Pasted {
    case file(URL)
    case image(Data, UTType)
}

/// A copied image is taken as its own bytes and type: a photo made into PNG grows many times over, past the image limit.
func pasted(_ items: [NSItemProvider]) async -> [Pasted] {
    var out: [Pasted] = []
    for item in items {
        if item.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier),
           let url = try? await item.loadItem(forTypeIdentifier: UTType.fileURL.identifier) as? URL {
            out.append(.file(url))
        } else if let type = item.registeredContentTypes.first(where: { $0.conforms(to: .image) }) {
            let data: Data? = await withCheckedContinuation { done in
                _ = item.loadDataRepresentation(for: type) { data, _ in done.resume(returning: data) }
            }
            if let data { out.append(.image(data, type)) }
        }
    }
    return out
}

/// A photo as agents take it: JPEG when it is another format (an iPhone's HEIC), made smaller while it is over the host's
/// image cap. Formats agents read (JPEG, PNG, GIF, WebP) under the cap go as they are.
nonisolated func agentReadyImage(_ data: Data, type: UTType) -> (Data, UTType) {
    let readable = [UTType.jpeg, .png, .gif, .webP].contains(type)
    if readable && data.count <= ComposerInput.maxImageBytes { return (data, type) }
    guard var image = UIImage(data: data) else { return (data, type) }
    var jpeg = image.jpegData(compressionQuality: 0.85) ?? data
    while jpeg.count > ComposerInput.maxImageBytes, let smaller = image.preparingThumbnail(of: CGSize(width: image.size.width * 0.7, height: image.size.height * 0.7)) {
        image = smaller
        jpeg = image.jpegData(compressionQuality: 0.85) ?? jpeg
    }
    return (jpeg, .jpeg)
}

/// Where a thread here would run: the host, the folder, and its git branch and changes.
struct WhereCard: View {
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let cwd: String
    let git: Inaba_V1_GitStatus?

    var body: some View {
        NavigationStack {
            Form {
                LabeledContent("Host") { Text(verbatim: host.name) }
                LabeledContent("Folder") {
                    Text(verbatim: cwd).font(.callout.monospaced()).textSelection(.enabled).environment(\.layoutDirection, .leftToRight)
                }
                if let git, git.repository {
                    LabeledContent("Branch") { Text(verbatim: git.branch) }
                    LabeledContent("Changes") {
                        git.files.isEmpty ? Text("No changes") : Text("\(git.files.count) changed files")
                    }
                } else if git != nil {
                    LabeledContent("Branch") { Text("Not a git repository") }
                }
            }
            .navigationTitle("Info")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .close) { CloseButton { dismiss() } } }
        }
    }
}

/// The sessions an agent keeps for the project's folder, as ones started at a terminal outside inaba:
/// taking one up makes a thread of it; one a thread already goes on with opens that thread.
struct ImportSessionsView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let provider: Inaba_V1_Provider
    let project: Inaba_V1_Project
    let onThread: (Inaba_V1_Thread) -> Void
    @State private var sessions: [Inaba_V1_ProviderSession]?
    @State private var error = ""
    @State private var taking: String?

    private var name: String { provider.shownName }
    private var service: InabaHost? { session.inaba?.host(host.id) }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(sessions ?? [], id: \.id) { s in
                        LabeledContent {
                            if s.threadID.isEmpty {
                                Button("Import") { Task { await take(s) } }
                                    .buttonStyle(.borderedProminent)
                                    .disabled(taking != nil)
                            } else {
                                Button("Open") { Task { await open(s.threadID) } }.buttonStyle(.bordered)
                            }
                        } label: {
                            Text(verbatim: s.title.isEmpty ? s.id : s.title)
                            Text(verbatim: "\(s.updatedAt.date.formatted(date: .abbreviated, time: .shortened)) · \(s.id)")
                                .font(.caption.monospaced())
                        }
                    }
                } footer: {
                    Text("Sessions \(name) keeps for this project's folder, as ones started at a terminal. Importing one brings its conversation into a new thread, which goes on with it.")
                }
            }
            .overlay {
                if !error.isEmpty {
                    ContentUnavailableView("Can't List Sessions", systemImage: "clock.badge.exclamationmark", description: Text(verbatim: error))
                } else if sessions == nil {
                    ProgressView()
                } else if sessions?.isEmpty == true {
                    ContentUnavailableView("No Sessions", systemImage: "clock.arrow.circlepath")
                }
            }
            .navigationTitle("Import a Session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .cancellationAction) { CancelButton { dismiss() } } }
            .task { await load() }
        }
    }

    private func load() async {
        guard let service else { return }
        switch await service.threads.listProviderSessions(request: .with { ($0.provider, $0.projectID) = (provider.id, project.id) }).result {
        case .success(let r): sessions = r.sessions
        case .failure(let e): error = e.code == .unimplemented ? String(localized: "\(name) does not list its sessions.") : Problem.describe(e)
        }
    }

    private func take(_ s: Inaba_V1_ProviderSession) async {
        guard let service else { return }
        taking = s.id
        defer { taking = nil }
        var req = Inaba_V1_CreateThreadRequest()
        (req.provider, req.projectID, req.nativeSessionID, req.title) = (provider.id, project.id, s.id, s.title)
        req.language = AgentLanguageSetting.tag
        switch await service.threads.createThread(request: req).result {
        case .success(let t): onThread(t)
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func open(_ id: String) async {
        guard let service else { return }
        switch await service.threads.getThread(request: .with { $0.threadID = id }).result {
        case .success(let t): onThread(t)
        case .failure(let e): error = Problem.describe(e)
        }
    }
}
