import Foundation
import InabaProto

/// What the thread view shows of a thread: its events folded into a conversation on the host (internal/threadlog),
/// streamed by ThreadService.SubscribeLog and kept here by applying each message.
public struct ThreadLog: Equatable, Sendable {
    public var items: [Item] = []
    /// The blocks as the host sent them, pointing at items by index.
    private var layout: [Inaba_V1_ThreadLogBlock] = []
    /// The newest event folded in, and the first read in: a thread opens at its last turns, and 1 means nothing is
    /// left above. 0 while there is none.
    public var lastSeq: UInt64 = 0
    public var firstSeq: UInt64 = 0
    /// The log begins after the thread's first event, as a long one opens at its last turns.
    public var partial = false
    /// What the agent offers the person to say next, until they say something.
    public var suggestions: [String]?
    /// Where a side chat (/side) forks: the message that began the last turn to end, so a side chat works while the
    /// agent is still on the current one; nil until a turn has ended.
    public var sideForkSeq: UInt64?

    public init() {}

    /// The turns that changed files, oldest first, as the changes view picks from them.
    public var turnChanges: [Inaba_V1_TurnChanges] {
        items.compactMap {
            guard case .changes(let c) = $0 else { return nil }
            return .with { ($0.before, $0.after, $0.files, $0.additions, $0.deletions) = (c.before, c.after, c.files, c.additions, c.deletions) }
        }
    }

    public enum Item: Equatable, Sendable {
        case user(User)
        case assistant(text: String, at: Date, seq: UInt64)
        case thought(text: String, at: Date)
        case error(text: String, at: Date)
        /// One of the agent's plans for the turn, as it last stood. id is empty for an agent that keeps one plan.
        case plan(Plan)
        /// Something the agent wants noticed, such as a limit coming up. sentTo is set where the thread's conversation,
        /// or its agent's message, was sent.
        case notice(severity: String, title: String, description: String, sentTo: Inaba_V1_SentTo?)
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
        /// A kind of item this app does not know, from a newer host: drawn as nothing, so the others keep their places.
        case unknown
    }

    public struct User: Equatable, Sendable {
        public var text: String
        public var at: Date
        public var seq: UInt64
        public var attachments: [Inaba_V1_Attachment]
        /// Set on a message another thread's agent sent through inaba.
        public var from: Inaba_V1_AgentFrom? = nil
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
        /// inaba asked the agent to stop a background task, the one named, as StopBackground does.
        case stopAsked(String)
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
        /// When the call began, nil from a host that does not say.
        public var at: Date?
        /// When it completed or failed: nil while it runs, or from a host that does not say.
        public var endedAt: Date?

        public init(id: String, title: String, kind: String, status: String, input: String, output: String, agents: [Inaba_V1_WorkflowAgent],
                    images: [Inaba_V1_Attachment] = [], imagesSeq: UInt64 = 0, at: Date? = nil, endedAt: Date? = nil) {
            (self.id, self.title, self.kind, self.status, self.input, self.output, self.agents) = (id, title, kind, status, input, output, agents)
            (self.images, self.imagesSeq, self.at, self.endedAt) = (images, imagesSeq, at, endedAt)
        }
    }

    public struct Permission: Equatable, Sendable {
        public var requestID: String
        public var title: String
        public var options: [Inaba_V1_PermissionRequest.Option]
        public var answer: String?
        /// Set on inaba's own question, whether its agent tools may reach another thread.
        public var reach: Inaba_V1_ReachAsk? = nil
    }

    /// A form the agent asks the person to fill in; answer is accept, decline or cancelled. url is set for one that
    /// opens a page, empty when that is not a web page, which is not opened. pairs are each question answered, with
    /// its answer.
    public struct Form: Equatable, Sendable {
        public var requestID: String
        public var message: String
        public var url: String?
        public var answer: String?
        public var fields: [FormSchema.Field]
        public var pairs: [Inaba_V1_FormPair]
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

    /// Applies one of SubscribeLog's messages, in the order host.proto's SubscribeLogResponse gives, and returns where
    /// the items it added begin: those at or past it are new.
    @discardableResult
    public mutating func apply(_ d: Inaba_V1_ThreadLogDelta) -> Int {
        let old = items.count
        // Entries come in order, and every index past the old count is among them, so the new ones are appended.
        items.removeSubrange(min(Int(d.itemCount), items.count)...)
        for e in d.items {
            let i = Int(e.index), item = Item(e.item)
            if i < items.count { items[i] = item } else { items.append(item) }
        }
        layout.removeSubrange(min(Int(d.blockCount), layout.count)...)
        for b in d.blocks {
            let i = Int(b.index)
            if i < layout.count { layout[i] = b.block } else { layout.append(b.block) }
        }
        (lastSeq, firstSeq, partial) = (d.lastSeq, d.firstSeq, d.partial)
        suggestions = d.hasSuggestions ? d.suggestions.texts : nil
        sideForkSeq = d.sideForkSeq == 0 ? nil : d.sideForkSeq
        // No further than the end: a rewind or a removed plan shortens the log.
        return min(old, items.count)
    }

    /// The request that follows this log again once its stream broke: the same stretch, from its first event (one
    /// event back from just past it lands there, as that is where a turn or message began), the whole thread when it
    /// is all in, or its last turns, tail events back, before anything is.
    public func subscription(_ threadID: String, tail: UInt32) -> Inaba_V1_SubscribeLogRequest {
        var req = Inaba_V1_SubscribeLogRequest()
        req.threadID = threadID
        if lastSeq == 0 {
            req.tail = tail
        } else if firstSeq > 1 {
            (req.beforeSeq, req.tail) = (firstSeq + 1, 1)
        }
        return req
    }
}

private func date(_ has: Bool, _ t: Google_Protobuf_Timestamp) -> Date { has ? t.date : Date() }

extension ThreadLog.Item {
    /// An item as the host sent it; times it did not have are now, as the host leaves them unset.
    init(_ p: Inaba_V1_ThreadLogItem) {
        switch p.kind {
        case .user(let u): self = .user(.init(text: u.text, at: date(u.hasAt, u.at), seq: u.seq, attachments: u.attachments, from: u.hasFrom ? u.from : nil))
        case .assistant(let t): self = .assistant(text: t.text, at: date(t.hasAt, t.at), seq: t.seq)
        case .thought(let t): self = .thought(text: t.text, at: date(t.hasAt, t.at))
        case .error(let t): self = .error(text: t.text, at: date(t.hasAt, t.at))
        case .plan(let x): self = .plan(.init(id: x.id, entries: x.entries, markdown: x.hasMarkdown ? x.markdown : nil))
        case .notice(let n): self = .notice(severity: n.severity, title: n.title, description: n.description_p, sentTo: n.hasSentTo ? n.sentTo : nil)
        case .compaction(let c): self = .compaction(.init(id: c.id, status: c.status, summary: c.summary, error: c.error))
        case .note(let n):
            switch n.kind {
            case .rewound: self = .note(.rewound)
            case .rewoundElsewhere: self = .note(.rewoundElsewhere)
            case .providerChanged: self = .note(.providerChanged(from: n.from, to: n.to))
            case .turnEnded: self = .note(.turnEnded(reason: n.reason))
            case .toTerminal: self = .note(.toTerminal)
            case .fromTerminal: self = .note(.fromTerminal)
            case .stopAsked: self = .note(.stopAsked(n.to))
            default: self = .unknown
            }
        case .restarted(let r): self = .restarted(at: date(r.hasAt, r.at))
        case .tool(let t):
            self = .tool(.init(id: t.id, title: t.title, kind: t.kind, status: t.status, input: t.input, output: t.output, agents: t.agents,
                               images: t.images, imagesSeq: t.imagesSeq, at: date(t.hasAt, t.at), endedAt: date(t.hasEndedAt, t.endedAt)))
        case .permission(let x):
            self = .permission(.init(requestID: x.requestID, title: x.title, options: x.options, answer: x.hasAnswer ? x.answer : nil, reach: x.hasReach ? x.reach : nil))
        case .form(let f):
            self = .form(.init(requestID: f.requestID, message: f.message, url: f.hasURL ? f.url : nil, answer: f.hasAnswer ? f.answer : nil,
                               fields: f.fields.map(FormSchema.Field.init), pairs: f.pairs))
        case .raw(let r): self = .raw(method: r.method, json: r.json)
        case .changes(let c): self = .changes(.init(before: c.before, after: c.after, files: c.files, additions: c.additions, deletions: c.deletions))
        case .turn(let t): self = .turn(.init(seq: t.seq, startedAt: date(t.hasStartedAt, t.startedAt), endedAt: t.hasEndedAt ? t.endedAt.date : nil, own: t.own))
        case nil: self = .unknown
        }
    }
}

// MARK: Laying out

extension ThreadLog {
    /// A turn's steps folded into one block, or an item standing on its own.
    public enum Block: Equatable, Sendable {
        case item(Item)
        case work(turn: Turn, work: [Item])
    }

    /// A workflow's agents stay in view, as they go on after the turn that started them. As internal/threadlog's IsWork,
    /// for the watch to fold the steps a log read partway into a turn begins with.
    public static func isWork(_ item: Item) -> Bool {
        switch item {
        case .thought, .raw: true
        case .tool(let t): t.agents.isEmpty
        default: false
        }
    }

    /// The items laid out for reading, as the host laid them out: a turn's steps folded into one block, its answer,
    /// questions, errors and notes on their own. Each with a key that stays with it as older turns are read in above,
    /// so one does not take over another's state (a step log left open).
    public var blocks: [(key: String, block: Block)] {
        let at = { (i: UInt32) -> Item? in items.indices.contains(Int(i)) ? items[Int(i)] : nil }
        return layout.compactMap { b in
            switch b.kind {
            case .item(let i): return at(i).map { (b.key, .item($0)) }
            case .work(let w):
                guard case .turn(let turn)? = at(w.turn) else { return nil }
                return (b.key, .work(turn: turn, work: w.items.compactMap(at)))
            case nil: return nil
            }
        }
    }
}
