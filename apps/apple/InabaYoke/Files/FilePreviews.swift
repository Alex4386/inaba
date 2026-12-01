import InabaAPI
import QuickLook
import Runestone
import SwiftUI
import TreeSitterBashRunestone
import TreeSitterCPPRunestone
import TreeSitterCRunestone
import TreeSitterCSSRunestone
import TreeSitterCSharpRunestone
import TreeSitterGoRunestone
import TreeSitterHTMLRunestone
import TreeSitterJSONRunestone
import TreeSitterJavaRunestone
import TreeSitterJavaScriptRunestone
import TreeSitterMarkdownInlineRunestone
import TreeSitterMarkdownRunestone
import TreeSitterPHPRunestone
import TreeSitterPythonRunestone
import TreeSitterRubyRunestone
import TreeSitterRustRunestone
import TreeSitterSQLRunestone
import TreeSitterSwiftRunestone
import TreeSitterTOMLRunestone
import TreeSitterTSXRunestone
import TreeSitterTypeScriptRunestone
import TreeSitterYAMLRunestone

/// Text as it is in the file, in Runestone's code view: monospaced, numbered, highlighted for its language and
/// scrolling sideways rather than wrapping, with the system's find. Read-only (still selectable) unless given a draft
/// to edit; a line asked for is selected and scrolled to.
struct CodeView: UIViewRepresentable {
    let text: String
    /// The file's path, whose name picks the language.
    let path: String
    var line: Int?
    var draft: Binding<String>?
    // Read so a change of text size redraws the view with fonts scaled to it.
    @Environment(\.dynamicTypeSize) private var size

    func makeUIView(context: Context) -> TextView {
        let view = TextView()
        view.backgroundColor = .systemBackground
        view.showLineNumbers = true
        view.lineSelectionDisplayType = .line
        view.isLineWrappingEnabled = false
        view.isFindInteractionEnabled = true
        view.alwaysBounceVertical = true
        view.autocorrectionType = .no
        view.autocapitalizationType = .none
        view.smartQuotesType = .no
        view.smartDashesType = .no
        view.smartInsertDeleteType = .no
        view.spellCheckingType = .no
        view.editorDelegate = context.coordinator
        return view
    }

    func updateUIView(_ view: TextView, context: Context) {
        let coordinator = context.coordinator
        coordinator.draft = draft
        view.isEditable = draft != nil
        // The draft echoes what was just typed; only text from outside (read, reloaded, discarded) is set again.
        let shown = draft?.wrappedValue ?? text
        if shown != coordinator.shown {
            (coordinator.shown, coordinator.size) = (shown, size)
            // shortcut: parsed on the main thread, a moment for a file near the 1 MiB read limit; move to a
            // background queue as Runestone suggests if that shows.
            if let language = coordinator.treeSitterLanguage(named: (path as NSString).pathExtension) {
                view.setState(TextViewState(text: shown, theme: CodeTheme(), language: language, languageProvider: coordinator))
            } else {
                view.setState(TextViewState(text: shown, theme: CodeTheme()))
            }
        } else if size != coordinator.size {
            coordinator.size = size
            view.theme = CodeTheme()
        }
        if let line, coordinator.line != line, draft == nil {
            coordinator.line = line
            // After the first layout, so there are lines to scroll to.
            DispatchQueue.main.async { view.goToLine(line - 1, select: .line) }
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    final class Coordinator: NSObject, TextViewDelegate, TreeSitterLanguageProvider {
        var draft: Binding<String>?
        var shown: String?
        var size: DynamicTypeSize?
        var line: Int?

        // Runestone's isEditable only keeps the keyboard away: text selected while reading still takes typing,
        // pasting and the edit menu's Replace, so those are refused until Edit, as is editing beginning at all.
        func textViewShouldBeginEditing(_ textView: TextView) -> Bool { draft != nil }

        func textView(_ textView: TextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            draft != nil
        }

        // The find bar's Replace, which Runestone refuses unless asked.
        func textView(_ textView: TextView, canReplaceTextIn highlightedRange: HighlightedRange) -> Bool { draft != nil }

        func textViewDidChange(_ textView: TextView) {
            // The find bar's Replace All does not ask first; while reading, the file's text is put back.
            guard let draft else {
                textView.text = shown ?? ""
                return
            }
            shown = textView.text
            draft.wrappedValue = textView.text
        }

        /// The language for a file extension, or for a name another language embeds (HTML's script and style,
        /// Markdown's inline text and fenced code); nil is plain text.
        func treeSitterLanguage(named name: String) -> TreeSitterLanguage? {
            switch name.lowercased() {
            case "sh", "bash", "zsh", "shell": .bash
            case "c", "h": .c
            case "cc", "cpp", "cxx", "c++", "hh", "hpp", "hxx": .cpp
            case "cs", "csharp", "c#": .cSharp
            case "css": .css
            case "go": .go
            case "html", "htm": .html
            case "java": .java
            case "js", "mjs", "cjs", "javascript": .javaScript
            case "jsx": .jsx
            case "json", "jsonc": .json
            case "md", "markdown": .markdown
            case "markdown_inline": .markdownInline
            case "php": .php
            case "py", "python": .python
            case "rb", "ruby": .ruby
            case "rs", "rust": .rust
            case "sql": .sql
            case "swift": .swift
            case "toml": .toml
            case "ts", "mts", "cts", "typescript": .typeScript
            case "tsx": .tsx
            case "yml", "yaml": .yaml
            default: nil
            }
        }
    }
}

/// Runestone's own theme, which follows light and dark, with its fonts scaled to the reader's text size.
private final class CodeTheme: Runestone.Theme {
    private let base = DefaultTheme()
    let font = UIFontMetrics(forTextStyle: .body).scaledFont(for: .monospacedSystemFont(ofSize: 14, weight: .regular))
    var lineNumberFont: UIFont { font }
    var textColor: UIColor { base.textColor }
    var gutterBackgroundColor: UIColor { base.gutterBackgroundColor }
    var gutterHairlineColor: UIColor { base.gutterHairlineColor }
    var lineNumberColor: UIColor { base.lineNumberColor }
    var selectedLineBackgroundColor: UIColor { base.selectedLineBackgroundColor }
    var selectedLinesLineNumberColor: UIColor { base.selectedLinesLineNumberColor }
    var selectedLinesGutterBackgroundColor: UIColor { base.selectedLinesGutterBackgroundColor }
    var invisibleCharactersColor: UIColor { base.invisibleCharactersColor }
    var pageGuideHairlineColor: UIColor { base.pageGuideHairlineColor }
    var pageGuideBackgroundColor: UIColor { base.pageGuideBackgroundColor }
    var markedTextBackgroundColor: UIColor { base.markedTextBackgroundColor }
    func textColor(for highlightName: String) -> UIColor? { base.textColor(for: highlightName) }
    func fontTraits(for highlightName: String) -> FontTraits { base.fontTraits(for: highlightName) }
    func highlightedRange(forFoundTextRange range: NSRange, ofStyle style: UITextSearchFoundTextStyle) -> HighlightedRange? {
        base.highlightedRange(forFoundTextRange: range, ofStyle: style)
    }
}

/// Markdown as it reads, drawn as answers are: headings, lists, tables, quotes and code, with inline marks and
/// links. A link to another file of the folder opens it there.
struct MarkdownPreview: View {
    let text: String
    let from: String
    let open: (String) -> Void

    var body: some View {
        ScrollView {
            MarkdownText(text: text)
                .padding()
                .textSelection(.enabled)
        }
        .environment(\.openURL, OpenURLAction { url in
            guard url.scheme == nil, let path = FileText.resolve(url.absoluteString, from: from) else { return .systemAction }
            open(path)
            return .handled
        })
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

/// A file in the system's previewer, Quick Look, set in the page rather than over it: pictures, PDFs, video,
/// audio, office documents and more, with the system's own zoom.
struct QuickLookPreview: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> QLPreviewController {
        let controller = QLPreviewController()
        controller.dataSource = context.coordinator
        return controller
    }

    func updateUIViewController(_ controller: QLPreviewController, context: Context) {
        context.coordinator.url = url
    }

    func makeCoordinator() -> Coordinator { Coordinator(url: url) }

    final class Coordinator: NSObject, QLPreviewControllerDataSource {
        var url: URL
        init(url: URL) { self.url = url }
        func numberOfPreviewItems(in controller: QLPreviewController) -> Int { 1 }
        func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> QLPreviewItem { url as NSURL }
    }
}
