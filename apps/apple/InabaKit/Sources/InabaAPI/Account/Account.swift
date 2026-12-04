import Foundation
import InabaProto
#if canImport(LibinabaYoke)
import LibinabaYoke
#endif

#if canImport(LibinabaYoke)
/// A password as the server takes it, by its own rule (libinaba), so a short one is caught before it is sent.
public enum Password {
    /// The fewest characters it has.
    public static let minimum = Int(inaba_password_min())

    /// Whether the server would take it: counted as the server counts, in code points rather than what Swift calls characters.
    public static func valid(_ password: String) -> Bool {
        (try? libinaba(Data(password.utf8), inaba_password_check)) != nil
    }
}
#endif

/// The language new threads' agents talk in, as the web UI's settings choose it.
public enum AgentLanguage {
    /// The languages inaba speaks, by tag, each named in itself.
    public static let languages: [(tag: String, name: String)] = [
        ("en", "English"), ("ko", "한국어"), ("ja", "日本語"), ("zh-Hans", "简体中文"), ("zh-Hant", "繁體中文"),
    ]

    /// The tag a new thread is made with for a choice ("interface", "auto" or a tag), given the app's
    /// language; empty leaves it to the agent.
    public static func tag(choice: String, interface: String) -> String {
        switch choice {
        case "", "interface": interface
        case "auto": ""
        default: choice
        }
    }
}

/// A browser as people name it, from the user agent it signed in with: "Safari · macOS".
public func browserName(_ agent: String) -> String {
    func has(_ s: String) -> Bool { agent.contains(s) }
    let browser = has("Edg/") ? "Edge" : has("Chrome/") ? "Chrome" : has("Firefox/") ? "Firefox" : has("Safari/") ? "Safari" : ""
    let os = has("Mac OS X") && !has("iPhone") && !has("iPad") ? "macOS" : has("Windows") ? "Windows" : has("Android") ? "Android"
        : has("iPhone") || has("iPad") ? "iOS" : has("Linux") ? "Linux" : ""
    let name = [browser, os].filter { !$0.isEmpty }.joined(separator: " · ")
    return name.isEmpty ? (agent.isEmpty ? "—" : agent) : name
}

#if canImport(LibinabaYoke)
/// The events a notification channel can hear, as the server names them.
public enum ChannelEvents {
    /// From the server's own list (libinaba), in the order they are offered.
    public static let all = (try? Inaba_V1_ChannelEvents(serializedBytes: libinaba(Data()) { _, _, out, n in inaba_channel_events(out, n) }))?.events ?? []

    /// What is sent for the events chosen: all of them is none named, which also takes events added later.
    public static func wire(_ chosen: Set<String>) -> [String] {
        chosen.isSuperset(of: all) ? [] : all.filter(chosen.contains)
    }

    /// The events a channel hears, as chosen: none named is all.
    public static func chosen(_ wire: [String]) -> Set<String> {
        wire.isEmpty ? Set(all) : Set(wire)
    }
}
#endif
