import GameController
import InabaAPI
import PhotosUI
import InabaUI
import Charts
import SwiftUI
import UniformTypeIdentifiers

/// The message box: text with / commands and @ file suggestions, attachments, the agent's options, and send and stop.
struct Composer: View {
    @Environment(Conversation.self) fileprivate var conversation
    @State private var files: [String] = []
    @State private var active = 0
    /// The token closed with Escape, until the one typed changes.
    @State private var dismissed: ComposerInput.Trigger?
    /// Whether Stop was pressed for the turn still running; it then offers to force it.
    @State private var stopping = false
    @State private var requesting = false
    @State fileprivate var forcing = false
    /// Stop was pressed with background work running: whether that goes too is asked.
    @State fileprivate var asking = false
    @State private var reading = 0
    /// Files left out of the last ones added, and why: said beside the attachments, not in an alert.
    @State private var refused: [String] = []
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingPhotos = false
    @State private var pickingFiles = false
    @State fileprivate var tooLong = false
    @State private var takingPhoto = false
    /// Whether the clipboard holds an image or a file, which asking does not bring up the paste alert.
    @State private var canPaste = false
    @FocusState private var focused: Bool

    private struct Suggestion: Hashable {
        let label: String
        let detail: String
        let insert: String
        var builtin: String?
        var file = false
    }

    /// The options, the meter, the count, Stop and Send, under the field. Apart from body, which took the type checker
    /// most of a second with it inside.
    private func controlRow(length: Int, over: Bool, offered: [String]?) -> some View {
        // No glass container around them: it laid them out again on every event of a running turn,
        // and taps on the model menu were lost to it.
        HStack(spacing: 10) {
            // Puts the suggestion in the box to edit, where Send sends it as it is. → does too, said where there is one.
            if let first = offered?.first, conversation.text.isEmpty {
                Button {
                    conversation.text = first
                    focused = true
                } label: {
                    (Self.hasKeyboard ? Text("→ to fill in") : Text("Fill In")).font(.caption).lineLimit(1)
                }
                .glassButton()
                .buttonBorderShape(.capsule)
            }
            Spacer(minLength: 0)
            // The steady thread, not the thread: what the composer reads is drawn again at each event of a running
            // turn otherwise, and with it its menus, which closed a submenu open in the More menu.
            if !conversation.steady.options.isEmpty || conversation.providers.count > 1 {
                OptionsButton(options: conversation.options, pending: Set(conversation.pendingOptions.keys),
                              switching: conversation.switchingProvider != nil,
                              agent: conversation.providerName(conversation.steady.provider),
                              pick: conversation.pick, showAll: { conversation.showingOptions = true })
                    .equatable()
            }
            LiveUsageMeter(conversation: conversation)
            if length > ComposerInput.warnPromptChars {
                Text(verbatim: "\(length.formatted(over ? .number : .number.notation(.compactName)))/\(ComposerInput.maxPromptChars.formatted(.number.notation(.compactName)))")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(over ? .red : .secondary)
                    .accessibilityLabel(Text("\(length) of \(ComposerInput.maxPromptChars) characters"))
            }
            if conversation.busy || !conversation.steady.backgroundTasks.isEmpty { stopButton }
            sendButton(over: over, empty: length == 0 && conversation.attachments.isEmpty && offered == nil)
        }
        // One height for the picker, the meter, stop and send, as Messages' small send in its field.
        .controlSize(.small)
    }

    var body: some View {
        @Bindable var conversation = conversation
        let length = conversation.text.trimmingCharacters(in: .whitespacesAndNewlines).count
        let over = length > ComposerInput.maxPromptChars
        let offered = self.offered
        let suggestions = self.suggestions
        VStack(spacing: 8) {
            QueueSection()
            if let offered, offered.count > 1 {
                // Unclipped: a glass button grows past its frame when pressed.
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack {
                        ForEach(offered.dropFirst(), id: \.self) { p in
                            Button {
                                conversation.text = p
                                focused = true
                            } label: {
                                Text(verbatim: p).lineLimit(1)
                            }
                            .glassButton()
                            .buttonBorderShape(.capsule)
                            .controlSize(.small)
                        }
                    }
                }
                .scrollClipDisabled()
                .accessibilityLabel(Text("Suggested next"))
            }
            if !suggestions.isEmpty { suggestionList(suggestions) }
            HStack(alignment: .bottom, spacing: 8) {
                attachMenu
                VStack(alignment: .leading, spacing: 6) {
                    if !conversation.attachments.isEmpty || reading > 0 { attachmentRow }
                    if !refused.isEmpty {
                        Label { Text(verbatim: refused.joined(separator: "\n")) } icon: { Image(systemName: "exclamationmark.circle") }
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    TextField(text: $conversation.text, prompt: prompt(offered), axis: .vertical) { Text("Message") }
                        .lineLimit(1...6)
                        .focused($focused)
                        .onKeyPress(keys: [.return, .tab, .upArrow, .downArrow, .escape, .rightArrow], phases: .down) { key(suggestions, offered, $0) }
                        .onChange(of: conversation.text) { dismissed = nil }
                        // ⌘V of an image attaches it. The field pastes only text, and on iPad the Edit menu's Paste takes
                        // ⌘V before a key press is seen: the paste it cannot do comes on to the destination, the key
                        // press only where the menu lets it through.
                        .attachingPastes { paste(UIPasteboard.general.itemProviders) }
                        .onKeyPress(characters: ["v"], phases: .down) { press in
                            guard press.modifiers == .command, Self.pastesAttachment else { return .ignored }
                            paste(UIPasteboard.general.itemProviders)
                            return .handled
                        }
                    controlRow(length: length, over: over, offered: offered)
                }
                .padding(10)
                .composerBox()
            }
        }
        .padding(.horizontal)
        .padding(.vertical, 8)
        .onDrop(of: [.item], isTargeted: nil) { providers in
            drop(providers)
            return true
        }
        // Copied here, or in another app before coming back.
        .onAppear(perform: checkPaste)
        .onReceive(NotificationCenter.default.publisher(for: UIPasteboard.changedNotification)) { _ in checkPaste() }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.didBecomeActiveNotification)) { _ in checkPaste() }
        .fullScreenCover(isPresented: $takingPhoto) {
            CameraPicker { image in Task { await addPhoto(image) } }.ignoresSafeArea()
        }
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, matching: .images)
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            Task { await addPhotos(items) }
        }
        .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { addFiles(urls) }
        }
        // The Thread menu's Stop and Send Now, while the message box has the focus; Stop as its button does.
        .focusedValue(\.stopTurn, conversation.busy && !requesting ? { if stopping { forcing = true } else { stop(force: false) } } : nil)
        .focusedValue(\.sendNow, conversation.busy ? { send(interrupt: true, takePrediction: false) } : nil)
        .onChange(of: conversation.busy) { stopping = false }
        .onChange(of: over) { _, now in
            if now { AccessibilityNotification.Announcement(String(localized: "The message is longer than \(ComposerInput.maxPromptChars) characters.")).post() }
        }
        .modifier(StopDialogs(composer: self))
        .task(id: fileQuery) { await searchFiles() }
    }

    private static var hasKeyboard: Bool {
        #if targetEnvironment(macCatalyst)
        true
        #else
        GCKeyboard.coalesced != nil
        #endif
    }

    private func prompt(_ offered: [String]?) -> Text {
        if let first = offered?.first { return Text(verbatim: first) }
        return conversation.busy ? Text("Message to send when this turn ends") : Text("Message the agent")
    }

    /// What the agent predicts the person sends next, while nothing is typed and it is idle.
    private var offered: [String]? {
        guard !conversation.busy, conversation.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, conversation.attachments.isEmpty,
              let s = conversation.log.suggestions, !s.isEmpty else { return nil }
        return s
    }

    private var trigger: ComposerInput.Trigger? {
        let t = ComposerInput.trigger(conversation.text)
        if case .file = t, !conversation.filesModule { return nil }
        return t == dismissed ? nil : t
    }

    private var fileQuery: String? {
        if case .file(let q, _) = trigger { q } else { nil }
    }

    private var suggestions: [Suggestion] {
        switch trigger {
        case .command(let query):
            let q = query.lowercased()
            let prefixFirst = { (a: String, b: String) in a.lowercased().hasPrefix(q) && !b.lowercased().hasPrefix(q) }
            // Ours win a name clash with the agent's.
            let ours = ComposerInput.builtins.filter { $0.contains(q) }.sorted(by: prefixFirst).map {
                Suggestion(label: "/\($0)", detail: Self.detail($0), insert: "/\($0) ", builtin: $0)
            }
            let theirs = conversation.thread.commands
                .filter { $0.name.lowercased().contains(q) && !ComposerInput.builtins.contains($0.name) }
                .sorted { prefixFirst($0.name, $1.name) }
                .map { Suggestion(label: "/\($0.name)", detail: $0.hint.isEmpty ? $0.description_p : "\($0.description_p) · \($0.hint)", insert: "/\($0.name) ") }
            return ours + theirs
        case .file:
            return files.map { Suggestion(label: $0, detail: "", insert: "@\($0) ", file: true) }
        case nil:
            return []
        }
    }

    private static func detail(_ command: String) -> String {
        switch command {
        case "side": String(localized: "Fork the conversation into a side chat")
        case "clear": String(localized: "Start over in a new thread")
        case "model": String(localized: "Choose the model")
        default: String(localized: "Summarize the conversation to free up context")
        }
    }

    /// Waits for a pause in typing before asking the host; a reply to an older query is dropped with its task.
    private func searchFiles() async {
        guard let q = fileQuery else { return files = [] }
        try? await Task.sleep(for: .milliseconds(120))
        guard !Task.isCancelled else { return }
        var req = Inaba_V1_SearchFilesRequest()
        (req.threadID, req.query) = (conversation.id, q)
        if let r = try? await conversation.inaba.host(conversation.host.id).files.searchFiles(request: req).value(), !Task.isCancelled { files = r.paths }
    }

    private func suggestionList(_ suggestions: [Suggestion]) -> some View {
        let ours = suggestions.filter { $0.builtin != nil }
        let theirs = suggestions.filter { $0.builtin == nil }
        return List {
            if !ours.isEmpty {
                Section("inaba commands") { ForEach(ours, id: \.self) { row($0, suggestions) } }
            }
            if !theirs.isEmpty {
                Section(theirs.first?.file == true ? "Files" : "Commands") { ForEach(theirs, id: \.self) { row($0, suggestions) } }
            }
        }
        .listStyle(.plain)
        // It floats over the conversation, as the box below it does: glass, not a card.
        .scrollContentBackground(.hidden)
        .frame(maxHeight: 220)
        .clipShape(.rect(cornerRadius: 16))
        .glass(in: .rect(cornerRadius: 16))
    }

    private func row(_ s: Suggestion, _ all: [Suggestion]) -> some View {
        Button { pick(s) } label: {
            HStack {
                Image(systemName: s.builtin != nil ? "sparkles" : s.file ? "at" : "slash.circle").foregroundStyle(.secondary).accessibilityHidden(true)
                Text(verbatim: s.label).lineLimit(1).truncationMode(.head)
                Text(verbatim: s.detail).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
        }
        .listRowBackground(all.firstIndex(of: s) == active ? Color.accentColor.opacity(0.15) : Color.clear)
    }

    private func pick(_ s: Suggestion) {
        defer { active = 0 }
        // Commands with nothing to type after them run when picked.
        if let b = s.builtin, ComposerInput.runsAtOnce.contains(b) {
            conversation.text = ""
            return run(b, "")
        }
        switch trigger {
        case .command: conversation.text = s.insert
        case .file(_, let start): conversation.text = String(conversation.text[..<start]) + s.insert
        case nil: break
        }
        focused = true
    }

    private func run(_ command: String, _ arg: String) {
        if command == "model" { return conversation.showingOptions = true }
        Task { await conversation.command(command, arg) }
    }

    private func key(_ suggestions: [Suggestion], _ offered: [String]?, _ press: KeyPress) -> KeyPress.Result {
        // While an input method is composing (Japanese, Chinese, Korean), its keys are its own: Return commits
        // the text and the arrows pick a candidate, as the web skips Enter while isComposing.
        if (UIResponder.firstResponder as? UITextInput)?.markedTextRange != nil { return .ignored }
        if !suggestions.isEmpty {
            switch press.key {
            case .upArrow: active = (active - 1 + suggestions.count) % suggestions.count; return .handled
            case .downArrow: active = (active + 1) % suggestions.count; return .handled
            case .tab: pick(suggestions[min(active, suggestions.count - 1)]); return .handled
            case .escape: dismissed = trigger; return .handled
            case .return where !press.modifiers.contains(.shift): pick(suggestions[min(active, suggestions.count - 1)]); return .handled
            default: break
            }
        }
        // → on an empty box takes the prediction the placeholder shows, rather than sending it on a stray Return.
        // A Mac's arrow keys come with the numeric-pad and function flags set, which are no modifier pressed.
        if press.key == .rightArrow, let first = offered?.first, press.modifiers.subtracting([.numericPad, .function]).isEmpty {
            conversation.text = first
            return .handled
        }
        guard press.key == .return else { return .ignored }
        if press.modifiers.contains(.shift) { return .ignored }
        // ⌘Return stops the running turn and sends now instead of queueing.
        send(interrupt: press.modifiers.contains(.command) && conversation.busy, takePrediction: false)
        return .handled
    }

    private func send(interrupt: Bool, takePrediction: Bool) {
        guard reading == 0 else { return }
        if let b = ComposerInput.builtin(conversation.text) {
            conversation.text = ""
            return run(b.command, b.arg)
        }
        let message = conversation.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? (takePrediction ? offered?.first ?? "" : "")
            : conversation.text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !message.isEmpty || !conversation.attachments.isEmpty else { return }
        guard message.count <= ComposerInput.maxPromptChars else { return tooLong = true }
        conversation.send(message, conversation.attachments + ComposerInput.mentions(message), interrupt: interrupt)
        conversation.text = ""
        conversation.attachments = []
        refused = []
        conversation.saveDraft()
    }

    private func sendButton(over: Bool, empty: Bool) -> some View {
        // Messages' send: an arrow in a circle of tinted glass.
        Button(over ? "Message Too Long" : conversation.busy ? "Add to Queue" : "Send", systemImage: "arrow.up") {
            send(interrupt: false, takePrediction: true)
        }
        .labelStyle(.iconOnly)
        .prominentGlassButton()
        .buttonBorderShape(.circle)
        .disabled(over || empty || reading > 0)
        .contextMenu {
            if conversation.busy {
                Button("Send Now (Stops the Running Turn)", systemImage: "bolt") { send(interrupt: true, takePrediction: false) }
            }
        }
    }

    private var stopButton: some View {
        let busy = conversation.busy
        return Button(stopping ? "Force Stop" : busy ? "Stop" : "Stop Background Work",
                      systemImage: stopping ? "xmark.octagon.fill" : busy ? "stop.fill" : "stop.circle", role: .destructive) {
            if stopping {
                forcing = true
            } else if !conversation.steady.backgroundTasks.isEmpty {
                asking = true
            } else {
                stop(force: false)
            }
        }
        .labelStyle(.iconOnly)
        .glassButton()
        .buttonBorderShape(.circle)
        .disabled(requesting)
    }

    fileprivate func stop(force: Bool, background: Bool = false) {
        requesting = true
        Task {
            // Stopping the background work ends the agent's process: there is nothing left to force.
            if await conversation.interrupt(force: force, background: background), !background { stopping = true }
            requesting = false
        }
    }

    /// What each choice of the Stop question does: what stopping only the turn leaves running, and that the other
    /// restarts the agent.
    fileprivate var stopQuestion: String {
        let tasks = conversation.steady.backgroundTasks
        let keep = tasks.filter { !$0.endsWithTurn }.count
        var parts: [String] = []
        if conversation.busy {
            if keep > 0 { parts.append(String(localized: "Stopping the turn only: \(keep) background tasks keep running.")) }
            if keep < tasks.count { parts.append(String(localized: "Workflows end with the turn.")) }
        }
        parts.append(String(localized: "Stopping the background work restarts the agent. The conversation is kept."))
        return parts.joined(separator: " ")
    }

    // MARK: Attachments

    private var attachMenu: some View {
        Menu {
            // No camera on a Mac or in the Simulator.
            if UIImagePickerController.isSourceTypeAvailable(.camera) {
                Button("Camera", systemImage: "camera") { takingPhoto = true }
            }
            Button("Choose Photo", systemImage: "photo.on.rectangle") { pickingPhotos = true }
            Button("Choose Files", systemImage: "folder") { pickingFiles = true }
            // Read from here, not the system's PasteButton (which cannot be a menu item), so the system may ask
            // to allow it, unless Settings › Inaba Yoke › Paste from Other Apps allows it.
            Button("Paste", systemImage: "doc.on.clipboard") { paste(UIPasteboard.general.itemProviders) }
                .disabled(!canPaste)
        } label: {
            Image(systemName: "plus").font(.title3).frame(width: 30, height: 30)
        }
        // In the order written, top to bottom, though the menu opens upward from the button.
        .menuOrder(.fixed)
        .glassButton()
        .buttonBorderShape(.circle)
        .accessibilityLabel(Text("Attach Files"))
    }

    private var attachmentRow: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(Array(conversation.attachments.enumerated()), id: \.offset) { i, a in
                    ZStack(alignment: .topTrailing) {
                        if a.mimeType.hasPrefix("image/") {
                            Thumbnail(data: a.data, side: 56).clipShape(.rect(cornerRadius: 8))
                                .accessibilityLabel(Text(verbatim: a.name))
                        } else {
                            FileChip(attachment: a).frame(height: 56)
                        }
                        Button {
                            conversation.attachments.remove(at: i)
                        } label: {
                            Image(systemName: "xmark.circle.fill").symbolRenderingMode(.palette).foregroundStyle(.white, .gray)
                        }
                        .offset(x: 6, y: -6)
                        .accessibilityLabel(Text("Remove \(a.name)"))
                    }
                }
                if reading > 0 { ProgressView().frame(width: 56, height: 56).background(.fill.tertiary, in: .rect(cornerRadius: 8)) }
            }
            .padding(.top, 6)
            .padding(.trailing, 6)
        }
    }

    /// The files that fit beside the attachments held, in order; each one refused is said.
    private func accept(_ name: String, _ mime: String, _ data: Data) {
        let held = conversation.attachments
        if let problem = ComposerInput.problem(size: data.count, mimeType: mime, heldCount: held.count, heldBytes: ComposerInput.bytes(held)) {
            refused.append(problem.message(name))
            return
        }
        var a = Inaba_V1_Attachment()
        // The host tells images from other files by the type, so an unknown type must not be left empty.
        (a.name, a.mimeType, a.data) = (name, mime.isEmpty ? "application/octet-stream" : mime, data)
        conversation.attachments.append(a)
    }

    private func addPhotos(_ items: [PhotosPickerItem]) async {
        startReading()
        defer { reading -= 1 }
        for (i, item) in items.enumerated() {
            guard let data = try? await item.loadTransferable(type: Data.self) else { continue }
            let type = item.supportedContentTypes.first { $0.conforms(to: .image) } ?? .jpeg
            accept("photo-\(i + 1).\(type.preferredFilenameExtension ?? "jpg")", type.preferredMIMEType ?? "image/jpeg", data)
        }
    }

    /// A photo just taken, made what agents read (JPEG under the host's image cap) off the main thread.
    private func addPhoto(_ image: UIImage) async {
        startReading()
        defer { reading -= 1 }
        let (data, type) = await Task.detached { agentReadyImage(image.jpegData(compressionQuality: 0.85) ?? Data(), type: .jpeg) }.value
        accept("photo.\(type.preferredFilenameExtension ?? "jpg")", type.preferredMIMEType ?? "image/jpeg", data)
    }

    /// What was refused before goes once something new is added.
    private func startReading() {
        if reading == 0 { refused = [] }
        reading += 1
    }

    /// Read off the main thread, with the spinner up: a file in iCloud Drive not on the device downloads first.
    private func addFiles(_ urls: [URL]) {
        startReading()
        Task {
            for url in urls {
                let read = await Task.detached {
                    let scoped = url.startAccessingSecurityScopedResource()
                    defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                    return Result { try Data(contentsOf: url, options: .alwaysMapped) }
                }.value
                switch read {
                case .success(let data): accept(url.lastPathComponent, UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "", data)
                case .failure(let error): refused.append("\(url.lastPathComponent): \(Problem.describe(error))")
                }
            }
            reading -= 1
        }
    }

    /// Whether ⌘V attaches what is copied rather than pasting text: an image even with text beside it, as a file
    /// copied in the Finder carries its name, and links only with no text to paste.
    fileprivate static var pastesAttachment: Bool {
        let board = UIPasteboard.general
        return board.hasImages || (board.hasURLs && !board.hasStrings)
    }

    private func checkPaste() {
        canPaste = UIPasteboard.general.hasImages || UIPasteboard.general.hasURLs
    }

    private func paste(_ items: [NSItemProvider]) {
        startReading()
        Task {
            for p in await pasted(items) {
                switch p {
                case .file(let url): addFiles([url])
                case .image(let data, let type): accept("pasted.\(type.preferredFilenameExtension ?? "png")", type.preferredMIMEType ?? "image/png", data)
                }
            }
            reading -= 1
        }
    }

    private func drop(_ providers: [NSItemProvider]) {
        startReading()
        Task {
            for p in providers {
                if let (name, mime, data) = await Self.load(p) { accept(name, mime, data) }
            }
            reading -= 1
        }
    }

    /// A dropped item's file: its name, type and bytes.
    private static func load(_ provider: NSItemProvider) async -> (String, String, Data)? {
        let suggested = provider.suggestedName
        return await withCheckedContinuation { done in
            provider.loadFileRepresentation(forTypeIdentifier: UTType.item.identifier) { url, _ in
                guard let url, let data = try? Data(contentsOf: url) else { return done.resume(returning: nil) }
                let name = suggested.map { url.pathExtension.isEmpty ? $0 : $0 + "." + url.pathExtension } ?? url.lastPathComponent
                done.resume(returning: (name, UTType(filenameExtension: url.pathExtension)?.preferredMIMEType ?? "", data))
            }
        }
    }
}

extension UIResponder {
    private static weak var found: UIResponder?

    /// What holds the keyboard now, found by sending an action to no one in particular, which goes to it.
    static var firstResponder: UIResponder? {
        found = nil
        UIApplication.shared.sendAction(#selector(captureFirstResponder), to: nil, from: nil, for: nil)
        return found
    }

    @objc private func captureFirstResponder() { UIResponder.found = self }
}

/// The thread's usage meter, reading the usage itself, which the steady thread leaves out: only it is drawn again as
/// the usage moves, not the composer around it.
private struct LiveUsageMeter: View {
    let conversation: Conversation

    var body: some View {
        if conversation.thread.hasUsage { UsageMeter(usage: conversation.thread.usage) }
    }
}

/// How full the agent's context window is, as a ring, and a rate-limit window past 90%; tapped, the numbers.
struct UsageMeter: View {
    let usage: Inaba_V1_Usage
    @State private var open = false
    @ScaledMetric private var side = 18.0

    var body: some View {
        let share = usage.size > 0 ? min(1, Double(usage.used) / Double(usage.size)) : 0
        let fullest = usage.limits.filter { $0.usedFraction >= 0.9 }.max { $0.usedFraction < $1.usedFraction }
        if usage.size > 0 || fullest != nil {
            Button { open = true } label: {
                HStack(spacing: 4) {
                    if usage.size > 0 {
                        ZStack {
                            Circle().stroke(.quaternary, lineWidth: 2.5)
                            Circle().trim(from: 0, to: share).stroke(share > 0.8 ? Color.red : .secondary, style: .init(lineWidth: 2.5, lineCap: .round)).rotationEffect(.degrees(-90))
                        }
                        .frame(width: side, height: side)
                    }
                    if let fullest {
                        Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
                        Text(verbatim: "\(Int((min(1, fullest.usedFraction) * 100).rounded()))%").font(.caption.monospacedDigit()).foregroundStyle(.red)
                    }
                }
            }
            .meterStyle(ringOnly: usage.size > 0 && fullest == nil)
            .controlSize(.small)
            .accessibilityLabel(label(share: share, fullest: fullest))
            .popover(isPresented: $open) {
                VStack(alignment: .leading, spacing: 8) {
                    if usage.size > 0 {
                        // The window as a pie: what the thread has taken of it, and what is left.
                        Chart([(0, share), (1, 1 - share)], id: \.0) { part in
                            SectorMark(angle: .value("Tokens", part.1), innerRadius: .ratio(0.6), angularInset: 1)
                                .foregroundStyle(part.0 == 1 ? AnyShapeStyle(.quaternary) : AnyShapeStyle(share > 0.8 ? Color.red : .accentColor))
                        }
                        .chartBackground { _ in
                            Text(verbatim: "\(Int((share * 100).rounded()))%").font(.title2.monospacedDigit().bold())
                        }
                        .frame(width: 140, height: 140)
                        .frame(maxWidth: .infinity)
                        .accessibilityHidden(true)
                        Text("Context \(Int((share * 100).rounded()))% full (\(usage.used.formatted(.number.notation(.compactName))) of \(usage.size.formatted(.number.notation(.compactName))) tokens)")
                    }
                    if usage.cost > 0 {
                        Text(usage.cost, format: .currency(code: usage.currency.isEmpty ? "USD" : usage.currency))
                    }
                    ForEach(usage.limits, id: \.name) { l in
                        HStack {
                            Text("\(l.name) limit \(Int((min(1, l.usedFraction) * 100).rounded()))% used").foregroundStyle(l.usedFraction >= 0.9 ? .red : .primary)
                            if l.hasResetsAt { Text("resets \(l.resetsAt.date.formatted(date: .abbreviated, time: .shortened))").foregroundStyle(.secondary) }
                        }
                    }
                }
                .font(.callout)
                .padding()
                // A sheet where the width is compact, as the system adapts a popover there.
                .presentationDetents([.medium])
            }
        }
    }

    /// What the meter shows, said: the context when its size is known, and the limit drawn in red.
    private func label(share: Double, fullest: Inaba_V1_UsageLimit?) -> Text {
        let context = Text("Context \(Int((share * 100).rounded()))% full")
        guard let l = fullest else { return context }
        let limit = Text("\(l.name) limit \(Int((min(1, l.usedFraction) * 100).rounded()))% used")
        return usage.size > 0 ? context + Text(verbatim: ", ") + limit : limit
    }
}

extension ComposerInput.Problem {
    /// Why the file named was refused, with the host's caps in it, as the composer and a new thread say it.
    func message(_ name: String) -> String {
        let mib = { (n: Int) in n >= 1 << 30 ? "\(n >> 30) GiB" : "\(n >> 20) MiB" }
        return switch self {
        case .empty: String(localized: "\(name) is empty.")
        case .tooMany: String(localized: "A message takes at most \(ComposerInput.maxAttachments) attachments; \(name) was left out.")
        case .imageTooLarge: String(localized: "\(name) is larger than \(mib(ComposerInput.maxImageBytes)), the limit for an image.")
        case .fileTooLarge: String(localized: "\(name) is larger than \(mib(ComposerInput.maxFileBytes)), the limit for a file.")
        case .totalTooLarge: String(localized: "\(name) would take the attachments past \(mib(ComposerInput.maxTotalBytes)) in total.")
        // One this build does not know yet.
        case .unspecified, .UNRECOGNIZED: String(localized: "\(name) cannot be attached: it is empty, too large, or one too many.")
        }
    }
}

private extension View {
    /// The box around the message: Liquid Glass where the system has it, a filled card before.
    /// Glass beside the options button from iOS 26, a circle around the ring alone; plain before, so the ring keeps its colours.
    @ViewBuilder func meterStyle(ringOnly: Bool) -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            buttonStyle(.glass).buttonBorderShape(ringOnly ? .circle : .capsule)
        } else {
            buttonStyle(.plain)
        }
    }

    @ViewBuilder func composerBox() -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            glassEffect(.regular.interactive(), in: .rect(cornerRadius: 22))
        } else {
            background(.background.secondary, in: .rect(cornerRadius: 16))
                .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(.quaternary))
        }
    }
}

/// The camera, for a photo to attach: SwiftUI has none of its own.
private struct CameraPicker: UIViewControllerRepresentable {
    let took: (UIImage) -> Void
    @Environment(\.dismiss) private var dismiss

    func makeUIViewController(context: Context) -> UIImagePickerController {
        let picker = UIImagePickerController()
        picker.sourceType = .camera
        picker.delegate = context.coordinator
        return picker
    }

    func updateUIViewController(_ picker: UIImagePickerController, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    final class Coordinator: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
        let parent: CameraPicker
        init(_ parent: CameraPicker) { self.parent = parent }

        func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            if let image = info[.originalImage] as? UIImage { parent.took(image) }
            parent.dismiss()
        }

        func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { parent.dismiss() }
    }
}

/// The composer's alert and its two questions on stopping, out of its body, which took the type checker most of a
/// second with them inside.
private struct StopDialogs: ViewModifier {
    let composer: Composer

    func body(content: Content) -> some View {
        content
    .alert("Message Too Long", isPresented: composer.$tooLong) {
        Button("OK", role: .cancel) {}
    } message: {
        Text("The message is longer than \(ComposerInput.maxPromptChars) characters. Shorten it or attach the text as a file with @.")
    }
    .confirmationDialog("The agent has not stopped yet.", isPresented: composer.$forcing, titleVisibility: .visible) {
        Button("Force Stop", role: .destructive) { composer.stop(force: true) }
    } message: {
        Text("Force stopping ends its process; the conversation is kept.")
    }
    .confirmationDialog("Stop the background work too?", isPresented: composer.$asking, titleVisibility: .visible) {
        if composer.conversation.busy {
            Button("Stop Turn Only") { composer.stop(force: false) }
            Button("Stop Turn and Background Work", role: .destructive) { composer.stop(force: false, background: true) }
        } else {
            Button("Stop All Background Work", role: .destructive) { composer.stop(force: false, background: true) }
        }
    } message: {
        Text(composer.stopQuestion)
    }
    }
}

private extension View {
    /// The paste the message box cannot do itself, an image's, as a destination: iOS 27's, before which ⌘V's key
    /// press alone attaches one.
    /// Built only by Xcode 27's compiler and later: the iOS 26 SDK, which CI's Xcode 26 has, does not have it on iOS.
    @ViewBuilder func attachingPastes(_ paste: @escaping () -> Void) -> some View {
        #if compiler(>=6.4)
        if #available(iOS 27.0, macCatalyst 27.0, *) {
            pasteDestination(for: Data.self) { _ in paste() } validator: { items in Composer.pastesAttachment ? items : [] }
        } else {
            self
        }
        #else
        self
        #endif
    }
}
