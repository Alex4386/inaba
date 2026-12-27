import Foundation
#if canImport(LibinabaYoke)
import LibinabaYoke
#endif
import Security

/// The text forms host settings are edited in, and the links that lead to hosts, as the web UI reads them.
public enum HostAdmin {
    /// "KEY=value" (or "Name: value") lines, as env files read, to a map; a line without the separator is a key with no value.
    public static func pairs(_ text: String, separator: String) -> [String: String] {
        var out: [String: String] = [:]
        for line in text.split(whereSeparator: \.isNewline) {
            let line = line.trimmingCharacters(in: .whitespaces)
            guard !line.isEmpty else { continue }
            if let at = line.range(of: separator) {
                out[line[..<at.lowerBound].trimmingCharacters(in: .whitespaces)] = line[at.upperBound...].trimmingCharacters(in: .whitespaces)
            } else {
                out[line] = ""
            }
        }
        return out
    }

    /// A map back to its lines, sorted by key so it reads the same each time.
    public static func lines(_ pairs: [String: String], separator: String) -> String {
        pairs.sorted { $0.key < $1.key }.map { "\($0.key)\(separator)\($0.value)" }.joined(separator: "\n")
    }

    /// A command as typed, split at spaces.
    // shortcut: an argument holding a space cannot be written this way, as in the web UI; edit the config file for that.
    public static func words(_ text: String) -> [String] {
        text.split(whereSeparator: \.isWhitespace).map(String.init)
    }

    /// Non-empty lines, trimmed: Chrome's switches or a server's arguments, one per line.
    public static func nonEmptyLines(_ text: String) -> [String] {
        text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    /// Chrome's switches as shown, with their dashes; the host keeps them without.
    public static func showFlags(_ flags: [String]) -> String {
        flags.map { "--\($0)" }.joined(separator: "\n")
    }

    #if canImport(LibinabaYoke)
    /// Whether id can name an agent, by the host's own rule (libinaba), so Add is off for one the host would refuse.
    public static func validProviderID(_ id: String) -> Bool {
        (try? libinaba(Data(id.utf8), inaba_provider_id_check)) != nil
    }

    /// The version an agent's npx or uvx command is locked to, "" when it follows the newest; nil when it runs no
    /// such package, so there is nothing to lock (libinaba, internal/rules.PackageVersion).
    public static func packageVersion(_ command: [String]) -> String? {
        guard let json = try? JSONEncoder().encode(command), let b = try? libinaba(json, inaba_package_version) else { return nil }
        return String(decoding: b, as: UTF8.self)
    }

    /// The command with its package locked to version, or at @latest for an empty one (internal/rules.WithPackageVersion).
    public static func withPackageVersion(_ command: [String], _ version: String) -> [String] {
        struct Request: Encodable { let command: [String], version: String }
        guard let json = try? JSONEncoder().encode(Request(command: command, version: version)),
              let b = try? libinaba(json, inaba_with_package_version),
              let locked = try? JSONDecoder().decode([String].self, from: b) else { return command }
        return locked
    }
    #endif

    /// The code `inaba login` shows, as BCDF-GHJK, from what was typed; nil until it has its eight letters.
    public static func deviceCode(_ typed: String) -> String? {
        let letters = typed.uppercased().filter { $0.isASCII && $0.isLetter }
        guard letters.count == 8 else { return nil }
        return "\(letters.prefix(4))-\(letters.suffix(4))"
    }

    /// The code in the link `inaba login` opens, …/ui/device?code=…; nil for any other link.
    public static func deviceCode(in url: URL) -> String? {
        guard url.path.hasSuffix("/device") else { return nil }
        return URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "code" }?.value ?? ""
    }

    /// The token of an invite, from its link (…/ui/invite/{token}) or the token pasted alone; nil when it is neither.
    public static func inviteToken(_ typed: String) -> String? {
        let s = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if let url = URL(string: s), url.scheme != nil {
            let parts = url.pathComponents
            guard let at = parts.lastIndex(of: "invite"), at + 1 < parts.count else { return nil }
            return parts[at + 1]
        }
        return s.isEmpty || s.contains("/") || s.contains(where: \.isWhitespace) ? nil : s
    }

    /// Where an invite leads, for passing on: the web UI's page for it.
    public static func inviteURL(server: URL, token: String) -> URL {
        server.appending(path: "ui").appending(path: "invite").appending(path: token)
    }

    /// The address an automation's webhook is called at, outside the API.
    public static func webhookURL(server: URL, host: String, automation: String) -> URL {
        server.appending(path: "hooks").appending(path: host).appending(path: automation)
    }

    /// A password for someone else to sign in with once: long, random, and easy to copy.
    public static func randomPassword() -> String {
        var bytes = [UInt8](repeating: 0, count: 15)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return Data(bytes).base64EncodedString().replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
    }

    /// The ACP registry's icon for a provider: its own picture, else the agent its command runs, else the one its id names.
    public static func agentIcon(id: String, command: [String], icon: String, registry: [Inaba_V1_AcpAgent]) -> String? {
        if !icon.isEmpty { return icon }
        func package(_ a: Inaba_V1_AcpAgent) -> String? {
            // The package npx or uvx runs, or else the program itself: agy, not the acp that several are started with.
            let i = a.command.first == "npx" ? 2 : a.command.first == "uvx" ? 1 : 0
            guard i < a.command.count else { return nil }
            var name = a.command[i]
            if let at = name.dropFirst().lastIndex(of: "@") { name = String(name[..<at]) }
            if let eq = name.range(of: "==") { name = String(name[..<eq.lowerBound]) }
            return name
        }
        let ran = registry.first { a in
            guard let name = package(a), !name.isEmpty else { return false }
            return command.contains { $0 == name || $0.hasPrefix(name + "@") || $0.hasPrefix(name + "==") }
        }
        // The id the host suggests is made free with -2, -3…: claude-2 is still Claude.
        func base(_ id: String) -> String { id.replacingOccurrences(of: #"-\d+$"#, with: "", options: .regularExpression) }
        let named = registry.first { $0.id == id || $0.id == "\(id)-acp" || (!$0.providerID.isEmpty && base($0.providerID) == base(id)) }
        return (ran ?? named).map(\.icon).flatMap { $0.isEmpty ? nil : $0 }
    }
}
