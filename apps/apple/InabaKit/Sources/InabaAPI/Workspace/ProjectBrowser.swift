import Foundation
import InabaProto

/// A project's entry in the host's browser settings: the named profile it picked ("" for its own) and its Chrome
/// switches; nil when it has neither, so the entry goes.
public func projectBrowserEntry(profile: String, flags: [String]) -> Inaba_V1_BrowserProfile? {
    var p = Inaba_V1_BrowserProfile()
    (p.profile, p.flags) = (profile, flags)
    return profile.isEmpty && flags.isEmpty ? nil : p
}
