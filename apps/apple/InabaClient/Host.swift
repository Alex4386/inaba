import AppKit
import AuthenticationServices
import InabaBridge
import Foundation
import Observation
import SwiftProtobuf
import UserNotifications

/// The inaba host running in this app, through libinaba, as the UI sees it.
@MainActor @Observable
final class Host {
    static let shared = Host()

    private(set) var status = Inaba_V1_EmbedStatus()
    private(set) var logs: [Inaba_V1_EmbedLog] = []
    private(set) var login: Inaba_V1_EmbedLogin?
    /// Counts approved sign-ins, so the setup moves on after one even when the host was signed in before.
    private(set) var signIns = 0
    /// Asked from Settings: the setup shows its sign-in step though this Mac is signed in.
    var signInAgain = false
    var lastError = ""
    /// The desktop module is on, so its Screen Recording and Accessibility matter: read from the host
    /// as it comes up and as Settings change it, and not for a host the CLI runs, which this app gives no desktop.
    var desktopOn = false
    var desktopWanted: Bool { desktopOn && !status.attached }
    /// The host was signed in and is not any more: the panels say why, and offer to sign in again.
    private(set) var signedOutMidSession = false

    @ObservationIgnored let desktop = Desktop()

    /// Where the host keeps its database, worktrees and sign-in: the CLI's own folder, as the
    /// library says, so the app and `inaba` share projects and threads (one at a time).
    /// `--data DIR` keeps a development copy apart from the machine's own host.
    @ObservationIgnored let dataDir: URL = {
        let args = CommandLine.arguments
        if let i = args.firstIndex(of: "--data"), i + 1 < args.count { return URL(fileURLWithPath: args[i + 1]) }
        var out: UnsafeMutablePointer<UInt8>? = nil
        var n = 0
        _ = inaba_status(&out, &n)
        defer { inaba_free(out) }
        let st = (try? Inaba_V1_EmbedStatus(serializedBytes: out.map { Data(bytes: $0, count: n) } ?? Data())) ?? .init()
        return URL(fileURLWithPath: st.defaultDataDir, isDirectory: true)
    }()

    var serverURL: String {
        get { UserDefaults.standard.string(forKey: "server") ?? "" }
        set { UserDefaults.standard.set(newValue, forKey: "server") }
    }

    private init() {
        // The library calls these from its own threads.
        inaba_set_log({ _, p, n in
            guard let line = try? Inaba_V1_EmbedLog(serializedBytes: Data(bytes: p!, count: n)) else { return }
            Task { @MainActor in Host.shared.append(line) }
        }, nil)
        inaba_set_state({ _, p, n in
            let st = (try? Inaba_V1_EmbedStatus(serializedBytes: n > 0 ? Data(bytes: p!, count: n) : Data())) ?? .init()
            Task { @MainActor in Host.shared.changed(st) }
        }, nil)
        inaba_register_desktop({ _, call, op, p, n in
            Host.shared.desktop.handle(call: call, op: op, request: p.map { Data(bytes: $0, count: n) } ?? Data())
        }, nil)
    }

    private func append(_ line: Inaba_V1_EmbedLog) {
        logs.append(line)
        if logs.count > 500 { logs.removeFirst(logs.count - 500) }
    }

    private func changed(_ st: Inaba_V1_EmbedStatus) {
        let cameUp = st.state == .running && status.state != .running
        let restarting = st.state == .restart && status.state != .restart
        // Signed in a moment ago (removed on the server, or the sign-in revoked), not a Mac that never was.
        if st.signedOut, !status.signedOut, !status.server.isEmpty {
            signedOutMidSession = true
            notifySignedOut(st.error)
        } else if !st.signedOut {
            signedOutMidSession = false
        }
        status = st
        if cameUp { Task { await loadModules() } }
        // A restart asked from the web UI or the CLI is the app's to carry out: it launches
        // itself again, so an update that replaced the app on disk is what runs next.
        // Once, as it starts: more status can come while it restarts, and each relaunch opens another Inaba.
        if restarting { relaunch() }
    }

    /// One notification, as the app runs out of sight in the menu bar; permission is asked for here,
    /// the first time there is something to say.
    private func notifySignedOut(_ why: String) {
        let content = UNMutableNotificationContent()
        content.title = String(localized: "Inaba is signed out")
        content.body = why
        Task {
            let center = UNUserNotificationCenter.current()
            guard (try? await center.requestAuthorization(options: [.alert, .sound])) == true else { return }
            try? await center.add(UNNotificationRequest(identifier: "signed-out", content: content, trigger: nil))
        }
    }

    /// Starts inaba again as a new process, as a restart or newly granted Screen Recording needs.
    /// A relaunch is under way: its host is stopped already, so quitting need not wait to stop it.
    private(set) var relaunching = false

    func relaunch() {
        // One at a time: a second, from the button while the host's own restart is under way, would open a second Inaba.
        guard !relaunching else { return }
        relaunching = true
        let cfg = NSWorkspace.OpenConfiguration()
        cfg.createsNewApplicationInstance = true
        cfg.arguments = Array(CommandLine.arguments.dropFirst())
        Task {
            // Stopped before the new one opens: it would find this host still running and only attach to it.
            await Task.detached { inaba_stop() }.value
            await LocalServer.shared.stop()
            NSWorkspace.shared.openApplication(at: Bundle.main.bundleURL, configuration: cfg) { _, err in
                Task { @MainActor in
                    // Not relaunched (a bare binary in development, say): start again here instead.
                    if err != nil {
                        Host.shared.relaunching = false
                        LocalServer.shared.startIfOn()
                        Host.shared.start()
                    } else {
                        NSApp.terminate(nil)
                    }
                }
            }
        }
    }

    /// Whether the desktop module is on, as the host says.
    func loadModules() async {
        guard let res = try? await rpc("/inaba.v1.ModuleService/ListModules", Inaba_V1_ListModulesRequest(), as: Inaba_V1_ListModulesResponse.self) else { return }
        desktopOn = res.modules.contains { $0.name == "desktop" && $0.enabled }
    }

    var running: Bool { status.state == .running || status.state == .starting }

    func start() {
        // The PATH and browser the host finds its tools by; the host itself looks no further.
        let environment = Tools.shared.prepareHost()
        try? FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        var cfg = Inaba_V1_EmbedConfig()
        cfg.dataDir = dataDir.path
        cfg.environment = environment
        // `--listen 127.0.0.1:PORT` also serves the API locally with no sign-in, for development.
        let args = CommandLine.arguments
        if let i = args.firstIndex(of: "--listen"), i + 1 < args.count { cfg.listen = args[i + 1] }
        // The CLI inside the app serves MCP servers on stdio for agents that need it.
        let cli = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/inaba")
        if FileManager.default.isExecutableFile(atPath: cli.path) { cfg.mcpBridge = [cli.path, "mcp-bridge"] }
        lastError = call { out, n in
            let data = (try? cfg.serializedData()) ?? Data()
            return data.withUnsafeBytes { inaba_start($0.bindMemory(to: UInt8.self).baseAddress, data.count, out, n) }
        }.error ?? ""
    }

    func stop() {
        // Waits for the host to stop, so off the main thread.
        Task.detached { inaba_stop() }
    }

    /// The server's approval page, in the system's sign-in sheet; nil once it is closed or done.
    @ObservationIgnored private var approval: ASWebAuthenticationSession?
    @ObservationIgnored private let anchor = SignInAnchor()

    /// Opens the server's page that approves this machine, and waits for the approval. firstAccount is the link
    /// that makes a new server's first account: that page comes first, and leads on to the approval.
    /// approve approves the code without a page, for a server whose account the app was given.
    func signIn(firstAccount: URL? = nil, approve: ((_ code: String) async throws -> Void)? = nil) {
        var req = Inaba_V1_EmbedLoginRequest()
        req.server = serverURL.trimmingCharacters(in: .whitespaces)
        req.dataDir = dataDir.path
        let res = call { out, n in
            let data = (try? req.serializedData()) ?? Data()
            return data.withUnsafeBytes { inaba_login_begin($0.bindMemory(to: UInt8.self).baseAddress, data.count, out, n) }
        }
        if let error = res.error { lastError = error; return }
        guard let begun = try? Inaba_V1_EmbedLogin(serializedBytes: res.data) else { return }
        login = begun
        lastError = ""
        if let approve {
            Task {
                do { try await approve(begun.userCode) } catch {
                    guard login?.deviceCode == begun.deviceCode else { return }
                    (lastError, login) = (error.localizedDescription, nil)
                }
            }
            Task { await poll(begun) }
            return
        }
        let page = firstAccount?.appending(queryItems: [URLQueryItem(name: "code", value: begun.userCode)]) ?? URL(string: begun.verificationUri)
        if let url = page { showApproval(url, for: begun.deviceCode) }
        Task { await poll(begun) }
    }

    /// The approval page in ASWebAuthenticationSession, which shares Safari's sign-in and keeps the
    /// person in this app. The page never calls back: polling sees the approval and closes it.
    private func showApproval(_ url: URL, for code: String) {
        let session = ASWebAuthenticationSession(url: url, callbackURLScheme: "me.alex4386.inaba") { _, _ in
            Task { @MainActor in
                // Closed by the person, not by the polling (which lets go of it first): back to signing in, not a failure.
                let host = Host.shared
                guard host.approval != nil, host.login?.deviceCode == code else { return }
                host.approval = nil
                host.login = nil
            }
        }
        session.presentationContextProvider = anchor
        approval = session
        session.start()
    }

    private func closeApproval() {
        let session = approval
        approval = nil
        session?.cancel()
    }

    private func poll(_ begun: Inaba_V1_EmbedLogin) async {
        while login?.deviceCode == begun.deviceCode, Date().timeIntervalSince1970 < Double(begun.expiresAt) {
            try? await Task.sleep(for: .seconds(Int(max(begun.intervalSeconds, 1))))
            // The sheet was closed meanwhile.
            guard login?.deviceCode == begun.deviceCode else { return }
            let res = call { out, n in begun.deviceCode.withCString { inaba_login_poll($0, out, n) } }
            if let error = res.error { closeApproval(); lastError = error; login = nil; return }
            if let r = try? Inaba_V1_EmbedLoginResult(serializedBytes: res.data), !r.pending {
                closeApproval()
                // Waited for, not guessed at: a start before the old host has stopped is refused.
                await Task.detached { inaba_stop() }.value
                login = nil
                start()
                signIns += 1
                if serverURL == LocalServer.shared.url { LocalServer.shared.accountMade() }
                return
            }
        }
        if login?.deviceCode == begun.deviceCode {
            closeApproval()
            lastError = String(localized: "The sign-in expired: sign in again.")
        }
        login = nil
    }

    func openWebUI() {
        let server = status.server.isEmpty ? serverURL : status.server
        if let url = URL(string: server.trimmingCharacters(in: CharacterSet(charactersIn: "/")) + "/ui/") { NSWorkspace.shared.open(url) }
    }

    /// One of the running host's RPCs, as "/inaba.v1.Service/Method": the settings read and write the
    /// host with these, whether it runs here or the CLI runs it. Off the main thread, as it waits on the host.
    nonisolated func rpc<Res: SwiftProtobuf.Message>(_ procedure: String, _ req: some SwiftProtobuf.Message, as _: Res.Type = Res.self) async throws -> Res {
        let data = try req.serializedData()
        let res: (data: Data, error: String?) = await Task.detached {
            var out: UnsafeMutablePointer<UInt8>? = nil
            var n = 0
            let code = data.withUnsafeBytes { inaba_call(procedure, $0.bindMemory(to: UInt8.self).baseAddress, data.count, &out, &n) }
            defer { inaba_free(out) }
            let bytes = out.map { Data(bytes: $0, count: n) } ?? Data()
            if code == 0 { return (bytes, nil) }
            return (Data(), (try? Inaba_V1_EmbedError(serializedBytes: bytes))?.message ?? String(localized: "the call failed"))
        }.value
        if let error = res.error { throw HostError(message: error) }
        return try Res(serializedBytes: res.data)
    }

    /// A library call's answer, or what went wrong.
    private func call(_ f: (UnsafeMutablePointer<UnsafeMutablePointer<UInt8>?>, UnsafeMutablePointer<Int>) -> Int32) -> (data: Data, error: String?) {
        var out: UnsafeMutablePointer<UInt8>? = nil
        var n = 0
        let code = f(&out, &n)
        defer { inaba_free(out) }
        let data = out.map { Data(bytes: $0, count: n) } ?? Data()
        if code == 0 { return (data, nil) }
        return (Data(), (try? Inaba_V1_EmbedError(serializedBytes: data))?.message ?? String(localized: "the call failed"))
    }
}

/// The window the sign-in sheet opens over: the one Sign In was pressed in.
final class SignInAnchor: NSObject, ASWebAuthenticationPresentationContextProviding {
    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        MainActor.assumeIsolated { NSApp.keyWindow ?? NSApp.windows.first { $0.isVisible } ?? ASPresentationAnchor() }
    }
}

/// What the host said went wrong, to show as it is.
struct HostError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}
