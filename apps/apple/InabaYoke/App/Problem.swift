import Foundation
import InabaAPI
import InabaUI
import SwiftUI

/// What went wrong, said for a person: the network's own failures in yoke's words (and language), the
/// server's errors as it put them.
enum Problem {
    static func describe(_ error: Error) -> String {
        if error is AppSignInError { return String(localized: "The sign-in did not finish. Try again.") }
        if let url = urlError(error) {
            switch url.code {
            case .appTransportSecurityRequiresSecureConnection:
                return String(localized: "This server needs HTTPS. Plain http works only on your local network.")
            case .notConnectedToInternet, .networkConnectionLost, .dataNotAllowed:
                return String(localized: "You're offline.")
            case .serverCertificateUntrusted, .serverCertificateHasBadDate, .serverCertificateHasUnknownRoot, .serverCertificateNotYetValid:
                return String(localized: "The server's certificate isn't trusted.")
            default:
                return String(localized: "Can't reach the server. Check its address and your connection.")
            }
        }
        if let e = error as? ConnectError {
            if [.unavailable, .deadlineExceeded].contains(e.code) { return String(localized: "Can't reach the server. Check its address and your connection.") }
            // The server's own words are for API clients; to the person, the sign-in is what ended.
            if e.code == .unauthenticated { return String(localized: "You've been signed out.") }
            if let message = e.message, !message.isEmpty { return message }
        }
        return error.localizedDescription
    }

    /// The URLSession failure under an error, if it is one.
    private static func urlError(_ error: Error) -> URLError? {
        if let u = error as? URLError { return u }
        if let e = error as? ConnectError { return e.exception.flatMap(urlError) }
        let ns = error as NSError
        return ns.domain == NSURLErrorDomain ? URLError(URLError.Code(rawValue: ns.code)) : nil
    }
}

extension View {
    /// An action that failed, told in an alert; clearing the text closes it.
    func problemAlert(_ problem: Binding<String?>) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { problem.wrappedValue != nil }, set: { if !$0 { problem.wrappedValue = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(verbatim: problem.wrappedValue ?? "")
        }
    }
}

/// A problem shown over a list that still has what it read before, as a refresh that failed.
struct ProblemBanner: View {
    let text: String

    var body: some View {
        Label(text, systemImage: "exclamationmark.triangle.fill")
            .font(.footnote)
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(BannerMaterial())
            .padding(.horizontal)
            .padding(.bottom, 8)
            .accessibilityAddTraits(.isStaticText)
    }
}

/// A banner's material, not glass, as it only informs: from iOS 26 concentric with the corners around it; a fixed
/// radius before it.
private struct BannerMaterial: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            content.material(in: ConcentricRectangle(corners: .concentric(minimum: 12), isUniform: true))
        } else {
            content.material(in: .rect(cornerRadius: 12))
        }
    }
}

extension FocusedValues {
    /// Reloads what the window shows (⌘R).
    @Entry var refresh: (() -> Void)?
    /// Opens Settings (⌘,).
    @Entry var showSettings: (() -> Void)?
    /// Starts a thread on the host in front (⇧⌘N); nil while it has no project to start one in.
    @Entry var newThread: (() -> Void)?
    /// Focuses the search of the host's threads in front (⌘K, as the web UI's palette; no system command has it).
    @Entry var search: (() -> Void)?
    /// Opens the find bar of the conversation in front (⌘F).
    @Entry var findInConversation: (() -> Void)?
    /// Moves to the next (1) or previous (-1) match of the conversation in front (⌘G, ⇧⌘G); nil while nothing matches.
    @Entry var findStep: ((Int) -> Void)?
}

/// The iPad's keyboard commands and the Mac's menus, for the window in front; on the Mac, Settings… (⌘,) is the only way into Settings.
struct YokeCommands: Commands {
    @FocusedValue(\.refresh) private var refresh
    @FocusedValue(\.showSettings) private var showSettings
    @FocusedValue(\.newThread) private var newThread
    @FocusedValue(\.search) private var search
    @FocusedValue(\.findInConversation) private var findInConversation
    @FocusedValue(\.findStep) private var findStep

    var body: some Commands {
        // Beside the system's New Window, which keeps ⌘N.
        CommandGroup(after: .newItem) {
            Button("New Thread") { newThread?() }
                .keyboardShortcut("n", modifiers: [.command, .shift])
                .disabled(newThread == nil)
        }
        CommandGroup(replacing: .appSettings) {
            Button("Settings…") { showSettings?() }
                .keyboardShortcut(",")
                .disabled(showSettings == nil)
        }
        CommandGroup(after: .toolbar) {
            Button("Refresh") { refresh?() }
                .keyboardShortcut("r")
                .disabled(refresh == nil)
            Button("Search") { search?() }
                .keyboardShortcut("k")
                .disabled(search == nil)
        }
        // After, not replacing, the system's text editing group, so its Spelling and Substitutions stay. The system's
        // own Find items act on a text view's find interaction, which the transcript has not; they take the same keys
        // for a file's text, so the conversation leaves these off while one shows (ConversationScreen).
        CommandGroup(after: .textEditing) {
            Button("Find in Conversation") { findInConversation?() }
                .keyboardShortcut("f")
                .disabled(findInConversation == nil)
            Button("Next Match") { findStep?(1) }
                .keyboardShortcut("g")
                .disabled(findStep == nil)
            Button("Previous Match") { findStep?(-1) }
                .keyboardShortcut("g", modifiers: [.command, .shift])
                .disabled(findStep == nil)
        }
    }
}
