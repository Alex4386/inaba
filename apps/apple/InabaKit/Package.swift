// swift-tools-version:6.0
// What the Apple apps share, written once: inaba's API as Swift (generated from proto/ by `make gen`),
// the client that calls a server and its hosts, the views both apps draw alike,
// and the bridge to libinaba that only the macOS app carries. Inaba.xcodeproj's InabaClient (macOS)
// and InabaYoke (iOS) depend on it; `swift test` runs its tests on their own, after `make libinaba-yoke`.
import Foundation
import PackageDescription

// The yoke subset's archive for this Mac, which the tests link (make libinaba-yoke).
let yokeArchive = URL(fileURLWithPath: #filePath).appending(path: "../../../../build/LibinabaYoke.xcframework/macos-arm64").standardized.path

let package = Package(
    name: "InabaKit",
    // macOS: the Makefile's MACOS_MIN, as InabaClient is built for. iOS and Mac Catalyst: InabaYoke's deployment target.
    // watchOS: InabaYokeWatch's, the one paired with iOS 18.
    platforms: [.macOS(.v15), .iOS(.v18), .macCatalyst(.v18), .watchOS(.v11)],
    products: [
        .library(name: "InabaProto", targets: ["InabaProto"]),
        .library(name: "InabaAPI", targets: ["InabaAPI"]),
        .library(name: "InabaUI", targets: ["InabaUI"]),
        .library(name: "InabaBridge", targets: ["InabaBridge"]),
        .library(name: "InabaPush", targets: ["InabaPush"]),
        .library(name: "InabaActivity", targets: ["InabaActivity"]),
    ],
    dependencies: [
        // The runtimes for the code make gen's Swift plugins generate, which it builds from these very
        // packages (protoc-gen-swift, protoc-gen-connect-swift): each moves with its plugin, and with the
        // version the Makefile falls back to on buf.build.
        .package(url: "https://github.com/apple/swift-protobuf.git", exact: "1.31.0"),
        .package(url: "https://github.com/connectrpc/connect-swift.git", exact: "1.2.3"),
    ],
    targets: [
        // Every message of proto/inaba, generated: the one Swift copy of them.
        .target(name: "InabaProto", dependencies: [.product(name: "SwiftProtobuf", package: "swift-protobuf")]),
        // The Connect clients, generated, and Inaba: a server's and its hosts' services, signed in.
        // Without libinaba on watchOS, which Go does not build for: the watch app goes without what calls it.
        .target(name: "InabaAPI", dependencies: ["InabaProto", .target(name: "LibinabaYoke", condition: .when(platforms: [.macOS, .iOS, .macCatalyst])), .product(name: "Connect", package: "connect-swift")]),
        // SwiftUI views drawn the same in both apps.
        .target(name: "InabaUI"),
        // libinaba's C API (Sources/InabaBridge/module.modulemap); macOS only, after `make libinaba`.
        .systemLibrary(name: "InabaBridge"),
        // libinaba's yoke subset (Sources/LibinabaYoke/module.modulemap): the business routines yoke shares with
        // the host, in Go. For yoke and its extension only: InabaClient links the full libinaba, which has them too.
        .systemLibrary(name: "LibinabaYoke"),
        // Opening what the server seals to a device with libinaba: for yoke and its notification extension,
        // which links nothing else but libinaba's yoke subset.
        .target(name: "InabaPush", dependencies: ["InabaActivity", "LibinabaYoke"]),
        // A thread's Live Activity, the device's key, the push relay, and opening what the server seals to it (a
        // turn's state, a notification), in CryptoKit alone: for yoke, its Live Activity's widget and the watch,
        // which link no libinaba.
        .target(name: "InabaActivity"),
        .testTarget(name: "InabaAPITests", dependencies: ["InabaAPI"], linkerSettings: [.unsafeFlags(["-L", yokeArchive])]),
        .testTarget(name: "InabaPushTests", dependencies: ["InabaPush"], linkerSettings: [.unsafeFlags(["-L", yokeArchive])]),
        .testTarget(name: "InabaActivityTests", dependencies: ["InabaActivity"]),
        .testTarget(name: "InabaUITests", dependencies: ["InabaUI"]),
    ],
    swiftLanguageModes: [.v5]
)
