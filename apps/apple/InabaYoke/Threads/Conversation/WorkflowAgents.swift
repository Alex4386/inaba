import InabaAPI
import InabaUI
import SwiftUI

extension Inaba_V1_WorkflowAgent {
    var running: Bool { !done && !stopped }
    var name: String { label.isEmpty ? id : label }

    /// How long it ran, or has run so far; nil when the host did not say when it started.
    func duration(now: Date) -> String? {
        guard hasStartedAt else { return nil }
        let end = hasEndedAt ? endedAt.date : running ? now : nil
        guard let end else { return nil }
        return Duration.seconds(max(1, end.timeIntervalSince(startedAt.date).rounded())).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2))
    }
}

/// The agents a background workflow spawned: one folded line saying how many and how far along, opened to a
/// line per agent; each agent's own conversation opens in a sheet.
struct WorkflowAgentsRow: View {
    @Environment(Conversation.self) private var conversation
    let toolCallID: String
    let agents: [Inaba_V1_WorkflowAgent]
    @State private var open = false
    @State private var shown: String?

    var body: some View {
        let done = agents.filter(\.done).count
        let running = agents.filter(\.running).count
        let stopped = agents.count - done - running
        TimelineView(.periodic(from: .now, by: running > 0 ? 1 : 3600)) { context in
            DisclosureGroup(isExpanded: $open) {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(agents, id: \.id) { a in
                        Button { shown = a.id } label: { AgentLine(agent: a, now: context.date) }
                            .buttonStyle(.plain)
                            // A command has no conversation of its own to open.
                            .disabled(a.command)
                    }
                }
                .padding(.top, 4)
            } label: {
                HStack(spacing: 6) {
                    if running > 0 { ProgressView().controlSize(.mini) } else { WorkflowAgentState(agent: stopped > 0 ? stoppedAgent : doneAgent) }
                    agents.allSatisfy(\.command) ? Text("\(agents.count) background commands").bold() : Text("\(agents.count) agents").bold()
                    if running > 0 {
                        Text("\(running) running, \(done) done")
                    } else if stopped > 0 {
                        Text("\(done) done, \(stopped) stopped before finishing")
                    } else {
                        Text("all done")
                    }
                }
                .font(.caption)
            }
        }
        .padding(10)
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(.quaternary))
        .sheet(item: Binding(get: { shown.flatMap { id in agents.first { $0.id == id } }.map(AgentRef.init) }, set: { shown = $0?.agent.id })) { ref in
            AgentTranscript(toolCallID: toolCallID, agent: agents.first { $0.id == ref.agent.id } ?? ref.agent).environment(conversation)
        }
    }

    private var doneAgent: Inaba_V1_WorkflowAgent { .with { $0.done = true } }
    private var stoppedAgent: Inaba_V1_WorkflowAgent { .with { $0.stopped = true } }
}

struct AgentRef: Identifiable {
    let agent: Inaba_V1_WorkflowAgent
    var id: String { agent.id }
}

struct WorkflowAgentState: View {
    let agent: Inaba_V1_WorkflowAgent

    var body: some View {
        if agent.done {
            Image(systemName: "checkmark").foregroundStyle(.green).accessibilityLabel(Text("done"))
        } else if agent.stopped {
            // Red when it says why: a usage limit, an interrupt.
            Image(systemName: "stop.circle").foregroundStyle(agent.error.isEmpty ? Color.secondary : Color.red).accessibilityLabel(Text("stopped"))
        } else {
            ProgressView().controlSize(.mini).accessibilityLabel(Text("running"))
        }
    }
}

/// One agent: its state, label, phase, what it does now, and how long it has run.
struct AgentLine: View {
    let agent: Inaba_V1_WorkflowAgent
    let now: Date
    @State private var hovering = false

    var body: some View {
        HStack(spacing: 6) {
            WorkflowAgentState(agent: agent).imageScale(.small)
            Text(verbatim: agent.name)
            if !agent.phase.isEmpty { Text(verbatim: agent.phase).foregroundStyle(.secondary) }
            if agent.running, !agent.activity.isEmpty {
                Text(verbatim: agent.activity).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
            }
            if agent.stopped {
                if agent.error.isEmpty { Text("stopped").foregroundStyle(.secondary) } else { Text(verbatim: agent.error).foregroundStyle(.red).lineLimit(1) }
            }
            Spacer(minLength: 4)
            // When it began, while the pointer is over it, as on the web.
            if hovering, agent.hasStartedAt { StartTime(at: agent.startedAt.date) }
            if let d = agent.duration(now: now) { Text(verbatim: d).monospacedDigit().foregroundStyle(.secondary) }
            if !agent.command { Image(systemName: "chevron.right").imageScale(.small).foregroundStyle(.tertiary).accessibilityHidden(true) }
        }
        .font(.caption)
        .contentShape(.rect)
        .onHover { hovering = $0 }
        .accessibilityElement(children: .combine)
    }
}

/// One workflow agent's own conversation, read only, kept current while it runs.
struct AgentTranscript: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.dismiss) private var dismiss
    let toolCallID: String
    let agent: Inaba_V1_WorkflowAgent
    @State private var steps: [Inaba_V1_WorkflowStep]?
    @State private var error: String?

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    // Why the agent stopped, as the web shows under its name.
                    if agent.stopped, !agent.error.isEmpty { Text(verbatim: agent.error).foregroundStyle(.red) }
                    if let error { Text(verbatim: error).foregroundStyle(.red) }
                    if steps == nil, error == nil { ProgressView().frame(maxWidth: .infinity) }
                    ForEach(Array((steps ?? []).enumerated()), id: \.offset) { i, s in
                        switch s.kind {
                        case "prompt":
                            AgentPrompt(text: s.text)
                        case "tool":
                            ToolRow(tool: .init(id: String(i), title: s.input.isEmpty ? s.tool : "\(s.tool): \(s.input)", kind: s.toolKind, status: s.failed ? "failed" : "", input: "", output: s.output, agents: []))
                        default:
                            MarkdownText(text: s.text)
                        }
                    }
                }
                .padding()
            }
            .navigationTitle(Text(verbatim: agent.name))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    TimelineView(.periodic(from: .now, by: 1)) { context in
                        VStack(spacing: 0) {
                            Text(verbatim: agent.name).font(.headline)
                            Text(verbatim: [agent.phase, agent.done ? String(localized: "done") : agent.stopped ? String(localized: "stopped") : String(localized: "running"), agent.duration(now: context.date) ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                .withoutSharedBackground()
                ToolbarItem(placement: .close) { CloseButton { dismiss() } }
            }
        }
        .presentationDetents([.medium, .large])
        .task(id: agent.id) { await watch() }
    }

    /// The host sends the conversation again whenever it grows, and ends the stream once the agent is done. A broken
    /// stream is opened again, as the log's is: said from the second break in a row, so it does not just freeze.
    private func watch() async {
        var req = Inaba_V1_GetWorkflowAgentRequest()
        (req.threadID, req.toolCallID, req.agentID) = (conversation.id, toolCallID, agent.id)
        var wait = 1.0
        while !Task.isCancelled {
            let stream = conversation.service.watchWorkflowAgent()
            var broke: String?
            var older = false
            do {
                try stream.send(req)
                for await result in stream.results() {
                    switch result {
                    case .message(let r):
                        (steps, error, wait) = (r.steps, nil, 1)
                    case .complete(let code, let e, _):
                        if code != .ok { broke = e.map(Problem.describe) ?? String(localized: "The connection to the host was lost.") }
                        // A host before WatchWorkflowAgent will not have it on a second try.
                        older = code == .unimplemented
                    case .headers: break
                    }
                }
            } catch {
                broke = Problem.describe(error)
            }
            stream.cancel()
            guard let broke, !Task.isCancelled else { return }
            if wait > 1 || older { error = broke }
            if older { return }
            try? await Task.sleep(for: .seconds(wait))
            wait = min(wait * 2, 30)
        }
    }
}

/// What a workflow agent was asked: six lines until tapped. One too long to show whole here opens in a sheet of its
/// own: a workflow can paste earlier agents' findings into it, hundreds of thousands of characters, which as one Text
/// is drawn blank, and would be scrolled past to reach what the agent did.
struct AgentPrompt: View {
    let text: String
    @State private var open = false
    @State private var full = false

    var body: some View {
        let long = text.utf16.count > 4000
        Button { if long { full = true } else { open.toggle() } } label: {
            VStack(alignment: .leading, spacing: 6) {
                // Six lines of a long text are in its start; the rest is not laid out to be cut.
                Text(verbatim: open ? text : String(text.prefix(2000))).lineLimit(open ? nil : 6)
                if long { Text("Show All").foregroundStyle(.tint) }
            }
            .font(.caption)
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.fill.tertiary, in: .rect(cornerRadius: 8))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityHint(open ? Text("Shows less") : Text("Shows all of it"))
        .sheet(isPresented: $full) { AgentPromptSheet(text: text) }
    }
}

/// An agent's whole prompt, to read and select.
private struct AgentPromptSheet: View {
    @Environment(\.dismiss) private var dismiss
    let text: String

    var body: some View {
        NavigationStack {
            SelectableText(text: text)
                .navigationTitle("Instructions")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .close) { CloseButton { dismiss() } } }
        }
    }
}

/// The background work running now in the thread, as the host lists it: a row each, whose menu stops it or finds it in
/// the conversation; a workflow agent or a subagent opens on its own conversation too.
struct RunningAgentsSection: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.watching) private var watching
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dismiss) private var dismiss
    @State private var shown: Inaba_V1_BackgroundTask?
    /// A task nothing stops alone, waiting on the person's word to restart the agent for it.
    @State private var confirming: Inaba_V1_BackgroundTask?
    @State private var asked = false

    var body: some View {
        let tasks = conversation.backgroundTasks
        // Kept while a sheet, dialog or alert it presents is up: presented from a view that is gone, it could not be closed.
        if !tasks.isEmpty || shown != nil || confirming != nil || asked {
            Section {
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    ForEach(tasks, id: \.rowID) { b in
                        HStack {
                            // A command has no conversation of its own to open; a subagent has one from a host that names it.
                            Button { shown = b } label: { TaskLine(task: b, now: context.date) }
                                .buttonStyle(.plain)
                                .disabled(!b.opens)
                            Menu { menu(b, tasks) } label: { Label("More", systemImage: "ellipsis.circle").labelStyle(.iconOnly) }
                                .menuStyle(.button)
                                .buttonStyle(.borderless)
                                .fixedSize()
                        }
                        .contextMenu { menu(b, tasks) }
                    }
                }
            } header: {
                if !tasks.isEmpty { Text("\(tasks.count) still running in the background") }
            }
            .sheet(item: Binding(get: { shown.map { RunningRef(tool: $0.toolCallID, agent: agent($0)) } }, set: { if $0 == nil { shown = nil } })) { ref in
                AgentTranscript(toolCallID: ref.tool, agent: ref.agent).environment(conversation)
            }
            .confirmationDialog("Stop All Background Work", isPresented: Binding(get: { confirming != nil }, set: { if !$0 { confirming = nil } }), titleVisibility: .visible) {
                Button("Stop All Background Work", role: .destructive) {
                    if let b = confirming { Task { await conversation.stopBackground(b) } }
                }
                Button("Keep Running", role: .cancel) {}
            } message: {
                Text("Restarts the agent. The conversation is kept.")
            }
            .alert("Asked the agent to stop it.", isPresented: $asked) {
                Button("OK", role: .cancel) {}
            } message: {
                Text("It stops it after the current turn.")
            }
        }
    }

    @ViewBuilder private func menu(_ b: Inaba_V1_BackgroundTask, _ tasks: [Inaba_V1_BackgroundTask]) -> some View {
        if !watching {
            switch b.stop {
            case _ where b.stopAsked:
                Button("Stop Asked", systemImage: "stop.circle") {}.disabled(true)
            // A host older than StopBackground says nothing of how its tasks stop, and stops none alone.
            case .unspecified:
                EmptyView()
            case .alone:
                Button("Stop Task", systemImage: "stop.circle") { stop(b) }
            case .workflow:
                Button("Stop Workflow (\(tasks.filter { $0.toolCallID == b.toolCallID }.count) agents)", systemImage: "stop.circle") { stop(b) }
            default:
                Button("Stop All Background Work…", systemImage: "xmark.octagon", role: .destructive) { confirming = b }
            }
        }
        Button("Go to Agent", systemImage: "scope") {
            // In a sheet on iPhone, which would cover the conversation it scrolls.
            if sizeClass == .compact { dismiss() }
            Task { await conversation.goTo(callID: b.toolCallID, seq: b.callSeq) }
        }
        if b.opens {
            Button("Open Transcript", systemImage: "text.bubble") { shown = b }
        }
    }

    private func stop(_ b: Inaba_V1_BackgroundTask) {
        Task { if await conversation.stopBackground(b) { asked = true } }
    }

    /// The agent as the log has it, kept current as it finishes, or as the host listed it when its call is above what is
    /// read in.
    private func agent(_ b: Inaba_V1_BackgroundTask) -> Inaba_V1_WorkflowAgent {
        // A subagent's group has the one agent, which the host may know by another id than the task's.
        if let g = conversation.agentGroups[b.toolCallID], let a = g.agents.first(where: { $0.id == b.agentID }) ?? (g.kind == .subagent ? g.agents.first : nil) {
            return a
        }
        for case .tool(let t) in conversation.log.items where t.id == b.toolCallID {
            if let a = t.agents.first(where: { $0.id == b.agentID }) { return a }
        }
        return .with { ($0.id, $0.label, $0.activity) = (b.agentID, b.what, b.activity); if b.hasStartedAt { $0.startedAt = b.startedAt } }
    }
}

/// Back to the latest message, whenever the reader is up from it: at the right end of the status line above the composer
/// or, with nothing said there, in the same place over the conversation, as a bar takes no touches outside itself.
struct JumpToLatest: View {
    @Environment(Conversation.self) private var conversation
    /// Drawn at the end of the status line, not over the conversation.
    let inLine: Bool
    /// Whether the status line may show: not in a side chat, nor while finding.
    var status = true

    var body: some View {
        ZStack {
            if !conversation.following, inLine == (status && conversation.hasStatus) {
                Button("Jump to Latest", systemImage: "arrow.down") { conversation.jumps += 1 }
                    .labelStyle(.iconOnly)
                    .glassButton()
                    .buttonBorderShape(.circle)
                    .controlSize(.small)
                    .padding(.trailing)
                    .transition(.scale.combined(with: .opacity))
            }
        }
        .animation(.snappy, value: conversation.following)
    }
}

/// What runs in the background now, counted by kind from what the host lists, above the composer: it opens the
/// thread's info, where the running agents panel lists them; gone once nothing runs. A compaction under way is said
/// beside it, not in the conversation (the host leaves it out of the blocks until it ends), and when the thread goes on
/// by itself after the agent's usage limit, which the driver may call off.
struct BackgroundTasksChip: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.openPanel) private var openPanel
    @Environment(\.watching) private var watching

    var body: some View {
        let tasks = conversation.backgroundTasks
        // A host that says no kind lists commands (the panel shows them so too).
        let kinds = tasks.map { $0.kind == .unspecified ? .command : $0.kind }
        let resume = conversation.thread.hasResumeAt ? conversation.thread.resumeAt.date : nil
        let next = conversation.thread.hasContinueAt ? conversation.thread.continueAt.date : nil
        if conversation.hasStatus {
            HStack(spacing: 12) {
                if let next {
                    HStack(spacing: 6) {
                        // The suggestion the thread sends by itself, and how long until it does.
                        Label {
                            Text("Sends “\(conversation.thread.continueText)” in \(Text(timerInterval: Date.now...max(next, .now), countsDown: true))")
                                .lineLimit(1)
                        } icon: {
                            Image(systemName: "arrow.uturn.forward.circle")
                        }
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        // Sending or calling it off is the driver's, as the host holds it to the seat.
                        if !watching {
                            Button("Send Now") {
                                Task { await conversation.run { var r = Inaba_V1_SendContinueNowRequest(); r.threadID = conversation.id; _ = try await conversation.service.sendContinueNow(request: r).value() } }
                            }
                            .glassButton()
                            .controlSize(.small)
                            Button("Cancel") {
                                Task { await conversation.run { var r = Inaba_V1_CancelContinueRequest(); r.threadID = conversation.id; _ = try await conversation.service.cancelContinue(request: r).value() } }
                            }
                            .glassButton()
                            .controlSize(.small)
                        }
                    }
                }
                if let resume {
                    HStack(spacing: 6) {
                        // Today's time, or a day's.
                        Label("Continues at \(Calendar.current.isDateInToday(resume) ? resume.formatted(date: .omitted, time: .shortened) : resume.formatted(.dateTime.month(.abbreviated).day().hour().minute()))", systemImage: "clock")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        // Calling it off is the driver's, as the host holds it to the seat.
                        if !watching {
                            Button("Cancel") {
                                Task { await conversation.run { var r = Inaba_V1_CancelResumeRequest(); r.threadID = conversation.id; _ = try await conversation.service.cancelResume(request: r).value() } }
                            }
                            .glassButton()
                            .controlSize(.small)
                        }
                    }
                }
                if conversation.compacting {
                    HStack(spacing: 6) {
                        ProgressView().controlSize(.small)
                        Text("Compacting the conversation…")
                    }
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                }
                if let kind = kinds.first {
                    let n = tasks.count
                    let same = kinds.allSatisfy { $0 == kind }
                    Button { openPanel(.info) } label: {
                        switch same ? kind : .unspecified {
                        case .command: Label("\(n) background commands running", systemImage: "terminal")
                        case .subagent: Label("\(n) subagents running", systemImage: "person.crop.circle.badge.clock")
                        case .workflowAgent: Label("\(n) workflow agents running", systemImage: "point.3.connected.trianglepath.dotted")
                        default: Label("\(n) background tasks running", systemImage: "gearshape.2")
                        }
                    }
                    .glassButton()
                    .buttonBorderShape(.capsule)
                    .controlSize(.small)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.leading)
            // Clear of the button.
            .padding(.trailing, conversation.following ? 16 : 52)
            .overlay(alignment: .trailing) { JumpToLatest(inLine: true) }
            .padding(.top, 8)
        }
    }
}

extension Inaba_V1_BackgroundTask {
    var rowID: String { toolCallID + "/" + agentID }
    /// Has a conversation of its own for GetWorkflowAgent: a workflow agent, or a subagent from a host that lists groups.
    var opens: Bool { kind != .command && !agentID.isEmpty }
}

/// One piece of background work: what kind, what it is, what it does now, and since when.
struct TaskLine: View {
    let task: Inaba_V1_BackgroundTask
    let now: Date

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: task.kind == .subagent ? "person.crop.circle.badge.clock" : task.kind == .workflowAgent ? "point.3.connected.trianglepath.dotted" : "terminal")
                .imageScale(.small).foregroundStyle(.secondary)
                .accessibilityLabel(task.kind == .subagent ? Text("Subagent") : task.kind == .workflowAgent ? Text("Workflow agent") : Text("Background command"))
            Text(verbatim: task.what.isEmpty ? task.agentID : task.what).lineLimit(1)
            TaskActivity(task: task)
            Spacer(minLength: 4)
            if task.hasStartedAt {
                Text(verbatim: Duration.seconds(max(1, now.timeIntervalSince(task.startedAt.date).rounded())).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2)))
                    .monospacedDigit().foregroundStyle(.secondary)
            }
        }
        .font(.caption)
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
    }
}

/// What a piece of background work does now, read from the thread as it comes, which Conversation.steady leaves out
/// so its every step does not draw the whole screen again; a task listed from the log has its own.
private struct TaskActivity: View {
    @Environment(Conversation.self) private var conversation
    let task: Inaba_V1_BackgroundTask

    var body: some View {
        let activity = task.activity.isEmpty ? conversation.thread.backgroundTasks.first { $0.rowID == task.rowID }?.activity ?? "" : task.activity
        if !activity.isEmpty {
            Text(verbatim: activity).font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
        }
    }
}

struct RunningRef: Identifiable {
    let tool: String
    let agent: Inaba_V1_WorkflowAgent
    var id: String { tool + "/" + agent.id }
}
