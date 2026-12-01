import Foundation

/// Where yoke's privacy policy and support are, as the App Store asks them to be reachable in the app too.
enum Links {
    static let privacy = URL(string: "https://github.com/Alex4386/inaba/blob/main/docs/YOKE-PRIVACY.md")!
    static let support = URL(string: "https://github.com/Alex4386/inaba/issues")!
    /// The version the App Store shows, and the build.
    static var version: String {
        let info = Bundle.main.infoDictionary ?? [:]
        return "\(info["CFBundleShortVersionString"] as? String ?? "?") (\(info["CFBundleVersion"] as? String ?? "?"))"
    }
}
