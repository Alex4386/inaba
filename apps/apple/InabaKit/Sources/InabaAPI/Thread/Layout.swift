import Foundation
import InabaProto
#if canImport(LibinabaYoke)
import LibinabaYoke
#endif

/// The tabs of a thread's screen its driver uses in windows of their own, on the web: what the web shares in the
/// thread's layout (Thread.layout), read by libinaba (internal/rules.PoppedOut), so the apps say so where they list
/// those tabs. The rest of the layout is the web's own.
public enum PoppedOut {
    /// Every popped-out tab of a layout; none for one that cannot be read, or where libinaba is not (the watch).
    public static func of(layout: String) -> [Inaba_V1_PoppedOutTab] {
        #if canImport(LibinabaYoke)
        guard !layout.isEmpty, let b = try? libinaba(Data(layout.utf8), inaba_layout_popouts) else { return [] }
        return (try? Inaba_V1_PoppedOutTabs(serializedBytes: b))?.tabs ?? []
        #else
        return []
        #endif
    }
}

extension Array where Element == Inaba_V1_PoppedOutTab {
    /// Whether a tab of this surface (and, when given, showing this target: a page's id, a shell's) is popped out.
    public func has(_ surface: String, target: String? = nil) -> Bool {
        contains { $0.surface == surface && (target == nil || $0.target == target) }
    }
}
