// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "CommandemRelaunch",
    platforms: [.macOS(.v14)],
    products: [.library(name: "CommandemRelaunch", targets: ["CommandemRelaunch"])],
    targets: [
        .target(name: "CommandemRelaunch"),
        .testTarget(name: "CommandemRelaunchTests", dependencies: ["CommandemRelaunch"])
    ]
)
