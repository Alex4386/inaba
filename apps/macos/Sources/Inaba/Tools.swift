import CryptoKit
import Foundation
import SwiftUI

/// What the host's agents and modules run on, which the app sets up when the Mac lacks it:
/// Node (npx, Playwright MCP, the device hub) and a browser, both in the app's own folder with
/// no administrator rights, and Git through Apple's Command Line Tools. The host knows nothing
/// of this: it only finds them on the PATH and in INABA_BROWSER, which the app sets before it starts.
@MainActor @Observable
final class Tools {
    static let shared = Tools()

    struct Item: Identifiable {
        let id: String, title: String, purpose: String, symbol: String
        var path: String?
        var ours = false
    }

    private(set) var items: [Item] = []
    private(set) var installing: Set<String> = []
    private(set) var errors: [String: String] = [:]
    /// Installed while the host ran: its modules looked for tools as they started.
    private(set) var needsRestart = false

    @ObservationIgnored private var dir: URL { Host.shared.dataDir.appendingPathComponent("tools") }
    @ObservationIgnored private var ourNode: URL { dir.appendingPathComponent("node/bin") }
    @ObservationIgnored private var ourChrome: URL {
        dir.appendingPathComponent("chrome/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing")
    }

    var missing: Bool { items.contains { $0.path == nil } }

    // Nothing runs here: Tools.shared is reached while the app starts, and refresh runs programs.
    private init() {}

    // MARK: The host's environment

    /// Before the host starts: the login shell's PATH, then the Node and browser installed here.
    /// Returns them as NAME=value for the host's start: setenv here never reaches the Go runtime,
    /// which copied the environment as the library loaded.
    @discardableResult
    func prepareHost() -> [String] {
        adoptLoginPath()
        let path = (getenv("PATH").map { String(cString: $0) } ?? "").split(separator: ":").map(String.init)
        if FileManager.default.fileExists(atPath: ourNode.path), !path.contains(ourNode.path) {
            setenv("PATH", (path + [ourNode.path]).joined(separator: ":"), 1)
        }
        // The Mac's own browser comes first; INABA_BROWSER would win over it.
        if systemChrome() == nil, FileManager.default.isExecutableFile(atPath: ourChrome.path) {
            setenv("INABA_BROWSER", ourChrome.path, 1)
        }
        refresh()
        let names: [String] = ["PATH", "INABA_BROWSER"]
        return names.compactMap { name -> String? in
            guard let value = getenv(name) else { return nil }
            return name + "=" + String(cString: value)
        }
    }

    @ObservationIgnored private var adopted = false

    /// Opened from the Finder, the app has only launchd's /usr/bin:/bin:/usr/sbin:/sbin, so
    /// Homebrew's or a version manager's node and npx are not found; the shell knows where they are.
    private func adoptLoginPath() {
        guard !adopted else { return }
        adopted = true
        let mark = "__inaba_path__"
        let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
        // Interactive too, as version managers are set up in .zshrc.
        guard let out = run(shell, ["-ilc", "printf '\(mark)%s\(mark)' \"$PATH\""], timeout: 5),
              case let parts = out.components(separatedBy: mark), parts.count >= 3 else { return }
        var dirs = parts[1].split(separator: ":").map(String.init)
        for d in (getenv("PATH").map { String(cString: $0) } ?? "").split(separator: ":").map(String.init) where !dirs.contains(d) {
            dirs.append(d)
        }
        setenv("PATH", dirs.joined(separator: ":"), 1)
    }

    // MARK: What the Mac has

    /// Looks again every two seconds while a view shows the tools: installed elsewhere meanwhile
    /// (Homebrew, Apple's installer), it shows.
    func watch() async {
        while !Task.isCancelled {
            refresh()
            try? await Task.sleep(for: .seconds(2))
        }
    }

    func refresh() {
        let path = (getenv("PATH").map { String(cString: $0) } ?? "").split(separator: ":").map(String.init)
        let node = (path + [ourNode.path]).map { "\($0)/node" }.first { FileManager.default.isExecutableFile(atPath: $0) }
        let chrome = systemChrome() ?? (FileManager.default.isExecutableFile(atPath: ourChrome.path) ? ourChrome.path : nil)
        // /usr/bin/git is there either way: a stub that asks for the tools until they are installed.
        let git = run("/usr/bin/xcode-select", ["-p"], timeout: 5).map { _ in "/usr/bin/git" }
        let next = [
            Item(id: "node", title: "Node.js", purpose: "Agents started with npx, the browser's Playwright MCP and the device hub",
                 symbol: "shippingbox.fill", path: node, ours: node?.hasPrefix(dir.path) ?? false),
            Item(id: "chrome", title: "Browser", purpose: "The browser each thread's agent drives and you can watch",
                 symbol: "globe", path: chrome, ours: chrome == ourChrome.path),
            Item(id: "git", title: "Git", purpose: "Worktrees and changes, from Apple's Command Line Tools",
                 symbol: "arrow.triangle.branch", path: git),
        ]
        if next.map(\.path) != items.map(\.path) || items.isEmpty { items = next }
    }

    private func systemChrome() -> String? {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let apps = ["Google Chrome.app/Contents/MacOS/Google Chrome", "Chromium.app/Contents/MacOS/Chromium",
                    "Microsoft Edge.app/Contents/MacOS/Microsoft Edge", "Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary"]
        return apps.flatMap { ["/Applications/\($0)", "\(home)/Applications/\($0)"] }.first { FileManager.default.isExecutableFile(atPath: $0) }
    }

    // MARK: Installing

    func install(_ id: String) {
        guard !installing.contains(id) else { return }
        installing.insert(id)
        errors[id] = nil
        Task {
            do {
                let dir = self.dir
                switch id {
                case "node": try await Tools.installNode(into: dir)
                case "chrome": try await Tools.installChrome(into: dir)
                default:
                    // Apple's installer asks the person and goes on in its own window.
                    _ = run("/usr/bin/xcode-select", ["--install"], timeout: 10)
                }
                prepareHost()
                if Host.shared.running, id != "git" { needsRestart = true }
            } catch {
                errors[id] = error.localizedDescription
            }
            installing.remove(id)
        }
    }

    func restartHost() {
        needsRestart = false
        Host.shared.stop()
        Task {
            try? await Task.sleep(for: .seconds(1))
            Host.shared.start()
        }
    }

    // The installs below run off the main actor: they download and unpack hundreds of megabytes.

    private struct Failure: LocalizedError {
        let errorDescription: String?
        init(_ s: String) { errorDescription = s }
    }

    nonisolated private static var arch: String {
        #if arch(arm64)
        "arm64"
        #else
        "x64"
        #endif
    }

    /// Node's newest long-term release, checked against its published checksum.
    nonisolated private static func installNode(into dir: URL) async throws {
        let dist = URL(string: "https://nodejs.org/dist/")!
        let (index, _) = try await URLSession.shared.data(from: dist.appendingPathComponent("index.json"))
        // Newest first; lts is false, or the line's name.
        guard let releases = try JSONSerialization.jsonObject(with: index) as? [[String: Any]],
              let version = releases.first(where: { $0["lts"] is String })?["version"] as? String
        else { throw Failure("Node lists no long-term release") }
        let file = "node-\(version)-darwin-\(arch).tar.gz"
        let (sums, _) = try await URLSession.shared.data(from: dist.appendingPathComponent("\(version)/SHASUMS256.txt"))
        guard let want = String(decoding: sums, as: UTF8.self).split(separator: "\n")
            .map({ $0.split(separator: " ", omittingEmptySubsequences: true) })
            .first(where: { $0.count == 2 && $0[1] == file })?[0]
        else { throw Failure("Node \(version) has no \(file)") }
        let archive = try await download(dist.appendingPathComponent("\(version)/\(file)"), into: dir)
        defer { try? FileManager.default.removeItem(at: archive) }
        let got = SHA256.hash(data: try Data(contentsOf: archive)).map { String(format: "%02x", $0) }.joined()
        guard got == want else { throw Failure("The Node download does not match its checksum") }
        try place("node", in: dir) { dest in
            try FileManager.default.createDirectory(at: dest, withIntermediateDirectories: true)
            guard run("/usr/bin/tar", ["-xzf", archive.path, "-C", dest.path, "--strip-components", "1"], timeout: 300) != nil
            else { throw Failure("Could not unpack Node") }
        }
    }

    /// Chrome for Testing: Google's build for automation, the one Playwright and Puppeteer use.
    nonisolated private static func installChrome(into dir: URL) async throws {
        let api = URL(string: "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json")!
        let (known, _) = try await URLSession.shared.data(from: api)
        let platform = "mac-\(arch)"
        guard let json = try JSONSerialization.jsonObject(with: known) as? [String: Any],
              let stable = (json["channels"] as? [String: Any])?["Stable"] as? [String: Any],
              let builds = (stable["downloads"] as? [String: Any])?["chrome"] as? [[String: String]],
              let url = builds.first(where: { $0["platform"] == platform })?["url"].flatMap(URL.init(string:))
        else { throw Failure("Chrome for Testing lists no \(platform) build") }
        // shortcut: no checksum, as Chrome for Testing publishes none; HTTPS from Google's storage is the check.
        let archive = try await download(url, into: dir)
        defer { try? FileManager.default.removeItem(at: archive) }
        try place("chrome", in: dir) { dest in
            let unpacked = dest.deletingLastPathComponent().appendingPathComponent("chrome.unzip")
            try? FileManager.default.removeItem(at: unpacked)
            defer { try? FileManager.default.removeItem(at: unpacked) }
            // ditto keeps the app's symlinks and signature intact.
            guard run("/usr/bin/ditto", ["-x", "-k", archive.path, unpacked.path], timeout: 600) != nil
            else { throw Failure("Could not unpack the browser") }
            try FileManager.default.moveItem(at: unpacked.appendingPathComponent("chrome-\(platform)"), to: dest)
        }
    }

    nonisolated private static func download(_ url: URL, into dir: URL) async throws -> URL {
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let (tmp, res) = try await URLSession.shared.download(from: url)
        guard (res as? HTTPURLResponse)?.statusCode == 200 else { throw Failure("Downloading \(url.lastPathComponent) failed") }
        let kept = dir.appendingPathComponent("download-\(UUID().uuidString)")
        try FileManager.default.moveItem(at: tmp, to: kept)
        return kept
    }

    /// Unpacks into tools/name, swapping it in only once complete, so a failed install leaves the one before.
    nonisolated private static func place(_ name: String, in dir: URL, _ unpack: (URL) throws -> Void) throws {
        let fm = FileManager.default
        let dest = dir.appendingPathComponent(name), fresh = dir.appendingPathComponent("\(name).new"), old = dir.appendingPathComponent("\(name).old")
        try? fm.removeItem(at: fresh)
        do { try unpack(fresh) } catch { try? fm.removeItem(at: fresh); throw error }
        try? fm.removeItem(at: old)
        if fm.fileExists(atPath: dest.path) { try fm.moveItem(at: dest, to: old) }
        try fm.moveItem(at: fresh, to: dest)
        try? fm.removeItem(at: old)
    }
}

/// Runs a program and returns what it printed, or nil when it failed or took too long.
@discardableResult
func run(_ exe: String, _ args: [String], timeout: TimeInterval) -> String? {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: exe)
    p.arguments = args
    let out = Pipe()
    p.standardOutput = out
    p.standardError = FileHandle.nullDevice
    p.standardInput = FileHandle.nullDevice
    // Not waitUntilExit: it runs the current run loop, so on the main thread other work (the
    // app's start) would run in the middle of whatever called this.
    let exited = DispatchSemaphore(value: 0)
    p.terminationHandler = { _ in exited.signal() }
    do { try p.run() } catch { return nil }
    let killer = DispatchWorkItem { if p.isRunning { p.terminate() } }
    DispatchQueue.global().asyncAfter(deadline: .now() + timeout, execute: killer)
    let data = out.fileHandleForReading.readDataToEndOfFile()
    exited.wait()
    killer.cancel()
    return p.terminationStatus == 0 ? String(decoding: data, as: UTF8.self) : nil
}

// MARK: - The list, in the setup and in Settings

struct ToolsList: View {
    @Environment(Tools.self) private var tools

    var body: some View {
        VStack(spacing: 8) {
            ForEach(tools.items) { item in row(item) }
            if tools.needsRestart {
                HStack {
                    Label("Restart the host to use what was installed", systemImage: "arrow.clockwise.circle.fill").font(.callout)
                    Spacer()
                    Button("Restart") { tools.restartHost() }.glassButton()
                }
                .padding(10)
                .glass(tint: .blue, in: .rect(cornerRadius: 14))
            }
        }
        .task { await tools.watch() }
    }

    private func row(_ item: Tools.Item) -> some View {
        ToolRow(item: item)
            .padding(10)
            .glass(in: .rect(cornerRadius: 14))
    }
}

/// One tool: what it is for, and installed or a button that installs it.
struct ToolRow: View {
    @Environment(Tools.self) private var tools
    let item: Tools.Item

    var body: some View {
        HStack(spacing: 12) {
            Badge(symbol: item.symbol, on: item.path != nil, tint: .green, size: 34)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(item.title).font(.headline)
                    if item.ours {
                        Text("installed by inaba").font(.caption2).padding(.horizontal, 6).padding(.vertical, 1)
                            .background(.quaternary, in: .capsule)
                    }
                }
                Text(tools.errors[item.id] ?? item.purpose)
                    .font(.caption).foregroundStyle(tools.errors[item.id] == nil ? Color.secondary : Color.red)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 8)
            if tools.installing.contains(item.id) {
                ProgressView().controlSize(.small)
            } else if item.path != nil {
                Image(systemName: "checkmark.circle.fill").foregroundStyle(.green).font(.title3)
                    .help(item.path ?? "")
            } else {
                Button("Install") { tools.install(item.id) }.prominentGlassButton()
            }
        }
    }
}
