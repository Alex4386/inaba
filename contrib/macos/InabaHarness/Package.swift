// swift-tools-version:5.9
// A minimal app shell around libinaba: captures the screen with ScreenCaptureKit, sends
// input with CGEvent, offers both to the host, and runs it. Build libinaba first:
//   make libinaba && swift build -c release --package-path contrib/macos/InabaHarness
import PackageDescription

let package = Package(
    name: "InabaHarness",
    platforms: [.macOS(.v14)],
    targets: [
        // libinaba's header; the archive is linked below.
        .systemLibrary(name: "CInaba", path: "Sources/CInaba"),
        .executableTarget(
            name: "InabaHarness",
            dependencies: ["CInaba"],
            linkerSettings: [
                .unsafeFlags(["-L../../../build", "-linaba"]),
                .linkedLibrary("resolv"),
                .linkedFramework("CoreFoundation"),
                .linkedFramework("Security"),
                .linkedFramework("IOKit"),
                .linkedFramework("ScreenCaptureKit"),
                .linkedFramework("CoreMedia"),
                .linkedFramework("CoreVideo"),
                .linkedFramework("ApplicationServices"),
            ]
        ),
    ]
)
