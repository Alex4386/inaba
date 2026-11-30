import SwiftUI

/// The first launch's setup: sign in, then the two permissions the desktop needs. Each step
/// notices by itself when it is done and moves on; every step but the last can be skipped.
enum Setup {
    static let windowID = "setup"
    /// Finished or dismissed: the setup does not open by itself again.
    static var done: Bool {
        get { UserDefaults.standard.bool(forKey: "setup.done") }
        set { UserDefaults.standard.set(newValue, forKey: "setup.done") }
    }

    enum Step: Hashable { case welcome, signIn, screen, control, disk, tools, finish }

    /// What is left to do: steps already done drop out, so a relaunch (as macOS makes after
    /// Screen Recording is allowed) picks up where the setup was.
    @MainActor static func steps(_ host: Host, _ access: Access) -> [Step] {
        var s: [Step] = UserDefaults.standard.bool(forKey: "setup.welcomed") ? [] : [.welcome]
        if host.status.signedOut { s.append(.signIn) }
        if !access.capture { s.append(.screen) }
        if !access.input { s.append(.control) }
        if !access.disk, !UserDefaults.standard.bool(forKey: "setup.disk") { s.append(.disk) }
        Tools.shared.refresh()
        if Tools.shared.missing, !UserDefaults.standard.bool(forKey: "setup.tools") { s.append(.tools) }
        return s + [.finish]
    }
}

struct SetupView: View {
    @Environment(Host.self) private var host
    @Environment(Access.self) private var access
    @Environment(Tools.self) private var tools
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.openWindow) private var openWindow
    @State private var steps: [Setup.Step] = []
    @State private var at = 0
    @State private var server = Host.shared.serverURL

    private var step: Setup.Step { steps.indices.contains(at) ? steps[at] : .finish }

    var body: some View {
        VStack(spacing: 0) {
            dots.padding(.top, 18)
            Group {
                switch step {
                case .welcome: welcome
                case .signIn: signIn
                case .screen: permission(
                    "Share this Mac's screen", "rectangle.inset.filled.on.rectangle",
                    "inaba shows your screen in the web UI only while you look at it there. Turn inaba on under Screen Recording.",
                    done: access.capture, ask: access.askCapture,
                    note: "Once it is on, macOS asks to reopen inaba: choose Quit & Reopen, and this setup carries on.")
                case .control: permission(
                    "Let inaba use the mouse and keyboard", "cursorarrow.rays",
                    "So you, and agents you allow, can click and type on this Mac from the web UI. Turn inaba on under Accessibility.",
                    done: access.input, ask: access.askInput, note: nil)
                case .disk: permission(
                    "Full Disk Access (Optional)", "internaldrive.fill",
                    "Lets agents work in folders macOS guards, such as Desktop, Documents and Mail. Turn inaba on under Full Disk Access, or add it with +.",
                    done: access.disk, ask: access.askDisk,
                    note: "Optional: without it, macOS asks each time an agent opens one of those folders.")
                case .tools: toolsStep
                case .finish: finish
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .padding(.horizontal, 44)
            .transition(.asymmetric(insertion: .move(edge: .trailing).combined(with: .opacity), removal: .move(edge: .leading).combined(with: .opacity)))
            .id(step)
        }
        .frame(width: 540, height: 460)
        .background(.windowBackground)
        .onAppear {
            steps = Setup.steps(host, access)
            at = 0
            NSApp.activate()
        }
        // Each step moves on by itself once macOS says it is done.
        .onChange(of: access.capture) { if access.capture, step == .screen { advance(after: 0.8) } }
        .onChange(of: access.input) { if access.input, step == .control { advance(after: 0.8) } }
        .onChange(of: access.disk) { if access.disk, step == .disk { advance(after: 0.8) } }
        .onChange(of: host.status.signedOut) {
            if !host.status.signedOut, step == .signIn { advance(after: 0.8) }
            // The host says it is signed out only once it has tried, maybe after the setup opened.
            if host.status.signedOut, !steps.contains(.signIn) { steps.insert(.signIn, at: min(at + 1, steps.count - 1)) }
        }
    }

    // MARK: Steps

    private var welcome: some View {
        page(symbol: "hare.fill", tint: .accentColor, title: "Welcome to inaba",
             text: "Run coding agents on this Mac and reach it from anywhere. A few steps get it ready.") {
            Button { advance() } label: { Text("Get started").frame(width: 200) }
                .prominentGlassButton().controlSize(.extraLarge).keyboardShortcut(.defaultAction)
        }
    }

    private var signIn: some View {
        page(symbol: "person.crop.circle.badge.checkmark", tint: .blue, title: "Connect to your server",
             text: "This Mac signs in to your inaba server, which you approve in the browser.") {
            VStack(spacing: 14) {
                if let login = host.login {
                    Text(login.userCode)
                        .font(.system(size: 30, weight: .semibold, design: .monospaced)).kerning(4)
                        .textSelection(.enabled)
                        .padding(.horizontal, 22).padding(.vertical, 10)
                        .glass(in: .capsule)
                    waiting("Approve this code in the page that opened")
                } else {
                    TextField("Server", text: $server, prompt: Text("https://inaba.example.com"))
                        .textFieldStyle(.roundedBorder).frame(width: 300)
                        .onChange(of: server) { host.serverURL = server }
                        .onSubmit { if !server.isEmpty { host.signIn() } }
                    if !host.lastError.isEmpty {
                        Text(host.lastError).font(.caption).foregroundStyle(.red).multilineTextAlignment(.center)
                    }
                    Button { host.signIn() } label: { Text("Sign in").frame(width: 200) }
                        .prominentGlassButton().controlSize(.extraLarge).keyboardShortcut(.defaultAction)
                        .disabled(server.isEmpty)
                }
                skip
            }
        }
    }

    private func permission(_ title: String, _ symbol: String, _ text: String, done: Bool, ask: @escaping () -> Void, note: String?) -> some View {
        page(symbol: done ? "checkmark" : symbol, tint: done ? .green : .blue, title: title, text: text) {
            VStack(spacing: 14) {
                if done {
                    Label("Allowed", systemImage: "checkmark.circle.fill").font(.headline).foregroundStyle(.green)
                } else {
                    Button { ask() } label: { Text("Open System Settings").frame(width: 220) }
                        .prominentGlassButton().controlSize(.extraLarge).keyboardShortcut(.defaultAction)
                    waiting("Waiting for inaba to be turned on")
                    if let note { Text(note).font(.caption).foregroundStyle(.secondary).multilineTextAlignment(.center) }
                }
                skip
            }
        }
    }

    private var toolsStep: some View {
        VStack(spacing: 16) {
            Spacer(minLength: 0)
            VStack(spacing: 6) {
                Text("Install what agents run on").font(.title.weight(.bold))
                Text("Optional. inaba puts them in its own folder; what this Mac has already is used as it is.")
                    .font(.body).foregroundStyle(.secondary).multilineTextAlignment(.center)
            }
            ToolsList()
            Spacer(minLength: 0)
            Button {
                UserDefaults.standard.set(true, forKey: "setup.tools")
                advance()
            } label: { Text("Continue").frame(width: 200) }
                .prominentGlassButton().controlSize(.extraLarge).keyboardShortcut(.defaultAction)
        }
        .padding(.bottom, 18)
    }

    private var finish: some View {
        page(symbol: "checkmark.seal.fill", tint: .green, title: "inaba is ready",
             text: "Its dashboard shows how it is doing, and the menu bar keeps it running. Settings are under ⌘,.") {
            VStack(spacing: 14) {
                glassGroup {
                    HStack(spacing: 8) {
                        summary("Server", "server.rack", !host.status.signedOut)
                        summary("Screen", "rectangle.inset.filled.on.rectangle", access.capture)
                        summary("Control", "cursorarrow.rays", access.input)
                        summary("Tools", "shippingbox.fill", !tools.missing)
                    }
                }
                Button { close() } label: { Text("Done").frame(width: 200) }
                    .prominentGlassButton().controlSize(.extraLarge).keyboardShortcut(.defaultAction)
            }
        }
    }

    // MARK: Pieces

    private func page(symbol: String, tint: Color, title: String, text: String, @ViewBuilder actions: () -> some View) -> some View {
        VStack(spacing: 18) {
            Spacer(minLength: 0)
            Image(systemName: symbol)
                .font(.system(size: 40, weight: .medium))
                .foregroundStyle(tint)
                .contentTransition(.symbolEffect(.replace))
                .frame(width: 92, height: 92)
                .glass(tint: tint, in: .circle)
            VStack(spacing: 8) {
                Text(title).font(.title.weight(.bold))
                Text(text).font(.body).foregroundStyle(.secondary).multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
            actions()
            Spacer(minLength: 0)
        }
        .padding(.bottom, 18)
    }

    private func waiting(_ text: String) -> some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.small)
            Text(text).font(.callout).foregroundStyle(.secondary)
        }
    }

    private var skip: some View {
        Button("Not now") { advance() }.buttonStyle(.link).font(.callout)
    }

    private func summary(_ title: String, _ symbol: String, _ on: Bool) -> some View {
        VStack(spacing: 6) {
            Badge(symbol: symbol, on: on, tint: on ? .green : .orange, size: 36)
            Text(title).font(.caption.weight(.semibold))
            Text(on ? "Ready" : "Skipped").font(.caption2).foregroundStyle(.secondary)
        }
        .frame(width: 96).padding(.vertical, 10)
        .glass(in: .rect(cornerRadius: 16))
    }

    private var dots: some View {
        HStack(spacing: 6) {
            ForEach(steps.indices, id: \.self) { i in
                Capsule().fill(i == at ? AnyShapeStyle(.tint) : AnyShapeStyle(.quaternary))
                    .frame(width: i == at ? 18 : 6, height: 6)
            }
        }
        .animation(.snappy, value: at)
    }

    private func advance(after delay: Double = 0) {
        if step == .welcome { UserDefaults.standard.set(true, forKey: "setup.welcomed") }
        // Optional: asked once, skipped or not.
        if step == .disk { UserDefaults.standard.set(true, forKey: "setup.disk") }
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
            withAnimation(.smooth) { at = min(at + 1, steps.count - 1) }
        }
    }

    private func close() {
        Setup.done = true
        dismissWindow(id: Setup.windowID)
        openWindow(id: DashboardView.windowID)
    }
}
