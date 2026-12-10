import Foundation

/// One file of a unified diff, as GitService.GetDiff gives it.
public struct DiffFile: Identifiable, Equatable, Sendable {
    public enum Change: Sendable { case modified, added, deleted, renamed }

    /// Where it is now, or was when deleted.
    public var path: String
    public var oldPath: String
    public var change: Change = .modified
    public var binary = false
    public var hunks: [DiffHunk] = []

    public var id: String { path }
    /// The letter git status uses for it.
    public var letter: String {
        switch change {
        case .modified: "M"
        case .added: "A"
        case .deleted: "D"
        case .renamed: "R"
        }
    }
    public var additions: Int { hunks.reduce(0) { $0 + $1.lines.filter { $0.kind == .added }.count } }
    public var deletions: Int { hunks.reduce(0) { $0 + $1.lines.filter { $0.kind == .removed }.count } }
    /// Too big to draw unasked: laying out thousands of rows, or a line of minified text, takes the app down.
    public var large: Bool {
        hunks.reduce(0) { $0 + $1.lines.count } > Self.largeLines || hunks.contains { $0.lines.contains { $0.text.utf8.count > Self.largeLine } }
    }
    public static let largeLines = 1000
    public static let largeLine = 2000
}

public struct DiffHunk: Equatable, Sendable {
    /// The @@ line, with the function git names after it.
    public var header: String
    public var lines: [DiffLine] = []

    /// Rows for a side-by-side view: each run of removed lines beside the added lines that follow it.
    public var sideBySide: [(old: DiffLine?, new: DiffLine?)] {
        var rows: [(old: DiffLine?, new: DiffLine?)] = []
        var removed: [DiffLine] = [], added: [DiffLine] = []
        func flush() {
            for i in 0..<max(removed.count, added.count) {
                rows.append((i < removed.count ? removed[i] : nil, i < added.count ? added[i] : nil))
            }
            (removed, added) = ([], [])
        }
        for line in lines {
            switch line.kind {
            case .removed:
                if !added.isEmpty { flush() }
                removed.append(line)
            case .added: added.append(line)
            case .context, .note:
                flush()
                rows.append((line, line))
            }
        }
        flush()
        return rows
    }
}

public struct DiffLine: Equatable, Sendable {
    public enum Kind: Sendable { case context, added, removed, note }
    public var kind: Kind
    /// Line numbers before and after; nil on the side the line is not on.
    public var old: Int?
    public var new: Int?
    public var text: String
}

public enum Diff {
    /// Every file of a `git diff` patch, in its order.
    public static func parse(_ patch: String) -> [DiffFile] {
        var files: [DiffFile] = []
        var oldLine = 0, newLine = 0
        for raw in patch.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(raw)
            if line.hasPrefix("diff --git ") {
                let (a, b) = gitPaths(String(line.dropFirst("diff --git ".count)))
                files.append(DiffFile(path: b, oldPath: a))
                continue
            }
            guard !files.isEmpty else { continue }
            let i = files.count - 1
            if files[i].hunks.isEmpty {
                // The file's header, before its first hunk.
                if line.hasPrefix("new file mode") { files[i].change = .added }
                else if line.hasPrefix("deleted file mode") { files[i].change = .deleted }
                else if line.hasPrefix("rename from ") { (files[i].oldPath, files[i].change) = (unquote(String(line.dropFirst(12))), .renamed) }
                else if line.hasPrefix("rename to ") { files[i].path = unquote(String(line.dropFirst(10))) }
                else if line.hasPrefix("Binary files ") || line.hasPrefix("GIT binary patch") { files[i].binary = true }
                else if line.hasPrefix("--- ") { if let p = sidePath(line, "a/") { files[i].oldPath = p } }
                else if line.hasPrefix("+++ ") { if let p = sidePath(line, "b/") { files[i].path = p } }
                if files[i].change == .deleted { files[i].path = files[i].oldPath }
            }
            if line.hasPrefix("@@") {
                let (o, n) = hunkStart(line)
                (oldLine, newLine) = (o, n)
                files[i].hunks.append(DiffHunk(header: line))
                continue
            }
            guard let h = files[i].hunks.indices.last, let first = line.first else { continue }
            let text = String(line.dropFirst())
            switch first {
            case "+":
                files[i].hunks[h].lines.append(DiffLine(kind: .added, new: newLine, text: text))
                newLine += 1
            case "-":
                files[i].hunks[h].lines.append(DiffLine(kind: .removed, old: oldLine, text: text))
                oldLine += 1
            case " ":
                files[i].hunks[h].lines.append(DiffLine(kind: .context, old: oldLine, new: newLine, text: text))
                (oldLine, newLine) = (oldLine + 1, newLine + 1)
            case "\\":
                files[i].hunks[h].lines.append(DiffLine(kind: .note, text: text.trimmingCharacters(in: .whitespaces)))
            default: break
            }
        }
        return files
    }

    /// shortcut: guesses test files from common naming conventions only, as the web UI does; upgrade to per-project patterns if a repository names its tests otherwise.
    public static func isTest(_ path: String) -> Bool {
        path.range(of: #"(^|/)(tests?|__tests__)/|_test\.go$|\.test\.[cm]?[jt]sx?$|\.spec\.[^/]+$"#, options: .regularExpression) != nil
    }

    /// "a/x b/x" from a diff --git line; a path with spaces is the same on both sides unless renamed, which its own lines say.
    static func gitPaths(_ s: String) -> (String, String) {
        let s = unquote(s)
        if s.hasPrefix("a/"), let r = s.range(of: " b/", options: .backwards) {
            return (String(s[s.index(s.startIndex, offsetBy: 2)..<r.lowerBound]), String(s[r.upperBound...]))
        }
        return (s, s)
    }

    /// The path of a --- or +++ line, nil for /dev/null.
    static func sidePath(_ line: String, _ prefix: String) -> String? {
        // A quoted path writes its tabs as \t, so a raw tab only ever starts the trailer.
        var p = String(line.dropFirst(4))
        if let tab = p.firstIndex(of: "\t") { p = String(p[..<tab]) }
        p = unquote(p)
        if p == "/dev/null" { return nil }
        return p.hasPrefix(prefix) ? String(p.dropFirst(2)) : p
    }

    /// Paths as git writes them: one with a quote, a backslash or a control character comes in
    /// quotes with C escapes, its octal ones being UTF-8 bytes. The host turns off quoting of
    /// other non-ASCII names, but an older host does not.
    static func unquote(_ s: String) -> String {
        var bytes = Array(s.utf8)[...], out: [UInt8] = [], quoted = false
        func octal(_ b: UInt8) -> Bool { (UInt8(ascii: "0")...UInt8(ascii: "7")).contains(b) }
        while let c = bytes.popFirst() {
            if c == UInt8(ascii: "\"") { quoted.toggle(); continue }
            guard quoted, c == UInt8(ascii: "\\"), let e = bytes.popFirst() else { out.append(c); continue }
            switch e {
            case _ where octal(e):
                var value = Int(e - UInt8(ascii: "0"))
                for _ in 0..<2 {
                    guard let d = bytes.first, octal(d) else { break }
                    value = value * 8 + Int(bytes.removeFirst() - UInt8(ascii: "0"))
                }
                out.append(UInt8(truncatingIfNeeded: value))
            case UInt8(ascii: "a"): out.append(0x07)
            case UInt8(ascii: "b"): out.append(0x08)
            case UInt8(ascii: "t"): out.append(0x09)
            case UInt8(ascii: "n"): out.append(0x0A)
            case UInt8(ascii: "v"): out.append(0x0B)
            case UInt8(ascii: "f"): out.append(0x0C)
            case UInt8(ascii: "r"): out.append(0x0D)
            default: out.append(e) // \" and \\
            }
        }
        return String(decoding: out, as: UTF8.self)
    }

    /// The first old and new line numbers of "@@ -12,3 +14,5 @@".
    static func hunkStart(_ line: String) -> (Int, Int) {
        let parts = line.split(separator: " ")
        func start(_ prefix: Character) -> Int {
            guard let p = parts.first(where: { $0.first == prefix }) else { return 1 }
            return Int(p.dropFirst().split(separator: ",").first ?? "") ?? 1
        }
        return (start("-"), start("+"))
    }
}
