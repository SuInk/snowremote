// swift-tools-version: 6.0

// The Mac app's UU Remote side: a UU account, and AnyRemote computers reached through UU's port
// mapping, behind a C API the Go app loads (internal/uiapp/uu_darwin.go). Built by `make build-app`
// into resources/darwin/libanyremote_uu.dylib, next to WebRTC.framework.
import PackageDescription

let package = Package(
    name: "AnyRemoteUU",
    platforms: [.macOS(.v15)],
    products: [
        .library(name: "AnyRemoteUU", type: .dynamic, targets: ["AnyRemoteUU"]),
    ],
    dependencies: [
        .package(url: "https://github.com/mizorewww/UURemoteKit.git", revision: "940182f6fd1e536633195c5ceafdcec6aafc256d"),
    ],
    targets: [
        .target(
            name: "AnyRemoteUU",
            dependencies: [.product(name: "UURemoteKit", package: "UURemoteKit")],
            swiftSettings: [.swiftLanguageMode(.v5)],
            linkerSettings: [.unsafeFlags(["-Xlinker", "-rpath", "-Xlinker", "@loader_path"])]
        ),
    ]
)
