// swift-tools-version: 5.9
import PackageDescription

// PolarisMenuBar is the macOS menubar shell — a thin SwiftUI front-end
// that consumes the Go CLI's `polaris stream` NDJSON output and shells
// back to `polaris` for dispatch verbs. No business logic lives here;
// the Go core remains the source of truth for project/source state.
let package = Package(
    name: "PolarisMenuBar",
    platforms: [.macOS(.v13)],
    targets: [
        .executableTarget(
            name: "PolarisMenuBar",
            path: "Sources/PolarisMenuBar"
        )
    ]
)
