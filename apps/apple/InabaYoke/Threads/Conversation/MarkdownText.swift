import InabaAPI
import SwiftUI
import UIKit

extension EnvironmentValues {
    /// What find in the conversation looks for, marked wherever it is drawn.
    @Entry var findQuery = ""
}

/// Markdown, inline only (emphasis, links, code), with what is being found marked.
func inlineMarkdown(_ text: String, find: String) -> AttributedString {
    let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace, failurePolicy: .returnPartiallyParsedIfPossible)
    var a = (try? AttributedString(markdown: text, options: options)) ?? AttributedString(text)
    mark(&a, find)
    return a
}

/// Plain text with what is being found marked.
func plain(_ text: String, find: String) -> AttributedString {
    var a = AttributedString(text)
    mark(&a, find)
    return a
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

    var body: some View {
        MarkdownBlocksView(blocks: MarkdownBlock.parse(text))
    }
}

struct MarkdownBlocksView: View {
    let blocks: [MarkdownBlock]
    @Environment(\.findQuery) private var find

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                view(block)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func view(_ block: MarkdownBlock) -> some View {
        switch block {
        case .heading(let level, let text):
            Text(inlineMarkdown(text, find: find))
                .font(level == 1 ? .title2.bold() : level == 2 ? .title3.bold() : level == 3 ? .headline : .subheadline.bold())
                .accessibilityAddTraits(.isHeader)
        case .paragraph(let text):
            Text(inlineMarkdown(text, find: find))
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
                        Text(inlineMarkdown(item.text, find: find))
                    }
                    .padding(.leading, CGFloat(item.depth) * 16)
                }
            }
        case .table(let header, let rows):
            ScrollView(.horizontal) {
                Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                    GridRow {
                        ForEach(Array(header.enumerated()), id: \.offset) { _, cell in Text(inlineMarkdown(cell, find: find)).bold() }
                    }
                    Divider()
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                        GridRow {
                            ForEach(Array(row.enumerated()), id: \.offset) { _, cell in Text(inlineMarkdown(cell, find: find)) }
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

/// Fenced code: monospaced, scrolling sideways rather than wrapping, with its language and a Copy button.
/// shortcut: not syntax-highlighted, and a mermaid diagram shows as its source; draw them if people miss it.
struct CodeBlock: View {
    let language: String
    let code: String
    @Environment(\.findQuery) private var find
    @State private var copied = false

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
                Text(plain(code, find: find))
                    .font(.footnote.monospaced())
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(12)
            }
        }
        .background(.quaternary.opacity(0.4), in: .rect(cornerRadius: 10))
        .environment(\.layoutDirection, .leftToRight)
        .task(id: copied) {
            guard copied else { return }
            try? await Task.sleep(for: .seconds(2))
            copied = false
        }
    }
}
