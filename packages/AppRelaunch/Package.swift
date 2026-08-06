// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "AppRelaunch",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "AppRelaunch", targets: ["AppRelaunch"]),
    ],
    targets: [
        .target(name: "AppRelaunch"),
        .testTarget(name: "AppRelaunchTests", dependencies: ["AppRelaunch"]),
    ]
)
