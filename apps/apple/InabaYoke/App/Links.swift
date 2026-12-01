import UIKit

/// Where yoke's privacy policy and support are, as the App Store asks them to be reachable in the app too.
enum Links {
    /// How to run a server of one's own: the README's Try it.
    static let setUp = URL(string: "https://github.com/Alex4386/inaba#try-it")!
    static let privacy = URL(string: "https://github.com/Alex4386/inaba/blob/main/docs/YOKE-PRIVACY.md")!
    static let support = URL(string: "https://github.com/Alex4386/inaba/issues")!
    /// The version the App Store shows, and the build.
    static var version: String {
        let info = Bundle.main.infoDictionary ?? [:]
        return "\(info["CFBundleShortVersionString"] as? String ?? "?") (\(info["CFBundleVersion"] as? String ?? "?"))"
    }

    /// The app's icon as the home screen shows it: on iPhone and iPad the image it is flattened to, on the Mac its .icns.
    static var icon: UIImage? {
        let info = Bundle.main.infoDictionary ?? [:]
        let files = ((info["CFBundleIcons"] as? [String: Any])?["CFBundlePrimaryIcon"] as? [String: Any])?["CFBundleIconFiles"] as? [String]
        if let name = files?.last, let image = UIImage(named: name) { return image }
        return Bundle.main.path(forResource: info["CFBundleIconFile"] as? String, ofType: "icns").flatMap(UIImage.init(contentsOfFile:))
    }
}
