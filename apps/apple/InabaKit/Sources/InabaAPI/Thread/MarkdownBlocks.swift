import Foundation

/// GitHub-flavoured markdown cut into the blocks a view draws one by one; what is inside a block (emphasis,
/// links, inline code) is left to AttributedString. A fence still open, as an answer streams in, runs to the end.
public enum MarkdownBlock: Equatable, Sendable {
    case heading(level: Int, text: String)
    case paragraph(String)
    case code(language: String, code: String)
    case quote([MarkdownBlock])
    /// Each item: its marker ("•" or "1."), its depth, and its text.
    case list([ListItem])
    case table(header: [String], rows: [[String]])
    case rule

    public struct ListItem: Equatable, Sendable {
        public var marker: String
        public var depth: Int
        public var text: String
    }

    public static func parse(_ text: String) -> [MarkdownBlock] {
        let lines = text.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")
        var out: [MarkdownBlock] = []
        var paragraph: [String] = []
        var i = 0
        func flush() {
            if !paragraph.isEmpty { out.append(.paragraph(paragraph.joined(separator: "\n"))) }
            paragraph = []
        }
        while i < lines.count {
            let line = lines[i]
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if let fence = fence(trimmed) {
                flush()
                var code: [String] = []
                i += 1
                while i < lines.count, !closes(lines[i].trimmingCharacters(in: .whitespaces), fence.marker) {
                    code.append(lines[i])
                    i += 1
                }
                out.append(.code(language: fence.language, code: code.joined(separator: "\n")))
                i += 1
                continue
            }
            if trimmed.isEmpty {
                flush()
                i += 1
                continue
            }
            if let h = heading(trimmed) {
                flush()
                out.append(h)
                i += 1
                continue
            }
            if isRule(trimmed) {
                flush()
                out.append(.rule)
                i += 1
                continue
            }
            if trimmed.hasPrefix(">") {
                flush()
                var quoted: [String] = []
                while i < lines.count {
                    let t = lines[i].trimmingCharacters(in: .whitespaces)
                    guard t.hasPrefix(">") else { break }
                    var rest = t.dropFirst()
                    if rest.first == " " { rest = rest.dropFirst() }
                    quoted.append(String(rest))
                    i += 1
                }
                out.append(.quote(parse(quoted.joined(separator: "\n"))))
                continue
            }
            if trimmed.contains("|"), i + 1 < lines.count, isSeparator(lines[i + 1]) {
                flush()
                let header = cells(trimmed)
                var rows: [[String]] = []
                i += 2
                while i < lines.count {
                    let t = lines[i].trimmingCharacters(in: .whitespaces)
                    guard t.contains("|") else { break }
                    var row = cells(t)
                    // Every row as wide as the header, as GFM pads and cuts them.
                    row = Array((row + Array(repeating: "", count: max(0, header.count - row.count))).prefix(header.count))
                    rows.append(row)
                    i += 1
                }
                out.append(.table(header: header, rows: rows))
                continue
            }
            if listItem(line) != nil {
                flush()
                var items: [ListItem] = []
                while i < lines.count {
                    let l = lines[i]
                    if let item = listItem(l) {
                        items.append(item)
                    } else if !l.trimmingCharacters(in: .whitespaces).isEmpty, l.first == " " || l.first == "\t", !items.isEmpty {
                        // A wrapped line carries on the item above it.
                        items[items.count - 1].text += "\n" + l.trimmingCharacters(in: .whitespaces)
                    } else {
                        break
                    }
                    i += 1
                }
                out.append(.list(items))
                continue
            }
            paragraph.append(line)
            i += 1
        }
        flush()
        return out
    }

    static func fence(_ t: String) -> (marker: String, language: String)? {
        for m in ["```", "~~~"] where t.hasPrefix(m) {
            let run = t.prefix { $0 == m.first }
            return (String(run), t.dropFirst(run.count).trimmingCharacters(in: .whitespaces).components(separatedBy: " ").first ?? "")
        }
        return nil
    }

    static func closes(_ t: String, _ marker: String) -> Bool {
        t.hasPrefix(marker) && t.allSatisfy { $0 == marker.first }
    }

    static func heading(_ t: String) -> MarkdownBlock? {
        let hashes = t.prefix { $0 == "#" }.count
        guard (1...6).contains(hashes) else { return nil }
        let rest = t.dropFirst(hashes)
        guard rest.isEmpty || rest.first == " " else { return nil }
        var text = rest.trimmingCharacters(in: .whitespaces)
        // A closing run of #s is decoration.
        while text.hasSuffix("#") { text.removeLast() }
        return .heading(level: hashes, text: text.trimmingCharacters(in: .whitespaces))
    }

    static func isRule(_ t: String) -> Bool {
        let s = t.filter { $0 != " " }
        guard s.count >= 3, let c = s.first, "-*_".contains(c) else { return false }
        return s.allSatisfy { $0 == c }
    }

    static func isSeparator(_ line: String) -> Bool {
        let parts = cells(line.trimmingCharacters(in: .whitespaces))
        return !parts.isEmpty && parts.allSatisfy { p in
            let core = p.trimmingCharacters(in: CharacterSet(charactersIn: ":"))
            return !core.isEmpty && core.allSatisfy { $0 == "-" }
        }
    }

    static func cells(_ t: String) -> [String] {
        var s = Substring(t)
        if s.hasPrefix("|") { s = s.dropFirst() }
        if s.hasSuffix("|") { s = s.dropLast() }
        // An escaped bar is text in its cell.
        let marker = "\u{0}"
        return s.replacingOccurrences(of: "\\|", with: marker).components(separatedBy: "|").map {
            $0.replacingOccurrences(of: marker, with: "|").trimmingCharacters(in: .whitespaces)
        }
    }

    static func listItem(_ line: String) -> ListItem? {
        let indent = line.prefix { $0 == " " || $0 == "\t" }
        let depth = indent.reduce(0) { $0 + ($1 == "\t" ? 4 : 1) } / 2
        let rest = line.dropFirst(indent.count)
        if let c = rest.first, "-*+".contains(c), rest.dropFirst().first == " " {
            var text = String(rest.dropFirst(2))
            var marker = "•"
            // A task list's box, drawn as a box.
            if text.hasPrefix("[ ] ") { (marker, text) = ("☐", String(text.dropFirst(4))) }
            else if text.lowercased().hasPrefix("[x] ") { (marker, text) = ("☑", String(text.dropFirst(4))) }
            return ListItem(marker: marker, depth: depth, text: text)
        }
        let digits = rest.prefix { $0.isASCII && $0.isNumber }
        guard !digits.isEmpty, digits.count < 10 else { return nil }
        let after = rest.dropFirst(digits.count)
        guard let d = after.first, d == "." || d == ")", after.dropFirst().first == " " else { return nil }
        return ListItem(marker: "\(digits).", depth: depth, text: String(after.dropFirst(2)))
    }
}
