import InabaAPI
import PhotosUI
import InabaUI
import SwiftUI
import UniformTypeIdentifiers

/// The messages waiting for the running turn, each one editable, movable, sendable at once or removable.
struct QueueSection: View {
    @Environment(Conversation.self) private var conversation
    /// The message a move, send or removal is on its way for; one at a time.
    @State private var busy: String?
    @State private var editing: QueuedRef?
    /// The message being dragged to another place, and the row a drag is over.
    @State private var dragging: String?
    @State private var over: String?

    var body: some View {
        let queue = conversation.thread.queue
        if !queue.isEmpty {
            VStack(spacing: 4) {
                ForEach(Array(queue.enumerated()), id: \.element.id) { i, q in
                    // The glass is the card: rows are only ruled apart, not boxed again inside it.
                    if i > 0 { Divider().padding(.horizontal, 12) }
                    row(q, at: i, of: queue.count)
                }
                if conversation.thread.queuePaused {
                    HStack {
                        Text("The queue is paused.").font(.caption).foregroundStyle(.secondary)
                        Button("Resume") { act("resume") { var r = Inaba_V1_ResumeQueueRequest(); r.threadID = conversation.id; _ = try await conversation.service.resumeQueue(request: r).value() } }
                            .glassButton()
                            .controlSize(.small)
                        if busy == "resume" { ProgressView().controlSize(.small) }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            // Bar UI over the scrolling conversation, as the composer below it: glass, the rows concentric inside.
            .padding(6)
            .glass(in: .rect(cornerRadius: 16))
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("Queued messages"))
            .sheet(item: $editing) { QueueEditSheet(queued: $0.queued).environment(conversation) }
        }
    }

    private func row(_ q: Inaba_V1_QueuedMessage, at i: Int, of count: Int) -> some View {
        HStack(spacing: 8) {
            Group {
                if q.resume { Text("inaba was restarted. Restarting the thread…") } else { Text(verbatim: q.text) }
            }
            .lineLimit(1)
            .frame(maxWidth: .infinity, alignment: .leading)
            if !q.attachments.isEmpty { Image(systemName: "paperclip").accessibilityLabel(Text("Has attachments")) }
            if busy == q.id { ProgressView().controlSize(.small) }
            Menu {
                Button("Move Up", systemImage: "arrow.up") { move(q, to: i - 1) }.disabled(i == 0)
                Button("Move Down", systemImage: "arrow.down") { move(q, to: i + 1) }.disabled(i == count - 1)
                Button("Edit", systemImage: "pencil") { editing = QueuedRef(queued: q) }
                Button("Send Now (Stops the Running Turn)", systemImage: "paperplane") {
                    act(q.id) { var r = Inaba_V1_SendQueuedNowRequest(); (r.threadID, r.queuedID) = (conversation.id, q.id); _ = try await conversation.service.sendQueuedNow(request: r).value() }
                }
                Button("Remove from Queue", systemImage: "xmark", role: .destructive) {
                    act(q.id) { var r = Inaba_V1_CancelQueuedRequest(); (r.threadID, r.queuedID) = (conversation.id, q.id); _ = try await conversation.service.cancelQueued(request: r).value() }
                }
            } label: {
                Image(systemName: "ellipsis.circle").accessibilityLabel(Text("Queued message actions"))
            }
            .disabled(busy != nil)
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(over == q.id ? Color.accentColor.opacity(0.15) : .clear, in: .rect(cornerRadius: 10))
        .opacity(busy == q.id ? 0.6 : 1)
        // Held and dragged onto another row, it takes that row's place, as the web's drag does.
        .onDrag {
            dragging = busy == nil ? q.id : nil
            return NSItemProvider(object: q.text as NSString)
        }
        .onDrop(of: [.text], isTargeted: Binding(get: { over == q.id }, set: { on in if on { over = q.id } else if over == q.id { over = nil } })) { _ in
            // shortcut: a drag let go outside the queue leaves dragging set, so text dropped from elsewhere next moves that
            // message; clear it on the drag's end if that is ever seen.
            guard let id = dragging, id != q.id else { return false }
            dragging = nil
            act(id) { try await moveCall(id, to: i) }
            return true
        }
    }

    private func move(_ q: Inaba_V1_QueuedMessage, to index: Int) {
        act(q.id) { try await moveCall(q.id, to: index) }
    }

    private func moveCall(_ id: String, to index: Int) async throws {
        var r = Inaba_V1_MoveQueuedRequest()
        (r.threadID, r.queuedID, r.toIndex) = (conversation.id, id, UInt32(max(0, index)))
        _ = try await conversation.service.moveQueued(request: r).value()
    }

    private func act(_ id: String, _ call: @escaping () async throws -> Void) {
        guard busy == nil else { return }
        busy = id
        Task {
            await conversation.run(call)
            busy = nil
        }
    }
}

/// A queued message as a sheet's item.
struct QueuedRef: Identifiable {
    let queued: Inaba_V1_QueuedMessage
    var id: String { queued.id }
}

/// A queued message open for editing: its text, which of its attachments it keeps, and files added.
struct QueueEditSheet: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.dismiss) private var dismiss
    let queued: Inaba_V1_QueuedMessage
    @State private var text = ""
    @State private var kept: [Int] = []
    @State private var added: [Inaba_V1_Attachment] = []
    @State private var saving = false
    /// The share of each file added that the host has, by its index in added, as it goes up ahead of the edit.
    @State private var uploaded: [Int: Double] = [:]
    @State private var pickingFiles = false
    @State private var photos: [PhotosPickerItem] = []

    var body: some View {
        let empty = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && kept.isEmpty && added.isEmpty
        NavigationStack {
            Form {
                Section("Message") {
                    TextField("Queued message", text: $text, axis: .vertical).lineLimit(3...12)
                }
                Section("Attachments") {
                    ForEach(kept, id: \.self) { k in
                        FileChip(attachment: queued.attachments[k])
                            .swipeActions { Button("Remove", role: .destructive) { kept.removeAll { $0 == k } } }
                    }
                    ForEach(Array(added.enumerated()), id: \.offset) { i, a in
                        VStack(alignment: .leading) {
                            FileChip(attachment: a)
                            if let share = uploaded[i] { ProgressView(value: share) }
                        }
                        .swipeActions { Button("Remove", role: .destructive) { added.remove(at: i) } }
                    }
                    PhotosPicker(selection: $photos, matching: .images) { Label("Add Photos", systemImage: "photo.on.rectangle") }
                    Button("Add Files", systemImage: "folder") { pickingFiles = true }
                }
            }
            .navigationTitle("Edit Queued Message")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { CancelButton { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { ConfirmButton("Save") { save() }.disabled(empty) }
                }
            }
            .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                guard case .success(let urls) = result else { return }
                for url in urls {
                    let scoped = url.startAccessingSecurityScopedResource()
                    defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                    if let data = try? Data(contentsOf: url, options: .alwaysMapped) { add(url.lastPathComponent, UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "", data) }
                }
            }
            .onChange(of: photos) { _, items in
                guard !items.isEmpty else { return }
                photos = []
                Task {
                    for (i, item) in items.enumerated() {
                        guard let data = try? await item.loadTransferable(type: Data.self) else { continue }
                        let type = item.supportedContentTypes.first { $0.conforms(to: .image) } ?? .jpeg
                        add("photo-\(i + 1).\(type.preferredFilenameExtension ?? "jpg")", type.preferredMIMEType ?? "image/jpeg", data)
                    }
                }
            }
        }
        .problemAlert(conversation)
        .onAppear {
            text = queued.text
            kept = Array(queued.attachments.indices)
        }
    }

    /// Checked against the same caps as the composer, counting what the message keeps.
    private func add(_ name: String, _ mime: String, _ data: Data) {
        let held = kept.map { queued.attachments[$0] } + added
        if let problem = ComposerInput.problem(size: data.count, mimeType: mime, heldCount: held.count, heldBytes: ComposerInput.bytes(held)) {
            conversation.problem = problem.message(name)
            return
        }
        var a = Inaba_V1_Attachment()
        (a.name, a.mimeType, a.data) = (name, mime.isEmpty ? "application/octet-stream" : mime, data)
        added.append(a)
    }

    private func save() {
        guard text.trimmingCharacters(in: .whitespacesAndNewlines).count <= ComposerInput.maxPromptChars else {
            conversation.problem = String(localized: "The message is longer than \(ComposerInput.maxPromptChars) characters. Shorten it or attach the text as a file with @.")
            return
        }
        saving = true
        var req = Inaba_V1_EditQueuedRequest()
        (req.threadID, req.queuedID, req.text) = (conversation.id, queued.id, text)
        let edited = !added.isEmpty || kept.count != queued.attachments.count
        Task {
            // A failure keeps the editor open.
            if await conversation.run({
                if edited {
                    var edit = Inaba_V1_QueuedAttachmentsEdit()
                    (edit.keep, edit.seen) = (kept.sorted().map(UInt32.init), queued.attachments.map(\.name))
                    let held = kept.reduce(0) { $0 + queued.attachments[$1].data.count }
                    edit.add = try await conversation.service.upload(added, threadID: conversation.id, inlineHeld: held) { uploaded[$0] = $1 }
                    req.attachments = edit
                }
                _ = try await conversation.service.editQueued(request: req).value()
            }) { dismiss() }
            (saving, uploaded) = (false, [:])
        }
    }
}
