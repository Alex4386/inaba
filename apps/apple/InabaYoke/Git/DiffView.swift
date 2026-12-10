import InabaAPI
import SwiftUI

/// One changed file's header: its letter, its path and its counts; tapping it folds the file.
struct DiffFileHeader: View {
    let file: DiffFile
    let folded: Bool
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            HStack(spacing: 8) {
                Image(systemName: "chevron.right")
                    .rotationEffect(.degrees(folded ? 0 : 90))
                    .foregroundStyle(.secondary)
                    .imageScale(.small)
                    .accessibilityHidden(true)
                DiffLetter(file: file)
                Text(verbatim: file.change == .renamed ? "\(file.oldPath) → \(file.path)" : file.path)
                    .font(.footnote.monospaced())
                    .lineLimit(2)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .environment(\.layoutDirection, .leftToRight)
                GitLineCounts(additions: file.additions, deletions: file.deletions)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .background(.bar)
        .accessibilityValue(folded ? Text("Collapsed") : Text("Expanded"))
        .accessibilityAddTraits(.isHeader)
        .contextMenu {
            Button("Copy Path", systemImage: "doc.on.doc") { UIPasteboard.general.string = file.path }
        }
    }
}

/// M, A, D or R, coloured as the change is, said as a word.
struct DiffLetter: View {
    let file: DiffFile

    var body: some View {
        Text(verbatim: file.letter)
            .font(.caption.monospaced().bold())
            .foregroundStyle(file.change == .added ? .green : file.change == .deleted ? .red : .secondary)
            .accessibilityLabel(label)
    }

    private var label: Text {
        switch file.change {
        case .modified: Text("Modified")
        case .added: Text("Added")
        case .deleted: Text("Deleted")
        case .renamed: Text("Renamed")
        }
    }
}

/// A file's hunks: monospaced, coloured by what each line did and by the file's language, with both line
/// numbers. Unwrapped, the lines scroll sideways together; side by side, each half wraps.
struct DiffBody: View {
    let file: DiffFile
    var split = false
    var wrap = false
    @State private var width: CGFloat = 0
    @Environment(\.colorScheme) private var scheme
    /// Each side's lines coloured by line number, and the file they were coloured from.
    @State private var coloured: (file: DiffFile, old: [Int: AttributedString], new: [Int: AttributedString])?

    struct ColourKey: Equatable {
        let file: DiffFile
        let dark: Bool
    }

    var body: some View {
        if file.binary {
            note(Text("A binary file; its change is not shown."))
        } else if file.hunks.isEmpty {
            note(Text("Nothing to show for this file."))
        } else if split || wrap {
            lines
        } else {
            ScrollView(.horizontal) {
                lines.frame(minWidth: width, alignment: .leading)
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        }
    }

    /// The widest line number's digits; once a body, as a long file has many rows.
    private var digits: Int {
        let top = file.hunks.lazy.flatMap(\.lines).map { max($0.old ?? 0, $0.new ?? 0) }.max() ?? 0
        return String(top).count
    }

    // Wrapped, the rows are built as they scroll near; unwrapped they scroll sideways together, so all are laid
    // out for the widest.
    @ViewBuilder private var lines: some View {
        let digits = self.digits
        Group {
            if split || wrap {
                LazyVStack(alignment: .leading, spacing: 0) { rows(digits) }
            } else {
                VStack(alignment: .leading, spacing: 0) { rows(digits) }
            }
        }
        .font(.footnote.monospaced())
        .environment(\.layoutDirection, .leftToRight)
        .task(id: ColourKey(file: file, dark: scheme == .dark)) { await colour() }
    }

    // Each side is coloured as one text, so a line keeps the comment or string a line above it on that side opened.
    private func colour() async {
        // A large file stays plain: colouring it all at once is what it is too big for.
        guard !file.large else { return }
        let file = file, dark = scheme == .dark
        let language = (file.path as NSString).pathExtension
        let all = file.hunks.flatMap(\.lines).filter { $0.kind != .note }
        let old = all.filter { $0.old != nil }, new = all.filter { $0.new != nil }
        async let o = Highlighter.lines(old.map(\.shown), language: language, dark: dark)
        async let n = Highlighter.lines(new.map(\.shown), language: language, dark: dark)
        // A side that could not be coloured shows plain without taking the other side with it.
        let (oc, nc) = await (o, n)
        guard oc != nil || nc != nil else { return }
        coloured = (file, Dictionary(zip(old.compactMap(\.old), oc ?? [])) { a, _ in a }, Dictionary(zip(new.compactMap(\.new), nc ?? [])) { a, _ in a })
    }

    private func coloured(_ line: DiffLine?) -> AttributedString? {
        guard let line, let c = coloured, c.file == file else { return nil }
        return line.kind == .removed ? line.old.flatMap { c.old[$0] } : line.new.flatMap { c.new[$0] }
    }

    @ViewBuilder private func rows(_ digits: Int) -> some View {
        ForEach(Array(file.hunks.enumerated()), id: \.offset) { _, hunk in
            Text(verbatim: hunk.header)
                .foregroundStyle(.secondary)
                .lineLimit(wrap || split ? nil : 1)
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.blue.opacity(0.1))
            if split {
                ForEach(Array(hunk.sideBySide.enumerated()), id: \.offset) { _, row in
                    HStack(alignment: .top, spacing: 0) {
                        DiffLineRow(line: row.old, coloured: coloured(row.old), side: .old, digits: digits, wrap: true)
                        Divider()
                        DiffLineRow(line: row.new, coloured: coloured(row.new), side: .new, digits: digits, wrap: true)
                    }
                }
            } else {
                ForEach(Array(hunk.lines.enumerated()), id: \.offset) { _, line in
                    DiffLineRow(line: line, coloured: coloured(line), side: .both, digits: digits, wrap: wrap)
                }
            }
        }
    }

    private func note(_ text: Text) -> some View {
        text.font(.footnote).foregroundStyle(.secondary).padding(12).frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// One line of a diff; in a side-by-side half, nil is the blank beside a line the other side has alone.
struct DiffLineRow: View {
    enum Side { case old, new, both }
    let line: DiffLine?
    /// Its text coloured by the file's language, once that is done.
    var coloured: AttributedString?
    let side: Side
    let digits: Int
    let wrap: Bool

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            if side != .new { number(line?.old) }
            if side != .old { number(line?.new) }
            Text(verbatim: sign).foregroundStyle(tint).padding(.horizontal, 4)
            Text(coloured ?? AttributedString(line?.shown ?? ""))
                .lineLimit(wrap ? nil : 1)
                .fixedSize(horizontal: !wrap, vertical: false)
                .italic(line?.kind == .note)
                .foregroundStyle(line?.kind == .note ? .secondary : .primary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(background)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibility)
    }

    private var sign: String {
        switch line?.kind {
        case .added: "+"
        case .removed: "−"
        default: " "
        }
    }

    private var tint: Color {
        switch line?.kind {
        case .added: .green
        case .removed: .red
        default: .secondary
        }
    }

    // Translucent, so the same tint reads on a light and a dark background.
    private var background: Color {
        switch line?.kind {
        case .added: .green.opacity(0.16)
        case .removed: .red.opacity(0.16)
        case nil: .secondary.opacity(0.08)
        default: .clear
        }
    }

    private func number(_ n: Int?) -> some View {
        let s = n.map(String.init) ?? ""
        return Text(verbatim: String(repeating: " ", count: max(0, digits - s.count)) + s)
            .foregroundStyle(.tertiary)
            .padding(.leading, 6)
    }

    private var accessibility: Text {
        guard let line else { return Text("No line") }
        let text = Text(verbatim: line.text)
        switch line.kind {
        case .added: return Text("Added, line \(line.new ?? 0): \(text)")
        case .removed: return Text("Removed, line \(line.old ?? 0): \(text)")
        case .context: return Text("Line \(line.new ?? 0): \(text)")
        case .note: return text
        }
    }
}

extension DiffLine {
    /// Its text as drawn, a tab as four spaces.
    var shown: String { text.replacingOccurrences(of: "\t", with: "    ") }
}
