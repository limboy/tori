// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Cloudsync",
    platforms: [.macOS(.v12), .iOS(.v17)],
    products: [
        .library(name: "Cloudsync", type: .dynamic, targets: ["Cloudsync"]),
        .library(name: "ToriCloud", targets: ["ToriCloud"]),
    ],
    targets: [
        .target(name: "ToriCloud"),
        .target(name: "Cloudsync", dependencies: ["ToriCloud"]),
    ],
    swiftLanguageModes: [.v5]
)
