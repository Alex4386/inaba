import Foundation

/// Reading a file of a thread's folder for a person: tables out of CSV, and where a Markdown link leads.
public enum FileText {
    /// How a file opens rendered rather than as its source.
    public enum Preview: Sendable { case markdown, csv, tsv }

    public static func preview(_ path: String) -> Preview? {
        switch (path as NSString).pathExtension.lowercased() {
        case "md", "markdown": .markdown
        case "csv": .csv
        case "tsv": .tsv
        default: nil
        }
    }

    /// Rows of a CSV or TSV: quoted fields may hold the separator, doubled quotes and line breaks.
    public static func table(_ text: String, separator: Character) -> [[String]] {
        var rows: [[String]] = [], row: [String] = [], field = ""
        var quoted = false, wasQuoted = false
        var chars = text.makeIterator()
        var next = chars.next()
        while let c = next {
            next = chars.next()
            if quoted {
                if c == "\"" {
                    if next == "\"" { field.append("\""); next = chars.next() } else { quoted = false }
                } else { field.append(c) }
            } else if c == "\"", field.isEmpty, !wasQuoted {
                (quoted, wasQuoted) = (true, true)
            } else if c == separator {
                row.append(field)
                (field, wasQuoted) = ("", false)
            } else if c == "\n" || c == "\r\n" {
                row.append(field)
                rows.append(row)
                (row, field, wasQuoted) = ([], "", false)
            } else if c != "\r" {
                field.append(c)
            }
        }
        if !field.isEmpty || !row.isEmpty || wasQuoted {
            row.append(field)
            rows.append(row)
        }
        return rows
    }

    /// A Markdown block, for drawing each its own way; inline marks are left in the text.
    public enum Block: Equatable, Sendable {
        case heading(level: Int, text: String)
        case paragraph(String)
        case item(marker: String, text: String)
        case quote(String)
        case code(String)
        case rule
    }

    /// The blocks of a Markdown text: headings, paragraphs (lines run together), list items, quotes, fenced code, rules.
    public static func blocks(_ text: String) -> [Block] {
        var blocks: [Block] = [], para: [String] = [], code: [String]?
        func flush() {
            if !para.isEmpty { blocks.append(.paragraph(para.joined(separator: "\n"))) }
            para = []
        }
        for raw in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(raw).replacingOccurrences(of: "\r", with: "")
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
                if let c = code {
                    blocks.append(.code(c.joined(separator: "\n")))
                    code = nil
                } else {
                    flush()
                    code = []
                }
                continue
            }
            if code != nil { code?.append(line); continue }
            if trimmed.isEmpty { flush(); continue }
            if let m = trimmed.firstMatch(of: #/^(#{1,6})\s+(.*?)\s*#*$/#) {
                flush()
                blocks.append(.heading(level: m.1.count, text: String(m.2)))
            } else if trimmed.wholeMatch(of: #/([-*_])(\s*\1){2,}/#) != nil {
                flush()
                blocks.append(.rule)
            } else if let m = trimmed.firstMatch(of: #/^([-*+]|\d+[.)])\s+(.*)/#) {
                flush()
                let marker = m.1.first?.isNumber == true ? String(m.1) : "•"
                blocks.append(.item(marker: marker, text: String(m.2)))
            } else if trimmed.hasPrefix(">") {
                flush()
                let quoted = String(trimmed.dropFirst()).trimmingCharacters(in: .whitespaces)
                if case .quote(let q) = blocks.last { blocks[blocks.count - 1] = .quote(q + "\n" + quoted) } else { blocks.append(.quote(quoted)) }
            } else {
                para.append(trimmed)
            }
        }
        flush()
        if let c = code { blocks.append(.code(c.joined(separator: "\n"))) }
        return blocks
    }

    /// The folder path a link in the file at `from` points to; nil for a web or mail link, a #fragment, or one
    /// climbing above the root. "/x" is taken from the root, as on a forge.
    public static func resolve(_ link: String, from: String) -> String? {
        var target = link
        if let hash = target.firstIndex(of: "#") { target = String(target[..<hash]) }
        if let q = target.firstIndex(of: "?") { target = String(target[..<q]) }
        guard !target.isEmpty, URL(string: target)?.scheme == nil else { return nil }
        target = target.removingPercentEncoding ?? target
        var steps = target.hasPrefix("/") ? [] : from.split(separator: "/").dropLast().map(String.init)
        for step in target.split(separator: "/") {
            switch step {
            case ".": continue
            case "..":
                guard !steps.isEmpty else { return nil }
                steps.removeLast()
            default: steps.append(String(step))
            }
        }
        return steps.isEmpty ? nil : steps.joined(separator: "/")
    }
}
