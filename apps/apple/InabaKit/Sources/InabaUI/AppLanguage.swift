import Foundation

/// The app's own language, kept where macOS keeps each app's: its `AppleLanguages` default, which
/// System Settings › General › Language & Region › Applications writes too. The app reads it when it
/// opens, so a new choice shows after a relaunch.
public enum AppLanguage {
    static let key = "AppleLanguages"

    /// The languages the app is translated into: the one it is written in first, then the rest by
    /// identifier, as the bundle lists them in no set order.
    public static func localizations(_ bundle: Bundle = .main) -> [String] {
        let first = bundle.developmentLocalization
        return bundle.localizations.filter { $0 != "Base" }.sorted { ($0 == first ? 0 : 1, $0) < ($1 == first ? 0 : 1, $1) }
    }

    /// A language in its own words: English, 한국어, 日本語, 简体中文, 繁體中文.
    public static func name(_ id: String) -> String {
        Locale(identifier: id).localizedString(forIdentifier: id) ?? id
    }

    /// The localization chosen for this app, or nil when it follows the system. Only the app's own
    /// domain is read: the global domain always holds the system's list.
    public static func chosen(among localizations: [String] = localizations(), defaults: UserDefaults = .standard, domain: String = Bundle.main.bundleIdentifier ?? "") -> String? {
        guard let preferred = defaults.persistentDomain(forName: domain)?[key] as? [String], !preferred.isEmpty else { return nil }
        // "ko-KR" chooses "ko", as the bundle would pick it.
        return Bundle.preferredLocalizations(from: localizations, forPreferences: preferred).first
    }

    /// Chooses a localization for the app, or the system's when nil.
    public static func choose(_ id: String?, defaults: UserDefaults = .standard) {
        if let id { defaults.set([id], forKey: key) } else { defaults.removeObject(forKey: key) }
    }
}
