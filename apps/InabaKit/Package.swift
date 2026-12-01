// swift-tools-version:6.0
// What the Apple apps share, written once: inaba's API as Swift (generated from proto/ by
// `make gen`, buf.gen.swift.yaml), the client that calls a server and its hosts, and the views
// both apps draw alike. apps/macos and apps/inaba-yoke/ios depend on it by path.
import PackageDescription

let package = Package(
    name: "InabaKit",
    // macOS: the Makefile's MACOS_MIN, as apps/macos says. iOS: apps/inaba-yoke/ios's deployment target.
    platforms: [.macOS(.v15), .iOS(.v18)],
    products: [
        .library(name: "InabaProto", targets: ["InabaProto"]),
        .library(name: "InabaClient", targets: ["InabaClient"]),
        .library(name: "InabaUI", targets: ["InabaUI"]),
    ],
    dependencies: [
        // The runtimes for the code buf.gen.swift.yaml's plugins generate: each moves with its plugin.
        .package(url: "https://github.com/apple/swift-protobuf.git", exact: "1.31.0"),
        .package(url: "https://github.com/connectrpc/connect-swift.git", exact: "1.2.3"),
    ],
    targets: [
        // Every message of proto/inaba, generated: the one Swift copy of them.
        .target(name: "InabaProto", dependencies: [.product(name: "SwiftProtobuf", package: "swift-protobuf")]),
        // The Connect clients, generated, and Inaba: a server's and its hosts' services, signed in.
        .target(name: "InabaClient", dependencies: ["InabaProto", .product(name: "Connect", package: "connect-swift")]),
        // SwiftUI views drawn the same in both apps.
        .target(name: "InabaUI"),
        .testTarget(name: "InabaClientTests", dependencies: ["InabaClient"]),
    ],
    swiftLanguageModes: [.v5]
)
