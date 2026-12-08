import Foundation
import InabaProto

/// How a thread's events become what the thread view shows: web/src/lib/thread-log.ts, kept in step with it.
public struct ThreadLog: Equatable, Sendable {
    public var items: [Item] = []
    public var lastSeq: UInt64 = 0
    /// The log begins after the thread's first event, as a long one opens at its last turns.
    public var partial = false
    /// What the agent offers the person to say next, until they say something.
    public var suggestions: [String]?

    public init() {}

    /// The turns that changed files, oldest first, as the changes view picks from them.
    public var turnChanges: [Inaba_V1_TurnChanges] {
        items.compactMap {
            guard case .changes(let c) = $0 else { return nil }
            return .with { ($0.before, $0.after, $0.files, $0.additions, $0.deletions) = (c.before, c.after, c.files, c.additions, c.deletions) }
        }
    }

    /// Where a side chat (/side) forks: the message that began the last turn to end, so a side chat works
    /// while the agent is still on the current one; nil until a turn has ended. As web/src/Thread.tsx's command.
    public var sideForkSeq: UInt64? {
        var seq: UInt64?
        var asked: UInt64?
        for item in items {
            switch item {
            case .user(let u): asked = u.seq
            case .turn(let t) where t.endedAt != nil: seq = asked
            default: break
            }
        }
        return seq
    }

    public enum Item: Equatable, Sendable {
        case user(User)
        case assistant(text: String, at: Date, seq: UInt64)
        case thought(text: String, at: Date)
        case error(text: String, at: Date)
        /// One of the agent's plans for the turn, as it last stood. id is empty for an agent that keeps one plan.
        case plan(Plan)
        /// Something the agent wants noticed, such as a limit coming up.
        case notice(severity: String, title: String, description: String)
        /// The agent compacting its context, by itself or on /compact.
        case compaction(Compaction)
        /// A line of the UI's own.
        case note(Note)
        /// inaba's own message carrying on a turn the host's restart cut short, in place of a person's.
        case restarted(at: Date)
        case tool(Tool)
        case permission(Permission)
        case form(Form)
        case raw(method: String, json: String)
        /// What a turn changed in the folder, as the two snapshots around it.
        case changes(Changes)
        case turn(Turn)
    }

    public struct User: Equatable, Sendable {
        public var text: String
        public var at: Date
        public var seq: UInt64
        public var attachments: [Inaba_V1_Attachment]
    }

    public struct Compaction: Equatable, Sendable {
        public var id: String
        /// in_progress, completed, failed or cancelled.
        public var status: String
        public var summary: String
        public var error: String
    }

    public struct Plan: Equatable, Sendable {
        public var id: String
        public var entries: [Inaba_V1_Plan.Entry]
        public var markdown: String?
    }

    public enum Note: Equatable, Sendable {
        case rewound
        /// Taken back in the agent's session elsewhere: it goes on in that session rather than a new one.
        case rewoundElsewhere
        case providerChanged(from: String, to: String)
        case turnEnded(reason: String)
        case toTerminal
        case fromTerminal
    }

    /// agents are those of a background workflow the call started. images are those the tool gave back, and
    /// imagesSeq the event that carried them, which GetAttachment reads them from.
    public struct Tool: Equatable, Sendable {
        public var id: String
        public var title: String
        public var kind: String
        public var status: String
        public var input: String
        public var output: String
        public var agents: [Inaba_V1_WorkflowAgent]
        public var images: [Inaba_V1_Attachment]
        public var imagesSeq: UInt64

        public init(id: String, title: String, kind: String, status: String, input: String, output: String, agents: [Inaba_V1_WorkflowAgent],
                    images: [Inaba_V1_Attachment] = [], imagesSeq: UInt64 = 0) {
            (self.id, self.title, self.kind, self.status, self.input, self.output, self.agents) = (id, title, kind, status, input, output, agents)
            (self.images, self.imagesSeq) = (images, imagesSeq)
        }
    }

    public struct Permission: Equatable, Sendable {
        public var requestID: String
        public var title: String
        public var options: [Inaba_V1_PermissionRequest.Option]
        public var answer: String?
    }

    /// A form the agent asks the person to fill in; answer is accept, decline or cancelled.
    public struct Form: Equatable, Sendable {
        public var requestID: String
        public var message: String
        public var schema: Google_Protobuf_Struct
        public var url: String?
        public var answer: String?
        public var content: Google_Protobuf_Struct?
        public var toolID: String?
    }

    public struct Changes: Equatable, Sendable {
        public var before: String
        public var after: String
        public var files: UInt32
        public var additions: UInt32
        public var deletions: UInt32
    }

    /// Where a turn began and, once it is over, when it ended. An own turn is work the agent did after its
    /// turn had ended, such as reporting a background task. seq is the event that began it.
    public struct Turn: Equatable, Sendable {
        public var seq: UInt64
        public var startedAt: Date
        public var endedAt: Date?
        public var own = false

        public init(seq: UInt64, startedAt: Date, endedAt: Date? = nil, own: Bool = false) {
            (self.seq, self.startedAt, self.endedAt, self.own) = (seq, startedAt, endedAt, own)
        }
    }

    public static func time(_ event: Inaba_V1_Event) -> Date {
        event.hasTime ? event.time.date : Date()
    }

    /// Folds events that arrived together. Events at or before lastSeq were already applied.
    public func applying(_ events: [Inaba_V1_Event]) -> ThreadLog {
        guard events.contains(where: { $0.seq > lastSeq }) else { return self }
        var f = Fold(log: self)
        f.locate()
        for e in events { f.fold(e) }
        return f.log
    }

    public mutating func apply(_ events: [Inaba_V1_Event]) { self = applying(events) }
}

/// A log being folded: tools has where each tool call, or the form standing in for it, is, and turn
/// where the last turn is, so a long thread folds without scans.
private struct Fold {
    var log: ThreadLog
    var tools: [String: Int] = [:]
    var turn = -1

    mutating func locate() {
        tools.removeAll()
        turn = -1
        for (i, it) in log.items.enumerated() {
            switch it {
            case .tool(let t): tools[t.id] = i
            case .form(let f): if let id = f.toolID { tools[id] = i }
            case .turn: turn = i
            default: break
            }
        }
    }

    /// Gives work the agent does after its turn ended a turn of its own, so it does not fold the ended
    /// turn's answer away among its steps.
    /// shortcut: the own turn shows as done while the agent still works, as nothing says when it stops.
    mutating func continueTurn(at: Date, seq: UInt64) {
        guard turn >= 0, case .turn(var t) = log.items[turn], t.endedAt != nil else { return }
        if t.own {
            t.endedAt = at
            log.items[turn] = .turn(t)
        } else {
            log.items.append(.turn(.init(seq: seq, startedAt: at, endedAt: at, own: true)))
            turn = log.items.count - 1
        }
    }

    mutating func fold(_ event: Inaba_V1_Event) {
        guard event.seq > log.lastSeq else { return }
        if log.lastSeq == 0 { log.partial = event.seq > 1 }
        log.lastSeq = event.seq
        let at = ThreadLog.time(event)
        let partial = log.partial
        switch event.payload {
        case .userMessage(let m):
            log.suggestions = nil
            log.items.append(m.resume ? .restarted(at: at) : .user(.init(text: m.text, at: at, seq: event.seq, attachments: m.attachments)))
        case .rewound(let r):
            // Everything from the message rewound to onward is no longer part of the conversation.
            if let i = log.items.firstIndex(where: { if case .user(let u) = $0 { u.seq == r.toSeq } else { false } }) {
                log.items.removeSubrange(i...)
            } else if partial {
                // A message not read in yet is above all that is, so none of it stands.
                log.items.removeAll()
            }
            // One note for rewinds in a row, and none when no conversation is left above it.
            while log.items.last == .note(.rewound) || log.items.last == .note(.rewoundElsewhere) { log.items.removeLast() }
            if log.items.contains(where: { if case .user = $0 { true } else { false } }) { log.items.append(.note(r.elsewhere ? .rewoundElsewhere : .rewound)) }
            log.suggestions = nil
            locate()
        case .providerChanged(let p):
            log.items.append(.note(.providerChanged(from: p.from, to: p.provider)))
        case .textDelta(let d):
            continueTurn(at: at, seq: event.seq)
            let thought = d.kind == .thought
            // Consecutive chunks of the same kind are one message.
            switch log.items.last {
            case .thought(let text, let was) where thought:
                log.items[log.items.count - 1] = .thought(text: text + d.text, at: was)
            case .assistant(let text, let was, let seq) where !thought:
                log.items[log.items.count - 1] = .assistant(text: text + d.text, at: was, seq: seq)
            default:
                log.items.append(thought ? .thought(text: d.text, at: at) : .assistant(text: d.text, at: at, seq: event.seq))
            }
        case .toolCall(let c):
            let index = tools[c.id]
            let found = index.map { log.items[$0] }
            // A tool that asks through a form, such as AskUserQuestion, shows as the form alone.
            if case .form = found { break }
            var old: ThreadLog.Tool?
            if case .tool(let t) = found { old = t }
            // A late update to a tool whose call is above where the log begins: it shows once that is read in.
            if partial && c.title.isEmpty && old == nil { break }
            // Late updates to a tool from an ended turn stay with it; only a new tool continues.
            if old == nil { continueTurn(at: at, seq: event.seq) }
            // Updates carry only what changed.
            let next = ThreadLog.Tool(
                id: c.id,
                title: c.title.isEmpty ? old?.title ?? "" : c.title,
                kind: c.kind.isEmpty ? old?.kind ?? "" : c.kind,
                status: c.status.isEmpty ? old?.status ?? "" : c.status,
                input: c.input.isEmpty ? old?.input ?? "" : c.input,
                output: c.output.isEmpty ? old?.output ?? "" : c.output,
                agents: c.agents.isEmpty ? old?.agents ?? [] : c.agents,
                images: c.images.isEmpty ? old?.images ?? [] : c.images,
                imagesSeq: c.images.isEmpty ? old?.imagesSeq ?? 0 : event.seq)
            if old != nil, let index {
                log.items[index] = .tool(next)
            } else {
                log.items.append(.tool(next))
                tools[c.id] = log.items.count - 1
            }
        case .permissionRequest(let p):
            log.items.append(.permission(.init(requestID: p.requestID, title: p.title, options: p.options)))
        case .formRequest(let p):
            let toolID = p.toolCallID.isEmpty ? nil : p.toolCallID
            let form = ThreadLog.Item.form(.init(requestID: p.requestID, message: p.message, schema: p.schema, url: p.url.isEmpty ? nil : p.url, toolID: toolID))
            // In place of the tool that asks, so the question is shown once, where it was asked.
            if let toolID, let i = tools[toolID], case .tool = log.items[i] {
                log.items[i] = form
            } else {
                log.items.append(form)
                if let toolID { tools[toolID] = log.items.count - 1 }
            }
        case .permissionResolved(let r):
            let answer = r.optionID.isEmpty ? "cancelled" : r.optionID
            guard let i = log.items.firstIndex(where: {
                switch $0 {
                case .permission(let p): p.requestID == r.requestID
                case .form(let f): f.requestID == r.requestID
                default: false
                }
            }) else { break }
            if case .permission(var p) = log.items[i] {
                p.answer = answer
                log.items[i] = .permission(p)
            } else if case .form(var f) = log.items[i] {
                f.answer = answer
                f.content = r.hasContent ? r.content : nil
                log.items[i] = .form(f)
            }
        case .turnStarted:
            log.items.append(.turn(.init(seq: event.seq, startedAt: at)))
            turn = log.items.count - 1
        case .turnEnded(let e):
            if turn >= 0, case .turn(var t) = log.items[turn] {
                t.endedAt = at
                log.items[turn] = .turn(t)
                // A compaction the agent never said the end of, as when it died, is over with the turn.
                for j in (turn + 1)..<log.items.count {
                    if case .compaction(var c) = log.items[j], c.status == "in_progress" {
                        c.status = "cancelled"
                        log.items[j] = .compaction(c)
                    }
                }
            }
            if !e.error.isEmpty {
                log.items.append(.error(text: e.error, at: at))
            } else if !e.stopReason.isEmpty, e.stopReason != "end_turn", e.stopReason != "host_restarted" {
                // Cut short by the host's restart and going on: the next turn says so.
                log.items.append(.note(.turnEnded(reason: e.stopReason)))
            }
        case .plan(let p):
            // A plan is sent whole each time it changes; the turn shows each of its plans once, as it stands.
            let asked = log.items.lastIndex(where: { if case .user = $0 { true } else { false } }) ?? -1
            let i = log.items.lastIndex(where: { if case .plan(let x) = $0 { x.id == p.id } else { false } }) ?? -1
            let plan = ThreadLog.Item.plan(.init(id: p.id, entries: p.entries, markdown: p.markdown.isEmpty ? nil : p.markdown))
            if p.removed {
                if i > asked {
                    log.items.remove(at: i)
                    locate()
                }
            } else if i > asked {
                log.items[i] = plan
            } else {
                log.items.append(plan)
            }
        case .notice(let n):
            log.items.append(.notice(severity: n.severity, title: n.title, description: n.description_p))
        case .compaction(let c):
            // Its end takes the place of its start.
            let next = ThreadLog.Item.compaction(.init(id: c.id, status: c.status, summary: c.summary, error: c.error))
            if let i = log.items.lastIndex(where: { if case .compaction(let x) = $0 { x.id == c.id } else { false } }) {
                log.items[i] = next
            } else {
                log.items.append(next)
            }
        case .promptSuggestions(let s):
            log.suggestions = s.suggestions.isEmpty ? nil : s.suggestions
        case .turnChanges(let c):
            log.items.append(.changes(.init(before: c.before, after: c.after, files: c.files, additions: c.additions, deletions: c.deletions)))
        case .modeChanged(let m):
            log.items.append(.note(m.mode == .terminal ? .toTerminal : .fromTerminal))
        case .raw(let r):
            log.items.append(.raw(method: r.method, json: r.hasParams ? Self.pretty(r.params) : ""))
        default:
            break
        }
    }

    static func pretty(_ value: Google_Protobuf_Value) -> String {
        guard let json = try? value.jsonUTF8Data(),
              let object = try? JSONSerialization.jsonObject(with: json, options: .fragmentsAllowed),
              let out = try? JSONSerialization.data(withJSONObject: object, options: [.prettyPrinted, .fragmentsAllowed, .withoutEscapingSlashes])
        else { return "" }
        return String(decoding: out, as: UTF8.self)
    }
}

// MARK: Laying out

extension ThreadLog {
    /// A turn's steps folded into one block, or an item standing on its own.
    public enum Block: Equatable, Sendable {
        case item(Item)
        case work(turn: Turn, work: [Item])
    }

    /// A workflow's agents stay in view, as they go on after the turn that started them.
    public static func isWork(_ item: Item) -> Bool {
        switch item {
        case .thought, .raw: true
        case .tool(let t): t.agents.isEmpty
        default: false
        }
    }

    /// Lays a transcript out for reading. Within each turn, the steps the agent took (thinking, tool calls,
    /// and what it said along the way) become one foldable block, and the turn's last message stands on its
    /// own as the answer. Questions to the user, errors and notes always stay in view.
    public static func blocks(_ items: [Item]) -> [Block] {
        var out: [Block] = []
        var i = 0
        while i < items.count {
            guard case .turn(let turn) = items[i] else {
                out.append(.item(items[i]))
                i += 1
                continue
            }
            var end = i + 1
            while end < items.count {
                if case .turn = items[end] { break }
                if case .user = items[end] { break }
                end += 1
            }
            let rest = Array(items[(i + 1)..<end])
            let isAssistant = { (it: Item) -> Bool in if case .assistant = it { true } else { false } }
            let answer = turn.endedAt == nil ? -1 : rest.lastIndex(where: isAssistant) ?? -1
            var folded = Set<Int>()
            for (j, it) in rest.enumerated() where j != answer && (isWork(it) || isAssistant(it)) { folded.insert(j) }
            if folded.contains(where: { isWork(rest[$0]) }) || turn.endedAt == nil {
                out.append(.work(turn: turn, work: folded.sorted().map { rest[$0] }))
            } else {
                folded.removeAll()
            }
            // What is not folded stays in its original order.
            for (j, it) in rest.enumerated() where j == answer || !folded.contains(j) { out.append(.item(it)) }
            i = end
        }
        return out
    }

    /// Keys for the blocks that stay with them as older turns are read in above, so one does not take
    /// over another's state (a step log left open). One without a mark of its own is keyed after the last
    /// block before it that has one.
    public static func keyed(_ list: [Block]) -> [(key: String, block: Block)] {
        var mark = "top"
        var n = 0
        var used = Set<String>()
        return list.map { b in
            let own: String? = switch b {
            case .work(let turn, _): "s\(turn.seq)"
            case .item(.user(let u)): "s\(u.seq)"
            case .item(.assistant(_, _, let seq)): "s\(seq)"
            case .item(.tool(let t)): "t\(t.id)"
            case .item(.permission(let p)): "p\(p.requestID)"
            case .item(.form(let f)): "p\(f.requestID)"
            default: nil
            }
            // A provider reusing an id is no reason to break the list.
            if let own, !used.contains(own) {
                used.insert(own)
                (mark, n) = (own, 0)
                return (own, b)
            }
            n += 1
            return ("\(mark)+\(n)", b)
        }
    }
}
