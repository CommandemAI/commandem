// swift-tools-version: 5.9
import PackageDescription

// PolarisMenuBar is the macOS menubar shell — a thin SwiftUI front-end
// that consumes the Go CLI's `polaris stream` NDJSON output and shells
// back to `polaris` for dispatch verbs. No business logic lives here;
// the Go core remains the source of truth for project/source state.
//
// The test target is split out so `swift test` runs the unit suite
// without launching the app. Tests cover the pure-logic surface
// (decoders, state transitions, predicates, the markdown block
// parser, the FSEventsWatcher) plus an end-to-end snapshot
// baseline-comparison check. SwiftUI Views themselves are pinned
// via the snapshot path, not unit tests.
let package = Package(
    name: "PolarisMenuBar",
    platforms: [.macOS(.v13)],
    targets: [
        .executableTarget(
            name: "PolarisMenuBar",
            path: "Sources/PolarisMenuBar"
        ),
        .testTarget(
            name: "PolarisMenuBarTests",
            dependencies: ["PolarisMenuBar"],
            path: "Tests/PolarisMenuBarTests"
        )
    ]
)
