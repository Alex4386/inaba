import Foundation

/// Reading a file of a thread's folder for a person: tables out of CSV, and where a Markdown link leads.
public enum FileText {
    /// How a file opens rendered rather than as its source.
    public enum Preview: Sendable { case markdown, csv, tsv, svg }

    public static func preview(_ path: String) -> Preview? {
        switch (path as NSString).pathExtension.lowercased() {
        case "md", "markdown": .markdown
        case "csv": .csv
        case "tsv": .tsv
        case "svg": .svg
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

    /// A text cut at its line breaks, each line keeping its attributes: code coloured as one text (so a line keeps
    /// the comment or string a line above opened) and drawn a line a row.
    public static func lines(_ text: AttributedString) -> [AttributedString] {
        var out: [AttributedString] = []
        var start = text.startIndex
        for i in text.characters.indices where text.characters[i] == "\n" {
            out.append(AttributedString(text[start..<i]))
            start = text.index(afterCharacter: i)
        }
        out.append(AttributedString(text[start...]))
        return out
    }

    /// The folder path a link in the file at `from` points to; nil for a web or mail link, a #fragment, or one
    /// climbing above the root. "/x" is taken from the root, as on a forge.
    public static func resolve(_ link: String, from: String) -> String? {
        var target = link
        if let hash = target.firstIndex(of: "#") { target = String(target[..<hash]) }
        if let q = target.firstIndex(of: "?") { target = String(target[..<q]) }
        guard !target.isEmpty, URL(string: target)?.scheme == nil else { return nil }
        target = target.removingPercentEncoding ?? target
        // A file outside the thread's folder is opened by its full path, which its relative links keep.
        let root = from.hasPrefix("/") && !target.hasPrefix("/") ? "/" : ""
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
        return steps.isEmpty ? nil : root + steps.joined(separator: "/")
    }
}
