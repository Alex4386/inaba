// swift-tools-version:6.0
// The macOS app: the inaba host (libinaba) in a menu bar app that provides the desktop.
//   make libinaba && apps/macos/make-app.sh
import PackageDescription

let package = Package(
    name: "Inaba",
    // The Makefile's MACOS_MIN, which libinaba and Info.plist are built for.
    platforms: [.macOS(.v15)],
    dependencies: [
        // The runtime for the code buf.gen.swift.yaml's plugin generates: the two move together.
        .package(url: "https://github.com/apple/swift-protobuf.git", exact: "1.31.0"),
    ],
    targets: [
        // libinaba's header; the archive is linked below, from the repository's build folder.
        .systemLibrary(name: "CInaba", path: "Sources/CInaba"),
        .executableTarget(
            name: "Inaba",
            dependencies: ["CInaba", .product(name: "SwiftProtobuf", package: "swift-protobuf")],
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
