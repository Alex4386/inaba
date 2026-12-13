import SafariServices
import InabaUI
import SwiftUI
import UIKit

/// A web page inside the app, as links in the conversation open.
struct SafariView: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> SFSafariViewController { SFSafariViewController(url: url) }
    func updateUIViewController(_ controller: SFSafariViewController, context: Context) {}
}

struct WebPage: Identifiable {
    let url: URL
    var id: URL { url }
}

/// An answer's text to select from, whose edit menu offers Quote, which puts the selection in the composer.
struct SelectTextSheet: View {
    @Environment(Conversation.self) private var conversation
    @Environment(\.dismiss) private var dismiss
    let text: String

    var body: some View {
        NavigationStack {
            SelectableText(text: text) { selected in
                conversation.quote(selected)
                dismiss()
            }
            .navigationTitle("Select Text")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .close) { CloseButton { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
    }
}

/// Text to read and select, a UITextView, which draws only what is on screen, so a very long text shows.
struct SelectableText: UIViewRepresentable {
    let text: String
    /// Offered in the edit menu as Quote; nil for text that is not quoted into the composer.
    var quote: ((String) -> Void)?

    func makeUIView(context: Context) -> UITextView {
        let view = UITextView()
        view.isEditable = false
        view.isSelectable = true
        view.font = .preferredFont(forTextStyle: .body)
        view.adjustsFontForContentSizeCategory = true
        view.textContainerInset = UIEdgeInsets(top: 16, left: 12, bottom: 16, right: 12)
        view.delegate = context.coordinator
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        if view.text != text { view.text = text }
        context.coordinator.quote = quote
    }

    func makeCoordinator() -> Coordinator { Coordinator(quote: quote) }

    final class Coordinator: NSObject, UITextViewDelegate {
        var quote: ((String) -> Void)?
        init(quote: ((String) -> Void)?) { self.quote = quote }

        func textView(_ textView: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu? {
            guard quote != nil, range.length > 0, let r = Range(range, in: textView.text) else { return nil }
            let selected = String(textView.text[r])
            let action = UIAction(title: String(localized: "Quote"), image: UIImage(systemName: "text.quote")) { [weak self] _ in self?.quote?(selected) }
            return UIMenu(children: [action] + suggestedActions)
        }
    }
}
