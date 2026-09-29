// swift-tools-version: 5.9
import PackageDescription

// CommandemMenuBar is the macOS menubar shell — a thin SwiftUI front-end
// that consumes the Go CLI's `commandem stream` NDJSON output and shells
// back to `commandem` for dispatch verbs. No business logic lives here;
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
// + font hooks that let the terminal honor commandem's AppTheme / StatusPalette
// (bg/fg follow the appearance mode, caret/selection follow the accent, and a
// color-blind-safe ANSI palette rides the existing toggle).
let package = Package(
    name: "CommandemMenuBar",
    platforms: [.macOS(.v14), .iOS(.v17)],
    products: [
        .library(name: "PlanningSyncContract", targets: ["PlanningSyncContract"]),
        .library(name: "CollaborationSyncContract", targets: ["CollaborationSyncContract"]),
    ],
    dependencies: [
        // The shared stale-build watcher (detection + user-chosen relaunch), now its own repo so
        // a second consumer (pathem) can adopt it by URL -- SwiftPM can't consume a package that
        // lives in a subdirectory of a git URL, so an in-tree path could never be shared. One
        // canonical source: both apps track `main` here. Private for now; goes public when either
        // app does. Local builds clone it via the git credential helper.
        .package(url: "https://github.com/example-org/private-repo.git", branch: "main"),
        .package(url: "https://github.com/migueldeicaza/SwiftTerm", from: "1.13.0"),
        // Pinned repository-owned copy of CodeEditSourceEditor 0.15.2. Its
        // manifest uses the local CodeEditSymbols compatibility target and
        // omits dependency-only SwiftLint; see vendor/CodeEditSourceEditor.
        .package(path: "vendor/CodeEditSourceEditor"),
        .package(url: "https://github.com/CodeEditApp/CodeEditLanguages", from: "0.1.0")
    ],
    targets: [
        .target(
            name: "PlanningSyncContract",
            path: "Sources/PlanningSyncContract"
        ),
        .target(
            name: "CollaborationSyncContract",
            path: "Sources/CollaborationSyncContract"
        ),
        .executableTarget(
            name: "CommandemMenuBar",
            dependencies: [
                "PlanningSyncContract",
                "CollaborationSyncContract",
                .product(name: "AppRelaunch", package: "AppRelaunch"),
                .product(name: "SwiftTerm", package: "SwiftTerm"),
                .product(name: "CodeEditSourceEditor", package: "CodeEditSourceEditor"),
                .product(name: "CodeEditLanguages", package: "CodeEditLanguages"),
            ],
            path: "Sources/CommandemMenuBar"
        ),
        // commandem-embed: a tiny CLI wrapping Apple's Natural Language on-device
        // embeddings (NLContextualEmbedding / NLEmbedding). The Go core shells
        // out to it as the `apple` embedding provider -- no SwiftTerm/UI deps,
        // just Foundation + NaturalLanguage system frameworks. Built product is
        // "CommandemEmbed"; build.sh installs it as ~/go/bin/commandem-embed.
        .executableTarget(
            name: "CommandemEmbed",
            path: "Sources/CommandemEmbed"
        ),
        // commandem-generate: a tiny CLI wrapping Apple's on-device Foundation
        // Models (macOS 26 Apple Intelligence) for text generation. The Go core
        // shells out to it as the `apple` LLM provider -- the generation analog
        // of CommandemEmbed. Just Foundation + FoundationModels, no UI deps.
        // build.sh installs the built product as ~/go/bin/commandem-generate.
        .executableTarget(
            name: "CommandemGenerate",
            path: "Sources/CommandemGenerate"
        ),
        // commandem-touchid: the CapBroker's un-forgeable presence factor (phase
        // 136 option 2). A Secure Enclave P-256 key that requires Touch ID to
        // sign the authorization card, so an agent cannot forge human presence
        // (the passphrase factor's flaw the 2026-09-11 audit found). Foundation
        // + Security + LocalAuthentication only, no UI deps. build.sh installs
        // (and codesigns) the built product as ~/go/bin/commandem-touchid.
        .executableTarget(
            name: "CommandemTouchID",
            path: "Sources/CommandemTouchID"
        ),
        .testTarget(
            name: "CommandemMenuBarTests",
            dependencies: ["CommandemMenuBar", "PlanningSyncContract", "CollaborationSyncContract"],
            path: "Tests/CommandemMenuBarTests"
        )
    ]
)
