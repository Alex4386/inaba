import ImageIO
import InabaAPI
import InabaUI
import SwiftUI
import UniformTypeIdentifiers

/// A file of the thread's folder, read first: text with line numbers, Markdown, tables and SVG rendered, anything
/// else in Quick Look but a binary file, which says so and opens as text only when asked. Edit opens the text to change and save; a save the file changed under
/// (the agent edited it meanwhile) is refused, and the file can be read again.
struct FileView: View {
    @Environment(Session.self) private var session
    @Environment(FileRecents.self) private var recents: FileRecents?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    @Environment(\.codeShown) private var codeShown
    let host: Inaba_V1_Host
    let threadID: String
    let path: String
    /// A line to show, from a search result.
    var line: Int?
    var readOnly = false

    @State private var file: Inaba_V1_ReadFileResponse?
    @State private var error = ""
    /// The text as last read or saved, and the version it is at.
    @State private var text: String?
    @State private var version = ""
    /// What the editor holds while editing.
    @State private var draft: String?
    @State private var saving = false
    @State private var stale = false
    @State private var source = false
    @State private var discarding = false
    @State private var reloading = false
    /// A file of the folder a Markdown link opened.
    @State private var linked: String?
    @State private var shared: URL?
    /// Whether `shared` holds the whole file: read whole, or a large one fetched whole from the host.
    @State private var whole = false
    /// A binary file opened as text anyway: read-only, as its bytes would not survive the round trip.
    @State private var forced = false
    /// A picture's size in pixels.
    @State private var pixels: (width: Int, height: Int)?
    /// Whether a large file is being fetched whole.
    @State private var fetching = false
    /// Where this view's copy for the share sheet goes, one a view so reading again replaces it.
    @State private var shareFolder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
    @State private var saveError: String?
    @State private var deleting: DeletedEntry?
    @State private var problem: String?
    /// Goes up to open the code view's find bar.
    @State private var finds = 0

    private var preview: FileText.Preview? { FileText.preview(path) }
    /// Whether the text shows in the code view, rather than a preview, Quick Look or nothing.
    private var code: Bool { text != nil && (preview == nil || source || draft != nil) }
    private var dirty: Bool { draft != nil && draft != text }
    private var name: String { (path as NSString).lastPathComponent }
    /// A file outside the thread's folder, as the host says: it lets it be viewed, never changed.
    private var outside: Bool { file?.outside == true }

    var body: some View {
        content
            .navigationTitle(name)
            .navigationBarTitleDisplayMode(.inline)
            // While editing, Cancel is the way out of the edit, as in a sheet; Back comes back with the file read.
            .navigationBarBackButtonHidden(draft != nil)
            // shortcut: only the swipe that closes the panel's sheet asks first; its Done and moving to another panel
            // or thread do not, until the edits are told to the screen that holds the panel.
            .interactiveDismissDisabled(dirty)
            .toolbar { toolbar }
            .edgeBar(.top, spacing: 0) { banners }
            .confirmationDialog("Stop editing without saving your changes?", isPresented: $discarding, titleVisibility: .visible) {
                Button("Discard Changes", role: .destructive) { draft = nil }
                Button("Keep Editing", role: .cancel) {}
            } message: {
                Text("What you changed here since the last save is lost.")
            }
            .confirmationDialog("Reload and lose your changes?", isPresented: $reloading, titleVisibility: .visible) {
                Button("Reload", role: .destructive) { Task { await load() } }
                Button("Keep Editing", role: .cancel) {}
            } message: {
                Text("What you changed here since the last save is lost.")
            }
            .alert("Can't Save", isPresented: Binding(get: { saveError != nil }, set: { if !$0 { saveError = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(verbatim: saveError ?? "")
            }
            // Once the file is deleted there is nothing left to show here.
            .deleteConfirmation($deleting, host: host, threadID: threadID) { _, failed in
                if let failed { problem = failed } else { draft = nil; dismiss() }
            }
            .problemAlert($problem)
            .navigationDestination(item: $linked) { p in
                FileView(host: host, threadID: threadID, path: p, readOnly: readOnly).environment(recents)
            }
            .task(id: path) {
                if file == nil { await load() }
                if file?.outside == false { recents?.opened(path) }
                // A search result is a line of the source.
                if line != nil { source = true }
            }
    }

    @ViewBuilder
    private var content: some View {
        if !error.isEmpty {
            ContentUnavailableView {
                Label("Can't Open the File", systemImage: "exclamationmark.triangle")
            } description: {
                Text(verbatim: error)
            } actions: {
                Button("Try Again") { Task { await load() } }
            }
        } else if let file {
            if let text {
                if code, let draft, voiceOver {
                    // Runestone has no accessibility of its own, so VoiceOver edits in the system's text view, which
                    // reads back what is typed and moves by character and word.
                    TextEditor(text: Binding(get: { draft }, set: { self.draft = $0 }))
                        .font(.body.monospaced())
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                        .environment(\.layoutDirection, .leftToRight)
                } else if code {
                    // One view reads and edits, so Edit keeps the place in the file.
                    CodeView(text: text, path: path, line: line, draft: draft.map { d in Binding(get: { self.draft ?? d }, set: { self.draft = $0 }) }, finds: finds)
                        .onAppear { codeShown(1) }
                        .onDisappear { codeShown(-1) }
                } else if let preview {
                    switch preview {
                    case .markdown: MarkdownPreview(text: text, from: path) { linked = $0 }
                    case .csv: TablePreview(rows: FileText.table(text, separator: ","))
                    case .tsv: TablePreview(rows: FileText.table(text, separator: "\t"))
                    case .svg:
                        if file.truncated {
                            tooLarge(file, Text("The file is \(Int64(file.size).formatted(.byteCount(style: .file))); only files up to 1 MiB are read here."))
                        } else {
                            SVGPreview(text: text)
                        }
                    }
                }
            } else if Self.binary(file.mimeType, path: path) {
                ContentUnavailableView {
                    Label("Binary File Not Shown", systemImage: "doc")
                } description: {
                    Text("This file is binary or uses a text encoding that isn't supported. Size: \(Int64(file.size).formatted(.byteCount(style: .file))).")
                } actions: {
                    Button("Open Anyway") { (forced, text) = (true, String(decoding: file.data, as: UTF8.self)) }
                    if let shared, whole {
                        ShareLink(item: shared) { Label("Share", systemImage: "square.and.arrow.up") }
                    } else {
                        // Not fetched on open: a large archive or program is downloaded only when shared.
                        ShareLink(item: FetchedFile(fetch: fetch), preview: SharePreview(name)) { Label("Share", systemImage: "square.and.arrow.up") }
                    }
                }
            } else if let shared, whole {
                // The file is written again in place when read again, so the same URL can hold new bytes; a new version
                // makes a new previewer, and any other redraw keeps the one showing, with its zoom and place.
                QuickLookPreview(url: shared).id(version)
                    .edgeBar(.bottom) {
                        if let pixels {
                            Text("\(pixels.width) × \(pixels.height), \(Int64(file.size).formatted(.byteCount(style: .file)))")
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                                .padding(.vertical, 6)
                        }
                    }
            } else if fetching {
                ProgressView()
            } else if file.truncated, file.size > Self.fetchedMax {
                // A file cut off at 1 MiB would show broken in Quick Look; one up to `fetchedMax` is fetched whole.
                tooLarge(file, Text("The file is \(Int64(file.size).formatted(.byteCount(style: .file))); only files up to 32 MiB are shown here."))
            } else {
                ContentUnavailableView("Can't Open the File", systemImage: "exclamationmark.triangle")
            }
        } else {
            ProgressView()
        }
    }

    private func tooLarge(_ file: Inaba_V1_ReadFileResponse, _ detail: Text) -> some View {
        ContentUnavailableView {
            Label("Too Large to Show Here", systemImage: "doc")
        } description: {
            detail
        }
    }

    @ViewBuilder
    private var banners: some View {
        // Cards of glass over the file, which may be a preview with no scroll view to soften a bar's edge.
        if #available(iOS 26, macCatalyst 26, *) {
            // Reload is a glass button beside its card, not on it; spaced wider than the group's 8 points so the
            // shapes share their light without melting into one.
            glassGroup {
                VStack(spacing: 10) {
                    outsideBanner
                    truncatedBanner
                    if stale {
                        HStack(spacing: 10) {
                            staleBanner.glass(tint: .orange, in: .rect(cornerRadius: 12))
                            reloadButton.glassButton().buttonBorderShape(.capsule)
                        }
                    }
                }
                .padding(.horizontal)
                .padding(.top, 4)
            }
        } else {
            VStack(spacing: 6) {
                outsideBanner
                truncatedBanner
                if stale {
                    HStack {
                        staleBanner
                        reloadButton.buttonStyle(.bordered).padding(.trailing)
                    }
                    .glass(tint: .orange, in: .rect(cornerRadius: 12))
                }
            }
            .padding(.horizontal)
            .padding(.top, 4)
        }
    }

    @ViewBuilder
    private var outsideBanner: some View {
        if outside {
            banner(Text("Outside the thread's folder · View only")).glass(in: .rect(cornerRadius: 12))
        }
    }

    @ViewBuilder
    private var truncatedBanner: some View {
        if let file, file.truncated, text != nil {
            banner(Text("Only the start is shown: the file is \(Int64(file.size).formatted(.byteCount(style: .file))) and only its first 1 MiB was read, so it can't be saved here."))
                .glass(in: .rect(cornerRadius: 12))
        }
    }

    private var staleBanner: some View {
        banner(Text("The file changed since you opened it, perhaps by the agent. Reload it to see the change; your edits here would be lost."))
    }

    private var reloadButton: some View {
        Button("Reload") {
            if dirty { reloading = true } else { Task { await load() } }
        }
    }

    private func banner(_ text: Text) -> some View {
        text.font(.footnote)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal)
            .padding(.vertical, 8)
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        if preview != nil, text != nil, draft == nil {
            ToolbarItem(placement: .principal) {
                Picker("How to Show the File", selection: $source) {
                    Text("Preview").tag(false)
                    Text("Source").tag(true)
                }
                .pickerStyle(.segmented)
                .fixedSize()
            }
        }
        if text != nil, !readOnly, !outside, !forced, file?.truncated == false {
            if draft == nil {
                ToolbarItem(placement: .primaryAction) {
                    Button("Edit") { draft = text }
                }
            } else {
                ToolbarItem(placement: .cancellationAction) {
                    CancelButton {
                        if dirty { discarding = true } else { draft = nil }
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { Task { await save() } }
                            .prominentInBar()
                            .keyboardShortcut("s")
                            .disabled(!dirty)
                    }
                }
            }
        }
        if code {
            // shortcut: ⌘F and ⌘G are the system's Find, which reaches the text only while it has the focus (after a
            // selection, or while editing); otherwise this. Focus the text on open if keyboards miss it.
            ToolbarItem(placement: .secondaryAction) {
                Button("Find", systemImage: "magnifyingglass") { finds += 1 }
            }
        }
        ToolbarItem(placement: .secondaryAction) {
            CopyPathButton(path: path)
        }
        if !readOnly, !outside {
            ToolbarItem(placement: .secondaryAction) {
                Button("Delete…", systemImage: "trash", role: .destructive) { deleting = DeletedEntry(path: path, folder: false) }
            }
        }
        if let shared {
            ToolbarItem(placement: .secondaryAction) {
                ShareLink(item: shared) { Label("Share", systemImage: "square.and.arrow.up") }
            }
        }
    }

    private func load() async {
        guard let files = session.inaba?.host(host.id).files else { return }
        var req = Inaba_V1_ReadFileRequest()
        (req.threadID, req.path) = (threadID, path)
        switch await files.readFile(request: req).result {
        case .success(let f):
            let mime = f.mimeType
            let isText = mime.hasPrefix("text/") || ["json", "xml", "javascript", "yaml", "toml"].contains { mime.contains($0) }
            (file, version, error, stale, draft, forced, pixels) = (f, f.version, "", false, nil, false, nil)
            text = isText ? String(decoding: f.data, as: UTF8.self) : nil
            // Dropped first, so a Reload shows no previewer on the old copy while the new one is fetched over it.
            (shared, whole) = (nil, false)
            if isText || !f.truncated {
                (shared, whole) = (share(f.data), !f.truncated)
            } else if f.size <= Self.fetchedMax, !Self.binary(mime, path: path) {
                // A large picture, PDF or video, fetched whole to show, not cut at 1 MiB.
                fetching = true
                defer { fetching = false }
                do {
                    (shared, whole) = (try await fetch(), true)
                } catch {
                    self.error = Problem.describe(error)
                }
            }
            if mime.hasPrefix("image/"), whole, let shared,
               let source = CGImageSourceCreateWithURL(shared as CFURL, nil),
               let p = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
               let w = p[kCGImagePropertyPixelWidth] as? Int, let h = p[kCGImagePropertyPixelHeight] as? Int {
                pixels = (w, h)
            }
        case .failure(let e):
            error = Problem.describe(e)
        }
    }

    /// The largest file fetched whole, as the Android app has it.
    private static let fetchedMax: UInt64 = 32 << 20

    /// Whether a file read as not text has nothing to show it with: no picture, sound, video or PDF, and a type Quick
    /// Look does not take as content (an archive, a program, or unknown), as VS Code tells binary files.
    private static func binary(_ mime: String, path: String) -> Bool {
        if ["image/", "audio/", "video/"].contains(where: mime.hasPrefix) || ["application/pdf", "application/ogg"].contains(mime) { return false }
        return UTType(filenameExtension: (path as NSString).pathExtension)?.conforms(to: .content) != true
    }

    /// The whole file through the host's raw route, which the web downloads from too, written where the share sheet takes it.
    private func fetch() async throws -> URL {
        guard let inaba = session.inaba else { throw CancellationError() }
        var allowed = CharacterSet.urlQueryAllowed
        allowed.remove(charactersIn: "&+=#?")
        let req = inaba.host(host.id).request("/v1/threads/\(threadID)/raw?path=\(path.addingPercentEncoding(withAllowedCharacters: allowed) ?? path)")
        let url = shareFolder.appending(path: name)
        let (tmp, res) = try await URLSession.shared.download(for: req)
        let status = (res as? HTTPURLResponse)?.statusCode ?? 0
        guard status == 200 else { throw HTTPStatus(code: status) }
        try FileManager.default.createDirectory(at: shareFolder, withIntermediateDirectories: true)
        try? FileManager.default.removeItem(at: url)
        try FileManager.default.moveItem(at: tmp, to: url)
        return url
    }

    /// The bytes read or saved, as a file to hand to the share sheet (Save to Files, AirDrop); a text's first 1 MiB when large.
    private func share(_ data: Data) -> URL? {
        let url = shareFolder.appending(path: name)
        do {
            try FileManager.default.createDirectory(at: shareFolder, withIntermediateDirectories: true)
            try data.write(to: url)
            return url
        } catch {
            return nil
        }
    }

    private func save() async {
        guard let saved = draft, dirty, !saving, let files = session.inaba?.host(host.id).files else { return }
        saving = true
        defer { saving = false }
        var req = Inaba_V1_WriteFileRequest()
        (req.threadID, req.path, req.data, req.baseVersion) = (threadID, path, Data(saved.utf8), version)
        switch await files.writeFile(request: req).result {
        case .success(let r):
            (version, text) = (r.version, saved)
            shared = share(Data(saved.utf8))
        case .failure(let e) where e.code == .aborted:
            stale = true
        case .failure(let e):
            saveError = Problem.describe(e)
        }
    }
}

/// A refused download, in the system's words for its status.
private struct HTTPStatus: LocalizedError {
    let code: Int
    var errorDescription: String? { HTTPURLResponse.localizedString(forStatusCode: code).localizedCapitalized }
}

/// A file fetched only once the share sheet takes it.
private struct FetchedFile: Transferable {
    let fetch: () async throws -> URL

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(exportedContentType: .data) { SentTransferredFile(try await $0.fetch()) }
    }
}
