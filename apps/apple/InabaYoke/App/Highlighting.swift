import HighlightSwift
import InabaAPI
import SwiftUI

/// Code coloured by its language with highlight.js, in GitHub's colours as the web's shiki draws it. Nil for a
/// language highlight.js does not know or for text too long to colour, and the code shows plain.
enum Highlighter {
    // One highlight.js for the app, as loading it reads its script.
    private static let shared = Highlight()
    // shortcut: colouring goes through an HTML import on the main thread, so a long text is left plain; colour it
    // in pieces if long files and diffs should be coloured too.
    private static let limit = 200_000
    // The library's light "Github" is base16's, which paints markup's < > / = near white; this is highlight.js's
    // GitHub Light, the twin of its GitHub Dark, with the backgrounds left out as the library leaves them out there.
    private static let githubLight = HighlightColors.custom(css: ".hljs{color:#24292e}.hljs-doctag,.hljs-keyword,.hljs-meta .hljs-keyword,.hljs-template-tag,.hljs-template-variable,.hljs-type,.hljs-variable.language_{color:#d73a49}.hljs-title,.hljs-title.class_,.hljs-title.class_.inherited__,.hljs-title.function_{color:#6f42c1}.hljs-attr,.hljs-attribute,.hljs-literal,.hljs-meta,.hljs-number,.hljs-operator,.hljs-selector-attr,.hljs-selector-class,.hljs-selector-id,.hljs-variable{color:#005cc5}.hljs-meta .hljs-string,.hljs-regexp,.hljs-string{color:#032f62}.hljs-built_in,.hljs-symbol{color:#e36209}.hljs-code,.hljs-comment,.hljs-formula{color:#6a737d}.hljs-name,.hljs-quote,.hljs-selector-pseudo,.hljs-selector-tag{color:#22863a}.hljs-subst{color:#24292e}.hljs-section{color:#005cc5;font-weight:700}.hljs-bullet{color:#735c0f}.hljs-emphasis{color:#24292e;font-style:italic}.hljs-strong{color:#24292e;font-weight:700}.hljs-addition{color:#22863a}.hljs-deletion{color:#b31d28}")

    static func colour(_ code: String, language: String, dark: Bool) async -> AttributedString? {
        guard !language.isEmpty, code.utf8.count <= limit,
              let r = try? await shared.request(code, mode: .languageAliasIgnoreIllegal(language.lowercased()), colors: dark ? .dark(.github) : githubLight),
              !r.isUndefined
        else { return nil }
        return r.attributedText
    }

    /// Each line coloured, read as one text so a line keeps the comment or string a line above it opened.
    static func lines(_ lines: [String], language: String, dark: Bool) async -> [AttributedString]? {
        // A new or deleted file has no lines on one side, and "" would come back as one empty line.
        if lines.isEmpty { return [] }
        guard let a = await colour(lines.joined(separator: "\n"), language: language, dark: dark) else { return nil }
        let out = FileText.lines(a)
        return out.count == lines.count ? out : nil
    }
}
