import InabaAPI
import SwiftUI
import WatchKit

/// One thread on the watch: its last turns as text, followed live while on screen, and what can be done from the
/// wrist: reply, answer a permission request or a form of one choice, stop the turn, and take the driver seat.
struct ThreadScreen: View {
    @Environment(\.dismiss) private var dismiss
    let inaba: Inaba
    let item: WatchThread
    @State private var thread: Inaba_V1_Thread
    @State private var log = ThreadLog()
    @State private var seat: Seat?
    @State private var me: Inaba_V1_User?
    @State private var busy = false
    /// The thread's menu, from the ellipsis button.
    @State private var more = false
    /// The thread's own snooze, read as the menu opens; nil while unknown or not muted.
    @State private var muted: Muted?
    /// Asking before the thread is ended.
    @State private var ending = false
    /// What is sent with one tap, from the plus button beside the reply field.
    @State private var suggesting = false
    @State private var problem: String?
    /// Why the thread is not followed now, while it tries again: what is shown may be out of date.
    @State private var streamError: String?
    /// The end of the thread is on screen, so it is kept there as the turn goes on; scrolled up, it stays put.
    @State private var atEnd = true
    /// The log's first message, the whole of it, is in: until then a spinner.
    @State private var loaded = false
    /// The host's inaba is too old to send the conversation (it has no SubscribeLog).
    @State private var outdated = false
    /// This watch on the thread, as presence tells clients apart; one for the app's life, as a web tab keeps one.
    private static let client = "watch-" + UUID().uuidString

    /// How many events the log begins with: the last turns, back to where the turn they are in began.
    private static let tail: UInt32 = 60

    init(inaba: Inaba, item: WatchThread) {
        (self.inaba, self.item) = (inaba, item)
        _thread = State(initialValue: item.thread)
    }

    private var threads: Inaba_V1_ThreadServiceClient { inaba.host(item.host.id).threads }
    /// This watch drives: replying and acting need the seat, as on the iPhone; without it, the thread is watched.
    private var driving: Bool { seat?.mine == true }
    private var loading: Bool { !loaded && streamError == nil }

    var body: some View {
        // A conversation as Messages shows one: what was sent on the right in blue, the agent's answers
        // on the left in gray, newest at the bottom, with replying under it.
        Group {
            if outdated {
                Text("Update inaba on this host to see the conversation.").foregroundStyle(.secondary).multilineTextAlignment(.center)
            } else if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                conversation
            }
        }
        .navigationTitle(thread.title.isEmpty ? Text("New thread") : Text(verbatim: thread.title))
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("More", systemImage: "ellipsis") { more = true }
            }
        }
        // watchOS has no Menu: the thread's menu is a list on a sheet, as Mail's and Messages' are on the watch.
        .sheet(isPresented: $more) { menu }
        .sheet(isPresented: $suggesting) { suggestions }
        .task { await follow() }
        .task { await holdSeat() }
        .alert(Text(problem ?? ""), isPresented: Binding(get: { problem != nil }, set: { if !$0 { problem = nil } })) {}
    }

    private var conversation: some View {
        ScrollViewReader { scroller in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 6) {
                    // Where it is, as Messages says how a conversation is carried.
                    VStack(spacing: 0) {
                        Text(verbatim: item.host.name).font(.caption2.weight(.medium))
                        // The watch has no libinaba, so no direct connection: every call goes through the server.
                        Text("Going through the server").font(.caption2)
                    }
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity)
                    if let streamError {
                        Label { Text(verbatim: streamError) } icon: { Image(systemName: "exclamationmark.triangle.fill") }
                            .font(.footnote).foregroundStyle(.orange)
                    }
                    let blocks = shown
                    ForEach(Array(blocks.enumerated()), id: \.offset) { i, block in
                        if let at = sentAt(blocks, i) {
                            (Calendar.current.isDateInToday(at) ? Text("Today \(at.formatted(date: .omitted, time: .shortened))") : Text(verbatim: at.formatted(date: .abbreviated, time: .shortened)))
                                .font(.caption2).foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity)
                                .padding(.top, 4)
                        }
                        BlockView(block: block, watching: !driving || busy, answer: answer)
                    }
                    // Where the reply is written, why it cannot be and how to take the seat, so it is seen at the end.
                    Group {
                        if let seat, !seat.mine { seatBanner(seat) } else { replyBar }
                    }
                    .padding(.top, 6)
                    .id("end")
                    .onAppear { atEnd = true }
                    .onDisappear { atEnd = false }
                    // Under the reply, as Messages has them: scrolled to past it.
                    if driving, !suggested.isEmpty { suggestionList }
                    // What waits for the running turn, below the suggestions, seen whoever drives.
                    if !thread.queue.isEmpty { queueList }
                }
            }
            // Opened at the reply, with the suggestions below it off screen.
            .onAppear { scroller.scrollTo("end", anchor: .bottom) }
            .onChange(of: log.lastSeq) { if atEnd { scroller.scrollTo("end", anchor: .bottom) } }
        }
    }

    /// Writing a reply, as at the foot of a conversation in Messages: a plus for replies sent with a tap, and a field
    /// of the same height beside it, both in glass. Only the seat's driver writes.
    private var replyBar: some View {
        HStack(spacing: 6) {
            Button { suggesting = true } label: {
                Image(systemName: "plus").font(.body.weight(.semibold))
                    .frame(width: Self.bar, height: Self.bar)
                    .contentShape(.circle)
            }
            .accessibilityLabel(Text("Suggestions"))
            .barGlass(in: .circle)
            .disabled(suggested.isEmpty)
            TextFieldLink(prompt: Text("Reply")) {
                Text("Reply").foregroundStyle(.secondary)
                    .padding(.horizontal, 12)
                    .frame(maxWidth: .infinity, minHeight: Self.bar, alignment: .leading)
                    .contentShape(.capsule)
            } onSubmit: { send($0) }
            .barGlass(in: .capsule)
        }
        .buttonStyle(.plain)
        .disabled(!driving || busy)
        .opacity(!driving || busy ? 0.5 : 1)
    }

    /// The reply bar's height, the plus's and the field's alike.
    private static let bar: CGFloat = 32

    /// The thread's menu, as the iPhone's: the turn, the agent's options, then the thread itself.
    private var menu: some View {
        NavigationStack {
            List {
                if thread.isWorking || takeable != nil {
                    Section {
                        // Stop stops the turn only, as no question fits here; the background work has a button of its own.
                        if thread.status != .idle {
                            Button("Stop", systemImage: "stop.fill", role: .destructive) {
                                more = false
                                act { _ = try await threads.interrupt(request: .with { $0.threadID = thread.id }).value() }
                            }
                            .disabled(!driving || busy)
                        }
                        if !thread.backgroundTasks.isEmpty {
                            Button("Stop Background Work", systemImage: "xmark.octagon", role: .destructive) {
                                more = false
                                act { _ = try await threads.interrupt(request: .with { ($0.threadID, $0.background) = (thread.id, true) }).value() }
                            }
                            .disabled(!driving || busy)
                        }
                        if let takeable {
                            Button(takeable.taken ? "Take Over" : "Take Control", systemImage: "hand.raised") {
                                more = false
                                takeSeat()
                            }
                        }
                    }
                }
                if !thread.options.isEmpty {
                    Section {
                        ForEach(thread.options, id: \.id) { option($0) }
                    }
                    .disabled(!driving || busy)
                }
                Section {
                    Button(thread.isPinned ? "Unpin" : "Pin to Top", systemImage: thread.isPinned ? "pin.slash" : "pin") {
                        let on = !thread.isPinned
                        update { $0.pinned = on }
                    }
                    TextFieldLink(prompt: Text("Title")) { Label("Rename", systemImage: "pencil") } onSubmit: { title in
                        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
                        if !title.isEmpty { update { $0.title = title } }
                    }
                    if muted != nil {
                        Button("Unmute", systemImage: "bell") {
                            more = false
                            act { _ = try await inaba.notifications.clearSnooze(request: .with { ($0.hostID, $0.kind, $0.targetID) = (item.host.id, .thread, thread.id) }).value() }
                        }
                    } else {
                        NavigationLink {
                            List {
                                ForEach(Self.mutes, id: \.0) { preset, label in
                                    Button(label) { mute(preset) }
                                }
                            }
                            .navigationTitle(Text("Mute"))
                        } label: {
                            Label("Mute", systemImage: "bell.slash")
                        }
                    }
                    if thread.mode == .structured, !thread.nativeSessionID.isEmpty {
                        // What was said in the agent's session elsewhere, as its CLI resumed in another terminal, brought in.
                        Button("Bring In from Agent's Session", systemImage: "clock.arrow.circlepath") {
                            more = false
                            act { thread = try await threads.catchUp(request: .with { $0.threadID = thread.id }).value() }
                        }
                        .disabled(!driving || thread.isWorking)
                    }
                    Button(thread.isArchived ? "Unarchive" : "Archive", systemImage: thread.isArchived ? "tray.and.arrow.up" : "archivebox") {
                        let on = !thread.isArchived
                        update { $0.archived = on }
                    }
                }
                .disabled(busy)
                Section {
                    Button("End Thread…", systemImage: "trash", role: .destructive) { ending = true }
                        .disabled(busy)
                }
            }
            .navigationTitle(thread.title.isEmpty ? Text("New thread") : Text(verbatim: thread.title))
        }
        .task {
            let r = try? await inaba.notifications.listSnoozes(request: .with { $0.hostID = item.host.id }).value()
            muted = r.flatMap { Snoozes($0.snoozes).thread(thread.id) }
        }
        .confirmationDialog(Text("End Thread"), isPresented: $ending, titleVisibility: .visible) {
            Button("End Thread", role: .destructive) {
                more = false
                act {
                    _ = try await threads.deleteThread(request: .with { $0.threadID = thread.id }).value()
                    dismiss()
                }
            }
            Button("Keep It", role: .cancel) {}
        } message: {
            Text("Its process is stopped and the thread is removed from this host. Files it changed stay as they are.")
        }
    }

    /// The mute presets, as the iPhone's Mute menu has them.
    private static let mutes: [(SnoozePreset, LocalizedStringKey)] = [
        (.hour, "For 1 Hour"), (.tomorrow, "Until Tomorrow 9:00"), (.week, "For 1 Week"), (.forever, "Until I Unmute"),
    ]

    /// One of the agent's options: a switch, or its choices on a page of their own, as watchOS pickers are.
    @ViewBuilder private func option(_ o: Inaba_V1_SessionOption) -> some View {
        let set = { (value: String) in act { thread = try await threads.setOption(request: .with { ($0.threadID, $0.optionID, $0.value) = (thread.id, o.id, value) }).value() } }
        if o.boolean {
            Toggle(o.name, isOn: Binding(get: { o.value == "true" }, set: { set($0 ? "true" : "false") }))
        } else {
            Picker(o.name, selection: Binding(get: { o.value }, set: set)) {
                ForEach(o.choices, id: \.value) { c in Text(verbatim: c.name.isEmpty ? c.value : c.name).tag(c.value) }
            }
        }
    }

    /// The seat this watch may take, when another client has it or no one does.
    private var takeable: Seat? {
        guard let seat, !seat.mine, seat.mayTake(takesSeats: item.host.takesSeats || me?.admin == true) else { return nil }
        return seat
    }

    private func update(_ change: @escaping (inout Inaba_V1_UpdateThreadRequest) -> Void) {
        act {
            var req = Inaba_V1_UpdateThreadRequest()
            req.threadID = thread.id
            change(&req)
            thread = try await threads.updateThread(request: req).value()
        }
    }

    private func mute(_ preset: SnoozePreset) {
        more = false
        var s = Inaba_V1_Snooze()
        (s.hostID, s.kind, s.targetID) = (item.host.id, .thread, thread.id)
        if let until = preset.until() { s.until = .init(date: until) }
        act { _ = try await inaba.notifications.setSnooze(request: s).value() }
    }

    /// Replies sent with one tap: what the agent predicts is sent next, while it is idle; nothing made up beside it.
    private var suggested: [String] {
        thread.isWorking ? [] : log.suggestions ?? []
    }

    /// The suggestions under the reply bar.
    private var suggestionList: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Suggestions").font(.footnote).foregroundStyle(.secondary).padding(.leading, 8).padding(.top, 10)
            ForEach(suggested, id: \.self) { text in
                // Drawn here: the system's button stops short of the edge, where Messages' rows reach it.
                Button { send(text) } label: {
                    Text(verbatim: text).lineLimit(3)
                        .padding(.horizontal, 14).padding(.vertical, 12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(Color(white: 0.2), in: .rect(cornerRadius: 20))
                        .contentShape(.rect(cornerRadius: 20))
                }
                .buttonStyle(.plain)
            }
            .disabled(busy)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The messages waiting for the running turn, as the iPhone's queue shows them; acted on there.
    private var queueList: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Queued messages").font(.footnote).foregroundStyle(.secondary).padding(.leading, 8).padding(.top, 10)
            ForEach(thread.queue, id: \.id) { q in
                HStack(spacing: 6) {
                    Group {
                        if q.resume { Text("inaba was restarted. Restarting the thread…") } else { Text(verbatim: q.text) }
                    }
                    .lineLimit(3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if !q.attachments.isEmpty { Image(systemName: "paperclip").accessibilityLabel(Text("Has attachments")) }
                }
                .foregroundStyle(.secondary)
                .padding(.horizontal, 14).padding(.vertical, 12)
                .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(.quaternary))
            }
            if thread.queuePaused {
                Text("The queue is paused.").font(.footnote).foregroundStyle(.secondary).padding(.leading, 8)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// The same, from the plus.
    private var suggestions: some View {
        List {
            Section("Suggestions") {
                ForEach(suggested, id: \.self) { text in
                    Button(text) {
                        suggesting = false
                        send(text)
                    }
                }
            }
        }
    }

    private func send(_ text: String) {
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        act { _ = try await threads.startTurn(request: .with { ($0.threadID, $0.text) = (thread.id, text) }).value() }
    }

    /// When the message at i was sent, said over it when it is the first shown or came a quarter of an hour after the
    /// one before, as Messages dates a conversation's parts.
    private func sentAt(_ blocks: [ThreadLog.Block], _ i: Int) -> Date? {
        let sent = { (b: ThreadLog.Block) -> Date? in if case .item(.user(let u)) = b { u.at } else { nil } }
        guard let at = sent(blocks[i]) else { return nil }
        guard let before = blocks[..<i].lazy.compactMap(sent).last else { return at }
        return at.timeIntervalSince(before) >= 15 * 60 ? at : nil
    }

    /// The last of what the thread view shows: a turn's steps as one line, its answer, and questions in full.
    private var shown: [ThreadLog.Block] {
        var blocks = log.blocks.map(\.block)
        // What was read can begin inside a turn, one long with commands alone, before its start: its steps are loose
        // there, which showed nothing at all. They are its line too, working while nothing follows and the thread is.
        let loose = blocks.prefix { if case .item(let i) = $0 { ThreadLog.isWork(i) } else { false } }
        if !loose.isEmpty {
            let work = loose.compactMap { if case .item(let i) = $0 { i } else { nil } }
            let going = loose.count == blocks.count && thread.status != .idle
            blocks.replaceSubrange(0..<loose.count, with: [.work(turn: .init(seq: 0, startedAt: .distantPast, endedAt: going ? nil : .now), work: work)])
        }
        return blocks.filter {
            switch $0 {
            case .work: true
            case .item(let i):
                switch i {
                case .user, .assistant, .error, .permission, .form: true
                default: false
                }
            }
        }.suffix(20)
    }

    private func seatBanner(_ seat: Seat) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            // Literal Texts each, so each is looked up in the catalog; a ternary of them would make one String.
            // Side by side, centred, as the iPhone's banner: a Label would hold the eye to the first line.
            HStack {
                Image(systemName: "eye")
                if !seat.taken { Text("No one is in control. You're watching.") }
                else if seat.byAnotherUser { Text("In use by another user.") }
                else { Text("In use in another tab or app.") }
            }
            .font(.footnote)
            if takeable != nil {
                // The reply bar's glass and height, across the screen as the reply bar: a bordered button is twice as tall here.
                Button(action: takeSeat) {
                    Text(seat.taken ? "Take Over" : "Take Control").font(.footnote.weight(.semibold))
                        .padding(.horizontal, 12)
                        .frame(maxWidth: .infinity, minHeight: Self.bar)
                        .contentShape(.capsule)
                }
                .buttonStyle(.plain)
                .barGlass(in: .capsule)
            }
        }
    }

    // MARK: Acting

    private func takeSeat() {
        Task {
            await beat(take: true)
            if self.seat?.mine != true { problem = String(localized: "Couldn't take control; someone else has it.") }
        }
    }

    private func answer(_ requestID: String, _ optionID: String, _ content: Google_Protobuf_Struct?) {
        act {
            _ = try await threads.respond(request: .with {
                ($0.threadID, $0.requestID, $0.optionID) = (thread.id, requestID, optionID)
                if let content { $0.content = content }
            }).value()
        }
    }

    /// One call at a time; what it changes comes back on the stream. A refusal is said.
    private func act(_ call: @escaping () async throws -> Void) {
        busy = true
        Task {
            defer { busy = false }
            do {
                try await call()
                WKInterfaceDevice.current().play(.success)
            } catch {
                problem = error.localizedDescription
            }
        }
    }

    // MARK: The stream

    /// Follows the thread's log while on screen, the host folding it (SubscribeLog), opening it again over the same
    /// stretch whenever the stream breaks. The thread comes with it, whenever it changes.
    private func follow() async {
        var wait = 1.0
        while !Task.isCancelled {
            let stream = threads.subscribeLog()
            var first = true
            do {
                try stream.send(log.subscription(thread.id, tail: Self.tail))
                for await result in stream.results() {
                    switch result {
                    case .message(let res):
                        (wait, streamError, first) = (1, nil, false)
                        log.apply(res.log)
                        if res.hasThread { thread = res.thread }
                        loaded = true
                    case .complete(let code, let error, _):
                        // Not a failure to try again: the host has to be updated first. Through the server, which
                        // the watch always goes by, an older host's refusal comes as .unknown, which the host is asked about.
                        var tooOld = code == .unimplemented
                        if code == .unknown, first { tooOld = await inaba.host(item.host.id).lacksSubscribeLog() }
                        if tooOld {
                            outdated = true
                            return
                        }
                        if code != .ok { streamError = error?.localizedDescription ?? String(localized: "The connection to the host was lost.") }
                    case .headers:
                        break
                    }
                }
            } catch {
                streamError = error.localizedDescription
            }
            stream.cancel()
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
    }

    // MARK: The driver seat

    /// Says the watch is on the thread every few seconds while it is on screen, as a web tab does, and leaves when it
    /// is not; a free seat no one else is on, it takes.
    private func holdSeat() async {
        me = try? await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest()).value()
        while !Task.isCancelled {
            await beat()
            try? await Task.sleep(for: .seconds(10))
        }
        let (presence, host) = (inaba.presence, item.host.id)
        Task { _ = try? await presence.heartbeat(request: .with { ($0.clientID, $0.hostID) = (Self.client, host) }).value() }
    }

    private func beat(take: Bool = false) async {
        var req = Inaba_V1_HeartbeatRequest()
        (req.clientID, req.hostID, req.threadID) = (Self.client, item.host.id, thread.id)
        if take { (req.take, req.from) = (true, seat?.driver ?? "") }
        guard var r = try? await inaba.presence.heartbeat(request: req).value() else { return }
        if !take, r.driver.isEmpty, r.clients.isEmpty {
            req.take = true
            if let taken = try? await inaba.presence.heartbeat(request: req).value() { r = taken }
        }
        seat = Seat(r, client: Self.client, thread: thread.id, me: me?.id)
    }
}

/// One block of the thread: a message, a turn's steps as a line, an error, or a question to answer.
private struct BlockView: View {
    let block: ThreadLog.Block
    let watching: Bool
    let answer: (String, String, Google_Protobuf_Struct?) -> Void

    var body: some View {
        switch block {
        case .work(let turn, let work):
            Group {
                if turn.endedAt == nil {
                    Label { Text("Working…") } icon: { ProgressView().controlSize(.mini) }
                } else {
                    Text("\(work.count) steps")
                }
            }
            .font(.caption2).foregroundStyle(.secondary)
            .frame(maxWidth: .infinity)
        case .item(let item):
            switch item {
            case .user(let u):
                Bubble(mine: true) { Text(verbatim: u.text) }
            case .assistant(let text, _, _):
                Bubble(mine: false) { Text(markdown(text)) }
            case .error(let text, _):
                Bubble(mine: false) {
                    Label { Text(verbatim: text) } icon: { Image(systemName: "exclamationmark.circle.fill") }.foregroundStyle(.red).font(.footnote)
                }
            case .permission(let p):
                Bubble(mine: false) { PermissionView(permission: p, watching: watching) { answer(p.requestID, $0, nil) } }
            case .form(let f):
                Bubble(mine: false) { FormView(form: f, watching: watching, answer: answer) }
            default:
                EmptyView()
            }
        }
    }

    private func markdown(_ text: String) -> AttributedString {
        (try? AttributedString(markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(text)
    }
}

/// A message's bubble: one's own on the right in blue, the agent's on the left in gray, as in Messages.
private struct Bubble<Content: View>: View {
    let mine: Bool
    @ViewBuilder let content: Content

    var body: some View {
        content
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .foregroundStyle(mine ? .white : .primary)
            .padding(mine ? .trailing : .leading, BubbleShape.tail)
            .background(mine ? Color.blue : Color(white: 0.2), in: BubbleShape(mine: mine))
            .padding(mine ? .leading : .trailing, 16)
            .frame(maxWidth: .infinity, alignment: mine ? .trailing : .leading)
    }
}

/// What the agent asks leave to do, with its options as buttons; once answered, what was picked.
private struct PermissionView: View {
    let permission: ThreadLog.Permission
    let watching: Bool
    let pick: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: permission.title).font(.footnote.weight(.medium))
            if let answer = permission.answer {
                Text(verbatim: permission.options.first { $0.id == answer }?.name ?? answer).font(.footnote).foregroundStyle(.secondary)
            } else {
                ForEach(permission.options, id: \.id) { o in
                    if o.kind.hasPrefix("allow") {
                        Button(o.name) { pick(o.id) }.buttonStyle(.borderedProminent)
                    } else {
                        Button(o.name, role: o.kind.hasPrefix("reject") ? .destructive : nil) { pick(o.id) }
                    }
                }
                .disabled(watching)
            }
        }
    }
}

/// A form the agent asks to fill in: one of a single choice is answered with a tap here, any other on a sheet of its
/// fields, as the iPhone's FormSheet; one that opens a web page, on the iPhone. Once answered, what was answered.
private struct FormView: View {
    let form: ThreadLog.Form
    let watching: Bool
    let answer: (String, String, Google_Protobuf_Struct?) -> Void
    @State private var filling = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(verbatim: form.message).font(.footnote.weight(.medium))
            if let a = form.answer {
                answered(a)
            } else if form.url != nil {
                Text("Answer on your iPhone.").font(.footnote).foregroundStyle(.secondary)
            } else if let field = oneChoice {
                ForEach(field.choices ?? [], id: \.value) { c in
                    Button(c.title) {
                        answer(form.requestID, "accept", FormSchema.content([field], [field.key: .text(c.value)]))
                    }
                }
                .disabled(watching)
                Button("Skip") { answer(form.requestID, "decline", nil) }.disabled(watching)
            } else {
                Button("Answer…") { filling = true }.buttonStyle(.borderedProminent).tint(.blue).disabled(watching)
                Button("Skip") { answer(form.requestID, "decline", nil) }.disabled(watching)
            }
        }
        .sheet(isPresented: $filling) {
            FormSheet(form: form) { answer(form.requestID, "accept", $0) }
        }
    }

    @ViewBuilder private func answered(_ a: String) -> some View {
        if a == "accept" {
            let pairs = form.pairs
            if pairs.isEmpty {
                Text("Answered").font(.footnote).foregroundStyle(.secondary)
            } else {
                ForEach(Array(pairs.enumerated()), id: \.offset) { _, p in
                    VStack(alignment: .leading, spacing: 1) {
                        if pairs.count > 1 { Text(verbatim: p.question).font(.caption2).foregroundStyle(.secondary) }
                        Text(verbatim: p.answer).font(.footnote)
                    }
                }
            }
        } else {
            Text(a == "decline" ? "skipped" : "cancelled").font(.footnote).foregroundStyle(.secondary)
        }
    }

    /// The form's one field, when it is a single choice: answered with a tap, no sheet.
    private var oneChoice: FormSchema.Field? {
        let fields = form.fields
        guard fields.count == 1, let f = fields.first, !f.multiple, f.choices?.isEmpty == false else { return nil }
        return f
    }
}

/// A form's fields on the watch, from the agent's schema as the iPhone's FormSheet reads it: picks, several picks,
/// switches, text and numbers (written or dictated), then Submit.
private struct FormSheet: View {
    @Environment(\.dismiss) private var dismiss
    let form: ThreadLog.Form
    let submit: (Google_Protobuf_Struct) -> Void
    @State private var answers: [String: FormSchema.Answer] = [:]

    var body: some View {
        let fields = form.fields
        NavigationStack {
            List {
                if !form.message.isEmpty { Section { Text(verbatim: form.message).font(.footnote) } }
                ForEach(fields) { f in field(f) }
                Section {
                    Button("Submit") {
                        submit(FormSchema.content(fields, answers))
                        dismiss()
                    }
                    .foregroundStyle(.blue)
                }
            }
            .navigationTitle("Questions")
        }
    }

    @ViewBuilder private func field(_ f: FormSchema.Field) -> some View {
        if let choices = f.choices {
            Section {
                ForEach(choices, id: \.value) { c in
                    let picked = f.multiple ? picks(f.key) : [text(f.key)]
                    Button {
                        if f.multiple {
                            answers[f.key] = .picks(picked.contains(c.value) ? picked.filter { $0 != c.value } : picked + [c.value])
                        } else {
                            answers[f.key] = .text(c.value)
                        }
                    } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: c.title)
                                if let d = c.description { Text(verbatim: d).font(.caption2).foregroundStyle(.secondary) }
                            }
                            Spacer(minLength: 4)
                            if picked.contains(c.value) { Image(systemName: "checkmark").foregroundStyle(.blue) }
                        }
                    }
                    .accessibilityAddTraits(picked.contains(c.value) ? .isSelected : [])
                }
            } header: {
                Text(verbatim: f.label)
            } footer: {
                if let d = f.description { Text(verbatim: d) }
            }
        } else if f.type == "boolean" {
            Toggle(isOn: Binding(get: { if case .flag(let b) = answers[f.key] { b } else { false } }, set: { answers[f.key] = .flag($0) })) {
                Text(verbatim: f.label)
            }
        } else {
            Section {
                TextField(text: Binding(get: { text(f.key) }, set: { answers[f.key] = .text($0) }), prompt: f.description.map { Text(verbatim: $0) }) {
                    Text(verbatim: f.label)
                }
            } header: {
                Text(verbatim: f.label)
            }
        }
    }

    private func text(_ key: String) -> String { if case .text(let s) = answers[key] { s } else { "" } }
    private func picks(_ key: String) -> [String] { if case .picks(let l) = answers[key] { l } else { [] } }
}

extension View {
    /// Liquid Glass where watchOS has it (26), a fill before.
    @ViewBuilder func barGlass(in shape: some Shape) -> some View {
        if #available(watchOS 26.0, *) { glassEffect(.regular.interactive(), in: shape) } else { background(.quaternary, in: shape) }
    }
}

/// A Messages bubble: rounded, with a tail at its foot on the sender's side.
private struct BubbleShape: Shape {
    let mine: Bool
    /// How far the tail reaches past the bubble.
    static let tail: CGFloat = 5

    func path(in rect: CGRect) -> Path {
        let body = CGRect(x: rect.minX + (mine ? 0 : Self.tail), y: rect.minY, width: rect.width - Self.tail, height: rect.height)
        let r = min(16, body.height / 2)
        // The corner the tail leaves from is tight, so the tail grows out of the side.
        let p = Path(roundedRect: body, cornerRadii: mine
            ? .init(topLeading: r, bottomLeading: r, bottomTrailing: 4, topTrailing: r)
            : .init(topLeading: r, bottomLeading: 4, bottomTrailing: r, topTrailing: r), style: .continuous)
        let side = mine ? body.maxX : body.minX
        let out: CGFloat = mine ? 1 : -1
        var t = Path()
        t.move(to: CGPoint(x: side, y: body.maxY - 12))
        t.addQuadCurve(to: CGPoint(x: side + out * Self.tail, y: body.maxY), control: CGPoint(x: side, y: body.maxY - 3))
        t.addQuadCurve(to: CGPoint(x: side - out * 9, y: body.maxY - 2), control: CGPoint(x: side - out * 3, y: body.maxY + 1))
        t.addLine(to: CGPoint(x: side - out * 9, y: body.maxY - 12))
        t.closeSubpath()
        return p.union(t)
    }
}
