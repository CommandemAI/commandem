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
        .library(name: "GestureContract", targets: ["GestureContract"]),
        .library(name: "DesignTokens", targets: ["DesignTokens"]),
    ],
    dependencies: [
        .package(path: "../contract"),
        // Independent system-framework-only helper; no private remote or
        // private-source redistribution is required for contributor builds.
        .package(path: "RelaunchSupport"),
        .package(path: "GestureSupport"),
        .package(url: "https://github.com/migueldeicaza/SwiftTerm", from: "1.13.0"),
        // Pinned repository-owned copy of CodeEditSourceEditor 0.15.2. Its
        // manifest omits dependency-only SwiftLint; see vendor/CodeEditSourceEditor.
        .package(path: "vendor/CodeEditSourceEditor"),
        // The editor's language layer: SwiftTreeSitter plus licensed grammar
        // packages, every one pinned to an exact release. See LanguageSupport.
        .package(path: "LanguageSupport"),
        // Sparkle 2: signed, verified auto-update for the packaged (Developer
        // ID, non-App-Store) app. Pinned EXACT: the updater installs code, so
        // a version change is reviewed on purpose, never picked up by a
        // resolve. See docs/dependencies-and-migrations.md.
        .package(url: "https://github.com/sparkle-project/Sparkle", exact: "2.10.1")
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
        // Generated from contract/tokens.json by internal/designtokens (go
        // generate ./internal/designtokens/...; see DesignTokens.generated.swift's
        // own header). Data-only, no dependencies (not even SwiftUI -- it
        // exports hex strings, and callers build Color via their own
        // Color(hex:) extension), so both the menubar and iOS app targets
        // can depend on it without a circular or SwiftUI-in-a-library
        // entanglement. Mission 817 / the CommandemKit follow-up: a real
        // shared product, not a generated-twice file pair.
        .target(
            name: "DesignTokens",
            path: "Sources/DesignTokens"
        ),
        // Input recognition and value contracts only. Platform views keep
        // capture ownership and route through their existing action handlers.
        .target(
            name: "GestureContract",
            dependencies: [.product(name: "GestureSupport", package: "GestureSupport")],
            path: "Sources/GestureContract"
        ),
        .executableTarget(
            name: "CommandemMenuBar",
            dependencies: [
                .product(name: "ProjectNewsContract", package: "contract"),
                .product(name: "AgentCatalogContract", package: "contract"),
                "PlanningSyncContract",
                "CollaborationSyncContract",
                "GestureContract",
                "DesignTokens",
                .product(name: "GestureRecording", package: "GestureSupport"),
                .product(name: "CommandemRelaunch", package: "RelaunchSupport"),
                .product(name: "SwiftTerm", package: "SwiftTerm"),
                .product(name: "CodeEditSourceEditor", package: "CodeEditSourceEditor"),
                .product(name: "CommandemLanguages", package: "LanguageSupport"),
                .product(name: "Sparkle", package: "Sparkle"),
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
        // commandem-keychain: reads and writes com.commandem.provider Keychain
        // items with a user-presence (Touch ID or password) access control, which
        // the `security` CLI cannot do. Go shells to it only for credential routes
        // marked `presence: required`. Foundation + Security + LocalAuthentication
        // only. build.sh bundles it at Commandem.app/Contents/Helpers/commandem-keychain.
        .executableTarget(
            name: "CommandemKeychain",
            path: "Sources/CommandemKeychain"
        ),
        // Run the independent helper's real process controls in the normal
        // application gate too, not only when its standalone package is tested.
        .testTarget(
            name: "RelaunchSupportTests",
            dependencies: [.product(name: "CommandemRelaunch", package: "RelaunchSupport")],
            path: "RelaunchSupport/Tests/CommandemRelaunchTests"
        ),
        .testTarget(
            name: "GestureSupportTests",
            dependencies: [.product(name: "GestureSupport", package: "GestureSupport"), .product(name: "GestureRecording", package: "GestureSupport")],
            path: "GestureSupport/Tests/GestureSupportTests"
        ),
        .testTarget(
            name: "GestureContractTests",
            dependencies: ["GestureContract"],
            path: "Tests/GestureContractTests"
        ),
        .testTarget(
            name: "CommandemMenuBarTests",
            dependencies: [.product(name: "GestureRecording", package: "GestureSupport"), .product(name: "ProjectNewsContract", package: "contract"), .product(name: "CommandemLanguages", package: "LanguageSupport"), "CommandemMenuBar", "PlanningSyncContract", "CollaborationSyncContract", "DesignTokens"],
            path: "Tests/CommandemMenuBarTests"
        )
    ]
)
