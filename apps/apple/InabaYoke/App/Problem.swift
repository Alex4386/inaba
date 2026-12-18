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
            .modifier(BannerGlass())
            .padding(.horizontal)
            .padding(.bottom, 8)
            .accessibilityAddTraits(.isStaticText)
    }
}

/// A banner's glass: from iOS 26 concentric with the corners around it, as floating glass is; a fixed radius before it.
private struct BannerGlass: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            content.glass(in: ConcentricRectangle(corners: .concentric(minimum: 12), isUniform: true))
        } else {
            content.glass(in: .rect(cornerRadius: 12))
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
    /// Adds a host (Host › Add Host…).
    @Entry var addHost: (() -> Void)?
    /// The Host menu's commands for the host in front.
    @Entry var hostCommands: HostCommands?
    /// The Thread menu: the open thread's own menu, as its More menu has it.
    @Entry var threadMenu: (() -> AnyView)?
    /// Stops the running turn (⌘.), or sends what is typed now, stopping it (⌘Return); nil while no turn runs or the
    /// message box is not focused, so ⌘. keeps cancelling a sheet over it.
    @Entry var stopTurn: (() -> Void)?
    @Entry var sendNow: (() -> Void)?
    /// Opens the thread's Model and Options.
    @Entry var threadOptions: (() -> Void)?
}

extension View {
    /// A command of the window in front, as focusedSceneValue gives it to the menus and the keyboard; not on iPhone,
    /// which has no menu bar. Its tab bar draws each tab's screens by themselves, and a closure, never the same
    /// twice, given from two of them had each draw the other again without end: entering a host hung the app.
    // shortcut: an iPhone with a keyboard loses these commands' keys (⇧⌘N, ⌘K, ⌘F); values that compare equal would bring them back.
    /// The split view of iPad and the Mac drew the host's list again at each change too: the value given is held while
    /// what it offers is the same (WindowCommand), so a closure made again is not a change.
    @ViewBuilder func windowCommand<T>(_ key: WritableKeyPath<FocusedValues, T?>, _ value: T?) -> some View {
        if UIDevice.current.userInterfaceIdiom == .phone { self } else { modifier(WindowCommand(key: key, value: value)) }
    }
}

/// A command's value as first given, kept until what it offers changes: whether there is one, and for the Host menu
/// which of its items. Its closures act on the view's state, which they reach however old they are.
private struct WindowCommand<T>: ViewModifier {
    let key: WritableKeyPath<FocusedValues, T?>
    let value: T?
    @State private var held: (shape: [Bool], value: T?)?

    private var shape: [Bool] { (value as? HostCommands)?.shape ?? [value != nil] }

    func body(content: Content) -> some View {
        content
            .focusedSceneValue(key, held?.shape == shape ? held?.value : value)
            .onChange(of: shape, initial: true) { held = (shape, value) }
    }
}

/// What the Host menu does for the host in front; each left out where it cannot be done there.
struct HostCommands {
    var addProject: (() -> Void)?
    let allProjects: () -> Void
    var newTerminal: (() -> Void)?
    var settings: (() -> Void)?

    /// Which of its items there are.
    var shape: [Bool] { [true, addProject != nil, newTerminal != nil, settings != nil] }
}

/// The iPad's keyboard commands and the Mac's menus, for the window in front; on the Mac, Settings… (⌘,) is the only way into Settings.
struct YokeCommands: Commands {
    @FocusedValue(\.refresh) private var refresh
    @FocusedValue(\.showSettings) private var showSettings
    @FocusedValue(\.newThread) private var newThread
    @FocusedValue(\.search) private var search
    @FocusedValue(\.findInConversation) private var findInConversation
    @FocusedValue(\.findStep) private var findStep
    @FocusedValue(\.addHost) private var addHost
    @FocusedValue(\.hostCommands) private var host
    @FocusedValue(\.threadMenu) private var threadMenu
    @FocusedValue(\.stopTurn) private var stopTurn
    @FocusedValue(\.sendNow) private var sendNow
    @FocusedValue(\.threadOptions) private var threadOptions
    @AppStorage("projectSort") private var sort = ProjectSort.recent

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
        // Every toolbar and More menu command in the menu bar as well, as a toolbar can be hidden or changed, in
        // menus of their own after View, as Mail's Mailbox and Message: the host in front, then its open thread.
        CommandMenu("Host") {
            Button("Add Host…") { addHost?() }
                .disabled(addHost == nil)
            Divider()
            Button("Add Project…") { host?.addProject?() }
                .disabled(host?.addProject == nil)
            Button("All Projects") { host?.allProjects() }
                .disabled(host == nil)
            SortProjectsPicker(sort: $sort).pickerStyle(.menu)
            Divider()
            Button("New Terminal") { host?.newTerminal?() }
                .disabled(host?.newTerminal == nil)
            Divider()
            Button("Host Settings…") { host?.settings?() }
                .disabled(host?.settings == nil)
        }
        CommandMenu("Thread") {
            Button("Stop") { stopTurn?() }
                .keyboardShortcut(".")
                .disabled(stopTurn == nil)
            Button("Send Now") { sendNow?() }
                .keyboardShortcut(.return)
                .disabled(sendNow == nil)
            Button("Model and Options…") { threadOptions?() }
                .disabled(threadOptions == nil)
            if let threadMenu {
                Divider()
                threadMenu()
            }
        }
    }
}
