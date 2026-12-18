import InabaAPI
import SwiftUI
import UIKit

/// One item of the conversation as it stands on its own.
struct ItemRow: View {
    let item: ThreadLog.Item
    var inWorkLog = false

    var body: some View {
        switch item {
        case .user(let u): UserBubble(user: u)
        case .assistant(let text, let at, let seq):
            if inWorkLog { MarkdownText(text: text) } else { AnswerView(text: text, at: at, seq: seq) }
        case .thought(let text, _): ThoughtRow(text: text)
        case .error(let text, _):
            StepRow(symbol: "exclamationmark.circle", tint: .red) {
                Text("The turn failed.").bold() + Text(verbatim: " ") + Text(verbatim: text)
            }
        case .note(let note): NoteRow(note: note)
        case .restarted:
            Label("inaba was restarted. Restarting the thread…", systemImage: "arrow.clockwise.circle")
                .font(.caption)
                .foregroundStyle(.secondary)
                .frame(maxWidth: .infinity)
        case .notice(let severity, let title, let description, let sentTo):
            StepRow(symbol: severity == "error" ? "exclamationmark.circle" : severity == "warning" ? "exclamationmark.triangle" : "info.circle",
                    tint: severity == "error" ? .red : severity == "warning" ? .orange : .secondary) {
                (sentTo.flatMap(sentByAgent) ?? Text(verbatim: title)).bold() + Text(verbatim: description.isEmpty ? "" : " " + description)
            }
        case .compaction(let c): CompactionRow(compaction: c)
        case .tool(let t): CallRow(tool: t)
        case .permission(let p): PermissionCard(permission: p)
        case .form(let f): FormCard(form: f)
        case .changes(let c): ChangesRow(changes: c)
        case .plan(let p): PlanCard(plan: p)
        case .raw(let method, let json):
            DisclosureGroup {
                Text(verbatim: json).font(.caption.monospaced()).textSelection(.enabled)
            } label: {
                Text(verbatim: method).font(.caption.monospaced())
            }
            .foregroundStyle(.secondary)
        case .turn, .unknown:
            EmptyView()
        }
    }
}

/// Where the thread's agent sent something, in the reader's words; nil for one a person sent, which says it in its
/// title (sentByAgent in ConversationRows.kt, SentNote in Thread.tsx).
private func sentByAgent(_ to: Inaba_V1_SentTo) -> Text? {
    guard to.byAgent else { return nil }
    let thread = to.threadTitle.isEmpty ? String(localized: "New Thread") : to.threadTitle
    switch (to.messageOnly, to.hostName.isEmpty) {
    case (true, false): return Text("Your agent sent a message to \(thread) on \(to.hostName)")
    case (true, true): return Text("Your agent sent a message to \(thread)")
    case (false, false): return Text("Your agent handed its work to \(thread) on \(to.hostName)")
    case (false, true): return Text("Your agent handed its work to \(thread)")
    }
}

/// The agent compacting its context: under way, or how it went, with the summary it left to unfold.
struct CompactionRow: View {
    let compaction: ThreadLog.Compaction

    private var label: Text {
        switch compaction.status {
        case "in_progress": Text("Compacting the conversation…")
        case "completed": Text("Conversation compacted")
        case "failed" where compaction.error.isEmpty: Text("Could not compact the conversation")
        case "failed": Text("Could not compact the conversation: \(compaction.error)")
        default: Text("Compaction stopped")
        }
    }

    var body: some View {
        if compaction.status == "in_progress" {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                label.frame(maxWidth: .infinity, alignment: .leading)
            }
            .font(.subheadline)
            .foregroundStyle(.secondary)
        } else if compaction.summary.isEmpty {
            StepRow(symbol: "arrow.down.right.and.arrow.up.left", tint: compaction.status == "failed" ? .red : .secondary) { label }
        } else {
            DisclosureGroup {
                MarkdownText(text: compaction.summary)
            } label: {
                StepRow(symbol: "arrow.down.right.and.arrow.up.left") { label }
            }
        }
    }
}

/// A small symbol and what happened, in the work log's quiet style.
struct StepRow<Content: View>: View {
    let symbol: String
    var tint: Color = .secondary
    @ViewBuilder let content: Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: symbol).foregroundStyle(tint).imageScale(.small).accessibilityHidden(true)
            content.frame(maxWidth: .infinity, alignment: .leading)
        }
        .font(.subheadline)
        .foregroundStyle(tint == .secondary ? Color.secondary : tint)
    }
}

/// A person's message: right-aligned, with what it attached above it.
struct UserBubble: View {
    @Environment(\.watching) private var watching
    @Environment(Conversation.self) private var conversation
    @Environment(\.findQuery) private var find
    let user: ThreadLog.User
    @State private var rewinding = false

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            if !user.attachments.isEmpty {
                AttachmentStrip(attachments: user.attachments, seq: user.seq)
            }
            if !user.text.isEmpty {
                Text(plain(user.text, find: find))
                    .padding(.horizontal, 14)
                    .padding(.vertical, 9)
                    .background(.fill.tertiary, in: .rect(cornerRadius: 18))
            }
            // Another thread's agent sent it, through inaba, on someone's behalf.
            if let f = user.from {
                Text("From \(f.threadTitle.isEmpty ? String(localized: "New Thread") : f.threadTitle) on \(f.hostName.isEmpty ? f.hostID : f.hostName), for \(f.userName.isEmpty ? f.userID : f.userName)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 40)
        .contextMenu {
            Text(user.at, format: .dateTime)
            Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = user.text }
            // Only between turns: a running turn cannot be taken back.
            if !conversation.busy, !watching {
                Button("Rewind to Here", systemImage: "arrow.uturn.backward", role: .destructive) { rewinding = true }
            }
        }
        .confirmationDialog("Rewind to before this message?", isPresented: $rewinding, titleVisibility: .visible) {
            Button("Rewind Conversation", role: .destructive) { Task { await conversation.rewind(to: user.seq, restoreFiles: false) } }
            if conversation.thread.worktree {
                Button("Rewind and Restore Files", role: .destructive) { Task { await conversation.rewind(to: user.seq, restoreFiles: true) } }
            }
        } message: {
            if conversation.thread.worktree {
                Text("This message and everything after it are taken back, and the message returns to the box for editing. You can also put this thread's files back as they were before it.")
            } else {
                Text("This message and everything after it are taken back, and the message returns to the box for editing. Files are not changed.")
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text("You: \(user.text)"))
        .accessibilityValue(Text(user.at, format: .dateTime.hour().minute()))
    }
}

/// The agent's answer to a turn, with what can be done with it.
struct AnswerView: View {
    @Environment(Conversation.self) private var conversation
    let text: String
    let at: Date
    let seq: UInt64
    @State private var selecting = false

    var body: some View {
        MarkdownText(text: text)
            .contentShape(.rect)
            .contextMenu {
                Text(at, format: .dateTime)
                Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = text }
                Button("Select Text", systemImage: "selection.pin.in.out") { selecting = true }
                Button("Quote", systemImage: "text.quote") { conversation.quote(text) }
                Button("Fork from Here", systemImage: "arrow.triangle.branch") {
                    Task { await conversation.fork(at: seq, title: String(localized: "\(conversation.name) (fork)")) }
                }
            }
            .sheet(isPresented: $selecting) { SelectTextSheet(text: text).environment(conversation) }
            .accessibilityValue(Text(at, format: .dateTime.hour().minute()))
    }
}

/// The agent's reasoning, four lines until tapped.
struct ThoughtRow: View {
    let text: String
    @Environment(\.findQuery) private var find
    @State private var open = false

    var body: some View {
        // A button, not a tap gesture, so it shows when pressed and takes the keyboard's focus.
        Button { open.toggle() } label: {
            StepRow(symbol: "brain") {
                Text(plain(text, find: find)).lineLimit(open ? nil : 4)
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        // Opened when what is found is in it, so a match past the fourth line is not counted unseen.
        .onChange(of: find, initial: true) { _, q in
            if !ThreadText.matches(of: q.trimmingCharacters(in: .whitespaces), in: text).isEmpty { open = true }
        }
        .accessibilityHint(open ? Text("Shows less") : Text("Shows all of it"))
    }
}

struct NoteRow: View {
    @Environment(Conversation.self) private var conversation
    let note: ThreadLog.Note

    var body: some View {
        Group {
            switch note {
            case .rewound: Text("Conversation rewound. The agent continues in a new session, with the conversation above.")
            case .rewoundElsewhere: Text("Rewound in the agent's session elsewhere, as brought in here. The agent continues in that session.")
            case .providerChanged(let from, let to):
                Text("Switched from \(conversation.providerName(from)) to \(conversation.providerName(to)). The new agent gets the conversation above with your next message.")
            case .turnEnded(let reason): Text("Turn ended: \(reason)")
            case .toTerminal: Text("Moved to the terminal. What is said there is brought in here on the way back to chat.")
            case .fromTerminal: Text("Back from the terminal.")
            case .stopAsked(let what): Text("Asked the agent to stop: \(what)")
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .multilineTextAlignment(.center)
        .frame(maxWidth: .infinity)
    }
}

/// A tool call: one line, opened to what it was given and what it gave back.
/// A tool call's row in the conversation, marked for a moment when Go to Agent brought it into view.
private struct CallRow: View {
    @Environment(Conversation.self) private var conversation
    let tool: ThreadLog.Tool

    var body: some View {
        let flashed = conversation.flashCall == tool.id
        // The host's own read of the agents, a v2 subagent's included, over what the log last had.
        let shown = conversation.agentGroups[tool.id].map { g in var t = tool; t.agents = g.agents; return t } ?? tool
        ToolRow(tool: shown)
            .background(flashed ? Color.accentColor.opacity(0.16) : .clear, in: .rect(cornerRadius: 8))
            .animation(.default, value: flashed)
    }
}

struct ToolRow: View {
    let tool: ThreadLog.Tool
    @Environment(\.findQuery) private var find
    @State private var open = false
    @State private var hovering = false

    static func symbol(_ kind: String) -> String {
        switch kind {
        case "execute": "terminal"
        case "read": "doc.text"
        case "edit", "delete", "move": "pencil.line"
        case "search": "magnifyingglass"
        case "fetch": "globe"
        case "think": "brain"
        default: "wrench.and.screwdriver"
        }
    }

    private var more: Bool { !tool.output.isEmpty || !tool.images.isEmpty || (!tool.input.isEmpty && tool.input != tool.title) }

    private var header: some View {
        StepRow(symbol: Self.symbol(tool.kind), tint: tool.status == "failed" ? .red : .secondary) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(plain(tool.title.isEmpty ? (tool.kind.isEmpty ? "tool" : tool.kind) : tool.title, find: find))
                    .font(tool.kind == "execute" ? .footnote.monospaced() : nil)
                    .lineLimit(open ? nil : 1)
                    .truncationMode(.tail)
                // Only a failure is worth a word; the rest is the normal course of things.
                if tool.status == "failed" { Text("failed").font(.caption).foregroundStyle(.red) }
                if more || tool.at != nil { Spacer(minLength: 0) }
                // When it began, at the line's end while the pointer is over it, as on the web; under its output once open.
                // Only then: kept in place, it would take the title's room on an iPhone, which has no pointer.
                if let at = tool.at, hovering, !open { StartTime(at: at) }
                if more {
                    Image(systemName: "chevron.right").imageScale(.small).rotationEffect(.degrees(open ? 90 : 0)).accessibilityHidden(true)
                }
            }
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            // A button, not a tap gesture, so it shows when pressed and takes the keyboard's focus.
            if more {
                Button { withAnimation(.snappy) { open.toggle() } } label: { header.contentShape(.rect) }
                    .buttonStyle(.plain)
                    .accessibilityValue(open ? Text("Expanded") : Text(verbatim: ""))
            } else {
                header
            }
            // Images alone, as a picture the agent read, open to the images without an empty box above them.
            if open, (!tool.input.isEmpty && tool.input != tool.title) || !tool.output.isEmpty || tool.images.isEmpty {
                ScrollView([.vertical, .horizontal]) {
                    VStack(alignment: .leading, spacing: 8) {
                        if !tool.input.isEmpty, tool.input != tool.title {
                            Text(plain(tool.kind == "execute" ? "$ \(tool.input)" : tool.input, find: find))
                            Divider()
                        }
                        if !tool.output.isEmpty { Text(plain(tool.output, find: find)) } else if tool.images.isEmpty { Text("No output").foregroundStyle(.secondary) }
                    }
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 320)
                .fixedSize(horizontal: false, vertical: true)
                .background(.quaternary.opacity(0.4), in: .rect(cornerRadius: 8))
                .environment(\.layoutDirection, .leftToRight)
            }
            if open, !tool.images.isEmpty {
                ScrollView(.horizontal) {
                    HStack(spacing: 6) {
                        // Keyed by the event too, so images a later update brings are fetched afresh.
                        ForEach(Array(tool.images.enumerated()), id: \.offset) { i, a in
                            SentImage(attachment: a, seq: tool.imagesSeq, index: i).id("\(tool.imagesSeq)/\(i)")
                        }
                    }
                }
                .scrollIndicators(.hidden)
            }
            if open, let at = tool.at { StartTime(at: at, labelled: true, endedAt: tool.endedAt) }
            if !tool.agents.isEmpty { WorkflowAgentsRow(toolCallID: tool.id, agents: tool.agents) }
        }
        .onHover { hovering = $0 }
    }
}

/// The time a tool call or agent began, as the web's Clock shows it: hours and minutes, the date and seconds for VoiceOver.
struct StartTime: View {
    let at: Date
    /// Labelled under an opened call: it says the time is when the call started, and how long it took once it ended.
    var labelled = false
    var endedAt: Date?

    var body: some View {
        let time = at.formatted(.dateTime.hour().minute())
        Group {
            if labelled, let endedAt {
                Text("Started \(time) · took \(Duration.seconds(max(1, endedAt.timeIntervalSince(at).rounded())).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2)))")
            } else if labelled {
                Text("Started \(time)")
            } else {
                Text(verbatim: time).accessibilityLabel(Text(at, format: .dateTime.month().day().hour().minute().second()))
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }
}

/// The agent asks leave to do something: one button per choice, allowing ones first.
struct PermissionCard: View {
    @Environment(\.watching) private var watching
    @Environment(Conversation.self) private var conversation
    let permission: ThreadLog.Permission
    @State private var chosen: String?
    @State private var choosing = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label {
                title
            } icon: {
                Image(systemName: "hand.raised")
            }
            .font(.subheadline)
            if let preview = permission.reach?.textPreview, !preview.isEmpty {
                // Whole: the person allows what they read.
                Text(verbatim: preview).font(.caption).foregroundStyle(.secondary)
            }
            if let answer = permission.answer {
                Text(verbatim: permission.options.first { $0.id == answer }.map { name($0) } ?? String(localized: "cancelled"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } else if permission.options.count <= 2 {
                // Stacked when side by side would cut their names short, as at large text sizes.
                ViewThatFits {
                    HStack { ForEach(permission.options, id: \.id) { o in button(o) } }
                    VStack(alignment: .leading) { ForEach(permission.options, id: \.id) { o in button(o) } }
                }
            } else {
                Button("Answer…") { choosing = true }
                    .buttonStyle(.borderedProminent)
                    .disabled(chosen != nil || watching)
                    .confirmationDialog(title, isPresented: $choosing, titleVisibility: .visible) {
                        ForEach(permission.options, id: \.id) { o in
                            Button(name(o), role: o.kind.hasPrefix("reject") ? .destructive : nil) { answer(o.id) }
                        }
                    }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(permission.answer == nil ? AnyShapeStyle(.orange.opacity(0.12)) : AnyShapeStyle(.clear), in: .rect(cornerRadius: 12))
    }

    @ViewBuilder private func button(_ o: Inaba_V1_PermissionRequest.Option) -> some View {
        let label = HStack(spacing: 6) {
            if chosen == o.id { ProgressView().controlSize(.small) }
            Text(verbatim: name(o))
        }
        if o.kind.hasPrefix("allow") {
            Button { answer(o.id) } label: { label }.buttonStyle(.borderedProminent).disabled(chosen != nil || watching)
        } else {
            Button { answer(o.id) } label: { label }.buttonStyle(.bordered).disabled(chosen != nil || watching)
        }
    }

    /// What is asked: inaba's own questions about reaching another thread in the reader's words (reachTitle in Thread.tsx).
    private var title: Text {
        guard let r = permission.reach else { return Text("The agent asks to: \(permission.title)") }
        let host = r.hostName.isEmpty ? r.hostID : r.hostName
        let thread = r.threadTitle.isEmpty ? String(localized: "New Thread") : r.threadTitle
        switch r.act {
        case "create": return Text("The agent asks to start a thread in \(r.projectName) on \(host)")
        case "hand_over" where r.threadID.isEmpty: return Text("The agent asks to hand its work over to a new thread in \(r.projectName) on \(host)")
        case "hand_over": return Text("The agent asks to hand its work over to \(thread) on \(host)")
        default: return Text("The agent asks to send a message to \(thread) on \(host)")
        }
    }

    /// An option's name: for inaba's own questions, in the reader's words by its kind.
    private func name(_ o: Inaba_V1_PermissionRequest.Option) -> String {
        guard permission.reach != nil else { return o.name }
        switch o.kind {
        case "allow_once": return String(localized: "Allow Once")
        case "allow_always": return String(localized: "Allow There for This Thread")
        case "reject_once": return String(localized: "Deny")
        default: return o.name
        }
    }

    /// Once: a second press does not answer twice.
    private func answer(_ id: String) {
        guard chosen == nil else { return }
        chosen = id
        Task {
            await conversation.respond(permission.requestID, id)
            chosen = nil
        }
    }
}

/// What a turn changed in the folder; opens that turn's diff.
struct ChangesRow: View {
    @Environment(\.openPanel) private var openPanel
    let changes: ThreadLog.Changes

    var body: some View {
        Button {
            openPanel(.changes(from: changes.before, to: changes.after))
        } label: {
            StepRow(symbol: "plusminus") {
                HStack(spacing: 6) {
                    Text("Changed files: \(changes.files)")
                    GitLineCounts(additions: Int(changes.additions), deletions: Int(changes.deletions))
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right").imageScale(.small).accessibilityHidden(true)
                }
            }
        }
        .buttonStyle(.plain)
        .accessibilityHint(Text("Shows what this turn changed"))
    }
}

/// The agent's plan: its steps, each done, under way or waiting; or the plan the person approved.
struct PlanCard: View {
    let plan: ThreadLog.Plan

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                if plan.markdown != nil {
                    Label("Approved plan", systemImage: "checklist")
                } else {
                    Label("Plan", systemImage: "checklist")
                    Spacer()
                    Text(verbatim: "\(plan.entries.filter { $0.status == "completed" }.count)/\(plan.entries.count)").monospacedDigit()
                }
                Spacer()
                Menu {
                    Button("Copy Plan", systemImage: "doc.on.doc") { UIPasteboard.general.string = plan.markdown ?? ThreadText.planMarkdown(plan.entries) }
                } label: {
                    Image(systemName: "ellipsis.circle").accessibilityLabel(Text("More"))
                }
            }
            .font(.caption.weight(.medium))
            .foregroundStyle(.secondary)
            if let markdown = plan.markdown {
                MarkdownText(text: markdown)
            } else {
                ForEach(Array(plan.entries.enumerated()), id: \.offset) { _, e in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: e.status == "completed" ? "checkmark.circle.fill" : e.status == "in_progress" ? "circle.dotted.circle" : "circle.dashed")
                            .foregroundStyle(e.status == "completed" ? .green : e.status == "in_progress" ? .blue : .secondary)
                            .accessibilityHidden(true)
                        Text(verbatim: e.content)
                            .strikethrough(e.status == "completed")
                            .foregroundStyle(e.status == "completed" ? .secondary : .primary)
                    }
                    .font(.subheadline)
                    .accessibilityElement(children: .combine)
                    .accessibilityValue(e.status == "completed" ? Text("Done") : e.status == "in_progress" ? Text("In progress") : Text("Not started"))
                }
            }
        }
        .padding(12)
        .background(.background.secondary, in: .rect(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.quaternary))
    }
}

/// A turn's steps folded into one line: open while the agent works, folded once it has answered.
struct WorkLog: View {
    @Environment(Conversation.self) private var conversation
    let key: String
    let turn: ThreadLog.Turn
    let work: [ThreadLog.Item]
    @State private var open: Bool?

    private var running: Bool { turn.endedAt == nil }
    /// What the turn left running in the background once it answered: commands and workflow agents.
    private var background: Int {
        running ? 0 : work.reduce(0) { n, it in if case .tool(let t) = it { n + t.agents.filter { !$0.done && !$0.stopped }.count } else { n } }
    }

    var body: some View {
        if running || turn.endedAt != nil || !work.isEmpty {
            DisclosureGroup(isExpanded: Binding(get: { open ?? running }, set: { open = $0 })) {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(Array(work.enumerated()), id: \.offset) { _, item in ItemRow(item: item, inWorkLog: true) }
                }
                .padding(.top, 6)
            } label: {
                summary
            }
            .tint(.secondary)
            .onChange(of: running) { open = nil }
            .onChange(of: conversation.findTarget) { _, target in if target == key { open = true } }
            .onChange(of: conversation.goTarget) { _, target in if target == key { open = true } }
        }
    }

    private var summary: some View {
        HStack(spacing: 6) {
            if running {
                ProgressView().controlSize(.small)
                Text("Working…")
            } else if let end = turn.endedAt {
                Text("Worked for \(Duration.seconds(max(1, end.timeIntervalSince(turn.startedAt).rounded())).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2)))")
            }
            if !work.isEmpty { Text("· \(work.count) steps") }
            if background > 0 {
                ProgressView().controlSize(.mini)
                Text("\(background) still running in the background")
            }
            Spacer(minLength: 0)
            Text(turn.startedAt, format: .dateTime.hour().minute()).font(.caption)
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
        .accessibilityElement(children: .combine)
    }
}

/// A message still on its way to the host, dimmed, with how much it carries and how far each file uploaded has gone.
struct SendingBubble: View {
    let sending: Conversation.Sending

    var body: some View {
        let size = sending.attachments.reduce(0) { $0 + $1.data.count }
        VStack(alignment: .trailing, spacing: 6) {
            VStack(alignment: .trailing, spacing: 6) {
                if sending.attachments.contains(where: { !$0.data.isEmpty }) {
                    AttachmentStrip(attachments: sending.attachments, seq: nil)
                }
                if !sending.text.isEmpty {
                    Text(verbatim: sending.text)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 9)
                        .background(.fill.tertiary, in: .rect(cornerRadius: 18))
                }
            }
            .opacity(0.6)
            // Each file going up ahead of the message, as the host takes it.
            ForEach(sending.uploaded.keys.sorted(), id: \.self) { i in
                ProgressView(value: sending.uploaded[i] ?? 0) { Text(verbatim: sending.attachments[i].name).font(.caption) }
                    .frame(maxWidth: 240)
            }
            HStack(spacing: 6) {
                ProgressView().controlSize(.mini)
                if size > 0 {
                    Text("Sending \(size.formatted(.byteCount(style: .file)))…")
                } else {
                    Text("Sending…")
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 40)
        .accessibilityElement(children: .combine)
    }
}
