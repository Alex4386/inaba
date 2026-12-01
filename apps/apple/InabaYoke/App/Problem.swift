import Foundation
import InabaAPI
import SwiftUI

/// What went wrong, said for a person: the network's own failures in yoke's words (and language), the
/// server's errors as it put them.
enum Problem {
    static func describe(_ error: Error) -> String {
        if let e = error as? SingleSignOnError {
            switch e.reason {
            case "refused": return String(localized: "This account may not sign in to this server.")
            case "expired": return String(localized: "The sign-in took too long. Try again.")
            case "provider": return String(localized: "The sign-in provider did not answer as expected. Try again.")
            default: return String(localized: "The sign-in did not finish. Try again.")
            }
        }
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
            .background(.regularMaterial, in: .rect(cornerRadius: 12))
            .padding(.horizontal)
            .padding(.bottom, 8)
            .accessibilityAddTraits(.isStaticText)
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

/// The iPad's keyboard commands, for the window in front.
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
        // own Find items act on a text view's find interaction, which the transcript has not, so they stay off.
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
