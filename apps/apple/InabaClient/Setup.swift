import SwiftUI

/// The first launch's setup: sign in, then the tools agents run on. The desktop's permissions are asked
/// for when its module is turned on, Full Disk Access is offered in Settings. Each step notices by
/// itself when it is done and moves on; every step but the last can be skipped.
enum Setup {
    static let windowID = "setup"
    /// Finished or dismissed: the setup does not open by itself again.
    static var done: Bool {
        get { UserDefaults.standard.bool(forKey: "setup.done") }
        set { UserDefaults.standard.set(newValue, forKey: "setup.done") }
    }

    enum Step: Hashable { case welcome, signIn, tools, finish }

    /// What is left to do: steps already done drop out, so a relaunch picks up where the setup was.
    @MainActor static func steps(_ host: Host) -> [Step] {
        var s: [Step] = UserDefaults.standard.bool(forKey: "setup.welcomed") ? [] : [.welcome]
        if host.status.signedOut || host.signInAgain { s.append(.signIn) }
        Tools.shared.refresh()
        if Tools.shared.missing, !UserDefaults.standard.bool(forKey: "setup.tools") { s.append(.tools) }
        return s + [.finish]
    }
}

struct SetupView: View {
    @Environment(Host.self) private var host
    @Environment(Tools.self) private var tools
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.openWindow) private var openWindow
    @State private var steps: [Setup.Step] = []
    @State private var at = 0
    @State private var server = Host.shared.serverURL
    /// The server is to be this Mac, not one elsewhere.
    @State private var here = LocalServer.shared.on
    @State private var starting = false
    private let local = LocalServer.shared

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
        // A window to switch back to, as the dashboard is: in the Dock and ⌘-Tab while it is open.
        .onAppear {
            steps = Setup.steps(host)
            at = 0
            host.signInAgain = false
            NSApp.setActivationPolicy(.regular)
            NSApp.activate()
        }
        // Closed is dismissed, as Done is: it does not open by itself again.
        .onDisappear {
            Setup.done = true
            leaveDock()
        }
        // Asked from Settings while the setup is open already: it starts over at signing in.
        .onChange(of: host.signInAgain) {
            guard host.signInAgain else { return }
            steps = Setup.steps(host)
            at = 0
            host.signInAgain = false
        }
        .onChange(of: host.signIns) {
            // Approved on the server, maybe from another device: back in front to carry on.
            NSApp.activate()
            if step == .signIn { advance(after: 0.8) }
        }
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
        case .tools: toolsStep
        case .finish: finish
        }
    }

    private var welcome: some View {
        VStack(spacing: 22) {
            AppMark(size: 88)
            header("Welcome to Inaba", "Run coding agents on this Mac, and reach them from anywhere: your browser, your phone, your other Macs.", big: true)
            let ahead = steps.filter { $0 != .welcome && $0 != .finish }
            if !ahead.isEmpty {
                Panel {
                    ForEach(Array(ahead.enumerated()), id: \.element) { i, s in
                        if i > 0 { PanelDivider() }
                        let (symbol, title, line) = Self.about(s)
                        PanelRow(symbol: symbol, title: title, subtitle: line) {
                            if s == .tools { Text("Optional").font(.caption).foregroundStyle(.tertiary) }
                        }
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
            Picker("Server", selection: $here) {
                Text("I have a server").tag(false)
                Text("Use this Mac").tag(true)
            }
            .pickerStyle(.segmented).labelsHidden().fixedSize()
            .disabled(host.login != nil || starting)
            Panel {
                if here {
                    PanelRow(symbol: "desktopcomputer", title: "Run a server on this Mac", subtitle: "It runs while Inaba does. You make its first account next.") {
                        HStack {
                            Text("Port").foregroundStyle(.secondary)
                            LocalServerPort().textFieldStyle(.roundedBorder).disabled(host.login != nil || starting)
                        }
                    }
                    PanelDivider()
                    PanelRow(symbol: "network", title: "Allow other devices", subtitle: "Anyone on your network can reach its sign-in page, over unencrypted HTTP.") {
                        Toggle("Allow other devices", isOn: Binding(get: { local.shared }, set: { on in Task { await local.set(shared: on) } }))
                            .labelsHidden().toggleStyle(.switch).disabled(host.login != nil || starting)
                    }
                } else {
                    PanelRow(symbol: "server.rack", title: "Server", subtitle: "Where you open inaba.") {
                        TextField("Server", text: $server, prompt: Text(verbatim: "inaba.example.com"))
                            .textFieldStyle(.roundedBorder).labelsHidden().frame(width: 240)
                            .disabled(host.login != nil)
                            .onChange(of: server) { host.serverURL = server }
                            .onSubmit { if !server.isEmpty { host.signIn() } }
                    }
                }
                // What the server or the library said, as the menu bar shows a failure.
                let problem = here && local.state == .failed ? local.error : host.lastError
                if !problem.isEmpty {
                    Label(problem, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption).foregroundStyle(.red).textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.leading, 52).padding(.trailing, 16).padding(.bottom, 12)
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
            if host.login == nil, !here {
                Link("Or set up inaba-server on another machine", destination: URL(string: "https://github.com/Alex4386/inaba#try-it")!)
                    .font(.caption)
            }
        }
    }

    private var toolsStep: some View {
        VStack(spacing: 22) {
            AppMark(size: 64)
            header("Install what agents run on", "Optional. Inaba puts them in its own folder; what this Mac has already is used as it is.")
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
            header("Inaba is ready", "The dashboard shows how it is doing, and the menu bar keeps it running. Settings are under ⌘,.")
            Panel {
                PanelRow(symbol: "power", title: "Open at login", subtitle: "So this Mac is there whenever you reach for it.") {
                    OpenAtLoginToggle().labelsHidden().toggleStyle(.switch)
                }
                PanelDivider()
                PanelRow(symbol: "server.rack", title: "Server", subtitle: "\(host.status.detail)") { StateLabel(on: !host.status.signedOut, onText: String(localized: "Ready"), offText: String(localized: "Skipped")) }
                PanelDivider()
                PanelRow(symbol: "shippingbox", title: "Tools", subtitle: nil) { StateLabel(on: !tools.missing, onText: String(localized: "Ready"), offText: String(localized: "Skipped")) }
            }
        }
    }

    // MARK: Pieces

    private func header(_ title: LocalizedStringKey, _ text: LocalizedStringKey, big: Bool = false) -> some View {
        VStack(spacing: 8) {
            Text(title).font(.system(size: big ? 30 : 24, weight: .semibold))
            Text(text).font(.body).foregroundStyle(.secondary)
                .multilineTextAlignment(.center).lineSpacing(2)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: 480)
        }
    }

    @ViewBuilder private func hint(_ text: LocalizedStringKey?) -> some View {
        if let text { Text(text).font(.caption).foregroundStyle(.tertiary).multilineTextAlignment(.center) }
    }

    /// Back or not now on the left, where the setup is in the middle, the way on at the right.
    private var footer: some View {
        HStack(spacing: 16) {
            HStack {
                if step == .signIn {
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
            primary.frame(width: 150, alignment: .trailing)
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
                cta("Sign In", "arrow.right", busy: starting) { here ? signInHere() : host.signIn() }
                    .disabled(starting || (!here && server.isEmpty))
            }
        case .tools:
            cta("Continue", "arrow.right") {
                UserDefaults.standard.set(true, forKey: "setup.tools")
                advance()
            }
        case .finish: cta("Done", nil) { close() }
        }
    }

    private func cta(_ title: LocalizedStringKey, _ symbol: String?, busy: Bool = false, action: @escaping () -> Void) -> some View {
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

    private static func about(_ s: Setup.Step) -> (symbol: String, title: LocalizedStringKey, line: LocalizedStringKey?) {
        switch s {
        case .signIn: return ("server.rack", "Connect to your server", "Sign this Mac in to your inaba server.")
        case .tools: return ("shippingbox", "Tools", "What agents run on: Node, Git and the like.")
        case .welcome, .finish: return ("hare", "", nil)
        }
    }

    private func advance(after delay: Double = 0) {
        if step == .welcome { UserDefaults.standard.set(true, forKey: "setup.welcomed") }
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
            withAnimation(.smooth) { at = min(at + 1, steps.count - 1) }
        }
    }

    /// Starts the server on this Mac if it is not running yet, then signs this Mac in to it.
    private func signInHere() {
        starting = true
        Task {
            defer { starting = false }
            // The port field saves as it is left; Return in it lands here first.
            NSApp.keyWindow?.makeFirstResponder(nil)
            if local.state != .running { await local.set(on: true) }
            guard await local.ready() else { return }
            server = local.url
            host.serverURL = local.url
            host.signIn(firstAccount: local.firstAccount)
        }
    }

    private func close() {
        Setup.done = true
        dismissWindow(id: Setup.windowID)
        openWindow(id: DashboardView.windowID)
    }
}
