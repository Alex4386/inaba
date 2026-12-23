import Foundation
import Observation
import SwiftUI

/// inaba-server run by this app, for a Mac that is its own server: the binary inside the app, kept running
/// while the app is. It uses the folder and settings file `inaba-server` itself does, so there is one server a
/// Mac: one the CLI or ezmode runs already is not run twice.
@MainActor @Observable
final class LocalServer {
    static let shared = LocalServer()

    enum State { case off, starting, running, failed }

    private(set) var state = State.off
    private(set) var error = ""
    /// The one-time link that makes the first account, while the server has none.
    private(set) var firstAccount: URL?

    private(set) var on = UserDefaults.standard.bool(forKey: "server.local")
    /// Other devices may reach it; off, only this Mac.
    private(set) var shared = UserDefaults.standard.bool(forKey: "server.local.shared")
    private(set) var port = UserDefaults.standard.object(forKey: "server.local.port") as? Int ?? 8080

    /// Where this Mac reaches it, and other devices on the network.
    var url: String { "http://localhost:\(port)" }
    var sharedURL: String { "http://\(ProcessInfo.processInfo.hostName):\(port)" }

    @ObservationIgnored private var process: Process?
    /// The server stops once this closes, which it does with this app, however the app ends.
    @ObservationIgnored private var lifeline: Pipe?

    /// Turns it on or off, or changes how it is reached, and has the server follow.
    func set(on: Bool? = nil, shared: Bool? = nil, port: Int? = nil) async {
        self.on = on ?? self.on
        self.shared = shared ?? self.shared
        self.port = port ?? self.port
        let defaults = UserDefaults.standard
        defaults.set(self.on, forKey: "server.local")
        defaults.set(self.shared, forKey: "server.local.shared")
        defaults.set(self.port, forKey: "server.local.port")
        await stop()
        startIfOn()
    }

    func startIfOn() {
        guard on, process == nil else { return }
        let p = Process(), log = Pipe(), hold = Pipe()
        p.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/inaba-server")
        var args = ["serve", "--while-stdin", "--listen", (shared ? ":" : "127.0.0.1:") + String(port)]
        // A development copy's server is apart from the machine's own too, as its host is.
        if CommandLine.arguments.contains("--data") {
            let dir = Host.shared.dataDir.appendingPathComponent("server")
            args = ["--data", dir.appendingPathComponent("server.db").path, "--socket", dir.appendingPathComponent("s.sock").path] + args
        }
        p.arguments = args
        p.standardInput = hold
        p.standardOutput = FileHandle.nullDevice
        p.standardError = log
        // Not handed on to what the host starts, which would keep it open after this app.
        _ = fcntl(hold.fileHandleForWriting.fileDescriptor, F_SETFD, FD_CLOEXEC)
        (state, error, firstAccount) = (.starting, "", nil)
        do { try p.run() } catch {
            (state, self.error) = (.failed, error.localizedDescription)
            return
        }
        (process, lifeline) = (p, hold)
        Task {
            var last = ""
            do {
                for try await line in log.fileHandleForReading.bytes.lines {
                    last = line
                    if process === p { read(line) }
                }
            } catch {}
            await Task.detached { p.waitUntilExit() }.value
            ended(p, last)
        }
    }

    /// Stops it and waits until it has: its port and socket are free for the next.
    func stop() async {
        guard let p = process else { state = .off; return }
        (process, lifeline, state, firstAccount) = (nil, nil, .off, nil)
        p.terminate()
        await Task.detached { p.waitUntilExit() }.value
    }

    /// Waits for a server that is starting; whether it runs.
    func ready() async -> Bool {
        while state == .starting { try? await Task.sleep(for: .milliseconds(100)) }
        return state == .running
    }

    /// The account was made: the link is spent.
    func accountMade() { firstAccount = nil }

    /// Signs this Mac's host in to the server with an account of it, made first while it has none; no browser.
    func connect(_ host: Host, name: String, password: String) async throws {
        // Its own cookies, gone with it: the account's sign-in lasts as long as this does.
        let session = URLSession(configuration: .ephemeral)
        if let token = firstAccount?.fragment()?.split(separator: "=", maxSplits: 1).last {
            try await call(session, "AuthService/Onboard", ["token": String(token), "username": name, "password": password])
            accountMade()
        } else {
            try await call(session, "AuthService/Login", ["username": name, "password": password])
        }
        host.serverURL = url
        host.signIn { [self] code in
            try await call(session, "HostService/ApproveHostLogin", ["userCode": code])
            try? await call(session, "AuthService/Logout", [:])
        }
    }

    /// One of the server's RPCs, as JSON; throws what the server says went wrong.
    private func call(_ session: URLSession, _ method: String, _ body: [String: String]) async throws {
        var req = URLRequest(url: URL(string: "\(url)/inaba.v1.\(method)")!)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(body)
        let (data, res) = try await session.data(for: req)
        guard (res as? HTTPURLResponse)?.statusCode != 200 else { return }
        struct Failure: Decodable { var message: String? }
        throw HostError(message: (try? JSONDecoder().decode(Failure.self, from: data))?.message ?? String(localized: "the call failed"))
    }

    private func read(_ line: String) {
        if let m = line.firstMatch(of: /https?:\/\/[^"\s]+\/ui\/onboarding#token=[^"\s]+/) {
            // By the name this Mac uses for it: a browser keeps 127.0.0.1's sign-in apart from localhost's.
            firstAccount = URL(string: String(m.0).replacing("//127.0.0.1:", with: "//localhost:"))
        }
        if line.contains(" INFO listening ") { state = .running }
    }

    /// It ended by itself: one that had been running is started again, one that never came up says why.
    private func ended(_ p: Process, _ last: String) {
        guard process === p else { return }
        let ran = state == .running
        (process, lifeline, state, firstAccount) = (nil, nil, .failed, nil)
        error = last.split(separator: " ERROR ", maxSplits: 1).last.map(String.init) ?? String(localized: "The server stopped.")
        guard ran else { return }
        Task {
            try? await Task.sleep(for: .seconds(5))
            startIfOn()
        }
    }
}

/// How the server on this Mac is reached: the setup's rows and Settings' alike.
struct LocalServerPort: View {
    @State private var port = LocalServer.shared.port

    var body: some View {
        TextField("Port", value: $port, format: .number.grouping(.never))
            .labelsHidden().multilineTextAlignment(.trailing).frame(width: 72)
            .onSubmit(save)
            // Changed in the other window that shows it.
            .onChange(of: LocalServer.shared.port) { port = LocalServer.shared.port }
            .onDisappear(perform: save)
    }

    private func save() {
        guard (1...65535).contains(port) else { port = LocalServer.shared.port; return }
        guard port != LocalServer.shared.port else { return }
        Task { await LocalServer.shared.set(port: port) }
    }
}

/// Settings › General's section for it.
struct LocalServerSettings: View {
    @Environment(Host.self) private var host
    private let server = LocalServer.shared

    /// This Mac's host is signed in to this server, not to one elsewhere.
    private var here: Bool { !host.status.signedOut && host.status.server.trimmingCharacters(in: ["/"]) == server.url }

    var body: some View {
        Section {
            Toggle(isOn: Binding(get: { server.on }, set: { on in Task { await server.set(on: on) } })) {
                Text("Run a server on this Mac")
                if server.state == .failed {
                    Text(verbatim: server.error).foregroundStyle(.red).textSelection(.enabled)
                } else {
                    Text("For when you have no inaba server elsewhere. It runs while Inaba does.")
                }
            }
            if server.on {
                Toggle(isOn: Binding(get: { server.shared }, set: { on in Task { await server.set(shared: on) } })) {
                    Text("Allow other devices")
                    Text("Anyone on your network can reach its sign-in page, over unencrypted HTTP.")
                }
                LabeledContent("Port") { LocalServerPort() }
                if server.state == .running {
                    LabeledContent("Address") {
                        Text(verbatim: server.shared ? server.sharedURL : server.url).textSelection(.enabled)
                    }
                    if here {
                        LabeledContent("This Mac") { StatusDot(on: host.status.connected, text: host.status.title, tint: host.status.tint) }
                    }
                }
            }
        } header: {
            Text("Server")
        }
        if server.on, server.state == .running, !here { LocalServerSignIn() }
    }
}

/// Makes the server's first account, or takes one it has, and signs this Mac in with it.
private struct LocalServerSignIn: View {
    @Environment(Host.self) private var host
    @Environment(\.openWindow) private var openWindow
    private let server = LocalServer.shared
    @State private var name = NSUserName()
    @State private var password = ""
    @State private var again = ""
    @State private var error = ""
    @State private var working = false

    private var first: Bool { server.firstAccount != nil }
    private var busy: Bool { working || host.login != nil }
    private var ready: Bool { !busy && !name.isEmpty && !password.isEmpty && (!first || password == again) }

    var body: some View {
        Section {
            if host.status.attached {
                SignInElsewhere()
            } else {
                Group {
                    TextField("Username", text: $name).textContentType(.username)
                    SecureField("Password", text: $password).textContentType(first ? .newPassword : .password)
                    if first { SecureField("Confirm Password", text: $again).textContentType(.newPassword) }
                }
                .disabled(busy)
                .onSubmit(submit)
            }
        } header: {
            Text(first ? "Create the First Account" : "Connect This Mac")
        } footer: {
            if !host.status.attached {
                HStack(alignment: .firstTextBaseline) {
                    note.fixedSize(horizontal: false, vertical: true)
                    Spacer()
                    if busy { ProgressView().controlSize(.small) }
                    // An account with two-step sign-in, or one from single sign-on, signs in on the server's page.
                    if !first {
                        Button("Use Browser…") {
                            host.askSignIn()
                            openWindow(id: Setup.windowID)
                        }
                        .disabled(busy)
                    }
                    Button(first ? "Create and Connect" : "Connect", action: submit).disabled(!ready)
                }
            }
        }
    }

    @ViewBuilder private var note: some View {
        let problem = error.isEmpty ? host.lastError : error
        if !problem.isEmpty {
            Text(verbatim: problem).foregroundStyle(.red).textSelection(.enabled)
        } else if first, !again.isEmpty, password != again {
            Text("The passwords do not match.").foregroundStyle(.red)
        } else if !host.status.signedOut {
            Text("This Mac leaves \(host.status.server) for this server.")
        } else if first {
            Text("It is the administrator, and this Mac is connected with it.")
        }
    }

    private func submit() {
        guard ready else { return }
        (error, host.lastError, working) = ("", "", true)
        Task {
            do {
                try await server.connect(host, name: name, password: password)
                (password, again) = ("", "")
            } catch { self.error = error.localizedDescription }
            working = false
        }
    }
}
