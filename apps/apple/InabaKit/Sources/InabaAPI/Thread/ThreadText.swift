import Foundation
import InabaProto
#if canImport(LibinabaYoke)
import LibinabaYoke
#endif

/// What the thread view does with text: quoting, plans, finding (web/src/lib/thread-text.ts).
public enum ThreadText {
    /// A selection as a markdown blockquote, with a blank line after it for the reply.
    public static func quote(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
            .components(separatedBy: .newlines)
            .map { $0.isEmpty ? ">" : "> \($0)" }
            .joined(separator: "\n") + "\n\n"
    }

    /// The plan as a markdown task list.
    public static func planMarkdown(_ entries: [Inaba_V1_Plan.Entry]) -> String {
        entries.map { "- [\($0.status == "completed" ? "x" : " ")] \($0.content)\($0.status == "in_progress" ? " (in progress)" : "")" }.joined(separator: "\n")
    }

    /// Where a query is found in a text, case- and diacritic-insensitively, without overlaps.
    public static func matches(of query: String, in text: String) -> [Range<String.Index>] {
        guard !query.isEmpty else { return [] }
        var out: [Range<String.Index>] = []
        var from = text.startIndex
        while let r = text.range(of: query, options: [.caseInsensitive, .diacriticInsensitive], range: from..<text.endIndex) {
            out.append(r)
            from = r.upperBound
        }
        return out
    }

    /// The text of an item a reader can find: what was said, and what the tools did. A tool's input and output
    /// are left out, as its row keeps them folded away; as on the web, only what is drawn is counted.
    public static func searchable(_ item: ThreadLog.Item) -> [String] {
        switch item {
        case .user(let u): [u.text]
        case .assistant(let text, _, _), .thought(let text, _), .error(let text, _): [text]
        case .tool(let t): [t.title]
        case .notice(_, let title, let description, _): [title, description]
        case .compaction(let c): [c.summary, c.error]
        case .permission(let p): [p.title]
        case .form(let f): [f.message]
        case .plan(let p): p.markdown.map { [$0] } ?? p.entries.map(\.content)
        default: []
        }
    }
}

/// What the composer checks before anything leaves the device (web/src/lib/composer-input.ts).
public enum ComposerInput {
    /// shortcut: the host sets no limit on message text, so this is a guess at what agents take in one prompt.
    public static let maxPromptChars = 200_000
    /// Past this the length is shown, so a paste that went wrong is noticed before it is sent.
    public static let warnPromptChars = 50_000

    #if canImport(LibinabaYoke)
    /// The host's caps on a message's files, from its own Go (libinaba), so the error is shown here and not after the upload.
    static let limits = (try? Inaba_V1_AttachmentLimits(serializedBytes: libinaba(Data()) { _, _, out, n in inaba_attachment_limits(out, n) })) ?? .init()
    public static var maxAttachments: Int { Int(limits.maxCount) }
    public static var maxImageBytes: Int { Int(limits.maxImageBytes) }
    public static var maxFileBytes: Int { Int(limits.maxFileBytes) }
    public static var maxTotalBytes: Int { Int(limits.maxTotalBytes) }
    public static var maxUploadPieceBytes: Int { Int(limits.maxUploadPieceBytes) }

    /// Whether a file goes in its message itself, as an image the agent is shown, beside the inline bytes the message
    /// carries already (libinaba); any other file is uploaded ahead of it (AttachmentUpload).
    public static func inline(size: Int, mimeType: String, inlineHeld: Int) -> Bool {
        Array(mimeType.utf8).withUnsafeBufferPointer {
            inaba_attachment_inline(Int64(size), $0.baseAddress, $0.count, Int64(inlineHeld))
        } == 1
    }

    public typealias Problem = Inaba_V1_AttachmentProblem

    /// Why a file cannot join the attachments already held (their count and data size), by the host's own rule
    /// (libinaba), or nil when it can.
    public static func problem(size: Int, mimeType: String, heldCount: Int, heldBytes: Int) -> Problem? {
        let code = Array(mimeType.utf8).withUnsafeBufferPointer {
            inaba_attachment_problem(Int64(size), $0.baseAddress, $0.count, Int64(heldCount), Int64(heldBytes))
        }
        let problem = Problem(rawValue: Int(code)) ?? .unspecified
        return problem == .unspecified ? nil : problem
    }
    #endif

    /// The bytes attachments held take toward the total; an uploaded file the host wrote out keeps its size, not its data.
    public static func bytes(_ held: [Inaba_V1_Attachment]) -> Int {
        held.reduce(0) { $0 + $1.data.count + Int($1.size) }
    }

    /// inaba's own slash commands, handled by the thread view instead of the agent.
    public static let builtins = ["side", "clear", "model", "compact"]
    /// Commands that need no text after them run as soon as they are picked.
    public static let runsAtOnce: Set<String> = ["clear", "model", "compact"]

    /// The built-in command a message is, with the text after it; nil for an ordinary prompt.
    public static func builtin(_ message: String) -> (command: String, arg: String)? {
        let text = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard text.hasPrefix("/") else { return nil }
        let end = text.firstIndex(where: \.isWhitespace) ?? text.endIndex
        let name = String(text[text.index(after: text.startIndex)..<end])
        guard builtins.contains(name) else { return nil }
        return (name, text[end...].trimmingCharacters(in: .whitespacesAndNewlines))
    }

    public enum Trigger: Equatable, Sendable {
        case command(query: String)
        /// start is where the @ is.
        case file(query: String, start: String.Index)
    }

    /// The token being typed at the end that asks for suggestions: "/name" at the start, or "@path" after a space.
    /// shortcut: read at the end of the text, not at the caret, as the text field does not say where that is.
    public static func trigger(_ text: String) -> Trigger? {
        if text.hasPrefix("/"), !text.contains(where: \.isWhitespace) { return .command(query: String(text.dropFirst())) }
        guard let at = text.lastIndex(of: "@") else { return nil }
        let query = text[text.index(after: at)...]
        guard !query.contains(where: \.isWhitespace), !query.contains("@") else { return nil }
        if at != text.startIndex, !text[text.index(before: at)].isWhitespace { return nil }
        return .file(query: String(query), start: at)
    }

    /// The files a message names with @path, each once, as attachments the agent reads by path.
    public static func mentions(_ message: String) -> [Inaba_V1_Attachment] {
        var seen = Set<String>()
        return message.split(whereSeparator: \.isWhitespace).compactMap { word in
            guard word.hasPrefix("@"), word.count > 1, !word.dropFirst().contains("@") else { return nil }
            let path = String(word.dropFirst())
            guard seen.insert(path).inserted else { return nil }
            var a = Inaba_V1_Attachment()
            (a.name, a.path) = (path, path)
            return a
        }
    }
}
