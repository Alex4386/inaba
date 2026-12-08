import Foundation
import InabaProto

/// A thread kept current from its own event stream (web/src/lib/thread-meta.ts): most events say all they
/// change, so the thread need not be read again after each.
public enum ThreadMeta {
    /// The host's titleFrom: a title is its first line, cut short.
    public static func titleFrom(_ text: String) -> String {
        let line = Array((text.trimmingCharacters(in: .whitespacesAndNewlines).split(separator: "\n", omittingEmptySubsequences: false).first.map(String.init) ?? "").unicodeScalars)
        var out = String.UnicodeScalarView()
        out.append(contentsOf: line.count > 80 ? Array(line[..<79]) : line)
        return String(out) + (line.count > 80 ? "…" : "")
    }

    /// What an event changes on its thread, as the host's own bookkeeping does; false when it changes nothing kept here.
    static func change(_ t: inout Inaba_V1_Thread, _ event: Inaba_V1_Event) -> Bool {
        switch event.payload {
        case .optionsChanged(let p): t.options = p.options
        case .commandsChanged(let p): t.commands = p.commands
        case .usageChanged(let p): t.usage = p.usage
        case .layoutChanged(let p): t.layout = p.layout
        case .modeChanged(let p): t.mode = p.mode
        case .providerChanged(let p): t.provider = p.provider
        case .threadTitle(let p):
            // Someone's own name for the thread stays.
            let title = titleFrom(p.title)
            if t.named || title.isEmpty { return false }
            t.title = title
        case .turnStarted:
            (t.status, t.activity, t.lastTurnFailed) = (.running, "", false)
        case .turnEnded(let p):
            (t.status, t.activity, t.lastTurnFailed) = (.idle, "", !p.error.isEmpty)
        case .permissionRequest, .formRequest:
            t.status = .waiting
        case .permissionResolved:
            guard t.status == .waiting else { return false }
            t.status = .running
        case .toolCall(let p):
            guard !p.title.isEmpty else { return false }
            t.activity = p.title
        default:
            return false
        }
        return true
    }

    /// The thread with the events after its lastSeq applied.
    public static func withEvents(_ thread: Inaba_V1_Thread, _ events: [Inaba_V1_Event]) -> Inaba_V1_Thread {
        var next = thread
        for e in events where e.seq > next.lastSeq {
            if change(&next, e) { next.lastSeq = e.seq }
        }
        return next
    }

    /// Whether the thread has to be read again for what events change but do not carry: the queue, background agents,
    /// the tasks waited on, a rewind.
    public static func needsRead(_ events: [Inaba_V1_Event]) -> Bool {
        events.contains {
            switch $0.payload {
            case .userMessage, .turnEnded, .rewound, .providerChanged, .queueChanged: true
            case .toolCall(let p): !p.agents.isEmpty || p.hasBackground
            default: false
            }
        }
    }
}
