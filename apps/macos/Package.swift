// swift-tools-version:6.0
// The macOS app: the inaba host (libinaba) in a menu bar app that provides the desktop.
//   make libinaba && apps/macos/make-app.sh
import PackageDescription

let package = Package(
    name: "Inaba",
    // The Makefile's MACOS_MIN, which libinaba and Info.plist are built for.
    platforms: [.macOS(.v15)],
    dependencies: [
        // The API's messages and the views shared with inaba-yoke.
        .package(path: "../InabaKit"),
    ],
    targets: [
        // libinaba's header; the archive is linked below, from the repository's build folder.
        .systemLibrary(name: "CInaba", path: "Sources/CInaba"),
        .executableTarget(
            name: "Inaba",
            dependencies: ["CInaba", .product(name: "InabaProto", package: "InabaKit"), .product(name: "InabaUI", package: "InabaKit")],
            linkerSettings: [
                .unsafeFlags(["-L../../build", "-linaba"]),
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
    ],
    swiftLanguageModes: [.v5]
)
