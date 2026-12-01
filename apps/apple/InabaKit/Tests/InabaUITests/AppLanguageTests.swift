import Foundation
import Testing
@testable import InabaUI

struct AppLanguageTests {
    let languages = ["en", "ko", "ja", "zh-Hans", "zh-Hant"]

    private func suite() -> (UserDefaults, String) {
        let name = "AppLanguageTests.\(UUID().uuidString)"
        return (UserDefaults(suiteName: name)!, name)
    }

    @Test func followsTheSystemUntilChosen() {
        let (defaults, name) = suite()
        defer { defaults.removePersistentDomain(forName: name) }
        #expect(AppLanguage.chosen(among: languages, defaults: defaults, domain: name) == nil)

        AppLanguage.choose("ja", defaults: defaults)
        #expect(AppLanguage.chosen(among: languages, defaults: defaults, domain: name) == "ja")

        AppLanguage.choose(nil, defaults: defaults)
        #expect(AppLanguage.chosen(among: languages, defaults: defaults, domain: name) == nil)
    }

    @Test func aRegionalChoiceIsItsLocalization() {
        let (defaults, name) = suite()
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set(["ko-KR"], forKey: "AppleLanguages")
        #expect(AppLanguage.chosen(among: languages, defaults: defaults, domain: name) == "ko")
        defaults.set(["zh-Hant-TW"], forKey: "AppleLanguages")
        #expect(AppLanguage.chosen(among: languages, defaults: defaults, domain: name) == "zh-Hant")
    }

    @Test func eachLanguageIsNamedInItsOwnWords() {
        #expect(languages.map(AppLanguage.name) == ["English", "한국어", "日本語", "简体中文", "繁體中文"])
    }
}
