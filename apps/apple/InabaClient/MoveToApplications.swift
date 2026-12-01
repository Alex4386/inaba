import AppKit

/// Opened from its disk image, or from Downloads (where macOS runs it off a read-only copy, App Translocation),
/// inaba offers once a launch to move itself to Applications, where it stays after the image is ejected and can
/// update itself. As LetsMove does for many Mac apps; it is Objective-C, copied in rather than a package, and
/// none of the Swift ports is widely used, so this is the part of it inaba needs.
enum MoveToApplications {
    @MainActor static func offer() {
        let here = Bundle.main.bundleURL
        let readOnly = (try? here.resourceValues(forKeys: [.volumeIsReadOnlyKey]))?.volumeIsReadOnly ?? false
        guard readOnly || here.path.contains("/AppTranslocation/") else { return }
        let alert = NSAlert()
        alert.messageText = "Move to Applications?"
        alert.informativeText = "Inaba is running from where it was downloaded. In the Applications folder it keeps running after you eject the disk image, and it can update itself."
        alert.addButton(withTitle: "Move to Applications")
        alert.addButton(withTitle: "Not Now")
        NSApp.activate()
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        let original = originalURL(of: here)
        let destination = URL(filePath: "/Applications").appending(path: here.lastPathComponent)
        do {
            // The one there now, and one from before the app was named Inaba.app (the same path on a disk that ignores case).
            for old in [destination, URL(filePath: "/Applications/inaba.app")] where FileManager.default.fileExists(atPath: old.path) {
                try FileManager.default.trashItem(at: old, resultingItemURL: nil)
            }
            try FileManager.default.copyItem(at: here, to: destination)
        } catch {
            NSAlert(error: error).runModal()
            return
        }
        // Still quarantined, the copy would be translocated again; the person already chose to open it.
        (try? Process.run(URL(filePath: "/usr/bin/xattr"), arguments: ["-dr", "com.apple.quarantine", destination.path]))?.waitUntilExit()
        // The copy left in Downloads goes to the Trash; one on the disk image goes with the image.
        if original.path.hasPrefix(FileManager.default.homeDirectoryForCurrentUser.appending(path: "Downloads").path) {
            try? FileManager.default.trashItem(at: original, resultingItemURL: nil)
        }
        // Opened again once this one has quit, so the two never run the host at once.
        let relaunch = "while kill -0 \(getpid()) 2>/dev/null; do sleep 0.2; done; open \"$0\""
        _ = try? Process.run(URL(filePath: "/bin/sh"), arguments: ["-c", relaunch, destination.path])
        // The host has not started yet: there is nothing to stop.
        exit(0)
    }

    /// Where a translocated app really is, which macOS tells through Security's SecTranslocateCreateOriginalPathForURL
    /// (in the framework, though not in its headers, so it is looked up as LetsMove does); the app itself otherwise.
    private static func originalURL(of url: URL) -> URL {
        typealias Original = @convention(c) (CFURL, UnsafeMutablePointer<Unmanaged<CFError>?>?) -> Unmanaged<CFURL>?
        guard url.path.contains("/AppTranslocation/"),
              let security = dlopen("/System/Library/Frameworks/Security.framework/Security", RTLD_LAZY),
              let symbol = dlsym(security, "SecTranslocateCreateOriginalPathForURL"),
              let found = unsafeBitCast(symbol, to: Original.self)(url as CFURL, nil)
        else { return url }
        return found.takeRetainedValue() as URL
    }
}
