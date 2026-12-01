import Foundation

/// GitHub-flavoured markdown cut into the blocks a view draws one by one, as Foundation's parser reads it; what is
/// inside a block (emphasis, links, inline code) stays on its text. A fence still open, as an answer streams in, runs
/// to the end, as CommonMark has it.
public enum MarkdownBlock: Equatable, Sendable {
    case heading(level: Int, text: AttributedString)
    case paragraph(AttributedString)
    case code(language: String, code: String)
    case quote([MarkdownBlock])
    case list([ListItem])
    case table(header: [AttributedString], rows: [[AttributedString]])
    case rule

    /// An item: its marker ("•", "1." or a task's box) and what it holds, a list nested in it included.
    public struct ListItem: Equatable, Sendable {
        public var marker: String
        public var blocks: [MarkdownBlock]
    }

    public static func parse(_ text: String) -> [MarkdownBlock] {
        let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .full, failurePolicy: .returnPartiallyParsedIfPossible)
        guard let a = try? AttributedString(markdown: text, options: options) else { return [.paragraph(AttributedString(text))] }
        let leaves = a.runs[\.presentationIntent].map { intent, range in
            var text = AttributedString(a[range])
            // Where the text sits is what the blocks say now.
            text.presentationIntent = nil
            return Leaf(path: (intent?.components ?? []).reversed(), text: text)
        }
        return blocks(leaves[...], depth: 0)
    }

    /// A run of text with one presentation intent, and the blocks it sits in, outermost first.
    struct Leaf {
        var path: [PresentationIntent.IntentType]
        var text: AttributedString
    }

    static func blocks(_ leaves: ArraySlice<Leaf>, depth: Int) -> [MarkdownBlock] {
        groups(leaves, depth).map { group in
            let first = group[group.startIndex]
            guard depth < first.path.count else { return .paragraph(joined(group)) }
            switch first.path[depth].kind {
            case .header(let level):
                return .heading(level: level, text: joined(group))
            case .codeBlock(let language):
                var code = String(joined(group).characters)
                if code.hasSuffix("\n") { code.removeLast() }
                // The hint is the fence's whole info string; its language is the first word, as GFM reads it.
                return .code(language: language?.split(whereSeparator: \.isWhitespace).first.map(String.init) ?? "", code: code)
            case .thematicBreak:
                return .rule
            case .blockQuote:
                return .quote(blocks(group, depth: depth + 1))
            case .orderedList, .unorderedList:
                let ordered = first.path[depth].kind == .orderedList
                return .list(groups(group, depth + 1).map { item in
                    var inner = blocks(item, depth: depth + 2)
                    var marker = "•"
                    if ordered, case .listItem(let n) = item[item.startIndex].path[depth + 1].kind { marker = "\(n)." }
                    // GFM's task boxes have no intent of their own: they stay as "[ ] " at the start of the item.
                    if case .paragraph(var t) = inner.first, t.characters.count > 3 {
                        let box = String(t.characters.prefix(4))
                        if box == "[ ] " || box.lowercased() == "[x] " {
                            marker = box == "[ ] " ? "☐" : "☑"
                            t.removeSubrange(t.startIndex..<t.index(t.startIndex, offsetByCharacters: 4))
                            inner[0] = .paragraph(t)
                        }
                    }
                    return ListItem(marker: marker, blocks: inner)
                })
            case .table(let columns):
                // Every row as wide as the header, as GFM pads and cuts them.
                let rows = groups(group, depth + 1).map { row in
                    var cells = Array(repeating: AttributedString(), count: columns.count)
                    for cell in groups(row, depth + 2) {
                        if case .tableCell(let c) = cell[cell.startIndex].path[depth + 2].kind, cells.indices.contains(c) { cells[c] = joined(cell) }
                    }
                    return cells
                }
                return .table(header: rows.first ?? [], rows: Array(rows.dropFirst()))
            default:
                return .paragraph(joined(group))
            }
        }
    }

    /// The leaves cut where the block at `depth` changes.
    static func groups(_ leaves: ArraySlice<Leaf>, _ depth: Int) -> [ArraySlice<Leaf>] {
        func id(_ l: Leaf) -> Int { depth < l.path.count ? l.path[depth].identity : -1 }
        var out: [ArraySlice<Leaf>] = []
        var start = leaves.startIndex
        for i in leaves.indices where id(leaves[i]) != id(leaves[start]) {
            out.append(leaves[start..<i])
            start = i
        }
        if start < leaves.endIndex { out.append(leaves[start...]) }
        return out
    }

    static func joined(_ leaves: ArraySlice<Leaf>) -> AttributedString {
        leaves.reduce(into: AttributedString()) { $0.append($1.text) }
    }
}
