import ApplicationServices
import InabaBridge
import ServiceManagement
import SwiftUI

@main
struct InabaApp: App {
    @NSApplicationDelegateAdaptor private var delegate: AppDelegate
    @State private var host = Host.shared
    @State private var access = Access.shared
    @State private var tools = Tools.shared

    init() {
        Self.takeOverOldIdentity()
        // Signed in, the host starts with the app; signed out, it says so and waits.
        // The terminal's inaba comes first, without holding up the host while macOS asks for a password.
        Task { @MainActor in
            MoveToApplications.offer()
            CommandLineTool.shared.repair()
            Task { await CommandLineTool.shared.installAtLaunch() }
            Host.shared.start()
        }
    }

    var body: some Scene {
        MenuBarExtra {
            MenuPanel().environment(host).environment(access)
        } label: {
            // The label is there from launch on: it opens the dashboard once the launch is known.
            LaunchLabel(connected: host.status.connected)
        }
        .menuBarExtraStyle(.window)

        // The app's window, opened with a launch the person made; the menu bar keeps it running once it is closed.
        Window("Inaba", id: DashboardView.windowID) {
            DashboardView().environment(host).environment(access).environment(tools)
        }
        .defaultLaunchBehavior(.suppressed)
        // The app menu's About inaba, while the dashboard puts the app in the menu bar: the same panel as the menu bar's.
        .commands {
            CommandGroup(replacing: .appInfo) { Button("About Inaba") { showAbout() } }
        }

        // The first launch walks through signing in and the tools, once.
        Window("Welcome to Inaba", id: Setup.windowID) {
            SetupView().environment(host).environment(access).environment(tools)
        }
        .windowStyle(.hiddenTitleBar)
        .windowResizability(.contentSize)
        .defaultLaunchBehavior(Setup.done ? .suppressed : .presented)

        Settings {
            SettingsView().environment(host).environment(access).environment(tools)
        }
    }
}

/// Every way of quitting (⌘Q, the Dock, logging out, the panel's Quit) stops the host cleanly
/// first, so its agents and terminals end as a stop ends them rather than with the process.
final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // macOS marks the open event of a login item's launch.
        let event = NSAppleEventManager.shared().currentAppleEvent
        Launch.atLogin = event?.eventID == kAEOpenApplication
            && event?.paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
        Launch.settle()
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        // A relaunch stopped the host before opening the new Inaba: this one goes at once, or both stay open.
        if MainActor.assumeIsolated({ Host.shared.relaunching }) { return .terminateNow }
        Task.detached {
            inaba_stop()
            await MainActor.run { NSApp.reply(toApplicationShouldTerminate: true) }
        }
        return .terminateLater
    }
}

/// The dashboard opens with a launch the person made, once the setup is behind them; not at login,
/// where the menu bar is enough. Which comes first, the launch's event or the menu bar's label, varies.
@MainActor enum Launch {
    static var atLogin: Bool?
    static var openDashboard: (() -> Void)?
    static var labelSeen = false

    static func settle() {
        guard let atLogin, let open = openDashboard else { return }
        openDashboard = nil
        if !atLogin, Setup.done { open() }
    }
}

/// The menu bar's ears, which hand the launch a way to open the dashboard.
private struct LaunchLabel: View {
    let connected: Bool
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Image.ears(filled: connected)
            .onAppear {
                // Once: the label appears again as the menu bar redraws.
                guard !Launch.labelSeen else { return }
                Launch.labelSeen = true
                Launch.openDashboard = { openWindow(id: DashboardView.windowID) }
                Launch.settle()
            }
    }
}

extension InabaApp {
    /// The app was me.alex4386.inaba before it was me.alex4386.inaba.client: its settings are taken
    /// over once, and the setup opens again, as macOS gives a new identity none of the old one's
    /// Screen Recording and Accessibility.
    static func takeOverOldIdentity() {
        let defaults = UserDefaults.standard
        guard !defaults.bool(forKey: "identity.migrated") else { return }
        defaults.set(true, forKey: "identity.migrated")
        guard let old = defaults.persistentDomain(forName: "me.alex4386.inaba"), !old.isEmpty else { return }
        // Not what the old identity was asked or granted: macOS asks this one again (asked.*, Full Disk Access).
        for (key, value) in old where defaults.object(forKey: key) == nil && !key.hasPrefix("asked.") && key != "setup.disk" {
            defaults.set(value, forKey: key)
        }
        Setup.done = false
        // Open at login is kept by identity too; the switch says so until it is on again.
        defaults.set(true, forKey: "identity.loginItemLost")
    }
}

/// The system's About panel, with the version the host runs and where the project lives.
@MainActor func showAbout() {
    let small = NSFont.systemFont(ofSize: NSFont.smallSystemFontSize)
    let centered = NSMutableParagraphStyle()
    centered.alignment = .center
    let credits = NSMutableAttributedString(string: String(localized: "Coding agents on this Mac, from anywhere.") + "\n\n",
                                            attributes: [.font: small, .foregroundColor: NSColor.secondaryLabelColor])
    let links = [(String(localized: "Source code"), "https://github.com/Alex4386/inaba"), (String(localized: "Report an issue"), "https://github.com/Alex4386/inaba/issues")]
    for (i, (title, url)) in links.enumerated() {
        if i > 0 { credits.append(NSAttributedString(string: "   ", attributes: [.font: small])) }
        credits.append(NSAttributedString(string: title, attributes: [.font: small, .link: URL(string: url)!]))
    }
    credits.addAttribute(.paragraphStyle, value: centered, range: NSRange(location: 0, length: credits.length))
    var options: [NSApplication.AboutPanelOptionKey: Any] = [.credits: credits]
    // The build the host runs is the one an update replaces; the bundle's own number is only the project's.
    let version = Host.shared.status.version
    if !version.isEmpty { options[.applicationVersion] = version; options[.version] = "" }
    NSApp.orderFrontStandardAboutPanel(options: options)
    NSApp.activate()
}

// MARK: - The host's state, as a colour and a sentence

extension Inaba_V1_EmbedStatus {
    var title: String {
        switch state {
        case .running: return attached ? String(localized: "Run by another inaba") : connected ? String(localized: "Connected") : String(localized: "Connecting…")
        case .starting: return String(localized: "Starting…")
        case .failed: return signedOut ? String(localized: "Not signed in") : String(localized: "Stopped")
        case .restart: return String(localized: "Restarting…")
        default: return String(localized: "Off")
        }
    }

    var detail: String {
        if !hostName.isEmpty { return String(localized: "\(hostName) on \(URL(string: server)?.host() ?? server)") }
        return signedOut ? String(localized: "Sign in to connect this Mac") : ""
    }

    var tint: Color {
        switch state {
        case .running: return connected || attached ? .green : .orange
        case .starting, .restart: return .yellow
        case .failed: return signedOut ? .gray : .red
        default: return .gray
        }
    }

    /// What stopped the host, when it is more than not being signed in (which has its own button).
    var failure: String { state == .failed && !signedOut ? error : "" }
}

extension Host {
    /// What the panels show under the host's state: what stopped it, or, once it was signed in, why it is not any more.
    var problem: String { status.signedOut ? (signedOutMidSession ? status.error : "") : status.failure }

    var signInTitle: LocalizedStringKey { status.signedOut && !signedOutMidSession ? "Sign In…" : "Sign In Again…" }

    /// The setup at its sign-in step, signed in or not; the caller opens its window.
    func askSignIn() {
        Setup.done = false
        signInAgain = true
    }
}

/// Why signing in is not offered here: a host the CLI runs is signed in by the CLI.
struct SignInElsewhere: View {
    var body: some View {
        Text("Another inaba on this Mac runs this host, such as the CLI's: sign it in there, with inaba login.")
            .font(.caption).foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}

extension Badge {
    /// The host's badge, as the menu bar and Settings show it.
    init(host st: Inaba_V1_EmbedStatus, size: CGFloat) {
        self.init(image: .ears(filled: st.connected, size: size * 0.5), on: st.state == .running, tint: st.tint, size: size)
    }
}

/// The switch that starts and stops the host; there is nothing to start before signing in.
struct HostToggle: View {
    @Environment(Host.self) private var host

    var body: some View {
        Toggle("Host", isOn: Binding(get: { host.running }, set: { $0 ? host.start() : host.stop() }))
            .toggleStyle(.switch).labelsHidden()
            .disabled(host.status.signedOut)
    }
}

// MARK: - The menu bar panel

struct MenuPanel: View {
    @Environment(Host.self) private var host
    @Environment(Access.self) private var access
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        let st = host.status
        VStack(spacing: 10) {
            glassGroup {
                VStack(spacing: 8) {
                    HStack(spacing: 10) {
                        Badge(host: st, size: 34)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(st.title).font(.headline)
                            if !st.detail.isEmpty { Text(st.detail).font(.caption).foregroundStyle(.secondary).lineLimit(1) }
                        }
                        Spacer(minLength: 4)
                        HostToggle()
                    }
                    .padding(10)
                    .glass(in: .rect(cornerRadius: 16))

                    // The desktop's two permissions matter only while its module is on.
                    if host.desktopWanted {
                        HStack(spacing: 8) {
                            tile("Screen", access.capture ? "Shared" : "Not allowed", "rectangle.inset.filled.on.rectangle", access.capture, ask: access.askCapture)
                            tile("Control", access.input ? "Allowed" : "Not allowed", "cursorarrow.rays", access.input, ask: access.askInput)
                        }
                    }
                }
            }

            if !host.problem.isEmpty {
                Label(host.problem, systemImage: "exclamationmark.triangle.fill")
                    .font(.caption).foregroundStyle(.red).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            if st.signedOut {
                Button {
                    host.askSignIn()
                    show(Setup.windowID)
                } label: { Label(host.signInTitle, systemImage: "person.crop.circle.badge.plus").frame(maxWidth: .infinity) }
                    .prominentGlassButton().controlSize(.large)
                    .disabled(st.attached)
                if st.attached { SignInElsewhere().frame(maxWidth: .infinity, alignment: .leading) }
            } else {
                Button { host.openWebUI() } label: { Label("Open Inaba", systemImage: "safari").frame(maxWidth: .infinity) }
                    .prominentGlassButton().controlSize(.large)
            }
            Button { show(DashboardView.windowID) } label: { Label("Dashboard", systemImage: "rectangle.split.2x1").frame(maxWidth: .infinity) }
                .glassButton().controlSize(.large)

            HStack {
                Button("Settings…") {
                    openSettings()
                    NSApp.activate()
                }
                Spacer()
                Button("About Inaba") { showAbout() }
                Spacer()
                Button("Quit") { NSApp.terminate(nil) }
                .keyboardShortcut("q")
            }
            .buttonStyle(.borderless).font(.callout)
        }
        .padding(12)
        .frame(width: 300)
        // The module may have been turned on or off from the web since.
        .task { await host.loadModules() }
    }

    /// One of the desktop's two permissions; a missing one is asked for, as Settings asks.
    private func tile(_ title: LocalizedStringKey, _ detail: LocalizedStringKey, _ symbol: String, _ on: Bool, ask: @escaping () -> Void) -> some View {
        Button {
            if !on { ask() }
        } label: {
            HStack(spacing: 8) {
                Badge(symbol: symbol, on: on, tint: .blue)
                VStack(alignment: .leading, spacing: 0) {
                    Text(title).font(.callout.weight(.semibold))
                    Text(detail).font(.caption2).foregroundStyle(on ? Color.secondary : Color.orange)
                }
                Spacer(minLength: 0)
            }
            .padding(8)
            .contentShape(.rect)
            .glass(in: .rect(cornerRadius: 14))
        }
        .buttonStyle(.plain)
        .help(on ? "" : "Set it up")
    }

    private func show(_ id: String) {
        openWindow(id: id)
        NSApp.activate()
    }
}

// MARK: - Screen Recording and Accessibility, as macOS says now

@MainActor @Observable
final class Access {
    static let shared = Access()

    private(set) var capture = CGPreflightScreenCaptureAccess()
    private(set) var input = AXIsProcessTrusted()
    private(set) var disk = Access.fullDisk()

    private init() {
        // Granted in System Settings while inaba runs: no notification says so, so look again.
        Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { _ in
            Task { @MainActor in Access.shared.refresh() }
        }
    }

    func refresh() {
        let c = CGPreflightScreenCaptureAccess(), i = AXIsProcessTrusted(), d = Access.fullDisk()
        if c != capture { capture = c }
        if i != input { input = i }
        if d != disk { disk = d }
    }

    /// The first time, macOS's own prompt puts inaba in the Screen Recording list and offers the
    /// settings; after that it stays silent, so the settings open straight away.
    /// macOS asks to reopen inaba once it is on.
    func askCapture() {
        if asked("capture") { open("Privacy_ScreenCapture"); return }
        // It can wait on the prompt, so not on the main thread.
        Task.detached { _ = CGRequestScreenCaptureAccess() }
    }

    /// As askCapture, for Accessibility.
    func askInput() {
        if asked("input") { open("Privacy_Accessibility"); return }
        _ = AXIsProcessTrustedWithOptions([kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary)
    }

    /// What System Settings calls the list askInput opens, on this Mac's macOS: Accessibility, but for
    /// macOS 27.0 to 27.2, which moved it into Device Control and Data Access (27.3 splits it out again).
    nonisolated static var inputPane: String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        return v.majorVersion == 27 && v.minorVersion < 3 ? "Device Control and Data Access" : "Accessibility"
    }

    /// Full Disk Access has no prompt: the settings open, where inaba is turned on, or added with +.
    func askDisk() { open("Privacy_AllFiles") }

    /// Whether this app may read what only Full Disk Access opens: a TCC database is such a file. The
    /// system's is there on every Mac; the user's is gone on newer macOS, which made this always false.
    private static func fullDisk() -> Bool {
        ["/Library/Application Support/com.apple.TCC/TCC.db", NSHomeDirectory() + "/Library/Application Support/com.apple.TCC/TCC.db"].contains { path in
            guard let h = FileHandle(forReadingAtPath: path) else { return false }
            try? h.close()
            return true
        }
    }

    /// Whether macOS's prompt was shown before, marking it shown.
    private func asked(_ what: String) -> Bool {
        let key = "asked.\(what)"
        defer { UserDefaults.standard.set(true, forKey: key) }
        return UserDefaults.standard.bool(forKey: key)
    }

    private func open(_ pane: String) {
        NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?\(pane)")!)
    }
}
