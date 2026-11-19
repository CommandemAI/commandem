// swift-tools-version:5.9
import PackageDescription

// A standalone package on purpose: the `make your-day` suite launches the real
// app out of process and needs nothing from the app's modules, so it builds in
// seconds instead of recompiling the app's huge test target. The ordinary
// package (menubar/Package.swift) never lists this directory, so the Swift
// cohorts never see it. Every test also skips unless YOUR_DAY_RUN=1.
let package = Package(
    name: "YourDay",
    platforms: [.macOS(.v14)],
    targets: [
        .testTarget(name: "YourDayTests", path: ".", exclude: ["Package.swift", ".build"])
    ]
)
