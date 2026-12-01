import Foundation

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

/// The events a notification channel can hear, as the server names them.
public enum ChannelEvents {
    public static let all = ["turn.ended", "turn.failed", "input.needed"]

    /// What is sent for the events chosen: all of them is none named, which also takes events added later.
    public static func wire(_ chosen: Set<String>) -> [String] {
        chosen.isSuperset(of: all) ? [] : all.filter(chosen.contains)
    }

    /// The events a channel hears, as chosen: none named is all.
    public static func chosen(_ wire: [String]) -> Set<String> {
        wire.isEmpty ? Set(all) : Set(wire)
    }
}
