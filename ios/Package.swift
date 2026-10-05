// swift-tools-version:5.9
// SwiftPM harness for the iOS app's LOGIC tests (Models / DemoData /
// CommandemAPI / Keychain -- all Foundation-only, no SwiftUI). It exists so
// `make ios-test` runs in seconds on the Mac with no simulator and no iOS
// platform download: this Xcode has no iOS platform components installed, so
// xcodebuild offers zero iOS destinations until ~8 GB of components are
// pulled (Xcode > Settings > Components). The xcodegen CommandemTests target
// in project.yml runs THE SAME Tests/ files under a real simulator once the
// platform is installed -- one set of test files, two runners, no drift.
// The app itself still builds via project.yml (this package compiles only
// the whitelisted logic files; views are deliberately not part of it).
import PackageDescription

let package = Package(
    name: "CommandemIOSLogic",
    platforms: [.macOS(.v14), .iOS(.v17)],
    dependencies: [
        .package(path: "../menubar"),
    ],
    targets: [
        .target(
            name: "Commandem",
            dependencies: [
                .product(name: "PlanningSyncContract", package: "menubar"),
                .product(name: "GestureContract", package: "menubar"),
            ],
            path: "Sources",
            exclude: [
                "ApprovalsView.swift", "ChatView.swift", "CommandemApp.swift", "FleetView.swift",
                "Info.plist", "PrivacyInfo.xcprivacy", "ProjectDetailView.swift", "RoadmapView.swift",
                "QRScannerView.swift", "ReachabilityModel.swift", "SetupView.swift",
                "StatusPalette.swift", "StatusView.swift", "MobileThemeViews.swift",
            ],
            sources: ["Models.swift", "ChatModels.swift", "MobileTranscript.swift", "MobileReviewModel.swift", "MobileInteractionEvents.swift", "DemoData.swift", "CommandemAPI.swift", "CommandemAPI+Chat.swift", "ConnectionProfiles.swift", "Keychain.swift", "MobileThemePrefs.swift", "MobileLayoutPolicy.swift"]
        ),
        .testTarget(
            name: "CommandemTests",
            dependencies: [
                "Commandem",
                .product(name: "PlanningSyncContract", package: "menubar"),
                .product(name: "GestureContract", package: "menubar"),
            ],
            path: "Tests"
        ),
    ]
)
