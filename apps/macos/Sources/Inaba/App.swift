import ApplicationServices
import ServiceManagement
import SwiftUI

@main
struct InabaApp: App {
    @State private var host = Host.shared
    @State private var access = Access.shared
    @State private var tools = Tools.shared

    init() {
        // Signed in, the host starts with the app; signed out, it says so and waits.
        Task { @MainActor in Host.shared.start() }
    }

    var body: some Scene {
        MenuBarExtra {
            MenuPanel().environment(host).environment(access)
        } label: {
            Image.ears(filled: host.status.connected)
        }
        .menuBarExtraStyle(.window)

        // The app's window, opened with the app; the menu bar keeps it running once it is closed.
        // shortcut: opens at login too, as SwiftUI does not say how the app was launched; close it, or turn off Open at login.
        Window("inaba", id: DashboardView.windowID) {
            DashboardView().environment(host).environment(access).environment(tools)
        }
        .defaultLaunchBehavior(Setup.done ? .presented : .suppressed)

        // The first launch walks through signing in and the desktop's access, once.
        Window("Welcome to inaba", id: Setup.windowID) {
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

// MARK: - The host's state, as a colour and a sentence

extension Inaba_V1_EmbedStatus {
    var title: String {
        switch state {
        case .running: return attached ? "Run by another inaba" : connected ? "Connected" : "Connecting…"
        case .starting: return "Starting…"
        case .failed: return signedOut ? "Not signed in" : "Stopped"
        case .restart: return "Restarting…"
        default: return "Off"
        }
    }

    var detail: String {
        if !hostName.isEmpty { return "\(hostName) on \(URL(string: server)?.host() ?? server)" }
        return signedOut ? "Sign in to connect this Mac" : ""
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

// MARK: - Liquid Glass, with a material where macOS has no glass yet

extension View {
    @ViewBuilder func glass(tint: Color? = nil, in shape: some Shape) -> some View {
        if #available(macOS 26.0, *) {
            glassEffect(tint.map { Glass.regular.tint($0.opacity(0.35)) } ?? .regular, in: shape)
        } else {
            background((tint ?? .clear).opacity(0.15), in: shape).background(.regularMaterial, in: shape)
        }
    }

    @ViewBuilder func prominentGlassButton() -> some View {
        if #available(macOS 26.0, *) { buttonStyle(.glassProminent) } else { buttonStyle(.borderedProminent) }
    }

    @ViewBuilder func glassButton() -> some View {
        if #available(macOS 26.0, *) { buttonStyle(.glass) } else { buttonStyle(.bordered) }
    }
}

@ViewBuilder func glassGroup(@ViewBuilder _ content: () -> some View) -> some View {
    if #available(macOS 26.0, *) { GlassEffectContainer(spacing: 8) { content() } } else { content() }
}

/// A round symbol filled with its colour when on, as Control Center draws its modules.
struct Badge: View {
    let image: Image
    let on: Bool
    var tint: Color = .accentColor
    var size: CGFloat = 30

    init(image: Image, on: Bool, tint: Color = .accentColor, size: CGFloat = 30) {
        (self.image, self.on, self.tint, self.size) = (image, on, tint, size)
    }

    init(symbol: String, on: Bool, tint: Color = .accentColor, size: CGFloat = 30) {
        self.init(image: Image(systemName: symbol), on: on, tint: tint, size: size)
    }

    var body: some View {
        image
            .font(.system(size: size * 0.45, weight: .semibold))
            .foregroundStyle(on ? .white : .secondary)
            .frame(width: size, height: size)
            .background(on ? AnyShapeStyle(tint.gradient) : AnyShapeStyle(.quaternary), in: .circle)
            .contentTransition(.symbolEffect(.replace))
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

                    HStack(spacing: 8) {
                        tile("Screen", access.capture ? "Shared" : "Not allowed", "rectangle.inset.filled.on.rectangle", access.capture)
                        tile("Control", access.input ? "Allowed" : "Not allowed", "cursorarrow.rays", access.input)
                    }
                }
            }

            if !st.failure.isEmpty {
                Label(st.failure, systemImage: "exclamationmark.triangle.fill")
                    .font(.caption).foregroundStyle(.red).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            if st.signedOut {
                Button { show(Setup.windowID) } label: { Label("Sign in…", systemImage: "person.crop.circle.badge.plus").frame(maxWidth: .infinity) }
                    .prominentGlassButton().controlSize(.large)
            } else {
                Button { host.openWebUI() } label: { Label("Open inaba", systemImage: "safari").frame(maxWidth: .infinity) }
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
                Text(st.version).font(.caption2).foregroundStyle(.tertiary)
                Spacer()
                Button("Quit") {
                    host.stop()
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1) { NSApp.terminate(nil) }
                }
                .keyboardShortcut("q")
            }
            .buttonStyle(.borderless).font(.callout)
        }
        .padding(12)
        .frame(width: 300)
    }

    /// One of the desktop's two permissions; a missing one opens the setup at its step.
    private func tile(_ title: String, _ detail: String, _ symbol: String, _ on: Bool) -> some View {
        Button {
            if !on { show(Setup.windowID) }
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
