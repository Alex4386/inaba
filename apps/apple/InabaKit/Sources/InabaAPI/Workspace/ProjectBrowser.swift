import Foundation
import InabaProto

/// Whose browser profile a project's threads use, as the web UI's project settings offer it.
public enum ProjectBrowserMode: String, CaseIterable, Sendable {
    /// As the host's settings say.
    case host
    /// One of the project's own, shared by its threads.
    case own
    /// A named profile, shared with every project that names it.
    case named
    /// Each thread one of its own.
    case thread

    /// The mode the project's entry in the host's browser settings stands for; no entry follows the host.
    public init(_ own: Inaba_V1_BrowserProfile?) {
        self = own.map { $0.profile.isEmpty ? ($0.sharing == .project ? .own : $0.sharing == .thread ? .thread : .host) : .named } ?? .host
    }

    /// The project's entry for this mode, its profile name and switches; nil when there is nothing to keep, so the entry goes.
    public func profile(name: String, flags: [String]) -> Inaba_V1_BrowserProfile? {
        var p = Inaba_V1_BrowserProfile()
        p.sharing = self == .own ? .project : self == .thread ? .thread : .unspecified
        p.profile = self == .named ? name.trimmingCharacters(in: .whitespaces) : ""
        p.flags = flags
        return p.sharing == .unspecified && p.profile.isEmpty && p.flags.isEmpty ? nil : p
    }
}

/// The profile a project's threads end up with, as the host works it out, to reset: a named one, the project's own,
/// or nil when each thread has its own and none is kept.
public func browserResetTarget(_ settings: Inaba_V1_BrowserSettings, project: String) -> Inaba_V1_DeleteBrowserProfileRequest? {
    var req = Inaba_V1_DeleteBrowserProfileRequest()
    let own = settings.projects[project]
    let def = settings.defaults
    if let own, !own.profile.isEmpty { req.profile = own.profile; return req }
    if own?.sharing == .thread { return nil }
    if own?.sharing != .project {
        if !def.profile.isEmpty { req.profile = def.profile; return req }
        if def.sharing == .thread { return nil }
    }
    req.projectID = project
    return req
}
