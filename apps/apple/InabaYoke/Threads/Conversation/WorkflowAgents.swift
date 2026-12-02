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
            if let d = agent.duration(now: now) { Text(verbatim: d).monospacedDigit().foregroundStyle(.secondary) }
            if !agent.command { Image(systemName: "chevron.right").imageScale(.small).foregroundStyle(.tertiary).accessibilityHidden(true) }
        }
        .font(.caption)
        .contentShape(.rect)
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
                            Text(verbatim: s.text).font(.caption).padding(10).frame(maxWidth: .infinity, alignment: .leading)
                                .background(.fill.tertiary, in: .rect(cornerRadius: 8))
                        case "tool":
                            ToolRow(tool: .init(id: String(i), title: s.input.isEmpty ? s.tool : "\(s.tool): \(s.input)", kind: "", status: s.failed ? "failed" : "", input: "", output: s.output, agents: []))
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

    /// The host sends the conversation again whenever it grows, and ends the stream once the agent is done.
    private func watch() async {
        let stream = conversation.service.watchWorkflowAgent()
        var req = Inaba_V1_GetWorkflowAgentRequest()
        (req.threadID, req.toolCallID, req.agentID) = (conversation.id, toolCallID, agent.id)
        do {
            try stream.send(req)
            for await result in stream.results() {
                switch result {
                case .message(let r): (steps, error) = (r.steps, nil)
                // Said even after steps came, so a transcript that stops following does not just freeze.
                case .complete(let code, let e, _): if code != .ok { error = e.map(Problem.describe) ?? String(localized: "The connection to the host was lost.") }
                case .headers: break
                }
            }
        } catch {
            self.error = Problem.describe(error)
        }
        stream.cancel()
    }
}

/// The workflow agents running now in the thread, each opening on its own conversation.
struct RunningAgentsSection: View {
    @Environment(Conversation.self) private var conversation
    @State private var shown: (tool: String, agent: String)?

    var body: some View {
        let running = conversation.log.items.flatMap { it -> [(String, Inaba_V1_WorkflowAgent)] in
            if case .tool(let t) = it { t.agents.filter(\.running).map { (t.id, $0) } } else { [] }
        }
        if !running.isEmpty {
            Section {
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    ForEach(running, id: \.1.id) { tool, a in
                        Button { shown = (tool, a.id) } label: { AgentLine(agent: a, now: context.date) }
                            .disabled(a.command)
                    }
                }
            } header: {
                Text("\(running.count) agents running")
            }
            .sheet(item: Binding(get: { shown.flatMap { s in running.first { $0.0 == s.tool && $0.1.id == s.agent } }.map { RunningRef(tool: $0.0, agent: $0.1) } },
                                 set: { shown = $0.map { ($0.tool, $0.agent.id) } })) { ref in
                AgentTranscript(toolCallID: ref.tool, agent: ref.agent).environment(conversation)
            }
        }
    }
}

struct RunningRef: Identifiable {
    let tool: String
    let agent: Inaba_V1_WorkflowAgent
    var id: String { tool + "/" + agent.id }
}
