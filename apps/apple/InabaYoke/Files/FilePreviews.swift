import InabaAPI
import SwiftUI

/// Text as it is in the file: monospaced, numbered, scrolling sideways rather than wrapping, with a line asked for
/// marked and scrolled to.
struct CodeLines: View {
    let text: String
    var line: Int?
    @State private var lines: [Substring] = []

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView([.vertical, .horizontal]) {
                LazyVStack(alignment: .leading, spacing: 0) {
                    let digits = String(lines.count).count
                    ForEach(lines.indices, id: \.self) { i in
                        let n = String(i + 1)
                        HStack(alignment: .firstTextBaseline, spacing: 12) {
                            Text(verbatim: String(repeating: " ", count: digits - n.count) + n).foregroundStyle(.tertiary)
                            Text(verbatim: lines[i].replacingOccurrences(of: "\t", with: "    ")).fixedSize()
                        }
                        .padding(.horizontal, 8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(i + 1 == line ? Color.yellow.opacity(0.25) : .clear)
                        .id(i + 1)
                        .accessibilityElement(children: .ignore)
                        .accessibilityLabel(Text("Line \(i + 1): \(String(lines[i]))"))
                    }
                }
                .padding(.vertical, 8)
            }
            .font(.footnote.monospaced())
            .environment(\.layoutDirection, .leftToRight)
            .task(id: text) {
                lines = text.split(separator: "\n", omittingEmptySubsequences: false)
                if let line {
                    try? await Task.sleep(for: .milliseconds(50))
                    proxy.scrollTo(line, anchor: .center)
                }
            }
        }
    }
}

/// Markdown as it reads: headings, paragraphs, lists, quotes and code blocks, with inline marks and links.
/// A link to another file of the folder opens it there.
struct MarkdownPreview: View {
    let text: String
    let from: String
    let open: (String) -> Void

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                ForEach(Array(FileText.blocks(text).enumerated()), id: \.offset) { _, block in
                    view(block)
                }
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
            .textSelection(.enabled)
        }
        .environment(\.openURL, OpenURLAction { url in
            guard url.scheme == nil, let path = FileText.resolve(url.absoluteString, from: from) else { return .systemAction }
            open(path)
            return .handled
        })
    }

    @ViewBuilder
    private func view(_ block: FileText.Block) -> some View {
        switch block {
        case .heading(let level, let t):
            inline(t).font(level == 1 ? .title.bold() : level == 2 ? .title2.bold() : level == 3 ? .title3.bold() : .headline)
                .accessibilityAddTraits(.isHeader)
        case .paragraph(let t):
            inline(t)
        case .item(let marker, let t):
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: marker).foregroundStyle(.secondary)
                inline(t)
            }
            .padding(.leading, 8)
        case .quote(let t):
            inline(t).foregroundStyle(.secondary).padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(.quaternary).frame(width: 3) }
        case .code(let t):
            ScrollView(.horizontal) {
                Text(verbatim: t).font(.footnote.monospaced()).padding(10)
            }
            .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 8))
            .environment(\.layoutDirection, .leftToRight)
        case .rule:
            Divider()
        }
    }

    private func inline(_ s: String) -> Text {
        let a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))) ?? AttributedString(s)
        return Text(a)
    }
}

/// A CSV or TSV file as a table, its first row as the header.
struct TablePreview: View {
    let rows: [[String]]
    // shortcut: draws at most this many rows without virtualizing, as the web UI does; upgrade to a lazy grid if bigger tables matter.
    private let limit = 1000

    var body: some View {
        if rows.isEmpty {
            ContentUnavailableView("No Rows", systemImage: "tablecells")
        } else {
            ScrollView([.vertical, .horizontal]) {
                VStack(alignment: .leading, spacing: 8) {
                    Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 6) {
                        ForEach(Array(rows.prefix(limit).enumerated()), id: \.offset) { i, row in
                            GridRow {
                                ForEach(Array(row.enumerated()), id: \.offset) { _, cell in
                                    Text(verbatim: cell).fontWeight(i == 0 ? .semibold : .regular).lineLimit(3)
                                }
                            }
                            if i == 0 { Divider() }
                        }
                    }
                    if rows.count > limit {
                        Text("Showing the first \(limit) of \(rows.count) rows.").font(.footnote).foregroundStyle(.secondary)
                    }
                }
                .font(.footnote)
                .padding()
            }
        }
    }
}

/// A picture, fitted to the screen, pinched to zoom and double-tapped back.
struct ZoomableImage: View {
    let image: UIImage
    let label: String
    @State private var scale: CGFloat = 1
    @GestureState private var pinch: CGFloat = 1

    var body: some View {
        ScrollView([.horizontal, .vertical]) {
            Image(uiImage: image)
                .resizable()
                .scaledToFit()
                .containerRelativeFrame([.horizontal, .vertical]) { length, _ in length * scale * pinch }
                .accessibilityLabel(Text(verbatim: label))
        }
        .defaultScrollAnchor(.center)
        .gesture(
            MagnifyGesture()
                .updating($pinch) { v, state, _ in state = v.magnification }
                .onEnded { v in scale = min(max(scale * v.magnification, 1), 8) }
        )
        .onTapGesture(count: 2) { withAnimation { scale = scale > 1 ? 1 : 2 } }
    }
}
