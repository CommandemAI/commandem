// swift-tools-version:5.9
// SwiftPM harness for the iOS app's LOGIC tests (Models / DemoData /
// CommandemAPI / Keychain -- all Foundation-only, no SwiftUI). It exists so
// `make ios-test` runs on the Mac without requiring an iOS simulator runtime.
// The xcodegen CommandemTests target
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
                .product(name: "CollaborationSyncContract", package: "menubar"),
                .product(name: "DesignTokens", package: "menubar"),
            ],
            path: "Sources",
            exclude: [
                "ApprovalsView.swift", "ChatView.swift", "CommandemApp.swift", "FleetView.swift",
                "Info.plist", "PrivacyInfo.xcprivacy", "ProjectDetailView.swift", "RoadmapView.swift",
                "QRScannerView.swift", "ReachabilityModel.swift", "SetupView.swift",
                "StatusPalette.swift", "StatusView.swift", "MobileThemeViews.swift",
                "MobileDestinationsView.swift", "MobileRecoveryInboxView.swift", "MobileGestureShortcutPad.swift", "MobileWordmarkView.swift", "MobileNeedsYou.swift", "ProjectPageViews.swift", "MobileBridgeView.swift", "MobileBotsView.swift", "MobileOwnerStepsView.swift", "ReadFailureView.swift", "StaleDataBanner.swift", "SnapshotReadinessView.swift",
            ],
            sources: ["Models.swift", "ChatModels.swift", "MobileTranscript.swift", "MobileActivityFixture.swift", "MobileChatSteering.swift", "MobileReviewModel.swift", "MobileInteractionEvents.swift", "DemoData.swift", "CommandemAPI.swift", "CommandemAPI+Chat.swift", "ConnectionProfiles.swift", "Keychain.swift", "MobileThemePrefs.swift", "MobileLayoutPolicy.swift", "MobileDestinationsModel.swift", "CommandemAPI+Destinations.swift", "LocalCommentsRecovery.swift", "CommandemAPI+RecoveryInbox.swift", "MobileRecoveryInboxModel.swift", "MobileGestureShortcutSession.swift", "MobileWordmark.swift", "MobileTransport.swift", "MobileAccessMode.swift", "MobileRootTabs.swift", "MobileNeedsYouModel.swift", "MobileChatEntry.swift", "MobileProjectPage.swift", "MobileBridge.swift", "CommandemAPI+Bridge.swift", "MobileBucket.swift", "MobileInlineCode.swift", "MobileChangeStream.swift", "MobileBots.swift", "CommandemAPI+Bots.swift", "MobileReadFailure.swift", "StatusQueueState.swift", "MobileRefresh.swift", "MobileStreamEnd.swift", "SnapshotReadiness.swift", "CommandemAPI+OwnerSteps.swift", "MobileOwnerStepsModel.swift"]
        ),
        .testTarget(
            name: "CommandemTests",
            dependencies: [
                "Commandem",
                .product(name: "PlanningSyncContract", package: "menubar"),
                .product(name: "GestureContract", package: "menubar"),
                .product(name: "CollaborationSyncContract", package: "menubar"),
                .product(name: "DesignTokens", package: "menubar"),
            ],
            path: "Tests"
        ),
    ]
)
