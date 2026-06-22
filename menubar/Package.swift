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
// SwiftTerm is the menubar's first external dependency, taken deliberately:
// the Shell tab's real interactive terminal (PTY + ANSI/VT100 emulation) is
// exactly the "don't hand-roll it" case the dependency doctrine allows -- the
// same reasoning that took bubbletea for the Go TUI. It also exposes the color
// + font hooks that let the terminal honor polaris's AppTheme / StatusPalette
// (bg/fg follow the appearance mode, caret/selection follow the accent, and a
// color-blind-safe ANSI palette rides the existing toggle).
let package = Package(
    name: "PolarisMenuBar",
    platforms: [.macOS(.v13)],
    dependencies: [
        .package(url: "https://github.com/migueldeicaza/SwiftTerm", from: "1.13.0")
    ],
    targets: [
        .executableTarget(
            name: "PolarisMenuBar",
            dependencies: [.product(name: "SwiftTerm", package: "SwiftTerm")],
            path: "Sources/PolarisMenuBar"
        ),
        .testTarget(
            name: "PolarisMenuBarTests",
            dependencies: ["PolarisMenuBar"],
            path: "Tests/PolarisMenuBarTests"
        )
    ]
)
