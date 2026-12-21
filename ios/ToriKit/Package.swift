// swift-tools-version: 6.0
import PackageDescription

// The iPhone app's library and sync engine. CloudKit transport is shared with
// the Mac app's native bridge, so both speak the same records.
let package = Package(
    name: "ToriKit",
    platforms: [.iOS("26.0"), .macOS(.v14)],
    products: [.library(name: "ToriKit", targets: ["ToriKit"])],
    dependencies: [.package(path: "../../modules/cloudsync/swift")],
    targets: [
        .target(name: "ToriKit", dependencies: [.product(name: "ToriCloud", package: "swift")]),
        .testTarget(name: "ToriKitTests", dependencies: ["ToriKit"]),
    ],
    swiftLanguageModes: [.v5]
)
