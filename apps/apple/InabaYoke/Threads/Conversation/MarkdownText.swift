import InabaAPI
import SwiftUI
import UIKit

extension EnvironmentValues {
    /// What find in the conversation looks for, marked wherever it is drawn.
    @Entry var findQuery = ""
    /// The open thread, whose host makes links of the paths in an agent's answer that name files; nil where Markdown
    /// is not the agent's, as a Markdown file's preview, whose paths are its own.
    @Entry var fileLinks: Conversation? = nil
}

/// Text with what is being found marked.
func marked(_ text: AttributedString, find: String) -> AttributedString {
    var a = text
    mark(&a, find)
    return a
}

/// Plain text with what is being found marked.
func plain(_ text: String, find: String) -> AttributedString {
    marked(AttributedString(text), find: find)
}

private func mark(_ a: inout AttributedString, _ query: String) {
    let q = query.trimmingCharacters(in: .whitespaces)
    guard !q.isEmpty else { return }
    var from = a.startIndex
    while from < a.endIndex, let r = a[from...].range(of: q, options: [.caseInsensitive, .diacriticInsensitive]) {
        a[r].backgroundColor = .yellow.opacity(0.45)
        from = r.upperBound
    }
}

/// An agent's answer as GitHub-flavoured markdown: headings, lists, tables, quotes and fenced code.
struct MarkdownText: View {
    let text: String
    @Environment(\.fileLinks) private var files
    @Environment(\.openURL) private var openURL
    /// The text as the host linked its file paths, and the text it was linked from.
    @State private var linked: (text: String, links: Inaba_V1_FindFileLinksResponse.Text)?
    /// A text was shown already: a new one is the answer streaming on.
    @State private var streaming = false

    var body: some View {
        let found = linked?.text == text && linked?.links.markdown.isEmpty == false ? linked?.links : nil
        MarkdownBlocksView(blocks: MarkdownBlock.parse(found?.markdown ?? text))
            .environment(\.openURL, OpenURLAction { url in
                // The host's links name the files it found, by their place in its list.
                if let found, url.scheme == "inaba-file", let n = Int(url.absoluteString.dropFirst("inaba-file:".count)), found.links.indices.contains(n) {
                    files?.openFile(found.links[n])
                } else {
                    openURL(url)
                }
                return .handled
            })
            .task(id: text) {
                guard let files else { return }
                if let done = files.linkedFiles(text) {
                    linked = (text, done)
                    return
                }
                // While the answer streams, asked once the text stops changing; a new text cancels the wait.
                if streaming { try? await Task.sleep(for: .milliseconds(500)) }
                streaming = true
                guard !Task.isCancelled, let done = await files.linkFiles(text) else { return }
                linked = (text, done)
            }
    }
}

struct MarkdownBlocksView: View {
    let blocks: [MarkdownBlock]
    var spacing: CGFloat = 10
    @Environment(\.findQuery) private var find

    var body: some View {
        VStack(alignment: .leading, spacing: spacing) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                view(block)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func view(_ block: MarkdownBlock) -> some View {
        switch block {
        case .heading(let level, let text):
            Text(marked(text, find: find))
                .font(level == 1 ? .title2.bold() : level == 2 ? .title3.bold() : level == 3 ? .headline : .subheadline.bold())
                .accessibilityAddTraits(.isHeader)
        case .paragraph(let text):
            Text(marked(text, find: find))
        case .code(let language, let code):
            CodeBlock(language: language, code: code)
        case .quote(let inner):
            HStack(alignment: .top, spacing: 10) {
                RoundedRectangle(cornerRadius: 1.5).fill(.quaternary).frame(width: 3)
                MarkdownBlocksView(blocks: inner).foregroundStyle(.secondary)
            }
        case .list(let items):
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(items.enumerated()), id: \.offset) { _, item in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(verbatim: item.marker).monospacedDigit().foregroundStyle(.secondary)
                        MarkdownBlocksView(blocks: item.blocks, spacing: 4)
                    }
                }
            }
        case .table(let header, let rows):
            ScrollView(.horizontal) {
                Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                    GridRow {
                        ForEach(Array(header.enumerated()), id: \.offset) { _, cell in Text(marked(cell, find: find)).bold() }
                    }
                    Divider()
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                        GridRow {
                            ForEach(Array(row.enumerated()), id: \.offset) { _, cell in Text(marked(cell, find: find)) }
                        }
                    }
                }
                .padding(10)
            }
            .background(.quaternary.opacity(0.4), in: .rect(cornerRadius: 10))
        case .rule:
            Divider()
        }
    }
}

/// Fenced code: monospaced, coloured by its language, scrolling sideways rather than wrapping, with its language
/// and a Copy button.
/// shortcut: a mermaid diagram shows as its source; draw it if people miss it.
struct CodeBlock: View {
    let language: String
    let code: String
    @Environment(\.findQuery) private var find
    @Environment(\.colorScheme) private var scheme
    @State private var copied = false
    /// The code coloured, with the code it was coloured from, as the code grows while an answer streams.
    @State private var coloured: (code: String, text: AttributedString)?

    /// The last colouring, with what the code grew by since then plain, so a streaming block does not flicker.
    private var shown: AttributedString {
        guard let c = coloured, code.hasPrefix(c.code) else { return AttributedString(code) }
        return c.text + AttributedString(code.dropFirst(c.code.count))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(verbatim: language.isEmpty ? " " : language).font(.caption.monospaced()).foregroundStyle(.secondary)
                Spacer()
                Button {
                    UIPasteboard.general.string = code
                    copied = true
                } label: {
                    Label(copied ? "Copied" : "Copy", systemImage: copied ? "checkmark" : "doc.on.doc")
                        .font(.caption)
                        .contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(.borderless)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            Divider()
            ScrollView(.horizontal) {
                Text(marked(shown, find: find))
                    .font(.footnote.monospaced())
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(12)
            }
        }
        .background(.quaternary.opacity(0.4), in: .rect(cornerRadius: 10))
        .environment(\.layoutDirection, .leftToRight)
        .task(id: [code, language, "\(scheme)"]) {
            // Each streamed token changes the code, and each colouring is an HTML import on the main thread, so once
            // coloured it is coloured again only when the code pauses; a new task cancels the wait.
            if coloured != nil {
                try? await Task.sleep(for: .milliseconds(250))
                guard !Task.isCancelled else { return }
            }
            if let text = await Highlighter.colour(code, language: language, dark: scheme == .dark) { coloured = (code, text) }
        }
        .task(id: copied) {
            guard copied else { return }
            try? await Task.sleep(for: .seconds(2))
            copied = false
        }
    }
}
