import Foundation

extension Inaba {
    /// What every call to the server says the app is (User-Agent), sign-in's too, for its list of signed-in apps to say
    /// what device each is on: "InabaYoke/1.4 (iPhone17,1; iOS 18.2)", the model identifier and the system, which
    /// internal/server/device.go reads and names ("iPhone 16 Pro"). Android's is userAgent in the app's Inaba.kt.
    public static let userAgent: String = {
        let info = Bundle.main.infoDictionary ?? [:]
        let app = ((info["CFBundleName"] as? String) ?? "").filter { $0.isLetter || $0.isNumber }
        let version = part((info["CFBundleShortVersionString"] as? String) ?? "0").replacingOccurrences(of: " ", with: "-")
        return "\(app.isEmpty ? "Inaba" : app)/\(version) (\(part(model)); \(part(system)))"
    }()

    /// The languages the person reads, for the places the server names in its lists.
    static var acceptLanguage: String { Locale.preferredLanguages.prefix(4).joined(separator: ", ") }

    /// The session every call goes through: ephemeral, so no cookie is kept on disk (the token is the only credential,
    /// and the caller keeps it), and naming the app on each call.
    static var configuration: URLSessionConfiguration {
        let c = URLSessionConfiguration.ephemeral
        c.httpAdditionalHeaders = ["User-Agent": userAgent, "Accept-Language": acceptLanguage]
        return c
    }

    /// What would break the parentheses or the "; " between the parts is left out of each.
    private static func part(_ s: String) -> String {
        String(s.map { ";()\r\n".contains($0) ? " " : $0 }).trimmingCharacters(in: .whitespaces)
    }

    /// The device's model identifier, such as "iPhone17,1", "iPad16,5" or, on a Mac, "Mac14,2".
    static var model: String {
        #if targetEnvironment(simulator)
        if let simulated = ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] { return simulated }
        #endif
        // On a Mac, the machine is only "arm64": the model is hw.model.
        if ProcessInfo.processInfo.isMacCatalystApp || ProcessInfo.processInfo.isiOSAppOnMac { return sysctl("hw.model") }
        #if os(macOS)
        return sysctl("hw.model")
        #else
        var u = utsname()
        uname(&u)
        return withUnsafeBytes(of: u.machine) { String(decoding: $0.prefix { $0 != 0 }, as: UTF8.self) }
        #endif
    }

    /// The system and its version, such as "iOS 18.2", "iPadOS 18.2" or "macOS 15.2".
    static var system: String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        let version = "\(v.majorVersion).\(v.minorVersion)" + (v.patchVersion > 0 ? ".\(v.patchVersion)" : "")
        let name: String
        #if os(watchOS)
        name = "watchOS"
        #elseif os(macOS)
        name = "macOS"
        #else
        // shortcut: on Mac Catalyst the version may be the iOS one macOS reports to iOS apps; read the macOS one if it matters.
        name = ProcessInfo.processInfo.isMacCatalystApp || ProcessInfo.processInfo.isiOSAppOnMac ? "macOS" : model.hasPrefix("iPad") ? "iPadOS" : "iOS"
        #endif
        return "\(name) \(version)"
    }

    private static func sysctl(_ name: String) -> String {
        var size = 0
        guard sysctlbyname(name, nil, &size, nil, 0) == 0, size > 0 else { return "" }
        var buffer = [CChar](repeating: 0, count: size)
        guard sysctlbyname(name, &buffer, &size, nil, 0) == 0 else { return "" }
        return String(decoding: buffer.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }, as: UTF8.self)
    }
}
