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
        if host.status.signedOut || host.signInAgain { s.append(.signIn) }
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
            // Centred in the window while it fits, scrolled once it does not.
            GeometryReader { g in
                ScrollView {
                    content
                        .padding(.horizontal, 60)
                        .padding(.vertical, 28)
                        .frame(maxWidth: .infinity, minHeight: g.size.height)
                }
                .scrollBounceBehavior(.basedOnSize)
            }
            .transition(.asymmetric(insertion: .move(edge: .trailing).combined(with: .opacity), removal: .move(edge: .leading).combined(with: .opacity)))
            .id(step)
            footer
        }
        .frame(width: 680, height: 600)
        .background(Color(nsColor: .windowBackgroundColor))
        .onAppear {
            steps = Setup.steps(host, access)
            at = 0
            host.signInAgain = false
            NSApp.activate()
        }
        // Asked from Settings while the setup is open already: it starts over at signing in.
        .onChange(of: host.signInAgain) {
            guard host.signInAgain else { return }
            steps = Setup.steps(host, access)
            at = 0
            host.signInAgain = false
        }
        .onChange(of: host.signIns) { if step == .signIn { advance(after: 0.8) } }
        // Each step moves on by itself once macOS says it is done.
        .onChange(of: access.capture) { if access.capture, step == .screen { advance(after: 0.8) } }
        .onChange(of: access.input) { if access.input, step == .control { advance(after: 0.8) } }
        .onChange(of: access.disk) { if access.disk, step == .disk { advance(after: 0.8) } }
        .onChange(of: host.status.signedOut) {
            // The host says it is signed out only once it has tried, maybe after the setup opened.
            if host.status.signedOut, !steps.contains(.signIn) { steps.insert(.signIn, at: min(at + 1, steps.count - 1)) }
        }
    }

    // MARK: Steps

    @ViewBuilder private var content: some View {
        switch step {
        case .welcome: welcome
        case .signIn: signIn
        case .screen, .control, .disk: permission(step)
        case .tools: toolsStep
        case .finish: finish
        }
    }

    private var welcome: some View {
        VStack(spacing: 22) {
            AppMark(size: 88)
            header("Welcome to inaba", "Run coding agents on this Mac, and reach them from anywhere: your browser, your phone, your other Macs.", big: true)
            Panel {
                let ahead = steps.filter { $0 != .welcome && $0 != .finish }
                ForEach(Array(ahead.enumerated()), id: \.element) { i, s in
                    if i > 0 { PanelDivider() }
                    let (symbol, title, line) = Self.about(s)
                    PanelRow(symbol: symbol, title: title, subtitle: line) {
                        if s == .disk || s == .tools { Text("Optional").font(.caption).foregroundStyle(.tertiary) }
                    }
                }
            }
            hint("Takes a minute. All of it can be changed later in Settings.")
        }
    }

    private var signIn: some View {
        VStack(spacing: 22) {
            AppMark(size: 64)
            header("Connect to your server", "This Mac signs in to your inaba server. You approve it there, in the browser.")
            Panel {
                PanelRow(symbol: "server.rack", title: "Server", subtitle: "Where you open inaba.") {
                    TextField("Server", text: $server, prompt: Text("https://inaba.example.com"))
                        .textFieldStyle(.roundedBorder).labelsHidden().frame(width: 240)
                        .disabled(host.login != nil)
                        .onChange(of: server) { host.serverURL = server }
                        .onSubmit { if !server.isEmpty { host.signIn() } }
                }
                if let login = host.login {
                    PanelDivider()
                    PanelRow(symbol: "number", title: "Code", subtitle: "Check it matches the one in the page that opened.") {
                        Text(login.userCode).font(.system(size: 20, weight: .semibold, design: .monospaced)).kerning(3).textSelection(.enabled)
                    }
                    PanelDivider()
                    PanelRow(symbol: "hourglass", title: "Waiting for approval", subtitle: "This moves on by itself once you approve.") {
                        ProgressView().controlSize(.small)
                    }
                }
            }
            hint("Your server's address is the one you open inaba at.")
        }
    }

    private func permission(_ s: Setup.Step) -> some View {
        let (symbol, _, line) = Self.about(s)
        let (heading, text, pane, note) = Self.permission(s)
        let done = allowed(s)
        return VStack(spacing: 22) {
            AppMark(size: 64)
            header(heading, text)
            Panel {
                PanelRow(symbol: done ? "checkmark.circle.fill" : symbol, title: pane, subtitle: line, tint: done ? .green : .secondary) {
                    if done {
                        StateLabel(on: true, onText: "Allowed")
                    } else {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text("Waiting").font(.callout).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            .animation(.smooth, value: done)
            hint(note)
        }
    }

    private var toolsStep: some View {
        VStack(spacing: 22) {
            AppMark(size: 64)
            header("Install what agents run on", "Optional. inaba puts them in its own folder; what this Mac has already is used as it is.")
            Panel {
                ForEach(Array(tools.items.enumerated()), id: \.element.id) { i, item in
                    if i > 0 { PanelDivider() }
                    ToolRow(item: item).padding(.horizontal, 16).padding(.vertical, 12)
                }
                if tools.needsRestart {
                    PanelDivider()
                    PanelRow(symbol: "arrow.clockwise", title: "Restart the host", subtitle: "To use what was installed.") {
                        RestartButton(title: "Restart", restart: tools.restartHost)
                    }
                }
            }
            .task { await tools.watch() }
        }
    }

    private var finish: some View {
        VStack(spacing: 22) {
            AppMark(size: 64)
            header("inaba is ready", "The dashboard shows how it is doing, and the menu bar keeps it running. Settings are under ⌘,.")
            Panel {
                PanelRow(symbol: "power", title: "Open at login", subtitle: "So this Mac is there whenever you reach for it.") {
                    OpenAtLoginToggle().labelsHidden().toggleStyle(.switch)
                }
                PanelDivider()
                PanelRow(symbol: "server.rack", title: "Server", subtitle: host.status.detail) { StateLabel(on: !host.status.signedOut) }
                PanelDivider()
                PanelRow(symbol: "rectangle.inset.filled.on.rectangle", title: "Screen Recording", subtitle: "") { StateLabel(on: access.capture) }
                PanelDivider()
                PanelRow(symbol: "cursorarrow.rays", title: "Accessibility", subtitle: "") { StateLabel(on: access.input) }
                PanelDivider()
                PanelRow(symbol: "internaldrive", title: "Full Disk Access", subtitle: "") { StateLabel(on: access.disk) }
                PanelDivider()
                PanelRow(symbol: "shippingbox", title: "Tools", subtitle: "") { StateLabel(on: !tools.missing) }
            }
        }
    }

    // MARK: Pieces

    private func header(_ title: String, _ text: String, big: Bool = false) -> some View {
        VStack(spacing: 8) {
            Text(title).font(.system(size: big ? 30 : 24, weight: .semibold))
            Text(text).font(.body).foregroundStyle(.secondary)
                .multilineTextAlignment(.center).lineSpacing(2)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: 480)
        }
    }

    @ViewBuilder private func hint(_ text: String?) -> some View {
        if let text { Text(text).font(.caption).foregroundStyle(.tertiary).multilineTextAlignment(.center) }
    }

    /// Back or not now on the left, where the setup is in the middle, the way on at the right.
    private var footer: some View {
        HStack(spacing: 16) {
            HStack {
                if [.signIn, .screen, .control, .disk].contains(step) {
                    Button("Not now") { advance() }
                } else if at > 0, step != .finish {
                    Button { withAnimation(.smooth) { at -= 1 } } label: { Label("Back", systemImage: "chevron.left") }
                }
            }
            .buttonStyle(.borderless)
            .frame(width: 150, alignment: .leading)
            Spacer()
            dots
            Spacer()
            HStack(spacing: 10) {
                if step == .signIn, !host.lastError.isEmpty {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red).help(host.lastError)
                }
                primary
            }
            .frame(width: 150, alignment: .trailing)
        }
        .padding(.horizontal, 24)
        .frame(height: 64)
        .background(Color(nsColor: .controlBackgroundColor).opacity(0.7))
        .overlay(alignment: .top) { Rectangle().fill(Color(nsColor: .separatorColor).opacity(0.5)).frame(height: 0.5) }
    }

    @ViewBuilder private var primary: some View {
        switch step {
        case .welcome: cta("Get Started", "arrow.right") { advance() }
        case .signIn:
            if host.login != nil {
                cta("Waiting…", nil, busy: true) {}.disabled(true)
            } else {
                cta("Sign In", "arrow.right") { host.signIn() }.disabled(server.isEmpty)
            }
        case .screen, .control, .disk:
            if allowed(step) {
                cta("Continue", "arrow.right") { advance() }
            } else {
                cta("Open Settings", "arrow.up.right") { ask(step) }
            }
        case .tools:
            cta("Continue", "arrow.right") {
                UserDefaults.standard.set(true, forKey: "setup.tools")
                advance()
            }
        case .finish: cta("Done", nil) { close() }
        }
    }

    private func cta(_ title: String, _ symbol: String?, busy: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                if busy { ProgressView().controlSize(.mini) }
                Text(title)
                if let symbol { Image(systemName: symbol).font(.caption.weight(.semibold)) }
            }
            .frame(minWidth: 96)
        }
        .buttonStyle(.borderedProminent)
        .controlSize(.large)
        .keyboardShortcut(.defaultAction)
    }

    private var dots: some View {
        HStack(spacing: 7) {
            ForEach(steps.indices, id: \.self) { i in
                Circle().fill(i == at ? AnyShapeStyle(.tint) : AnyShapeStyle(.quaternary)).frame(width: 7, height: 7)
            }
        }
        .animation(.snappy, value: at)
    }

    // MARK: What each step is

    private static func about(_ s: Setup.Step) -> (symbol: String, title: String, line: String) {
        switch s {
        case .signIn: return ("server.rack", "Connect to your server", "Sign this Mac in to your inaba server.")
        case .screen: return ("rectangle.inset.filled.on.rectangle", "Share the screen", "Shown in the web UI only while you look at it.")
        case .control: return ("cursorarrow.rays", "Mouse and keyboard", "So you, and agents you allow, can click and type.")
        case .disk: return ("internaldrive", "Full Disk Access", "For folders macOS guards, such as Desktop and Documents.")
        case .tools: return ("shippingbox", "Tools", "What agents run on: Node, Git and the like.")
        case .welcome, .finish: return ("hare", "", "")
        }
    }

    private static func permission(_ s: Setup.Step) -> (heading: String, text: String, pane: String, note: String?) {
        switch s {
        case .screen: return ("Share this Mac's screen",
                              "inaba shows your screen in the web UI only while you look at it there. Turn inaba on under Screen Recording.",
                              "Screen Recording", "Once it is on, macOS asks to reopen inaba: choose Quit & Reopen, and this setup carries on.")
        case .control: return ("Let inaba use the mouse and keyboard",
                               "So you, and agents you allow, can click and type on this Mac from the web UI. Turn inaba on under Accessibility.",
                               "Accessibility", nil)
        default: return ("Full Disk Access (Optional)",
                         "Lets agents work in folders macOS guards, such as Desktop, Documents and Mail. Turn inaba on under Full Disk Access, or add it with +.",
                         "Full Disk Access", "Optional: without it, macOS asks each time an agent opens one of those folders.")
        }
    }

    private func allowed(_ s: Setup.Step) -> Bool {
        switch s {
        case .screen: return access.capture
        case .control: return access.input
        default: return access.disk
        }
    }

    private func ask(_ s: Setup.Step) {
        switch s {
        case .screen: access.askCapture()
        case .control: access.askInput()
        default: access.askDisk()
        }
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
