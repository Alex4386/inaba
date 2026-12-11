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
import WebKit

/// Text as it is in the file, in Runestone's code view: monospaced, numbered, highlighted for its language and
/// scrolling sideways rather than wrapping, with the system's find. Read-only (still selectable) unless given a draft
/// to edit; a line asked for is marked and scrolled to the middle.
struct CodeView: UIViewRepresentable {
    let text: String
    /// The file's path, whose name picks the language.
    let path: String
    var line: Int?
    var draft: Binding<String>?
    /// Opens the find bar each time it goes up.
    var finds = 0
    /// Text people write rather than code, as instructions: lines wrap, and are not numbered.
    var prose = false
    // Read so a change of text size redraws the view with fonts scaled to it.
    @Environment(\.dynamicTypeSize) private var size
    private static let markID = "line"

    func makeUIView(context: Context) -> CodeTextView {
        let view = CodeTextView()
        // Prose sits in a form's row: the row's own background and margins, no line marked as code's are.
        view.backgroundColor = prose ? .clear : .systemBackground
        view.showLineNumbers = !prose
        view.lineSelectionDisplayType = prose ? .disabled : .line
        view.isLineWrappingEnabled = prose
        if prose { view.textContainerInset = UIEdgeInsets(top: 11, left: 16, bottom: 11, right: 16) }
        view.isFindInteractionEnabled = true
        view.alwaysBounceVertical = true
        view.autocorrectionType = .no
        view.autocapitalizationType = .none
        view.smartQuotesType = .no
        view.smartDashesType = .no
        view.smartInsertDeleteType = .no
        view.spellCheckingType = .no
        view.editorDelegate = context.coordinator
        view.isAccessibilityElement = true
        view.accessibilityTraits = [.staticText, .causesPageTurn]
        view.accessibilityLabel = (path as NSString).lastPathComponent
        return view
    }

    func updateUIView(_ view: CodeTextView, context: Context) {
        let coordinator = context.coordinator
        coordinator.draft = draft
        // Undo would change the file being read; what was done while editing ends with it.
        if draft == nil, view.isEditable { view.undoManager?.removeAllActions() }
        view.isEditable = draft != nil
        // The draft echoes what was just typed; only text from outside (read, reloaded, discarded) is set again.
        let shown = draft?.wrappedValue ?? text
        let theme = CodeTheme(size: size)
        if shown != coordinator.shown {
            (coordinator.shown, coordinator.size) = (shown, size)
            // shortcut: parsed on the main thread, a moment for a file near the 1 MiB read limit, and each keystroke
            // copies and compares the whole text a few times; parse on a background queue as Runestone suggests, and
            // keep the draft in the view rather than a String, if large files lag.
            if let language = coordinator.treeSitterLanguage(named: (path as NSString).pathExtension) {
                view.setState(TextViewState(text: shown, theme: theme, language: language, languageProvider: coordinator))
            } else {
                view.setState(TextViewState(text: shown, theme: theme))
            }
        } else if size != coordinator.size {
            coordinator.size = size
            view.theme = theme
        }
        // The mark is of the file as read; an edit would move the text under it. Checked against what the view
        // shows, as closing the find bar clears every highlight, and only the mark's own entry is touched, so the
        // find bar's matches stay. Not while the find bar is open, which is redrawing them.
        let mark = line.flatMap { draft == nil ? view.range(ofLine: $0 - 1) : nil }
        let marked = view.highlightedRanges.first { $0.id == Self.markID }?.range
        if marked != mark, view.findInteraction?.isFindNavigatorVisible != true {
            view.highlightedRanges.removeAll { $0.id == Self.markID }
            if let mark { view.highlightedRanges.append(HighlightedRange(id: Self.markID, range: mark, color: .systemYellow.withAlphaComponent(0.25))) }
        }
        if let line, mark != nil, coordinator.line != line {
            coordinator.line = line
            // After the first layout, so there are lines to scroll to.
            DispatchQueue.main.async { view.center(line: line - 1) }
        }
        if finds != coordinator.finds {
            coordinator.finds = finds
            view.findInteraction?.presentFindNavigator(showingReplace: false)
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(finds: finds) }

    final class Coordinator: NSObject, TextViewDelegate, TreeSitterLanguageProvider {
        var draft: Binding<String>?
        var shown: String?
        var size: DynamicTypeSize?
        var line: Int?
        var finds: Int

        init(finds: Int) { self.finds = finds }

        // Runestone's isEditable only keeps the keyboard away: text selected while reading still takes typed and
        // marked text from a hardware keyboard, and the edit menu's Replace, so those are refused until Edit.
        func textView(_ textView: TextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
            draft != nil
        }

        // The find bar's Replace, which Runestone refuses unless asked.
        func textView(_ textView: TextView, canReplaceTextIn highlightedRange: HighlightedRange) -> Bool { draft != nil }

        func textViewDidChange(_ textView: TextView) {
            // shortcut: Runestone offers the find bar's Replace All and Undo without asking the delegate; while reading
            // they are put back here, so the button seems to work and does nothing. Hide Replace while reading if
            // Runestone lets its find bar be told.
            guard let draft else {
                textView.text = shown ?? ""
                return
            }
            // Read once: each read copies the whole text out of Runestone's storage.
            let text = textView.text
            shown = text
            draft.wrappedValue = text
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

/// Runestone's text view, read by VoiceOver line by line as a page of text, since Runestone draws its lines with no
/// accessibility of its own; with VoiceOver on, editing is in the system's text view instead (see FileView).
final class CodeTextView: TextView, UIAccessibilityReadingContent {
    /// The characters of a line, counted from 0, with its line break; nil past the last line.
    func range(ofLine index: Int) -> NSRange? {
        guard let start = location(at: TextLocation(lineNumber: index, column: 0)) else { return nil }
        let end = location(at: TextLocation(lineNumber: index + 1, column: 0)) ?? (text as NSString).length
        return NSRange(location: start, length: end - start)
    }

    /// Scrolls a line to the middle of the view, as far as the text reaches.
    func center(line index: Int) {
        guard goToLine(index), let range = range(ofLine: index), let rect = rect(of: range) else { return }
        let inset = adjustedContentInset
        let top = -inset.top, bottom = max(top, contentSize.height + inset.bottom - bounds.height)
        contentOffset.y = min(max(rect.midY - (bounds.height - inset.top - inset.bottom) / 2 - inset.top, top), bottom)
    }

    /// Where a range's first line is drawn, in this view's coordinates.
    private func rect(of range: NSRange) -> CGRect? {
        guard let input = subviews.first(where: { $0 is UITextInput }),
              let from = position(from: beginningOfDocument, offset: range.location),
              let to = position(from: from, offset: range.length),
              let textRange = textRange(from: from, to: to) else { return nil }
        return input.convert(firstRect(for: textRange), to: self)
    }

    func accessibilityLineNumber(for point: CGPoint) -> Int {
        guard let input = subviews.first(where: { $0 is UITextInput }),
              let position = closestPosition(to: convert(point, to: input)) else { return NSNotFound }
        return textLocation(at: offset(from: beginningOfDocument, to: position))?.lineNumber ?? NSNotFound
    }

    func accessibilityContent(forLineNumber lineNumber: Int) -> String? {
        guard let range = range(ofLine: lineNumber), let line = text(in: range) else { return nil }
        return String(localized: "Line \(lineNumber + 1): \(line.trimmingCharacters(in: .newlines))")
    }

    func accessibilityFrame(forLineNumber lineNumber: Int) -> CGRect {
        guard let range = range(ofLine: lineNumber), let rect = rect(of: range) else { return .zero }
        return UIAccessibility.convertToScreenCoordinates(rect, in: self)
    }

    func accessibilityPageContent() -> String? { text }

    // The system's Find menu (⌘F, ⌘G, ⇧⌘G), as UITextView answers it: Runestone has the find interaction but not
    // these actions. They reach here while the text holds the focus.
    override func find(_ sender: Any?) { findInteraction?.presentFindNavigator(showingReplace: false) }
    override func findAndReplace(_ sender: Any?) { findInteraction?.presentFindNavigator(showingReplace: isEditable) }
    override func findNext(_ sender: Any?) { findInteraction?.findNext() }
    override func findPrevious(_ sender: Any?) { findInteraction?.findPrevious() }
}

/// Runestone's own theme, which follows light and dark, with its fonts scaled to the reader's text size.
private final class CodeTheme: Runestone.Theme {
    private let base = DefaultTheme()
    let font: UIFont
    // Scaled for the size SwiftUI gives, which redraws the view, not the trait UIKit has at that moment.
    init(size: DynamicTypeSize) {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(size))
        font = UIFontMetrics(forTextStyle: .body).scaledFont(for: .monospacedSystemFont(ofSize: 14, weight: .regular), compatibleWith: traits)
    }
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
        // Its paths are the document's, not relative to the thread's folder as the host would link them.
        .environment(\.fileLinks, nil)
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

/// An SVG drawn as a picture, fitted and pinch-zoomed in a web view. An SVG may hold scripts and links, so it is
/// only ever an <img> from a data: URL, in a page with JavaScript off, no stored data and a policy that loads nothing.
/// It is on white, as most are drawn black on nothing and would vanish in Dark Mode.
struct SVGPreview: UIViewRepresentable {
    let text: String

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.defaultWebpagePreferences.allowsContentJavaScript = false
        let view = WKWebView(frame: .zero, configuration: config)
        view.isOpaque = false
        view.backgroundColor = .systemBackground
        return view
    }

    func updateUIView(_ view: WKWebView, context: Context) {
        guard context.coordinator.shown != text else { return }
        context.coordinator.shown = text
        view.loadHTMLString("""
            <!doctype html><html><head>
            <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">
            <meta name="viewport" content="width=device-width, initial-scale=1, minimum-scale=1, maximum-scale=10, user-scalable=yes">
            <style>html,body{margin:0;height:100%}body{display:flex;align-items:center;justify-content:center}img{max-width:100%;max-height:100vh;object-fit:contain;background:#fff}</style>
            </head><body><img src="data:image/svg+xml;base64,\(Data(text.utf8).base64EncodedString())"></body></html>
            """, baseURL: nil)
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    final class Coordinator {
        var shown: String?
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
